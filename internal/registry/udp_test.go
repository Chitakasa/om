package registry

import (
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/state"
)

func hostPorts(e UDPEntry) []int {
	var out []int
	for _, p := range e.Ports {
		out = append(out, p.HostPort)
	}
	return out
}

func TestUDPSlotsAreStableAndFollowTheBlock(t *testing.T) {
	r := newReg(t)
	base := state.UDPPortBase
	defer state.SetUDPPortBase(base)
	got, err := r.AssignUDPPorts("w", map[string]UDPMeta{"a": {Ports: []UDPRequest{{47998, 0}, {47999, 0}}}, "b": {Ports: []UDPRequest{{53, 0}}}})
	if err != nil {
		t.Fatal(err)
	}
	if h := hostPorts(got["w/a"]); h[0] != base || h[1] != base+1 || hostPorts(got["w/b"])[0] != base+2 {
		t.Fatalf("slots %v %v", h, hostPorts(got["w/b"]))
	}
	// service a asks for one more port, b is gone: a keeps its slots, the new port takes the lowest free one
	got, err = r.AssignUDPPorts("w", map[string]UDPMeta{"a": {Ports: []UDPRequest{{48000, 0}, {47999, 0}, {47998, 0}}}})
	if err != nil {
		t.Fatal(err)
	}
	if h := hostPorts(got["w/a"]); h[0] != base+2 || h[1] != base+1 || h[2] != base {
		t.Fatalf("after change %v", h)
	}
	if _, gone := r.UDPPorts()["w/b"]; gone {
		t.Fatal("b not released")
	}
	state.SetUDPPortBase(30000)
	if h := hostPorts(r.UDPPorts()["w/a"]); h[0] != 30002 || h[2] != 30000 {
		t.Fatalf("slots do not follow the block: %v", h)
	}
}

func TestUDPFixedPortsWinOverSlotsAndCollideWithTheOwnerNamed(t *testing.T) {
	r := newReg(t)
	base := state.UDPPortBase
	if _, err := r.AssignUDPPorts("one", map[string]UDPMeta{"s": {Ports: []UDPRequest{{1000, base}}}}); err != nil {
		t.Fatal(err)
	}
	got, err := r.AssignUDPPorts("two", map[string]UDPMeta{"s": {Ports: []UDPRequest{{1000, 0}}}})
	if err != nil || hostPorts(got["two/s"])[0] != base+1 {
		t.Fatalf("a slot must skip a fixed port: %v %v", got, err)
	}
	_, err = r.AssignUDPPorts("two", map[string]UDPMeta{"s": {Ports: []UDPRequest{{1000, base}}}})
	if err == nil || !strings.Contains(err.Error(), "one/s") {
		t.Fatalf("want a refusal naming one/s, got %v", err)
	}
	if h := hostPorts(r.UDPPorts()["two/s"]); h[0] != base+1 {
		t.Fatalf("a refusal must change nothing: %v", h)
	}
	// the same number on one workspace's two services is refused too
	_, err = r.AssignUDPPorts("three", map[string]UDPMeta{"a": {Ports: []UDPRequest{{1, 40000}}}, "b": {Ports: []UDPRequest{{2, 40000}}}})
	if err == nil || !strings.Contains(err.Error(), "three/a") {
		t.Fatalf("got %v", err)
	}
}

func TestUDPBlockFullAndRelease(t *testing.T) {
	r := newReg(t)
	var ports []UDPRequest
	for i := 1; i <= state.UDPPortSlots; i++ {
		ports = append(ports, UDPRequest{Container: i})
	}
	// four services of 50 ports fill the block of 200
	svcs := map[string]UDPMeta{}
	for i, n := range []string{"a", "b", "c", "d"} {
		svcs[n] = UDPMeta{Ports: ports[i*50 : i*50+50]}
	}
	if _, err := r.AssignUDPPorts("w", svcs); err != nil {
		t.Fatal(err)
	}
	if _, err := r.AssignUDPPorts("x", map[string]UDPMeta{"s": {Ports: []UDPRequest{{1, 0}}}}); err == nil || !strings.Contains(err.Error(), "all 200") {
		t.Fatalf("got %v", err)
	}
	if err := r.ReleaseUDPPorts("w"); err != nil {
		t.Fatal(err)
	}
	if len(r.UDPPorts()) != 0 {
		t.Fatal("not released")
	}
	if _, err := r.AssignUDPPorts("x", map[string]UDPMeta{"s": {Ports: []UDPRequest{{1, 0}}}}); err != nil {
		t.Fatal(err)
	}
}

func TestUDPAGarbledFileReadsAsEmpty(t *testing.T) {
	r := newReg(t)
	if err := writeJSON(r.D.UDPPorts, map[string]any{"w/a": "x", "w/b": map[string]any{"ports": []any{"y", map[string]any{"host_port": "z"}}}}); err != nil {
		t.Fatal(err)
	}
	if e := r.UDPPorts()["w/b"]; len(e.Ports) != 0 || e.Scope != "private" || e.Log != "on" {
		t.Fatalf("%+v", e)
	}
}
