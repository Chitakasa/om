//go:build unix

package cli

import (
	"io/fs"
	"os"
	"syscall"
)

// fileOwner is the user a file belongs to, and its permissions.
func fileOwner(path string) (uint32, fs.FileMode, bool) {
	st, err := os.Stat(path)
	if err != nil {
		return 0, 0, false
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, false
	}
	return sys.Uid, st.Mode().Perm(), true
}
