// Package flow holds om's questions as data: a tree of steps whose answers become one om command line. The terminal
// (internal/cli, through Asker) and the control panel's page (internal/localui) walk the same tree, so a question, a
// choice or a check exists once: a new step or option shows in both without code of their own. The answers are only
// ever turned into a command's arguments (Args); the command itself checks them again, as it does for a typed line.
package flow

import (
	"sort"
	"strings"
)

// The kinds of step.
const (
	Choice  = "choice"  // one of Options; the chosen option's Then steps follow
	Text    = "text"    // one line
	List    = "list"    // several lines, one value each (a repeatable option)
	Bool    = "bool"    // yes or no
	File    = "file"    // a path on this machine; the panel offers to paste the file's text instead
	Suggest = "suggest" // looks inside what an earlier answer names (an image), so later answers start from what it says
	Section = "section" // optional questions, offered as "Customise more" and asked only when opened
)

// Answers are a flow's answers by step id; a list's items are one per line. Suggestions are kept as "suggest.<name>".
type Answers map[string]string

// Flow is one question tree and the om command its answers become.
type Flow struct {
	Key     string   `json:"key"`   // its name, "add"
	Title   string   `json:"title"` // what the panel's button and the terminal's heading say
	Intro   string   `json:"intro,omitempty"`
	Command string   `json:"command"` // the om command (the panel's op key) the answers become
	Steps   []Step   `json:"steps"`
	Derive  []Derive `json:"derive,omitempty"`
}

// Step is one question.
type Step struct {
	ID       string   `json:"id"` // unique in its flow, except that two steps may share one to ask the same thing in two places
	Kind     string   `json:"kind"`
	Ask      string   `json:"ask"`
	Help     string   `json:"help,omitempty"`
	Example  string   `json:"example,omitempty"`
	Arg      string   `json:"arg,omitempty"`   // the command argument the answer fills
	Label    string   `json:"label,omitempty"` // or: the label KEY it sets, as KEY=answer (an empty answer sets none)
	Default  string   `json:"default,omitempty"`
	Suggest  string   `json:"suggest,omitempty"` // a suggestion that becomes the default ("port": suggest.port)
	Required bool     `json:"required,omitempty"`
	Check    string   `json:"check,omitempty"` // a named check (the CLI holds them); "" checks nothing
	Options  []Option `json:"options,omitempty"`
	When     []Cond   `json:"when,omitempty"`   // asked only when every condition holds
	Steps    []Step   `json:"steps,omitempty"`  // a Section's questions
	Source   string   `json:"source,omitempty"` // Suggest: what it looks inside ("image")
	From     string   `json:"from,omitempty"`   // Suggest: the step whose answer names it
}

// Option is one answer of a Choice.
type Option struct {
	Label string            `json:"label"`
	Hint  string            `json:"hint,omitempty"`
	Value string            `json:"value"`         // the answer; the step's Arg or Label gets it, unless a Then step gives that itself
	Set   map[string]string `json:"set,omitempty"` // more arguments it gives ("project": "true"; "label:om.tcp": "{port}")
	Then  []Step            `json:"then,omitempty"`
}

// Cond is true when the answer of step ID is one of In, or (with Set) when it is or is not empty.
type Cond struct {
	ID  string   `json:"id"`
	In  []string `json:"in,omitempty"`
	Set *bool    `json:"set,omitempty"`
}

// Derive gives an argument once the answers are in, when its conditions hold ({id} is that step's answer).
type Derive struct {
	When  []Cond `json:"when"`
	To    string `json:"to"` // an argument, or "label:KEY"
	Value string `json:"value"`
}

// Is and IsSet build conditions.
func Is(id string, in ...string) Cond { return Cond{ID: id, In: in} }
func IsSet(id string, set bool) Cond  { return Cond{ID: id, Set: &set} }

// Holds says whether every condition holds for these answers.
func Holds(cs []Cond, ans Answers) bool {
	for _, c := range cs {
		v := ans[c.ID]
		if c.Set != nil && (v != "") != *c.Set {
			return false
		}
		if c.In != nil {
			in := false
			for _, x := range c.In {
				in = in || x == v
			}
			if !in {
				return false
			}
		}
	}
	return true
}

