package localui

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

const listJSON = `[{"id":"lab","path":"/srv/lab","exists":true},{"id":"gone","path":"/srv/gone","exists":false}]`

// fake answers like om would and records every command it was asked to run.
type fake struct {
	mu    sync.Mutex
	calls []string
	block chan struct{} // when set, a command other than `list` waits for it (or for its context)
	ended chan string
}

func (f *fake) run(ctx context.Context, dir string, argv []string, w io.Writer) int {
	line := dir + "$ " + strings.Join(argv[1:], " ")
	f.mu.Lock()
	f.calls = append(f.calls, line)
	f.mu.Unlock()
	switch strings.Join(argv[1:], " ") {
	case "list --json":
		io.WriteString(w, listJSON)
		return 0
	case "status --json":
		io.WriteString(w, `{"core":{"om_caddy":"running"},"workspace":{"id":"lab","services":[{"service":"web","containers":{"lab_web":"running"},"scope":"private"}]}}`)
		return 0
	case "routes --json":
		io.WriteString(w, `{"routes":[{"service":"web","urls":{"this_machine":"http://lab.web.localhost/"}}]}`)
		return 0
	case "backup list --json":
		io.WriteString(w, `[]`)
		return 0
	case "config show --json":
		io.WriteString(w, `{"OM_DOMAINS":"off"}`)
		return 0
	}
	if f.block != nil {
		io.WriteString(w, "started\n")
		select {
		case <-f.block:
		case <-ctx.Done():
			if f.ended != nil {
				f.ended <- line
			}
			return 130
		}
	}
	io.WriteString(w, "ran "+strings.Join(argv[1:], " ")+"\n")
	return 0
}

func (f *fake) last() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[len(f.calls)-1]
}

func newServer(t *testing.T) (*Server, *fake, string) {
	f := &fake{}
	s := &Server{Om: "om", Engine: "", Run: f.run}
	ln, url, err := s.Listen("0")
	if err != nil {
		t.Fatal(err)
	}
	ln.Close()
	return s, f, url[strings.Index(url, "#")+1:]
}

