//go:build windows

package localui

import "os/exec"

// ownGroup: Windows has no process groups to signal; CommandContext kills the child itself.
func ownGroup(*exec.Cmd) {}
