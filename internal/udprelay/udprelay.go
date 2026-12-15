// Package udprelay is the datagram relay of the UDP tier (ADR 0012). The om binary, mounted in a pinned image, runs it
// as `om udp-relay run <config>` in two core containers: the edge, which holds the published ports and forwards to the
// router, and the router, which listens only on the private link and forwards to the workspace's containers. Both are
// the same machinery: a route listens on one address and relays every client's datagrams to one target, keeping a
// session (its own outgoing socket) per client so the answers find their way back, and forgetting it when it is idle.
//
// Names are looked up when a session opens, so a container that is stopped, restarted or moved costs only the sessions
// aimed at it; a route to a name that does not exist drops its datagrams and nothing else. The config is read again
// whenever its file changes, so no signal or restart is needed. Content is never logged.
package udprelay

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Chitakasa/om/internal/udpconf"
)

// Limits. A datagram larger than MaxDatagram is dropped, not cut; sessions are capped so a flood of source ports cannot
// use the container's memory.
const (
	MaxDatagram    = 16384
	MaxSessions    = 1024 // per route
	reloadEvery    = 2 * time.Second
	reapEvery      = 5 * time.Second
	resolveTimeout = 2 * time.Second
	summaryEvery   = time.Minute
	minIdle        = 5 * time.Second
)

// Check reads the config file and says whether a relay could run it.
func Check(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	_, err = udpconf.Parse(string(b))
	return err
}

// Options are what a test changes; the zero value is what the core runs.
type Options struct {
	Log        io.Writer
	ReloadEach time.Duration
	Resolve    func(ctx context.Context, host string) ([]netip.Addr, error)
}

type session struct {
	conn *net.UDPConn
	last atomic.Int64 // unix nanoseconds
}

type listener struct {
	route   udpconf.Route
	pc      *net.UDPConn
	allow   map[netip.Addr]bool
	idle    time.Duration
	resolve func(ctx context.Context, host string) ([]netip.Addr, error)
	mu      sync.Mutex
	subs    map[netip.AddrPort]*session
	drops   atomic.Int64
	done    chan struct{}
	log     io.Writer
}

func defaultResolve(ctx context.Context, host string) ([]netip.Addr, error) {
	if a, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{a}, nil
	}
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

func (l *listener) target() (*net.UDPAddr, error) {
	host, port, _ := net.SplitHostPort(l.route.Target)
	ctx, cancel := context.WithTimeout(context.Background(), resolveTimeout)
	defer cancel()
	addrs, err := l.resolve(ctx, host)
	if err != nil || len(addrs) == 0 {
		return nil, fmt.Errorf("cannot resolve %s", host)
	}
	p, _ := strconv.Atoi(port)
	return net.UDPAddrFromAddrPort(netip.AddrPortFrom(addrs[0].Unmap(), uint16(p))), nil
}

