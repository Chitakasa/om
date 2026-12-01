package localui

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newServer(t *testing.T) (*Server, string) {
	s := &Server{Run: func(args []string) (string, int) { return "ran " + strings.Join(args, " "), 0 }}
	ln, url, err := s.Listen("0")
	if err != nil {
		t.Fatal(err)
	}
	ln.Close()
	return s, strings.TrimPrefix(url[strings.Index(url, "#"):], "#")
}

func do(s *Server, method, path, host, remote string, hdr map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	r.Host = host
	r.RemoteAddr = remote
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

func TestEveryCheckRefuses(t *testing.T) {
	s, tok := newServer(t)
	host := s.host
	loop := "127.0.0.1:5555"
	good := map[string]string{"X-Om-Token": tok}
	cases := []struct {
		name         string
		method, path string
		host, remote string
		hdr          map[string]string
		want         int
	}{
		{"ok", "GET", "/api/view/version", host, loop, good, 200},
		{"localhost name", "GET", "/api/view/version", "localhost:" + host[strings.LastIndex(host, ":")+1:], loop, good, 200},
		{"no token", "GET", "/api/view/version", host, loop, nil, 401},
		{"wrong token", "GET", "/api/view/version", host, loop, map[string]string{"X-Om-Token": tok[:len(tok)-1] + "0"}, 401},
		{"empty token", "GET", "/api/views", host, loop, map[string]string{"X-Om-Token": ""}, 401},
		{"rebinding host", "GET", "/api/view/version", "evil.example:80", loop, good, 403},
		{"rebinding host, right port", "GET", "/api/view/version", "evil.example:" + host[strings.LastIndex(host, ":")+1:], loop, good, 403},
		{"no host", "GET", "/api/view/version", "", loop, good, 403},
		{"remote peer", "GET", "/api/view/version", host, "192.168.1.5:5555", good, 403},
		{"remote peer, page", "GET", "/", host, "10.0.0.2:1", nil, 403},
		{"cross origin", "GET", "/api/view/version", host, loop, map[string]string{"X-Om-Token": tok, "Origin": "https://evil.example"}, 403},
		{"fetch metadata cross-site", "GET", "/api/view/version", host, loop, map[string]string{"X-Om-Token": tok, "Sec-Fetch-Site": "cross-site"}, 403},
		{"fetch metadata same-site", "GET", "/api/view/version", host, loop, map[string]string{"X-Om-Token": tok, "Sec-Fetch-Site": "same-site"}, 403},
		{"post", "POST", "/api/view/version", host, loop, good, 405},
		{"put", "PUT", "/api/view/version", host, loop, good, 405},
		{"delete", "DELETE", "/api/views", host, loop, good, 405},
		{"unknown view", "GET", "/api/view/start", host, loop, good, 404},
		{"traversal (the mux redirects to the cleaned path, which is no view)", "GET", "/api/view/../version", host, loop, good, 307},
		{"cleaned traversal", "GET", "/api/version", host, loop, good, 404},
		{"view with args", "GET", "/api/view/version%20--x", host, loop, good, 404},
		{"unknown path", "GET", "/etc/passwd", host, loop, nil, 404},
	}
	for _, c := range cases {
		w := do(s, c.method, c.path, c.host, c.remote, c.hdr)
		if w.Code != c.want {
			t.Errorf("%s: %d, want %d", c.name, w.Code, c.want)
		}
	}
}

func TestPageNeedsNoTokenButHoldsNoData(t *testing.T) {
	s, _ := newServer(t)
	w := do(s, "GET", "/", s.host, "127.0.0.1:1", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "<title>om</title>") {
		t.Fatalf("page: %d", w.Code)
	}
	for _, p := range []string{"/app.js", "/app.css"} {
		if do(s, "GET", p, s.host, "127.0.0.1:1", nil).Code != 200 {
			t.Errorf("%s not served", p)
		}
	}
	csp := w.Header().Get("Content-Security-Policy")
	for _, want := range []string{"default-src 'none'", "script-src 'self'", "frame-ancestors 'none'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP lacks %q: %s", want, csp)
		}
	}
	if strings.Contains(w.Body.String(), "unsafe-inline") || strings.Contains(w.Body.String(), "<script>") {
		t.Error("no inline script")
	}
}

func TestViewsAreReadOnlyCommands(t *testing.T) {
	// Run must be given exactly the listed arguments, and none of them may be a command that changes anything.
	forbidden := map[string]bool{"start": true, "stop": true, "restart": true, "update": true, "remove": true, "rm": true, "add": true,
		"edit": true, "sync": true, "down": true, "apply": true, "enable": true, "disable": true, "config": true, "reload": true, "prune": true}
	for _, v := range Views {
		for _, a := range v.Args {
			if forbidden[a] {
				t.Errorf("view %s runs %q", v.Name, a)
			}
		}
		if v.Name == "domains" && v.Args[len(v.Args)-1] != "status" {
			t.Error("domains must be `public status`")
		}
		if v.Name == "firewall" && v.Args[len(v.Args)-1] != "status" {
			t.Error("firewall must be `firewall status`")
		}
	}
	s, tok := newServer(t)
	var got []string
	s.Run = func(args []string) (string, int) { got = args; return "x", 3 }
	w := do(s, "GET", "/api/view/doctor", s.host, "127.0.0.1:1", map[string]string{"X-Om-Token": tok})
	if strings.Join(got, " ") != "doctor --json" || w.Header().Get("X-Om-Exit") != "3" {
		t.Errorf("args %v exit %q", got, w.Header().Get("X-Om-Exit"))
	}
}

func TestOutputIsCut(t *testing.T) {
	s, tok := newServer(t)
	s.Run = func([]string) (string, int) { return strings.Repeat("a", maxOutput*2), 0 }
	w := do(s, "GET", "/api/view/version", s.host, "127.0.0.1:1", map[string]string{"X-Om-Token": tok})
	if w.Body.Len() > maxOutput+100 {
		t.Errorf("%d bytes", w.Body.Len())
	}
}

func TestServesOnLoopbackOnlyAndStopsWhenIdle(t *testing.T) {
	s := &Server{Run: func([]string) (string, int) { return "", 0 }, Idle: time.Second}
	ln, url, err := s.Listen("0")
	if err != nil {
		t.Fatal(err)
	}
	if !ln.Addr().(*net.TCPAddr).IP.IsLoopback() {
		t.Fatalf("listens on %v", ln.Addr())
	}
	if !strings.HasPrefix(url, "http://127.0.0.1:") || !strings.Contains(url, "/#") || len(url[strings.Index(url, "#")+1:]) != 64 {
		t.Fatalf("url %q", url)
	}
	done := make(chan error, 1)
	go func() { done <- s.Serve(context.Background(), ln) }()
	resp, err := http.Get("http://" + ln.Addr().String() + "/")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("get: %v %v", resp, err)
	}
	resp.Body.Close()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("an idle session must end")
	}
}

func TestTokensDiffer(t *testing.T) {
	if NewToken() == NewToken() {
		t.Error("tokens repeat")
	}
}
