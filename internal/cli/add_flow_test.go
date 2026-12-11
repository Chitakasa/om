package cli

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/flow"
	"github.com/Chitakasa/om/internal/scaffold"
)

// The add flow is the only place the questions of `om add` live, for the terminal and the panel alike: every option of
// the command is reachable from it, and it gives nothing the command does not take.
func TestTheAddFlowCoversEveryAddOption(t *testing.T) {
	a, _, _ := wizardApp(t, "")
	f := a.addFlow()
	targets := f.Targets()
	dests := map[string]bool{}
	for _, x := range addCommand().Args {
		dests[x.Dest] = true
		if x.Dest == "interactive" || x.Dest == "yes" || x.Dest == "label" { // the questions themselves; the panel's Go; labels by key
			continue
		}
		if !slices.Contains(targets, x.Dest) {
			t.Errorf("--%s has no question in the add flow: add one, so the terminal and the panel offer it", x.Dest)
		}
	}
	for _, tg := range targets {
		if k, ok := strings.CutPrefix(tg, "label:"); ok {
			if !scaffold.KnownLabel(k) {
				t.Errorf("the add flow sets %s, a label om does not know", k)
			}
		} else if !dests[tg] {
			t.Errorf("the add flow gives %q, which om add does not take", tg)
		}
	}
}

func TestEveryFlowCheckIsKnownAndEveryStepIsWhole(t *testing.T) {
	a, _, _ := wizardApp(t, "")
	for _, f := range a.Flows() {
		for _, s := range f.All() {
			if s.Check != "" && !slices.Contains(flowChecks, s.Check) {
				t.Errorf("%s/%s: no check named %q", f.Key, s.ID, s.Check)
			}
			if s.ID == "" || s.Ask == "" || s.Kind == "" {
				t.Errorf("%s: a step without id, question or kind: %+v", f.Key, s)
			}
			if s.Kind == flow.Choice && len(s.Options) == 0 {
				t.Errorf("%s/%s: a choice with no options", f.Key, s.ID)
			}
		}
	}
	check := a.flowCheck(t.TempDir())
	for _, c := range flowChecks { // each refuses something
		bad := map[string]string{"cpus": "-1", "mem": "lots", "port": "0", "file": "/nonexistent/x", "script-folder": "../x", "script-name": "a b",
			"card": `say "hi"`, "command": `a\b`, "start": "a\"b", "domain": "a b", "abs-path": "rel", "git": "ftp://x", "ref": "-x", "run": "ls", "env": "x",
			"secret": "A", "net": "nope", "hosts": "a b", "name": "A B", "image": "a b"}[c]
		if check(c, bad, flow.Answers{}) == "" {
			t.Errorf("check %s took %q", c, bad)
		}
	}
}

// The page sends only arguments the command table has: a renamed or removed option fails here, not in a browser.
func TestThePanelSendsOnlyArgumentsTheCommandsHave(t *testing.T) {
	b, err := os.ReadFile("../localui/web/app.js")
	if err != nil {
		t.Fatal(err)
	}
	params := map[string]map[string]bool{}
	for _, o := range PanelOps(commands, helpGroups) {
		params[o.Key] = map[string]bool{}
		for _, p := range o.Params {
			params[o.Key][p.Name] = true
		}
	}
	calls := regexp.MustCompile(`(?:call|capture)\("([a-z ]+)",\s*(?:"[^"]*"|[A-Za-z_][\w.]*),\s*\{([^}]*)\}`).FindAllStringSubmatch(string(b), -1)
	if len(calls) < 10 {
		t.Fatalf("found only %d calls: the pattern no longer matches the page", len(calls))
	}
	key := regexp.MustCompile(`(?:^|,)\s*([a-z_]+)\s*:`)
	for _, c := range calls {
		ps, ok := params[c[1]]
		if !ok {
			t.Errorf("the page runs %q, which is not a command", c[1])
			continue
		}
		for _, k := range key.FindAllStringSubmatch(c[2], -1) {
			if !ps[k[1]] {
				t.Errorf("the page sends %s to %q, which takes no such argument", k[1], c[1])
			}
		}
	}
}
