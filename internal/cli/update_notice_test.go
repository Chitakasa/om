package cli

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Chitakasa/om/internal/notify"
	"github.com/Chitakasa/om/internal/release"
	"github.com/Chitakasa/om/internal/state"
)

func noticeApp(t *testing.T, latest string, asked *int) (*App, *bytes.Buffer) {
	t.Helper()
	st := t.TempDir()
	var errOut bytes.Buffer
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	a := &App{D: state.Dirs{State: st, Config: t.TempDir(), Logs: filepath.Join(st, "logs")}, Err: &errOut, Out: &bytes.Buffer{},
		Now: func() time.Time { return now }, Getenv: func(string) string { return "" }, Version: "1.0.0", StderrTTY: true}
	a.D.UserEnv = filepath.Join(a.D.Config, "om.env")
	a.Notify = notify.New(a.D)
	a.Notify.Channels = map[string]func(title, body string) (bool, string){} // no desktop here, as on a CI machine
	a.Releases = release.Source{Base: "x", Get: func(url string) (io.ReadCloser, error) {
		*asked++
		if latest == "" {
			return nil, errors.New("offline")
		}
		return io.NopCloser(strings.NewReader(latest)), nil
	}}
	return a, &errOut
}

func notifyLines(a *App) int {
	b, _ := os.ReadFile(filepath.Join(a.D.Logs, "notify.log"))
	return strings.Count(string(b), "om 1.2.0 is available")
}

func TestUpdateNoticeAsksOnceADayAndTellsOnce(t *testing.T) {
	asked := 0
	a, errOut := noticeApp(t, "1.2.0", &asked)
	ns := Namespace{"command": "status"}
	a.updateNotice(ns)
	if got := errOut.String(); !strings.Contains(got, "om 1.2.0 is available (you have 1.0.0): run `om upgrade`.") {
		t.Errorf("notice: %q", got)
	}
	if asked != 1 || notifyLines(a) != 1 {
		t.Errorf("asked %d times, notified %d", asked, notifyLines(a))
	}
	// the next command reads the answer it kept: no new question, the line again, no second notification
	errOut.Reset()
	a.updateNotice(ns)
	if asked != 1 || !strings.Contains(errOut.String(), "1.2.0") || notifyLines(a) != 1 {
		t.Errorf("second command: asked %d, %q, notified %d", asked, errOut.String(), notifyLines(a))
	}
	// a day later it asks again
	later := a.Now().Add(25 * time.Hour)
	a.Now = func() time.Time { return later }
	a.updateNotice(ns)
	if asked != 2 {
		t.Errorf("asked %d times after a day", asked)
	}
	if notifyLines(a) != 1 {
		t.Errorf("the same release was announced again: %d", notifyLines(a))
	}
}

func TestUpdateNoticeStaysQuiet(t *testing.T) {
	for name, c := range map[string]struct {
		latest string
		tweak  func(a *App)
		ns     Namespace
	}{
		"up to date":        {"1.0.0", func(*App) {}, Namespace{"command": "status"}},
		"older published":   {"0.9.0", func(*App) {}, Namespace{"command": "status"}},
		"not a terminal":    {"1.2.0", func(a *App) { a.StderrTTY = false }, Namespace{"command": "status"}},
		"json output":       {"1.2.0", func(*App) {}, Namespace{"command": "status", "json": true}},
		"om upgrade itself": {"1.2.0", func(*App) {}, Namespace{"command": "upgrade"}},
		"om version":        {"1.2.0", func(*App) {}, Namespace{"command": "version"}},
		"switched off": {"1.2.0", func(a *App) {
			os.WriteFile(a.D.UserEnv, []byte("OM_UPDATE_CHECK=off\n"), 0o600)
		}, Namespace{"command": "status"}},
		"offline": {"", func(*App) {}, Namespace{"command": "status"}},
	} {
		asked := 0
		a, errOut := noticeApp(t, c.latest, &asked)
		c.tweak(a)
		a.updateNotice(c.ns)
		if errOut.Len() != 0 || notifyLines(a) != 0 {
			t.Errorf("%s: printed %q, notified %d", name, errOut.String(), notifyLines(a))
		}
		if (name == "switched off" || name == "not a terminal" || name == "json output" || name == "om upgrade itself" || name == "om version") && asked != 0 {
			t.Errorf("%s: asked the network %d times", name, asked)
		}
	}
}

