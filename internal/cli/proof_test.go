package cli

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The proof of the formula (docs/adr/0011-the-proof.md): om is Gate → Derive → Deliver → Verify, and om is never the
// cause of a problem it could have seen. The engine is a stand-in that breaks at the k-th call, for every k a command
// makes. For each k the properties below must hold. The calls of a command are finite, so this is exhaustive over what
// om can do, not a sample. It takes minutes, so it runs with OM_PROOF=1 (OM_PROOF_STEP=n tries every n-th call);
// OM_PROOF_PAIRS=d fails two calls together, this one and the one d later (1: neighbours); OM_PROOF_EMPTY=1 makes the
// engine answer nothing and exit 0 instead of failing.
//
//	honest   om says it worked only if every declared service is running afterwards (the engine's own facts)
//	evidence when it did not work, om says so and prints what it saw
//	scope    what the command was not asked to touch is untouched (a bystander container and network stay as they were)

type proofContainer struct {
	ID      string `json:"id"`
	Image   string `json:"image"`
	Name    string `json:"name"`
	State   string `json:"state"`
	Project string `json:"project"`
}

type proofState struct {
	Containers map[string]*proofContainer `json:"containers"`
	Networks   map[string]map[string]any  `json:"networks"`
	Images     map[string]bool            `json:"images"`
	Seq        int                        `json:"seq"`
	NetSeq     int                        `json:"netseq"`
}

type proofRun struct {
	quiet   []string // host calls that may fail without a word (see TestProofHostCommandsAtEveryCallPoint)
	hostAt  string   // fail the k-th call of the host tools (systemctl, sudo, ...); "" leaves them alone
	extra   []string // more environment for the next runs
	t       *testing.T
	out     string // the scratch folder everything lives in
	bin     string
	fake    string
	port    string
	repo    string
	runtime string
}

func (p *proofRun) env(failAt string) []string {
	e := append(os.Environ(), covEnv()...)
	e = append(e, "HOME="+filepath.Join(p.out, "home"), "OM_HOME="+filepath.Join(p.out, "home", ".om"), "NO_COLOR=1",
		"PATH="+p.fake+":"+os.Getenv("PATH"), "FAKE_LOG="+filepath.Join(p.out, "engine.log"), "FAKE_STATE="+filepath.Join(p.out, "fakestate"),
		"OM_RUNTIME=podman", "FAKE_EXEC_CADDYFILE=1", "FAKE_SCOPED_DOWN=1", "FAKE_ONLY_SERVICES=1", "FAKE_TAR=1", "FAKE_CRASH_IMAGES=1", "FAKE_RECREATE_ON_CHANGE=1", "FAKE_PS_JSON=1", "XDG_CONFIG_HOME="+filepath.Join(p.out, "home", ".config"), "XDG_DATA_HOME="+filepath.Join(p.out, "home", ".local", "share"),
		"XDG_STATE_HOME="+filepath.Join(p.out, "home", ".local", "state"), "XDG_RUNTIME_DIR="+p.runtime, "OM_UPDATE_CHECK=off",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null", "GIT_DISCOVERY_ACROSS_FILESYSTEM=1")
	if p.hostAt != "" { // the host tools (systemctl, sudo, ...) fail at their k-th call: see hostSweep
		e = append(e, "FAKE_HOST_FAIL_AT="+p.hostAt, "FAKE_HOST_COUNT="+filepath.Join(p.out, "hostcount"))
	}
	if failAt != "" {
		if os.Getenv("OM_PROOF_EMPTY") != "" { // the engine answers nothing and exits 0, instead of failing
			e = append(e, "FAKE_EMPTY_AT="+failAt)
		} else {
			e = append(e, "FAKE_FAIL_AT="+failAt)
		}
	}
	e = append(e, p.extra...)
	return e
}

func (p *proofRun) om(failAt string, args ...string) (string, int) {
	cmd := exec.Command(p.bin, args...)
	cmd.Dir = filepath.Join(p.out, "ws")
	cmd.Env = p.env(failAt)
	b, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		p.t.Fatalf("om %v: %v", args, err)
	}
	return string(b), code
}

func (p *proofRun) sh(dir string, name string, args ...string) {
	p.t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = p.env("")
	if b, err := cmd.CombinedOutput(); err != nil {
		p.t.Fatalf("%s %v: %v\n%s", name, args, err, b)
	}
}

// workspace makes the folder every trial starts from: two services, committed.
func (p *proofRun) workspace() {
	root := p.out
	os.RemoveAll(root)
	for _, d := range []string{"home/.om", "ws", "fakestate"} {
		os.MkdirAll(filepath.Join(root, d), 0o755)
	}
	for _, f := range []string{"core", "docs", "README.md"} {
		p.sh(root, "cp", "-r", filepath.Join(p.repo, f), filepath.Join(root, "home", ".om"))
	}
	ws := filepath.Join(root, "ws")
	p.sh(ws, "git", "init", "-q", "-b", "main", ".")
	p.sh(ws, "git", "config", "user.email", "t@t")
	p.sh(ws, "git", "config", "user.name", "t")
	for _, c := range [][]string{{"config", "set", "OM_LAN_IP=off"}, {"config", "set", "OM_HTTP_PORT=" + p.port}, {"config", "set", "OM_HTTPS_PORT=18443"},
		{"init", "demo"}, {"add", "web", "--port", "8080"}, {"add", "worker", "--no-web"}} {
		if out, code := p.om("", c...); code != 0 {
			p.t.Fatalf("setup om %v: exit %d\n%s", c, code, out)
		}
	}
	p.sh(ws, "git", "add", "-A")
	p.sh(ws, "git", "commit", "-qm", "init")
}

func (p *proofRun) readState() proofState {
	var s proofState
	b, err := os.ReadFile(filepath.Join(p.out, "fakestate", "state.json"))
	if err == nil {
		json.Unmarshal(b, &s)
	}
	return s
}

// bystander puts a container and a network into the engine that om was never asked about.
func (p *proofRun) bystander() {
	path := filepath.Join(p.out, "fakestate", "state.json")
	raw := map[string]any{}
	if b, err := os.ReadFile(path); err == nil {
		json.Unmarshal(b, &raw) // every field the engine keeps stays as it was
	}
	sub := func(k string) map[string]any {
		m, _ := raw[k].(map[string]any)
		if m == nil {
			m = map[string]any{}
			raw[k] = m
		}
		return m
	}
	sub("containers")["bystander"] = map[string]any{"name": "bystander", "state": "running", "project": "other"}
	sub("networks")["bystander_net"] = map[string]any{"name": "bystander_net", "project": "other"}
	b, _ := json.Marshal(raw)
	os.WriteFile(path, b, 0o644)
}

func (p *proofRun) calls() int {
	st, err := os.Stat(filepath.Join(p.out, "fakestate", "calls"))
	if err != nil {
		return 0
	}
	return int(st.Size())
}

func newProof(t *testing.T) *proofRun {
	if os.Getenv("OM_PROOF") == "" {
		t.Skip("the proof runs om once per engine call (minutes): OM_PROOF=1")
	}
	if runtime.GOOS != "linux" {
		t.Skip("the fake engine is an executable")
	}
	for _, tool := range []string{"bash", "git", "go", "cp"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("no " + tool)
		}
	}
	tmp := t.TempDir()
	p := &proofRun{t: t, out: filepath.Join(tmp, "OUT"), bin: filepath.Join(tmp, "om"), fake: filepath.Join(tmp, "fakebin"), runtime: t.TempDir()}
	p.repo, _ = filepath.Abs("../..")
	if out, err := buildOm(p.bin).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	if out, err := exec.Command("bash", "../../testdata/e2e/fakebin.sh", p.fake).CombinedOutput(); err != nil {
		t.Fatalf("fake engine: %v\n%s", err, out)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p.port = strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	l.Close()
	srv := exec.Command(filepath.Join(p.fake, "podman"), "__serve", p.port)
	srv.Env = p.env("")
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Process.Kill(); srv.Wait() })
	return p
}

