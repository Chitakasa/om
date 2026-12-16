package udprelay

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Chitakasa/om/internal/udpconf"
)

func freePort(t *testing.T) int {
	t.Helper()
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).Port
}

// echo answers every datagram with "echo:" + it.
func echo(t *testing.T) (port int) {
	t.Helper()
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	go func() {
		b := make([]byte, 70000)
		for {
			n, a, err := c.ReadFrom(b)
			if err != nil {
				return
			}
			c.WriteTo(append([]byte("echo:"), b[:n]...), a)
		}
	}()
	return c.LocalAddr().(*net.UDPAddr).Port
}

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

func start_(t *testing.T, conf string) (path string, log *syncBuf) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "udp.conf")
	if err := os.WriteFile(path, []byte(conf), 0o644); err != nil {
		t.Fatal(err)
	}
	log = &syncBuf{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	names := map[string]string{"svc": "127.0.0.1"}
	go func() {
		done <- Run(ctx, path, Options{Log: log, ReloadEach: 20 * time.Millisecond, Resolve: func(_ context.Context, h string) ([]netip.Addr, error) {
			if ip, ok := names[h]; ok {
				return []netip.Addr{netip.MustParseAddr(ip)}, nil
			}
			return defaultResolve(context.Background(), h)
		}})
	}()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	time.Sleep(100 * time.Millisecond)
	return path, log
}