func do(s *Server, method, path, host, remote, body string, hdr map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host = host
	r.RemoteAddr = remote
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

const loop = "127.0.0.1:5555"

func post(s *Server, tok, body string) *httptest.ResponseRecorder {
	return do(s, "POST", "/api/action", s.host, loop, body, map[string]string{"X-Om-Token": tok, "Content-Type": "application/json"})
}

func TestEveryCheckRefuses(t *testing.T) {
	s, _, tok := newServer(t)
	host := s.host
	port := host[strings.LastIndex(host, ":")+1:]
	good := map[string]string{"X-Om-Token": tok}
	with := func(k, v string) map[string]string { return map[string]string{"X-Om-Token": tok, k: v} }
	cases := []struct {
		name, method, path, host, remote string
		hdr                              map[string]string
		want                             int
	}{
		{"ok", "GET", "/api/view/version", host, loop, good, 200},
		{"localhost name", "GET", "/api/view/version", "localhost:" + port, loop, good, 200},
		{"no token", "GET", "/api/view/version", host, loop, nil, 401},
		{"no token, workspaces", "GET", "/api/workspaces", host, loop, nil, 401},
		{"no token, logs", "GET", "/api/logs/lab/web", host, loop, nil, 401},
		{"wrong token", "GET", "/api/view/version", host, loop, map[string]string{"X-Om-Token": tok[:63] + "x"}, 401},
		{"rebinding host", "GET", "/api/view/version", "evil.example:80", loop, good, 403},
		{"rebinding host, right port", "GET", "/api/view/version", "evil.example:" + port, loop, good, 403},
		{"no host", "GET", "/api/view/version", "", loop, good, 403},
		{"remote peer", "GET", "/api/view/version", host, "192.168.1.5:5555", good, 403},
		{"remote peer, page", "GET", "/", host, "10.0.0.2:1", nil, 403},
		{"cross origin", "GET", "/api/view/version", host, loop, with("Origin", "https://evil.example"), 403},
		{"cross-site fetch", "GET", "/api/view/version", host, loop, with("Sec-Fetch-Site", "cross-site"), 403},
		{"same-site fetch", "GET", "/api/view/version", host, loop, with("Sec-Fetch-Site", "same-site"), 403},
		{"post a view", "POST", "/api/view/version", host, loop, good, 405},
		{"put", "PUT", "/api/action", host, loop, good, 405},
		{"delete", "DELETE", "/api/workspaces", host, loop, good, 405},
		{"get the action", "GET", "/api/action", host, loop, good, 405},
		{"unknown view", "GET", "/api/view/start", host, loop, good, 404},
		{"unknown path", "GET", "/etc/passwd", host, loop, nil, 404},
		{"unknown workspace", "GET", "/api/workspace/nope", host, loop, good, 404},
		{"gone workspace", "GET", "/api/workspace/gone", host, loop, good, 404},
		{"bad workspace id", "GET", "/api/workspace/a..b", host, loop, good, 404},
		{"traversal is cleaned to another path first", "GET", "/api/workspace/../views", host, loop, good, 307},
		{"logs: option as service", "GET", "/api/logs/lab/-f", host, loop, good, 404},
		{"logs: unknown workspace", "GET", "/api/logs/nope/web", host, loop, good, 404},
	}
	for _, c := range cases {
		if w := do(s, c.method, c.path, c.host, c.remote, "", c.hdr); w.Code != c.want {
			t.Errorf("%s: %d, want %d", c.name, w.Code, c.want)
		}
	}
}

func TestActionsAreCheckedAndConfirmed(t *testing.T) {
	s, f, tok := newServer(t)
	cases := []struct {
		name, body string
		want       int
		ran        string // the command line the fake saw last, when it ran
	}{
		{"start a service", `{"action":"start","workspace":"lab","target":"web"}`, 200, "/srv/lab$ start web"},
		{"stop a workspace", `{"action":"stop","workspace":"lab"}`, 200, "/srv/lab$ stop"},
		{"restart", `{"action":"restart","workspace":"lab","target":"web"}`, 200, "/srv/lab$ restart web"},
		{"option as service", `{"action":"start","workspace":"lab","target":"--build"}`, 400, ""},
		{"path as service", `{"action":"start","workspace":"lab","target":"../x"}`, 400, ""},
		{"unknown workspace", `{"action":"start","workspace":"nope"}`, 404, ""},
		{"gone workspace", `{"action":"start","workspace":"gone"}`, 404, ""},
		{"no workspace", `{"action":"start"}`, 404, ""},
		{"unknown action", `{"action":"remove","workspace":"lab","target":"web"}`, 404, ""},
		{"shell-ish action", `{"action":"start; rm -rf /","workspace":"lab"}`, 404, ""},
		{"unknown field", `{"action":"start","workspace":"lab","argv":["rm"]}`, 400, ""},
		{"not JSON", `action=start`, 400, ""},
		{"domains on without confirm", `{"action":"domains.enable"}`, 412, ""},
		{"domains on, wrong word", `{"action":"domains.enable","confirm":"yes"}`, 412, ""},
		{"domains on", `{"action":"domains.enable","confirm":"on"}`, 200, "$ public enable"},
		{"domains off", `{"action":"domains.disable"}`, 200, "$ public disable"},
		{"core restart without confirm", `{"action":"core.restart","target":"om_caddy"}`, 412, ""},
		{"core restart", `{"action":"core.restart","target":"om_caddy","confirm":"om_caddy"}`, 200, "$ core restart om_caddy"},
		{"core restart, odd name", `{"action":"core.restart","target":"--all","confirm":"--all"}`, 400, ""},
		{"set a setting", `{"action":"config.set","key":"OM_ACME_EMAIL","value":"me@example.com"}`, 200, "$ config set OM_ACME_EMAIL=me@example.com"},
		{"set: lower-case key", `{"action":"config.set","key":"om_policy","value":"warn"}`, 400, ""},
		{"set: key with =", `{"action":"config.set","key":"OM_A=B","value":"x"}`, 400, ""},
		{"set: newline", `{"action":"config.set","key":"OM_POLICY","value":"warn\nOM_SIGNED=warn"}`, 400, ""},
		{"set: too long", `{"action":"config.set","key":"OM_POLICY","value":"` + strings.Repeat("a", 1025) + `"}`, 400, ""},
		{"unset", `{"action":"config.unset","key":"OM_POLICY"}`, 200, "$ config unset OM_POLICY"},
		{"back up", `{"action":"backup","workspace":"lab"}`, 200, "/srv/lab$ backup now"},
		{"verify", `{"action":"backup.verify","workspace":"lab","value":"20261202T010203Z"}`, 200, "/srv/lab$ backup verify 20261202T010203Z"},
		{"verify a path", `{"action":"backup.verify","workspace":"lab","value":"/etc"}`, 400, ""},
		{"restore without confirm", `{"action":"restore","workspace":"lab","value":"20261202T010203Z"}`, 412, ""},
		{"restore, wrong word", `{"action":"restore","workspace":"lab","value":"20261202T010203Z","confirm":"yes"}`, 412, ""},
		{"restore a path", `{"action":"restore","workspace":"lab","value":"../../x","confirm":"lab"}`, 400, ""},
		{"restore an option", `{"action":"restore","workspace":"lab","value":"--yes","confirm":"lab"}`, 400, ""},
		{"restore", `{"action":"restore","workspace":"lab","value":"20261202T010203Z","confirm":"lab"}`, 200, "/srv/lab$ restore 20261202T010203Z --yes"},
	}
	for _, c := range cases {
		w := post(s, tok, c.body)
		if w.Code != c.want {
			t.Errorf("%s: %d, want %d (%s)", c.name, w.Code, c.want, strings.TrimSpace(w.Body.String()))
			continue
		}
		if c.ran != "" {
			if got := f.last(); !strings.HasSuffix(got, c.ran) {
				t.Errorf("%s: ran %q, want %q", c.name, got, c.ran)
			}
			if !strings.Contains(w.Body.String(), "[om exited with code 0]") {
				t.Errorf("%s: no exit line in %q", c.name, w.Body.String())
			}
		}
	}
	if w := do(s, "POST", "/api/action", s.host, loop, `{"action":"stop","workspace":"lab"}`, map[string]string{"X-Om-Token": tok, "Content-Type": "text/plain"}); w.Code != 415 {
		t.Errorf("a form post must be refused: %d", w.Code)
	}
	if w := post(s, tok, `{"action":"config.set","key":"OM_POLICY","value":"`+strings.Repeat("a", maxBody)+`"}`); w.Code != 400 {
		t.Errorf("an oversized body must be refused: %d", w.Code)
	}
}

func TestOneActionAtATimeAndAbortEndsTheChild(t *testing.T) {
	s, f, tok := newServer(t)
	f.block = make(chan struct{})
	f.ended = make(chan string, 1)
	srv := httptest.NewUnstartedServer(s.Handler())
	srv.Start()
	defer srv.Close()
	// the test server listens on another port: point the session at it
	s.host = srv.Listener.Addr().String()
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, "POST", srv.URL+"/api/action", strings.NewReader(`{"action":"restart","workspace":"lab"}`))
	req.Header.Set("X-Om-Token", tok)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 8)
	if n, _ := resp.Body.Read(buf); !strings.HasPrefix(string(buf[:n]), "started") {
		t.Fatalf("output is not streamed: %q", buf[:n])
	}
	if s.active.Load() != 1 {
		t.Error("a running action keeps the session from idling out")
	}
	// a second action while the first runs
	req2, _ := http.NewRequest("POST", srv.URL+"/api/action", strings.NewReader(`{"action":"stop","workspace":"lab"}`))
	req2.Header.Set("X-Om-Token", tok)
	req2.Header.Set("Content-Type", "application/json")
	if r2, err := http.DefaultClient.Do(req2); err != nil || r2.StatusCode != http.StatusConflict {
		t.Errorf("second action: %v %v", r2, err)
	}
	cancel() // the page stops reading
	resp.Body.Close()
	select {
	case line := <-f.ended:
		if !strings.HasSuffix(line, "restart") {
			t.Errorf("ended %q", line)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("closing the page must end the child")
	}
}