// snapshot and restore return the whole scratch folder (om's state, the workspace, the engine's) to what it was.
func (p *proofRun) snapshot() string {
	tar := filepath.Join(filepath.Dir(p.out), "base.tar")
	p.sh(filepath.Dir(p.out), "tar", "-cf", tar, "-C", p.out, ".")
	return tar
}

func (p *proofRun) restore(tar string) {
	os.RemoveAll(p.out)
	os.MkdirAll(p.out, 0o755)
	p.sh(filepath.Dir(p.out), "tar", "-xf", tar, "-C", p.out)
}

// verdict says which property a run broke ("" when none) and why.
type verdict func(code int, out string, after proofState) (prop, why string)

// sweep breaks the engine at each of the command's calls, from the state in base, and collects every property broken.
func (p *proofRun) sweep(base string, args []string, check verdict) {
	t := p.t
	t.Helper()
	p.restore(base)
	p.om("0", args...) // counts the calls of a healthy run
	total := p.calls()
	if os.Getenv("OM_PROOF_VERBOSE") != "" {
		log, _ := os.ReadFile(filepath.Join(p.out, "engine.log"))
		t.Logf("engine calls of om %s:\n%s", strings.Join(args, " "), tail(string(log), 3000))
	}
	step, _ := strconv.Atoi(os.Getenv("OM_PROOF_STEP"))
	if step < 1 {
		step = 1
	}
	var bad []string
	worked, refused := 0, 0
	for k := 1; k <= total; k += step {
		p.restore(base)
		p.bystander()
		if os.Getenv("OM_PROOF_VERBOSE") != "" {
			b, _ := os.ReadFile(filepath.Join(p.out, "fakestate", "state.json"))
			var raw proofState
			json.Unmarshal(b, &raw)
			var names []string
			for n, c := range raw.Containers {
				names = append(names, n+"="+c.State)
			}
			sort.Strings(names)
			t.Logf("before call %d: %s", k, strings.Join(names, " "))
		}
		at := strconv.Itoa(k)
		if v := os.Getenv("OM_PROOF_PAIRS"); v != "" { // two calls failing together: this one and the one d later
			d, _ := strconv.Atoi(v)
			if d < 1 {
				d = 1
			}
			at += "," + strconv.Itoa(k+d)
		}
		out, code := p.om(at, args...)
		if code == 0 {
			worked++
		} else {
			refused++
		}
		s := p.readState()
		if os.Getenv("OM_PROOF_VERBOSE") != "" {
			var st []string
			for n, c := range s.Containers {
				st = append(st, n+"="+c.State)
			}
			sort.Strings(st)
			t.Logf("call %d: exit %d; containers %s", k, code, strings.Join(st, " "))
			lg, _ := os.ReadFile(filepath.Join(p.out, "engine.log"))
			lines := strings.Split(strings.TrimSpace(string(lg)), "\n")
			if len(lines) > 6 {
				lines = lines[len(lines)-6:]
			}
			for i := range lines {
				if len(lines[i]) > 110 {
					lines[i] = lines[i][:60] + "…" + lines[i][len(lines[i])-45:]
				}
			}
			t.Logf("last calls:\n%s\n%s", strings.Join(lines, "\n"), out)
		}
		prop, why := "", ""
		prop, why = check(code, out, s)
		if prop == "" {
			if c := s.Containers["bystander"]; c == nil || c.State != "running" || s.Networks["bystander_net"] == nil {
				prop, why = "scope", "the bystander container or network was touched"
			} else if code != 0 && !strings.ContainsAny(out, "✗⚠") && !strings.Contains(strings.ToLower(out), "not ") && !strings.Contains(strings.ToLower(out), "error") {
				prop, why = "evidence", fmt.Sprintf("om exited %d and printed nothing that says why", code)
			}
		}
		if prop != "" {
			bad = append(bad, fmt.Sprintf("call %d broke it: %s: %s\n--- output ---\n%s", k, prop, why, tail(out, 600)))
		}
	}
	t.Logf("om %s: %d engine calls; broken at each, %d worked anyway (the call was not needed), %d said they did not", strings.Join(args, " "), total, worked, refused)
	if len(bad) > 0 {
		t.Fatalf("%d of %d fault points broke a property:\n\n%s", len(bad), (total+step-1)/step, strings.Join(bad, "\n\n"))
	}
}

// declared is the workspace's own containers once it is up.
func (p *proofRun) declared() map[string]bool {
	want := map[string]bool{}
	for n, c := range p.readState().Containers {
		if !strings.HasPrefix(n, "om_") && n != "bystander" && c.State == "running" {
			want[n] = true
		}
	}
	return want
}

func TestProofStartAtEveryCallPoint(t *testing.T) {
	p := newProof(t)
	p.workspace()
	base := p.snapshot()
	if out, code := p.om("", "start"); code != 0 {
		t.Fatalf("a start with a healthy engine must work (exit %d):\n%s", code, out)
	}
	want := p.declared()
	if len(want) < 2 {
		t.Fatalf("the declared services should be running: %v", want)
	}
	p.sweep(base, []string{"start"}, func(code int, out string, s proofState) (string, string) {
		if code != 0 {
			return "", ""
		}
		if strings.Contains(out, "✓ User workloads live") && strings.Contains(out, "✗") { // live said above a failure
			return "honest", "om said the workloads are live and printed a failure"
		}
		var down []string
		for n := range want { // honest: exit 0 only if every declared service is running
			if c := s.Containers[n]; c == nil || c.State != "running" {
				down = append(down, n)
			}
		}
		sort.Strings(down)
		// a silent engine: om may say less than the truth ("could not confirm"), never "live"
		said := strings.Contains(out, "could not confirm") && !strings.Contains(out, "User workloads live")
		if len(down) > 0 && !said {
			return "honest", "om exited 0 but " + strings.Join(down, ", ") + " is not running"
		}
		return "", ""
	})
}

func TestProofStopAtEveryCallPoint(t *testing.T) {
	p := newProof(t)
	p.workspace()
	if out, code := p.om("", "start"); code != 0 {
		t.Fatalf("a start with a healthy engine must work (exit %d):\n%s", code, out)
	}
	want := p.declared()
	core := map[string]bool{}
	for n, c := range p.readState().Containers {
		if strings.HasPrefix(n, "om_") && c.State == "running" {
			core[n] = true
		}
	}
	if len(want) < 2 {
		t.Fatalf("the declared services should be running before stop: %v (engine: %+v)", want, p.readState().Containers)
	}
	base := p.snapshot()
	p.sweep(base, []string{"stop"}, func(code int, out string, s proofState) (string, string) {
		var still, hit []string
		for n := range core { // scope: stopping the workspace leaves the core running
			if c := s.Containers[n]; c == nil || c.State != "running" {
				hit = append(hit, n)
			}
		}
		sort.Strings(hit)
		if len(hit) > 0 {
			return "scope", "stop took down the core: " + strings.Join(hit, ", ")
		}
		if code == 0 { // honest: exit 0 only if no declared service is still running
			for n := range want {
				if c := s.Containers[n]; c != nil && c.State == "running" {
					still = append(still, n)
				}
			}
			sort.Strings(still)
			if len(still) > 0 {
				return "honest", "om exited 0 but " + strings.Join(still, ", ") + " is still running"
			}
		}
		return "", ""
	})
}

// Gated: a declaration the laws refuse never reaches the engine, however the engine breaks.
func TestProofARefusedFileNeverReachesTheEngine(t *testing.T) {
	p := newProof(t)
	p.workspace()
	f := filepath.Join(p.out, "ws", "services", "worker", "compose.yml")
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(b), "    image:", "    privileged: true\n    image:", 1)
	if text == string(b) {
		t.Fatalf("no image line to put privileged next to:\n%s", b)
	}
	os.WriteFile(f, []byte(text), 0o644)
	base := p.snapshot()
	p.sweep(base, []string{"start"}, func(code int, out string, s proofState) (string, string) {
		for n := range s.Containers {
			if strings.Contains(n, "worker") {
				return "gate", n + " exists: a privileged service reached the engine"
			}
		}
		return "", ""
	})
}

