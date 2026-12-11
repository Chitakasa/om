package flow

import (
	"fmt"
	"io"
	"strings"

	"github.com/Chitakasa/om/internal/wizard"
)

// Asker walks a flow on a terminal.
type Asker struct {
	P   *wizard.Prompter
	Out io.Writer
	// Check runs a step's named check on an answer: a message to ask again, or "".
	Check func(check, value string, ans Answers) string
	// Suggest looks inside what an answer names (asking first if that downloads anything) and returns what it found,
	// keyed by name ("port", "data"); nil when there is nothing to go on.
	Suggest func(source, value string) (map[string]string, error)
	// Command is the command line the answers so far make; after a choice that gives arguments, the terminal shows it,
	// so the next time can skip the questions. nil shows nothing.
	Command func(ans Answers) string
}

func (k Asker) check(s Step, ans Answers) func(string) string {
	return func(v string) string {
		if v == "" {
			if s.Required {
				return "This one is needed."
			}
			return ""
		}
		if s.Check != "" && k.Check != nil {
			return k.Check(s.Check, v, ans)
		}
		return ""
	}
}

// Walk asks every step these answers reach that is not a Section and not in fixed, in order, recording each answer.
func (k Asker) Walk(steps []Step, ans Answers, fixed map[string]bool) error {
	for _, s := range steps {
		if !Holds(s.When, ans) || s.Kind == Section {
			continue
		}
		if !fixed[s.ID] && !s.Panel {
			if err := k.ask(s, ans); err != nil {
				return err
			}
		}
		if s.Kind == Choice {
			if err := k.Walk(s.Chosen(ans).Then, ans, fixed); err != nil {
				return err
			}
		}
	}
	return nil
}

func (k Asker) ask(s Step, ans Answers) error {
	q := s.Ask
	if s.Example != "" {
		q += " (for example " + s.Example + ")"
	}
	switch s.Kind {
	case Choice:
		opts := make([]wizard.Option, len(s.Options))
		def := 0
		cur := s.Chosen(ans).Value
		for i, o := range s.Options {
			opts[i] = wizard.Option{Label: o.Label, Hint: o.Hint}
			if o.Value == cur {
				def = i
			}
		}
		i, err := k.P.Choose("\n"+s.Ask, opts, def)
		if err != nil {
			return err
		}
		o := s.Options[i]
		ans[s.ID] = o.Value
		if k.Command != nil && (len(o.Set) > 0 || s.Target() != "" && o.Value != "") {
			fmt.Fprintf(k.Out, "  \033[2msame as: %s\033[0m\n", k.Command(ans))
		}
	case Bool:
		yes, err := k.P.Confirm(q, s.Value(ans) == "yes")
		if err != nil {
			return err
		}
		ans[s.ID] = map[bool]string{true: "yes", false: ""}[yes]
	case List:
		return k.list(s, q, ans)
	case Suggest:
		if k.Suggest == nil || ans[s.From] == "" {
			return nil
		}
		found, err := k.Suggest(s.Source, ans[s.From])
		if err != nil {
			return err
		}
		for _, n := range sortedKeys(found) {
			ans["suggest."+n] = found[n]
		}
	default: // Text, File
		if s.Help != "" && !strings.Contains(q, "(") {
			q += " (" + s.Help + ")"
		}
		v, err := k.P.Ask(q, s.Value(ans), k.check(s, ans))
		if err != nil {
			return err
		}
		ans[s.ID] = v
	}
	return nil
}

// list asks for items one at a time: Enter on an empty line ends, - clears what is there.
func (k Asker) list(s Step, q string, ans Answers) error {
	var items []string
	for _, l := range strings.Split(s.Value(ans), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			items = append(items, l)
		}
	}
	c := k.check(Step{Check: s.Check}, ans)
	fmt.Fprintf(k.Out, "%s  (one per line; Enter on an empty line: done; -: remove them all)\n", q)
	for {
		if len(items) > 0 {
			fmt.Fprintf(k.Out, "  so far: %s\n", strings.Join(items, ", "))
		}
		v, err := k.P.Ask("  +", "", func(v string) string {
			if v == "-" {
				return ""
			}
			return c(v)
		})
		if err != nil {
			return err
		}
		switch v {
		case "":
			if s.Required && len(items) == 0 {
				fmt.Fprintln(k.Out, "  At least one is needed.")
				continue
			}
			ans[s.ID] = strings.Join(items, "\n")
			return nil
		case "-":
			items = nil
		default:
			items = append(items, v)
		}
	}
}

// Sections are the Sections these answers reach.
func Sections(steps []Step, ans Answers) []Step {
	var out []Step
	Visit(steps, ans, false, func(s Step) {
		if s.Kind == Section {
			out = append(out, s)
		}
	})
	return out
}

// Customise offers the sections one at a time until Done; each asks its questions with the answers so far as defaults.
func (k Asker) Customise(sections []Step, ans Answers) error {
	opts := make([]wizard.Option, 0, len(sections)+1)
	for _, s := range sections {
		opts = append(opts, wizard.Option{Label: s.Ask, Hint: s.Help})
	}
	opts = append(opts, wizard.Option{Label: "Done"})
	for {
		i, err := k.P.Choose("\nCustomise", opts, len(opts)-1)
		if err != nil || i == len(opts)-1 {
			return err
		}
		if err := k.Walk(sections[i].Steps, ans, nil); err != nil {
			return err
		}
	}
}
