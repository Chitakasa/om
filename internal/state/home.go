package state

import (
	"os"
	"path/filepath"
)

// programHome is the folder of the program files. OM_HOME names a checkout to develop from; a binary run from a
// checkout's build/ folder uses that checkout; every other binary carries its files and writes them to
// <state>/program (embedded).
func programHome(env, exe, stateDir string) (home string, embedded bool) {
	own := filepath.Join(stateDir, "program")
	if env != "" {
		return env, filepath.Clean(env) == own // om's own scheduled jobs name it
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	if dir := filepath.Dir(exe); filepath.Base(dir) == "build" {
		checkout := filepath.Dir(dir)
		if st, err := os.Stat(filepath.Join(checkout, "core", "compose.yml")); err == nil && !st.IsDir() {
			return checkout, false
		}
	}
	return own, true
}
