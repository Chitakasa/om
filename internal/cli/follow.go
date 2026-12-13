package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Chitakasa/om/internal/state"
)

// followsInstall names the commands before which om catches up with a newly installed binary.
func followsInstall(ns Namespace) bool {
	switch ns.Str("command") {
	case "", "status", "start", "restart", "reload", "update":
		return !ns.Bool("json")
	}
	return false
}

// followInstall brings this account's om up to the binary installed now. With a system-wide install another account
// replaces it, while the scheduled jobs, the dashboard's copy and the core made from the old one belong to this one.
// It says what it did; later reports that the self-heal job rewrote its own unit and containers wait for its next run.
func (a *App) followInstall(inJob bool) (note string, later bool) {
	if !a.D.Embedded || state.CorePrefix != "om" { // a second core is a test: it never rewrites the machine's scheduled jobs
		return "", false
	}
	st, err := os.Stat(a.Exe)
	if err != nil {
		return "", false
	}
	stamp := fmt.Sprintf("%d %d %s\n", st.Size(), st.ModTime().UnixNano(), a.Build)
	file := filepath.Join(a.D.Data, "followed")
	if had, _ := os.ReadFile(file); string(had) == stamp {
		return "", false
	}
	if os.MkdirAll(a.D.Data, 0o755) != nil {
		return "", false
	}
	unlock, err := state.FileLock(filepath.Join(a.D.State, "follow.lock"))
	if err != nil {
		return "", false
	}
	defer unlock()
	if had, _ := os.ReadFile(file); string(had) == stamp {
		return "", false
	}
	var done []string
	if changed := a.Sched.Refresh(); len(changed) > 0 {
		done = append(done, "scheduled jobs now run this om: "+strings.Join(changed, ", "))
		if inJob {
			return strings.Join(done, "; "), true
		}
	}
	if a.Core.StartedBefore() {
		rt := a.Runtime()
		if !a.Eng.Info(rt).OK {
			return strings.Join(done, "; "), false // no engine now: the next time
		}
		did, err := a.Core.Follow(rt)
		if err != nil {
			did = err.Error()
		}
		if did != "" {
			done = append(done, did)
		}
	}
	state.WriteAtomic(file, stamp)
	return strings.Join(done, "; "), false
}
