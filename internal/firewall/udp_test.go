package firewall

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/registry"
	"github.com/Chitakasa/om/internal/state"
)

func udpFirewall(t *testing.T, services map[string]map[string]registry.UDPMeta) *Firewall {
	t.Helper()
	d := state.Dirs{UDPPorts: filepath.Join(t.TempDir(), "udp_ports.json")}
	reg := registry.New(d)
	for ws, m := range services {
		if _, err := reg.AssignUDPPorts(ws, m); err != nil {
			t.Fatal(err)
		}
	}
	return &Firewall{Reg: reg, D: d}
}

func TestNothingIsOpenForATierNobodyUses(t *testing.T) {
	f := udpFirewall(t, nil)
	if priv, pub := f.DatagramFirewallPorts(); priv != nil || pub != nil {
		t.Fatalf("%v %v", priv, pub)
	}
	e := Entry{Owner: "/o", Front: []string{"80"}, Private: "20000-20199", Public: "21000-21199", VPNIPs: []string{"10.0.0.1"}}
	got := (&Firewall{}).renderNft([]Entry{e})
	if strings.Contains(got, "UDP tier") || strings.Contains(got, "om-in\": level info\n        # The same") {
		t.Errorf("the ruleset mentions a tier nobody uses:\n%s", got)
	}
}

func TestDatagramPortsAreOpenByScopeAndOnlyThose(t *testing.T) {
	base := state.UDPPortBase
	f := udpFirewall(t, map[string]map[string]registry.UDPMeta{
		"a": {"game": {Ports: []registry.UDPRequest{{Container: 1, Host: 0}, {Container: 2, Host: 45000}}}},
		"b": {"voice": {Ports: []registry.UDPRequest{{Container: 3, Host: 0}, {Container: 4, Host: 45001}}, Scope: "public", Log: "off"}},
	})
	priv, pub := f.DatagramFirewallPorts()
	wantPriv := []string{itoa(base) + "-" + itoa(base+state.UDPPortSlots-1), "45000"}
	if strings.Join(priv, ",") != strings.Join(wantPriv, ",") {
		t.Errorf("private %v, want %v", priv, wantPriv)
	}
	var wantPub []string
	for _, p := range f.Reg.UDPPorts()["b/voice"].Ports {
		wantPub = append(wantPub, itoa(p.HostPort))
	}
	if strings.Join(pub, ",") != strings.Join(wantPub, ",") {
		t.Errorf("public %v, want exactly the public service's ports %v", pub, wantPub)
	}
	if got := f.Reg.NoLogUDPPorts(); len(got) != 2 {
		t.Errorf("no-log %v", got)
	}
	e := Entry{Owner: "/o", Front: []string{"80"}, Private: "20000-20199", Public: "21000-21199", VPNIPs: []string{"10.0.0.1"},
		UDPPriv: priv, UDPPub: pub, NoLogUDP: []string{"45001"}}
	if err := e.check(); err != nil {
		t.Fatal(err)
	}
	nft := (&Firewall{}).renderNft([]Entry{e})
	for _, want := range []string{
		"ip daddr { 10.0.0.1 } udp dport { " + strings.Join(priv, ", ") + " } accept",
		"        udp dport { " + strings.Join(pub, ", ") + " } accept",
		"ct state new udp dport { " + strings.Join(append(append([]string{}, priv...), pub...), ", ") + " } udp dport != { 45001 }",
	} {
		if !strings.Contains(nft, want) {
			t.Errorf("missing %q\n%s", want, nft)
		}
	}
	if strings.Contains(nft, "tcp dport { "+strings.Join(priv, ", ")) {
		t.Error("a datagram port opened as TCP")
	}
	e.UDPPriv = []string{"45000 } accept; flush ruleset; {"}
	if e.check() == nil {
		t.Error("a hostile datagram port was accepted")
	}
}

func TestTheVPNAllowListLimitsTheDatagramPortsToo(t *testing.T) {
	f := udpFirewall(t, map[string]map[string]registry.UDPMeta{"a": {"game": {Ports: []registry.UDPRequest{{Container: 1}}}}})
	priv, _ := f.DatagramFirewallPorts()
	pol := Policy{"daddr": []string{"10.0.0.1"}, "ports": []string{"80"}, "udp": append([]string{"443"}, priv...), "allow": []string{"10.0.0.7"}, "deny": []string{}}
	lines := strings.Join((&Firewall{}).NftNetRules("vpn", pol, false), "\n")
	if !strings.Contains(lines, "udp dport { 443, "+priv[0]+" } ip saddr != { 10.0.0.7/32 } drop") {
		t.Errorf("a device outside the allow-list reaches the datagram ports:\n%s", lines)
	}
}
func itoa(n int) string { return strconv.Itoa(n) }
