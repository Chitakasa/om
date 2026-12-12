package core

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/Chitakasa/om/internal/state"
)

// programMark identifies the core's program files: the compose file, the Caddyfiles and what images are built from.
func (c *Core) programMark() (string, error) {
	h := sha256.New()
	err := filepath.WalkDir(c.D.Core, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(c.D.Core, path)
		fmt.Fprintf(h, "%s %d\n", filepath.ToSlash(rel), len(b))
		h.Write(b)
		return nil
	})
	return hex.EncodeToString(h.Sum(nil)) + "\n", err
}

func (c *Core) markFile() string { return filepath.Join(c.D.Data, "core-files") }

// rememberProgram records the files the core runs with. Only for an installed binary: a checkout's files are changed
// by whoever works on them, who restarts the core when they mean to.
func (c *Core) rememberProgram() {
	if !c.D.Embedded {
		return
	}
	if mark, err := c.programMark(); err == nil {
		state.WriteAtomic(c.markFile(), mark)
	}
}

// StartedBefore reports whether this account's core was ever started.
func (c *Core) StartedBefore() bool {
	_, err := os.Stat(filepath.Join(c.D.State, "bin", DashboardBinName))
	return err == nil
}

// Follow brings a core that was started by an earlier om up to this one: restarted when its program files changed;
// else the dashboard when its copy of om did, and compose applies whatever this om renders differently (a default that
// moved, such as a mounted folder), recreating only the containers it affects. It says what it did. A core stopped on
// purpose stays stopped.
func (c *Core) Follow(runtime string) (string, error) {
	if _, err := os.Stat(c.D.StopMarker); err == nil || !c.StartedBefore() {
		return "", nil
	}
	mark, err := c.programMark()
	if err != nil {
		return "", err
	}
	had, err := os.ReadFile(c.markFile())
	if err == nil && strings.TrimSpace(string(had)) != strings.TrimSpace(mark) && c.Running(runtime) {
		state.WriteAtomic(c.markFile(), mark) // one attempt per change: a core that fails is the self-heal's to retry
		c.p("\033[33m⚠ This om changed the core's program files: restarting the core now. Your services keep running; their addresses do not answer for a few seconds.\033[0m")
		ok, err := c.Up(runtime, true, true)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", fmt.Errorf("the core did not restart on the new om: run `om doctor`")
		}
		return "restarted the core on the new om (its files changed)", nil
	}
	if err != nil {
		c.rememberProgram()
	}
	did := ""
	if c.RefreshDashboard(runtime) { // before Up, which would copy the new binary without restarting the old one
		did = "the dashboard now runs this om"
	}
	if c.Running(runtime) { // a core that is down is the self-heal's to bring back
		ok, err := c.Up(runtime, false, true)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", fmt.Errorf("the core did not take this om's settings: run `om doctor`")
		}
	}
	return did, nil
}
