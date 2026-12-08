package cli

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/localui"
	"github.com/Chitakasa/om/internal/state"
)

// TestPanelCoversEveryCommand holds the control panel to the CLI: every command and every action has a rule, every
// rule names a real command and real arguments, and what the panel will not run says why.
func TestPanelCoversEveryCommand(t *testing.T) {
	used := map[string]bool{}
	for _, c := range commands {
		args := map[string]bool{}
		for _, g := range c.Args {
			args[g.Dest] = true
		}
		for _, key := range panelKeys(c) {
			rule, ok := panelRules[key]
			if !ok {
				t.Errorf("om %s: no panelRules entry (internal/cli/panel.go): class it read, change, danger, sudo, terminal or never", key)
				continue
			}
			used[key] = true
			names := append(append(append([]string{}, rule.only...), rule.hide...), rule.need...)
			for n := range rule.raise {
				names = append(names, n)
			}
			for n := range rule.help {
				names = append(names, n)
			}
			if strings.HasPrefix(rule.confirm, "@") {
				names = append(names, rule.confirm[1:])
			}
			for _, n := range names {
				if !args[n] {
					t.Errorf("om %s: rule names %q, which the command does not take", key, n)
				}
			}
			switch rule.class {
			case pRead, pChange, pDanger:
			case pSudo, pTerminal, pNever:
				if rule.reason == "" {
					t.Errorf("om %s: %s without a reason", key, rule.class)
				}
			default:
				t.Errorf("om %s: unknown class %q", key, rule.class)
			}
			if (rule.stdin == "") != (rule.secret == "") {
				t.Errorf("om %s: stdin and secret go together", key)
			}
			if strings.Contains(key, " ") && len(panelKeys(c)) > 1 && rule.about == "" {
				t.Errorf("om %s: an action needs its own about (its row would repeat the command's help)", key)
			}
			if rule.yes != "" && rule.class != pDanger {
				t.Errorf("om %s: --yes is only added after a confirmation", key)
			}
		}
	}
	for key := range panelRules {
		if !used[key] {
			t.Errorf("panelRules %q: no such command or action", key)
		}
	}
}

// TestPanelCommandLinesParse fills every argument of every command the panel offers and parses the command line it
// builds with om's own parser: the panel can only ever send what the CLI accepts.
func TestPanelCommandLinesParse(t *testing.T) {
	p := NewParser("test", state.Dirs{})
	ops := PanelOps(p.Commands, p.Groups)
	if len(ops) < len(commands) {
		t.Fatalf("only %d ops", len(ops))
	}
	ws := func(string) string { return "/srv/lab" }
	for _, op := range ops {
		args := map[string]any{}
		for _, x := range op.Params {
			switch {
			case x.Kind == "bool":
				args[x.Name] = true
			case x.Kind == "secret":
				args[x.Name] = "s3cret"
			case len(x.Choices) > 0:
				args[x.Name] = x.Choices[len(x.Choices)-1]
			case x.Kind == "int":
				args[x.Name] = float64(3)
			case x.Kind == "list":
				args[x.Name] = []any{"a1", "b2"}
			default:
				args[x.Name] = "v-" + x.Name
			}
		}
		req := localui.RunRequest{Op: op.Key, Workspace: "lab", Folder: t.TempDir(), Args: args}
		argv, err := localui.CommandLine(op, req, ws)
		if err != nil {
			t.Errorf("%s: %v", op.Key, err)
			continue
		}
		ns, err := p.Parse(argv)
		if err != nil {
			t.Errorf("%s: om %s: %v", op.Key, strings.Join(argv, " "), err)
			continue
		}
		for _, x := range op.Params {
			if x.Kind == "secret" {
				continue
			}
			got := fmt.Sprint(ns[x.Name])
			if got == "" || got == "<nil>" || got == "false" || got == "[]" {
				t.Errorf("%s: %s did not arrive (om %s)", op.Key, x.Name, strings.Join(argv, " "))
			}
		}
		if len(op.Words) > 1 && ns.Str("action") != op.Words[1] {
			t.Errorf("%s: action %q", op.Key, ns.Str("action"))
		}
		if strings.Contains(strings.Join(argv, " "), "s3cret") {
			t.Errorf("%s: the secret is on the command line", op.Key)
		}
	}
}

// TestPanelKeepsTerminalOnlyArgumentsOut: arguments that need a terminal, or that the scheduler or the confirmation
// owns, never reach the form.
func TestPanelKeepsTerminalOnlyArgumentsOut(t *testing.T) {
	p := NewParser("test", state.Dirs{})
	for _, op := range PanelOps(p.Commands, p.Groups) {
		for _, x := range op.Params {
			if x.Name == "interactive" || x.Name == "choose" || x.Name == "scheduled" || x.Name == "follow" ||
				(x.Name == "yes" && op.Key != "add" && op.Key != "prune" && op.Key != "uninstall") {
				t.Errorf("%s offers %s", op.Key, x.Name)
			}
		}
	}
}

// The panel's All data page is built from these: a command that answers in JSON must be there.
func TestPanelAllDataHasEveryJSONReport(t *testing.T) {
	p := NewParser("test", state.Dirs{})
	shown := map[string]bool{}
	for _, op := range PanelOps(p.Commands, p.Groups) {
		for _, x := range op.Params {
			if x.Name == "json" && op.Class == pRead {
				shown[op.Words[0]] = true
			}
		}
	}
	for _, c := range p.Commands {
		for _, g := range c.Args {
			if g.Dest == "json" && !shown[c.Name] {
				t.Errorf("om %s --json is not on the panel's All data page: keep json in its panelRules entry and class it read", c.Name)
			}
		}
	}
}