// Idempotent: a second start of what is already up changes nothing (no container is made again).
func TestProofStartingTwiceChangesNothing(t *testing.T) {
	p := newProof(t)
	p.workspace()
	if out, code := p.om("", "start"); code != 0 {
		t.Fatalf("start (exit %d):\n%s", code, out)
	}
	ids := func() map[string]string {
		m := map[string]string{}
		for n, c := range p.readState().Containers {
			m[n] = c.ID + "/" + c.State
		}
		return m
	}
	first := ids()
	if out, code := p.om("", "start"); code != 0 {
		t.Fatalf("second start (exit %d):\n%s", code, out)
	}
	second := ids()
	if lg, err := os.ReadFile(filepath.Join(p.out, "engine.log")); err == nil {
		for _, l := range strings.Split(string(lg), "\n") {
			if strings.Contains(l, "force-recreate") || strings.Contains(l, " down") {
				t.Log("engine call: ", tail(l, 160))
			}
		}
	}
	for n, v := range first {
		if second[n] != v {
			t.Errorf("%s was %s and is now %s after a second start", n, v, second[n])
		}
	}
	if len(first) != len(second) {
		t.Errorf("containers before %d, after %d", len(first), len(second))
	}
}

// Scope, for every command that only reads: it changes nothing in the engine.
func TestProofCommandsThatReadChangeNothing(t *testing.T) {
	p := newProof(t)
	p.workspace()
	if out, code := p.om("", "start"); code != 0 {
		t.Fatalf("start (exit %d):\n%s", code, out)
	}
	snapshot := func() string {
		s := p.readState()
		var names []string
		for n, c := range s.Containers {
			names = append(names, n+"="+c.State+"/"+c.ID)
		}
		for n := range s.Networks {
			names = append(names, "net:"+n)
		}
		sort.Strings(names)
		return strings.Join(names, " ")
	}
	before := snapshot()
	for _, args := range [][]string{{"status"}, {"status", "--json"}, {"ports"}, {"routes"}, {"logs", "web"}, {"core", "status"}, {"doctor"}, {"check"}, {"secrets", "list"}, {"policy", "check"}, {"labels"}, {"list"}, {"scripts"}, {"catalog"}, {"drift"}, {"log"}, {"fsck"}, {"scan"}, {"exposure"}, {"links"}, {"shell", "web", "true"}, {"network"}, {"public", "status"}, {"auth", "status"}, {"preview", "list"}, {"undeinit", "--list"}} {
		p.om("", args...)
		if after := snapshot(); after != before {
			t.Errorf("om %s changed the engine:\nbefore %s\nafter  %s", strings.Join(args, " "), before, after)
			before = after
		}
	}
}

// Honest and scoped for `om update`: it says all is healthy only if every declared service is running afterwards.
func TestProofUpdateAtEveryCallPoint(t *testing.T) {
	p := newProof(t)
	p.workspace()
	if out, code := p.om("", "add", "proj", "--project"); code != 0 { // a folder with a build: the update rebuilds
		t.Fatalf("add proj (exit %d):\n%s", code, out)
	}
	p.sh(filepath.Join(p.out, "ws"), "git", "add", "-A")
	p.sh(filepath.Join(p.out, "ws"), "git", "commit", "-qm", "proj")
	if out, code := p.om("", "start"); code != 0 {
		t.Fatalf("start (exit %d):\n%s", code, out)
	}
	want := p.declared()
	base := p.snapshot()
	out, code := p.om("", "update")
	t.Logf("a healthy update: exit %d\n%s", code, tail(out, 1200))
	p.sweep(base, []string{"update"}, func(code int, out string, s proofState) (string, string) {
		if code != 0 {
			return "", ""
		}
		if strings.Contains(out, "❌") { // a failure printed above an exit 0
			return "honest", "om printed a failure and still exited 0"
		}
		var down []string
		for n := range want {
			if c := s.Containers[n]; c == nil || c.State != "running" {
				down = append(down, n)
			}
		}
		sort.Strings(down)
		if len(down) > 0 {
			return "honest", "om exited 0 but " + strings.Join(down, ", ") + " is not running"
		}
		return "", ""
	})
}

// Honest: an update whose rebuild failed does not end with "all healthy".
func TestProofAnUpdateThatCouldNotRebuildSaysSo(t *testing.T) {
	p := newProof(t)
	p.workspace()
	dir := filepath.Join(p.out, "ws", "services", "builder")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM docker.io/library/alpine:3.22\nCMD [\"sleep\", \"1000\"]\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "compose.yml"), []byte("services:\n  builder:\n    build: .\n    expose:\n      - \"8080\"\n    labels:\n      - \"dashboard.name=Builder\"\n"), 0o644)
	p.sh(filepath.Join(p.out, "ws"), "git", "add", "-A")
	p.sh(filepath.Join(p.out, "ws"), "git", "commit", "-qm", "builder")
	if out, code := p.om("", "start"); code != 0 {
		t.Fatalf("start (exit %d):\n%s", code, out)
	}
	if out, code := p.om("", "update"); code != 0 || !strings.Contains(out, "Rebuilding builder") {
		t.Fatalf("a healthy update rebuilds the folder with a build: (exit %d):\n%s", code, out)
	}
	p.extra = []string{"FAKE_FAIL_MATCH= build "}
	out, code := p.om("", "update")
	if code == 0 || !strings.Contains(out, "Not updated: builder") || strings.Contains(out, "All services healthy") {
		t.Fatalf("a failed rebuild must be named and must not end well (exit %d):\n%s", code, out)
	}
}

func (p *proofRun) head() string {
	cmd := exec.Command("git", "rev-parse", "HEAD")
	cmd.Dir = filepath.Join(p.out, "ws")
	b, _ := cmd.Output()
	return strings.TrimSpace(string(b))
}

// Honest for `om rollback`: exit 0 only if the workspace is on the earlier commit and every service is running.
func TestProofRollbackAtEveryCallPoint(t *testing.T) {
	p := newProof(t)
	p.workspace()
	if out, code := p.om("", "start"); code != 0 {
		t.Fatalf("start (exit %d):\n%s", code, out)
	}
	first := p.head()
	f := filepath.Join(p.out, "ws", "services", "web", "compose.yml")
	b, _ := os.ReadFile(f)
	os.WriteFile(f, append(b, []byte("# a later change\n")...), 0o644)
	p.sh(filepath.Join(p.out, "ws"), "git", "commit", "-qam", "later")
	if out, code := p.om("", "start"); code != 0 {
		t.Fatalf("second start (exit %d):\n%s", code, out)
	}
	if p.head() == first {
		t.Fatal("two different commits are needed")
	}
	want := p.declared()
	base := p.snapshot()
	if out, code := p.om("", "rollback"); code != 0 {
		t.Fatalf("a healthy rollback must work (exit %d):\n%s", code, out)
	}
	if p.head() != first {
		t.Fatalf("a healthy rollback must check out %s, it is on %s", first, p.head())
	}
	p.sweep(base, []string{"rollback"}, func(code int, out string, s proofState) (string, string) {
		if code != 0 {
			return "", ""
		}
		if p.head() != first {
			return "honest", "om exited 0 but the workspace is not on the earlier commit"
		}
		var down []string
		for n := range want {
			if c := s.Containers[n]; c == nil || c.State != "running" {
				down = append(down, n)
			}
		}
		sort.Strings(down)
		if len(down) > 0 {
			return "honest", "om exited 0 but " + strings.Join(down, ", ") + " is not running"
		}
		return "", ""
	})
}

