package cli

import (
	"errors"
	"fmt"
	"io"
	"net"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Chitakasa/om/internal/py"
	"github.com/Chitakasa/om/internal/settings"
	"github.com/Chitakasa/om/internal/state"
)

// portSet is every host port setting one om needs for itself.
type portSet struct{ http, https, private, public, stream, guest, guestTLS, udp int }

func nthPortSet(n int) portSet {
	base := 23000 + 3000*(n-1)
	return portSet{8080 + n, 8443 + n, base, base + 1000, base + 2000, 8180 + n, 8543 + n, base + 2400}
}

func (s portSet) settings() []string {
	return []string{"OM_HTTP_PORT=" + strconv.Itoa(s.http), "OM_HTTPS_PORT=" + strconv.Itoa(s.https),
		"OM_PRIVATE_PORT_BASE=" + strconv.Itoa(s.private), "OM_PUBLIC_PORT_BASE=" + strconv.Itoa(s.public),
		"OM_STREAM_PORT_BASE=" + strconv.Itoa(s.stream),
		"OM_UDP_PORT_BASE=" + strconv.Itoa(s.udp),
		"OM_GUEST_HTTP_PORT=" + strconv.Itoa(s.guest), "OM_GUEST_HTTPS_PORT=" + strconv.Itoa(s.guestTLS)}
}

// portAnswers reports that the port is held: on host, or with host "" anywhere on this machine.
func portAnswers(host string, port int) bool {
	p, to := strconv.Itoa(port), host
	if to == "" {
		to = "127.0.0.1"
	}
	if c, err := net.DialTimeout("tcp", net.JoinHostPort(to, p), 300*time.Millisecond); err == nil {
		c.Close()
		return true
	}
	if host != "" || runtime.GOOS != "linux" {
		return false
	}
	// Linux refuses a wildcard listener beside any other: this finds a port held on the LAN or VPN address only
	l, err := net.Listen("tcp", ":"+p)
	if err != nil {
		return errors.Is(err, syscall.EADDRINUSE)
	}
	l.Close()
	return false
}

func isAddrInUse(err error) bool {
	if errors.Is(err, syscall.EADDRINUSE) {
		return true
	}
	if runtime.GOOS == "windows" {
		const wsaeAddrInUse syscall.Errno = 10048 // Go's syscall.EADDRINUSE is not Winsock's value on Windows
		return errors.Is(err, wsaeAddrInUse)
	}
	return false
}

// udpPortAnswers reports that the UDP port is held: on host, or with host "" anywhere on this machine.
func udpPortAnswers(host string, port int) bool {
	p := strconv.Itoa(port)
	inUse := func(network, addr string) bool {
		pc, err := net.ListenPacket(network, addr)
		if err != nil {
			return isAddrInUse(err)
		}
		pc.Close()
		return false
	}
	if host != "" {
		return inUse("udp", net.JoinHostPort(host, p))
	}
	return inUse("udp4", "127.0.0.1:"+p) || inUse("udp4", ":"+p) || inUse("udp6", "[::1]:"+p) || inUse("udp", ":"+p)
}

func (a *App) udpPortTaken(host string, port int) bool {
	if a.UDPPortTaken != nil {
		return a.UDPPortTaken(host, port)
	}
	return a.PortTaken(host, port)
}

// firstTaken returns the lowest held port of a block, or 0. The ports are asked at once: some systems take the whole
// timeout to refuse a connection.
func (a *App) firstTaken(from, n int) int {
	return firstTakenWith(from, n, a.PortTaken)
}

func (a *App) firstUDPTaken(from, n int) int {
	return firstTakenWith(from, n, a.udpPortTaken)
}

func firstTakenWith(from, n int, taken func(string, int) bool) int {
	held := make([]bool, n)
	var wg sync.WaitGroup
	for i := range held {
		wg.Add(1)
		go func() {
			defer wg.Done()
			held[i] = taken("", from+i)
		}()
	}
	wg.Wait()
	for i, h := range held {
		if h {
			return from + i
		}
	}
	return 0
}

