package cli

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Chitakasa/om/internal/scaffold"
	"github.com/Chitakasa/om/internal/wizard"
)

// `om add --ai`: om has no AI of its own. It names the file with om's rules for a compose file (to attach to any chat
// AI), copies a short request with the app's name, asks for the file the AI wrote, and brings it in like `om add
// --from`: staged, edited, checked against the policy and shown before anything is kept. No link: many chat AIs cannot
// open one. The answer is untrusted text like any other compose file someone else wrote.

var errAskAI = errors.New("ask the AI") // the import: om would refuse the AI's file

// rulesFile is docs/COMPOSE-RULES.md of this om, with the rest of its docs: the AI writes only labels it knows.
func (a *App) rulesFile() (string, error) {
	for _, d := range a.docFiles() {
		if d.name == "compose-rules" {
			return d.path, nil
		}
	}
	return "", errors.New("om's rules for a chat AI (docs/COMPOSE-RULES.md) are missing from this install: run `om upgrade`")
}

// aboutPlaceholder ends the request: the user says what the app is in the chat.
const aboutPlaceholder = "(Describe the app here: what it is, its website or image if you know it, which of your folders it uses, and whether it needs the internet.)"

// aiRequest is what the user pastes into a chat AI, with the rules file attached.
func aiRequest(name string) string {
	return "Write a compose.yml for om. Follow the rules and fill in the template in the attached file, COMPOSE-RULES.md:\n" +
		"return the whole template with every commented line kept, and reply with only the finished file, in one\n" +
		"code block. If no file is attached, say so and stop: do not guess the rules.\n" +
		"First search the web for the newest stable release, its image tag and its current setup: not from memory.\n" +
		"\n## What it runs\n\nIts name in om: " + name + "\n\n" + aboutPlaceholder + "\n"
}

// aiFixRequest asks the AI for a new version of its file: what om would refuse.
func aiFixRequest(file string, problems []string) string {
	var b strings.Builder
	b.WriteString("om would not take the compose.yml you wrote as it is. Change only that, keep the rest, follow the same rules\n" +
		"(COMPOSE-RULES.md), and reply with the whole file in one code block.\n\nom said:\n")
	for _, p := range problems {
		b.WriteString("- " + p + "\n")
	}
	b.WriteString("\nYour file was:\n\n```yaml\n" + strings.TrimRight(file, "\n") + "\n```\n")
	return b.String()
}

// extractCompose is the compose file in a chat answer: the first fenced block with a top-level services: key, or the
// whole text when it is the file itself; "" when there is none.
func extractCompose(text string) string {
	text = strings.NewReplacer("\r\n", "\n", " ", " ").Replace(text) // web pages copy non-breaking spaces
	hasServices := func(lines []string) bool {
		for _, l := range lines {
			if strings.HasPrefix(l, "services:") {
				return true
			}
		}
		return false
	}
	join := func(lines []string) string { return strings.TrimSpace(strings.Join(lines, "\n")) + "\n" }
	lines := strings.Split(text, "\n")
	var block []string
	in, fenced := false, false
	for _, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			fenced = true
			if in && hasServices(block) {
				return join(block)
			}
			in, block = !in, nil
			continue
		}
		if in {
			block = append(block, l)
		}
	}
	switch {
	case in && hasServices(block): // the closing fence was not copied
		return join(block)
	case !fenced && hasServices(lines):
		return join(lines)
	}
	return ""
}

// copyCommands are the programs that put their input on the desktop's clipboard, best first.
func (a *App) copyCommands() [][]string {
	have := func(n string) bool { _, err := a.LookPath(n); return err == nil }
	var c [][]string
	switch a.GOOS {
	case "darwin":
		if have("pbcopy") {
			c = append(c, []string{"pbcopy"})
		}
	case "windows":
		if have("powershell") {
			c = append(c, []string{"powershell", "-NoProfile", "-NonInteractive", "-Command",
				"[Console]::InputEncoding=[Text.Encoding]::UTF8; Set-Clipboard -Value ([Console]::In.ReadToEnd())"})
		}
	default:
		if a.Getenv("WAYLAND_DISPLAY") != "" && have("wl-copy") {
			c = append(c, []string{"wl-copy"})
		}
		if a.Getenv("DISPLAY") != "" && have("xclip") {
			c = append(c, []string{"xclip", "-selection", "clipboard"})
		}
		if a.Getenv("DISPLAY") != "" && have("xsel") {
			c = append(c, []string{"xsel", "--clipboard", "--input"})
		}
	}
	return c
}

func (a *App) copyText(s string) bool {
	for _, c := range a.copyCommands() {
		if a.Feed(c, s) == 0 {
			return true
		}
	}
	return false
}

