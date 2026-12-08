package cli

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Chitakasa/om/internal/scaffold"
	"github.com/Chitakasa/om/internal/settings"
	"github.com/Chitakasa/om/internal/workspace"
)

// The completion scripts only ask `om __complete <words>`, so what they offer is always what the installed om has.
const zshCompletion = `#compdef om
# om tab completion: asks om what comes next
_om() {
  local -a all open
  all=(${(f)"$(om __complete "${(@)words[2,CURRENT]}" 2>/dev/null)"})
  if (( ! ${#all} )); then _files; return; fi
  open=(${(M)all:#*=})
  all=(${all:#*=})
  (( ${#open} )) && compadd -S '' -- $open
  (( ${#all} )) && compadd -- $all
}
if [[ $funcstack[1] == _om ]]; then _om "$@"; else compdef _om om; fi`

const bashCompletion = `# om tab completion: asks om what comes next
_om() {
    local cur=${COMP_WORDS[COMP_CWORD]} line
    COMPREPLY=()
    while IFS= read -r line; do
        [[ $line == "$cur"* ]] && COMPREPLY+=("$line")
    done < <(om __complete "${COMP_WORDS[@]:1:COMP_CWORD}" 2>/dev/null)
    if [[ ${#COMPREPLY[@]} -eq 1 && ${COMPREPLY[0]} == *= ]]; then compopt -o nospace 2>/dev/null; fi
}
complete -o default -F _om om`

const fishCompletion = `# om tab completion: asks om what comes next
function __om_complete
    set -l cur (commandline -ct)
    om __complete (commandline -opc)[2..] "$cur" 2>/dev/null
end
complete -c om -n 'count (__om_complete) >/dev/null' -f -a '(__om_complete)'`

// plainName is a folder name safe to hand to a shell: bash inserts a completion as it is, so a folder of a shared
// workspace named like $(...) would run on Enter.
var plainName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)

// complete lists what may stand where the last of words (everything typed after `om`) is.
func (a *App) complete(words []string) []string {
	if len(words) == 0 {
		words = []string{""}
	}
	cur := words[len(words)-1]
	var cmd *Command
	var names []string
	for _, c := range a.Parser.Commands {
		for _, name := range append([]string{c.Name}, c.Aliases...) {
			if name == words[0] {
				cmd = c
			}
			if name != "script" {
				names = append(names, name)
			}
		}
	}
	if len(words) == 1 {
		if strings.HasPrefix(cur, "-") {
			return []string{"--help", "--version"}
		}
		return names
	}
	if cmd == nil {
		return nil
	}
	var positional []Arg
	options := map[string]Arg{}
	flags := []string{"--help"}
	for _, g := range cmd.Args {
		if !g.isOption() {
			positional = append(positional, g)
		}
		for _, f := range g.Flags {
			options[f] = g
			flags = append(flags, f)
		}
	}
	n, given := 0, map[string]string{}
	var valueOf *Arg
	for _, w := range words[1 : len(words)-1] {
		switch {
		case valueOf != nil:
			valueOf = nil
		case strings.HasPrefix(w, "-"):
			if g, ok := options[w]; ok && g.takesValue() {
				valueOf = &g
			}
		default:
			if n < len(positional) {
				given[positional[n].Dest] = w
			}
			n++
		}
	}
	if valueOf != nil {
		return a.completeValue(cmd.Name, *valueOf, given)
	}
	if strings.HasPrefix(cur, "-") {
		return flags
	}
	if n >= len(positional) {
		if len(positional) == 0 {
			return nil
		}
		if last := positional[len(positional)-1].Nargs; last != "*" && last != "..." {
			return nil
		}
		n = len(positional) - 1
	}
	return a.completeValue(cmd.Name, positional[n], given)
}

// completeValue lists the values of one argument; none means the shell offers files.
func (a *App) completeValue(cmd string, g Arg, given map[string]string) []string {
	if len(g.Choices) > 0 {
		return g.Choices
	}
	var out []string
	switch {
	case g.Dest == "label" || g.Dest == "unset":
		groups := append(append([]scaffold.LabelGroup{{Items: scaffold.ActiveLabels}}, scaffold.LabelMenu...), scaffold.MoreLabels...)
		for _, group := range groups {
			for _, l := range group.Items {
				out = append(out, l.Name+map[bool]string{true: "="}[g.Dest == "label"])
			}
		}
	case g.Dest == "app":
		for _, x := range scaffold.Catalog {
			out = append(out, x.Name)
		}
	case cmd == "core" && g.Dest == "services":
		out = []string{"caddy", "router", "egress", "sockguard", "dashboard"}
	case g.Dest == "target" || g.Dest == "service" || g.Dest == "project":
		if root, ok := a.workspaceRoot(); ok {
			for _, p := range workspace.DiscoverComposeDirs(root, "") {
				if name := filepath.Base(p.Dir); plainName.MatchString(name) {
					out = append(out, name)
				}
			}
		}
	case cmd == "docs" && g.Dest == "name":
		for _, d := range a.docFiles() {
			out = append(out, d.name)
		}
	case cmd == "config" && g.Dest == "arg":
		for _, k := range sortedKeys(settings.ParseText(settings.UserEnvTemplate)) {
			out = append(out, k+map[bool]string{true: "="}[given["action"] == "set"])
		}
	}
	return out
}