// takenPorts are the ports this om's core is about to publish that something else holds: those its settings can move
// (the front door and the four port blocks; the first held port of each) and those they cannot, each with the remedy.
// A running edge of this om holds its own ports, so those are not asked.
func (a *App) takenPorts(rt string) (movable, udpMovable, fixed []string) {
	ask := func(from, n int) {
		if p := a.firstTaken(from, n); p != 0 {
			movable = append(movable, strconv.Itoa(p))
		}
	}
	if !a.coreIsMine(rt) {
		http, https := a.Settings().EdgePorts()
		ask(http, 1)
		ask(https, 1)
		ask(state.PrivatePortBase, state.PortSlots)
		ask(state.PublicPortBase, state.PortSlots)
		for _, ip := range a.Settings().Resolve(a.D, a.Det).VPNIPs {
			for _, p := range []int{state.GuestHTTPPort, state.GuestHTTPSPort} {
				if a.PortTaken(ip, p) {
					movable = append(movable, strconv.Itoa(p))
				}
			}
		}
	}
	if !a.Eng.ContainerRunning(rt, state.StreamEdge) {
		ask(state.StreamPortBase, state.StreamPortSlots)
		reserved := a.Reg.StreamPorts()
		keys := make([]string, 0, len(reserved))
		for k := range reserved {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			p := reserved[k].HostPort
			inBlock := p >= state.StreamPortBase && p < state.StreamPortBase+state.StreamPortSlots
			if reserved[k].Slot == nil && !inBlock && a.PortTaken("", p) {
				fixed = append(fixed, fmt.Sprintf("Raw TCP port %d of %s (om.tcp.port) is in use: change that label, or stop what holds it.", p, k))
			}
		}
	}
	if !a.Eng.ContainerRunning(rt, state.UDPEdge) {
		if p := a.firstUDPTaken(state.UDPPortBase, state.UDPPortSlots); p != 0 {
			udpMovable = append(udpMovable, strconv.Itoa(p))
		}
		reserved := a.Reg.UDPPorts()
		keys := make([]string, 0, len(reserved))
		for k := range reserved {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			for _, rp := range reserved[k].Ports {
				p := rp.HostPort
				inBlock := p >= state.UDPPortBase && p < state.UDPPortBase+state.UDPPortSlots
				if rp.Slot == nil && !inBlock && a.udpPortTaken("", p) {
					fixed = append(fixed, fmt.Sprintf("UDP port %d of %s (om.udp) is in use: change that label, or stop what holds it.", p, k))
				}
			}
		}
	}
	return movable, udpMovable, fixed
}

func (a *App) coreIsMine(rt string) bool { return a.Eng.ContainerRunning(rt, state.CoreContainers[0]) }

// anotherOm reports signs of a second om on this machine: its firewall, or its services on the default port block.
func (a *App) anotherOm(rt string) bool {
	if a.FW.OtherOwner() != "" {
		return true
	}
	return a.PortTaken("", settings.DefaultPrivateBase) && (state.PrivatePortBase != settings.DefaultPrivateBase || !a.coreIsMine(rt))
}

func (a *App) freePortSet() (portSet, bool) {
next:
	for n := 1; n <= 9; n++ {
		s := nthPortSet(n)
		if a.claimed(s) {
			continue
		}
		for _, b := range s.tcpRanges() { // every om binds whole blocks
			if a.firstTaken(b[0], b[1]) != 0 {
				continue next
			}
		}
		if a.firstUDPTaken(s.udp, state.UDPPortSlots) != 0 || a.firstUDPTaken(s.https, 1) != 0 {
			continue next
		}
		return s, true
	}
	return portSet{}, false
}

func (a *App) freeUDPBase(p portSet) (int, bool) {
	cands := []int{p.stream + 400}
	for n := 1; n <= 9; n++ {
		cands = append(cands, nthPortSet(n).udp)
	}
	for _, base := range cands {
		if base < 1024 || base+state.UDPPortSlots-1 > 65535 {
			continue
		}
		if overlapsAny(base, state.UDPPortSlots, p.tcpRanges()) {
			continue
		}
		if a.rangeClaimed(base, state.UDPPortSlots) {
			continue
		}
		if a.firstUDPTaken(base, state.UDPPortSlots) != 0 {
			continue
		}
		return base, true
	}
	return 0, false
}

func (a *App) udpBaseUnset() bool {
	raw, err := state.ParseEnvFile(a.D.UserEnv)
	return err == nil && raw["OM_UDP_PORT_BASE"] == ""
}

