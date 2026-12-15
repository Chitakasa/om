package routesync

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/state"
)

func (e *udpEnv) fragments(role string) string {
	files, _ := filepath.Glob(filepath.Join(e.d.State, "stream", "fragments", role, "*.cfg"))
	sort.Strings(files)
	var b strings.Builder
	for _, f := range files {
		t, _ := os.ReadFile(f)
		b.WriteString(filepath.Base(f) + "\n" + string(t))
	}
	return b.String()
}

// om.tcp takes the list shape of om.udp: one registered name and one fragment per port, all routed to the service's
// own container, slots from the default block, fixed numbers kept, and nothing left when a port leaves the list.
func TestTCPListsAndRangesAreRoutedToTheOneService(t *testing.T) {
	base := state.StreamPortBase
	e := newUDPEnv(t, map[string]map[string]string{
		"one": {"game/compose.yml": compose("om.tcp=7000-7002,9000:31500", "om.log=off")},
	})
	e.sync("one")
	ports := e.reg.StreamPorts()
	if len(ports) != 4 {
		t.Fatalf("want 4 registered ports, got %v", ports)
	}
	if ports["one/game"].HostPort != base || ports["one/game#2"].HostPort != base+1 || ports["one/game#3"].HostPort != base+2 || ports["one/game#4"].HostPort != 31500 {
		t.Errorf("host ports: %+v", ports)
	}
	router := e.fragments("router")
	for _, want := range []string{"server s1 one_game:7000 ", "server s1 one_game:7001 ", "server s1 one_game:7002 ", "server s1 one_game:9000 ", "# Service: game#2 (one)"} {
		if !strings.Contains(router, want) {
			t.Errorf("router fragments lack %q:\n%s", want, router)
		}
	}
	if strings.Contains(router, "game#") && strings.Contains(router, "one_game#") {
		t.Error("a further port was routed to a container named after its registered name")
	}
	if n := e.reg.NoLogPorts(); len(n) != 4 {
		t.Errorf("om.log=off must cover every port: %v", n)
	}
	// the list shrinks: the ports that left are released, their fragments go
	if err := os.WriteFile(filepath.Join(e.roots["one"], "game", "compose.yml"), []byte(compose("om.tcp=7000")), 0o644); err != nil {
		t.Fatal(err)
	}
	e.sync("one")
	if got := e.reg.StreamPorts(); len(got) != 1 || got["one/game"].HostPort != base {
		t.Errorf("after the list shrank: %v", got)
	}
	if strings.Contains(e.fragments("router"), "game#") || strings.Contains(e.fragments("edge"), "game#") {
		t.Errorf("fragments of released ports are still there:\n%s", e.fragments("router"))
	}
}

func TestATCPListIsRefusedWithAReasonWhenItIsWrong(t *testing.T) {
	for name, label := range map[string]string{
		"host with om.tcp.port": "om.tcp=7000,7001",
		"clash with the front":  "om.tcp=7000:443,7001",
		"backwards range":       "om.tcp=7002-7000",
	} {
		labels := []string{label}
		if strings.HasPrefix(name, "host with") {
			labels = append(labels, "om.tcp.port=31500")
		}
		e := newUDPEnv(t, map[string]map[string]string{"bad": {"game/compose.yml": compose(labels...)}})
		e.sync("bad")
		if !strings.Contains(e.out.String(), "no stream route until fixed") || len(e.reg.StreamPorts()) != 0 {
			t.Errorf("%s: not refused:\n%s", name, e.out.String())
		}
	}
}

// A single number is what it always was: om.tcp=P with the optional om.tcp.port.
func TestASingleTCPPortStaysAsItWas(t *testing.T) {
	e := newUDPEnv(t, map[string]map[string]string{"one": {"game/compose.yml": compose("om.tcp=25565", "om.tcp.port=31501")}})
	e.sync("one")
	if got := e.reg.StreamPorts(); len(got) != 1 || got["one/game"].HostPort != 31501 || got["one/game"].ContainerPort != 25565 {
		t.Errorf("%v", got)
	}
}

func TestAnAddressRuleCoversEveryPortOfATCPList(t *testing.T) {
	e := newUDPEnv(t, map[string]map[string]string{"net": {"game/compose.yml": compose("om.tcp=7000-7001", "om.net.deny=1.2.3.4")}})
	var asked []map[string]any
	e.s.NetPolicyEnforced = func(key string, pol map[string]any) bool {
		if key != "net/game" {
			t.Errorf("the rule is asked about %q, not the service", key)
		}
		asked = append(asked, pol)
		return true
	}
	e.sync("net")
	pol := e.reg.NetPolicies()["net/game"]
	if p, _ := pol["ports"].([]any); len(p) != 2 {
		t.Fatalf("the service's rule must list both ports: %v", pol)
	}
	if len(asked) == 0 || len(asked[0]["ports"].([]any)) != 2 {
		t.Errorf("the firewall must be asked about both ports at once: %v", asked)
	}
	if len(e.reg.StreamPorts()) != 2 || !strings.Contains(e.fragments("router"), "net_game:7001") {
		t.Errorf("both ports are routed when the rule is enforced:\n%s", e.fragments("router"))
	}
	e.s.NetPolicyEnforced = func(string, map[string]any) bool { return false }
	e.sync("net")
	if strings.Contains(e.fragments("router"), "net_game") || !strings.Contains(e.out.String(), "stream ports") {
		t.Errorf("an unenforced rule must close every port of the list:\n%s\n%s", e.out.String(), e.fragments("router"))
	}
}