func (p *proofRun) withData() {
	ws := filepath.Join(p.out, "ws")
	dir := filepath.Join(ws, "services", "store")
	os.MkdirAll(filepath.Join(dir, "data"), 0o755)
	os.WriteFile(filepath.Join(dir, "data", "rows.db"), []byte("the rows"), 0o644)
	os.WriteFile(filepath.Join(dir, "compose.yml"), []byte("services:\n  store:\n    image: docker.io/library/nginx:alpine\n    expose:\n      - \"80\"\n    volumes:\n      - ./data:/data\n    labels:\n      - \"dashboard.name=Store\"\n"), 0o644)
	os.WriteFile(filepath.Join(ws, ".gitignore"), []byte("services/store/data/\n"), 0o644)
	p.sh(ws, "git", "add", "-A")
	p.sh(ws, "git", "commit", "-qm", "store")
}

// Honest for `om restore`: exit 0 only if the data is back and the service is running again; and a restore that
// cannot be done leaves the services as they were.
func TestProofRestoreAtEveryCallPoint(t *testing.T) {
	p := newProof(t)
	p.workspace()
	p.withData()
	if out, code := p.om("", "start"); code != 0 {
		t.Fatalf("start (exit %d):\n%s", code, out)
	}
	out, code := p.om("", "backup")
	m := regexp.MustCompile(`Backup (\d{8}T\d{6}Z)`).FindStringSubmatch(out)
	if code != 0 || m == nil {
		t.Fatalf("backup (exit %d):\n%s", code, out)
	}
	stamp := m[1]
	time.Sleep(1100 * time.Millisecond) // the safety backup a restore makes is named by the second
	rows := filepath.Join(p.out, "ws", "services", "store", "data", "rows.db")
	os.WriteFile(rows, []byte("lost"), 0o644) // what the restore is for
	want := p.declared()
	base := p.snapshot()
	if out, code := p.om("", "restore", "--yes", stamp); code != 0 {
		t.Fatalf("a healthy restore must work (exit %d):\n%s", code, out)
	}
	if b, _ := os.ReadFile(rows); string(b) != "the rows" {
		t.Fatalf("a healthy restore must put the data back, found %q", b)
	}
	p.sweep(base, []string{"restore", "--yes", stamp}, func(code int, out string, s proofState) (string, string) {
		b, _ := os.ReadFile(rows)
		if code == 0 {
			if string(b) != "the rows" {
				return "honest", fmt.Sprintf("om exited 0 but the data is %q", b)
			}
			for n := range want { // the data is back; a service that did not start again must be named, not left unsaid
				if c := s.Containers[n]; (c == nil || c.State != "running") && !(strings.Contains(out, "⚠") && strings.Contains(out, n)) {
					return "evidence", "om exited 0 and " + n + " is not running, and om did not say so"
				}
			}
		}
		return "", ""
	})
}

// Honest for `om sync`: exit 0 only if the workspace is on what the remote has and every service is running.
func TestProofSyncAtEveryCallPoint(t *testing.T) {
	p := newProof(t)
	p.workspace()
	ws := filepath.Join(p.out, "ws")
	remote := filepath.Join(p.out, "remote.git")
	p.sh(p.out, "git", "init", "-q", "--bare", remote)
	p.sh(ws, "git", "remote", "add", "origin", remote)
	p.sh(ws, "git", "push", "-q", "-u", "origin", "main")
	if out, code := p.om("", "start"); code != 0 {
		t.Fatalf("start (exit %d):\n%s", code, out)
	}
	ws2 := filepath.Join(p.out, "ws2")
	p.sh(p.out, "git", "clone", "-q", "-b", "main", remote, ws2)
	f := filepath.Join(ws2, "services", "web", "compose.yml")
	b, _ := os.ReadFile(f)
	os.WriteFile(f, append(b, []byte("# changed upstream\n")...), 0o644)
	p.sh(ws2, "git", "config", "user.email", "t@t")
	p.sh(ws2, "git", "config", "user.name", "t")
	p.sh(ws2, "git", "commit", "-qam", "upstream")
	p.sh(ws2, "git", "push", "-q", "origin", "main")
	cmd := exec.Command("git", "rev-parse", "HEAD")
	cmd.Dir = ws2
	hb, _ := cmd.Output()
	upstream := strings.TrimSpace(string(hb))
	want := p.declared()
	base := p.snapshot()
	if out, code := p.om("", "sync"); code != 0 || p.head() != upstream {
		t.Fatalf("a healthy sync must pull %s and work (exit %d, on %s):\n%s", upstream, code, p.head(), out)
	}
	p.sweep(base, []string{"sync"}, func(code int, out string, s proofState) (string, string) {
		if code != 0 {
			return "", ""
		}
		if p.head() != upstream {
			return "honest", "om exited 0 but the workspace is not on the remote's commit"
		}
		for n := range want {
			if c := s.Containers[n]; c == nil || c.State != "running" {
				return "honest", "om exited 0 but " + n + " is not running"
			}
		}
		return "", ""
	})
}

// Reversible: a sync whose new commit does not come up leaves the workspace on the commit that ran, with it running.
func TestProofASyncThatDoesNotComeUpGoesBack(t *testing.T) {
	p := newProof(t)
	p.workspace()
	ws := filepath.Join(p.out, "ws")
	remote := filepath.Join(p.out, "remote.git")
	p.sh(p.out, "git", "init", "-q", "--bare", remote)
	p.sh(ws, "git", "remote", "add", "origin", remote)
	p.sh(ws, "git", "push", "-q", "-u", "origin", "main")
	if out, code := p.om("", "start"); code != 0 {
		t.Fatalf("start (exit %d):\n%s", code, out)
	}
	before := p.head()
	images := map[string]string{}
	for n, c := range p.readState().Containers {
		images[n] = c.Image
	}
	ws2 := filepath.Join(p.out, "ws2")
	p.sh(p.out, "git", "clone", "-q", "-b", "main", remote, ws2)
	f := filepath.Join(ws2, "services", "web", "compose.yml")
	b, _ := os.ReadFile(f)
	text := regexp.MustCompile(`(?m)^(\s+image:).*$`).ReplaceAllString(string(b), "${1} docker.io/library/crashloop:1")
	if text == string(b) {
		t.Fatalf("no image line to change:\n%s", b)
	}
	os.WriteFile(f, []byte(text), 0o644)
	p.sh(ws2, "git", "config", "user.email", "t@t")
	p.sh(ws2, "git", "config", "user.name", "t")
	p.sh(ws2, "git", "commit", "-qam", "a release that does not start")
	p.sh(ws2, "git", "push", "-q", "origin", "main")
	out, code := p.om("", "sync")
	if os.Getenv("OM_PROOF_VERBOSE") != "" {
		for n, c := range p.readState().Containers {
			t.Logf("%s: %s %s", n, c.State, c.Image)
		}
		lg, _ := os.ReadFile(filepath.Join(p.out, "engine.log"))
		for _, l := range strings.Split(string(lg), "\n") {
			if strings.Contains(l, " up ") && strings.Contains(l, "web") {
				t.Log(tail(l, 200))
			}
		}
	}
	if code == 0 {
		t.Fatalf("a sync whose release does not come up must not succeed:\n%s", out)
	}
	if p.head() != before {
		t.Errorf("the workspace is on %s, it ran %s before\n%s", p.head(), before, out)
	}
	for n, img := range images {
		if strings.HasPrefix(n, "om_") {
			continue
		}
		if c := p.readState().Containers[n]; c == nil || c.State != "running" || c.Image != img {
			t.Errorf("%s should run %s again: %+v\n%s", n, img, c, out)
		}
	}
}

// ids says which container is which: its engine id and state, for every container the workspace declares.
func (p *proofRun) ids() map[string]string {
	m := map[string]string{}
	for n, c := range p.readState().Containers {
		if !strings.HasPrefix(n, "om_") && n != "bystander" {
			m[n] = c.ID + "/" + c.State
		}
	}
	return m
}

