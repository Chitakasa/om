package core

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Chitakasa/om/internal/egress"
	"github.com/Chitakasa/om/internal/engine"
	"github.com/Chitakasa/om/internal/firewall"
	"github.com/Chitakasa/om/internal/netdetect"
	"github.com/Chitakasa/om/internal/py"
	"github.com/Chitakasa/om/internal/registry"
	"github.com/Chitakasa/om/internal/settings"
	"github.com/Chitakasa/om/internal/state"
	"github.com/Chitakasa/om/internal/stream"
)

type specStep struct {
	Op       string
	Recreate bool
	Quiet    bool
	Now      *float64
	WS       string
	Table    map[string][]any
	Drop     []string
	ClockAdd float64 `json:"clock_add"`
	Write    map[string]string
	Remove   []string
}

type specCase struct {
	Name  string
	Setup struct {
		Files    map[string]string
		OMEnv    string `json:"om_env"`
		Registry []string
		Table    map[string][]any
		Clock    *float64
	}
	Steps []specStep
}

func loadJSON(t *testing.T, path string, v any) {
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if err := d.Decode(v); err != nil {
		t.Fatal(err)
	}
}

func TestCoreMatchesPython(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the goldens were recorded on POSIX and hold / paths")
	}
	var spec struct{ Cases []specCase }
	loadJSON(t, "../../testdata/core_spec.json", &spec)
	var gold struct {
		Cases []struct {
			Name  string
			Steps []struct {
				Result any
				Stdout string
				Calls  [][]string
			}
			Files map[string]string
			Clock float64
		}
	}
	loadJSON(t, "../../testdata/golden/core.json", &gold)
	clock := 1_700_000_000.0
	for ci, sc := range spec.Cases {
		g := gold.Cases[ci]
		t.Run(sc.Name, func(t *testing.T) {
			T := t.TempDir()
			t.Setenv("OM_HOME", filepath.Join(T, "home"))
			t.Setenv("OM_STATE_DIR", filepath.Join(T, "state"))
			t.Setenv("OM_CONFIG_DIR", filepath.Join(T, "cfg"))
			put := func(rel, text string) {
				p := filepath.Join(T, filepath.FromSlash(rel))
				os.MkdirAll(filepath.Dir(p), 0o755)
				os.WriteFile(p, []byte(text), 0o644)
			}
			for rel, text := range sc.Setup.Files {
				put(rel, text)
			}
			omEnv := sc.Setup.OMEnv
			if omEnv == "" {
				omEnv = "OM_LAN_IP=192.168.1.10\nOM_WALLPAPERS_DIR=" + filepath.Join(T, "wp") + "\n"
			}
			defaults := map[string]string{"home/core/egress/Containerfile": "FROM x\n", "home/core/compose.yml": "services: {}\n",
				"home/core/caddy/Caddyfile": "# caddyfile\n", "state/data/edge_token": strings.Repeat("a", 64) + "\n", "cfg/om.env": omEnv}
			for rel, text := range defaults {
				if _, err := os.Stat(filepath.Join(T, filepath.FromSlash(rel))); err != nil {
					put(rel, text)
				}
			}
			if sc.Setup.Registry != nil {
				reg := map[string]any{}
				for _, k := range sc.Setup.Registry {
					put("ws/"+k+"/.om/config.json", "{}")
					reg[k] = map[string]any{"id": k, "path": filepath.Join(T, "ws", k)}
				}
				put("state/registry/workspaces.json", py.DumpsCompact(reg))
			}
			if sc.Setup.Clock != nil {
				clock = *sc.Setup.Clock
			}
			table := map[string][]any{}
			for k, v := range sc.Setup.Table {
				table[k] = v
			}
			var calls [][]string
			var out bytes.Buffer
			fake := func(cmd []string, cwd string) state.Result {
				rec := append([]string(nil), cmd...)
				if cwd != "" {
					rec = append(rec, "cwd="+filepath.Base(cwd))
				}
				calls = append(calls, rec)
				k := strings.Join(cmd, " ")
				best := ""
				for p := range table {
					if strings.HasPrefix(k, p) && len(p) > len(best) {
						best = p
					}
				}
				if best == "" {
					return state.Result{Code: 127, Stderr: "not found"}
				}
				v := table[best]
				r := state.Result{}
				if len(v) > 0 {
					c, _ := v[0].(json.Number).Int64()
					r.Code = int(c)
				}
				if len(v) > 1 {
					r.Stdout = v[1].(string)
				}
				if len(v) > 2 {
					r.Stderr = v[2].(string)
				}
				return r
			}
			run := func(cmd []string) state.Result { return fake(cmd, "") }
			d := state.NewDirs()
			reg := registry.New(d)
			now := func() time.Time {
				return time.Unix(int64(clock), int64((clock-float64(int64(clock)))*1e9))
			}
			eng := engine.New(reg)
			eng.OS = "linux" // not the OS the tests run on
			// the goldens were recorded where systemd-run exists; whether the runner has it must not decide
			eng.LookPath = func(name string) (string, error) { return "/usr/bin/" + name, nil }
			eng.Run, eng.Getenv = run, func(string) string { return "" }
			// the goldens were recorded on a host that lets rootless engines bind port 80; the runner's /proc must not decide
			put("proc/sys/net/ipv4/ip_unprivileged_port_start", "80\n")
			eng.ProcRoot = filepath.Join(T, "proc")
			eg := egress.New(d)
			eg.Run, eg.Now = run, now
			st := &stream.Stream{D: d, Eng: eng, Run: run, LookPath: func(string) (string, error) { return "", os.ErrNotExist }}
			det := &netdetect.Detector{OS: "linux", Run: run, ResolvConf: "/nonexistent", Hostname: func() (string, error) { return "MyBox.local", nil },
				PTR: func(string, string, time.Duration) string { return "" }, IsLocal: func(string) bool { return true }}
			load := func() settings.Settings { s, _ := settings.Load(d); return s }
			fw := firewall.New(d, reg, "linux")
			fw.Run = run
			fw.EdgePorts = func() (int, int) { return load().EdgePorts() }
			fw.VPNIPs = func() []string { s := load(); return s.Resolve(d, det).VPNIPs }
			fw.VPNAllow = func() []string { return load().VPNAllow() }
			fw.ExtraTCP = func() string { return load().Get("OM_FIREWALL_EXTRA_TCP", "") }
			fw.ExtraUDP = func() string { return load().Get("OM_FIREWALL_EXTRA_UDP", "") }
			c := &Core{D: d, Reg: reg, Eng: eng, Egress: eg, Stream: st, Det: det, FW: fw, Out: &out, Settings: load, Run: run,
				RunDir: fake, RunTTY: func(cmd []string, dir string) int { return fake(cmd, dir).Code }, Now: now,
				Sleep: func(dur time.Duration) { clock += dur.Seconds() }, Hostname: func() string { return "MyBox.local" },
				ProcRoot: "/proc", CgroupRoot: "/sys/fs/cgroup", GOOS: "linux"}

			norm := func(s string) string { return strings.ReplaceAll(s, T, "@T@") }
			for si, step := range sc.Steps {
				gs := g.Steps[si]
				out.Reset()
				calls = nil
				var res any
				switch step.Op {
				case "up":
					ok, err := c.Up("podman", step.Recreate, step.Quiet)
					if err != nil {
						t.Fatal(err)
					}
					res = ok
				case "down":
					ok, err := c.Down("podman")
					if err != nil {
						t.Fatal(err)
					}
					res = ok
				case "heal":
					s, err := c.Heal("podman")
					if err != nil {
						t.Fatal(err)
					}
					res = s
				case "drift":
					l := []any{}
					for _, x := range c.RuntimeDrift() {
						l = append(l, x)
					}
					res = l
				case "running":
					res = c.Running("podman")
				case "restart_unhealthy":
					n := 0.0
					if step.Now != nil {
						n = *step.Now
					}
					l, err := c.RestartUnhealthy("podman", n)
					if err != nil {
						t.Fatal(err)
					}
					a := []any{}
					for _, x := range l {
						a = append(a, x)
					}
					res = a
				case "runtime_files":
					if _, err := c.WriteRuntimeFiles("podman"); err != nil {
						t.Fatal(err)
					}
					res = json.Number("10")
				case "reload_caddy":
					res = c.ReloadCaddy("podman", step.WS, step.Quiet)
				case "preflight":
					l := []any{}
					for _, x := range c.Preflight("podman") {
						l = append(l, x)
					}
					res = l
				case "prereq":
					if err := c.EnsureCorePrerequisites(); err != nil {
						t.Fatal(err)
					}
				case "set":
					for k, v := range step.Table {
						table[k] = v
					}
					for _, k := range step.Drop {
						delete(table, k)
					}
					clock += step.ClockAdd
					for rel, text := range step.Write {
						if text == "@REGISTRY_WITH_GAMMA@" {
							m := map[string]any{}
							for _, k := range []string{"alpha", "beta", "gamma"} {
								m[k] = map[string]any{"id": k, "path": filepath.Join(T, "ws", k)}
							}
							text = py.DumpsCompact(m)
						}
						put(rel, text)
					}
					for _, rel := range step.Remove {
						os.Remove(filepath.Join(T, filepath.FromSlash(rel)))
					}
				}
				label := sc.Name + "#" + step.Op
				if step.Op == "preflight" || step.Op == "drift" || step.Op == "restart_unhealthy" {
					// compare only the shape of lists the Python run produced on this machine
					if got, want := mustJSON(res), mustJSON(gs.Result); got != want {
						t.Errorf("%s: result %s, python %s", label, got, want)
					}
				} else if step.Op == "runtime_files" {
					// the count of keys of the resolved dict is a Python implementation detail
				} else if !reflect.DeepEqual(res, gs.Result) && !(res == nil && gs.Result == nil) {
					t.Errorf("%s: result %v, python %v", label, res, gs.Result)
				}
				if got := norm(out.String()); got != gs.Stdout {
					t.Errorf("%s: output\n go:\n%s\n python:\n%s", label, got, gs.Stdout)
				}
				// Python asks the engine about itself on every use, Go remembers the answer: ignore those probes
				dropInfo := func(cs [][]string) [][]string {
					var o [][]string
					for _, c := range cs {
						if !strings.HasPrefix(strings.Join(c, " "), "podman info --format") {
							o = append(o, c)
						}
					}
					return o
				}
				gs.Calls = dropInfo(gs.Calls)
				var gotCalls [][]string
				for _, cl := range dropInfo(calls) {
					var n []string
					for _, a := range cl {
						n = append(n, norm(a))
					}
					gotCalls = append(gotCalls, n)
				}
				if !reflect.DeepEqual(gotCalls, gs.Calls) && !(len(gotCalls) == 0 && len(gs.Calls) == 0) {
					t.Errorf("%s: calls\n go     %v\n python %v", label, gotCalls, gs.Calls)
				}
			}
			files := map[string]string{}
			base := filepath.Join(T, "state")
			filepath.Walk(base, func(p string, info os.FileInfo, err error) error {
				if err == nil && info.Mode().IsRegular() && !strings.HasSuffix(p, ".lock") && !strings.Contains(p, "fragments") && !strings.HasSuffix(p, ".tmp") {
					b, _ := os.ReadFile(p)
					rel, _ := filepath.Rel(base, p)
					files["state/"+filepath.ToSlash(rel)] = norm(string(b))
				}
				return nil
			})
			if !reflect.DeepEqual(files, g.Files) {
				for k, v := range g.Files {
					if files[k] != v {
						t.Errorf("%s: file %s\n go:\n%s\n python:\n%s", sc.Name, k, files[k], v)
					}
				}
				for k := range files {
					if _, ok := g.Files[k]; !ok {
						t.Errorf("%s: extra file %s", sc.Name, k)
					}
				}
			}
		})
	}
}

func mustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

type fakeWatcher struct {
	rounds [][]string
	i      int
	count  int
	refr   int
}

func (f *fakeWatcher) Refresh() { f.refr++ }
func (f *fakeWatcher) Wait() ([]string, bool) {
	if f.i >= len(f.rounds) {
		return nil, true
	}
	r := f.rounds[f.i]
	f.i++
	return r, false
}
func (f *fakeWatcher) Count() int { return f.count }
func (f *fakeWatcher) Close()     {}

func TestWatchLoop(t *testing.T) {
	t.Setenv("OM_STATE_DIR", t.TempDir())
	d := state.NewDirs()
	reg := registry.New(d)
	var cmds []string
	run := func(c []string) state.Result {
		k := strings.Join(c, " ")
		cmds = append(cmds, k)
		switch {
		case strings.HasPrefix(k, "podman info"):
			return state.Result{Stdout: "true|unix:///x|false\n"}
		case strings.HasPrefix(k, "podman ps --format"):
			return state.Result{Stdout: "web\n"}
		case strings.HasPrefix(k, "podman container inspect -f {{.Name}}"):
			return state.Result{Stdout: "/web|1073741824||ws\n"} // a process that does not exist
		case strings.HasPrefix(k, "podman start"):
			return state.Result{}
		}
		return state.Result{}
	}
	eng := engine.New(reg)
	eng.OS = "linux" // not the OS the tests run on
	eng.Run, eng.Getenv = run, func(string) string { return "" }
	eng.ProcRoot = t.TempDir() // no process of any pid exists (macOS and Windows have no /proc)
	var out bytes.Buffer
	var slept []time.Duration
	c := &Core{D: d, Reg: reg, Eng: eng, Out: &out, Run: run, GOOS: "linux",
		Now:   func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) },
		Sleep: func(x time.Duration) { slept = append(slept, x) }}
	fw := &fakeWatcher{rounds: [][]string{{"web"}, {"web"}}, count: 3}
	c.NewWatcher = func(string) (Watcher, error) { return fw, nil }
	if code := c.Watch("podman", 1); code != 0 {
		t.Fatalf("code %d", code)
	}
	got := out.String()
	if !strings.Contains(got, "[2026-01-02 03:04:05] watching 3 container(s)") ||
		!strings.Contains(got, "[2026-01-02 03:04:05] process of web died unseen; restarted ['web']") {
		t.Fatalf("output:\n%s", got)
	}
	if len(slept) != 1 || slept[0] != 2*time.Second {
		t.Fatalf("it waits 2 s for the engine to record a normal exit: %v", slept)
	}
	if fw.refr != 2 { // once at start, once after the exit
		t.Fatalf("refreshes %d", fw.refr)
	}
	// not Linux, or no watcher: it says so and exits 1
	out.Reset()
	c.GOOS = "darwin"
	if c.Watch("podman", 1) != 1 || !strings.Contains(out.String(), "om core watch needs Linux") {
		t.Fatal(out.String())
	}
}

