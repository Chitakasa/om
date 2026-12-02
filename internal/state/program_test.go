package state

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProgramDirFindsAnInstalledShareFolder(t *testing.T) {
	prefix, _ := filepath.EvalSymlinks(t.TempDir())
	exe := filepath.Join(prefix, "bin", "om")
	os.MkdirAll(filepath.Dir(exe), 0o755)
	os.WriteFile(exe, nil, 0o755)
	checkout := filepath.Join(homeDir(), ".om")
	if got := programDir(exe); got != checkout {
		t.Errorf("with no share folder: %s", got)
	}
	share := filepath.Join(prefix, "share", "om")
	os.MkdirAll(filepath.Join(share, "core"), 0o755)
	os.WriteFile(filepath.Join(share, "core", "compose.yml"), nil, 0o644)
	if got := programDir(exe); got != share {
		t.Errorf("installed: %s, want %s", got, share)
	}
	if got := programDir(filepath.Join(prefix, "build", "om")); got != checkout {
		t.Errorf("a checkout's build/om: %s", got)
	}
	if !(Dirs{Home: share}).Packaged() || (Dirs{Home: checkout}).Packaged() {
		t.Error("Packaged is wrong")
	}
	os.Mkdir(filepath.Join(share, ".git"), 0o755)
	if (Dirs{Home: share}).Packaged() {
		t.Error("a checkout is not a package")
	}
}