func (l *listener) serve() {
	buf := make([]byte, MaxDatagram+1)
	for {
		n, src, err := l.pc.ReadFromUDPAddrPort(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		src = netip.AddrPortFrom(src.Addr().Unmap(), src.Port())
		if len(l.allow) > 0 && !l.allow[src.Addr()] || n > MaxDatagram {
			l.drops.Add(1)
			continue
		}
		s := l.session(src)
		if s == nil {
			l.drops.Add(1)
			continue
		}
		s.last.Store(time.Now().UnixNano())
		if _, err := s.conn.Write(buf[:n]); err != nil {
			l.drops.Add(1)
		}
	}
}

// session finds or opens the client's outgoing socket; nil when the target cannot be reached or the route is full.
func (l *listener) session(src netip.AddrPort) *session {
	l.mu.Lock()
	defer l.mu.Unlock()
	if s := l.subs[src]; s != nil {
		return s
	}
	if len(l.subs) >= MaxSessions {
		return nil
	}
	t, err := l.target()
	if err != nil {
		return nil
	}
	c, err := net.DialUDP("udp", nil, t)
	if err != nil {
		return nil
	}
	s := &session{conn: c}
	s.last.Store(time.Now().UnixNano())
	l.subs[src] = s
	go func() {
		buf := make([]byte, MaxDatagram+1)
		for {
			n, err := c.Read(buf)
			if err != nil {
				if errors.Is(err, net.ErrClosed) {
					return
				}
				continue // an ICMP refusal from a target that is not there yet
			}
			if n > MaxDatagram {
				continue
			}
			s.last.Store(time.Now().UnixNano())
			l.pc.WriteToUDPAddrPort(buf[:n], src)
		}
	}()
	return s
}

func (l *listener) reap() {
	cut := time.Now().Add(-l.idle).UnixNano()
	l.mu.Lock()
	defer l.mu.Unlock()
	for k, s := range l.subs {
		if s.last.Load() < cut {
			s.conn.Close()
			delete(l.subs, k)
		}
	}
}

func (l *listener) close() {
	l.pc.Close()
	l.mu.Lock()
	for k, s := range l.subs {
		s.conn.Close()
		delete(l.subs, k)
	}
	l.mu.Unlock()
	close(l.done)
}

func start(r udpconf.Route, c *udpconf.Config, o Options) (*listener, error) {
	addr, err := net.ResolveUDPAddr("udp", r.Listen)
	if err != nil {
		return nil, err
	}
	pc, err := net.ListenUDP("udp", addr)
	if err != nil {
		return nil, err
	}
	l := &listener{route: r, pc: pc, idle: c.Idle, resolve: o.Resolve, subs: map[netip.AddrPort]*session{}, done: make(chan struct{}), log: o.Log}
	if len(c.Allow) > 0 {
		l.allow = map[netip.Addr]bool{}
		for _, a := range c.Allow {
			l.allow[a] = true
		}
	}
	go l.serve()
	return l, nil
}

func read(path string) (*udpconf.Config, string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, "", err
	}
	c, err := udpconf.Parse(string(b))
	return c, string(b), err
}

// Run relays until ctx ends. A config that cannot be read or parsed at the start is an error; one that breaks later is
// reported and the last good one keeps running.
func Run(ctx context.Context, path string, o Options) error {
	if o.Log == nil {
		o.Log = io.Discard
	}
	if o.ReloadEach == 0 {
		o.ReloadEach = reloadEvery
	}
	if o.Resolve == nil {
		o.Resolve = defaultResolve
	}
	cfg, text, err := read(path)
	if err != nil {
		return err
	}
	live := map[string]*listener{}
	apply := func(c *udpconf.Config) {
		want := map[string]udpconf.Route{}
		for _, r := range c.Routes {
			want[r.Listen] = r
		}
		for k, l := range live {
			if r, ok := want[k]; !ok || r != l.route || l.idle != c.Idle || !sameAllow(l.allow, c.Allow) {
				l.close()
				delete(live, k)
			}
		}
		for k, r := range want {
			if live[k] != nil {
				continue
			}
			l, err := start(r, c, o)
			if err != nil {
				fmt.Fprintf(o.Log, "udp-relay: cannot listen on %s: %v\n", r.Listen, err)
				continue
			}
			live[k] = l
		}
		fmt.Fprintf(o.Log, "udp-relay: %d route(s)\n", len(live))
	}
	apply(cfg)
	lastBad := ""
	reload, reap, sum := time.NewTicker(o.ReloadEach), time.NewTicker(reapEvery), time.NewTicker(summaryEvery)
	defer reload.Stop()
	defer reap.Stop()
	defer sum.Stop()
	for {
		select {
		case <-ctx.Done():
			for _, l := range live {
				l.close()
			}
			return nil
		case <-reap.C:
			for _, l := range live {
				l.reap()
			}
		case <-sum.C:
			for k, l := range live {
				if n := l.drops.Swap(0); n > 0 {
					fmt.Fprintf(o.Log, "udp-relay: %s dropped %d datagram(s) in the last minute\n", k, n)
				}
			}
		case <-reload.C:
			c, t, err := read(path)
			switch {
			case err != nil:
				if key := t + err.Error(); key != lastBad && !os.IsNotExist(err) { // said once per broken file
					lastBad = key
					fmt.Fprintf(o.Log, "udp-relay: config not applied: %v\n", err)
				}
			case t != text:
				text = t
				apply(c)
			}
		}
	}
}

func sameAllow(have map[netip.Addr]bool, want []netip.Addr) bool {
	if len(have) != len(want) {
		return false
	}
	for _, a := range want {
		if !have[a] {
			return false
		}
	}
	return true
}
