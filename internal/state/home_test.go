package state

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProgramHome(t *testing.T) {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	st := filepath.Join(root, "state")
	own := filepath.Join(st, "program")
	exe := filepath.Join(root, "co", "build", "om")
	os.MkdirAll(filepath.Join(root, "co", "core"), 0o755)
	os.MkdirAll(filepath.Dir(exe), 0o755)
	os.WriteFile(exe, nil, 0o755)
	check := func(env, bin, home string, embedded bool) {
		t.Helper()
		if h, e := programHome(env, bin, st); h != home || e != embedded {
			t.Errorf("programHome(%q, %q) = %q %v, want %q %v", env, bin, h, e, home, embedded)
		}
	}
	check("", exe, own, true) // a build/ folder with no checkout around it
	os.WriteFile(filepath.Join(root, "co", "core", "compose.yml"), nil, 0o644)
	check("", exe, filepath.Join(root, "co"), false)
	check("", filepath.Join(root, "bin", "om"), own, true)
	check("/elsewhere", filepath.Join(root, "bin", "om"), "/elsewhere", false)
	check(own, exe, own, true)
}
