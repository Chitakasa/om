package cli

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Chitakasa/om/internal/notify"
	"github.com/Chitakasa/om/internal/sched"
	"github.com/Chitakasa/om/internal/state"
)

// schedTestApp is an App with a workspace "ws" (script scripts/hello.sh) as the current folder, a scheduler that
// records its commands, and a terminal that is whatever the test says.
func schedTestApp(t *testing.T) (*App, *[][]string, string) {
	t.Helper()
	root := t.TempDir()
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r // what the program sees as the workspace folder (Windows may name the temp folder by its short form)
	}
	if err := os.MkdirAll(filepath.Join(root, ".om"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(root, ".om", "config.json"), []byte(`{"workspace_id":"ws"}`), 0o644)
	os.MkdirAll(filepath.Join(root, "scripts", "sub"), 0o755)
	os.WriteFile(filepath.Join(root, "scripts", "hello.sh"), []byte("#!/bin/sh\necho hi\n"), 0o755)
	os.WriteFile(filepath.Join(root, "scripts", "sub", "deep.sh"), []byte("#!/bin/sh\n"), 0o755)
	t.Chdir(root)
	st := t.TempDir()
	var ran [][]string
	out := &bytes.Buffer{}
	s := sched.New("linux", st, []string{"/bin/om"})
	s.Home, s.Out = t.TempDir(), out
	s.LookPath = func(string) (string, error) { return "/bin/systemctl", nil }
	s.Run = func(c []string) state.Result { ran = append(ran, c); return state.Result{} }
	a := &App{D: state.Dirs{State: st, Config: t.TempDir()}, Out: out, In: bufio.NewReader(strings.NewReader("\n")), Sched: s,
		Now: func() time.Time { return time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC) }, Sleep: func(time.Duration) {},
		Getenv: func(string) string { return "" }, GOOS: "linux", Exe: "/bin/om",
		LookPath: func(n string) (string, error) {
			if n == "kitty" || n == "foot" {
				return "/usr/bin/" + n, nil
			}
			return "", errors.New("no")
		}}
	a.Notify = notify.New(a.D)
	return a, &ran, root
}