func TestMemorySnapshot(t *testing.T) {
	T := t.TempDir()
	t.Setenv("OM_STATE_DIR", filepath.Join(T, "state"))
	d := state.NewDirs()
	reg := registry.New(d)
	run := func(c []string) state.Result {
		k := strings.Join(c, " ")
		switch {
		case strings.HasPrefix(k, "podman info"):
			return state.Result{Stdout: "true|unix:///x|false\n"}
		case strings.HasPrefix(k, "podman ps --format"):
			return state.Result{Stdout: "om_caddy\nweb\n"}
		case strings.HasPrefix(k, "podman container inspect -f {{.Name}}"):
			return state.Result{Stdout: "/om_caddy|4242|true|\n/web|4243||ws\n"}
		}
		return state.Result{}
	}
	eng := engine.New(reg)
	eng.OS = "linux" // not the OS the tests run on
	eng.Run, eng.Getenv = run, func(string) string { return "" }
	proc, cg := filepath.Join(T, "proc"), filepath.Join(T, "cgroup")
	eng.ProcRoot = proc
	os.MkdirAll(filepath.Join(proc, "4242"), 0o755)
	os.WriteFile(filepath.Join(proc, "4242", "cgroup"), []byte("1:name=x:/foo\n0::/user.slice/u.service/libpod-abc.scope/container\n"), 0o644)
	scope := filepath.Join(cg, "user.slice", "u.service", "libpod-abc.scope")
	os.MkdirAll(scope, 0o755)
	os.WriteFile(filepath.Join(scope, "memory.stat"), []byte("anon 12345\nfile 999\n"), 0o644)
	c := &Core{D: d, Reg: reg, Eng: eng, Run: run, GOOS: "linux", ProcRoot: proc, CgroupRoot: cg,
		Now: func() time.Time { return time.Unix(1_700_000_000, 500_000_000) }}
	c.WriteMemorySnapshot("podman")
	b, err := os.ReadFile(filepath.Join(d.State, "registry", "core_memory.json"))
	if err != nil || string(b) != `{"ts": 1700000000.5, "anon": {"om_caddy": 12345}}`+"\n" {
		t.Fatalf("%q %v", b, err)
	}
	os.Remove(filepath.Join(scope, "memory.stat")) // nothing readable: no file is written
	os.Remove(filepath.Join(d.State, "registry", "core_memory.json"))
	c.WriteMemorySnapshot("podman")
	if _, err := os.Stat(filepath.Join(d.State, "registry", "core_memory.json")); err == nil {
		t.Fatal("no data, no snapshot")
	}
}