func TestLogsAreLimited(t *testing.T) {
	s, f, tok := newServer(t)
	w := do(s, "GET", "/api/logs/lab/web?follow=1", s.host, loop, "", map[string]string{"X-Om-Token": tok})
	if w.Code != 200 || !strings.HasSuffix(f.last(), "/srv/lab$ logs web -n 200 -f") {
		t.Fatalf("%d %q", w.Code, f.last())
	}
	s.Handler() // allocates the semaphore
	for i := 0; i < maxLogs; i++ {
		s.logs <- struct{}{}
	}
	if w := do(s, "GET", "/api/logs/lab/web", s.host, loop, "", map[string]string{"X-Om-Token": tok}); w.Code != http.StatusTooManyRequests {
		t.Errorf("log streams are capped: %d", w.Code)
	}
}

func TestWorkspaceAndJSONViews(t *testing.T) {
	s, f, tok := newServer(t)
	hdr := map[string]string{"X-Om-Token": tok}
	w := do(s, "GET", "/api/workspace/lab", s.host, loop, "", hdr)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"routes":{"routes"`) || !strings.Contains(w.Body.String(), `"status":{"core"`) {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if !strings.HasPrefix(f.last(), "/srv/lab$ ") {
		t.Errorf("workspace commands run in its folder: %q", f.last())
	}
	for _, p := range []string{"/api/workspaces", "/api/core", "/api/settings", "/api/stats", "/api/views", "/api/backups/lab"} {
		if w := do(s, "GET", p, s.host, loop, "", hdr); w.Code != 200 || w.Header().Get("Content-Type") != "application/json" {
			t.Errorf("%s: %d %s", p, w.Code, w.Header().Get("Content-Type"))
		}
	}
}

func TestViewsAndActionsChangeNothingTheyDoNotName(t *testing.T) {
	forbidden := map[string]bool{"start": true, "stop": true, "restart": true, "update": true, "remove": true, "rm": true, "add": true,
		"edit": true, "sync": true, "down": true, "apply": true, "enable": true, "disable": true, "config": true, "reload": true, "prune": true}
	for _, v := range Views {
		for _, a := range v.Args {
			if forbidden[a] {
				t.Errorf("report %s runs %q", v.Name, a)
			}
		}
	}
	for name := range Actions {
		for _, bad := range []string{"remove", "rm", "uninstall", "firewall", "boot", "secrets", "shell", "rollback", "update", "sync", "schedule"} {
			if strings.Contains(name, bad) {
				t.Errorf("action %q is not in the first version", name)
			}
		}
	}
}

func TestPageNeedsNoTokenButHoldsNoData(t *testing.T) {
	s, f, _ := newServer(t)
	w := do(s, "GET", "/", s.host, loop, "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "<title>om control</title>") {
		t.Fatalf("page: %d", w.Code)
	}
	if len(f.calls) != 0 {
		t.Error("the page alone must run nothing")
	}
	for _, p := range []string{"/app.js", "/app.css"} {
		if do(s, "GET", p, s.host, loop, "", nil).Code != 200 {
			t.Errorf("%s not served", p)
		}
	}
	csp := w.Header().Get("Content-Security-Policy")
	for _, want := range []string{"default-src 'none'", "script-src 'self'", "frame-ancestors 'none'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP lacks %q: %s", want, csp)
		}
	}
	if strings.Contains(w.Body.String(), "<script>") || strings.Contains(w.Body.String(), "style=") {
		t.Error("no inline script or style")
	}
}

func TestOutputIsCut(t *testing.T) {
	s, _, tok := newServer(t)
	s.Run = func(_ context.Context, _ string, _ []string, w io.Writer) int {
		w.Write([]byte(strings.Repeat("a", maxOutput*2)))
		return 0
	}
	if w := do(s, "GET", "/api/view/version", s.host, loop, "", map[string]string{"X-Om-Token": tok}); w.Body.Len() > maxOutput {
		t.Errorf("%d bytes", w.Body.Len())
	}
}

func TestServesOnLoopbackOnlyAndStopsWhenIdle(t *testing.T) {
	s := &Server{Run: (&fake{}).run, Idle: time.Second}
	ln, url, err := s.Listen("0")
	if err != nil {
		t.Fatal(err)
	}
	if !ln.Addr().(*net.TCPAddr).IP.IsLoopback() {
		t.Fatalf("listens on %v", ln.Addr())
	}
	if !strings.HasPrefix(url, "http://127.0.0.1:") || len(url[strings.Index(url, "#")+1:]) != 64 {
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

func TestExecRunsAndReportsTheExitCode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses /bin/sh")
	}
	var b strings.Builder
	if code := Exec(context.Background(), t.TempDir(), []string{"/bin/sh", "-c", "echo hi; exit 3"}, &b); code != 3 || b.String() != "hi\n" {
		t.Errorf("%d %q", code, b.String())
	}
	if code := Exec(context.Background(), t.TempDir(), []string{"/nonexistent/om"}, &b); code != 127 {
		t.Errorf("missing program: %d", code)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	Exec(ctx, t.TempDir(), []string{"/bin/sh", "-c", "sleep 30 & sleep 30"}, io.Discard)
	if time.Since(start) > 5*time.Second {
		t.Error("cancel must end the child and its group")
	}
}

func TestTokensDiffer(t *testing.T) {
	if NewToken() == NewToken() {
		t.Error("tokens repeat")
	}
}
