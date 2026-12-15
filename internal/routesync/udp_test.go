package routesync

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/engine"
	"github.com/Chitakasa/om/internal/registry"
	"github.com/Chitakasa/om/internal/state"
	"github.com/Chitakasa/om/internal/stream"
	"github.com/Chitakasa/om/internal/workspace"
)

type udpEnv struct {
	t     *testing.T
	s     *Syncer
	d     state.Dirs
	reg   registry.Registry
	out   *bytes.Buffer
	roots map[string]string
}

func newUDPEnv(t *testing.T, files map[string]map[string]string) *udpEnv {
	tmp := t.TempDir()
	t.Setenv("OM_STATE_DIR", filepath.Join(tmp, "state"))
	t.Setenv("OM_CONFIG_DIR", filepath.Join(tmp, "cfg"))
	t.Setenv("OM_HOME", filepath.Join(tmp, "home"))
	d := state.NewDirs()
	reg := registry.New(d)
	run := func([]string) state.Result { return state.Result{Code: 127} }
	eng := &engine.Engine{Run: run, OS: "linux", Reg: reg, Getenv: func(string) string { return "" }, ProcRoot: "/nonexistent"}
	st := &stream.Stream{D: d, Eng: eng, Run: run, LookPath: func(string) (string, error) { return "", errors.New("none") }}
	var out bytes.Buffer
	e := &udpEnv{t: t, d: d, reg: reg, out: &out, roots: map[string]string{}}
	e.s = &Syncer{D: d, Reg: reg, Eng: eng, Stream: st, Out: &out,
		Run:               func([]string, string, []string) state.Result { return state.Result{Code: 127} },
		VPNAllow:          func() []string { return nil },
		NetPolicyEnforced: func(string, map[string]any) bool { return true },
		ReloadCaddy:       func(string, string, bool) bool { return true }}
	for ws, fs := range files {
		r := filepath.Join(tmp, ws)
		e.roots[ws] = r
		for rel, text := range fs {
			p := filepath.Join(r, filepath.FromSlash(rel))
			os.MkdirAll(filepath.Dir(p), 0o755)
			os.WriteFile(p, []byte(text), 0o644)
		}
		if err := workspace.Register(reg, r, ws); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

func (e *udpEnv) sync(ws string) {
	e.t.Helper()
	e.out.Reset()
	if _, err := e.s.SyncCaddyRoutes(e.roots[ws], "om-test-no-engine", true, nil); err != nil {
		e.t.Fatal(err)
	}
}

func (e *udpEnv) conf(role string) string {
	b, _ := os.ReadFile(stream.UDPConfigFile(e.d, role))
	return string(b)
}

func compose(labels ...string) string {
	s := "services:\n  game:\n    image: x\n    labels:\n"
	for _, l := range labels {
		s += "      - \"" + l + "\"\n"
	}
	return s
}

func TestUDPRoutesAreAllocatedRenderedAndReleased(t *testing.T) {
	_, edgeIP, routerIP := state.UDPLink()
	base := state.UDPPortBase
	e := newUDPEnv(t, map[string]map[string]string{
		"one": {"game/compose.yml": compose("om.udp=47998-47999,53:5353")},
		"two": {"game/compose.yml": compose("om.udp=47998")},
	})
	e.sync("one")
	e.sync("two")
	edge, router := e.conf("edge"), e.conf("router")
	for _, want := range []string{
		"route :5353 " + routerIP + ":5353\n",
		"route :" + itoa(base) + " " + routerIP + ":" + itoa(base) + "\n",
		"route :" + itoa(base+2) + " " + routerIP + ":" + itoa(base+2) + "\n",
	} {
		if !strings.Contains(edge, want) {
			t.Errorf("edge lacks %q:\n%s", want, edge)
		}
	}
	for _, want := range []string{
		"allow " + edgeIP + "\n",
		"route " + routerIP + ":5353 one_game:53\n",
		"route " + routerIP + ":" + itoa(base) + " one_game:47998\n",
		"route " + routerIP + ":" + itoa(base+2) + " two_game:47998\n", // the same container port in two workspaces
	} {
		if !strings.Contains(router, want) {
			t.Errorf("router lacks %q:\n%s", want, router)
		}
	}
	if strings.Contains(edge, "allow") {
		t.Error("the edge admits whoever reaches it: the host firewall decides")
	}
	// a service that stops asking for datagram ports frees them and the config follows
	os.WriteFile(filepath.Join(e.roots["one"], "game", "compose.yml"), []byte(compose()), 0o644)
	e.sync("one")
	if strings.Contains(e.conf("router"), "one_game") || len(e.reg.UDPPorts()["one/game"].Ports) != 0 {
		t.Errorf("not released:\n%s", e.conf("router"))
	}
	if !strings.Contains(e.conf("router"), "two_game:47998") {
		t.Error("another workspace's route went with it")
	}
}

func TestUDPAFixedPortOfAnotherWorkspaceIsRefusedWithTheOwnerNamed(t *testing.T) {
	e := newUDPEnv(t, map[string]map[string]string{
		"one": {"game/compose.yml": compose("om.udp=1:40000")},
		"two": {"game/compose.yml": compose("om.udp=2:40000")},
	})
	e.sync("one")
	e.sync("two")
	if !strings.Contains(e.out.String(), "already reserved by one/game") || strings.Contains(e.conf("router"), "two_game") {
		t.Errorf("out=%q\n%s", e.out.String(), e.conf("router"))
	}
	if !strings.Contains(e.conf("router"), "one_game:1") {
		t.Error("the owner lost its port")
	}
}

func TestUDPBadLabelsAndAddressRulesMakeNoRoute(t *testing.T) {
	e := newUDPEnv(t, map[string]map[string]string{
		"bad":  {"game/compose.yml": compose("om.udp=5-3")},
		"priv": {"game/compose.yml": compose("om.udp=9:80")},
	})
	for _, ws := range []string{"bad", "priv"} {
		e.sync(ws)
		if !strings.Contains(e.out.String(), "no UDP route until fixed") {
			t.Errorf("%s: %q", ws, e.out.String())
		}
	}
	if strings.Contains(e.conf("router"), "\nroute ") {
		t.Errorf("a refused label made a route:\n%s", e.conf("router"))
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestUDPAddressRulesAreRecordedAndAServiceWhoseRulesAreNotInTheFirewallIsNotRouted(t *testing.T) {
	e := newUDPEnv(t, map[string]map[string]string{
		"net": {"game/compose.yml": compose("om.udp=7,8", "om.net.deny=1.2.3.4", "om.log=off")},
	})
	enforced := true
	e.s.NetPolicyEnforced = func(string, map[string]any) bool { return enforced }
	e.sync("net")
	pol := e.reg.NetPolicies()["net/game"]
	if u, _ := pol["udp"].([]any); len(u) != 2 || len(pol["ports"].([]any)) != 0 {
		t.Fatalf("the rule is not recorded for the datagram ports: %v", pol)
	}
	if got := e.reg.NoLogUDPPorts(); len(got) != 2 {
		t.Errorf("om.log=off not recorded: %v", got)
	}
	if !strings.Contains(e.conf("router"), "net_game:7\n") {
		t.Fatalf("an enforced rule must leave the route:\n%s", e.conf("router"))
	}
	enforced = false
	e.sync("net")
	if strings.Contains(e.conf("router"), "net_game") || !strings.Contains(e.out.String(), "datagram ports stay closed until `om firewall apply`") {
		t.Errorf("a rule the firewall does not carry must close the ports:\nout=%q\n%s", e.out.String(), e.conf("router"))
	}
	if len(e.reg.UDPPorts()["net/game"].Ports) != 2 {
		t.Error("the reservation must stay, so the ports do not move when the firewall is applied")
	}
}

// A service with only datagram ports has no route file, so pruning never named its workspace: the ports and the relays'
// routes of a workspace that is no longer registered must still go (found on a real engine after `om deinit`).
func TestDatagramPortsOfAWorkspaceThatIsGoneAreReleased(t *testing.T) {
	e := newUDPEnv(t, map[string]map[string]string{
		"a": {"game/compose.yml": compose("om.udp=7")},
		"b": {"voice/compose.yml": compose("om.udp=8")},
	})
	e.sync("a")
	e.sync("b")
	if !strings.Contains(e.conf("router"), "a_game:7") {
		t.Fatalf("no route:\n%s", e.conf("router"))
	}
	if err := e.reg.Update(func(w registry.Workspaces) error { delete(w, "a"); return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.PruneOrphanRoutes("om-test-no-engine", false, true, false); err != nil {
		t.Fatal(err)
	}
	if got := e.conf("router"); strings.Contains(got, "a_game") || !strings.Contains(got, "b_voice:8") {
		t.Errorf("the gone workspace's route must go and the other's stay:\n%s", got)
	}
	if _, ok := e.reg.UDPPorts()["a/game"]; ok {
		t.Error("its ports were not released")
	}
}

// A preview takes its datagram ports from the block: a fixed host number would be asked for by every checkout of the
// branch, so it is refused (with what to change) and a slot-only label works.
func TestAPreviewRefusesFixedDatagramPorts(t *testing.T) {
	e := newUDPEnv(t, map[string]map[string]string{
		"fixed": {"game/compose.yml": compose("om.udp=7:45000"), ".om/local.json": `{"workspace_id": "fixed", "preview_of": "main"}`},
		"slot":  {"game/compose.yml": compose("om.udp=7"), ".om/local.json": `{"workspace_id": "slot", "preview_of": "main"}`},
		"plain": {"game/compose.yml": compose("om.udp=7:45001")},
	})
	e.sync("fixed")
	if !strings.Contains(e.out.String(), "a preview takes its datagram ports from the block") || len(e.reg.UDPPorts()) != 0 {
		t.Errorf("fixed port in a preview was not refused:\n%s", e.out.String())
	}
	e.sync("slot")
	e.sync("plain")
	if _, ok := e.reg.UDPPorts()["slot/game"]; !ok {
		t.Error("a slot-only label must work in a preview")
	}
	if _, ok := e.reg.UDPPorts()["plain/game"]; !ok {
		t.Error("a fixed port must still work outside a preview")
	}
}