func ask(t *testing.T, port int, msg string, wait time.Duration) (string, bool) {
	t.Helper()
	c, err := net.Dial("udp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Write([]byte(msg))
	c.SetReadDeadline(time.Now().Add(wait))
	b := make([]byte, 70000)
	n, err := c.Read(b)
	return string(b[:n]), err == nil
}

func TestRelaysAndAnswersEachClientOnItsOwn(t *testing.T) {
	e, p := echo(t), freePort(t)
	start_(t, fmt.Sprintf("route 127.0.0.1:%d svc:%d\n", p, e))
	for _, m := range []string{"one", "two"} {
		if got, ok := ask(t, p, m, time.Second); !ok || got != "echo:"+m {
			t.Fatalf("%s: %q %v", m, got, ok)
		}
	}
	// one client, several datagrams, one session
	c, _ := net.Dial("udp", fmt.Sprintf("127.0.0.1:%d", p))
	defer c.Close()
	b := make([]byte, 100)
	for i := 0; i < 5; i++ {
		c.Write([]byte{byte('a' + i)})
		c.SetReadDeadline(time.Now().Add(time.Second))
		if n, err := c.Read(b); err != nil || string(b[:n]) != "echo:"+string(rune('a'+i)) {
			t.Fatalf("%d: %q %v", i, b[:n], err)
		}
	}
}

func TestADatagramThatIsTooBigIsDroppedNotCut(t *testing.T) {
	e, p := echo(t), freePort(t)
	start_(t, fmt.Sprintf("route 127.0.0.1:%d svc:%d\n", p, e))
	if got, ok := ask(t, p, strings.Repeat("x", MaxDatagram-5), time.Second); !ok || len(got) != MaxDatagram {
		t.Fatalf("a datagram at the limit: %d %v", len(got), ok)
	}
	if got, ok := ask(t, p, strings.Repeat("x", MaxDatagram+1), 300*time.Millisecond); ok {
		t.Fatalf("a datagram over the limit was relayed: %d bytes", len(got))
	}
}

func TestAnUnknownTargetDropsOnlyItsOwnDatagrams(t *testing.T) {
	e, good, bad := echo(t), freePort(t), freePort(t)
	start_(t, fmt.Sprintf("route 127.0.0.1:%d nosuchname.invalid:9\nroute 127.0.0.1:%d svc:%d\n", bad, good, e))
	if _, ok := ask(t, bad, "x", 300*time.Millisecond); ok {
		t.Fatal("answered from nowhere")
	}
	if got, ok := ask(t, good, "y", time.Second); !ok || got != "echo:y" {
		t.Fatalf("%q %v", got, ok)
	}
}

func TestOnlyAllowedSourcesAreRelayed(t *testing.T) {
	e, p := echo(t), freePort(t)
	start_(t, fmt.Sprintf("allow 10.9.9.9\nroute 127.0.0.1:%d svc:%d\n", p, e))
	if _, ok := ask(t, p, "x", 300*time.Millisecond); ok {
		t.Fatal("a source that is not allowed got through")
	}
}

func TestAChangedConfigIsTakenUpAndABrokenOneIsNot(t *testing.T) {
	e, a, b := echo(t), freePort(t), freePort(t)
	path, log := start_(t, fmt.Sprintf("route 127.0.0.1:%d svc:%d\n", a, e))
	if _, ok := ask(t, a, "x", time.Second); !ok {
		t.Fatal("first route")
	}
	os.WriteFile(path, []byte("route nonsense\n"), 0o644)
	time.Sleep(150 * time.Millisecond)
	if !strings.Contains(log.String(), "config not applied") || strings.Count(log.String(), "config not applied") != 1 {
		t.Fatalf("a broken config is said once: %q", log.String())
	}
	if _, ok := ask(t, a, "x", time.Second); !ok {
		t.Fatal("the last good config stopped working")
	}
	os.WriteFile(path, []byte(fmt.Sprintf("route 127.0.0.1:%d svc:%d\n", b, e)), 0o644)
	time.Sleep(150 * time.Millisecond)
	if got, ok := ask(t, b, "z", time.Second); !ok || got != "echo:z" {
		t.Fatalf("new route: %q %v", got, ok)
	}
	if _, ok := ask(t, a, "x", 300*time.Millisecond); ok {
		t.Fatal("a removed route still answers")
	}
}

func TestQuietSessionsAreForgotten(t *testing.T) {
	e, p := echo(t), freePort(t)
	c := &udpconf.Config{Idle: minIdle}
	l, err := start(udpconf.Route{Listen: fmt.Sprintf("127.0.0.1:%d", p), Target: fmt.Sprintf("127.0.0.1:%d", e)}, c, Options{Resolve: defaultResolve})
	if err != nil {
		t.Fatal(err)
	}
	defer l.close()
	if _, ok := ask(t, p, "x", time.Second); !ok {
		t.Fatal("no answer")
	}
	l.mu.Lock()
	n := len(l.subs)
	l.mu.Unlock()
	if n != 1 {
		t.Fatalf("%d sessions", n)
	}
	l.idle = -time.Second // past on any clock: Windows' time.Now is coarse enough to make 0 equal to the last datagram
	l.reap()
	l.mu.Lock()
	n = len(l.subs)
	l.mu.Unlock()
	if n != 0 {
		t.Fatalf("%d sessions after reap", n)
	}
}

func TestACapOnSessionsStopsAFloodOfSourcePorts(t *testing.T) {
	e := echo(t)
	l, err := start(udpconf.Route{Listen: "127.0.0.1:0", Target: fmt.Sprintf("127.0.0.1:%d", e)}, &udpconf.Config{Idle: time.Minute}, Options{Resolve: defaultResolve})
	if err != nil {
		t.Fatal(err)
	}
	defer l.close()
	for i := 0; i < MaxSessions; i++ {
		if l.session(netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(1000+i))) == nil {
			t.Fatalf("refused session %d", i)
		}
	}
	if l.session(netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), 60000)) != nil {
		t.Fatal("the cap did not hold")
	}
}

func TestRunRefusesAConfigThatIsBrokenAtTheStart(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c")
	os.WriteFile(p, []byte("bogus\n"), 0o644)
	if err := Run(context.Background(), p, Options{}); err == nil {
		t.Fatal("ran")
	}
	if err := Check(p); err == nil {
		t.Fatal("check passed")
	}
	os.WriteFile(p, []byte("route :9 a:9\n"), 0o644)
	if err := Check(p); err != nil {
		t.Fatal(err)
	}
}