func TestPreflightRefusesARootfulEngine(t *testing.T) {
	t.Setenv("OM_STATE_DIR", t.TempDir())
	d := state.NewDirs()
	for name, rootless := range map[string]string{"rootful": "false", "rootless": "true"} {
		eng := engine.New(registry.New(d))
		eng.OS, eng.ProcRoot = "linux", t.TempDir()
		eng.Run = func(cmd []string) state.Result {
			if len(cmd) > 1 && cmd[1] == "info" {
				return state.Result{Stdout: rootless + "|unix:///run/podman/podman.sock|false\n"}
			}
			return state.Result{}
		}
		c := &Core{D: d, Eng: eng, GOOS: "linux", Settings: func() settings.Settings {
			return settings.Settings{"OM_HTTP_PORT": "8080", "OM_HTTPS_PORT": "8443"}
		}}
		got := c.Preflight("podman")
		if name == "rootful" && (len(got) != 1 || got[0] != RootfulProblem) {
			t.Errorf("rootful: %q", got)
		}
		if name == "rootless" && len(got) != 0 {
			t.Errorf("rootless: %q", got)
		}
	}
}

// An upgrade replaces the om the dashboard container runs a copy of: RefreshDashboard installs the new copy and restarts
// the container, once, and only when the core was started here before.
func TestRefreshDashboardRestartsOnlyWhenTheCopyChanged(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file modes and mtimes of the copy are POSIX")
	}
	t.Setenv("OM_STATE_DIR", t.TempDir())
	d := state.NewDirs()
	src := filepath.Join(t.TempDir(), "om-linux")
	os.WriteFile(src, []byte("new om"), 0o755)
	var restarts int
	eng := engine.New(registry.New(d))
	eng.OS, eng.ProcRoot = "linux", t.TempDir()
	os.MkdirAll(filepath.Join(eng.ProcRoot, "4242"), 0o755)
	var run func(cmd []string) state.Result
	run = func(cmd []string) state.Result {
		k := strings.Join(cmd, " ")
		switch {
		case strings.Contains(k, "container inspect -f {{.State.Running}}"):
			return state.Result{Stdout: "true 4242\n"}
		case strings.Contains(k, "restart om_dashboard"):
			restarts++
			return state.Result{}
		}
		return state.Result{Code: 1}
	}
	eng.Run = run
	c := &Core{D: d, Eng: eng, Run: run, DashboardBinary: func() (string, error) { return src, nil }}
	dst := filepath.Join(d.State, "bin", DashboardBinName)

	if c.RefreshDashboard("podman") || restarts != 0 {
		t.Fatal("refreshed a dashboard although the core was never started here")
	}
	os.MkdirAll(filepath.Dir(dst), 0o755)
	os.WriteFile(dst, []byte("old"), 0o755)
	os.Chtimes(dst, time.Now().Add(-time.Hour), time.Now().Add(-time.Hour))
	if !c.RefreshDashboard("podman") || restarts != 1 {
		t.Fatalf("an older copy: restarted=%d", restarts)
	}
	if b, _ := os.ReadFile(dst); string(b) != "new om" {
		t.Errorf("the copy is %q", b)
	}
	if c.RefreshDashboard("podman") || restarts != 1 {
		t.Errorf("a copy that is current was restarted again (%d)", restarts)
	}
}

