package cli

import (
	"encoding/json"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Chitakasa/om/internal/policy"
	"github.com/Chitakasa/om/internal/py"
	"github.com/Chitakasa/om/internal/workspace"
)

// After `compose up` om checks what it started, from facts the engine reports and never from what an app is: each
// container's state, health and exit code, the last lines it printed, and which of its exposed ports anything listens on.
// A container that failed says why in plain words, instead of leaving the user a red dot and a stack of dependants that
// never started.

// svcState is one container of a project, as `compose ps` reports it.
type svcState struct {
	Name, Service, State, Health string
	ExitCode                     int
}

// stillRunning names the services of a compose folder that run after a `down` that said it worked: an engine that
// exits 0 and does nothing must not be taken at its word. Nil when the engine gave no report to judge by.
func (a *App) stillRunning(rt, composeFile, dir string, env []string) []string {
	r := a.RunIn(workspace.Compose(rt, composeFile, "ps", "-a", "--format", "json"), dir, env)
	if r.Code != 0 {
		return nil
	}
	var up []svcState
	for _, s := range parsePS(r.Stdout) {
		if s.State == "running" {
			up = append(up, s)
		}
	}
	if len(up) == 0 {
		return nil
	}
	// every folder of a workspace shares one compose project, so ps lists the others too: only this folder's own count.
	cfg, _ := policy.ComposeConfig(a.RunIn, rt, composeFile, env)
	if own, _ := cfg["services"].(map[string]any); len(own) == 0 {
		return nil // whose they are cannot be told
	}
	var names []string
	for _, s := range ownServices(up, cfg) {
		names = append(names, s.Service)
	}
	return names
}

// parsePS reads `compose ps --format json`, which is one JSON array or one object per line, whatever the version.
func parsePS(out string) []svcState {
	type row struct {
		Name, Service, State, Health string
		ExitCode                     int
	}
	var rows []row
	out = strings.TrimSpace(out)
	if strings.HasPrefix(out, "[") {
		json.Unmarshal([]byte(out), &rows)
	} else {
		for _, ln := range strings.Split(out, "\n") {
			var r row
			if json.Unmarshal([]byte(strings.TrimSpace(ln)), &r) == nil && r.Name != "" {
				rows = append(rows, r)
			}
		}
	}
	var res []svcState
	for _, r := range rows {
		if r.Name != "" {
			res = append(res, svcState(r))
		}
	}
	sort.Slice(res, func(i, j int) bool { return res[i].Service < res[j].Service })
	return res
}

// settled is true when nothing is still on its way up: no container is starting, restarting or waiting to be created.
func settled(ss []svcState) bool {
	for _, s := range ss {
		if s.State == "restarting" || s.State == "created" || (s.State == "running" && s.Health == "starting") {
			return false
		}
	}
	return true
}

// failed reports whether a container did not come up: it exited with an error, keeps restarting, or is unhealthy.
func (s svcState) failed() bool {
	switch s.State {
	case "exited", "dead":
		return s.ExitCode != 0
	case "restarting":
		return true
	case "running":
		return s.Health == "unhealthy"
	}
	return false
}

var causes = []struct {
	re   *regexp.Regexp
	text string
}{
	{regexp.MustCompile(`(?i)is a directory`), "a file was expected but a folder is there (a missing file that a mount or a secret points at: create it or give it a value)"},
	{regexp.MustCompile(`(?i)(password|secret|token|api key)[^\n]{0,60}(not (set|specified|provided)|required|empty|missing|must)|(missing|no|empty|must (set|specify))[^\n]{0,40}(password|secret|token|api key)`), "it wants a password, key or other setting that is empty or missing"},
	{regexp.MustCompile(`(?i)address already in use`), "its port is already taken (another container or program on this machine)"},
	{regexp.MustCompile(`(?i)(bind|listen)[^\n]{0,60}permission denied|cannot bind[^\n]{0,40}privileged port`), "it listens on a port below 1024, which it may not: set a higher port in the app, or add the NET_BIND_SERVICE capability"},
	{regexp.MustCompile(`(?i)read-only file system`), "it writes to a place that is read-only: give that folder a volume or a tmpfs"},
	{regexp.MustCompile(`(?i)permission denied|operation not permitted|cannot (create|open|write|chown)`), "it cannot read or write a folder: check the owner of the volume or bind mount (a rootless engine maps users, so a folder made by another user may not open)"},
	{regexp.MustCompile(`(?i)no such file or directory|not found`), "a file, command or path it needs is missing in the image or the mount"},
	{regexp.MustCompile(`(?i)connection refused|could not (translate|resolve) host|name or service not known|no route to host|temporary failure in name resolution|unknown host`), "it could not reach another service or the internet (not ready yet, the wrong name, or outbound traffic is not allowed: om.egress)"},
	{regexp.MustCompile(`(?i)out of memory|cannot allocate memory`), "it ran out of memory: raise om.mem"},
}

