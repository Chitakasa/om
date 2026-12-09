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
// desktop notification (once per release). A release published again under the number you have is told as well: the
// published checksum of this machine's binary is compared with the binary's own. OM_UPDATE_CHECK=off stops all of it;
// om upgrade does not depend on it.

const (
	updateEvery   = 24 * time.Hour
	updateTimeout = 2 * time.Second
)

type updateStamp struct {
	Checked time.Time `json:"checked"`
	Latest  string    `json:"latest"`
	Rebuilt string    `json:"rebuilt"` // the published checksum, when the release under this version's number is not this binary
	Told    string    `json:"told"`    // what the desktop was told about (whatever the channels made of it)
	Exe     string    `json:"exe"`     // the binary the answer was for: a different one (an upgrade, a reinstall) asks again
}

func (a *App) updateStampFile() string { return filepath.Join(a.D.State, "update-check.json") }

func (a *App) readUpdateStamp() (st updateStamp) {
	if b, err := os.ReadFile(a.updateStampFile()); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	return st
}

// exeID names the binary that runs: a replaced file has another modification time or size.
func (a *App) exeID() string {
	fi, err := os.Stat(a.Exe)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d-%d", fi.ModTime().UnixNano(), fi.Size())
}

// updateCheckOn: the environment variable of the same name (a CI job, a container) wins over the setting.
func (a *App) updateCheckOn() bool {
	v := strings.TrimSpace(a.Getenv("OM_UPDATE_CHECK"))
	if v == "" {
		v = strings.TrimSpace(a.Settings().Get("OM_UPDATE_CHECK", "on"))
	}
	return v != "off"
}

// ask is one look at the releases: the newest number, and, when it is the number this om has, the published checksum
// if it is not this binary's own.
func (a *App) ask() (latest, rebuilt string, err error) {
	if latest, err = a.Releases.Latest(strings.Contains(a.Version, "-")); err != nil || latest != a.Version {
		return latest, "", err
	}
	if published, err := a.Releases.Sum(latest, a.releaseBinaryName()); err == nil {
		if own, err := release.FileSum(a.Exe); err == nil && own != published {
			return latest, published, nil
		}
	}
	return latest, "", nil
}

// refreshLatest asks for the newest release if the last answer is a day old or was for another binary, and tells the
// desktop about a release it has not told about yet. It returns the stamp as it stands.
func (a *App) refreshLatest() updateStamp {
	st := a.readUpdateStamp()
	exe := a.exeID()
	if !a.updateCheckOn() || (a.Now().Sub(st.Checked) < updateEvery && st.Exe == exe) {
		return st
	}
	type answer struct {
		latest, rebuilt string
		err             error
	}
	ch := make(chan answer, 1)
	go func() {
		l, r, err := a.ask()
		ch <- answer{l, r, err}
	}()
	select {
	case r := <-ch:
		if r.err == nil && r.latest != "" {
			st.Latest, st.Rebuilt = r.latest, r.rebuilt
		}
	case <-time.After(updateTimeout):
	}
	st.Checked, st.Exe = a.Now(), exe // an offline machine is not asked again at every command
	title, what := "", ""
	switch {
	case st.Latest != "" && release.Newer(st.Latest, a.Version):
		title, what = "om "+st.Latest+" is available", st.Latest
	case st.Rebuilt != "":
		title, what = "A rebuilt om "+st.Latest+" is available", "rebuilt-"+st.Rebuilt
	}
	tell := what != "" && what != st.Told && a.Notify != nil
	if tell {
		st.Told = what
	}
	if b, err := json.Marshal(st); err == nil {
		_ = state.WriteAtomic(a.updateStampFile(), string(b)+"\n")
	}
	if tell {
		a.Notify.Notify(title, "You have om "+a.Version+". Run `om upgrade`.", "om-update-"+what)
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
	var line string
	switch {
	case st.Latest != "" && release.Newer(st.Latest, a.Version):
		line = fmt.Sprintf("  ↑ om %s is available (you have %s): run `om upgrade`.", st.Latest, a.Version)
	case st.Rebuilt != "":
		line = fmt.Sprintf("  ↑ a rebuilt om %s is available (this binary is not the published one): run `om upgrade`.", st.Latest)
	default:
		return
	}
	if a.Getenv("NO_COLOR") == "" {
		line = "\033[36m" + line + "\033[0m"
	}
	fmt.Fprintln(a.Err, line)
}
