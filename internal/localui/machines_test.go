package localui

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestMachinesOpenOnlyConfiguredOnesOncePerSession(t *testing.T) {
	s, _, tok := newServer(t)
	s.Machines = []Machine{{Name: "vps", Host: "me@vps.example"}, {Name: "pi", Host: "pi@raspberrypi"}}
	calls := 0
	s.Tunnel = func(_ context.Context, m Machine) (string, error) {
		calls++
		if m.Name == "pi" {
			return "", errors.New("Permission denied (publickey)")
		}
		return "http://127.0.0.1:41000/#" + strings.Repeat("ab", 32), nil
	}
	hdr := map[string]string{"X-Om-Token": tok}
	if w := do(s, "GET", "/api/machines", s.host, loop, "", hdr); w.Code != 200 || !strings.Contains(w.Body.String(), `"host":"me@vps.example"`) || strings.Contains(w.Body.String(), "41000") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	for i := 0; i < 2; i++ {
		if w := postJSON(s, tok, "/api/machine", `{"name":"vps"}`); w.Code != 200 || !strings.Contains(w.Body.String(), "127.0.0.1:41000") {
			t.Fatalf("open: %d %s", w.Code, w.Body.String())
		}
	}
	if calls != 1 {
		t.Errorf("one tunnel per machine and session: %d", calls)
	}
	if w := do(s, "GET", "/api/machines", s.host, loop, "", hdr); !strings.Contains(w.Body.String(), "41000") {
		t.Errorf("an open machine's address is listed: %s", w.Body.String())
	}
	if w := postJSON(s, tok, "/api/machine", `{"name":"pi"}`); w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "publickey") {
		t.Errorf("a failed login: %d %s", w.Code, w.Body.String())
	}
	for _, body := range []string{`{"name":"evil.example"}`, `{"name":"me@vps.example"}`, `{"name":"vps","host":"evil"}`, `{}`} {
		if w := postJSON(s, tok, "/api/machine", body); w.Code < 400 {
			t.Errorf("%s: %d", body, w.Code)
		}
	}
	if w := do(s, "POST", "/api/machine", s.host, loop, `{"name":"vps"}`, map[string]string{"Content-Type": "application/json"}); w.Code != 401 {
		t.Errorf("needs the token: %d", w.Code)
	}
	if !postPath("/api/machine") || postPath("/api/machines") {
		t.Error("POST paths")
	}
}
