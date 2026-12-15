package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Chitakasa/om/internal/netdetect"
	"github.com/Chitakasa/om/internal/secrets"
	"github.com/Chitakasa/om/internal/state"
)

const unprivilegedPorts = "net.ipv4.ip_unprivileged_port_start=80"

func (a *App) ok(format string, v ...any)   { a.p("  \033[32m✓\033[0m "+format, v...) }
func (a *App) warn(format string, v ...any) { a.p("  \033[33m⚠\033[0m "+format, v...) }

// unfinished is what keeps setup from being done, and the steps that fix it.
type unfinished struct {
	what  string
	steps []string
}

// runOm runs one om command in this process, as if typed. A command that only says its exit code is judged by it.
func (a *App) runOm(args ...string) error {
	ns, err := a.Parser.Parse(args)
	if err != nil {
		return err
	}
	err = a.Dispatch(ns)
	var e *ExitError
	if errors.As(err, &e) && e.Msg == "" {
		if e.Code == 0 {
			return nil
		}
		return Die("`om %s` failed: see above.", strings.Join(args, " "))
	}
	return err
}

// cmdSetup prepares this machine for om, the same way on every OS. Every change that matters is asked about, and
// without a terminal the answer is no. Running it again is safe.
func (a *App) cmdSetup() error {
	a.p("\n\033[1mom setup\033[0m  (om %s)\n", a.Version)
	rt, missing := a.setupEngine()
	if a.GOOS == "linux" {
		a.setupPorts()
		a.setupClaims()
	}
	if err := a.Core.EnsureCorePrerequisites(); err != nil {
		return Die("%s", err)
	}
	if changed := a.Sched.Refresh(); len(changed) > 0 {
		a.ok("Scheduled jobs now run this om: %s", strings.Join(changed, ", "))
	}
	if a.Core.RefreshDashboard(rt) {
		a.ok("The dashboard now runs this om")
	}
	a.ok("Settings and state are ready")
	second := false
	if rt != "" {
		a.offerFreePorts(rt)
		second = a.anotherOm(rt)
	}
	a.setupPath()
	a.setupSigning()
	if second {
		a.warn("Another om runs on this machine: VPN trust and the firewall stay with it.")
	} else {
		a.setupVPN()
	}
	if rt != "" {
		a.setupCore(rt, second)
	}
	if missing != nil { // said in words, not only in colour: a terminal over SSH may show none
		a.p("\n\033[31m✗ Setup is NOT finished: %s.\033[0m\n  om is installed, but cannot run anything until this is fixed:", missing.what)
		for i, step := range append(missing.steps, "om setup") {
			a.p("    %d. %s", i+1, step)
		}
		a.p("")
		return Exit(1)
	}
	a.p("\n\033[32m✓ Setup done.\033[0m  Next, in your project folder:")
	a.p("    om init\n    om add web\n    om start")
	a.p("    om doctor     # verifies everything, with a fix for any problem\n")
	return nil
}

// setupEngine returns the engine once it answers, else "" after saying what is missing.
func (a *App) setupEngine() (string, *unfinished) {
	rt := a.Runtime()
	stop := func(what string, steps ...string) (string, *unfinished) {
		a.warn("%s", what)
		return "", &unfinished{what, steps}
	}
	if _, err := a.LookPath(rt); err != nil {
		if what, steps, old := a.oldWindows(); old { // installing it here would be no use
			return stop(what, steps...)
		}
		want := []string{"podman", "compose"}
		if _, err := a.LookPath("git"); err != nil {
			want = append(want, "git")
		}
		done, steps := a.installMissing("Podman is missing", want)
		if !done {
			return stop("Podman is missing", steps...)
		}
		if _, err := a.LookPath(rt); err != nil {
			return stop("Podman is installed now, but this terminal does not see it yet", "open a new terminal")
		}
	}
	if a.Run([]string{rt, "info"}).Code != 0 {
		if a.GOOS != "darwin" && a.GOOS != "windows" {
			return stop(rt+" is installed but not responding", rt+" info    (shows why)")
		}
		fresh := strings.TrimSpace(a.Run([]string{rt, "machine", "list", "--format", "{{.Name}}"}).Stdout) == ""
		question := "  Start the Podman VM now?"
		if fresh {
			question = "  Podman needs its Linux VM. Create it (downloads an image) and start it now?"
		}
		manual := []string{"podman machine start"}
		if fresh {
			manual = []string{"podman machine init", "podman machine start"}
		}
		if !a.Confirm(question) {
			return stop("The Podman VM is not running", manual...)
		}
		if (fresh && a.Passthrough([]string{rt, "machine", "init"}, "", nil) != 0) || a.Passthrough([]string{rt, "machine", "start"}, "", nil) != 0 {
			if what, steps, old := a.oldWindows(); old {
				return stop(what, steps...)
			}
			if a.GOOS == "windows" {
				manual = append([]string{"if WSL is missing: run `wsl --install` in an administrator PowerShell, then restart the PC"}, manual...)
			}
			return stop("The Podman VM did not start", manual...)
		}
	}
	a.ok("Engine: %s", rt)
	if problem := a.composeProblem(rt); problem != "" {
		done, steps := a.installMissing(problem, []string{"compose"})
		if !done {
			return stop(problem, steps...)
		}
		if again := a.composeProblem(rt); again != "" {
			return stop(again, "open a new terminal")
		}
	}
	return rt, nil
}

