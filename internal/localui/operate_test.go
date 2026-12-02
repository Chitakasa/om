package localui

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// newWorkspace makes a real workspace folder with one compose file and points the fake's `om list` at it.
func newWorkspace(t *testing.T, f *fake) (string, string) {
	root := t.TempDir()
	dir := filepath.Join(root, "services", "web")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "compose.yml")
	if err := os.WriteFile(file, []byte("services:\n  web:\n    image: nginx:1.27\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal([]map[string]any{{"id": "lab", "path": root, "exists": true}})
	f.list = string(b)
	return root, file
}

func postJSON(s *Server, tok, path, body string) *httptest.ResponseRecorder {
	return do(s, "POST", path, s.host, loop, body, map[string]string{"X-Om-Token": tok, "Content-Type": "application/json"})
}

func TestConsoleKeepsOneShellOpenAndFeedsItLines(t *testing.T) {
	s, _, tok := newServer(t)
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	s.host = srv.Listener.Addr().String()
	req := func(ctx context.Context, path, body string) (*http.Response, error) {
		r, _ := http.NewRequestWithContext(ctx, "POST", srv.URL+path, strings.NewReader(body))
		r.Header.Set("X-Om-Token", tok)
		r.Header.Set("Content-Type", "application/json")
		return http.DefaultClient.Do(r)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	resp, err := req(ctx, "/api/console", `{"workspace":"lab","service":"web"}`)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("%v %v", resp, err)
	}
	rd := bufio.NewReader(resp.Body)
	first, _ := rd.ReadString('\n')
	id := strings.TrimSpace(strings.TrimPrefix(first, "session "))
	if len(id) != 32 {
		t.Fatalf("first line %q", first)
	}
	for _, l := range []string{"cd /tmp", "pwd"} {
		if r, err := req(context.Background(), "/api/console/"+id, `{"line":"`+l+`"}`); err != nil || r.StatusCode != 204 {
			t.Fatalf("send %q: %v %v", l, r, err)
		}
		if got, _ := rd.ReadString('\n'); got != "got: "+l+"\n" {
			t.Fatalf("echo %q", got)
		}
	}
	if r, _ := req(context.Background(), "/api/console/"+id, `{"line":"a\u0000b"}`); r.StatusCode != 400 {
		t.Errorf("a control character: %d", r.StatusCode)
	}
	if r, _ := req(context.Background(), "/api/console/nope", `{"line":"ls"}`); r.StatusCode != 404 {
		t.Errorf("unknown console: %d", r.StatusCode)
	}
	if r, _ := req(context.Background(), "/api/console/"+id, `{"eof":true}`); r.StatusCode != 204 {
		t.Errorf("eof: %d", r.StatusCode)
	}
	rest, _ := readAllWithin(rd, 5*time.Second)
	if !strings.Contains(rest, "[om exited with code 0]") {
		t.Errorf("end: %q", rest)
	}
	if r, _ := req(context.Background(), "/api/console/"+id, `{"line":"ls"}`); r.StatusCode != 404 {
		t.Errorf("an ended console is gone: %d", r.StatusCode)
	}
	for _, bad := range []string{`{"workspace":"lab","service":"-x"}`, `{"workspace":"nope","service":"web"}`, `{"workspace":"lab","service":"web","cmd":"x"}`} {
		if r, _ := req(context.Background(), "/api/console", bad); r.StatusCode < 400 {
			t.Errorf("%s: %d", bad, r.StatusCode)
		}
	}
}

func readAllWithin(rd *bufio.Reader, d time.Duration) (string, error) {
	done := make(chan string, 1)
	go func() {
		var b strings.Builder
		for {
			l, err := rd.ReadString('\n')
			b.WriteString(l)
			if err != nil {
				done <- b.String()
				return
			}
		}
	}()
	select {
	case s := <-done:
		return s, nil
	case <-time.After(d):
		return "", context.DeadlineExceeded
	}
}

func TestConsolesAreCapped(t *testing.T) {
	s, _, tok := newServer(t)
	s.Handler()
	for i := 0; i < maxConsoles; i++ {
		s.consoles[string(rune('a'+i))] = &console{}
	}
	if w := postJSON(s, tok, "/api/console", `{"workspace":"lab","service":"web"}`); w.Code != http.StatusTooManyRequests {
		t.Errorf("%d", w.Code)
	}
}

func TestInspectShowsNoEnvironmentValue(t *testing.T) {
	s, _, tok := newServer(t)
	s.Engine = "podman"
	w := do(s, "GET", "/api/inspect/lab/web", s.host, loop, "", map[string]string{"X-Om-Token": tok})
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "s3cret-value") {
		t.Fatal("an environment value left the server")
	}
	var d []Detail
	json.Unmarshal(w.Body.Bytes(), &d)
	if len(d) != 1 || d[0].Image != "nginx:1.27" || strings.Join(d[0].EnvNames, ",") != "API_TOKEN,PATH" || d[0].Health != "healthy" ||
		strings.Join(d[0].Networks, ",") != "lab_net,om_core_net" || d[0].Labels["dashboard.port"] != "8080" || len(d[0].Mounts) != 1 {
		t.Errorf("%+v", d)
	}
	for _, p := range []string{"/api/inspect/lab/nope", "/api/inspect/nope/web", "/api/inspect/lab/-x"} {
		if w := do(s, "GET", p, s.host, loop, "", map[string]string{"X-Om-Token": tok}); w.Code != 404 {
			t.Errorf("%s: %d", p, w.Code)
		}
	}
}