// diagnose names the likely cause of a container's failure from its exit code and the last lines it printed.
func diagnose(exit int, logs string) string {
	switch exit {
	case 127:
		return "the command it runs does not exist in the image (check the image, its tag and any command: or entrypoint:)"
	case 126:
		return "the command exists but cannot run (not executable, or built for another processor)"
	case 137:
		return "it was killed, most often for using more memory than it may (om.mem), or stopped by the engine"
	case 139, 134:
		return "it crashed"
	}
	for _, c := range causes {
		if c.re.MatchString(logs) {
			return c.text
		}
	}
	return ""
}

// listening is what one container listens on: for each port, whether the address is every interface or only loopback.
type listening map[int]bool // true: reachable from other containers

// parseListeners reads /proc/<pid>/net/tcp and tcp6 text: the sockets in LISTEN state.
func parseListeners(text string, l listening) {
	for _, ln := range strings.Split(text, "\n")[1:] {
		f := strings.Fields(ln)
		if len(f) < 4 || f[3] != "0A" {
			continue
		}
		addr, port, ok := strings.Cut(f[1], ":")
		if !ok {
			continue
		}
		p, err := strconv.ParseUint(port, 16, 32)
		if err != nil {
			continue
		}
		loop := (len(addr) == 8 && strings.HasSuffix(addr, "7F")) || addr == "00000000000000000000000001000000" || strings.HasSuffix(addr, "FFFF00000100007F")
		if _, seen := l[int(p)]; !loop || !seen {
			l[int(p)] = !loop || l[int(p)]
		}
	}
}

// exposedPorts are the ports a service of a compose config says it listens on.
func exposedPorts(svc map[string]any) []int {
	var out []int
	list, _ := svc["expose"].([]any)
	for _, e := range list {
		s := strings.TrimSpace(py.Str(e))
		s, _, _ = strings.Cut(s, "/")
		if p, err := strconv.Atoi(s); err == nil && p > 0 {
			out = append(out, p)
		}
	}
	return out
}

// containerListeners reads the TCP listeners of a running container from the host's view of its network namespace.
// ok is false where that is not possible (another OS, an engine in a VM).
func (a *App) containerListeners(rt, name string) (listening, bool) {
	if a.GOOS != "linux" || !a.Eng.LocalEngine(rt) {
		return nil, false
	}
	r := a.Run([]string{rt, "inspect", "--format", "{{.State.Pid}}", name})
	pid := py.Strip(r.Stdout)
	if n, err := strconv.Atoi(pid); r.Code != 0 || err != nil || n <= 0 {
		return nil, false
	}
	l := listening{}
	read := false
	for _, f := range []string{"tcp", "tcp6"} {
		if b, err := os.ReadFile("/proc/" + pid + "/net/" + f); err == nil {
			parseListeners(string(b), l)
			read = true
		}
	}
	return l, read
}

// verifyLooks is how many times om looks at a started project before it calls a container with no health check well.
const verifyLooks = 3

// A container that failed and runs again is well once it has stayed up: running on stableLooks looks in a row and, when
// the engine says when it started, for at least stableFor. One that keeps failing (failLimit failed looks) is a loop.
const (
	stableLooks = 3
	stableFor   = 5 * time.Second
	failLimit   = 4
)

// restartPolicy is what the compose file says about restarting a service: "" when it does not say, "?" when om has no
// file to read (so a failed container may still come back).
func restartPolicy(cfg map[string]any, svc string) string {
	services, _ := cfg["services"].(map[string]any)
	if len(services) == 0 {
		return "?"
	}
	m, _ := services[svc].(map[string]any)
	p, _ := m["restart"].(string)
	return p
}

