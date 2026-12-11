package cli

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/policy"
)

func askedFile(t *testing.T) (string, map[string]any, []policy.Ask) {
	t.Helper()
	f := filepath.Join(t.TempDir(), "compose.yml")
	os.WriteFile(f, []byte("services:\n  app:\n    image: i\n    labels:\n      - \"dashboard.name=App\"\n"), 0o644)
	cfg := map[string]any{"services": map[string]any{"app": map[string]any{"image": "i", "labels": map[string]any{"dashboard.name": "App"}}}}
	return f, cfg, []policy.Ask{{Service: "app", Rule: "mounts", Msg: "app: volume /home/u/.ssh — engine socket or sensitive host path"}, {Service: "app", Rule: "devices", Msg: "app: devices: passes host devices into the container"}}
}

func TestADangerousRuleNeedsAYesAndTheYesIsWrittenToTheFile(t *testing.T) {
	a, _, _, _ := bootStartApp(t)
	var out bytes.Buffer
	a.Out, a.Err = &out, &out
	a.Interactive = true
	a.In = bufio.NewReader(strings.NewReader("y\n"))
	f, cfg, asks := askedFile(t)
	if !a.allowAsked("ws", f, cfg, policy.Verdict{Ask: asks, Found: map[string][]policy.Found{"app": {{Rule: "mounts", Msg: asks[0].Msg}, {Rule: "devices", Msg: asks[1].Msg}}}}) {
		t.Fatalf("a yes must allow it:\n%s", out.String())
	}
	b, _ := os.ReadFile(f)
	if !strings.Contains(string(b), `om.policy.allow=mounts,devices`) || !strings.Contains(string(b), `om.policy.seen=`) || !strings.Contains(out.String(), "sensitive host path") {
		t.Fatalf("file:\n%s\nout:\n%s", b, out.String())
	}
}

func TestWithoutATerminalOrWithANoTheAnswerIsNo(t *testing.T) {
	for _, in := range []string{"", "n\n", "\n"} {
		a, _, _, _ := bootStartApp(t)
		var out bytes.Buffer
		a.Out, a.Err = &out, &out
		a.Interactive = in != ""
		a.In = bufio.NewReader(strings.NewReader(in))
		f, cfg, asks := askedFile(t)
		if a.allowAsked("ws", f, cfg, policy.Verdict{Ask: asks, Found: map[string][]policy.Found{"app": {{Rule: "mounts", Msg: asks[0].Msg}, {Rule: "devices", Msg: asks[1].Msg}}}}) {
			t.Fatalf("%q must not allow it", in)
		}
		if b, _ := os.ReadFile(f); strings.Contains(string(b), policy.AllowLabel) {
			t.Fatalf("%q wrote the label:\n%s", in, b)
		}
	}
}

func TestAnImportedFileCannotAllowItselfExceptions(t *testing.T) {
	text := "services:\n  app:\n    image: i\n    expose:\n      - \"80\"\n    labels:\n      - \"dashboard.name=App\"\n      - \"om.policy.allow=mounts,egress\"\n      - \"om.policy.seen=abc123abc123\"\n"
	p := &project{dir: t.TempDir(), files: []string{"compose.yml"}, orig: map[string]string{"compose.yml": text}}
	texts, changes, _, err := p.apply(nil, "app", "ws", "app", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := texts["compose.yml"]
	if strings.Contains(got, "om.policy") || !strings.Contains(got, "dashboard.name=App") {
		t.Fatalf("the waiver must go and the rest stay:\n%s", got)
	}
	if !strings.Contains(strings.Join(changes, "\n"), "removed om.policy.allow") {
		t.Fatalf("the user must be told: %v", changes)
	}
}

func TestTheImportProofAcceptsTheRemovedWaiver(t *testing.T) {
	svc := func(labels ...any) map[string]any {
		return map[string]any{"image": "i", "container_name": "ws_app", "expose": []any{"80"}, "networks": map[string]any{"default": nil}, "labels": labels}
	}
	before := map[string]any{"services": map[string]any{"app": svc("om.policy.allow=mounts", "om.policy.seen=x", "dashboard.name=App")}}
	after := map[string]any{"services": map[string]any{"app": svc("dashboard.name=App")}, "networks": map[string]any{"default": map[string]any{"external": true}}}
	for _, bad := range verifyImport(before, after, nil, "app", "ws", "app") {
		if strings.Contains(bad, "om.policy") {
			t.Errorf("the removed waiver must not count as a loss: %s", bad)
		}
	}
}