func TestEditorReadsAndSavesOnlyComposeFilesOnlyWhenTheyPass(t *testing.T) {
	s, f, tok := newServer(t)
	root, file := newWorkspace(t, f)
	hdr := map[string]string{"X-Om-Token": tok}
	w := do(s, "GET", "/api/files/lab", s.host, loop, "", hdr)
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != `["services/web/compose.yml"]` {
		t.Fatalf("files: %d %s", w.Code, w.Body.String())
	}
	w = do(s, "GET", "/api/file/lab?path=services/web/compose.yml", s.host, loop, "", hdr)
	var got struct{ Content, Hash string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || !strings.Contains(got.Content, "nginx:1.27") {
		t.Fatalf("read: %d %s", w.Code, w.Body.String())
	}
	os.WriteFile(filepath.Join(root, ".om", "x"), nil, 0o600)
	for _, p := range []string{"../../etc/passwd", "/etc/passwd", "services/web/../web/compose.yml", ".om/config.json", "services/web/.env", ""} {
		if w := do(s, "GET", "/api/file/lab?path="+p, s.host, loop, "", hdr); w.Code != 404 {
			t.Errorf("read %q: %d", p, w.Code)
		}
		b, _ := json.Marshal(map[string]any{"workspace": "lab", "path": p, "content": "x", "hash": got.Hash, "save": true})
		if w := postJSON(s, tok, "/api/file", string(b)); w.Code != 404 {
			t.Errorf("save %q: %d", p, w.Code)
		}
	}
	save := func(content, hash string, write bool) (*httptest.ResponseRecorder, map[string]any) {
		b, _ := json.Marshal(map[string]any{"workspace": "lab", "path": "services/web/compose.yml", "content": content, "hash": hash, "save": write})
		w := postJSON(s, tok, "/api/file", string(b))
		var res map[string]any
		json.Unmarshal(w.Body.Bytes(), &res)
		return w, res
	}
	bad := "services:\n  web:\n    image: nginx:1.27\n    privileged: true\n"
	if w, res := save(bad, got.Hash, true); w.Code != 200 || res["ok"] != false || res["saved"] != false || !strings.Contains(res["output"].(string), file) {
		t.Errorf("a refused file: %d %v", w.Code, res)
	}
	if b, _ := os.ReadFile(file); strings.Contains(string(b), "privileged") {
		t.Fatal("a refused file was saved")
	}
	good := "services:\n  web:\n    image: nginx:1.28\n"
	if _, res := save(good, got.Hash, false); res["ok"] != true || res["saved"] != false {
		t.Errorf("a check only: %v", res)
	}
	if b, _ := os.ReadFile(file); strings.Contains(string(b), "1.28") {
		t.Fatal("a check alone saved")
	}
	if w, _ := save(good, "stale", true); w.Code != http.StatusConflict {
		t.Errorf("a stale hash: %d", w.Code)
	}
	if _, res := save(good, got.Hash, true); res["saved"] != true {
		t.Errorf("save: %v", res)
	}
	if b, _ := os.ReadFile(file); string(b) != good {
		t.Errorf("saved %q", b)
	}
	if st, _ := os.Stat(file); st.Mode().Perm() != 0o640 && os.PathSeparator == '/' {
		t.Errorf("the file keeps its mode: %v", st.Mode())
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(file), ".om-ui-check-*"))
	if len(left) != 0 {
		t.Errorf("candidates left behind: %v", left)
	}
	if w, _ := save("a\x00b", got.Hash, true); w.Code != 400 {
		t.Errorf("a NUL: %d", w.Code)
	}
}

