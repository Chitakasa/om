package localui

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Class is what the panel may do with an om command.
type Class string

const (
	Read     Class = "read"     // a report: runs at once, beside other reports
	Change   Class = "change"   // runs on a click, one change at a time
	Danger   Class = "danger"   // runs once the user has typed the word the server asks for
	Sudo     Class = "sudo"     // needs sudo: the panel shows the command to paste, never runs it
	Terminal Class = "terminal" // needs a terminal (a shell, a follow, a prompt): shown, not run
	Never    Class = "never"    // not for the panel (it would end or replace the panel itself)
)

// Param is one argument of an Op, as the page's form shows it and the request names it.
type Param struct {
	Name     string   `json:"name"`           // the argument's name in om's parser: the request's key
	Flag     string   `json:"flag,omitempty"` // "--build"; "" for a positional
	Kind     string   `json:"kind"`           // bool, text, int, list (a repeatable option, or several words), secret (sent on stdin)
	Required bool     `json:"required,omitempty"`
	Choices  []string `json:"choices,omitempty"`
	Default  string   `json:"default,omitempty"`
	Help     string   `json:"help"`
	Raise    Class    `json:"raise,omitempty"` // setting it makes the Op this class (prune --yes is Danger)
}

// SecretParam is the name of the Param whose value goes to the command's stdin, never onto its command line.
const SecretParam = "_stdin"

// Op is one thing the panel can run: an om command, with its action word when it has them. The CLI builds the list
// from its own command table, so the panel offers every command there is.
type Op struct {
	Key       string   `json:"key"`   // "vpn trust", "start"
	Words     []string `json:"words"` // what comes after om: ["vpn", "trust"]
	Group     string   `json:"group"`
	Help      string   `json:"help"`
	Class     Class    `json:"class"`
	Workspace string   `json:"workspace,omitempty"` // "need": runs in a workspace's folder; "may": in one when given; "folder": in a folder the user names
	Confirm   string   `json:"-"`                   // Danger's word: "" = the workspace, else the command; "@name" = that argument's value; else the word itself
	Yes       string   `json:"-"`                   // added once confirmed ("--yes")
	Stdin     string   `json:"stdin,omitempty"`     // how the secret reaches stdin: "line", "twice" (asked and repeated) or "raw"
	Reason    string   `json:"reason,omitempty"`    // why a Sudo, Terminal or Never op is not run from here
	Params    []Param  `json:"params"`
}

// RunRequest is what the page posts to /api/run.
type RunRequest struct {
	Op        string         `json:"op"`
	Workspace string         `json:"workspace"`
	Folder    string         `json:"folder"`
	Args      map[string]any `json:"args"`
	Confirm   string         `json:"confirm"`
	Dry       bool           `json:"dry"` // only answer what would run
}

// plan is a checked request: what runs, where, and what the user must type first.
type plan struct {
	args     []string // after the om program
	dir      string
	stdin    string
	hasStdin bool
	class    Class
	confirm  string
}

type reqError struct {
	code int
	msg  string
}

func (e *reqError) Error() string { return e.msg }

func bad(format string, a ...any) error {
	return &reqError{http.StatusBadRequest, fmt.Sprintf(format, a...)}
}

const (
	maxText    = 1024
	maxSecret  = 16 << 10
	maxItems   = 32
	maxIntArgs = 1 << 30
)

