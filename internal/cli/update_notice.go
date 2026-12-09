package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Chitakasa/om/internal/release"
	"github.com/Chitakasa/om/internal/state"
)

// How om tells you a newer release exists. It never asks the network while a command runs more than once a day, and
// then for at most two seconds: the answer is kept in <state>/update-check.json, and every later command only reads it.
// The scheduled self-heal asks too, so a machine that is only ever used through its services still hears of it, by a
// desktop notification (once per release). OM_UPDATE_CHECK=off stops all of it; om upgrade does not depend on it.

const (
	updateEvery   = 24 * time.Hour
	updateTimeout = 2 * time.Second
)

type updateStamp struct {
	Checked time.Time `json:"checked"`
	Latest  string    `json:"latest"`
	Told    string    `json:"told"` // the release the desktop was told about (whatever the channels made of it)
}

func (a *App) updateStampFile() string { return filepath.Join(a.D.State, "update-check.json") }

func (a *App) readUpdateStamp() (st updateStamp) {
	if b, err := os.ReadFile(a.updateStampFile()); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	return st
}

// updateCheckOn: the environment variable of the same name (a CI job, a container) wins over the setting.
func (a *App) updateCheckOn() bool {
	v := strings.TrimSpace(a.Getenv("OM_UPDATE_CHECK"))
	if v == "" {
		v = strings.TrimSpace(a.Settings().Get("OM_UPDATE_CHECK", "on"))
	}
	return v != "off"
}

// refreshLatest asks for the newest release if the last answer is older than a day, and tells the desktop about a
// release it has not told about yet. It returns the stamp as it stands.
func (a *App) refreshLatest() updateStamp {
	st := a.readUpdateStamp()
	if !a.updateCheckOn() || a.Now().Sub(st.Checked) < updateEvery {
		return st
	}
	type answer struct {
		v   string
		err error
	}
	ch := make(chan answer, 1)
	go func() {
		v, err := a.Releases.Latest(strings.Contains(a.Version, "-"))
		ch <- answer{v, err}
	}()
	select {
	case r := <-ch:
		if r.err == nil && r.v != "" {
			st.Latest = r.v
		}
	case <-time.After(updateTimeout):
	}
	st.Checked = a.Now() // an offline machine is not asked again at every command
	tell := st.Latest != "" && st.Latest != st.Told && release.Newer(st.Latest, a.Version) && a.Notify != nil
	if tell {
		st.Told = st.Latest
	}
	if b, err := json.Marshal(st); err == nil {
		_ = state.WriteAtomic(a.updateStampFile(), string(b)+"\n")
	}
	if tell {
		a.Notify.Notify("om "+st.Latest+" is available", "You have om "+a.Version+". Run `om upgrade`.", "om-update-"+st.Latest)
	}
	return st
}

// updateNotice is the line after a command in a terminal: a newer release exists. It stays out of scripts (stderr must be
// a terminal, no --json) and out of the commands that are about om itself.
func (a *App) updateNotice(ns Namespace) {
	if !a.StderrTTY || ns.Bool("json") {
		return
	}
	switch ns.Str("command") {
	case "upgrade", "version", "setup", "uninstall", "completion", "notify", "ui", "docs":
		return
	}
	st := a.refreshLatest()
	if st.Latest == "" || !release.Newer(st.Latest, a.Version) {
		return
	}
	line := fmt.Sprintf("  ↑ om %s is available (you have %s): run `om upgrade`.", st.Latest, a.Version)
	if a.Getenv("NO_COLOR") == "" {
		line = "\033[36m" + line + "\033[0m"
	}
	fmt.Fprintln(a.Err, line)
}
