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

// `om add --ai`: om has no AI of its own. It hands the user a request for any chat AI (om's rules for a compose file,
// as this om knows them, and what the app is), reads the AI's answer back from the clipboard or a file, and brings it
// in like `om add --from`: staged, edited, checked against the policy and shown before anything is kept. The answer is
// untrusted text like any other compose file someone else wrote.

var (
	errAskAI = errors.New("ask the AI") // the import's "Ask the AI to change it"
)

// rulesURL is where the rules of this om are published: at the commit it was built from, so the AI reads the labels
// this version knows; at main for a build with local changes or none recorded.
func (a *App) rulesURL() string {
	ref := "main"
	if len(a.Build) == 7 && strings.Trim(a.Build, "0123456789abcdef") == "" {
		ref = a.Build
	}
	return "https://raw.githubusercontent.com/Chitakasa/om/" + ref + "/docs/COMPOSE-RULES.md"
}

// errFullRules: the user asked for the rules themselves, for an AI that cannot open links.
var errFullRules = errors.New("the full rules")

// aboutPlaceholder stands under "What it runs" when the user describes the app in the chat instead.
const aboutPlaceholder = "(Describe the app here: what it is, its website or image if you know it, which of your folders it uses, and whether it needs the internet.)"

// rulesText is docs/COMPOSE-RULES.md of this om, so the AI writes only labels this version knows.
func (a *App) rulesText() (string, error) {
	for _, d := range a.docFiles() {
		if d.name == "compose-rules" {
			b, err := os.ReadFile(d.path)
			return string(b), err
		}
	}
	return "", errors.New("om's rules for a chat AI (docs/COMPOSE-RULES.md) are missing from this install: run `om upgrade`")
}

// aiRequest is what the user pastes into a chat AI: where the rules and the template are (or, for an AI that cannot
// open links, the rules themselves), then what to write, last so the user can add to it.
func aiRequest(rules, name, about string) string {
	if about = strings.TrimSpace(about); about == "" {
		about = aboutPlaceholder
	}
	if strings.HasPrefix(rules, "https://") {
		rules = "Write a compose.yml for om. First read its rules and the template to fill in: " + rules + "\n" +
			"Follow them exactly: return the whole template with every commented line kept, and reply with only the\n" +
			"finished file, in one code block. If you cannot open the link, say so and stop: do not guess the rules."
	}
	return strings.TrimRight(rules, "\n") + "\n\n## What it runs\n\nIts name in om: " + name + "\n\n" + about + "\n"
}

