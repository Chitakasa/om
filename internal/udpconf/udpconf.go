// Package udpconf is the config of the datagram relay (ADR 0012): what om writes for the UDP tier's two containers and
// what `om udp-relay` reads. It imports nothing, so the library that renders it and the program that runs it share it.
package udpconf

import (
	"bufio"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Limits of a config.
const (
	MaxRoutes        = 1024
	DefaultIdle      = 60 * time.Second
	minIdle, maxIdle = 5 * time.Second, time.Hour
)

// Route relays the datagrams that reach Listen to Target.
type Route struct {
	Listen string // "host:port" or ":port"; the host, when given, is an address
	Target string // "name:port" or "address:port"
}

// Config is what a relay is told: who may send to it (everyone when empty), how long a quiet session lasts and its routes.
type Config struct {
	Allow  []netip.Addr
	Idle   time.Duration
	Routes []Route
}

var nameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,252}$`)

func parsePort(s string) (int, bool) {
	n, err := strconv.Atoi(s)
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	return n, err == nil && n >= 1 && n <= 65535 && len(s) <= 5
}

func checkListen(s string) error {
	host, port, err := net.SplitHostPort(s)
	if err != nil {
		return fmt.Errorf("listen address %q is not host:port", s)
	}
	if _, ok := parsePort(port); !ok {
		return fmt.Errorf("listen port in %q is not 1-65535", s)
	}
	if host != "" {
		if _, err := netip.ParseAddr(host); err != nil {
			return fmt.Errorf("listen host in %q is not an address", s)
		}
	}
	return nil
}

func checkTarget(s string) error {
	host, port, err := net.SplitHostPort(s)
	if err != nil || host == "" {
		return fmt.Errorf("target %q is not name:port", s)
	}
	if _, ok := parsePort(port); !ok {
		return fmt.Errorf("target port in %q is not 1-65535", s)
	}
	if _, err := netip.ParseAddr(host); err != nil && !nameRE.MatchString(host) {
		return fmt.Errorf("target host in %q is not a name or an address", s)
	}
	return nil
}

// Parse reads a config:
//
//	# comment
//	idle 60s
//	allow 10.254.250.2
//	route 0.0.0.0:22200 om_udp_router:22200
//
// Any line it does not understand is an error: a relay never runs half a config.
func Parse(text string) (*Config, error) {
	c := &Config{Idle: DefaultIdle}
	seen := map[string]bool{}
	sc := bufio.NewScanner(strings.NewReader(text))
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		bad := func(format string, a ...any) (*Config, error) {
			return nil, fmt.Errorf("line %d: %s", n, fmt.Sprintf(format, a...))
		}
		switch {
		case f[0] == "idle" && len(f) == 2:
			d, err := time.ParseDuration(f[1])
			if err != nil || d < minIdle || d > maxIdle {
				return bad("idle must be a duration from %s to %s", minIdle, maxIdle)
			}
			c.Idle = d
		case f[0] == "allow" && len(f) == 2:
			a, err := netip.ParseAddr(f[1])
			if err != nil {
				return bad("allow needs an address, got %q", f[1])
			}
			c.Allow = append(c.Allow, a.Unmap())
		case f[0] == "route" && len(f) == 3:
			if err := checkListen(f[1]); err != nil {
				return bad("%s", err)
			}
			if err := checkTarget(f[2]); err != nil {
				return bad("%s", err)
			}
			if seen[f[1]] {
				return bad("%s is listened on twice", f[1])
			}
			seen[f[1]] = true
			if len(c.Routes) >= MaxRoutes {
				return bad("more than %d routes", MaxRoutes)
			}
			c.Routes = append(c.Routes, Route{f[1], f[2]})
		default:
			return bad("cannot read %q", line)
		}
	}
	return c, sc.Err()
}

// Render writes a config that Parse reads back as the same routes, in a fixed order.
func Render(header string, allow []string, routes []Route) string {
	var b strings.Builder
	for _, l := range strings.Split(strings.TrimSpace(header), "\n") {
		if l != "" {
			b.WriteString("# " + l + "\n")
		}
	}
	for _, a := range allow {
		b.WriteString("allow " + a + "\n")
	}
	rs := append([]Route(nil), routes...)
	sort.Slice(rs, func(i, j int) bool { return rs[i].Listen < rs[j].Listen })
	for _, r := range rs {
		b.WriteString("route " + r.Listen + " " + r.Target + "\n")
	}
	return b.String()
}
