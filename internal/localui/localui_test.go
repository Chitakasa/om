package localui

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

const listJSON = `[{"id":"lab","path":"/srv/lab","exists":true},{"id":"gone","path":"/srv/gone","exists":false}]`

// fake answers like om would and records every command it was asked to run, and what it read on stdin.
type fake struct {
	mu    sync.Mutex
	calls []string
	stdin map[string]string
	block chan struct{} // when set, a command other than `list` waits for it (or for its context)
	ended chan string
	list  string // `om list --json` (default listJSON)
}

func (f *fake) run(ctx context.Context, dir string, argv []string, in io.Reader, w io.Writer) int {
	line := dir + "$ " + strings.Join(argv[1:], " ")
	f.mu.Lock()
	f.calls = append(f.calls, line)
	if len(argv) > 1 && argv[1] == "shell" { // a shell: answers each line it reads, until its input ends
		f.mu.Unlock()
		sc := bufio.NewScanner(in)
		for sc.Scan() {
			io.WriteString(w, "got: "+sc.Text()+"\n")
		}
		if ctx.Err() != nil {
			return 130
		}
		return 0
	}
	if in != nil {
		b, _ := io.ReadAll(in)
		if f.stdin == nil {
			f.stdin = map[string]string{}
		}
		f.stdin[line] = string(b)
	}
	f.mu.Unlock()
	if argv[0] == "podman" && len(argv) > 1 && argv[1] == "events" {
		io.WriteString(w, `{"Status":"start"}`+"\n"+`{"Status":"died"}`+"\n")
		select {
		case <-time.After(1500 * time.Millisecond):
		case <-ctx.Done():
		}
		return 0
	}
	if argv[0] == "podman" && len(argv) > 1 {
		switch argv[1] {
		case "inspect":
			io.WriteString(w, `[{"Name":"lab_web","Image":"sha256:abc","Created":"2026-12-01","RestartCount":2,
				"State":{"Status":"running","StartedAt":"2026-12-02","Health":{"Status":"healthy"}},
				"Config":{"Image":"nginx:1.27","User":"101","Env":["PATH=/usr/bin","API_TOKEN=s3cret-value"],"Labels":{"dashboard.port":"8080"}},
				"HostConfig":{"Memory":536870912,"ReadonlyRootfs":true,"CapDrop":["ALL"]},
				"Mounts":[{"Type":"volume","Name":"lab_data","Source":"/v","Destination":"/data","RW":true}],
				"NetworkSettings":{"Networks":{"lab_net":{},"om_core_net":{}}}}]`)
			return 0
		case "images", "volume", "network":
			io.WriteString(w, `[{"Id":"x","Name":"`+argv[1]+`"}]`)
			return 0
		}
	}
	if len(argv) > 2 && argv[1] == "check" {
		b, _ := os.ReadFile(argv[2])
		io.WriteString(w, "checked "+argv[2]+"\n")
		if strings.Contains(string(b), "privileged") {
			io.WriteString(w, "refused: privileged\n")
			return 1
		}
		return 0
	}
	switch strings.Join(argv[1:], " ") {
	case "list --json":
		if f.list != "" {
			io.WriteString(w, f.list)
		} else {
			io.WriteString(w, listJSON)
		}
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

func text(name string) Param          { return Param{Name: name, Kind: "text"} }
func need(name string) Param          { return Param{Name: name, Kind: "text", Required: true} }
func flag(name, f, kind string) Param { return Param{Name: name, Flag: f, Kind: kind} }

// testOps is a slice of the CLI's table, one of each kind (the CLI's own test holds the real table to the parser).
var testOps = []Op{
	{Key: "start", Words: []string{"start"}, Class: Change, Workspace: "need", Params: []Param{text("target"), flag("build", "--build", "bool")}},
	{Key: "stop", Words: []string{"stop"}, Class: Change, Workspace: "need", Params: []Param{text("target"), {Name: "all", Flag: "--all", Kind: "bool", Raise: Danger}}},
	{Key: "version", Words: []string{"version"}, Class: Read},
	{Key: "doctor", Words: []string{"doctor"}, Class: Read, Params: []Param{flag("json", "--json", "bool")}},
	{Key: "core restart", Words: []string{"core", "restart"}, Class: Danger, Params: []Param{{Name: "services", Kind: "list"}}},
	{Key: "remove", Words: []string{"remove"}, Class: Danger, Workspace: "need", Confirm: "@service", Yes: "--yes", Params: []Param{need("service"), flag("data", "--data", "bool")}},
	{Key: "public enable", Words: []string{"public", "enable"}, Class: Danger, Confirm: "on"},
	{Key: "config set", Words: []string{"config", "set"}, Class: Change, Params: []Param{need("arg")}},
	{Key: "logs", Words: []string{"logs"}, Class: Read, Workspace: "need", Params: []Param{need("service"), flag("tail", "--tail", "int")}},
	{Key: "edit", Words: []string{"edit"}, Class: Change, Workspace: "need", Params: []Param{need("service"), {Name: "scope", Flag: "--scope", Kind: "text", Choices: []string{"public", "private"}}, flag("label", "--label", "list")}},
	{Key: "firewall apply", Words: []string{"firewall", "apply"}, Class: Sudo, Reason: "it loads the host firewall"},
	{Key: "shell", Words: []string{"shell"}, Class: Terminal, Workspace: "need", Reason: "a shell needs a terminal", Params: []Param{need("service")}},
	{Key: "uninstall", Words: []string{"uninstall"}, Class: Never, Reason: "it removes om"},
	{Key: "auth set", Words: []string{"auth", "set"}, Class: Change, Stdin: "twice", Params: []Param{need("user"), {Name: SecretParam, Kind: "secret", Required: true, Help: "Password"}}},
	{Key: "secrets set", Words: []string{"secrets", "set"}, Class: Change, Workspace: "need", Stdin: "raw", Params: []Param{need("file"), {Name: SecretParam, Kind: "secret", Required: true, Help: "Value"}}},
	{Key: "secrets migrate", Words: []string{"secrets", "migrate"}, Class: Change, Workspace: "need", Params: []Param{text("file"), text("destination")}},
	{Key: "init", Words: []string{"init"}, Class: Change, Workspace: "folder", Params: []Param{text("name")}},
	{Key: "restore", Words: []string{"restore"}, Class: Danger, Workspace: "need", Yes: "--yes", Params: []Param{need("backup")}},
	{Key: "rollback", Words: []string{"rollback"}, Class: Danger, Workspace: "need", Params: []Param{{Name: "generation", Kind: "int"}}},
	{Key: "status", Words: []string{"status"}, Class: Read, Workspace: "may"},
}

func newServer(t *testing.T) (*Server, *fake, string) {
	f := &fake{}
	s := &Server{Om: "om", Engine: "", Run: f.run, Ops: testOps}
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
	return do(s, "POST", "/api/run", s.host, loop, body, map[string]string{"X-Om-Token": tok, "Content-Type": "application/json"})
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
		{"ok", "GET", "/api/commands", host, loop, good, 200},
		{"localhost name", "GET", "/api/commands", "localhost:" + port, loop, good, 200},
		{"no token", "GET", "/api/commands", host, loop, nil, 401},
		{"no token, workspaces", "GET", "/api/workspaces", host, loop, nil, 401},
		{"no token, logs", "GET", "/api/logs/lab/web", host, loop, nil, 401},
		{"no token, events", "GET", "/api/events", host, loop, nil, 401},
		{"wrong token", "GET", "/api/commands", host, loop, map[string]string{"X-Om-Token": tok[:63] + "x"}, 401},
		{"rebinding host", "GET", "/api/commands", "evil.example:80", loop, good, 403},
		{"rebinding host, right port", "GET", "/api/commands", "evil.example:" + port, loop, good, 403},
		{"no host", "GET", "/api/commands", "", loop, good, 403},
		{"remote peer", "GET", "/api/commands", host, "192.168.1.5:5555", good, 403},
		{"remote peer, page", "GET", "/", host, "10.0.0.2:1", nil, 403},
		{"cross origin", "GET", "/api/commands", host, loop, with("Origin", "https://evil.example"), 403},
		{"cross-site fetch", "GET", "/api/commands", host, loop, with("Sec-Fetch-Site", "cross-site"), 403},
		{"same-site fetch", "GET", "/api/commands", host, loop, with("Sec-Fetch-Site", "same-site"), 403},
		{"post a report", "POST", "/api/commands", host, loop, good, 405},
		{"put", "PUT", "/api/run", host, loop, good, 405},
		{"delete", "DELETE", "/api/workspaces", host, loop, good, 405},
		{"get the runner", "GET", "/api/run", host, loop, good, 405},
		{"the old action endpoint is gone", "POST", "/api/action", host, loop, good, 405},
		{"unknown path", "GET", "/etc/passwd", host, loop, nil, 404},
		{"unknown workspace", "GET", "/api/workspace/nope", host, loop, good, 404},
		{"gone workspace", "GET", "/api/workspace/gone", host, loop, good, 404},
		{"bad workspace id", "GET", "/api/workspace/a..b", host, loop, good, 404},
		{"traversal is cleaned to another path first", "GET", "/api/workspace/../commands", host, loop, good, 307},
		{"logs: option as service", "GET", "/api/logs/lab/-f", host, loop, good, 404},
		{"logs: unknown workspace", "GET", "/api/logs/nope/web", host, loop, good, 404},
		{"events without an engine", "GET", "/api/events", host, loop, good, 404},
	}
	for _, c := range cases {
		if w := do(s, c.method, c.path, c.host, c.remote, "", c.hdr); w.Code != c.want {
			t.Errorf("%s: %d, want %d", c.name, w.Code, c.want)
		}
	}
}

func TestRunChecksEveryArgument(t *testing.T) {
	s, f, tok := newServer(t)
	folder := t.TempDir()
	tmp := os.TempDir()
	js := func(s string) string { b, _ := json.Marshal(s); return string(b) } // a path as a JSON string (Windows paths have \)
	cases := []struct {
		name, body string
		want       int
		ran        string // the command line the fake saw last, when it ran
		stdin      string // what it read
	}{
		{"start a service", `{"op":"start","workspace":"lab","args":{"target":"web"}}`, 200, "/srv/lab$ start web", ""},
		{"start, rebuilt", `{"op":"start","workspace":"lab","args":{"target":"web","build":true}}`, 200, "/srv/lab$ start web --build", ""},
		{"a false flag is left out", `{"op":"start","workspace":"lab","args":{"build":false}}`, 200, "/srv/lab$ start", ""},
		{"stop a workspace", `{"op":"stop","workspace":"lab"}`, 200, "/srv/lab$ stop", ""},
		{"stop --all is a danger", `{"op":"stop","workspace":"lab","args":{"all":true}}`, 412, "", ""},
		{"stop --all, confirmed", `{"op":"stop","workspace":"lab","args":{"all":true},"confirm":"lab"}`, 200, "/srv/lab$ stop --all", ""},
		{"option as a service", `{"op":"start","workspace":"lab","args":{"target":"--build"}}`, 400, "", ""},
		{"a flag as text", `{"op":"start","workspace":"lab","args":{"build":"yes"}}`, 400, "", ""},
		{"text as a flag", `{"op":"start","workspace":"lab","args":{"target":true}}`, 400, "", ""},
		{"unknown argument", `{"op":"start","workspace":"lab","args":{"argv":["rm"]}}`, 400, "", ""},
		{"unknown field", `{"op":"start","workspace":"lab","argv":["rm"]}`, 400, "", ""},
		{"not JSON", `op=start`, 400, "", ""},
		{"unknown command", `{"op":"rm","workspace":"lab"}`, 404, "", ""},
		{"shell-ish command", `{"op":"start; rm -rf /","workspace":"lab"}`, 404, "", ""},
		{"no workspace", `{"op":"start"}`, 400, "", ""},
		{"unknown workspace", `{"op":"start","workspace":"nope"}`, 404, "", ""},
		{"gone workspace", `{"op":"start","workspace":"gone"}`, 404, "", ""},
		{"a report, anywhere", `{"op":"version"}`, 200, tmp + "$ version", ""},
		{"a report with a flag", `{"op":"doctor","args":{"json":true}}`, 200, "$ doctor --json", ""},
		{"status, in a workspace", `{"op":"status","workspace":"lab"}`, 200, "/srv/lab$ status", ""},
		{"status, anywhere", `{"op":"status"}`, 200, tmp + "$ status", ""},
		{"core restart, unconfirmed", `{"op":"core restart","args":{"services":["om_caddy"]}}`, 412, "", ""},
		{"core restart", `{"op":"core restart","args":{"services":["om_caddy"]},"confirm":"core"}`, 200, "$ core restart om_caddy", ""},
		{"core restart, an option", `{"op":"core restart","args":{"services":["--all"]},"confirm":"core"}`, 400, "", ""},
		{"core restart, not a list", `{"op":"core restart","args":{"services":"om_caddy"},"confirm":"core"}`, 400, "", ""},
		{"remove, the workspace is not the word", `{"op":"remove","workspace":"lab","args":{"service":"web"},"confirm":"lab"}`, 412, "", ""},
		{"remove", `{"op":"remove","workspace":"lab","args":{"service":"web"},"confirm":"web"}`, 200, "/srv/lab$ remove web --yes", ""},
		{"remove with data", `{"op":"remove","workspace":"lab","args":{"service":"web","data":true},"confirm":"web"}`, 200, "/srv/lab$ remove web --data --yes", ""},
		{"remove, no service", `{"op":"remove","workspace":"lab","confirm":""}`, 400, "", ""},
		{"domains on, wrong word", `{"op":"public enable","confirm":"yes"}`, 412, "", ""},
		{"domains on", `{"op":"public enable","confirm":"on"}`, 200, "$ public enable", ""},
		{"set a setting", `{"op":"config set","args":{"arg":"OM_ACME_EMAIL=me@example.com"}}`, 200, "$ config set OM_ACME_EMAIL=me@example.com", ""},
		{"set: newline", `{"op":"config set","args":{"arg":"OM_POLICY=warn\nOM_SIGNED=warn"}}`, 400, "", ""},
		{"set: too long", `{"op":"config set","args":{"arg":"OM_POLICY=` + strings.Repeat("a", 1025) + `"}}`, 400, "", ""},
		{"logs, a number as text", `{"op":"logs","workspace":"lab","args":{"service":"web","tail":"50"}}`, 200, "/srv/lab$ logs web --tail=50", ""},
		{"logs, a number", `{"op":"logs","workspace":"lab","args":{"service":"web","tail":20}}`, 200, "/srv/lab$ logs web --tail=20", ""},
		{"logs, not a number", `{"op":"logs","workspace":"lab","args":{"service":"web","tail":"many"}}`, 400, "", ""},
		{"logs, a fraction", `{"op":"logs","workspace":"lab","args":{"service":"web","tail":1.5}}`, 400, "", ""},
		{"edit, not a choice", `{"op":"edit","workspace":"lab","args":{"service":"web","scope":"world"}}`, 400, "", ""},
		{"edit, a choice and labels", `{"op":"edit","workspace":"lab","args":{"service":"web","scope":"public","label":["a=1","b=-x"]}}`, 200, "/srv/lab$ edit web --scope=public --label=a=1 --label=b=-x", ""},
		{"edit, a label with a newline", `{"op":"edit","workspace":"lab","args":{"service":"web","label":["a=1\nb"]}}`, 400, "", ""},
		{"edit, too many labels", `{"op":"edit","workspace":"lab","args":{"service":"web","label":[` + strings.Repeat(`"a=1",`, 40) + `"a=1"]}}`, 400, "", ""},
		{"sudo is never run", `{"op":"firewall apply"}`, 403, "", ""},
		{"a terminal's command is never run", `{"op":"shell","workspace":"lab","args":{"service":"web"}}`, 403, "", ""},
		{"never", `{"op":"uninstall"}`, 403, "", ""},
		{"auth set, no password", `{"op":"auth set","args":{"user":"alice"}}`, 400, "", ""},
		{"auth set, a password with a newline", `{"op":"auth set","args":{"user":"alice","_stdin":"a\nb"}}`, 400, "", ""},
		{"auth set", `{"op":"auth set","args":{"user":"alice","_stdin":"pw1234"}}`, 200, "$ auth set alice", "pw1234\npw1234\n"},
		{"a secret, as it is", `{"op":"secrets set","workspace":"lab","args":{"file":"web/key","_stdin":"line 1\nline 2"}}`, 200, "/srv/lab$ secrets set web/key", "line 1\nline 2"},
		{"a gap before a positional", `{"op":"secrets migrate","workspace":"lab","args":{"destination":"web/key"}}`, 400, "", ""},
		{"init, a relative folder", `{"op":"init","folder":"apps"}`, 400, "", ""},
		{"init, an unclean folder", `{"op":"init","folder":` + js(folder+"/../x") + `}`, 400, "", ""},
		{"init, no such folder", `{"op":"init","folder":` + js(filepath.Join(folder, "nope")) + `}`, 400, "", ""},
		{"init", `{"op":"init","folder":` + js(folder) + `,"args":{"name":"apps"}}`, 200, folder + "$ init apps", ""},
		{"restore", `{"op":"restore","workspace":"lab","args":{"backup":"20261202T010203Z"},"confirm":"lab"}`, 200, "/srv/lab$ restore 20261202T010203Z --yes", ""},
		{"restore an option", `{"op":"restore","workspace":"lab","args":{"backup":"--yes"},"confirm":"lab"}`, 400, "", ""},
		{"rollback", `{"op":"rollback","workspace":"lab","args":{"generation":3},"confirm":"lab"}`, 200, "/srv/lab$ rollback 3", ""},
		{"rollback, a negative number", `{"op":"rollback","workspace":"lab","args":{"generation":-1},"confirm":"lab"}`, 400, "", ""},
	}
	for _, c := range cases {
		n := len(f.calls)
		w := post(s, tok, c.body)
		if w.Code != c.want {
			t.Errorf("%s: %d, want %d (%s)", c.name, w.Code, c.want, strings.TrimSpace(w.Body.String()))
			continue
		}
		if c.ran == "" {
			for _, call := range f.calls[n:] {
				if !strings.HasSuffix(call, "$ list --json") {
					t.Errorf("%s: ran %q", c.name, call)
				}
			}
			continue
		}
		got := f.last()
		if !strings.HasSuffix(got, c.ran) {
			t.Errorf("%s: ran %q, want %q", c.name, got, c.ran)
		}
		if f.stdin[got] != c.stdin {
			t.Errorf("%s: stdin %q, want %q", c.name, f.stdin[got], c.stdin)
		}
		if !strings.Contains(w.Body.String(), "[om exited with code 0]") {
			t.Errorf("%s: no exit line in %q", c.name, w.Body.String())
		}
	}
	if w := do(s, "POST", "/api/run", s.host, loop, `{"op":"stop","workspace":"lab"}`, map[string]string{"X-Om-Token": tok, "Content-Type": "text/plain"}); w.Code != 415 {
		t.Errorf("a form post must be refused: %d", w.Code)
	}
	if w := post(s, tok, `{"op":"config set","args":{"arg":"`+strings.Repeat("a", maxBody)+`"}}`); w.Code != 400 {
		t.Errorf("an oversized body must be refused: %d", w.Code)
	}
}

func TestDryRunShowsTheCommandAndRunsNothing(t *testing.T) {
	s, f, tok := newServer(t)
	cases := []struct{ body, command, class, confirm string }{
		{`{"op":"remove","workspace":"lab","args":{"service":"web"},"dry":true}`, "om remove web --yes", "danger", "web"},
		{`{"op":"firewall apply","dry":true}`, "om firewall apply", "sudo", ""},
		{`{"op":"shell","workspace":"lab","args":{"service":"web"},"dry":true}`, "om shell web", "terminal", ""},
		{`{"op":"edit","workspace":"lab","args":{"service":"web","label":["a=it's"]},"dry":true}`, `om edit web '--label=a=it'\''s'`, "change", ""},
		{`{"op":"auth set","args":{"user":"alice","_stdin":"pw1234"},"dry":true}`, "om auth set alice", "change", ""},
	}
	for _, c := range cases {
		w := post(s, tok, c.body)
		var got struct{ Command, Class, Confirm, Dir string }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil {
			t.Errorf("%s: %d %s", c.body, w.Code, w.Body.String())
			continue
		}
		if got.Command != c.command || got.Class != c.class || got.Confirm != c.confirm {
			t.Errorf("%s: %+v", c.body, got)
		}
		if strings.Contains(w.Body.String(), "pw1234") {
			t.Error("a secret is never echoed")
		}
	}
	for _, call := range f.calls {
		if !strings.HasSuffix(call, "$ list --json") {
			t.Errorf("a dry run ran %q", call)
		}
	}
}

func TestCommandsListHidesWhatOnlyTheServerUses(t *testing.T) {
	s, _, tok := newServer(t)
	w := do(s, "GET", "/api/commands", s.host, loop, "", map[string]string{"X-Om-Token": tok})
	var ops []map[string]any
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &ops) != nil || len(ops) != len(testOps) {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "--yes") || strings.Contains(w.Body.String(), `"Confirm"`) {
		t.Error("the confirm word and the added --yes stay on the server")
	}
}