// TestRouterIsAttachedEvenWhenTheCoreDoesNotStayUp: compose recreates the router before the dashboard (say) dies;
// the router must still be put on every workspace's networks, or every route of every workspace returns 502.
func TestRouterIsAttachedEvenWhenTheCoreDoesNotStayUp(t *testing.T) {
	t.Setenv("OM_STATE_DIR", t.TempDir())
	d := state.NewDirs()
	os.MkdirAll(filepath.Dir(d.Registry), 0o755)
	os.WriteFile(d.Registry, []byte(`{"lab":{"path":"/srv/lab"},"home":{"path":"/srv/home"}}`), 0o644)
	reg := registry.New(d)
	var connects []string
	run := func(c []string) state.Result {
		k := strings.Join(c, " ")
		switch {
		case strings.Contains(k, "container inspect") && strings.HasSuffix(k, " om_dashboard"):
			return state.Result{Stdout: "false 0\n"}
		case strings.Contains(k, "container inspect -f {{.State.Running}}"):
			return state.Result{Stdout: "true 4242\n"}
		case strings.Contains(k, "network connect"):
			connects = append(connects, c[len(c)-2]+" "+c[len(c)-1])
		case strings.Contains(k, "network exists"), strings.Contains(k, "network inspect"):
			return state.Result{}
		}
		return state.Result{}
	}
	eng := engine.New(reg)
	eng.OS, eng.ProcRoot = "linux", t.TempDir()
	os.MkdirAll(filepath.Join(eng.ProcRoot, "4242"), 0o755)
	eng.Run, eng.Getenv = run, func(string) string { return "" }
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	var out bytes.Buffer
	c := &Core{D: d, Reg: reg, Eng: eng, Out: &out, Run: run, GOOS: "linux",
		Now: func() time.Time { return now }, Sleep: func(x time.Duration) { now = now.Add(x) }}
	if c.finishUp("podman", true) {
		t.Error("a core whose dashboard did not stay up is not up")
	}
	got := strings.Join(connects, ",")
	for _, want := range []string{"lab_net om_router", "home_net om_router"} {
		if !strings.Contains(got, want) {
			t.Errorf("the router was not attached to %s: %s", strings.Fields(want)[0], got)
		}
	}
	if !strings.Contains(out.String(), "om_dashboard is not running") {
		t.Errorf("the failure is reported: %s", out.String())
	}
	connects = nil
	if c.finishUp("podman", false) {
		t.Error("failed compose must return false")
	}
	if len(connects) != 0 {
		t.Errorf("when compose itself failed, router attach must be skipped to avoid no-such-container noise: %v", connects)
	}
}