// Subst replaces {id} with that answer.
func Subst(s string, ans Answers) string {
	if !strings.Contains(s, "{") {
		return s
	}
	var b strings.Builder
	for {
		i := strings.IndexByte(s, '{')
		j := strings.IndexByte(s[i+1:], '}')
		if i < 0 || j < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:i])
		b.WriteString(ans[s[i+1:i+1+j]])
		s = s[i+2+j:]
	}
}

// Target is where a step's answer goes: its argument, or "label:KEY".
func (s Step) Target() string {
	if s.Label != "" {
		return "label:" + s.Label
	}
	return s.Arg
}

// Value is the step's answer, else its suggestion, else its default.
func (s Step) Value(ans Answers) string {
	if v, ok := ans[s.ID]; ok {
		return v
	}
	if s.Suggest != "" && ans["suggest."+s.Suggest] != "" {
		return ans["suggest."+s.Suggest]
	}
	return Subst(s.Default, ans)
}

// Chosen is the option a Choice holds: the answer's, else the default's, else the first.
func (s Step) Chosen(ans Answers) Option {
	v := s.Value(ans)
	for _, o := range s.Options {
		if o.Value == v {
			return o
		}
	}
	if len(s.Options) == 0 {
		return Option{}
	}
	return s.Options[0]
}

// Visit calls fn for every step these answers reach, in order: a step whose conditions fail is skipped with what it
// leads to, a Choice continues into its chosen option, and a Section's steps are visited only when sections is set.
func Visit(steps []Step, ans Answers, sections bool, fn func(Step)) {
	for _, s := range steps {
		if !Holds(s.When, ans) {
			continue
		}
		fn(s)
		switch s.Kind {
		case Choice:
			Visit(s.Chosen(ans).Then, ans, sections, fn)
		case Section:
			if sections {
				Visit(s.Steps, ans, sections, fn)
			}
		}
	}
}

// gives says whether a step among steps (or what they lead to) fills target.
func gives(steps []Step, target string) bool {
	for _, s := range steps {
		if s.Target() == target || gives(s.Steps, target) {
			return true
		}
		for _, o := range s.Options {
			if gives(o.Then, target) {
				return true
			}
		}
	}
	return false
}

// Args turns answers into the command's arguments, the way the panel's run request carries them: true for a flag, a
// list of text for a repeatable option, text otherwise; labels go to "label" as KEY=VALUE, one per key, in order.
func (f Flow) Args(ans Answers) map[string]any {
	out := map[string]any{}
	labels, order := map[string]string{}, []string(nil)
	give := func(to, v string) {
		switch {
		case v == "":
		case strings.HasPrefix(to, "label:"):
			k := to[len("label:"):]
			if _, ok := labels[k]; !ok {
				order = append(order, k)
			}
			labels[k] = v
		case v == "true":
			out[to] = true
		default:
			out[to] = v
		}
	}
	Visit(f.Steps, ans, true, func(s Step) {
		v := s.Value(ans)
		switch s.Kind {
		case Choice:
			o := s.Chosen(ans)
			for _, k := range sortedKeys(o.Set) {
				give(k, Subst(o.Set[k], ans))
			}
			if s.Target() != "" && !gives(o.Then, s.Target()) {
				give(s.Target(), o.Value)
			}
		case Bool:
			if v == "yes" {
				give(s.Target(), "true")
			}
		case List:
			var items []any
			if prev, ok := out[s.Arg].([]any); ok {
				items = prev
			}
			for _, l := range strings.Split(v, "\n") {
				if l = strings.TrimSpace(l); l != "" {
					items = append(items, l)
				}
			}
			if len(items) > 0 {
				out[s.Arg] = items
			}
		case Text, File:
			give(s.Target(), strings.TrimSpace(v))
		}
	})
	for _, d := range f.Derive {
		if Holds(d.When, ans) {
			give(d.To, Subst(d.Value, ans))
		}
	}
	if len(order) > 0 {
		var l []any
		if prev, ok := out["label"].([]any); ok {
			l = prev
		}
		for _, k := range order {
			l = append(l, k+"="+labels[k])
		}
		out["label"] = l
	}
	return out
}

// Row is one line of a summary: the question, the answer in words, and the label it writes.
type Row struct {
	Ask    string `json:"ask"`
	Answer string `json:"answer"`
	Label  string `json:"label,omitempty"`
}

