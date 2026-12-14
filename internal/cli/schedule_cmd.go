package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Chitakasa/om/internal/state"
)

// schedEntry is one workspace script om runs on a timer (`om schedule on`).
type schedEntry struct {
	Workspace string `json:"workspace"`
	Script    string `json:"script"`
	Dir       string `json:"dir"`
	When      string `json:"when"`
	Terminal  string `json:"terminal"` // "", "auto" or a program
}

var reSchedScript = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*$`)

func (a *App) schedFile() string { return filepath.Join(a.D.State, "scheduled-scripts.json") }

func (a *App) loadScheds() map[string]schedEntry {
	m := map[string]schedEntry{}
	if b, err := os.ReadFile(a.schedFile()); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func (a *App) saveScheds(m map[string]schedEntry) error {
	if len(m) == 0 {
		os.Remove(a.schedFile())
		return nil
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	return state.WriteAtomic(a.schedFile(), string(b)+"\n")
}

// schedName is the job's name in the OS scheduler: one per workspace and script.
func schedName(ws, script string) string {
	return "run-" + ws + "-" + strings.ReplaceAll(script, "/", "-")
}

func (a *App) schedStamp(name string) string {
	return filepath.Join(a.D.State, "schedule-"+name+".last")
}

func (a *App) cmdSchedule(ns Namespace) error {
	switch act := ns.Str("action"); act {
	case "on":
		return a.scheduleOn(ns)
	case "off":
		root, ok := a.workspaceRoot()
		if !ok {
			return Die("Run this in a workspace folder.")
		}
		wsID, err := a.wsID(root)
		if err != nil {
			return err
		}
		script := ns.Str("script")
		if script == "" {
			return Die("Usage: om schedule off <script>")
		}
		name := schedName(wsID, script)
		m := a.loadScheds()
		if _, ok := m[name]; !ok {
			return Die("%s/%s is not scheduled. See `om schedule list`.", wsID, script)
		}
		if !a.Sched.Unschedule(name) {
			a.p("\033[31m✗ %s/%s is still scheduled: the scheduler would not remove it (see above). Try again.\033[0m", wsID, script)
			return Exit(1)
		}
		delete(m, name)
		os.Remove(a.schedStamp(name))
		if err := a.saveScheds(m); err != nil {
			return Die("%s", err)
		}
		a.p("\033[32m✓ %s/%s is no longer scheduled.\033[0m", wsID, script)
	case "list", "":
		m := a.loadScheds()
		if len(m) == 0 {
			a.p("  No scripts are scheduled. Add one: om schedule on <script> daily --at 17:00")
			return nil
		}
		names := make([]string, 0, len(m))
		for n := range m {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			e := m[n]
			win := ""
			if e.Terminal != "" {
				win = ", in a terminal window (" + e.Terminal + ")"
			}
			a.p("  %s/%s  %s%s  [%s]", e.Workspace, e.Script, e.When, win, a.Sched.ScheduleStatus(n))
		}
	case "run":
		return a.scheduleRun(ns)
	default:
		return Die("Usage: om schedule on|off|list")
	}
	return nil
}

func (a *App) scheduleOn(ns Namespace) error {
	root, ok := a.workspaceRoot()
	if !ok {
		return Die("Run this in a workspace folder: the script is one of its scripts/.")
	}
	wsID, err := a.wsID(root)
	if err != nil {
		return err
	}
	script := ns.Str("script")
	if script == "" || ns.Str("when") == "" {
		return Die("Usage: om schedule on <script> daily|weekly|monthly|yearly --at HH:MM [--day D] [--month M] [--every N] [--terminal]")
	}
	if !reSchedScript.MatchString(script) || strings.Contains(script, "..") || path.Clean(script) != script {
		return Die("%q is not a script name (the name `om scripts` shows, without a leading / or ..).", script)
	}
	scriptsDir, err := filepath.EvalSymlinks(filepath.Join(root, "scripts"))
	if err != nil {
		scriptsDir = filepath.Join(root, "scripts")
	}
	if findScript(scriptsDir, script) == "" {
		return Die("Script '%s' not found in %s. Run `om scripts`.", script, scriptsDir)
	}
	kind := ns.Str("when")
	switch kind {
	case "daily", "weekly", "monthly", "yearly":
	default:
		return Die("Usage: om schedule on <script> daily|weekly|monthly|yearly --at HH:MM")
	}
	cal, words, fixed, err := backupCalendar(kind, ns)
	if err != nil {
		return Die("%s", err)
	}
	if !fixed {
		return Die("Give the time of day: --at HH:MM (24-hour), for example om schedule on %s %s --at 17:00", script, kind)
	}
	terminal := ns.Str("terminal")
	if terminal != "" {
		if terminal != "auto" && strings.ContainsAny(terminal, " \t\n'\"\\$`;|&<>()*?") {
			return Die("--terminal is auto or one program name or path, without spaces (got %q).", terminal)
		}
		if a.GOOS == "darwin" && terminal == "auto" {
			return Die("--terminal on macOS needs the program: --terminal <program>.")
		}
		if a.GOOS != "windows" && a.terminalCommand(terminal) == nil {
			return Die("No terminal program found (%s): install one, or name it with --terminal <program>.", terminal)
		}
	}
	args := []string{"schedule", "run", script, "--dir", root}
	if terminal != "" {
		args = append(args, "--terminal", terminal)
	}
	if kind == "yearly" && ns.Int("every") > 1 {
		args = append(args, "--every", strconv.Itoa(ns.Int("every")))
	}
	name := schedName(wsID, script)
	started, err := a.Sched.ScheduleCalendar(name, args, cal, "om scheduled script "+wsID+"/"+script)
	if err != nil {
		return Die("%s", err)
	}
	if !started {
		a.p("\033[31m✗ %s/%s is not scheduled: the scheduler would not start its timer (see above).\033[0m", wsID, script)
		return Exit(1)
	}
	m := a.loadScheds()
	m[name] = schedEntry{Workspace: wsID, Script: script, Dir: root, When: words, Terminal: terminal}
	if err := a.saveScheds(m); err != nil {
		return Die("%s", err)
	}
	a.p("\033[32m✓ %s/%s runs %s\033[0m%s.", wsID, script, words, map[bool]string{true: ", in a terminal window (" + terminal + ")", false: ""}[terminal != ""])
	if terminal != "" {
		a.p("  If no desktop session is up at that time, om waits up to 5 minutes for one, then sends a notification (om notify) and skips the run.")
	} else {
		a.p("  It runs without a window: a script that asks questions needs --terminal.")
	}
	return nil
}