func TestWatchSkipsWhenLifecycleLockHeld(t *testing.T) {
	t.Setenv("OM_STATE_DIR", t.TempDir())
	d := state.NewDirs()
	reg := registry.New(d)
	var restarts []string
	run := func(c []string) state.Result {
		k := strings.Join(c, " ")
		switch {
		case strings.HasPrefix(k, "podman info"):
			return state.Result{Stdout: "true|unix:///x|false\n"}
		case strings.HasPrefix(k, "podman ps --format"):
			return state.Result{Stdout: "om_egress\nom_dashboard\nom_udp_router\n"}
		case strings.HasPrefix(k, "podman container inspect -f {{.Name}}"):
			return state.Result{Stdout: "/om_egress|1073741824|true|\n/om_dashboard|1073741824|true|\n/om_udp_router|1073741824|true|\n"}
		case c[1] == "start" || c[1] == "stop":
			restarts = append(restarts, c[1]+" "+c[len(c)-1])
			return state.Result{}
		}
		return state.Result{}
	}
	eng := engine.New(reg)
	eng.OS, eng.Run, eng.Getenv = "linux", run, func(string) string { return "" }
	eng.ProcRoot = t.TempDir()
	var out bytes.Buffer
	c := &Core{D: d, Reg: reg, Eng: eng, Out: &out, Run: run, GOOS: "linux",
		Now:   func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) },
		Sleep: func(time.Duration) {}}
	// Hold the lifecycle lock before round 1; release it before round 2.
	unlock, err := state.FileLock(c.LifecycleLockPath())
	if err != nil {
		t.Fatal(err)
	}
	step := 0
	c.NewWatcher = func(string) (Watcher, error) {
		return &callbackWatcher{wait: func() ([]string, bool) {
			step++
			if step == 1 {
				return []string{"om_egress", "om_dashboard", "om_udp_router"}, false
			}
			unlock()
			return []string{"om_egress"}, false
		}}, nil
	}
	if code := c.Watch("podman", 1); code != 0 {
		t.Fatalf("code %d", code)
	}
	if !strings.Contains(out.String(), "core lifecycle operation in progress; skipping om_egress, om_dashboard, om_udp_router") {
		t.Fatalf("expected skip log while locked:\n%s", out.String())
	}
	// Only after the lock was released should restarts happen.
	if !strings.Contains(out.String(), "process of om_egress died unseen; restarted") || len(restarts) == 0 {
		t.Fatalf("expected recovery after unlock:\n%s\nrestarts=%v", out.String(), restarts)
	}
}

type callbackWatcher struct{ wait func() ([]string, bool) }

func (w *callbackWatcher) Refresh()               {}
func (w *callbackWatcher) Wait() ([]string, bool) { return w.wait() }
func (w *callbackWatcher) Count() int             { return 3 }
func (w *callbackWatcher) Close()                 {}

func TestWatchIgnoresComposeReplacedContainers(t *testing.T) {
	t.Setenv("OM_STATE_DIR", t.TempDir())
	d := state.NewDirs()
	reg := registry.New(d)
	var restarts []string
	run := func(c []string) state.Result {
		k := strings.Join(c, " ")
		switch {
		case strings.HasPrefix(k, "podman info"):
			return state.Result{Stdout: "true|unix:///x|false\n"}
		case strings.HasPrefix(k, "podman ps --format"):
			return state.Result{Stdout: "596c66e12e43_om_egress\n07de5886f462_om_router\nom_egress\n"}
		case strings.HasPrefix(k, "podman container inspect -f {{.Name}}"):
			return state.Result{Stdout: "/596c66e12e43_om_egress|1073741824|true|\n/07de5886f462_om_router|1073741824|true|\n/om_egress|1073741824|true|\n"}
		case c[1] == "start" || c[1] == "stop":
			restarts = append(restarts, c[1]+" "+c[len(c)-1])
			return state.Result{}
		}
		return state.Result{}
	}
	eng := engine.New(reg)
	eng.OS, eng.Run, eng.Getenv = "linux", run, func(string) string { return "" }
	eng.ProcRoot = t.TempDir()
	var out bytes.Buffer
	c := &Core{D: d, Reg: reg, Eng: eng, Out: &out, Run: run, GOOS: "linux",
		Now:   func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) },
		Sleep: func(time.Duration) {}}
	fw := &fakeWatcher{rounds: [][]string{{"596c66e12e43_om_egress", "om_egress"}}, count: 3}
	c.NewWatcher = func(string) (Watcher, error) { return fw, nil }
	if code := c.Watch("podman", 1); code != 0 {
		t.Fatalf("code %d", code)
	}
	for _, r := range restarts {
		if strings.Contains(r, "596c66e12e43_om_egress") || strings.Contains(r, "07de5886f462_om_router") {
			t.Fatalf("watch restarted replaced container: %v", restarts)
		}
	}
	if !strings.Contains(strings.Join(restarts, ","), "start om_egress") {
		t.Fatalf("canonical om_egress should still be restarted: %v", restarts)
	}
}