var plainWord = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// Quote writes argv the way a POSIX shell reads it back.
func Quote(argv []string) string {
	out := make([]string, len(argv))
	for i, a := range argv {
		if a != "" && plainWord.MatchString(a) {
			out[i] = a
		} else {
			out[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
	}
	return strings.Join(out, " ")
}

// oneLine reports text a command line can carry: one line, no control characters, not too long.
func oneLine(name, v string) error {
	if len(v) > maxText {
		return bad("%s: at most %d characters", name, maxText)
	}
	if strings.ContainsFunc(v, func(c rune) bool { return c < 32 || c == 127 }) {
		return bad("%s: one line, no control characters", name)
	}
	return nil
}

// word checks a positional value: one line, and never read as an option.
func word(name, v string) error {
	if err := oneLine(name, v); err != nil {
		return err
	}
	if strings.HasPrefix(v, "-") {
		return bad("%s: a value may not start with -", name)
	}
	return nil
}

func choose(p Param, v string) error {
	if len(p.Choices) == 0 {
		return nil
	}
	for _, c := range p.Choices {
		if v == c {
			return nil
		}
	}
	return bad("%s: one of %s", p.Name, strings.Join(p.Choices, ", "))
}

// textOf reads a request value as text: a string, or a whole number for an int.
func textOf(p Param, v any) (string, error) {
	switch x := v.(type) {
	case string:
		if p.Kind == "int" {
			if x == "" {
				return "", nil
			}
			n, err := strconv.Atoi(strings.TrimSpace(x))
			if err != nil || n < -maxIntArgs || n > maxIntArgs {
				return "", bad("%s: a whole number", p.Name)
			}
			return strconv.Itoa(n), nil
		}
		return x, nil
	case float64:
		if p.Kind != "int" || x != math.Trunc(x) || math.Abs(x) > maxIntArgs {
			return "", bad("%s: a whole number", p.Name)
		}
		return strconv.Itoa(int(x)), nil
	case nil:
		return "", nil
	}
	return "", bad("%s: text expected", p.Name)
}

func listOf(p Param, v any) ([]string, error) {
	switch x := v.(type) {
	case nil:
		return nil, nil
	case []any:
		if len(x) > maxItems {
			return nil, bad("%s: at most %d values", p.Name, maxItems)
		}
		out := []string{}
		for _, e := range x {
			s, ok := e.(string)
			if !ok {
				return nil, bad("%s: a list of text", p.Name)
			}
			if s != "" {
				out = append(out, s)
			}
		}
		return out, nil
	}
	return nil, bad("%s: a list expected", p.Name)
}

// confirmWord is the word a Danger op asks for.
func confirmWord(op Op, req RunRequest, values map[string]string) string {
	switch {
	case strings.HasPrefix(op.Confirm, "@"):
		return values[op.Confirm[1:]]
	case op.Confirm != "":
		return op.Confirm
	case req.Workspace != "" && op.Workspace != "" && op.Workspace != "folder":
		return req.Workspace
	}
	return op.Words[0]
}

// check turns a request into a plan, or says what is wrong with it. ws resolves a workspace id to its folder.
func check(op Op, req RunRequest, ws func(string) string) (*plan, error) {
	p := &plan{class: op.Class, args: append([]string{}, op.Words...)}
	byName := map[string]Param{}
	for _, x := range op.Params {
		byName[x.Name] = x
	}
	for k := range req.Args {
		if _, ok := byName[k]; !ok {
			return nil, bad("%s takes no argument %q", op.Key, k)
		}
	}
	values := map[string]string{}
	var opts []string
	gap := "" // an optional positional left empty: none may follow it
	for _, x := range op.Params {
		v := req.Args[x.Name]
		switch x.Kind {
		case "bool":
			b, ok := v.(bool)
			if v != nil && !ok {
				return nil, bad("%s: true or false", x.Name)
			}
			if b {
				opts = append(opts, x.Flag)
				values[x.Name] = "true"
				p.raise(x.Raise)
			}
		case "secret":
			s, ok := v.(string)
			if v != nil && !ok {
				return nil, bad("%s: text expected", x.Help)
			}
			if s == "" {
				return nil, bad("%s is needed", x.Help)
			}
			switch op.Stdin {
			case "raw":
				if len(s) > maxSecret {
					return nil, bad("%s: at most %d bytes", x.Help, maxSecret)
				}
				p.stdin = s
			case "twice":
				if err := oneLine(x.Help, s); err != nil {
					return nil, err
				}
				p.stdin = s + "\n" + s + "\n"
			default:
				if err := oneLine(x.Help, s); err != nil {
					return nil, err
				}
				p.stdin = s + "\n"
			}
			p.hasStdin = true
		case "list":
			items, err := listOf(x, v)
			if err != nil {
				return nil, err
			}
			for _, s := range items {
				if x.Flag == "" {
					err = word(x.Name, s)
				} else {
					err = oneLine(x.Name, s)
				}
				if err != nil {
					return nil, err
				}
			}
			if len(items) == 0 {
				if x.Required {
					return nil, bad("%s is needed", x.Name)
				}
				if x.Flag == "" && gap == "" {
					gap = x.Name
				}
				continue
			}
			p.raise(x.Raise)
			values[x.Name] = strings.Join(items, " ")
			if x.Flag == "" {
				if gap != "" {
					return nil, bad("fill in %s before %s", gap, x.Name)
				}
				p.args = append(p.args, items...)
			} else {
				for _, s := range items {
					opts = append(opts, x.Flag+"="+s)
				}
			}
		default: // text, int
			s, err := textOf(x, v)
			if err != nil {
				return nil, err
			}
			if s == "" {
				if x.Required {
					return nil, bad("%s is needed", x.Name)
				}
				if x.Flag == "" && gap == "" {
					gap = x.Name
				}
				continue
			}
			if err := choose(x, s); err != nil {
				return nil, err
			}
			p.raise(x.Raise)
			values[x.Name] = s
			if x.Flag == "" {
				if err := word(x.Name, s); err != nil {
					return nil, err
				}
				if gap != "" {
					return nil, bad("fill in %s before %s", gap, x.Name)
				}
				p.args = append(p.args, s)
			} else {
				if err := oneLine(x.Name, s); err != nil {
					return nil, err
				}
				opts = append(opts, x.Flag+"="+s)
			}
		}
	}
	p.args = append(p.args, opts...)
	if p.class == Danger && op.Yes != "" {
		p.args = append(p.args, op.Yes)
	}
	switch op.Workspace {
	case "need", "may":
		if req.Workspace == "" && op.Workspace == "need" {
			return nil, bad("%s runs in a workspace: choose one", op.Key)
		}
		if req.Workspace != "" {
			if p.dir = ws(req.Workspace); p.dir == "" {
				return nil, &reqError{http.StatusNotFound, "no such workspace"}
			}
		}
	case "folder":
		f := req.Folder
		if !filepath.IsAbs(f) || filepath.Clean(f) != f {
			return nil, bad("folder: a full path, such as /home/me/apps")
		}
		if err := oneLine("folder", f); err != nil {
			return nil, err
		}
		if st, err := os.Stat(f); err != nil || !st.IsDir() {
			return nil, bad("folder: no such folder")
		}
		p.dir = f
	}
	if p.class == Danger {
		p.confirm = confirmWord(op, req, values)
	}
	return p, nil
}

// CommandLine is what a request would run after om, checked as /api/run checks it (for the CLI's tests).
func CommandLine(op Op, req RunRequest, ws func(string) string) ([]string, error) {
	p, err := check(op, req, ws)
	if err != nil {
		return nil, err
	}
	return p.args, nil
}

// raise makes the plan at least as strict as c (a Change becomes a Danger, never the other way).
func (p *plan) raise(c Class) {
	rank := map[Class]int{Read: 0, Change: 1, Danger: 2}
	if _, ok := rank[p.class]; !ok || c == "" {
		return
	}
	if rank[c] > rank[p.class] {
		p.class = c
	}
}

// runOp is POST /api/run: one checked om command line, its output streamed. A dry request only answers what would
// run, so the page can show it (and copy it) before anything happens.
func (s *Server) runOp(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		http.Error(w, "JSON only", http.StatusUnsupportedMediaType)
		return
	}
	var req RunRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	op, ok := s.ops[req.Op]
	if !ok {
		http.Error(w, "unknown command", http.StatusNotFound)
		return
	}
	p, err := check(op, req, func(id string) string { return s.workspaceDir(r, id) })
	if err != nil {
		var re *reqError
		if errors.As(err, &re) {
			http.Error(w, re.msg, re.code)
		} else {
			http.Error(w, err.Error(), http.StatusBadRequest)
		}
		return
	}
	line := Quote(append([]string{"om"}, p.args...))
	if req.Dry {
		writeJSON(w, map[string]any{"command": line, "dir": p.dir, "class": p.class, "confirm": p.confirm, "reason": op.Reason})
		return
	}
	switch p.class {
	case Sudo:
		http.Error(w, "this needs sudo, so it is not run from the panel; in a terminal:\n  "+line, http.StatusForbidden)
		return
	case Terminal, Never:
		http.Error(w, op.Reason+"; in a terminal:\n  "+line, http.StatusForbidden)
		return
	case Danger:
		if req.Confirm != p.confirm {
			http.Error(w, fmt.Sprintf("type %q to confirm", p.confirm), http.StatusPreconditionFailed)
			return
		}
	}
	if p.class == Read {
		select {
		case s.reads <- struct{}{}:
			defer func() { <-s.reads }()
		default:
			http.Error(w, fmt.Sprintf("at most %d reports at a time", maxReads), http.StatusTooManyRequests)
			return
		}
	} else {
		if !s.busy.TryLock() {
			http.Error(w, "another action is still running", http.StatusConflict)
			return
		}
		defer s.busy.Unlock()
	}
	dir := p.dir
	if dir == "" {
		dir = neutral()
	}
	var in io.Reader // nil: the child reads nothing
	if p.hasStdin {
		in = strings.NewReader(p.stdin)
	}
	s.stream(w, r, dir, actionTime, append([]string{s.Om}, p.args...), in)
}