// scheduleRun is what the OS scheduler starts: the script, in the workspace folder, in a terminal window if asked.
func (a *App) scheduleRun(ns Namespace) error {
	script, dir := ns.Str("script"), ns.Str("dir")
	if script == "" || dir == "" {
		return Die("om schedule run is started by the scheduler: use om schedule on.")
	}
	if err := os.Chdir(dir); err != nil {
		return Die("%s", err)
	}
	root, ok := a.workspaceRoot()
	if !ok {
		return Die("%s is not a workspace folder any more.", dir)
	}
	wsID, _ := a.wsID(root)
	name := schedName(wsID, script)
	inner := ns.Bool("inner")
	if every := ns.Int("every"); every > 1 && !inner {
		if b, err := os.ReadFile(a.schedStamp(name)); err == nil {
			if last, err := time.Parse(time.RFC3339, strings.TrimSpace(string(b))); err == nil && !scheduledBackupDue(last, a.Now(), every) {
				return nil
			}
		}
		_ = os.WriteFile(a.schedStamp(name), []byte(a.Now().Format(time.RFC3339)+"\n"), 0o600)
	}
	if ns.Str("terminal") != "" && !inner {
		if err := a.scheduleTerminal(ns.Str("terminal"), script, root); err != nil {
			a.Notify.Notify("om scheduled script not run", wsID+"/"+script+": "+err.Error(), "sched-"+name)
			return err
		}
		return nil
	}
	err := a.cmdRun(root, Namespace{"script": script, "args": []string(nil)})
	if err != nil && !inner {
		a.Notify.Notify("om scheduled script failed", wsID+"/"+script+": run `om run "+script+"` in that workspace to see why", "sched-"+name)
	}
	if inner {
		msg := "finished"
		if err != nil {
			msg = "failed"
		}
		fmt.Fprintf(a.Out, "\n\033[36m%s/%s %s. Press Enter to close this window.\033[0m ", wsID, script, msg)
		_, _ = a.In.ReadString('\n')
	}
	return err
}