// Summary is every answer the flow will use, in words, with the label each writes. A section's questions show only
// once answered: an unopened section keeps its defaults and says nothing.
func (f Flow) Summary(ans Answers) []Row {
	var rows []Row
	var walk func(steps []Step, inSection bool)
	walk = func(steps []Step, inSection bool) {
		for _, s := range steps {
			if !Holds(s.When, ans) {
				continue
			}
			if s.Kind == Section {
				walk(s.Steps, true)
				continue
			}
			_, answered := ans[s.ID]
			v := strings.TrimSpace(s.Value(ans))
			r := Row{Ask: s.Ask}
			switch s.Kind {
			case Choice:
				o := s.Chosen(ans)
				if answered || !inSection {
					r.Answer = o.Label
					if s.Label != "" && o.Value != "" && !gives(o.Then, s.Target()) {
						r.Label = s.Label + "=" + o.Value
					}
					rows = append(rows, r)
				}
				walk(o.Then, inSection)
				continue
			case Bool:
				r.Answer = map[bool]string{true: "yes", false: "no"}[v == "yes"]
			case Text, File, List:
				if v == "" {
					continue
				}
				r.Answer = strings.ReplaceAll(v, "\n", ", ")
				if s.Label != "" {
					r.Label = s.Label + "=" + v
				}
			default:
				continue
			}
			if answered || !inSection {
				rows = append(rows, r)
			}
		}
	}
	walk(f.Steps, false)
	return rows
}

// Targets lists every argument the flow can give (labels as "label:KEY"), for the tests that hold a flow to its command.
func (f Flow) Targets() []string {
	seen := map[string]bool{}
	var walk func([]Step)
	walk = func(steps []Step) {
		for _, s := range steps {
			if t := s.Target(); t != "" {
				seen[t] = true
			}
			walk(s.Steps)
			for _, o := range s.Options {
				for k := range o.Set {
					seen[k] = true
				}
				walk(o.Then)
			}
		}
	}
	walk(f.Steps)
	for _, d := range f.Derive {
		seen[d.To] = true
	}
	return sortedKeys(seen)
}

// Steps lists every step of the tree (sections and options included), for checks over the whole definition.
func (f Flow) All() []Step {
	var all []Step
	var walk func([]Step)
	walk = func(steps []Step) {
		for _, s := range steps {
			all = append(all, s)
			walk(s.Steps)
			for _, o := range s.Options {
				walk(o.Then)
			}
		}
	}
	walk(f.Steps)
	return all
}

// Prefill answers the questions that given arguments already answer (a flag typed with -i): each step whose argument
// is given takes its value, and a Choice takes the option whose branch uses the most of them (quiet arguments, such as
// a name every branch asks, answer their step but choose no branch). Prefilled steps are not asked again (the returned
// set).
func (f Flow) Prefill(given map[string]string, quiet ...string) (Answers, map[string]bool) {
	steers := func(k string) bool {
		for _, q := range quiet {
			if q == k {
				return false
			}
		}
		_, ok := given[k]
		return ok
	}
	ans, fixed := Answers{}, map[string]bool{}
	if len(given) == 0 {
		return ans, fixed
	}
	var score func([]Step) int
	score = func(steps []Step) int {
		n := 0
		for _, s := range steps {
			if s.Target() != "" && steers(s.Target()) {
				n++
			}
			n += score(s.Steps)
			for _, o := range s.Options {
				for k, v := range o.Set {
					if g := given[k]; steers(k) && (g == v || strings.Contains(v, "{")) {
						n++
					}
				}
				n += score(o.Then)
			}
		}
		return n
	}
	var walk func([]Step)
	walk = func(steps []Step) {
		for _, s := range steps {
			if v, ok := given[s.Target()]; ok && s.Target() != "" && s.Kind != Choice {
				ans[s.ID], fixed[s.ID] = v, true
			}
			if s.Kind == Choice {
				best, bi := 0, -1
				for i, o := range s.Options {
					n := score([]Step{{Options: []Option{o}}})
					if v, ok := given[s.Target()]; ok && s.Target() != "" && v == o.Value {
						n += 2
					}
					if n > best {
						best, bi = n, i
					}
				}
				if bi >= 0 {
					ans[s.ID], fixed[s.ID] = s.Options[bi].Value, true
				}
			}
			walk(s.Steps)
			for _, o := range s.Options {
				walk(o.Then)
			}
		}
	}
	walk(f.Steps)
	return ans, fixed
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