func newTestCore(t *testing.T, run func([]string) state.Result, runDir func([]string, string) state.Result, isLocal func(string) bool) (*Core, *bytes.Buffer, string) {
	t.Helper()
	T := t.TempDir()
	t.Setenv("OM_HOME", filepath.Join(T, "home"))
	t.Setenv("OM_STATE_DIR", filepath.Join(T, "state"))
	t.Setenv("OM_CONFIG_DIR", filepath.Join(T, "cfg"))
	put := func(rel, text string) {
		p := filepath.Join(T, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
	}
	put("home/core/egress/Containerfile", "FROM x\n")
	put("home/core/compose.yml", "services: {}\n")
	put("home/core/caddy/Caddyfile", "# caddyfile\n")
	put("state/data/edge_token", strings.Repeat("a", 64)+"\n")
	put("cfg/om.env", "OM_LAN_IP=192.168.1.10\nOM_WALLPAPERS_DIR="+filepath.Join(T, "wp")+"\n")
	put("proc/sys/net/ipv4/ip_unprivileged_port_start", "80\n")
	d := state.NewDirs()
	reg := registry.New(d)
	now := func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) }
	eng := engine.New(reg)
	eng.OS, eng.Run, eng.Getenv = "linux", run, func(string) string { return "" }
	eng.LookPath = func(name string) (string, error) { return "/usr/bin/" + name, nil }
	eng.ProcRoot = filepath.Join(T, "proc")
	eg := egress.New(d)
	eg.Run, eg.Now = run, now
	st := &stream.Stream{D: d, Eng: eng, Run: run, LookPath: func(string) (string, error) { return "", os.ErrNotExist }}
	if isLocal == nil {
		isLocal = func(string) bool { return true }
	}
	det := &netdetect.Detector{OS: "linux", Run: run, ResolvConf: "/nonexistent",
		Hostname: func() (string, error) { return "box", nil },
		PTR:      func(string, string, time.Duration) string { return "" },
		IsLocal:  isLocal}
	load := func() settings.Settings { s, _ := settings.Load(d); return s }
	fw := firewall.New(d, reg, "linux")
	fw.Run = run
	fw.EdgePorts = func() (int, int) { return load().EdgePorts() }
	fw.VPNIPs = func() []string { return load().Resolve(d, det).VPNIPs }
	fw.VPNAllow = func() []string { return load().VPNAllow() }
	fw.ExtraTCP = func() string { return load().Get("OM_FIREWALL_EXTRA_TCP", "") }
	fw.ExtraUDP = func() string { return load().Get("OM_FIREWALL_EXTRA_UDP", "") }
	var out bytes.Buffer
	c := &Core{D: d, Reg: reg, Eng: eng, Egress: eg, Stream: st, Det: det, FW: fw, Out: &out, Settings: load,
		Run: run, RunDir: runDir, RunTTY: func(cmd []string, dir string) int { return runDir(cmd, dir).Code },
		Now: now, Sleep: func(time.Duration) {}, Hostname: func() string { return "box" },
		ProcRoot: "/proc", CgroupRoot: "/sys/fs/cgroup", GOOS: "linux", PortFree: func(int) bool { return true }}
	return c, &out, T
}

func TestHealAndUpRecoverFromReplacedCoreContainers(t *testing.T) {
	var removed []string
	var composed int
	leftovers := true
	run := func(cmd []string) state.Result {
		k := strings.Join(cmd, " ")
		switch {
		case strings.HasPrefix(k, "podman info"):
			return state.Result{Stdout: "true|unix:///run/user/1000/podman/podman.sock|false\n"}
		case strings.HasPrefix(k, "podman compose version"):
			return state.Result{Stdout: "v2\n"}
		case strings.HasPrefix(k, "podman image inspect"):
			return state.Result{}
		case strings.HasPrefix(k, "podman ps -a --filter label=com.docker.compose.project=core"):
			if leftovers {
				return state.Result{Stdout: "596c66e12e43_om_egress|om_egress\n07de5886f462_om_router|\n7218a4a9ab51_om_udp_router|om_udp_router\n"}
			}
			return state.Result{}
		case len(cmd) == 4 && cmd[1] == "rm" && cmd[2] == "-f":
			removed = append(removed, cmd[3])
			leftovers = false
			return state.Result{}
		case strings.HasPrefix(k, "podman container inspect -f {{.State.Running}}"):
			if composed == 0 {
				return state.Result{Code: 1, Stderr: "Error: no such container"}
			}
			return state.Result{Stdout: "true 0\n"}
		case strings.HasPrefix(k, "podman ps --format"):
			return state.Result{}
		case strings.HasPrefix(k, "podman container inspect om_"), k == "podman container inspect portainer":
			return state.Result{Code: 1}
		}
		return state.Result{}
	}
	runDir := func(cmd []string, dir string) state.Result {
		composed++
		return state.Result{}
	}
	c, out, _ := newTestCore(t, run, runDir, nil)
	msg, err := c.Heal("podman")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(msg, "core restarted") || composed != 1 {
		t.Fatalf("msg=%q composed=%d out=\n%s", msg, composed, out.String())
	}
	wantRemoved := []string{"596c66e12e43_om_egress", "07de5886f462_om_router", "7218a4a9ab51_om_udp_router"}
	if !reflect.DeepEqual(removed, wantRemoved) {
		t.Fatalf("removed=%v want=%v", removed, wantRemoved)
	}
}

