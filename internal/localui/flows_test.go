package localui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/flow"
)

func TestFlowsComeFromTheCLIAndBecomeARunRequest(t *testing.T) {
	s, f, tok := newServer(t)
	newWorkspace(t, f)
	var gotDir string
	s.Flows = []flow.Flow{{Key: "start", Title: "Start", Command: "start", Steps: []flow.Step{
		{ID: "target", Kind: flow.Text, Ask: "Which", Arg: "target", Check: "svc"},
		{ID: "b", Kind: flow.Choice, Ask: "Build?", Options: []flow.Option{{Label: "No", Value: "no"}, {Label: "Yes", Value: "yes", Set: map[string]string{"build": "true"}}}}}}}
	s.FlowCheck = func(dir, check, v string, ans flow.Answers) string {
		gotDir = dir
		if v == "bad" {
			return "not that one"
		}
		return ""
	}
	s.FlowSuggest = func(source, v string) (map[string]string, error) { return map[string]string{"port": "5432"}, nil }
	w := do(s, "GET", "/api/flows", s.host, loop, "", map[string]string{"X-Om-Token": tok})
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"command":"start"`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	w = postJSON(s, tok, "/api/flow/check", `{"flow":"start","workspace":"lab","check":"svc","value":"bad"}`)
	if !strings.Contains(w.Body.String(), "not that one") || !strings.HasSuffix(gotDir, "") || gotDir == "" {
		t.Fatalf("%s %q", w.Body, gotDir)
	}
	w = postJSON(s, tok, "/api/flow/args", `{"flow":"start","answers":{"target":"web","b":"yes"}}`)
	var d struct {
		Op      string         `json:"op"`
		Args    map[string]any `json:"args"`
		Command string         `json:"command"`
	}
	if json.Unmarshal(w.Body.Bytes(), &d) != nil || d.Op != "start" || d.Args["target"] != "web" || d.Args["build"] != true || d.Command != "om start web --build" {
		t.Fatalf("%s", w.Body)
	}
	if w = postJSON(s, tok, "/api/flow/suggest", `{"flow":"start","source":"image","value":"postgres:16"}`); !strings.Contains(w.Body.String(), "5432") {
		t.Fatalf("%s", w.Body)
	}
	if w = postJSON(s, tok, "/api/flow/args", `{"flow":"nope"}`); w.Code != 404 {
		t.Errorf("unknown flow: %d", w.Code)
	}
	big := `{"flow":"start","answers":{` + strings.Repeat(`"k":"v",`, 0)
	for i := 0; i < maxAnswers+1; i++ {
		big += `"k` + strings.Repeat("x", i%3) + string(rune('a'+i%26)) + string(rune('a'+i/26)) + `":"v",`
	}
	if w = postJSON(s, tok, "/api/flow/args", strings.TrimSuffix(big, ",")+`}}`); w.Code != 400 {
		t.Errorf("too many answers: %d", w.Code)
	}
	if w = do(s, "GET", "/api/flows", s.host, loop, "", nil); w.Code != 401 {
		t.Errorf("no token: %d", w.Code)
	}
}