// setupPorts lets rootless containers answer on 80/443.
func (a *App) setupPorts() {
	b, err := os.ReadFile(filepath.Join(a.Core.ProcRoot, "sys", "net", "ipv4", "ip_unprivileged_port_start"))
	if start, e := strconv.Atoi(strings.TrimSpace(string(b))); err != nil || e != nil || start <= 80 {
		return
	}
	script := "echo " + unprivilegedPorts + " > /etc/sysctl.d/99-om.conf && sysctl -q --system"
	if a.Confirm("  Containers cannot use ports 80/443 yet. Allow it now (sudo, writes /etc/sysctl.d/99-om.conf)?") &&
		a.Passthrough([]string{"sudo", "sh", "-c", script}, "", nil) == 0 {
		a.ok("Ports 80 and 443 are allowed")
		return
	}
	a.warn("Later: sudo sh -c '%s'", script)
}

// setupClaims makes the folder where accounts record their ports.
func (a *App) setupClaims() {
	if a.ClaimsDir == "" || a.claimsDir() != "" {
		return
	}
	cmd := []string{"sudo", "install", "-d", "-m", "1777", a.ClaimsDir}
	if a.Confirm("  Let om keep each account's ports apart (sudo, creates "+a.ClaimsDir+")?") && a.Passthrough(cmd, "", nil) == 0 {
		a.ok("Port numbers are shared between accounts")
		return
	}
	a.warn("Needed only with more than one account: %s", strings.Join(cmd, " "))
}

func (a *App) setupPath() {
	dir := filepath.Dir(a.Exe)
	for _, p := range filepath.SplitList(a.Getenv("PATH")) {
		if filepath.Clean(p) == dir {
			return
		}
	}
	a.warn("%s is not on your PATH: add it, or open a new terminal.", dir)
}

// setupSigning turns on signed deploys when git signs with an SSH key.
func (a *App) setupSigning() {
	if _, err := a.LookPath("git"); err != nil {
		done, _ := a.installMissing("git is missing (a workspace that is a git repository gets signed deploys, rollback and sync)", []string{"git"})
		if _, err := a.LookPath("git"); !done || err != nil {
			a.warn("git is missing (a workspace that is a git repository gets signed deploys, rollback and sync): install it, then run `om setup` again.")
			return
		}
	}
	get := func(key string) string {
		return strings.TrimSpace(a.Run([]string{"git", "config", "--global", "--get", key}).Stdout)
	}
	if get("gpg.format") != "ssh" || get("user.signingkey") == "" {
		email := get("user.email")
		if email == "" {
			a.warn("git has no user.email: set it, then run `om setup` again to sign deploys.")
			return
		}
		if !a.Confirm("  Sign your git commits with an SSH key (om then deploys only signed commits)?") {
			a.warn("Deploys stay unsigned until git signs commits; `om setup` asks again.")
			return
		}
		home, err := os.UserHomeDir()
		if err != nil {
			a.warn("%s", err)
			return
		}
		key := filepath.Join(home, ".ssh", "id_ed25519")
		if _, err := os.Stat(key + ".pub"); err != nil {
			os.MkdirAll(filepath.Dir(key), 0o700)
			if a.Passthrough([]string{"ssh-keygen", "-t", "ed25519", "-f", key, "-C", email}, "", nil) != 0 {
				a.warn("ssh-keygen failed.")
				return
			}
		}
		for _, kv := range [][2]string{{"gpg.format", "ssh"}, {"user.signingkey", key + ".pub"}, {"commit.gpgsign", "true"}, {"tag.gpgsign", "true"}} {
			if a.Run([]string{"git", "config", "--global", kv[0], kv[1]}).Code != 0 {
				a.warn("git config %s failed.", kv[0])
				return
			}
		}
	}
	a.ok("git signs commits with your SSH key")
	if v := a.Settings().Get("OM_SIGNED", "auto"); v == "auto" || v == "" { // an explicit choice stays
		if err := a.runOm("config", "set", "OM_SIGNED=enforce"); err != nil {
			a.warn("%s", err)
		}
	}
}

