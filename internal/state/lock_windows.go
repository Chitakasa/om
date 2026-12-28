//go:build windows

package state

import (
	"os"
	"path/filepath"
	"time"
)

const staleLockAge = 10 * time.Minute

// TryFileLock attempts to take an exclusive lock on path without blocking.
// A lock file older than staleLockAge is treated as stale and reclaimed.
func TryFileLock(path string) (unlock func(), ok bool, err error) {
	if err = os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, false, err
	}
	lck := path + ".lck"
	for attempt := 0; attempt < 2; attempt++ {
		f, e := os.OpenFile(lck, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if e == nil {
			f.Close()
			return func() { os.Remove(lck) }, true, nil
		}
		if os.IsExist(e) {
			if st, serr := os.Stat(lck); serr == nil && time.Since(st.ModTime()) > staleLockAge && attempt == 0 {
				if os.Remove(lck) == nil {
					continue
				}
			}
			return nil, false, nil
		}
		if os.IsPermission(e) {
			return nil, false, nil
		}
		return nil, false, e
	}
	return nil, false, nil
}

// FileLock takes an exclusive lock by creating path+".lck" exclusively (stdlib has no LockFileEx), polling
// until it is free, and returns the function that releases it.
func FileLock(path string) (unlock func(), err error) {
	if err = os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	lck := path + ".lck"
	var denied time.Time
	for {
		f, e := os.OpenFile(lck, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if e == nil {
			f.Close()
			return func() { os.Remove(lck) }, nil
		}
		if os.IsExist(e) {
			denied = time.Time{}
			time.Sleep(100 * time.Millisecond)
			continue
		}
		// While another holder's os.Remove is pending, Windows refuses the create with "access denied" instead of
		// "exists": that is a lock that is just being released. A real permission problem stays denied.
		if os.IsPermission(e) {
			if denied.IsZero() {
				denied = time.Now()
			}
			if time.Since(denied) < 5*time.Second {
				time.Sleep(10 * time.Millisecond)
				continue
			}
		}
		return nil, e
	}
}