// upSince asks the engine when a container started; false when it cannot say.
func (a *App) upSince(rt, name string) (time.Time, bool) {
	r := a.Run([]string{rt, "inspect", "-f", "{{.State.StartedAt}}", name})
	if r.Code != 0 {
		return time.Time{}, false
	}
	txt := strings.TrimSpace(r.Stdout)
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999 -0700 MST"} {
		if t, err := time.Parse(layout, txt); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// verifyProject waits for the project's containers to settle and reports each one that did not come up, or that came up
// and does not answer where it says it listens. It returns false when something failed. A container that fails once and
// then stays up, as many apps do while they wait for their database, is not a failure.
func (a *App) verifyProject(rt, dir string, psCmd []string, env []string, cfg map[string]any) bool {
	ok, _ := a.verifyProjectSeen(rt, dir, psCmd, env, cfg)
	return ok
}

// verifyProjectSeen is verifyProject, and also says whether it saw any of the folder's containers: when it could not
// (the engine answered nothing), the caller must not say the folder is running.
func (a *App) verifyProjectSeen(rt, dir string, psCmd []string, env []string, cfg map[string]any) (bool, bool) {
	var ss []svcState
	seen := map[string]svcState{} // a container seen failed on any look, even if it was running on the next
	bad := map[string]int{}       // how many looks found it failed
	streak := map[string]int{}    // how many looks in a row found it running
	stable := func(s svcState) bool {
		if s.State != "running" || s.Health == "unhealthy" || streak[s.Service] < stableLooks {
			return false
		}
		if since, ok := a.upSince(rt, s.Name); ok && a.Now().Sub(since) < stableFor {
			return false
		}
		return true
	}
	// recovering: a container that failed may still come back, so om keeps looking.
	recovering := func() bool {
		for _, s := range ss {
			if _, was := seen[s.Service]; !was || bad[s.Service] >= failLimit || stable(s) {
				continue
			}
			if s.State == "running" || s.State == "restarting" || restartPolicy(cfg, s.Service) != "" && restartPolicy(cfg, s.Service) != "no" {
				return true
			}
		}
		return false
	}
	for i := 0; i < 24; i++ {
		r := a.RunIn(psCmd, dir, env) // the same environment as `up`: it names the compose project, or ps finds nothing
		if r.Code != 0 {
			return true, false // no report to judge by
		}
		ss = ownServices(parsePS(r.Stdout), cfg)
		for _, s := range ss {
			switch {
			case s.failed():
				seen[s.Service] = s
				bad[s.Service]++
				streak[s.Service] = 0
			case s.State == "running":
				streak[s.Service]++
			default:
				streak[s.Service] = 0
			}
		}
		// A container that crashes a moment after it starts is "running" on the first look, so look a few times before
		// calling anything settled; one that failed is given the time to come back.
		if len(ss) == 0 || (settled(ss) && !recovering() && (i+1 >= verifyLooks || len(seen) > 0)) {
			break
		}
		a.Sleep(2 * 1e9)
	}
	// One that failed and is running again, with no health check to say it is well, is a loop unless it has stayed up.
	for i, s := range ss {
		if prev, ok := seen[s.Service]; ok && !s.failed() && s.State == "running" && s.Health != "healthy" && !stable(s) {
			prev.State = "restarting"
			ss[i] = prev
		}
	}
	ok := true
	broken := map[string]bool{}
	for _, s := range ss {
		if !s.failed() {
			continue
		}
		ok = false
		broken[s.Service] = true
		what := map[string]string{"running": "is not healthy", "restarting": "keeps restarting"}[s.State]
		if what == "" {
			what = "exited (" + strconv.Itoa(s.ExitCode) + ")"
		}
		a.p("    \033[31m✗ %s %s\033[0m", s.Service, what)
		logs := ""
		if r := a.Run([]string{rt, "logs", "--tail", "12", s.Name}); r.Code == 0 {
			logs = py.Strip(r.Stdout + "\n" + r.Stderr)
		}
		for _, ln := range distinctLines(logs) {
			a.p("        │ %s", ln)
		}
		if c := diagnose(s.ExitCode, logs); c != "" {
			a.p("      Likely: %s", c)
		}
	}
	services, _ := cfg["services"].(map[string]any)
	for _, s := range ss {
		if s.State == "created" {
			ok = false
			a.p("    \033[33m⚠ %s was not started%s\033[0m", s.Service, pick(len(broken) > 0, ": it waits for a service that failed", ""))
		}
		if !s.failed() && s.State == "running" && s.Health == "starting" {
			a.p("    \033[33m⚠ %s is still starting (its health check has not passed yet): `om status` later\033[0m", s.Service)
		}
	}
	for _, s := range ss {
		svc, _ := services[s.Service].(map[string]any)
		ports := exposedPorts(svc)
		if s.State != "running" || s.Health == "starting" || s.Health == "unhealthy" || len(ports) == 0 {
			continue
		}
		l, can := a.containerListeners(rt, s.Name)
		if !can {
			continue
		}
		for _, p := range ports {
			reach, listens := l[p]
			switch {
			case listens && !reach:
				ok = false
				a.p("    \033[31m✗ %s listens on port %d only inside itself (127.0.0.1), so nothing else can reach it\033[0m", s.Service, p)
				a.p("      Likely: set the app's listen address to 0.0.0.0 (often a HOST or BIND setting)")
			case !listens:
				a.p("    \033[33m⚠ %s is running, but nothing listens on port %d yet (it may still be starting, or it uses another port: dashboard.port)\033[0m", s.Service, p)
			}
		}
	}
	return ok, len(ss) > 0
}

// ownServices keeps the containers of this compose file: every folder of a workspace shares one compose project, so ps
// lists the others too, and a failure elsewhere is reported when that folder starts.
func ownServices(ss []svcState, cfg map[string]any) []svcState {
	services, _ := cfg["services"].(map[string]any)
	if len(services) == 0 {
		return ss
	}
	var own []svcState
	for _, s := range ss {
		if _, ok := services[s.Service]; ok {
			own = append(own, s)
		}
	}
	return own
}

// distinctLines is the log's lines without the repeats a restart loop prints: each distinct line once, in the order it
// first appeared, with how many times it came.
func distinctLines(logs string) []string {
	var order []string
	count := map[string]int{}
	for _, ln := range strings.Split(logs, "\n") {
		if ln = lastRunes(strings.TrimRight(ln, " \r"), 160); ln != "" {
			if count[ln] == 0 {
				order = append(order, ln)
			}
			count[ln]++
		}
	}
	for i, ln := range order {
		if n := count[ln]; n > 1 {
			order[i] = ln + " (×" + strconv.Itoa(n) + ")"
		}
	}
	return order
}