func TestReportsRunBesideAChangeButChangesWait(t *testing.T) {
	s, _, tok := newServer(t)
	s.Handler()
	s.busy.Lock()
	if w := post(s, tok, `{"op":"version"}`); w.Code != 200 {
		t.Errorf("a report waits for nothing: %d", w.Code)
	}
	if w := post(s, tok, `{"op":"start","workspace":"lab"}`); w.Code != http.StatusConflict {
		t.Errorf("a second change: %d", w.Code)
	}
	s.busy.Unlock()
	for i := 0; i < maxReads; i++ {
		s.reads <- struct{}{}
	}
	if w := post(s, tok, `{"op":"version"}`); w.Code != http.StatusTooManyRequests {
		t.Errorf("reports are capped: %d", w.Code)
	}
}

func TestOneChangeAtATimeAndAbortEndsTheChild(t *testing.T) {
	s, f, tok := newServer(t)
	f.block = make(chan struct{})
	f.ended = make(chan string, 1)
	srv := httptest.NewUnstartedServer(s.Handler())
	srv.Start()
	defer srv.Close()
	// the test server listens on another port: point the session at it
	s.host = srv.Listener.Addr().String()
	runReq := func(ctx context.Context, body string) (*http.Response, error) {
		req, _ := http.NewRequestWithContext(ctx, "POST", srv.URL+"/api/run", strings.NewReader(body))
		req.Header.Set("X-Om-Token", tok)
		req.Header.Set("Content-Type", "application/json")
		return http.DefaultClient.Do(req)
	}
	ctx, cancel := context.WithCancel(context.Background())
	resp, err := runReq(ctx, `{"op":"start","workspace":"lab"}`)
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
	if r2, err := runReq(context.Background(), `{"op":"stop","workspace":"lab"}`); err != nil || r2.StatusCode != http.StatusConflict {
		t.Errorf("second action: %v %v", r2, err)
	}
	cancel() // the page stops reading
	resp.Body.Close()
	select {
	case line := <-f.ended:
		if !strings.HasSuffix(line, "start") {
			t.Errorf("ended %q", line)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("closing the page must end the child")
	}
}

func TestEventsAreDebouncedAndCarryNoContent(t *testing.T) {
	s, f, tok := newServer(t)
	s.Engine = "podman"
	w := do(s, "GET", "/api/events", s.host, loop, "", map[string]string{"X-Om-Token": tok})
	body := w.Body.String()
	if w.Code != 200 || !strings.HasPrefix(body, "ready\n") || strings.Count(body, "change\n") != 1 || !strings.HasSuffix(body, "end\n") {
		t.Fatalf("%d %q", w.Code, body)
	}
	if strings.Contains(body, "Status") {
		t.Error("events carry no content")
	}
	call := f.last()
	if !strings.Contains(call, "events --format json --filter") || !strings.Contains(call, "--filter event=start") || strings.Contains(call, "exec") {
		t.Errorf("watched %q", call)
	}
	if s.active.Load() != 0 {
		t.Error("a live view does not keep the session alive")
	}
	for i := 0; i < maxWatch; i++ {
		s.watch <- struct{}{}
	}
	if w := do(s, "GET", "/api/events", s.host, loop, "", map[string]string{"X-Om-Token": tok}); w.Code != http.StatusTooManyRequests {
		t.Errorf("live views are capped: %d", w.Code)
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
	for _, p := range []string{"/api/workspaces", "/api/core", "/api/settings", "/api/stats", "/api/commands", "/api/backups/lab"} {
		if w := do(s, "GET", p, s.host, loop, "", hdr); w.Code != 200 || w.Header().Get("Content-Type") != "application/json" {
			t.Errorf("%s: %d %s", p, w.Code, w.Header().Get("Content-Type"))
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
	s.Run = func(_ context.Context, _ string, _ []string, _ io.Reader, w io.Writer) int {
		w.Write([]byte(strings.Repeat("a", maxOutput*2)))
		return 0
	}
	if w := do(s, "GET", "/api/core", s.host, loop, "", map[string]string{"X-Om-Token": tok}); w.Body.Len() > maxOutput+1 { // + http.Error's newline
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
	if code := Exec(context.Background(), t.TempDir(), []string{"/bin/sh", "-c", "echo hi; exit 3"}, nil, &b); code != 3 || b.String() != "hi\n" {
		t.Errorf("%d %q", code, b.String())
	}
	b.Reset()
	if code := Exec(context.Background(), t.TempDir(), []string{"/bin/sh", "-c", "read a; read b; echo \"$a-$b\""}, strings.NewReader("x\ny\n"), &b); code != 0 || b.String() != "x-y\n" {
		t.Errorf("stdin: %d %q", code, b.String())
	}
	b.Reset()
	if code := Exec(context.Background(), t.TempDir(), []string{"/bin/sh", "-c", "read a || echo none"}, nil, &b); code != 0 || b.String() != "none\n" {
		t.Errorf("no stdin reads nothing: %d %q", code, b.String())
	}
	b.Reset()
	if code := Exec(context.Background(), t.TempDir(), []string{"/bin/sh", "-c", "if (exec 3</dev/tty) 2>/dev/null; then echo tty; else echo none; fi"}, nil, &b); b.String() != "none\n" {
		t.Errorf("a child has no controlling terminal: %d %q", code, b.String())
	}
	if code := Exec(context.Background(), t.TempDir(), []string{"/nonexistent/om"}, nil, &b); code != 127 {
		t.Errorf("missing program: %d", code)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	Exec(ctx, t.TempDir(), []string{"/bin/sh", "-c", "sleep 30 & sleep 30"}, nil, io.Discard)
	if time.Since(start) > 5*time.Second {
		t.Error("cancel must end the child and its group")
	}
}

func TestTokensDiffer(t *testing.T) {
	if NewToken() == NewToken() {
		t.Error("tokens repeat")
	}
}

func TestQuote(t *testing.T) {
	for in, want := range map[string]string{"web": "web", "a b": "'a b'", "": "''", "it's": `'it'\''s'`, "--label=a=1": "--label=a=1", "$(x)": "'$(x)'"} {
		if got := Quote([]string{in}); got != want {
			t.Errorf("%q: %s, want %s", in, got, want)
		}
	}
}

func TestAPageCheckingByItselfDoesNotKeepTheSession(t *testing.T) {
	s, _, tok := newServer(t)
	touched := func(hdr map[string]string) bool {
		s.mu.Lock()
		s.seen = time.Time{}
		s.mu.Unlock()
		hdr["X-Om-Token"] = tok
		do(s, "GET", "/api/stats", s.host, loop, "", hdr)
		s.mu.Lock()
		defer s.mu.Unlock()
		return !s.seen.IsZero()
	}
	if !touched(map[string]string{}) || touched(map[string]string{"X-Om-Poll": "1"}) {
		t.Error("only a request the person caused keeps the session alive")
	}
}