// aiFixRequest asks the AI for a new version of its file: what om would refuse, and what the user wants changed.
func aiFixRequest(link, file string, problems []string, wish string) string {
	var b strings.Builder
	if len(problems) > 0 {
		b.WriteString("om would not take the compose.yml you wrote as it is.")
	} else {
		b.WriteString("The user wants a change to the compose.yml you wrote.")
	}
	b.WriteString(" Change only that, keep the rest, follow the same rules (" + link + "), and reply with the whole file in one code block.\n")
	if len(problems) > 0 {
		b.WriteString("\nom said:\n")
		for _, p := range problems {
			b.WriteString("- " + p + "\n")
		}
	}
	if wish = strings.TrimSpace(wish); wish != "" {
		b.WriteString("\nThe user wants: " + wish + "\n")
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

// clipboard is a program pair that copies text to the desktop's clipboard and reads it back.
type clipboard struct{ copy, paste []string }

func (a *App) clipboards() []clipboard {
	have := func(n string) bool { _, err := a.LookPath(n); return err == nil }
	var c []clipboard
	switch a.GOOS {
	case "darwin":
		if have("pbcopy") {
			c = append(c, clipboard{[]string{"pbcopy"}, []string{"pbpaste"}})
		}
	case "windows":
		if have("powershell") {
			ps := []string{"powershell", "-NoProfile", "-NonInteractive", "-Command"}
			c = append(c, clipboard{
				append(ps[:4:4], "[Console]::InputEncoding=[Text.Encoding]::UTF8; Set-Clipboard -Value ([Console]::In.ReadToEnd())"),
				append(ps[:4:4], "[Console]::OutputEncoding=[Text.Encoding]::UTF8; Get-Clipboard -Raw"),
			})
		}
	default:
		if a.Getenv("WAYLAND_DISPLAY") != "" && have("wl-copy") && have("wl-paste") {
			c = append(c, clipboard{[]string{"wl-copy"}, []string{"wl-paste", "--no-newline"}})
		}
		if a.Getenv("DISPLAY") != "" && have("xclip") {
			c = append(c, clipboard{[]string{"xclip", "-selection", "clipboard"}, []string{"xclip", "-selection", "clipboard", "-o"}})
		}
		if a.Getenv("DISPLAY") != "" && have("xsel") {
			c = append(c, clipboard{[]string{"xsel", "--clipboard", "--input"}, []string{"xsel", "--clipboard", "--output"}})
		}
	}
	return c
}

func (a *App) copyText(s string) bool {
	for _, c := range a.clipboards() {
		if a.Feed(c.copy, s) == 0 {
			return true
		}
	}
	return false
}

func (a *App) pasteText() (string, bool) {
	for _, c := range a.clipboards() {
		if r := a.Run(c.paste); r.Code == 0 {
			return r.Stdout, true
		}
	}
	return "", false
}

// handOver puts a request for the AI on the clipboard, and prints it when show is set (a short one) or when there is
// no clipboard program; then it asks the terminal to copy it (OSC 52, which many terminals honour).
func (a *App) handOver(text string, show bool) {
	rule := strings.Repeat("─", 78)
	copied := a.copyText(text)
	if show || !copied {
		a.p("\n%s\n%s%s", rule, strings.TrimRight(text, "\n"), "\n"+rule)
	}
	if copied {
		a.p("\n  \033[32m✓ Copied the request for the AI.\033[0m Paste it into any chat AI (ChatGPT, Claude, Gemini, …) and send it.")
		return
	}
	if _, plain := a.Out.(ansiStripper); plain { // not a terminal (or NO_COLOR): no escape sequences
		a.p("  No clipboard program found (on Linux: wl-clipboard, xclip or xsel): copy the text between the lines,\n" +
			"  paste it into any chat AI and send it.")
		return
	}
	fmt.Fprintf(a.Out, "\033]52;c;%s\a", base64.StdEncoding.EncodeToString([]byte(text)))
	a.p("  No clipboard program found (on Linux: wl-clipboard, xclip or xsel). om asked your terminal to copy the text\n" +
		"  between the lines; if pasting gives nothing, select it and copy it. Paste it into any chat AI and send it.")
}

// readAnswer waits for the AI's answer: Enter reads the clipboard, or the user types the path of a saved file.
func (a *App) readAnswer(p *wizard.Prompter, sent string) (string, error) {
	var got string
	full := false
	_, err := p.Ask("\nCopy the AI's answer, then press Enter  (or type a file's path; r: the full rules, for an AI that cannot open links)", "", func(s string) string {
		var text string
		if s = strings.Trim(s, `"'`); s == "r" || s == "R" {
			full = true
			return ""
		} else if s == "" {
			t, ok := a.pasteText()
			switch {
			case !ok:
				return "om cannot read the clipboard here: save the answer as a file and type its path."
			case strings.TrimSpace(t) == strings.TrimSpace(sent):
				return "The clipboard still holds om's request: copy the AI's answer first, then press Enter."
			}
			text = t
		} else {
			b, err := os.ReadFile(expandUser(s))
			if err != nil {
				return s + ": om cannot read it."
			}
			text = string(b)
		}
		if got = extractCompose(text); got == "" {
			return pick(s == "", "The clipboard holds no compose file (no services: line): copy the AI's answer, then press Enter.",
				"That file holds no compose file (no services: line).")
		}
		return ""
	})
	if err == nil && full {
		return "", errFullRules
	}
	return got, err
}

// cmdAddAI is `om add --ai`, and the wizard's "a full app you describe".
func (a *App) cmdAddAI(root, wsID string, ns Namespace, args scaffold.AddArgs) error {
	link := a.rulesURL()
	about := ns.Str("about")
	if !a.Interactive {
		if args.Name == "" {
			return Die("Usage: om add <name> --ai   (prints the request for a chat AI; in a terminal om guides you through it)")
		}
		if ns.Str("from") == "" {
			a.print(aiRequest(link, args.Name, about))
			fmt.Fprintf(a.Err, "Paste this into a chat AI, then save its answer and run: om add %s --ai --from <the file> --yes\n", args.Name)
			return nil
		}
		return a.addAIAnswer(root, wsID, ns, args, link)
	}
	cancelled := func() error { a.p("Cancelled: nothing was added."); return Exit(1) }
	p := &wizard.Prompter{In: a.In, Out: a.Out}
	var err error
	if args.Name == "" {
		a.p("\033[1mAdd a service\033[0m  (Enter takes the [default]; Ctrl-D cancels; nothing is written until you confirm)\n")
		if args.Name, err = askServiceName(p, root); err != nil {
			return cancelled()
		}
	}
	a.p("\n\033[1mA chat AI writes the compose file\033[0m  (any free one: om sends nothing itself, and checks the answer before keeping it)")
	if about == "" && ns.Str("from") == "" {
		if about, err = p.Ask("\nWhat should it run? The app, its website, the folders it uses (Enter: describe it in the chat)", "", nil); err != nil {
			return cancelled()
		}
	}
	sent := aiRequest(link, args.Name, about)
	first := ns.Str("from") // an answer the user already has: read it first, ask the AI only to fix it
	if first == "" {
		a.handOver(sent, true)
	}
	tmp, err := os.MkdirTemp("", "om-ai-")
	if err != nil {
		return Die("%s", err)
	}
	defer os.RemoveAll(tmp)
	file := filepath.Join(tmp, "compose.yml")
	ns["ai"], ns["from_label"] = true, "the chat AI's answer"
	for {
		var answer string
		if first != "" {
			b, rerr := os.ReadFile(expandUser(first))
			if rerr != nil {
				return Die("%s", rerr)
			}
			answer, first = extractCompose(string(b)), ""
		} else {
			answer, err = a.readAnswer(p, sent)
		}
		if errors.Is(err, errFullRules) {
			rules, rerr := a.rulesText()
			if rerr != nil {
				return Die("%s", rerr)
			}
			sent = aiRequest(rules, args.Name, about)
			a.handOver(sent, false)
			continue
		}
		if err != nil {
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
			a.p("\n  \033[31mom cannot use this answer:\033[0m %s\n", err)
			i, cerr := p.Choose("What next?", []wizard.Option{{Label: "Ask the AI to fix it", Hint: "copies what om said, for the AI"}, {Label: "Cancel"}}, 0)
			if cerr != nil || i == 1 {
				return cancelled()
			}
			problems = []string{err.Error()}
		}
		wish, err := p.Ask(pick(len(problems) > 0, "\nAnything else to change? (Enter: only what om said)", "\nWhat should change?"), "", func(s string) string {
			if s == "" && len(problems) == 0 {
				return "Say what the AI should change."
			}
			return ""
		})
		if err != nil {
			return cancelled()
		}
		sent = aiFixRequest(link, answer, problems, wish)
		a.handOver(sent, false)
	}
}

// addAIAnswer is `om add NAME --ai --from FILE` with no terminal (the control panel): the AI's answer, checked like any
// compose file; kept with --yes when om has nothing to refuse, else what to tell the AI is printed and nothing is kept.
func (a *App) addAIAnswer(root, wsID string, ns Namespace, args scaffold.AddArgs, link string) error {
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
	a.print(aiFixRequest(link, answer, problems, ""))
	return Exit(1)
}