func TestScheduleOnListOff(t *testing.T) {
	a, _, root := schedTestApp(t)
	on := func(kv ...any) error {
		n := Namespace{"action": "on", "script": "hello"}
		for i := 0; i < len(kv); i += 2 {
			n[kv[i].(string)] = kv[i+1]
		}
		return a.cmdSchedule(n)
	}
	if err := on("when", "daily", "at", "17:00", "terminal", "auto"); err != nil {
		t.Fatal(err)
	}
	svc, _ := os.ReadFile(filepath.Join(a.Sched.Home, ".config", "systemd", "user", "om-run-ws-hello.service"))
	if !strings.Contains(string(svc), `ExecStart="/bin/om" "schedule" "run" "hello" "--dir" "`+strings.ReplaceAll(root, `\`, `\\`)+`" "--terminal" "auto"`) {
		t.Errorf("service:\n%s", svc)
	}
	timer, _ := os.ReadFile(filepath.Join(a.Sched.Home, ".config", "systemd", "user", "om-run-ws-hello.timer"))
	if !strings.Contains(string(timer), "OnCalendar=*-*-* 17:00:00") {
		t.Errorf("timer:\n%s", timer)
	}
	if err := on("script", "sub/deep", "when", "yearly", "month", "mar", "day", "5", "at", "09:30", "every", 3); err != nil {
		t.Fatal(err)
	}
	svc, _ = os.ReadFile(filepath.Join(a.Sched.Home, ".config", "systemd", "user", "om-run-ws-sub-deep.service"))
	if !strings.Contains(string(svc), `"--every" "3"`) {
		t.Errorf("yearly service:\n%s", svc)
	}
	a.Out.(*bytes.Buffer).Reset()
	if err := a.cmdSchedule(Namespace{"action": "list"}); err != nil {
		t.Fatal(err)
	}
	if got := a.Out.(*bytes.Buffer).String(); !strings.Contains(got, "ws/hello  every day at 17:00, in a terminal window (auto)") || !strings.Contains(got, "ws/sub/deep") {
		t.Errorf("list:\n%s", got)
	}
	if err := a.cmdSchedule(Namespace{"action": "off", "script": "hello"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(a.Sched.Home, ".config", "systemd", "user", "om-run-ws-hello.timer")); err == nil {
		t.Error("the timer is still there after off")
	}
	if m := a.loadScheds(); len(m) != 1 {
		t.Errorf("entries after off: %v", m)
	}
	if err := a.cmdSchedule(Namespace{"action": "off", "script": "hello"}); err == nil {
		t.Error("off for a script that is not scheduled succeeded")
	}
}

func TestScheduleOnRefuses(t *testing.T) {
	a, _, _ := schedTestApp(t)
	for name, n := range map[string]Namespace{
		"no time":        {"script": "hello", "when": "daily"},
		"missing script": {"script": "nope", "when": "daily", "at": "17:00"},
		"dotdot":         {"script": "../x", "when": "daily", "at": "17:00"},
		"absolute":       {"script": "/etc/passwd", "when": "daily", "at": "17:00"},
		"odd name":       {"script": "a b", "when": "daily", "at": "17:00"},
		"bad when":       {"script": "hello", "when": "hourly", "at": "17:00"},
		"bad time":       {"script": "hello", "when": "daily", "at": "25:00"},
		"no script":      {"when": "daily", "at": "17:00"},
	} {
		n["action"] = "on"
		if err := a.cmdSchedule(n); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if m := a.loadScheds(); len(m) != 0 {
		t.Errorf("a refused schedule was recorded: %v", m)
	}
	for name, term := range map[string]string{"not installed": "ghostty", "spaces": "kitty -e", "shell": "x;y"} {
		if err := a.cmdSchedule(Namespace{"action": "on", "script": "hello", "when": "daily", "at": "17:00", "terminal": term}); err == nil {
			t.Errorf("--terminal %q (%s) accepted", term, name)
		}
	}
	if err := a.cmdSchedule(Namespace{"action": "on", "script": "hello", "when": "daily", "at": "17:00", "terminal": "foot"}); err != nil {
		t.Errorf("--terminal foot: %v", err)
	}
	if e := a.loadScheds()["run-ws-hello"]; e.Terminal != "foot" {
		t.Errorf("the named terminal is not kept: %+v", e)
	}
	a.GOOS = "darwin"
	if err := a.cmdSchedule(Namespace{"action": "on", "script": "hello", "when": "daily", "at": "17:00", "terminal": "auto"}); err == nil {
		t.Error("--terminal auto accepted on macOS")
	}
}

func TestTerminalCommand(t *testing.T) {
	a, _, _ := schedTestApp(t)
	have := map[string]bool{"xterm": true, "gnome-terminal": true}
	a.LookPath = func(n string) (string, error) {
		if have[n] {
			return "/usr/bin/" + n, nil
		}
		return "", errors.New("no")
	}
	// auto: the first installed in the list (gnome-terminal comes before xterm) and its own "run this" argument
	if got := strings.Join(a.terminalCommand("auto"), " "); got != "/usr/bin/gnome-terminal --" {
		t.Errorf("auto = %q", got)
	}
	delete(have, "gnome-terminal")
	if got := strings.Join(a.terminalCommand("auto"), " "); got != "/usr/bin/xterm -e" {
		t.Errorf("xterm = %q", got)
	}
	// the system's own choices come before the list: $TERMINAL, then xdg-terminal-exec (it takes the command as it is)
	have["foot"], have["xdg-terminal-exec"] = true, true
	if got := strings.Join(a.terminalCommand("auto"), " "); got != "/usr/bin/xdg-terminal-exec" {
		t.Errorf("xdg-terminal-exec = %q", got)
	}
	a.Getenv = func(k string) string {
		if k == "TERMINAL" {
			return "foot"
		}
		return ""
	}
	if got := strings.Join(a.terminalCommand("auto"), " "); got != "/usr/bin/foot -e" {
		t.Errorf("$TERMINAL = %q", got)
	}
	a.Getenv = func(string) string { return "" }
	// a named terminal is that one, installed or not
	if got := strings.Join(a.terminalCommand("foot"), " "); got != "/usr/bin/foot -e" {
		t.Errorf("named = %q", got)
	}
	if a.terminalCommand("nonesuch") != nil {
		t.Error("a named terminal that is not installed")
	}
	for k := range have {
		delete(have, k)
	}
	if a.terminalCommand("auto") != nil {
		t.Error("a terminal where there is none")
	}
}

func TestScheduleTerminalLaunch(t *testing.T) {
	a, _, root := schedTestApp(t)
	a.LookPath = func(n string) (string, error) {
		if n == "kitty" {
			return "/usr/bin/kitty", nil
		}
		return "", errors.New("no")
	}
	var cmds [][]string
	a.Run = func(c []string) state.Result { cmds = append(cmds, c); return state.Result{} }
	want := "/usr/bin/kitty -e /bin/om schedule run hello --dir " + root + " --inner"

	a.Getenv = func(k string) string {
		if k == "WAYLAND_DISPLAY" {
			return "wayland-1"
		}
		return ""
	}
	if err := a.scheduleTerminal("auto", "hello", root); err != nil {
		t.Fatal(err)
	}
	if len(cmds) != 1 || strings.Join(cmds[0], " ") != want {
		t.Errorf("with the session's own display: %v", cmds)
	}

	// a unit started before the desktop knows its variables: the socket in the runtime folder names the session
	rt := t.TempDir()
	os.WriteFile(filepath.Join(rt, "wayland-0"), nil, 0o600)
	os.WriteFile(filepath.Join(rt, "wayland-0.lock"), nil, 0o600)
	a.Getenv = func(k string) string {
		if k == "XDG_RUNTIME_DIR" {
			return rt
		}
		return ""
	}
	cmds = nil
	if err := a.scheduleTerminal("auto", "hello", root); err != nil {
		t.Fatal(err)
	}
	if len(cmds) != 1 || strings.Join(cmds[0], " ") != "env WAYLAND_DISPLAY=wayland-0 XDG_RUNTIME_DIR="+rt+" "+want {
		t.Errorf("found by its socket: %v", cmds)
	}

	// the terminal's own failure is reported
	a.Run = func(c []string) state.Result { return state.Result{Code: 3} }
	if err := a.scheduleTerminal("auto", "hello", root); err == nil {
		t.Error("a failing terminal was not reported")
	}

	// no terminal installed
	a.LookPath = func(string) (string, error) { return "", errors.New("no") }
	if err := a.scheduleTerminal("auto", "hello", root); err == nil {
		t.Error("no terminal program was not reported")
	}

	// windows: no display to wait for; the window comes from start
	a.GOOS = "windows"
	cmds = nil
	a.Run = func(c []string) state.Result { cmds = append(cmds, c); return state.Result{} }
	if err := a.scheduleTerminal("auto", "hello", root); err != nil {
		t.Fatal(err)
	}
	if len(cmds) != 1 || strings.Join(cmds[0][:5], " ") != "cmd /c start om scheduled script /wait" {
		t.Errorf("windows: %v", cmds)
	}
}

func TestScheduleWaitsForADesktop(t *testing.T) {
	if _, err := os.Stat("/tmp/.X11-unix"); err == nil {
		t.Skip("this machine has an X socket: a session is always found")
	}
	a, _, root := schedTestApp(t)
	a.LookPath = func(string) (string, error) { return "/usr/bin/xterm", nil }
	rt := t.TempDir()
	a.Getenv = func(k string) string {
		if k == "XDG_RUNTIME_DIR" {
			return rt
		}
		return ""
	}
	slept, ran := 0, 0
	a.Run = func([]string) state.Result { ran++; return state.Result{} }
	// the session comes up after 4 waits
	a.Sleep = func(d time.Duration) {
		slept++
		if d != 10*time.Second {
			t.Errorf("waits %v", d)
		}
		if slept == 4 {
			os.WriteFile(filepath.Join(rt, "wayland-0"), nil, 0o600)
		}
	}
	if err := a.scheduleTerminal("auto", "hello", root); err != nil || slept != 4 || ran != 1 {
		t.Errorf("err=%v slept=%d ran=%d", err, slept, ran)
	}
	// it never comes: 5 minutes, then a refusal and no terminal
	os.Remove(filepath.Join(rt, "wayland-0"))
	slept, ran = 0, 0
	a.Sleep = func(time.Duration) { slept++ }
	if err := a.scheduleTerminal("auto", "hello", root); err == nil || slept != 30 || ran != 0 {
		t.Errorf("err=%v slept=%d ran=%d", err, slept, ran)
	}
}

func TestScheduleRunEveryNYears(t *testing.T) {
	a, _, root := schedTestApp(t)
	a.LookPath = func(string) (string, error) { return "", errors.New("no") }
	// a scheduled yearly run every 2 years that ran in 2026: nothing in 2027, and the run is not started
	stamp := a.schedStamp("run-ws-hello")
	os.WriteFile(stamp, []byte("2026-03-01T03:00:00Z\n"), 0o600)
	a.Now = func() time.Time { return time.Date(2027, 3, 1, 3, 0, 0, 0, time.UTC) }
	ns := Namespace{"script": "hello", "dir": root, "every": 2, "terminal": "auto"}
	if err := a.scheduleRun(ns); err != nil {
		t.Errorf("a skipped year: %v", err)
	}
	if b, _ := os.ReadFile(stamp); !strings.HasPrefix(string(b), "2026-03-01") {
		t.Errorf("a skipped year moved the stamp: %s", b)
	}
	// 2028: due; the stamp moves, and (no terminal on this fake machine) the run fails and says so
	a.Now = func() time.Time { return time.Date(2028, 3, 1, 3, 0, 0, 0, time.UTC) }
	if err := a.scheduleRun(ns); err == nil {
		t.Error("a due run with no terminal did not fail")
	}
	if b, _ := os.ReadFile(stamp); !strings.HasPrefix(string(b), "2028-03-01") {
		t.Errorf("the stamp after a due run: %s", b)
	}
}

func TestAScheduledScriptThatExitsZeroFinished(t *testing.T) {
	for _, tc := range []struct {
		code  int
		inner bool
		said  string
	}{{0, true, "ws/hello finished."}, {1, true, "ws/hello failed."}, {0, false, ""}, {1, false, ""}} {
		a, _, root := schedTestApp(t)
		out := &bytes.Buffer{}
		a.Out = out
		t.Setenv("OM_RUNTIME", "/nonexistent/podman")
		a.Eng = NewApp("test", strings.NewReader(""), out, out).Eng // cmdRun names the engine in the script's environment
		var sent []string
		a.Notify.Channels = map[string]func(string, string) (bool, string){"desktop": func(title, _ string) (bool, string) { sent = append(sent, title); return true, "" }}
		a.LookPath = func(string) (string, error) { return "/bin/bash", nil } // Windows has no executable bit: the script goes to bash
		a.Passthrough = func([]string, string, []string) int { return tc.code }
		err := a.scheduleRun(Namespace{"script": "hello", "dir": root, "inner": tc.inner})
		if (err != nil) != (tc.code != 0) || !strings.Contains(out.String(), tc.said) {
			t.Errorf("exit %d inner=%v: err=%v out=%q", tc.code, tc.inner, err, out.String())
		}
		if notified := len(sent) > 0; notified != (tc.code != 0 && !tc.inner) {
			t.Errorf("exit %d inner=%v: notifications %v", tc.code, tc.inner, sent)
		}
	}
}

// `om run` hands the script's own exit code on: a script that fails is a failed command, one that works is not.
func TestRunPassesTheScriptsExitCodeOn(t *testing.T) {
	a := sandboxApp(t)
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, ".om"), 0o755)
	os.WriteFile(filepath.Join(root, ".om", "config.json"), []byte(`{"workspace_id":"ws"}`), 0o644)
	os.MkdirAll(filepath.Join(root, "scripts"), 0o755)
	os.WriteFile(filepath.Join(root, "scripts", "hello.sh"), []byte("#!/bin/sh\necho hi\n"), 0o755)
	for _, code := range []int{0, 7} {
		a.Passthrough = func(c []string, dir string, env []string) int { return code }
		err := a.cmdRun(root, Namespace{"script": "hello"})
		var ee *ExitError
		switch {
		case code == 0 && err != nil:
			t.Errorf("a script that worked: %v", err)
		case code != 0 && (!errors.As(err, &ee) || ee.Code != code):
			t.Errorf("a script that exited %d: %v", code, err)
		}
	}
	if err := a.cmdRun(root, Namespace{"script": "nope"}); err == nil {
		t.Error("a script that is not there must fail")
	}
}