// setupVPN asks about every tunnel not trusted yet: none is trusted without a yes (docs/adr/0003).
func (a *App) setupVPN() {
	trusted := netdetect.VPNItems(a.Settings()["OM_VPN"])
	for _, c := range a.Det.VPNCandidates() {
		if isTrusted(trusted, c.Name, c.IP) {
			continue
		}
		if a.Confirm("  VPN interface " + c.Name + " (" + c.IP + "): are ALL its members your own devices?") {
			if err := a.runOm("vpn", "trust", c.Name); err != nil {
				a.warn("%s", err)
			}
		} else {
			a.warn("%s is not trusted (later: om vpn trust %s).", c.Name, c.Name)
		}
	}
}

// coreElsewhere names the program folder a running core mounts when it is not this om's ("" when it is, or unknown).
func (a *App) coreElsewhere(rt string) string {
	r := a.Run([]string{rt, "inspect", state.CoreContainers[0], "--format", `{{range .Mounts}}{{.Source}}{{"\n"}}{{end}}`})
	for _, src := range strings.Split(r.Stdout, "\n") {
		if dir, ok := strings.CutSuffix(filepath.ToSlash(strings.TrimSpace(src)), "/core/caddy/Caddyfile"); ok && dir != filepath.ToSlash(a.D.Home) {
			return dir
		}
	}
	return ""
}

func (a *App) setupCore(rt string, second bool) {
	if a.Eng.ContainerRunning(rt, state.CoreContainers[0]) {
		old := a.coreElsewhere(rt)
		if old == "" {
			a.ok("The core is running")
		} else if a.Confirm("  The running core uses the files in " + old + ". Restart it now (services are briefly offline)?") {
			if err := a.runOm("core", "restart"); err != nil {
				a.warn("%s  (run `om doctor`)", err)
			}
		} else {
			a.warn("The core still uses the files in %s: keep that folder until `om core restart`.", old)
		}
	} else if a.Confirm("  Start the om core now (edge proxy, router, dashboard)?") {
		if err := a.runOm("core", "start"); err != nil {
			a.warn("The core did not start: run `om doctor`.")
		} else if len(secrets.ReadAuthUsers(filepath.Join(a.D.Auth, "private.conf"))) == 0 {
			a.warn("The private tier has no login: whoever reaches this machine's localhost or your VPN sees every private service. `om auth add <user>` adds one.")
		}
	}
	if a.bootChoice().At == "login" { // chosen with om boot enable --at login: setup does not undo it
		a.p("  Containers start when you log in (om boot enable --at login).")
	} else if a.Confirm("  Start containers automatically at boot?") {
		if err := a.runOm("boot", "enable"); err != nil {
			a.warn("%s", err)
		}
	}
	if second {
		return
	}
	if a.GOOS != "windows" && a.Confirm("  Apply the host firewall (only om's front door reachable from the network; uses sudo)?") {
		if err := a.runOm("firewall", "apply"); err != nil {
			a.warn("%s", err)
		}
	} else if a.GOOS == "windows" {
		a.warn("Firewall: `om firewall show`, then run the script from an elevated PowerShell.")
	}
}