// terminalExec is the argument that makes a terminal run the command that follows; -e for the rest.
var terminalExec = map[string][]string{
	"xdg-terminal-exec": {}, "gnome-terminal": {"--"}, "ptyxis": {"--"}, "kgx": {"--"}, "wezterm": {"start", "--"}, "xfce4-terminal": {"-x"},
}

// terminalCommand is the terminal program and the argument that makes it run a command; nil when there is none.
// A name or path is that program. "auto" asks the system, in the order it is configured: $TERMINAL (the user's own
// choice), xdg-terminal-exec (the freedesktop default-terminal tool, which takes the command as it is),
// x-terminal-emulator (the distribution's alternative), and only then the usual terminals, first installed first.
func (a *App) terminalCommand(want string) []string {
	var cands []string
	if want != "auto" {
		cands = []string{want}
	} else {
		if t := strings.TrimSpace(a.Getenv("TERMINAL")); t != "" && !strings.ContainsAny(t, " \t") {
			cands = append(cands, t)
		}
		cands = append(cands, "xdg-terminal-exec", "x-terminal-emulator", "kitty", "foot", "konsole", "alacritty", "gnome-terminal", "xterm")
	}
	for _, c := range cands {
		p, err := a.LookPath(c)
		if err != nil {
			continue
		}
		flag, ok := terminalExec[filepath.Base(c)]
		if !ok {
			flag = []string{"-e"}
		}
		return append([]string{p}, flag...)
	}
	return nil
}

// desktopEnv says whether a graphical session can be reached and the variables that name it. nil, true: this process
// already has them (a timer started in the session); a unit started early may not, so the sockets are looked for.
func (a *App) desktopEnv() ([]string, bool) {
	if a.Getenv("WAYLAND_DISPLAY") != "" || a.Getenv("DISPLAY") != "" {
		return nil, true
	}
	runtime := a.Getenv("XDG_RUNTIME_DIR")
	if runtime == "" {
		runtime = fmt.Sprintf("/run/user/%d", os.Getuid())
	}
	if ents, err := os.ReadDir(runtime); err == nil {
		for _, e := range ents {
			if n := e.Name(); strings.HasPrefix(n, "wayland-") && !strings.HasSuffix(n, ".lock") {
				return []string{"WAYLAND_DISPLAY=" + n, "XDG_RUNTIME_DIR=" + runtime}, true
			}
		}
	}
	if ents, err := os.ReadDir("/tmp/.X11-unix"); err == nil {
		for _, e := range ents {
			if n := e.Name(); strings.HasPrefix(n, "X") {
				return []string{"DISPLAY=:" + strings.TrimPrefix(n, "X")}, true
			}
		}
	}
	return nil, false
}

// scheduleTerminal opens the script in a terminal window, waiting up to 5 minutes for a desktop session.
func (a *App) scheduleTerminal(terminal, script, root string) error {
	inner := []string{a.Exe, "schedule", "run", script, "--dir", root, "--inner"}
	var cmd []string
	if a.GOOS == "windows" {
		cmd = append([]string{"cmd", "/c", "start", "om scheduled script", "/wait"}, inner...)
	} else {
		term := a.terminalCommand(terminal)
		if term == nil {
			return Die("no terminal program found (%s).", terminal)
		}
		var env []string
		ready := false
		for i := 0; i < 30; i++ {
			if env, ready = a.desktopEnv(); ready {
				break
			}
			a.Sleep(10 * time.Second)
		}
		if !ready {
			return Die("no desktop session after 5 minutes: skipped.")
		}
		if len(env) > 0 {
			cmd = append([]string{"env"}, env...)
		}
		cmd = append(append(cmd, term...), inner...)
	}
	if r := a.Run(cmd); r.Code != 0 {
		return Die("the terminal, or the script in it, ended with status %d.", r.Code)
	}
	return nil
}
