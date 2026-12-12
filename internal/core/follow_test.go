package core

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Chitakasa/om/internal/egress"
	"github.com/Chitakasa/om/internal/engine"
	"github.com/Chitakasa/om/internal/firewall"
	"github.com/Chitakasa/om/internal/netdetect"
	"github.com/Chitakasa/om/internal/registry"
	"github.com/Chitakasa/om/internal/settings"
	"github.com/Chitakasa/om/internal/state"
	"github.com/Chitakasa/om/internal/stream"
)

func TestProgramMarkFollowsTheCoreFiles(t *testing.T) {
	c := &Core{}
	c.D.Core = t.TempDir()
	os.WriteFile(filepath.Join(c.D.Core, "compose.yml"), []byte("a"), 0o644)
	one, err := c.programMark()
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(c.D.Core, "compose.yml"), []byte("b"), 0o644)
	if two, _ := c.programMark(); two == one {
		t.Error("a changed file kept the mark")
	}
}

// A new binary whose core files are the same can still render settings differently (a default folder that moved), so
// Follow runs compose up, which recreates only what changed: never --force-recreate, never on a stopped core.
func TestFollowAppliesSettingsWithoutRecreatingEverything(t *testing.T) {
	base := t.TempDir()
	t.Setenv("OM_HOME", filepath.Join(base, "home"))
	t.Setenv("OM_STATE_DIR", filepath.Join(base, "state"))
	t.Setenv("OM_CONFIG_DIR", filepath.Join(base, "config"))
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(base, "run"))
	d := state.NewDirs()
	d.Core, d.Embedded = filepath.Join(base, "core"), true
	os.MkdirAll(d.Core, 0o755)
	os.WriteFile(filepath.Join(d.Core, "compose.yml"), []byte("a"), 0o644)
	os.MkdirAll(filepath.Join(d.State, "bin"), 0o755)
	os.WriteFile(filepath.Join(d.State, "bin", DashboardBinName), []byte("om"), 0o755)
	running, composed := true, []string{}
	run := func(cmd []string) state.Result {
		k := strings.Join(cmd, " ")
		switch {
		case strings.Contains(k, "inspect") && strings.Contains(k, "Running"):
			return state.Result{Stdout: map[bool]string{true: "true\n", false: "false\n"}[running]}
		case strings.Contains(k, "podman info"):
			return state.Result{Stdout: "true|/run/podman.sock|false\n"}
		}
		return state.Result{}
	}
	reg := registry.New(d)
	eng := engine.New(reg)
	eng.OS, eng.Run, eng.Getenv = "linux", run, func(string) string { return "" }
	eng.LookPath = func(n string) (string, error) { return "/usr/bin/" + n, nil }
	eg := egress.New(d)
	eg.Run = run
	det := &netdetect.Detector{OS: "linux", Run: run, ResolvConf: "/nonexistent", Hostname: func() (string, error) { return "box", nil },
		PTR: func(string, string, time.Duration) string { return "" }, IsLocal: func(string) bool { return true }}
	c := &Core{D: d, Reg: reg, Eng: eng, Egress: eg, Det: det, Run: run, Out: io.Discard, GOOS: "darwin",
		Stream:   &stream.Stream{D: d, Eng: eng, Run: run, LookPath: func(string) (string, error) { return "", os.ErrNotExist }},
		FW:       firewall.New(d, reg, "darwin"),
		Settings: func() settings.Settings { s, _ := settings.Load(d); return s },
		RunDir: func(cmd []string, _ string) state.Result {
			composed = append(composed, strings.Join(cmd, " "))
			return state.Result{}
		},
		DashboardBinary: func() (string, error) { return filepath.Join(d.State, "bin", DashboardBinName), nil },
		Now:             time.Now, Sleep: func(time.Duration) {}, Hostname: func() string { return "box" }, ProcRoot: "/proc"}
	c.FW.Run = run
	c.rememberProgram()
	if _, err := c.Follow("podman"); err != nil {
		t.Fatal(err)
	}
	ups := strings.Join(composed, "\n")
	if !strings.Contains(ups, " up -d") || strings.Contains(ups, "--force-recreate") {
		t.Errorf("compose: %q", ups)
	}
	composed, running = nil, false
	if _, err := c.Follow("podman"); err != nil || len(composed) != 0 {
		t.Errorf("a core that is down was started: %v %v", composed, err)
	}
}