func TestStagedFilesArePrivateAndRemoved(t *testing.T) {
	s, _, tok := newServer(t)
	w := postJSON(s, tok, "/api/stage", `{"content":"services:\n  app:\n    image: x:1\n"}`)
	var res struct{ Path string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &res) != nil {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	b, err := os.ReadFile(filepath.Join(res.Path, "compose.yml"))
	if err != nil || !strings.Contains(string(b), "x:1") {
		t.Fatalf("%v %q", err, b)
	}
	if st, _ := os.Stat(s.stageDir); os.PathSeparator == '/' && st.Mode().Perm() != 0o700 {
		t.Errorf("stage folder mode %v", st.Mode())
	}
	if w := postJSON(s, tok, "/api/stage", `{"content":""}`); w.Code != 400 {
		t.Errorf("empty: %d", w.Code)
	}
	s.stages = maxStages
	if w := postJSON(s, tok, "/api/stage", `{"content":"x"}`); w.Code != http.StatusTooManyRequests {
		t.Errorf("capped: %d", w.Code)
	}
	s.cleanup()
	if _, err := os.Stat(res.Path); !os.IsNotExist(err) {
		t.Error("staged files outlive the session")
	}
}

func TestResourcesAndPostPaths(t *testing.T) {
	s, _, tok := newServer(t)
	s.Engine = "podman"
	w := do(s, "GET", "/api/resources", s.host, loop, "", map[string]string{"X-Om-Token": tok})
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"Name":"images"`) || !strings.Contains(w.Body.String(), `"Name":"network"`) {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	for p, want := range map[string]bool{"/api/run": true, "/api/console": true, "/api/console/abc": true, "/api/file": true, "/api/stage": true,
		"/api/console/a/b": false, "/api/files/lab": false, "/api/inspect/lab/web": false, "/api/resources": false} {
		if postPath(p) != want {
			t.Errorf("POST %s: %v", p, !want)
		}
	}
	for _, p := range []string{"/api/console", "/api/file", "/api/stage"} {
		if w := do(s, "POST", p, s.host, loop, `{}`, map[string]string{"X-Om-Token": tok, "Content-Type": "text/plain"}); w.Code != 415 {
			t.Errorf("%s takes JSON only: %d", p, w.Code)
		}
		if w := do(s, "POST", p, s.host, loop, `{}`, map[string]string{"Content-Type": "application/json"}); w.Code != 401 {
			t.Errorf("%s needs the token: %d", p, w.Code)
		}
	}
}