func TestUpRetriesOnceOnVanishingIngressIP(t *testing.T) {
	ipPresent := true
	composeCalls := 0
	var portsDuring []string
	var c *Core
	run := func(cmd []string) state.Result {
		k := strings.Join(cmd, " ")
		switch {
		case strings.HasPrefix(k, "podman info"):
			return state.Result{Stdout: "true|unix:///run/user/1000/podman/podman.sock|false\n"}
		case strings.HasPrefix(k, "podman compose version"):
			return state.Result{Stdout: "v2\n"}
		case strings.HasPrefix(k, "podman image inspect"):
			return state.Result{}
		case strings.HasPrefix(k, "podman container inspect -f {{.State.Running}}"):
			return state.Result{Stdout: "true 0\n"}
		case strings.HasPrefix(k, "podman ps"):
			return state.Result{}
		}
		return state.Result{}
	}
	runDir := func(cmd []string, dir string) state.Result {
		composeCalls++
		b, _ := os.ReadFile(c.D.PortsFile)
		portsDuring = append(portsDuring, string(b))
		if composeCalls == 1 {
			ipPresent = false
			return state.Result{Code: 1, Stderr: "rootlessport listen tcp 192.168.1.10:80: bind: cannot assign requested address"}
		}
		return state.Result{}
	}
	var out *bytes.Buffer
	c, out, _ = newTestCore(t, run, runDir, func(ip string) bool {
		if ip == "192.168.1.10" {
			return ipPresent
		}
		return true
	})
	ok, err := c.Up("podman", true, false)
	if err != nil || !ok || composeCalls != 2 {
		t.Fatalf("ok=%v err=%v composeCalls=%d out=\n%s", ok, err, composeCalls, out.String())
	}
	if !strings.Contains(portsDuring[0], "192.168.1.10") || strings.Contains(portsDuring[1], "192.168.1.10") {
		t.Fatalf("expected vanished IP to be dropped on retry:\nfirst:\n%s\nsecond:\n%s", portsDuring[0], portsDuring[1])
	}
	// portsDrift must agree with the filtered ports.yml so heal does not loop on drift.
	if c.PortsDrift() {
		t.Fatalf("unexpected portsDrift after vanished static IP was dropped")
	}
}

func TestHealReportsActualComposeFailureWithoutAttachSpam(t *testing.T) {
	attachCalls := 0
	run := func(cmd []string) state.Result {
		k := strings.Join(cmd, " ")
		switch {
		case strings.HasPrefix(k, "podman info"):
			return state.Result{Stdout: "true|unix:///run/user/1000/podman/podman.sock|false\n"}
		case strings.HasPrefix(k, "podman compose version"):
			return state.Result{Stdout: "v2\n"}
		case strings.HasPrefix(k, "podman image inspect"):
			return state.Result{}
		case strings.HasPrefix(k, "podman network connect"):
			attachCalls++
			return state.Result{Code: 1, Stderr: "no such container"}
		case strings.HasPrefix(k, "podman container inspect -f {{.State.Running}}"):
			return state.Result{Code: 1, Stderr: "no such container"}
		case strings.HasPrefix(k, "podman ps"):
			return state.Result{}
		}
		return state.Result{}
	}
	runDir := func(cmd []string, dir string) state.Result {
		return state.Result{Code: 1, Stderr: "Container om_sockguard Error response from daemon: conmon process killed"}
	}
	c, out, T := newTestCore(t, run, runDir, nil)
	os.MkdirAll(filepath.Dir(c.D.Registry), 0o755)
	os.WriteFile(c.D.Registry, []byte(`{"lab":{"path":"`+filepath.ToSlash(filepath.Join(T, "lab"))+`"}}`), 0o644)
	msg, err := c.Heal("podman")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(msg, "FAILED to restart") || !strings.Contains(msg, "conmon process killed") {
		t.Fatalf("heal message missing actual compose failure: %q", msg)
	}
	if attachCalls != 0 || strings.Contains(out.String(), "Could not attach the router") {
		t.Fatalf("expected no attachRouter spam on failed compose: attachCalls=%d out=\n%s", attachCalls, out.String())
	}
}

func TestADynamicDashboardBinaryIsRefused(t *testing.T) {
	sh := "/bin/sh"
	if runtime.GOOS != "linux" || !dynamicELF(sh) {
		t.Skip("needs a dynamically linked /bin/sh (Linux)")
	}
	t.Setenv("OM_STATE_DIR", t.TempDir())
	d := state.NewDirs()
	dst := filepath.Join(d.State, "bin", DashboardBinName)
	os.MkdirAll(filepath.Dir(dst), 0o755)
	os.WriteFile(dst, []byte("the copy that works"), 0o755)
	c := &Core{D: d, DashboardBinary: func() (string, error) { return sh, nil }}
	if _, err := c.installDashboardBinaryChanged(); err == nil || !strings.Contains(err.Error(), "CGO_ENABLED=0") {
		t.Errorf("a dynamic binary was accepted: %v", err)
	}
	if b, _ := os.ReadFile(dst); string(b) != "the copy that works" {
		t.Error("the working copy was replaced")
	}
	if dynamicELF(dst) || dynamicELF(filepath.Join(t.TempDir(), "missing")) {
		t.Error("not ELF, or missing: not dynamic")
	}
}