// handOver puts a request for the AI on the clipboard, and prints it when show is set (the short first one) or when
// there is no clipboard program; then it asks the terminal to copy it (OSC 52, which many terminals honour).
func (a *App) handOver(text, then string, show bool) {
	copied, rule := a.copyText(text), strings.Repeat("─", 78)
	if show || !copied {
		a.p("\n%s\n%s\n%s", rule, strings.TrimRight(text, "\n"), rule)
	}
	if copied {
		a.p("\n  \033[32m✓ Request copied.\033[0m %s", then)
		return
	}
	if _, plain := a.Out.(ansiStripper); !plain { // a terminal: no escape sequences otherwise
		fmt.Fprintf(a.Out, "\033]52;c;%s\a", base64.StdEncoding.EncodeToString([]byte(text)))
	}
	a.p("  No clipboard program found (on Linux: wl-clipboard, xclip or xsel): copy the text between the lines. %s", then)
}

// askAnswer asks for the file the AI wrote (a saved chat answer will do).
func askAnswer(p *wizard.Prompter) (string, error) {
	var got string
	_, err := p.Ask("\nPath of that compose.yml", "", func(s string) string {
		if s = strings.Trim(s, `"'`); s == "" {
			return "Type the path of the file (Ctrl-D cancels)."
		}
		b, err := os.ReadFile(expandUser(s))
		if err != nil {
			return s + ": om cannot read it."
		}
		if got = extractCompose(string(b)); got == "" {
			return "That file holds no compose file (no services: line)."
		}
		return ""
	})
	return got, err
}

// cmdAddAI is `om add --ai`, and the wizard's "a full app you describe".
func (a *App) cmdAddAI(root, wsID string, ns Namespace, args scaffold.AddArgs) error {
	rules, err := a.rulesFile()
	if err != nil {
		return Die("%s", err)
	}
	if !a.Interactive {
		if args.Name == "" {
			return Die("Usage: om add <name> --ai   (prints the request for a chat AI; in a terminal om guides you through it)")
		}
		if ns.Str("from") == "" {
			a.print(aiRequest(args.Name))
			fmt.Fprintf(a.Err, "Attach %s to a chat AI and paste this. Save its answer, then run: om add %s --ai --from <the file> --yes\n", rules, args.Name)
			return nil
		}
		return a.addAIAnswer(root, wsID, ns, args)
	}
	cancelled := func() error { a.p("Cancelled: nothing was added."); return Exit(1) }
	p := &wizard.Prompter{In: a.In, Out: a.Out}
	if args.Name == "" {
		if args.Name, err = askServiceName(p, root); err != nil {
			return cancelled()
		}
	}
	tmp, err := os.MkdirTemp("", "om-ai-")
	if err != nil {
		return Die("%s", err)
	}
	defer os.RemoveAll(tmp)
	file := filepath.Join(tmp, "compose.yml")
	ns["ai"], ns["from_label"] = true, "the chat AI's answer"
	next := ns.Str("from") // a file the user already has: read it first, ask the AI only to fix it
	if next == "" {
		a.p("\n  Attach this file to a chat AI:\n    \033[1m%s\033[0m", rules)
		a.handOver(aiRequest(args.Name), "Paste it with the file, say what the app is, and save the compose.yml it writes.", true)
	}
	for {
		var answer string
		if next != "" {
			b, rerr := os.ReadFile(expandUser(next))
			if rerr != nil {
				return Die("%s", rerr)
			}
			answer, next = extractCompose(string(b)), ""
		} else if answer, err = askAnswer(p); err != nil {
			return cancelled()
		}
		if err := os.WriteFile(file, []byte(answer), 0o600); err != nil {
			return Die("%s", err)
		}
		s, err := a.importCompose(root, wsID, ns, args, file)
		var problems []string
		switch {
		case err == nil:
			return a.keepImport(root, wsID, s)
		case errors.Is(err, wizard.ErrCancelled):
			return cancelled()
		case errors.Is(err, errAskAI):
			problems = s.problems
		default:
			a.p("\n  \033[31mom cannot use this file:\033[0m %s", err)
			problems = []string{err.Error()}
		}
		a.handOver(aiFixRequest(answer, problems), "Paste it into the same chat and save the new compose.yml.", false)
	}
}

// addAIAnswer is `om add NAME --ai --from FILE` with no terminal (the control panel): the AI's answer, checked like any
// compose file; kept with --yes when om has nothing to refuse, else what to tell the AI is printed and nothing is kept.
func (a *App) addAIAnswer(root, wsID string, ns Namespace, args scaffold.AddArgs) error {
	b, err := os.ReadFile(expandUser(ns.Str("from")))
	if err != nil {
		return Die("%s", err)
	}
	answer := extractCompose(string(b))
	tmp, err := os.MkdirTemp("", "om-ai-")
	if err != nil {
		return Die("%s", err)
	}
	defer os.RemoveAll(tmp)
	file := filepath.Join(tmp, "compose.yml")
	if err := os.WriteFile(file, []byte(answer), 0o600); err != nil {
		return Die("%s", err)
	}
	ns["ai"], ns["from_label"] = true, "the chat AI's answer"
	s, err := a.importCompose(root, wsID, ns, args, file)
	var problems []string
	switch {
	case err == nil:
		return a.keepImport(root, wsID, s)
	case errors.Is(err, errAskAI):
		problems = s.problems
	default:
		problems = []string{err.Error()}
	}
	a.p("\n\033[31mNothing was added.\033[0m Give the AI this, then try its new answer:\n")
	a.print(aiFixRequest(answer, problems))
	return Exit(1)
}
