//go:build !windows

package localui

import (
	"os/exec"
	"syscall"
)

// ownGroup puts the child in its own session (and so its own process group, with no controlling terminal) and ends
// the whole group on cancel.
func ownGroup(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGTERM) }
}
