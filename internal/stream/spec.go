package stream

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/Chitakasa/om/internal/py"
	"github.com/Chitakasa/om/internal/state"
)

// LabelUDP declares datagram routes. Its value, and the value of LabelTCP, is a Spec (ADR 0012).
const LabelUDP = "om.udp"

// MaxSpecPorts is the most ports one label may name.
const MaxSpecPorts = 64

// PortPair is one container port and, when the label fixed it, the host port it is published on (0: om picks one
// from the protocol's block).
type PortPair struct {
	Container int
	Host      int
}

// ParseSpec reads the value of om.tcp or om.udp: a comma list of
//
//	P        container port P, a host port from the block
//	P:H      container port P on host port H
//	A-B      a range, host ports from the block
//	A-B:C-D  a range on a range of the same length
//
// It only checks the syntax and the numbers' range (1-65535, no repeated container or host port, at most
// MaxSpecPorts). Whether a host port is allowed (reserved, taken by another workspace) depends on the protocol and
// the settings, and is decided where ports are allocated. Fail closed: any problem returns (nil, problems).
func ParseSpec(label, sname, raw string) ([]PortPair, []string) {
	fail := func(format string, a ...any) ([]PortPair, []string) {
		return nil, []string{sname + ": " + label + " " + fmt.Sprintf(format, a...)}
	}
	val := unquote(raw)
	if val == "" {
		return fail("is empty")
	}
	var out []PortPair
	seenC, seenH := map[int]bool{}, map[int]bool{}
	for _, item := range strings.Split(val, ",") {
		item = py.Strip(item)
		if item == "" {
			return fail("has an empty item (got '%s')", raw)
		}
		left, right, paired := strings.Cut(item, ":")
		cLo, cHi, ok := parseRange(left)
		if !ok {
			return fail("item '%s' is not a port or a range of ports (1-65535)", item)
		}
		hLo, hHi := 0, 0
		if paired {
			if hLo, hHi, ok = parseRange(right); !ok {
				return fail("item '%s' has a host side that is not a port or a range of ports (1-65535)", item)
			}
			if hHi-hLo != cHi-cLo {
				return fail("item '%s' maps %d container port(s) to %d host port(s); the two sides must be the same length", item, cHi-cLo+1, hHi-hLo+1)
			}
		}
		for i := 0; i <= cHi-cLo; i++ {
			p := PortPair{Container: cLo + i}
			if paired {
				p.Host = hLo + i
			}
			if seenC[p.Container] {
				return fail("names container port %d twice", p.Container)
			}
			seenC[p.Container] = true
			if p.Host != 0 {
				if seenH[p.Host] {
					return fail("names host port %d twice", p.Host)
				}
				seenH[p.Host] = true
			}
			if out = append(out, p); len(out) > MaxSpecPorts {
				return fail("names more than %d ports", MaxSpecPorts)
			}
		}
	}
	return out, nil
}

// parseRange reads "P" or "A-B" (A <= B, both 1-65535).
func parseRange(s string) (lo, hi int, ok bool) {
	a, b, isRange := strings.Cut(py.Strip(s), "-")
	if lo, ok = port(a); !ok {
		return 0, 0, false
	}
	if !isRange {
		return lo, lo, true
	}
	if hi, ok = port(b); !ok || hi < lo {
		return 0, 0, false
	}
	return lo, hi, true
}

// port reads decimal digits only (no sign, no space, no underscore) in 1-65535.
func port(s string) (int, bool) {
	if s == "" || len(s) > 5 {
		return 0, false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	return n, err == nil && n >= 1 && n <= 65535
}

// DatagramMeta is a service's UDP routing configuration.
type DatagramMeta struct {
	Ports      []PortPair
	Scope, Log string
}

// ValidateUDPHostPort returns the problem of a fixed UDP host port, or "". A rootless engine cannot publish below
// 1024, and the edge's HTTP/3 answers on the UDP side of the HTTPS ports.
func ValidateUDPHostPort(port, edgeHTTPS, guestHTTPS int) string {
	switch {
	case port < 1024:
		return fmt.Sprintf("host port %d is privileged (must be >= 1024)", port)
	case port == edgeHTTPS || port == guestHTTPS || port == state.VPNHTTPSPort:
		return fmt.Sprintf("host port %d clashes with the core's HTTPS ports (%d, %d, %d), which carry HTTP/3", port, edgeHTTPS, guestHTTPS, state.VPNHTTPSPort)
	}
	return ""
}

// ParseDatagramMeta reads om.udp (and dashboard.scope, om.log, as ParseMeta does for om.tcp). When om.udp is not set
// it returns (nil, nil); fail closed otherwise.
func ParseDatagramMeta(labels map[string]string, sname string, edgeHTTPS, guestHTTPS int) (*DatagramMeta, []string) {
	raw, ok := labels[LabelUDP]
	if !ok || py.Strip(raw) == "" {
		return nil, nil
	}
	ports, probs := ParseSpec(LabelUDP, sname, raw)
	if len(probs) > 0 {
		return nil, probs
	}
	for _, p := range ports {
		if p.Host != 0 {
			if msg := ValidateUDPHostPort(p.Host, edgeHTTPS, guestHTTPS); msg != "" {
				return nil, []string{sname + ": " + msg}
			}
		}
	}
	m := &DatagramMeta{Ports: ports, Scope: "private", Log: "on"}
	if strings.ToLower(py.Strip(labels["dashboard.scope"])) == "public" {
		m.Scope = "public"
	}
	if strings.ToLower(py.Strip(labels["om.log"])) == "off" {
		m.Log = "off"
	}
	return m, nil
}