// privileged is the text of a service's compose file with a privileged line the gate refuses.
func privileged(t *testing.T, b []byte) []byte {
	t.Helper()
	text := strings.Replace(string(b), "    image:", "    privileged: true\n    image:", 1)
	if text == string(b) {
		t.Fatalf("no image line to put privileged next to:\n%s", b)
	}
	return []byte(text)
}

// Idempotent, under a fault: a start of what is already up never takes down or recreates what runs, however the
// engine breaks while it checks.
func TestProofAStartOfWhatIsUpDisturbsNothing(t *testing.T) {
	p := newProof(t)
	p.workspace()
	if out, code := p.om("", "start"); code != 0 {
		t.Fatalf("start (exit %d):\n%s", code, out)
	}
	want := p.ids()
	base := p.snapshot()
	p.sweep(base, []string{"start"}, func(code int, out string, s proofState) (string, string) {
		for n, v := range want {
			c := s.Containers[n]
			if c == nil || c.ID+"/"+c.State != v {
				return "idempotent", fmt.Sprintf("%s was %s and a start of what was up left it %+v", n, v, c)
			}
		}
		return "", ""
	})
}

// Gated, for `om update`: a file the laws refuse, written after the service came up, is never delivered.
func TestProofAnUpdateNeverDeliversARefusedFile(t *testing.T) {
	p := newProof(t)
	p.workspace()
	if out, code := p.om("", "start"); code != 0 {
		t.Fatalf("start (exit %d):\n%s", code, out)
	}
	f := filepath.Join(p.out, "ws", "services", "worker", "compose.yml")
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(f, privileged(t, b), 0o644)
	want := p.ids()["demo-worker-1"]
	if want == "" {
		for n, v := range p.ids() {
			if strings.Contains(n, "worker") {
				want = v
			}
		}
	}
	if want == "" {
		t.Fatalf("no worker container after start: %v", p.ids())
	}
	base := p.snapshot()
	p.sweep(base, []string{"update"}, func(code int, out string, s proofState) (string, string) {
		for n, v := range p.ids() {
			if strings.Contains(n, "worker") && v != want {
				return "gate", n + " was " + want + " and is now " + v + ": a privileged service reached the engine"
			}
		}
		return "", ""
	})
}

// Gated, for `om sync`: a commit upstream whose file the laws refuse is never delivered.
func TestProofASyncNeverDeliversARefusedFile(t *testing.T) {
	p := newProof(t)
	p.workspace()
	ws := filepath.Join(p.out, "ws")
	remote := filepath.Join(p.out, "remote.git")
	p.sh(p.out, "git", "init", "-q", "--bare", remote)
	p.sh(ws, "git", "remote", "add", "origin", remote)
	p.sh(ws, "git", "push", "-q", "-u", "origin", "main")
	if out, code := p.om("", "start"); code != 0 {
		t.Fatalf("start (exit %d):\n%s", code, out)
	}
	ws2 := filepath.Join(p.out, "ws2")
	p.sh(p.out, "git", "clone", "-q", "-b", "main", remote, ws2)
	f := filepath.Join(ws2, "services", "worker", "compose.yml")
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(f, privileged(t, b), 0o644)
	p.sh(ws2, "git", "config", "user.email", "t@t")
	p.sh(ws2, "git", "config", "user.name", "t")
	p.sh(ws2, "git", "commit", "-qam", "a privileged worker")
	p.sh(ws2, "git", "push", "-q", "origin", "main")
	before := p.head()
	want := map[string]string{}
	for n, v := range p.ids() {
		if strings.Contains(n, "worker") {
			want[n] = v
		}
	}
	if len(want) == 0 {
		t.Fatalf("no worker container after start: %v", p.ids())
	}
	base := p.snapshot()
	p.sweep(base, []string{"sync"}, func(code int, out string, s proofState) (string, string) {
		for n, v := range p.ids() {
			if w, ok := want[n]; ok && v != w {
				return "gate", n + " was " + w + " and is now " + v + ": a privileged service reached the engine"
			}
		}
		if code == 0 && p.head() != before {
			return "gate", "om exited 0 and moved to a commit whose file the gate refuses"
		}
		return "", ""
	})
}

// Idempotent, under a fault: a stop of a workspace that is already stopped starts nothing and removes nothing.
func TestProofAStopOfWhatIsStoppedDisturbsNothing(t *testing.T) {
	p := newProof(t)
	p.workspace()
	if out, code := p.om("", "start"); code != 0 {
		t.Fatalf("start (exit %d):\n%s", code, out)
	}
	if out, code := p.om("", "stop"); code != 0 {
		t.Fatalf("stop (exit %d):\n%s", code, out)
	}
	want := p.ids()
	base := p.snapshot()
	p.sweep(base, []string{"stop"}, func(code int, out string, s proofState) (string, string) {
		got := p.ids()
		if len(got) != len(want) {
			return "idempotent", fmt.Sprintf("containers were %v and are now %v after a stop of what was stopped", want, got)
		}
		for n, v := range want {
			if got[n] != v {
				return "idempotent", fmt.Sprintf("%s was %s and is now %s after a stop of what was stopped", n, v, got[n])
			}
		}
		return "", ""
	})
}

// Idempotent, under a fault: a sync of a workspace that is already on what the remote has changes nothing.
func TestProofASyncOfWhatIsSyncedDisturbsNothing(t *testing.T) {
	p := newProof(t)
	p.workspace()
	ws := filepath.Join(p.out, "ws")
	remote := filepath.Join(p.out, "remote.git")
	p.sh(p.out, "git", "init", "-q", "--bare", remote)
	p.sh(ws, "git", "remote", "add", "origin", remote)
	p.sh(ws, "git", "push", "-q", "-u", "origin", "main")
	if out, code := p.om("", "start"); code != 0 {
		t.Fatalf("start (exit %d):\n%s", code, out)
	}
	if out, code := p.om("", "sync"); code != 0 {
		t.Fatalf("sync (exit %d):\n%s", code, out)
	}
	want, head := p.ids(), p.head()
	base := p.snapshot()
	p.sweep(base, []string{"sync"}, func(code int, out string, s proofState) (string, string) {
		if p.head() != head {
			return "idempotent", "the workspace moved off " + head + " on a sync with nothing new"
		}
		got := p.ids()
		for n, v := range want {
			if got[n] != v {
				return "idempotent", fmt.Sprintf("%s was %s and is now %s after a sync with nothing new", n, v, got[n])
			}
		}
		return "", ""
	})
}

// coreNames is the core's containers (om_*) that are running.
func (p *proofRun) coreNames() map[string]bool {
	m := map[string]bool{}
	for n, c := range p.readState().Containers {
		if strings.HasPrefix(n, "om_") && c.State == "running" {
			m[n] = true
		}
	}
	return m
}

