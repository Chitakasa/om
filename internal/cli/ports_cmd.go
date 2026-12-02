package cli

import (
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/Chitakasa/om/internal/py"
	"github.com/Chitakasa/om/internal/settings"
	"github.com/Chitakasa/om/internal/state"
)

// portSet is every host port setting one om needs for itself.
type portSet struct{ http, https, private, public, stream int }

func nthPortSet(n int) portSet {
	base := 23000 + 3000*(n-1)
	return portSet{8080 + n, 8443 + n, base, base + 1000, base + 2000}
}

func (s portSet) settings() []string {
	return []string{"OM_HTTP_PORT=" + strconv.Itoa(s.http), "OM_HTTPS_PORT=" + strconv.Itoa(s.https),
		"OM_PRIVATE_PORT_BASE=" + strconv.Itoa(s.private), "OM_PUBLIC_PORT_BASE=" + strconv.Itoa(s.public),
		"OM_STREAM_PORT_BASE=" + strconv.Itoa(s.stream)}
}

// portAnswers reports that something on this machine accepts connections on the port.
func portAnswers(port int) bool {
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 300*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

func (a *App) coreIsMine(rt string) bool { return a.Eng.ContainerRunning(rt, state.CoreContainers[0]) }

// anotherOm reports signs of a second om on this machine: its firewall, or its services on the default port block.
func (a *App) anotherOm(rt string) bool {
	if a.FW.OtherOwner() != "" {
		return true
	}
	return a.PortTaken(settings.DefaultPrivateBase) && (state.PrivatePortBase != settings.DefaultPrivateBase || !a.coreIsMine(rt))
}

func (a *App) freePortSet() (portSet, bool) {
next:
	for n := 1; n <= 9; n++ {
		s := nthPortSet(n)
		if a.PortTaken(s.http) || a.PortTaken(s.https) {
			continue
		}
		for p := s.private; p < s.private+state.PortSlots; p++ { // every om binds its whole private block here
			if a.PortTaken(p) {
				continue next
			}
		}
		return s, true
	}
	return portSet{}, false
}

// offerFreePorts, before this om's core starts in a terminal: when something else holds its ports (another user's om,
// a web server), it offers a free set and saves it. Without a terminal nothing changes: the failed start explains.
func (a *App) offerFreePorts(rt string) {
	if !a.Interactive || a.portsAsked || a.coreIsMine(rt) {
		return
	}
	http, https := a.Settings().EdgePorts()
	var taken []string
	for _, p := range []int{http, https, state.PrivatePortBase} {
		if a.PortTaken(p) {
			taken = append(taken, strconv.Itoa(p))
		}
	}
	if len(taken) == 0 {
		return
	}
	a.portsAsked = true
	a.p("  \033[33m⚠ Port(s) %s are in use (another user's om, or another server).\033[0m", strings.Join(taken, ", "))
	s, ok := a.freePortSet()
	if !ok {
		a.p("    No free set of ports found; see docs/TROUBLESHOOTING.md.")
		return
	}
	fmt.Fprintf(a.Out, "  Use free ones instead? http %d, https %d, service ports from %d [Y/n] ", s.http, s.https, s.private)
	line, err := a.In.ReadString('\n')
	if answer := strings.ToLower(py.Strip(line)); (err != nil && line == "") || (answer != "" && answer != "y" && answer != "yes") {
		a.p("    Ports left as they are.")
		return
	}
	out := a.Out
	for _, kv := range s.settings() {
		a.Out = io.Discard
		err := a.runOm("config", "set", kv)
		a.Out = out
		if err != nil {
			a.p("  \033[31m✗ %s: %s\033[0m", kv, err)
			return
		}
	}
	priv, pub, stream, _ := a.Settings().PortBases()
	state.SetPortBases(priv, pub, stream)
	a.p("  \033[32m✓ This om now uses its own ports: %s/\033[0m", a.BaseURL(""))
}
