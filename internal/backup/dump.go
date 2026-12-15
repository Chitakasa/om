package backup

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/Chitakasa/om/internal/labels"
)

// A service with om.backup.cmd makes its own consistent copy: `om backup` runs the command inside the running
// container and keeps what it prints (a database dump) as a file of the backup; the service is not stopped and its
// volumes are not copied (a live copy of a database's files may not even start). On `om restore`, once the service
// runs again, om.backup.restore is fed that file on its stdin.
const (
	// OffLabel (`om.backup=off`) leaves a service's volumes and data folders out of every backup: a rebuildable
	// cache or a large download that nobody would restore. The backup says so in its list of what it does not hold.
	OffLabel     = "om.backup"
	DumpLabel    = "om.backup.cmd"
	RestoreLabel = "om.backup.restore"
	maxCommand   = 1024
)

var (
	dumpFileRE = regexp.MustCompile(`^dump-[A-Za-z0-9_.-]{1,120}\.out$`)
	serviceRE  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
)

// Dump is one service that makes its own copy.
type Dump struct {
	Folder, Service, Container string
	Cmd, Restore               string
}

// CheckCommand reports a label value that cannot be a command: empty, longer than 1024, or more than one line.
func CheckCommand(v string) error {
	switch {
	case strings.TrimSpace(v) == "":
		return errors.New("empty")
	case len(v) > maxCommand:
		return fmt.Errorf("longer than %d characters", maxCommand)
	case strings.ContainsFunc(v, func(r rune) bool { return (r < 32 && r != '\t') || r == 127 }):
		return errors.New("more than one line, or a control character")
	}
	return nil
}

// DumpFile is the file of a service's dump in a backup.
func DumpFile(service string) string {
	return "dump-" + clip(unsafe.ReplaceAllString(service, "_")) + ".out"
}

// Dumps lists a compose folder's services that make their own copy, and what is wrong with their labels.
func Dumps(f Folder) ([]Dump, []string) {
	services, _ := f.Config["services"].(map[string]any)
	names := make([]string, 0, len(services))
	for n := range services {
		names = append(names, n)
	}
	sort.Strings(names)
	var out []Dump
	var problems []string
	for _, n := range names {
		svc, _ := services[n].(map[string]any)
		lbl := labels.Service(svc)
		cmd, restore := str(lbl[DumpLabel]), str(lbl[RestoreLabel])
		if cmd == "" && restore == "" {
			continue
		}
		bad := func(label string, err error) { problems = append(problems, fmt.Sprintf("%s: %s is %v", n, label, err)) }
		switch {
		case cmd == "":
			problems = append(problems, fmt.Sprintf("%s: %s needs %s (the dump it restores)", n, RestoreLabel, DumpLabel))
			continue
		case CheckCommand(cmd) != nil:
			bad(DumpLabel, CheckCommand(cmd))
			continue
		case restore != "" && CheckCommand(restore) != nil:
			bad(RestoreLabel, CheckCommand(restore))
			continue
		case !serviceRE.MatchString(n):
			problems = append(problems, fmt.Sprintf("%q is not a service name a backup can hold", n))
			continue
		}
		container := str(svc["container_name"])
		if container == "" {
			problems = append(problems, fmt.Sprintf("%s: no container name in the compose config", n))
			continue
		}
		out = append(out, Dump{Folder: f.Name, Service: n, Container: container, Cmd: cmd, Restore: restore})
	}
	return out, problems
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