// Honest and scoped for every `om core` command that changes the engine: exit 0 only if the core is in the state the
// command names (running, or stopped), and the workspace's own containers are never recreated or stopped by it.
func TestProofCoreCommandsAtEveryCallPoint(t *testing.T) {
	type tc struct {
		name    string
		args    []string
		stopped bool // start from a core that is stopped
		down    bool // exit 0 means the core is stopped
		same    bool // the core's containers keep their ids (nothing is recreated)
	}
	for _, c := range []tc{
		{name: "start from running", args: []string{"core", "start"}},
		{name: "start from stopped", args: []string{"core", "start"}, stopped: true},
		{name: "stop", args: []string{"core", "stop"}, down: true},
		{name: "restart", args: []string{"core", "restart"}},
		{name: "reload", args: []string{"core", "reload"}, same: true},
		{name: "update", args: []string{"core", "update"}},
		{name: "heal", args: []string{"core", "heal"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newProof(t)
			p.workspace()
			if out, code := p.om("", "start"); code != 0 {
				t.Fatalf("start (exit %d):\n%s", code, out)
			}
			up := p.coreNames()
			if len(up) < 2 {
				t.Fatalf("the core should be running after start: %v", up)
			}
			if c.stopped {
				if out, code := p.om("", "core", "stop"); code != 0 {
					t.Fatalf("core stop (exit %d):\n%s", code, out)
				}
			}
			ws := p.ids()
			coreIDs := map[string]string{}
			for n, cc := range p.readState().Containers {
				if strings.HasPrefix(n, "om_") {
					coreIDs[n] = cc.ID
				}
			}
			base := p.snapshot()
			p.sweep(base, c.args, func(code int, out string, s proofState) (string, string) {
				got := p.ids()
				for n, v := range ws { // scope: the workspace's own containers are not the core command's to touch
					if got[n] != v {
						return "scope", fmt.Sprintf("%s was %s and is now %s", n, v, got[n])
					}
				}
				if code != 0 {
					if c.down { // not stopped: a stop marker left behind keeps `om core heal` from reviving what still runs
						if _, err := os.Stat(filepath.Join(p.out, "home", ".local", "state", "om", "data", "stopped")); err == nil {
							for n := range up {
								if r := s.Containers[n]; r != nil && r.State == "running" {
									return "honest", "om said the core was not stopped but left the stop marker, so heal ignores " + n
								}
							}
						}
					}
					return "", ""
				}
				if strings.Contains(out, "✗") { // a failure printed above an exit 0
					return "honest", "om printed a failure and still exited 0"
				}
				for n := range up {
					r := s.Containers[n] != nil && s.Containers[n].State == "running"
					if c.down && r {
						return "honest", "om exited 0 but " + n + " is still running"
					}
					if !c.down && !r {
						return "honest", "om exited 0 but " + n + " is not running"
					}
					if c.same && s.Containers[n] != nil && s.Containers[n].ID != coreIDs[n] {
						return "scope", n + " was recreated by a command that only reloads routes"
					}
				}
				return "", ""
			})
		})
	}
}

// Honest for `om reload`: exit 0 only if no failure was printed (the routes reached the edge), and nothing is recreated.
func TestProofReloadAtEveryCallPoint(t *testing.T) {
	p := newProof(t)
	p.workspace()
	if out, code := p.om("", "start"); code != 0 {
		t.Fatalf("start (exit %d):\n%s", code, out)
	}
	want := p.ids()
	base := p.snapshot()
	p.sweep(base, []string{"reload"}, func(code int, out string, s proofState) (string, string) {
		for n, v := range p.ids() {
			if want[n] != v {
				return "scope", fmt.Sprintf("%s was %s and is now %s: a reload recreated it", n, want[n], v)
			}
		}
		if code == 0 && strings.Contains(out, "✗") {
			return "honest", "om printed a failure and still exited 0"
		}
		return "", ""
	})
}

// runningWith says whether a workspace container whose name contains sub is running.
func runningWith(s proofState, sub string) bool {
	for n, c := range s.Containers {
		if strings.Contains(n, sub) && !strings.HasPrefix(n, "om_") && n != "bystander" && c.State == "running" {
			return true
		}
	}
	return false
}

// Honest and scoped for the commands that stop, start or remove part of a workspace, or the whole of it.
func TestProofWorkspaceCommandsAtEveryCallPoint(t *testing.T) {
	type tc struct {
		name   string
		pre    [][]string // healthy commands that bring the base state
		args   []string
		data   bool   // a service with data in the workspace
		branch string // a git branch to make first (for a preview)
		// ok is the verdict for an exit 0 (the properties the command promises); others is what must not change
		ok     func(s proofState, out string) string
		others []string // service names whose containers keep their ids
	}
	web := func(want bool) func(proofState, string) string {
		return func(s proofState, out string) string {
			if runningWith(s, "web") != want {
				return fmt.Sprintf("om exited 0 but web running is %v", !want)
			}
			return ""
		}
	}
	for _, c := range []tc{
		{name: "disable", args: []string{"disable", "web"}, ok: web(false), others: []string{"worker"}},
		{name: "enable", pre: [][]string{{"disable", "web"}}, args: []string{"enable", "web"}, ok: web(true), others: []string{"worker"}},
		{name: "remove", args: []string{"remove", "worker", "--yes"}, ok: func(s proofState, out string) string {
			if runningWith(s, "worker") {
				return "om exited 0 but worker is still running"
			}
			return ""
		}, others: []string{"web"}},
		{name: "down", args: []string{"down"}, ok: func(s proofState, out string) string {
			for n, cc := range s.Containers {
				if n != "bystander" && cc.State == "running" {
					return "om exited 0 but " + n + " is still running"
				}
			}
			return ""
		}},
		{name: "stop all", args: []string{"stop", "--all"}, ok: func(s proofState, out string) string {
			for n, cc := range s.Containers {
				if n != "bystander" && cc.State == "running" {
					return "om exited 0 but " + n + " is still running"
				}
			}
			return ""
		}},
		{name: "network harden", args: []string{"network", "harden"}, others: []string{"web", "worker"}, ok: func(s proofState, out string) string {
			if !runningWith(s, "web") || !runningWith(s, "worker") {
				return "om exited 0 but a service is not running"
			}
			return ""
		}},
		{name: "edit", args: []string{"edit", "web", "--desc", "changed"}, others: []string{"worker"}, ok: web(true)},
		{name: "egress apply", args: []string{"egress", "--apply"}, others: []string{"web", "worker"}, ok: func(s proofState, out string) string {
			if !runningWith(s, "web") || !runningWith(s, "worker") {
				return "om exited 0 but a service is not running"
			}
			return ""
		}},
		{name: "deinit", args: []string{"deinit", "--yes"}, ok: func(s proofState, out string) string {
			for n, cc := range s.Containers {
				if n != "bystander" && !strings.HasPrefix(n, "om_") && cc.State == "running" {
					return "om exited 0 but " + n + " is still running"
				}
			}
			if s.Networks["demo_net"] != nil && !strings.Contains(out, "demo_net") { // kept is fine when om says so
				return "om exited 0 and the workspace network demo_net is still there, and om did not say so"
			}
			return ""
		}},
		{name: "setup", pre: [][]string{{"start"}}, args: []string{"setup"}, ok: func(s proofState, out string) string {
			for _, n := range []string{"om_caddy", "om_router", "om_dashboard"} {
				if c := s.Containers[n]; c == nil || c.State != "running" {
					return "om exited 0 and said it was done, but " + n + " is not running"
				}
			}
			return ""
		}},
		{name: "rename", args: []string{"rename", "demo2", "--yes"}, ok: func(s proofState, out string) string {
			if !runningWith(s, "web") || !runningWith(s, "worker") {
				return "om exited 0 but a service is not running"
			}
			return ""
		}},
		{name: "restart one service", args: []string{"restart", "web"}, ok: web(true), others: []string{"worker"}},
		{name: "restart with build", args: []string{"restart", "--build", "web"}, ok: web(true), others: []string{"worker"}},
		{name: "dev", args: []string{"dev", "web"}, ok: web(true), others: []string{"worker"}},
		{name: "lock", args: []string{"lock"}, others: []string{"web", "worker"}, ok: func(s proofState, out string) string { return "" }},
		{name: "prune", args: []string{"prune", "-y"}, others: []string{"web", "worker"}, ok: func(s proofState, out string) string {
			if !runningWith(s, "web") || !runningWith(s, "worker") {
				return "om exited 0 but a service is not running"
			}
			return ""
		}},
		{name: "public enable", args: []string{"public", "enable"}, others: []string{"web", "worker"}, ok: func(s proofState, out string) string { return "" }},
		{name: "auth off", args: []string{"auth", "off"}, others: []string{"web", "worker"}, ok: func(s proofState, out string) string { return "" }},
		{name: "preview start", branch: "feature", args: []string{"preview", "feature"}, others: []string{"web", "worker"}, ok: func(s proofState, out string) string {
			if c := s.Containers["demo--feature_web"]; c == nil || c.State != "running" {
				return "om exited 0 but the preview's web is not running"
			}
			return ""
		}},
		{name: "preview rm", branch: "feature", pre: [][]string{{"preview", "feature"}}, args: []string{"preview", "rm", "feature"}, others: []string{"demo_worker", "demo_web"}, ok: func(s proofState, out string) string {
			if c := s.Containers["demo--feature_web"]; c != nil && c.State == "running" {
				return "om exited 0 but the preview is still running"
			}
			return ""
		}},
		{name: "add project", args: []string{"add", "proj", "--project"}, others: []string{"web", "worker"}, ok: func(s proofState, out string) string {
			if !strings.Contains(out, "Scaffolded") {
				return "om exited 0 and did not say it made the project"
			}
			return ""
		}},
		{name: "backup", data: true, args: []string{"backup"}, ok: func(s proofState, out string) string {
			if !regexp.MustCompile(`Backup \d{8}T\d{6}Z`).MatchString(out) {
				return "om exited 0 and did not name the backup"
			}
			return ""
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newProof(t)
			p.workspace()
			if c.data {
				p.withData()
			}
			if c.branch != "" {
				p.sh(filepath.Join(p.out, "ws"), "git", "branch", c.branch)
			}
			if out, code := p.om("", "start"); code != 0 {
				t.Fatalf("start (exit %d):\n%s", code, out)
			}
			for _, pre := range c.pre {
				if out, code := p.om("", pre...); code != 0 {
					t.Fatalf("%v (exit %d):\n%s", pre, code, out)
				}
			}
			before := p.readState()
			base := p.snapshot()
			p.sweep(base, c.args, func(code int, out string, s proofState) (string, string) {
				for n, v := range before.Containers {
					for _, o := range c.others {
						if strings.Contains(n, o) && !strings.HasPrefix(n, "om_") {
							if now := s.Containers[n]; now == nil || now.ID != v.ID || now.State != v.State {
								return "scope", n + " was touched by a command that was not about it"
							}
						}
					}
				}
				if c.data && code != 0 { // a failed backup never leaves a service stopped
					for n, v := range before.Containers {
						if v.State == "running" && !strings.HasPrefix(n, "om_") && n != "bystander" {
							if now := s.Containers[n]; now == nil || now.State != "running" {
								return "scope", n + " was left stopped by a backup that failed"
							}
						}
					}
				}
				if code == 0 {
					said := strings.Contains(out, "could not confirm") && !strings.Contains(out, "User workloads live") // a silent engine: om may say less than the truth
					if why := c.ok(s, out); why != "" && !said {
						return "honest", why
					}
				}
				return "", ""
			})
		})
	}
}

