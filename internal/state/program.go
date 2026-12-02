package state

import (
	"os"
	"path/filepath"
)

// programDir is OM_HOME when it is not set: the share folder installed next to the binary (<prefix>/bin/om with
// <prefix>/share/om, as a system package does), else the checkout in ~/.om.
func programDir(exe string) string {
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	if filepath.Base(filepath.Dir(exe)) == "bin" {
		share := filepath.Join(filepath.Dir(filepath.Dir(exe)), "share", "om")
		if st, err := os.Stat(filepath.Join(share, "core", "compose.yml")); err == nil && !st.IsDir() {
			return share
		}
	}
	return filepath.Join(homeDir(), ".om")
}

// Packaged reports program files installed under a share folder, not a checkout: whoever installed them updates and
// removes them (a package manager), never om.
func (d Dirs) Packaged() bool {
	if filepath.Base(d.Home) != "om" || filepath.Base(filepath.Dir(d.Home)) != "share" {
		return false
	}
	_, err := os.Stat(filepath.Join(d.Home, ".git"))
	return os.IsNotExist(err)
}
