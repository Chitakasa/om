package registry

import (
	"fmt"
	"os"
	"sort"

	"github.com/Chitakasa/om/internal/state"
)

// ---- datagram (UDP) ports, ADR 0012 ----
//
// Unlike the raw TCP records (one port per service), a service here holds a list of ports, so the file is its own:
// registry/udp_ports.json, keyed "<ws>/<svc>".

// UDPPort is one published datagram port. Slot is nil for a fixed host port the label asked for.
type UDPPort struct {
	HostPort      int  `json:"host_port"`
	ContainerPort int  `json:"container_port"`
	Slot          *int `json:"slot"`
}

// UDPEntry is one service's reservation.
type UDPEntry struct {
	Scope string    `json:"scope"`
	Log   string    `json:"log"`
	Ports []UDPPort `json:"ports"`
}

// UDPRequest is a port a service asks for: Host is 0 for a slot of the block.
type UDPRequest struct{ Container, Host int }

// UDPMeta is what route generation knows about a datagram service.
type UDPMeta struct {
	Ports      []UDPRequest
	Scope, Log string // "" means private / on
}

func (r Registry) readUDP() map[string]UDPEntry {
	out := map[string]UDPEntry{}
	for k, v := range readObject(r.D.UDPPorts) {
		m, ok := v.(map[string]any)
		if !ok {
			continue
		}
		e := UDPEntry{Scope: strField(m, "scope", "private"), Log: strField(m, "log", "on")}
		list, _ := m["ports"].([]any)
		for _, it := range list {
			pm, ok := it.(map[string]any)
			if !ok {
				continue
			}
			hp, ok1 := intField(pm, "host_port")
			cp, ok2 := intField(pm, "container_port")
			if !ok1 || !ok2 {
				continue
			}
			p := UDPPort{HostPort: hp, ContainerPort: cp}
			if s, ok := intField(pm, "slot"); ok && s >= 0 && s < state.UDPPortSlots {
				p.Slot = &s
				p.HostPort = state.UDPPortBase + s // a slot follows OM_UDP_PORT_BASE, wherever it was given
			}
			e.Ports = append(e.Ports, p)
		}
		out[k] = e
	}
	return out
}

// UDPPorts returns every datagram reservation keyed "<ws>/<svc>".
func (r Registry) UDPPorts() map[string]UDPEntry { return r.readUDP() }

// AssignUDPPorts reserves the ports of the workspace's datagram services and releases those of services that are
// gone. A fixed host port held by another service is refused and the owner is named; a slot, once given, stays with
// its (service, container port) as long as the service asks for that port. Fixed ports are taken first, so a slot never
// lands on a number a label fixed. Nothing is written when anything is refused.
func (r Registry) AssignUDPPorts(ws string, services map[string]UDPMeta) (map[string]UDPEntry, error) {
	if len(services) == 0 {
		if _, err := os.Stat(r.D.UDPPorts); err != nil {
			return map[string]UDPEntry{}, nil // nothing was ever reserved: a machine without datagram services gets no files
		}
	}
	unlock, err := lockFor(r.D.UDPPorts)
	if err != nil {
		return nil, err
	}
	defer unlock()
	reg := map[string]UDPEntry{}
	prev := map[string]UDPEntry{}
	owner := map[int]string{} // host port -> "<ws>/<svc>"
	for k, v := range r.readUDP() {
		if wsOf(k) == ws {
			prev[k] = v
			continue
		}
		reg[k] = v
		for _, p := range v.Ports {
			owner[p.HostPort] = k
		}
	}
	names := make([]string, 0, len(services))
	for n := range services {
		names = append(names, n)
	}
	sort.Strings(names)
	mine := map[string]UDPEntry{}
	for _, svc := range names { // fixed ports first
		meta, key := services[svc], ws+"/"+svc
		e := UDPEntry{Scope: meta.Scope, Log: meta.Log, Ports: make([]UDPPort, len(meta.Ports))}
		if e.Scope == "" {
			e.Scope = "private"
		}
		if e.Log == "" {
			e.Log = "on"
		}
		for i, rq := range meta.Ports {
			e.Ports[i] = UDPPort{ContainerPort: rq.Container}
			if rq.Host == 0 {
				continue
			}
			if o, taken := owner[rq.Host]; taken {
				return nil, fmt.Errorf("UDP port %d is already reserved by %s", rq.Host, o)
			}
			owner[rq.Host] = key
			e.Ports[i].HostPort = rq.Host
		}
		mine[key] = e
	}
	slotFree := func(s int) bool { _, taken := owner[state.UDPPortBase+s]; return !taken }
	pickSlot := func(key string, p *UDPPort) error {
		for s := 0; s < state.UDPPortSlots; s++ {
			if slotFree(s) {
				s := s
				p.Slot, p.HostPort = &s, state.UDPPortBase+s
				owner[p.HostPort] = key
				return nil
			}
		}
		return fmt.Errorf("all %d datagram ports are in use", state.UDPPortSlots)
	}
	for _, svc := range names { // then the slots kept from before, so a new port never takes them
		key, e := ws+"/"+svc, mine[ws+"/"+svc]
		for i := range e.Ports {
			if e.Ports[i].HostPort != 0 {
				continue
			}
			for _, old := range prev[key].Ports {
				if old.ContainerPort == e.Ports[i].ContainerPort && old.Slot != nil && slotFree(*old.Slot) {
					s := *old.Slot
					e.Ports[i].Slot, e.Ports[i].HostPort = &s, state.UDPPortBase+s
					owner[e.Ports[i].HostPort] = key
				}
			}
		}
	}
	for _, svc := range names {
		key, e := ws+"/"+svc, mine[ws+"/"+svc]
		for i := range e.Ports {
			if e.Ports[i].HostPort == 0 {
				if err := pickSlot(key, &e.Ports[i]); err != nil {
					return nil, err
				}
			}
		}
	}
	for k, v := range mine {
		reg[k] = v
	}
	if len(reg) > 0 || len(prev) > 0 {
		if err := writeJSON(r.D.UDPPorts, reg); err != nil {
			return nil, err
		}
	}
	return mine, nil
}

// ReleaseUDPPorts frees every datagram port of a workspace.
func (r Registry) ReleaseUDPPorts(ws string) error {
	_, err := r.AssignUDPPorts(ws, nil)
	return err
}

// NoLogUDPPorts are the datagram ports of services with om.log=off: the host firewall does not log their flows.
func (r Registry) NoLogUDPPorts() []int {
	var out []int
	for _, e := range r.readUDP() {
		if e.Log == "off" {
			for _, p := range e.Ports {
				out = append(out, p.HostPort)
			}
		}
	}
	sort.Ints(out)
	return out
}
