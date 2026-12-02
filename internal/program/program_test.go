package program

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	om "github.com/Chitakasa/om"
)

func TestWriteMirrorsTheShippedFiles(t *testing.T) {
	dir := t.TempDir()
	files := fstest.MapFS{"core/compose.yml": {Data: []byte("a\n")}, "docs/A.md": {Data: []byte("b\n")}}
	if err := Write(files, dir); err != nil {
		t.Fatal(err)
	}
	compose := filepath.Join(dir, "core", "compose.yml")
	before, _ := os.Stat(compose)
	os.WriteFile(filepath.Join(dir, "core", "old.yml"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "docs", "A.md"), []byte("edited"), 0o644)
	if err := Write(files, dir); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "docs", "A.md")); string(b) != "b\n" {
		t.Errorf("not restored: %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "core", "old.yml")); !os.IsNotExist(err) {
		t.Error("a file no longer shipped stays")
	}
	if after, _ := os.Stat(compose); !os.SameFile(before, after) {
		t.Error("an unchanged file was replaced")
	}
}

// Every file git tracks under core/ is in the binary (core/dashboard is the old page, which nothing mounts).
func TestTheBinaryCarriesEveryCoreFile(t *testing.T) {
	out, err := exec.Command("git", "-C", "../..", "ls-files", "core").Output()
	if err != nil {
		t.Skip("not a git checkout")
	}
	for _, f := range strings.Fields(string(out)) {
		if strings.HasPrefix(f, "core/dashboard/") {
			continue
		}
		if _, err := fs.Stat(om.Files, f); err != nil {
			t.Errorf("%s is not embedded (assets.go)", f)
		}
	}
}
