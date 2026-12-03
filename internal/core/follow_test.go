package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProgramMarkFollowsTheCoreFiles(t *testing.T) {
	c := &Core{}
	c.D.Core = t.TempDir()
	os.WriteFile(filepath.Join(c.D.Core, "compose.yml"), []byte("a"), 0o644)
	one, err := c.programMark()
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(c.D.Core, "compose.yml"), []byte("b"), 0o644)
	if two, _ := c.programMark(); two == one {
		t.Error("a changed file kept the mark")
	}
}