func TestUpdateNoticeEnvironmentWinsOverTheSetting(t *testing.T) {
	asked := 0
	a, errOut := noticeApp(t, "1.2.0", &asked)
	a.Getenv = func(k string) string {
		if k == "OM_UPDATE_CHECK" {
			return "off"
		}
		return ""
	}
	a.updateNotice(Namespace{"command": "status"})
	if asked != 0 || errOut.Len() != 0 {
		t.Errorf("asked %d, printed %q", asked, errOut.String())
	}
}

func TestUpdateNoticeDoesNotAskAnOfflineMachineEveryTime(t *testing.T) {
	asked := 0
	a, _ := noticeApp(t, "", &asked)
	a.updateNotice(Namespace{"command": "status"})
	a.updateNotice(Namespace{"command": "status"})
	if asked != 1 {
		t.Errorf("asked %d times", asked)
	}
}

// A release published again under the number this om has: the published checksum of this machine's binary says so.
func TestUpdateNoticeToldOfARebuiltRelease(t *testing.T) {
	asked := 0
	a, errOut := noticeApp(t, "1.0.0", &asked)
	a.GOOS = "linux"
	a.Exe = filepath.Join(t.TempDir(), "om")
	os.WriteFile(a.Exe, []byte("mine"), 0o755)
	published := "other"
	name := "om-linux-" + runtime.GOARCH
	a.Releases = release.Source{Base: "x", Get: func(url string) (io.ReadCloser, error) {
		asked++
		switch {
		case strings.HasSuffix(url, "/VERSION"):
			return io.NopCloser(strings.NewReader("1.0.0")), nil
		case strings.HasSuffix(url, "/SHA256SUMS"):
			return io.NopCloser(strings.NewReader(fmt.Sprintf("%x  %s\n", sha256.Sum256([]byte(published)), name))), nil
		}
		return nil, errors.New("not found")
	}}
	told := func() int {
		b, _ := os.ReadFile(filepath.Join(a.D.Logs, "notify.log"))
		return strings.Count(string(b), "A rebuilt om 1.0.0 is available")
	}
	ns := Namespace{"command": "status"}
	a.updateNotice(ns)
	if got := errOut.String(); !strings.Contains(got, "a rebuilt om 1.0.0 is available (this binary is not the published one): run `om upgrade`.") {
		t.Errorf("notice: %q", got)
	}
	if told() != 1 {
		t.Errorf("notified %d times", told())
	}
	// the same rebuilt release a day later: the line stays, the desktop is not told again
	later := a.Now().Add(25 * time.Hour)
	a.Now = func() time.Time { return later }
	errOut.Reset()
	a.updateNotice(ns)
	if !strings.Contains(errOut.String(), "rebuilt") || told() != 1 {
		t.Errorf("a day later: %q, notified %d", errOut.String(), told())
	}
	// upgraded: the binary is now the published one. The next command notices the file changed, asks again, and is quiet
	published = "mine-upgraded"
	os.WriteFile(a.Exe, []byte("mine-upgraded-and-longer"), 0o755) // another size: another binary
	published = "mine-upgraded-and-longer"
	errOut.Reset()
	before := asked
	a.updateNotice(ns)
	if errOut.Len() != 0 || asked == before {
		t.Errorf("after the upgrade: printed %q, asked %d more times", errOut.String(), asked-before)
	}
	// a later rebuild is told again
	published = "rebuilt-once-more"
	os.WriteFile(a.Exe, []byte("x"), 0o755)
	later = later.Add(25 * time.Hour)
	errOut.Reset()
	a.updateNotice(ns)
	if !strings.Contains(errOut.String(), "rebuilt") || told() != 2 {
		t.Errorf("a second rebuild: %q, notified %d", errOut.String(), told())
	}
}