// offerFreePorts, before this om's core starts: when something else holds its ports (another user's om, a web
// server), an installed om that never started a core takes a free set and says so; later it offers one in a terminal,
// and without a terminal changes nothing: the failed start explains.
func (a *App) offerFreePorts(rt string) {
	if !a.portsAsked && a.currentPorts() == defaultPorts() && a.claimed(defaultPorts()) && !a.coreIsMine(rt) {
		a.portsAsked = true // another account's ports: move without asking, its core may only be stopped
		if s, ok := a.freePortSet(); ok {
			a.usePorts(s)
		} else {
			a.p("    No free set of ports found; see docs/TROUBLESHOOTING.md.")
		}
	} else {
		if a.claimsDir() != "" && a.udpBaseUnset() && a.rangeClaimed(state.UDPPortBase, state.UDPPortSlots) && !a.Eng.ContainerRunning(rt, state.UDPEdge) {
			// An account configured before om had UDP keeps its other ports and moves only the unset datagram block.
			if base, ok := a.freeUDPBase(a.currentPorts()); ok {
				a.useUDPPort(base)
			} else {
				a.p("    No free set of UDP ports found; see docs/TROUBLESHOOTING.md.")
			}
		}
		a.offerTakenPorts(rt)
	}
	a.recordClaim()
}

func (a *App) offerTakenPorts(rt string) {
	first := a.D.Embedded && !a.Core.StartedBefore()
	if (!a.Interactive && !first) || a.portsAsked {
		return
	}
	tcpTaken, udpTaken, fixed := a.takenPorts(rt)
	if len(tcpTaken) == 0 && len(udpTaken) == 0 && len(fixed) == 0 {
		return
	}
	a.portsAsked = true
	for _, f := range fixed {
		a.p("  \033[33m⚠ %s\033[0m", f)
	}
	if len(tcpTaken) == 0 && len(udpTaken) == 0 {
		return
	}
	taken := append(append([]string{}, tcpTaken...), udpTaken...)
	a.p("  \033[33m⚠ Port(s) %s are in use (another user's om, or another server).\033[0m", strings.Join(taken, ", "))
	if len(tcpTaken) == 0 {
		base, ok := a.freeUDPBase(a.currentPorts())
		if !ok {
			a.p("    No free set of UDP ports found; see docs/TROUBLESHOOTING.md.")
			return
		}
		chosen := fmt.Sprintf("UDP ports %d-%d", base, base+state.UDPPortSlots-1)
		if first {
			a.p("  First start here, so om takes free ones: %s (`om config` changes them).", chosen)
		} else {
			fmt.Fprintf(a.Out, "  Use free ones instead? %s [Y/n] ", chosen)
			line, err := a.In.ReadString('\n')
			if answer := strings.ToLower(py.Strip(line)); (err != nil && line == "") || (answer != "" && answer != "y" && answer != "yes") {
				a.p("    Ports left as they are.")
				return
			}
		}
		a.useUDPPort(base)
		return
	}
	s, ok := a.freePortSet()
	if !ok {
		a.p("    No free set of ports found; see docs/TROUBLESHOOTING.md.")
		return
	}
	http, https := a.Settings().EdgePorts()
	if a.coreIsMine(rt) || (a.firstTaken(http, 1) == 0 && a.firstTaken(https, 1) == 0 && a.firstUDPTaken(https, 1) == 0) {
		s.http, s.https = http, https // the front door is not the problem: it stays
	}
	chosen := fmt.Sprintf("http %d, https %d, port blocks from %d, %d, %d and %d", s.http, s.https, s.private, s.public, s.stream, s.udp)
	if first {
		a.p("  First start here, so om takes free ones: %s (`om config` changes them).", chosen)
	} else {
		fmt.Fprintf(a.Out, "  Use free ones instead? %s [Y/n] ", chosen)
		line, err := a.In.ReadString('\n')
		if answer := strings.ToLower(py.Strip(line)); (err != nil && line == "") || (answer != "" && answer != "y" && answer != "yes") {
			a.p("    Ports left as they are.")
			return
		}
	}
	a.usePorts(s)
}

func (a *App) useUDPPort(base int) {
	out := a.Out
	kv := "OM_UDP_PORT_BASE=" + strconv.Itoa(base)
	a.Out = io.Discard
	err := a.runOm("config", "set", kv)
	a.Out = out
	if err != nil {
		a.p("  \033[31m✗ %s: %s\033[0m", kv, err)
		return
	}
	udp, _ := a.Settings().UDPPortBase()
	state.SetUDPPortBase(udp)
	a.p("  \033[32m✓ This om now uses UDP ports %d-%d\033[0m", udp, udp+state.UDPPortSlots-1)
}

// usePorts writes a port set into om.env and takes it for the rest of this command.
func (a *App) usePorts(s portSet) {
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
	udp, _ := a.Settings().UDPPortBase()
	state.SetUDPPortBase(udp)
	state.SetGuestPorts(a.Settings().GuestPorts())
	a.p("  \033[32m✓ This om now uses its own ports: %s/\033[0m", a.BaseURL(""))
}
