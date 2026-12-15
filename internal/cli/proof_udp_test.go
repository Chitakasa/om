package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/udpconf"
)

// A workspace with datagram ports, started with the engine failing at each call: whatever the engine did, the UDP tier's
// two configs must be ones a relay accepts, must agree with each other (every port the edge forwards, the router
// delivers, and the other way round), and must name only this workspace's containers.
func TestProofDatagramPortsAtEveryCallPoint(t *testing.T) {
	p := newProof(t)
	p.workspace()
	compose := filepath.Join(p.out, "ws", "services", "web", "compose.yml")
	b, err := os.ReadFile(compose)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "    labels:\n") {
		t.Fatalf("the scaffold has no labels to add one to:\n%s", b)
	}
	os.WriteFile(compose, []byte(strings.Replace(string(b), "    labels:\n", "    labels:\n      - \"om.udp=47998-47999,5353:25353\"\n      - \"om.tcp=7000-7001\"\n", 1)), 0o644)
	p.sh(filepath.Join(p.out, "ws"), "git", "commit", "-qam", "datagram ports")
	conf := func(role string) string {
		b, _ := os.ReadFile(filepath.Join(p.out, "home", ".local", "state", "om", "stream", "udp-"+role, "udp.conf"))
		return string(b)
	}
	base := p.snapshot()
	if out, code := p.om("", "start"); code != 0 {
		t.Fatalf("a start with a healthy engine must work (exit %d):\n%s", code, out)
	}
	if r := conf("router"); !strings.Contains(r, "demo_web:47998\n") || !strings.Contains(r, "demo_web:5353\n") {
		t.Fatalf("a start did not route the datagram ports:\n%s", r)
	}
	portRE := regexp.MustCompile(`(?m)^route \S*:(\d+) (\S+)$`)
	ports := func(text string) (hosts []string, targets map[string]string) {
		targets = map[string]string{}
		for _, m := range portRE.FindAllStringSubmatch(text, -1) {
			hosts = append(hosts, m[1])
			targets[m[1]] = m[2]
		}
		sort.Strings(hosts)
		return hosts, targets
	}
	p.sweep(base, []string{"start"}, func(code int, out string, s proofState) (string, string) {
		edge, router := conf("edge"), conf("router")
		for role, text := range map[string]string{"edge": edge, "router": router} {
			if text == "" {
				continue // a start that stopped before it wrote them: nothing is routed, which is honest
			}
			if _, err := udpconf.Parse(text); err != nil {
				return "valid", fmt.Sprintf("the %s config is one a relay refuses: %v", role, err)
			}
		}
		eh, _ := ports(edge)
		rh, targets := ports(router)
		if strings.Join(eh, ",") != strings.Join(rh, ",") {
			return "consistent", fmt.Sprintf("the edge forwards %v, the router delivers %v", eh, rh)
		}
		for h, target := range targets {
			if !strings.HasPrefix(target, "demo_web:") {
				return "scope", fmt.Sprintf("port %s is delivered to %s, which is not this workspace's", h, target)
			}
		}
		// the TCP list: each frontend of the edge has its socket in the router, and every target is this workspace's
		frag := func(role string) string {
			files, _ := filepath.Glob(filepath.Join(p.out, "home", ".local", "state", "om", "stream", "fragments", role, "*.cfg"))
			var b strings.Builder
			for _, f := range files {
				t, _ := os.ReadFile(f)
				b.Write(t)
			}
			return b.String()
		}
		edgeF, routerF := frag("edge"), frag("router")
		front := regexp.MustCompile(`(?m)^frontend stream_(\d+)$`)
		sock := regexp.MustCompile(`(?m)^frontend sock_(\d+)$`)
		var ef, rf []string
		for _, m := range front.FindAllStringSubmatch(edgeF, -1) {
			ef = append(ef, m[1])
		}
		for _, m := range sock.FindAllStringSubmatch(routerF, -1) {
			rf = append(rf, m[1])
		}
		sort.Strings(ef)
		sort.Strings(rf)
		if strings.Join(ef, ",") != strings.Join(rf, ",") {
			return "consistent", fmt.Sprintf("the stream edge forwards %v, the stream router delivers %v", ef, rf)
		}
		for _, m := range regexp.MustCompile(`(?m)^    server s1 (\S+):\d+ resolvers`).FindAllStringSubmatch(routerF, -1) {
			if m[1] != "demo_web" {
				return "scope", fmt.Sprintf("a stream port is delivered to %s, which is not this workspace's service", m[1])
			}
		}
		return "", ""
	})
}
