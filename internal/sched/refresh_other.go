package sched

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// The jobs om makes beyond its own three (watch, autosync, heal) are the ones the user asks for: `om backup schedule`,
// `om schedule on`. Their arguments are not fixed, so Refresh cannot rebuild them from a table: it keeps the arguments
// they have and changes only the program. Only this Go om makes them, and it starts them with its own binary as the one
// word before the arguments.

// ownJobs are the jobs Refresh already rebuilds by name.
var ownJobs = map[string]bool{"watch": true, "autosync": true, "heal": true}

var (
	reUnitOMHome  = regexp.MustCompile(`(?m)^Environment="OM_HOME=`)
	reProgramArgs = regexp.MustCompile(`<key>ProgramArguments</key><array>(.*?)</array>`)
	reXMLString   = regexp.MustCompile(`<string>(.*?)</string>`)
	reQuoted      = regexp.MustCompile(`"([^"]*)"`)
	xmlUnescape   = strings.NewReplacer("&lt;", "<", "&gt;", ">", "&amp;", "&")
)

// splitUnitExec reads the words of an ExecStart line written by unitExec.
func splitUnitExec(line string) []string {
	var words []string
	var cur strings.Builder
	in := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case !in && c == '"':
			in = true
			cur.Reset()
		case in && c == '\\' && i+1 < len(line):
			i++
			cur.WriteByte(line[i])
		case in && c == '%' && i+1 < len(line) && line[i+1] == '%':
			i++
			cur.WriteByte('%')
		case in && c == '"':
			in = false
			words = append(words, cur.String())
		case in:
			cur.WriteByte(c)
		}
	}
	return words
}

type otherJob struct {
	name string
	args []string // without the program
}

// otherSystemdJobs are the other om-*.service units that om wrote (they carry its OM_HOME line), with their arguments.
func (s *Sched) otherSystemdJobs() []otherJob {
	var jobs []otherJob
	ents, _ := os.ReadDir(s.systemdUserDir())
	for _, e := range ents {
		n := e.Name()
		if !strings.HasPrefix(n, "om-") || !strings.HasSuffix(n, ".service") {
			continue
		}
		name := strings.TrimSuffix(strings.TrimPrefix(n, "om-"), ".service")
		b, err := os.ReadFile(filepath.Join(s.systemdUserDir(), n))
		if err != nil || ownJobs[name] || !reUnitOMHome.Match(b) {
			continue
		}
		if words := splitUnitExec(strings.TrimPrefix(reExecStart.FindString(string(b)), "ExecStart=")); len(words) > 1 {
			jobs = append(jobs, otherJob{name, words[1:]})
		}
	}
	return jobs
}

func (s *Sched) programArray(args []string) string {
	var b strings.Builder
	for _, a := range s.cmd(args) {
		b.WriteString("<string>" + xmlEscape(a) + "</string>")
	}
	return "<key>ProgramArguments</key><array>" + b.String() + "</array>"
}

// refreshLaunchdOthers points the other dev.om.*.plist agents at this om, keeping their timing.
func (s *Sched) refreshLaunchdOthers() []string {
	var changed []string
	dir := filepath.Dir(s.launchdPlist("x"))
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		n := e.Name()
		if !strings.HasPrefix(n, "dev.om.") || !strings.HasSuffix(n, ".plist") {
			continue
		}
		name := strings.TrimSuffix(strings.TrimPrefix(n, "dev.om."), ".plist")
		path := filepath.Join(dir, n)
		b, err := os.ReadFile(path)
		if err != nil || ownJobs[name] {
			continue
		}
		m := reProgramArgs.FindStringSubmatch(string(b))
		if m == nil || !strings.Contains(string(b), "<key>OM_HOME</key>") {
			continue
		}
		var args []string
		for i, w := range reXMLString.FindAllStringSubmatch(m[1], -1) {
			if i > 0 {
				args = append(args, xmlUnescape.Replace(w[1]))
			}
		}
		want := s.programArray(args)
		if len(args) == 0 || m[0] == want {
			continue
		}
		if write(path, strings.Replace(string(b), m[0], want, 1)) != nil {
			continue
		}
		s.Run([]string{"launchctl", "unload", path})
		s.Run([]string{"launchctl", "load", path})
		changed = append(changed, name)
	}
	return changed
}

// refreshSchtasksOthers points the other om-* scheduled tasks at this om, keeping their timing.
func (s *Sched) refreshSchtasksOthers() []string {
	var changed []string
	for _, line := range strings.Split(s.Run([]string{"schtasks", "/Query", "/FO", "CSV", "/NH"}).Stdout, "\n") {
		task := strings.Trim(strings.SplitN(strings.TrimSpace(line), ",", 2)[0], `"\ `)
		if !strings.HasPrefix(task, "om-") || ownJobs[strings.TrimPrefix(task, "om-")] {
			continue
		}
		m := reTaskToRun.FindStringSubmatch(s.Run([]string{"schtasks", "/Query", "/TN", task, "/V", "/FO", "LIST"}).Stdout)
		if m == nil {
			continue
		}
		var words []string
		for _, w := range reQuoted.FindAllStringSubmatch(m[1], -1) {
			words = append(words, w[1])
		}
		if len(words) < 2 || len(s.OMCmd) == 0 || words[0] == s.OMCmd[0] {
			continue
		}
		if s.Run([]string{"schtasks", "/Change", "/TN", task, "/TR", quoteAll(s.cmd(words[1:]))}).Code == 0 {
			changed = append(changed, strings.TrimPrefix(task, "om-"))
		}
	}
	return changed
}