// hostSweep is sweep for the commands that change the machine, not the engine: it fails the k-th call of the host
// tools (the stand-ins for systemctl, loginctl, sudo, ...) and asks that om says so and exits nonzero, and, when it
// exits 0, that the command's own check finds what it was asked to do.
func (p *proofRun) hostSweep(base string, args []string, check func(code int, out string) (string, string)) {
	t := p.t
	t.Helper()
	count := filepath.Join(p.out, "hostcount")
	run := func(at string) (string, int, int) {
		p.hostAt = at
		os.Remove(count)
		out, code := p.om("", args...)
		b, _ := os.ReadFile(count)
		n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
		return out, code, n
	}
	p.restore(base)
	out, code, total := run("999999")
	if code != 0 {
		t.Fatalf("a healthy om %s must work (exit %d):\n%s", strings.Join(args, " "), code, out)
	}
	if why, what := check(0, out); why != "" {
		t.Fatalf("a healthy om %s: %s: %s\n%s", strings.Join(args, " "), why, what, out)
	}
	step, _ := strconv.Atoi(os.Getenv("OM_PROOF_STEP"))
	if step < 1 {
		step = 1
	}
	var bad []string
	for k := 1; k <= total; k += step {
		p.restore(base)
		out, code, _ := run(strconv.Itoa(k))
		prop, why := "", ""
		switch {
		case code != 0 && !strings.ContainsAny(out, "✗⚠") && !strings.Contains(out, "rror") && !strings.Contains(out, "not "):
			prop, why = "evidence", "om exited nonzero and did not say why"
		case code == 0 && strings.Contains(out, "✗"):
			prop, why = "honest", "om printed a failure and still exited 0"
		case code == 0:
			prop, why = check(code, out)
			call := hostCall(filepath.Join(p.out, "engine.log"), k)
			for _, q := range p.quiet {
				if strings.Contains(call, q) {
					call = ""
				}
			}
			if prop == "" && call != "" && !strings.ContainsAny(out, "✗⚠") && !strings.Contains(out, "could not") {
				prop, why = "evidence", "om exited 0 and said nothing of the failed `"+call+"`"
			}
		}
		if prop != "" {
			bad = append(bad, fmt.Sprintf("call %d broke it: %s: %s\n--- exit %d ---\n%s", k, prop, why, code, tail(out, 700)))
		}
	}
	p.hostAt = ""
	t.Logf("om %s: %d host calls, each failed once", strings.Join(args, " "), total)
	if len(bad) > 0 {
		t.Errorf("%d of %d fault points broke a property:\n%s", len(bad), total, strings.Join(bad, "\n"))
	}
}

// Honest for the commands that change the machine: a failed systemctl, loginctl or sudo is said and exits nonzero, and
// a command that exits 0 left what it was asked for.
func TestProofHostCommandsAtEveryCallPoint(t *testing.T) {
	type tc struct {
		name string
		pre  [][]string
		args []string
		ok   func(p *proofRun, out string) string // after an exit 0: "" when the machine is as asked
		// quiet: calls that may fail without a word, because something else makes up for them or the command looks at the
		// result itself (a sudo retry of a plain call; a final look at whether the firewall is still active)
		quiet []string
	}
	units := func(p *proofRun) string { return filepath.Join(p.out, "home", ".config", "systemd", "user") }
	has := func(p *proofRun, name string) bool {
		_, err := os.Stat(filepath.Join(units(p), name))
		return err == nil
	}
	for _, c := range []tc{
		{name: "autosync on", args: []string{"autosync", "on"}, ok: func(p *proofRun, out string) string {
			if !has(p, "om-autosync.timer") {
				return "om exited 0 but there is no autosync timer"
			}
			return ""
		}},
		{name: "autosync off", pre: [][]string{{"autosync", "on"}}, args: []string{"autosync", "off"}, ok: func(p *proofRun, out string) string {
			if has(p, "om-autosync.timer") {
				return "om exited 0 but the autosync timer is still there"
			}
			return ""
		}},
		{name: "boot enable", args: []string{"boot", "enable"}, quiet: []string{"loginctl enable-linger"}, ok: func(p *proofRun, out string) string {
			if !has(p, "om-heal.timer") {
				return "om exited 0 but there is no self-heal timer"
			}
			return ""
		}},
		{name: "boot enable at login", args: []string{"boot", "enable", "--at", "login"}, quiet: []string{"loginctl enable-linger"}, ok: func(p *proofRun, out string) string {
			if !has(p, "om-heal.timer") {
				return "om exited 0 but there is no self-heal timer"
			}
			return ""
		}},
		{name: "schedule on", pre: [][]string{{"add", "--script", "nightly"}}, args: []string{"schedule", "on", "nightly", "daily", "--at", "17:00"}, ok: func(p *proofRun, out string) string {
			if !has(p, "om-run-demo-nightly.timer") {
				return "om exited 0 but there is no timer for the script"
			}
			return ""
		}},
		{name: "schedule off", pre: [][]string{{"add", "--script", "nightly"}, {"schedule", "on", "nightly", "daily", "--at", "17:00"}}, args: []string{"schedule", "off", "nightly"}, ok: func(p *proofRun, out string) string {
			if has(p, "om-run-demo-nightly.timer") {
				return "om exited 0 but the script's timer is still there"
			}
			return ""
		}},
		{name: "backup schedule", args: []string{"backup", "schedule", "daily"}, ok: func(p *proofRun, out string) string {
			if !has(p, "om-backup.timer") {
				return "om exited 0 but there is no backup timer"
			}
			return ""
		}},
		{name: "backup schedule off", pre: [][]string{{"backup", "schedule", "daily"}}, args: []string{"backup", "schedule", "off"}, ok: func(p *proofRun, out string) string {
			if has(p, "om-backup.timer") {
				return "om exited 0 but the backup timer is still there"
			}
			return ""
		}},
		{name: "firewall apply", args: []string{"firewall", "apply"}, ok: func(p *proofRun, out string) string { return "" }},
		{name: "firewall remove", args: []string{"firewall", "remove"}, quiet: []string{"disable --now om-firewall", "nft delete table"}, ok: func(p *proofRun, out string) string { return "" }},
		{name: "uninstall", pre: [][]string{{"autosync", "on"}, {"boot", "enable"}}, args: []string{"uninstall", "--yes"}, quiet: []string{"loginctl enable-linger"}, ok: func(p *proofRun, out string) string {
			if has(p, "om-heal.timer") || has(p, "om-autosync.timer") {
				return "om exited 0 but a scheduled job of om is still there"
			}
			return ""
		}},
		{name: "setup", args: []string{"setup"}, ok: func(p *proofRun, out string) string { return "" }},
		{name: "boot disable", pre: [][]string{{"boot", "enable"}}, args: []string{"boot", "disable"}, ok: func(p *proofRun, out string) string {
			if has(p, "om-heal.timer") {
				return "om exited 0 but the self-heal timer is still there"
			}
			return ""
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newProof(t)
			p.workspace()
			for _, pre := range c.pre {
				if out, code := p.om("", pre...); code != 0 {
					t.Fatalf("om %v (exit %d):\n%s", pre, code, out)
				}
			}
			base := p.snapshot()
			p.quiet = c.quiet
			p.hostSweep(base, c.args, func(code int, out string) (string, string) {
				if why := c.ok(p, out); why != "" {
					return "honest", why
				}
				return "", ""
			})
		})
	}
}

