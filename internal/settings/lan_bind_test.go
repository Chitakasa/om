package settings

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/state"
)

// A private TCP or UDP port is never bound on the LAN address: only the host firewall would keep the LAN out, and a
// machine may not have applied it. A public service's own port is, and nothing else of its block.
func TestOnlyPublicPortsAreBoundOnTheLAN(t *testing.T) {
	const lan = "192.168.7.7"
	r := Resolved{LANIP: lan, VPNIPs: []string{"10.9.0.1"}, VPNPrivate: true}
	tcp, udp := state.StreamPortBase, state.UDPPortBase
	h := Hooks{
		IsLocal: func(string) bool { return false },
		StreamPorts: func() map[string]StreamPort {
			return map[string]StreamPort{
				"a/db":     {HostPort: tcp, Scope: "private"},
				"a/game":   {HostPort: tcp + 1, Scope: "public"},
				"a/game#2": {HostPort: tcp + 2, Scope: "public"},
				"a/fixed":  {HostPort: 31000, Scope: "private"},
			}
		},
		NetPolicies:       func() map[string]map[string]any { return nil },
		NetPolicyEnforced: func(string, map[string]any) bool { return true },
		UDPPorts: func() map[string][]UDPPort {
			return map[string][]UDPPort{
				"a/voice": {{HostPort: udp, Scope: "private"}},
				"a/lobby": {{HostPort: udp + 1, Scope: "public"}, {HostPort: 31001, Scope: "public"}},
			}
		},
	}
	onLAN := func(binds []string) []string {
		var out []string
		for _, b := range binds {
			if len(b) > len(lan) && b[:len(lan)] == lan {
				out = append(out, b)
			}
		}
		slices.Sort(out)
		return out
	}
	p := func(n int, suffix string) string {
		s := itoaTest(n)
		return lan + ":" + s + ":" + s + suffix
	}
	if got, want := onLAN(streamBinds(r, h)), []string{p(tcp+1, ""), p(tcp+2, "")}; !slices.Equal(got, want) {
		t.Errorf("TCP on the LAN: %v, want %v", got, want)
	}
	want := []string{p(udp+1, "/udp"), p(31001, "/udp")}
	slices.Sort(want)
	if got := onLAN(datagramBinds(r, h)); !slices.Equal(got, want) {
		t.Errorf("UDP on the LAN: %v, want %v", got, want)
	}
	for _, b := range append(streamBinds(r, h), datagramBinds(r, h)...) {
		for _, n := range []int{tcp + 1, udp + 1} {
			if strings.HasPrefix(b, "127.0.0.1:"+strconv.Itoa(n)+":") {
				t.Errorf("%s is bound twice: the block already has it on loopback", b)
			}
		}
	}
	h.StreamPorts = func() map[string]StreamPort { return nil }
	h.UDPPorts = nil
	if got := append(onLAN(streamBinds(r, h)), onLAN(datagramBinds(r, h))...); len(got) != 0 {
		t.Errorf("with no public service nothing is bound on the LAN: %v", got)
	}
}

func itoaTest(n int) string { return strconv.Itoa(n) }
