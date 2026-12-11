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
	if !a.allowAsked(f, cfg, asks) {
		t.Fatalf("a yes must allow it:\n%s", out.String())
	}
	b, _ := os.ReadFile(f)
	if !strings.Contains(string(b), `om.policy.allow=mounts,devices`) || !strings.Contains(out.String(), "sensitive host path") {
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
		if a.allowAsked(f, cfg, asks) {
			t.Fatalf("%q must not allow it", in)
		}
		if b, _ := os.ReadFile(f); strings.Contains(string(b), policy.AllowLabel) {
			t.Fatalf("%q wrote the label:\n%s", in, b)
		}
	}
}
