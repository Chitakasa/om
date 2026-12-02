// Package program writes the program files a binary carries into a folder, where the engine can mount and build them.
package program

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/Chitakasa/om/internal/state"
)

// Write makes dir hold exactly files: what differs is replaced (atomically), what is no longer shipped is removed.
// dir belongs to om alone. An unchanged file is left untouched, so a running container keeps its mount.
func Write(files fs.FS, dir string) error {
	shipped := map[string]bool{}
	err := fs.WalkDir(files, ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		want, err := fs.ReadFile(files, rel)
		if err != nil {
			return err
		}
		path := filepath.Join(dir, filepath.FromSlash(rel))
		shipped[path] = true
		if have, err := os.ReadFile(path); err == nil && bytes.Equal(have, want) {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		return state.WriteAtomic(path, string(want))
	})
	if err != nil {
		return err
	}
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || shipped[path] {
			return err
		}
		return os.Remove(path)
	})
}
