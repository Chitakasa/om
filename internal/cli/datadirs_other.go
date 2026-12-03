//go:build !unix

package cli

import "io/fs"

// fileOwner: file ownership does not reach containers here (the engine runs in a VM).
func fileOwner(string) (uint32, fs.FileMode, bool) { return 0, 0, false }
