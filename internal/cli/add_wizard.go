package cli

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Chitakasa/om/internal/scaffold"
	"github.com/Chitakasa/om/internal/wizard"
	"github.com/Chitakasa/om/internal/workspace"
)

// What `om add --from` and `om edit` ask about a service beyond scaffold.AddArgs, and how they show it. The questions
// themselves are the add flow's sections (add_flow.go).

// addAnswers are what the questions collect beyond what scaffold.AddArgs already holds.
type addAnswers struct {
	kind      string // web, tcp, worker or project
	allow     string // om.net.allow, "" for no restriction
	egress    string // "" (none), "learn", "internet", or a comma list of hosts
	mem, cpus string
	update    string // "", "hold" or "auto"
	waive     string // om.policy.allow, set when the choices need an explicit waiver
	logOff    bool
	authOff   bool // om.auth=off
	tcpPort   int
}

// labels are the extra labels the answers write (scope and the dashboard card go through AddArgs).
func (w addAnswers) labels() []scaffold.KV {
	var kv []scaffold.KV
	add := func(k, v string) {
		if v != "" {
			kv = append(kv, scaffold.KV{Key: k, Value: v})
		}
	}
	if w.kind == "tcp" {
		add("om.tcp", strconv.Itoa(w.tcpPort))
	}
	add("om.net.allow", w.allow)
	if w.authOff {
		add("om.auth", "off")
	}
	add("om.egress", w.egress)
	add("om.mem", w.mem)
	add("om.cpus", w.cpus)
	add("om.update", w.update)
	if w.logOff {
		add("om.log", "off")
	}
	add("om.policy.allow", w.waive)
	return kv
}

func pick(cond bool, yes, no string) string {
	if cond {
		return yes
	}
	return no
}

func portCheck(s string) string {
	if n, err := strconv.Atoi(s); err != nil || n < 1 || n > 65535 {
		return "Type a port number from 1 to 65535."
	}
	return ""
}

// askServiceName asks for the name of a new service: one not used in services/ or projects/.
func askServiceName(p *wizard.Prompter, root string) (string, error) {
	return p.Ask("Name (lowercase letters, digits and -)", "", func(s string) string {
		n := strings.ReplaceAll(strings.ToLower(s), " ", "-")
		switch {
		case !workspace.IsSafeName(n):
			return "Use lowercase letters, digits and - only."
		}
		for _, kind := range []string{"services", "projects"} {
			if _, err := os.Stat(filepath.Join(root, kind, n)); err == nil {
				return n + " already exists here."
			}
		}
		return ""
	})
}

func (a *App) summaryRow(what, value, lbl string) {
	if lbl != "" {
		lbl = "   [" + lbl + "]"
	}
	a.p("  %-12s %s%s", what, value, lbl)
}

// summaryChoices prints the answers that become labels, in words, each with the label it writes.
func (a *App) summaryChoices(args scaffold.AddArgs, w addAnswers) {
	scope, label := "this machine and your VPN devices", "dashboard.scope=private"
	if args.Public {
		scope, label = "this machine, your VPN devices and your local network", "dashboard.scope=public"
	}
	a.summaryRow("Reached by", scope, label)
	if w.allow != "" {
		a.summaryRow("  only from", w.allow, "om.net.allow="+w.allow)
	}
	if w.authOff {
		a.summaryRow("om's login", "skipped: the app's own accounts protect it", "om.auth=off")
	}
	out := "nothing (it cannot reach the internet)"
	switch w.egress {
	case "":
	case "learn":
		out = "om records what it uses, then you allow it"
	case "internet":
		out = "anything on the internet"
	case "audit":
		out = "anything on the internet, and om records it"
	default:
		out = "only " + w.egress
	}
	a.summaryRow("Outbound", out, pick(w.egress != "", "om.egress="+w.egress, ""))
	if w.mem != "" || w.cpus != "" {
		var parts []string
		if w.mem != "" {
			parts = append(parts, "memory "+w.mem)
		}
		if w.cpus != "" {
			parts = append(parts, "cpus "+w.cpus)
		}
		a.summaryRow("Limits", strings.Join(parts, ", "), "")
	}
	if w.update != "" {
		a.summaryRow("Updates", map[string]string{"hold": "hold (never changes unless you say)", "auto": "automatic, reverted if the health check fails"}[w.update], "om.update="+w.update)
	}
	if w.logOff {
		a.summaryRow("Logging", "leaves no trace", "om.log=off")
	}
}