// A core that is about to be recreated says so first, and says nothing when its files did not change.
// followCore is a core whose compose calls are written to out, and whose dry run answers dry.
func followCore(t *testing.T, out *strings.Builder, dry string) *Core {
	base := t.TempDir()
	t.Setenv("OM_HOME", filepath.Join(base, "home"))
	t.Setenv("OM_STATE_DIR", filepath.Join(base, "state"))
	t.Setenv("OM_CONFIG_DIR", filepath.Join(base, "config"))
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(base, "run"))
	d := state.NewDirs()
	d.Core, d.Embedded = filepath.Join(base, "core"), true
	os.MkdirAll(d.Core, 0o755)
	os.WriteFile(filepath.Join(d.Core, "compose.yml"), []byte("a"), 0o644)
	os.MkdirAll(filepath.Join(d.State, "bin"), 0o755)
	os.WriteFile(filepath.Join(d.State, "bin", DashboardBinName), []byte("om"), 0o755)
	run := func(cmd []string) state.Result {
		k := strings.Join(cmd, " ")
		switch {
		case strings.Contains(k, "inspect") && strings.Contains(k, "Running"):
			return state.Result{Stdout: "true\n"}
		case strings.Contains(k, "podman info"):
			return state.Result{Stdout: "true|/run/podman.sock|false\n"}
		}
		return state.Result{}
	}
	reg := registry.New(d)
	eng := engine.New(reg)
	eng.OS, eng.Run, eng.Getenv = "linux", run, func(string) string { return "" }
	eng.LookPath = func(n string) (string, error) { return "/usr/bin/" + n, nil }
	eg := egress.New(d)
	eg.Run = run
	det := &netdetect.Detector{OS: "linux", Run: run, ResolvConf: "/nonexistent", Hostname: func() (string, error) { return "box", nil },
		PTR: func(string, string, time.Duration) string { return "" }, IsLocal: func(string) bool { return true }}
	c := &Core{D: d, Reg: reg, Eng: eng, Egress: eg, Det: det, Run: run, Out: out, GOOS: "darwin",
		Stream:   &stream.Stream{D: d, Eng: eng, Run: run, LookPath: func(string) (string, error) { return "", os.ErrNotExist }},
		FW:       firewall.New(d, reg, "darwin"),
		Settings: func() settings.Settings { s, _ := settings.Load(d); return s },
		RunDir: func(cmd []string, _ string) state.Result {
			out.WriteString("[compose " + strings.Join(cmd, " ") + "]\n")
			if strings.Contains(strings.Join(cmd, " "), "--dry-run") {
				return state.Result{Stdout: dry}
			}
			return state.Result{}
		},
		DashboardBinary: func() (string, error) { return filepath.Join(d.State, "bin", DashboardBinName), nil },
		Now:             time.Now, Sleep: func(time.Duration) {}, Hostname: func() string { return "box" }, ProcRoot: "/proc"}
	c.FW.Run = run
	return c
}

func TestFollowWarnsBeforeItRecreatesTheCore(t *testing.T) {
	var out strings.Builder
	c := followCore(t, &out, "")
	d := c.D
	c.rememberProgram()
	c.rememberProgram()
	if _, err := c.Follow("podman"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "restarting the core now") {
		t.Errorf("warned although the core's files did not change:\n%s", out.String())
	}
	out.Reset()
	os.WriteFile(filepath.Join(d.Core, "compose.yml"), []byte("b"), 0o644)
	if _, err := c.Follow("podman"); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	warn, up := strings.Index(s, "restarting the core now"), strings.Index(s, "--force-recreate")
	if warn < 0 || up < 0 || warn > up {
		t.Errorf("the warning must come before the recreate (warning at %d, recreate at %d):\n%s", warn, up, s)
	}
}

func TestFollowNamesWhatComposeWouldRecreateBeforeItDoes(t *testing.T) {
	var out strings.Builder
	c := followCore(t, &out, " Container om_dashboard Running \n Container om_caddy Recreate \n Container om_router Recreate \n")
	c.rememberProgram()
	if _, err := c.Follow("podman"); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	warn, up := strings.Index(s, "settings change om_caddy, om_router"), strings.LastIndex(s, "up -d --remove-orphans]")
	if warn < 0 || strings.Index(s, "--dry-run") > warn || up < warn {
		t.Errorf("the warning must name the containers and come after the dry run and before the real up:\n%s", s)
	}
	out.Reset()
	c = followCore(t, &out, " Container om_caddy Running \n")
	c.rememberProgram()
	if _, err := c.Follow("podman"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "settings change") {
		t.Errorf("warned although compose would recreate nothing:\n%s", out.String())
	}
}

// A second core (OM_CORE_PREFIX) is its own compose project. In one project, `up --remove-orphans` of either core
// removed the other core's containers (found on a real engine, 2026-12-12). The first core keeps the project it always had.
func TestASecondCoreIsItsOwnComposeProject(t *testing.T) {
	var out strings.Builder
	c := followCore(t, &out, "")
	was := state.CorePrefix
	defer func() { state.CorePrefix = was }()
	state.CorePrefix = "om"
	first, err := c.CoreCompose("podman", "up")
	if err != nil {
		t.Fatal(err)
	}
	state.CorePrefix = "omx"
	second, err := c.CoreCompose("podman", "up")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(first, " "), " -p ") {
		t.Errorf("the first core must keep its project name: %v", first)
	}
	if i := strings.Index(strings.Join(second, " "), " -p omx_core "); i < 0 {
		t.Errorf("the second core must have its own project: %v", second)
	}
}