// hostCall is the k-th call of the host tools in the engine log when it changes something: a read (is-active, show,
// status, a notification) that fails is not news.
func hostCall(log string, k int) string {
	b, _ := os.ReadFile(log)
	n := 0
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		switch f[0] {
		case "sudo", "systemctl", "loginctl", "crontab", "notify-send", "launchctl", "schtasks":
			if n++; n == k {
				for _, read := range []string{" is-active", " is-enabled", " show", " status", " list", " daemon-reload", "notify-send", " is-system-running"} {
					if strings.Contains(" "+line, read) {
						return ""
					}
				}
				return line
			}
		}
	}
	return ""
}

// Idempotent (promise 5) for the commands that change what runs: the same command a second time, with the same
// arguments, makes no container again and leaves the workspace and its data as the first left them.
func TestProofRepeatingRollbackRestoreAndUpdateChangesNothing(t *testing.T) {
	for _, c := range []string{"rollback", "restore", "update"} {
		t.Run(c, func(t *testing.T) {
			p := newProof(t)
			p.workspace()
			p.withData()
			if out, code := p.om("", "start"); code != 0 {
				t.Fatalf("start (exit %d):\n%s", code, out)
			}
			var args []string
			switch c {
			case "rollback":
				f := filepath.Join(p.out, "ws", "services", "web", "compose.yml")
				b, _ := os.ReadFile(f)
				os.WriteFile(f, append(b, []byte("# a later change\n")...), 0o644)
				p.sh(filepath.Join(p.out, "ws"), "git", "commit", "-qam", "later")
				if out, code := p.om("", "start"); code != 0 {
					t.Fatalf("second start (exit %d):\n%s", code, out)
				}
				args = []string{"rollback", "1"}
			case "restore":
				out, code := p.om("", "backup")
				m := regexp.MustCompile(`Backup (\d{8}T\d{6}Z)`).FindStringSubmatch(out)
				if code != 0 || m == nil {
					t.Fatalf("backup (exit %d):\n%s", code, out)
				}
				time.Sleep(1100 * time.Millisecond)
				args = []string{"restore", "--yes", m[1]}
			default:
				args = []string{"update"}
			}
			if out, code := p.om("", args...); code != 0 {
				t.Fatalf("%v (exit %d):\n%s", args, code, out)
			}
			ids := func() map[string]string {
				m := map[string]string{}
				for n, cc := range p.readState().Containers {
					m[n] = cc.ID + "/" + cc.State
				}
				return m
			}
			first, head := ids(), p.head()
			rows, _ := os.ReadFile(filepath.Join(p.out, "ws", "services", "store", "data", "rows.db"))
			time.Sleep(1100 * time.Millisecond) // the safety backup of a restore is named by the second
			if out, code := p.om("", args...); code != 0 {
				t.Fatalf("second %v (exit %d):\n%s", args, code, out)
			}
			for n, v := range first {
				if got := ids()[n]; got != v {
					t.Errorf("%s was %s and is now %s after the same %s again", n, v, got, c)
				}
			}
			if p.head() != head {
				t.Errorf("the workspace moved from %s to %s", head, p.head())
			}
			if again, _ := os.ReadFile(filepath.Join(p.out, "ws", "services", "store", "data", "rows.db")); string(again) != string(rows) {
				t.Errorf("the data changed: %q → %q", rows, again)
			}
		})
	}
}

// Real engine, found 2026-12-13: every folder of a workspace is one compose project, so a second folder whose service
// has the name of one in another folder made compose replace the first folder's container, and om said "running". It
// refuses the later folder instead, and says why, whether it is started with the rest or alone.
func TestProofAServiceNameTwoFoldersShareIsRefusedNotReplaced(t *testing.T) {
	p := newProof(t)
	p.workspace()
	ws := filepath.Join(p.out, "ws")
	for _, f := range []string{"one", "two"} {
		os.MkdirAll(filepath.Join(ws, "services", f), 0o755)
		body := "services:\n  db:\n    image: i:1\n    container_name: ${WORKSPACE_ID:-demo}_" + f + "\n    labels:\n      - dashboard.web=false\n"
		if err := os.WriteFile(filepath.Join(ws, "services", f, "compose.yml"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p.sh(ws, "git", "add", "-A")
	p.sh(ws, "git", "commit", "-qm", "two folders, one service name")
	for _, args := range [][]string{{"start"}, {"start", "two"}} {
		out, code := p.om("", args...)
		if code == 0 || !strings.Contains(out, `the service name "db" is also used in one`) {
			t.Fatalf("om %v must refuse the second folder and say why (exit %d):\n%s", args, code, out)
		}
		if st := p.readState(); st.Containers["demo_two"] != nil {
			t.Fatalf("om %v started the folder it refused", args)
		}
	}
	if st := p.readState(); st.Containers["demo_one"] == nil || st.Containers["demo_one"].State != "running" {
		t.Fatalf("the first folder must be running: %+v", st.Containers)
	}
}

// A web folder with no container named <ws>_<folder> is started, but the edge routes to that name: om says so.
func TestProofAWebFolderNobodyCanReachIsSaidSo(t *testing.T) {
	p := newProof(t)
	p.workspace()
	ws := filepath.Join(p.out, "ws")
	os.MkdirAll(filepath.Join(ws, "services", "plain"), 0o755)
	os.WriteFile(filepath.Join(ws, "services", "plain", "compose.yml"), []byte("services:\n  app:\n    image: i:1\n"), 0o644)
	p.sh(ws, "git", "add", "-A")
	p.sh(ws, "git", "commit", "-qm", "no container name")
	out, _ := p.om("", "start", "plain")
	if !strings.Contains(out, "no service is named demo_plain") {
		t.Fatalf("a web folder nothing can reach must be said so:\n%s", out)
	}
}
