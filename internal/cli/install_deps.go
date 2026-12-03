package cli

import (
	"regexp"
	"strconv"
	"strings"
)

// windows11 is the first build of Windows 11, which Podman's current Windows guide asks for.
const windows11 = 22000

var windowsVersion = regexp.MustCompile(`(\d+)\.\d+\.(\d+)`)

// oldWindows reports a Windows older than Podman supports, with what to do instead. A version that cannot be read is
// not called old. Setup asks only when Podman is missing or its VM does not start: one that works is left alone.
func (a *App) oldWindows() (what string, steps []string, old bool) {
	if a.GOOS != "windows" {
		return "", nil, false
	}
	r := a.Run([]string{"cmd", "/c", "ver"})
	m := windowsVersion.FindStringSubmatch(r.Stdout)
	if r.Code != 0 || m == nil {
		return "", nil, false
	}
	major, _ := strconv.Atoi(m[1])
	build, _ := strconv.Atoi(m[2])
	if major > 10 || (major == 10 && build >= windows11) {
		return "", nil, false
	}
	return "This Windows (version " + m[0] + ") is older than Podman supports: it needs Windows 11", []string{
		"upgrade this PC to Windows 11, at the PC and with an administrator account",
		"or leave om off this PC: run it on a Linux machine and open its apps in this PC's browser"}, true
}

// composeProblem says why `<rt> compose` cannot serve om: it is missing, or it is podman-compose, which cannot print
// the resolved configuration as JSON (the deploy gate and the routes read that).
func (a *App) composeProblem(rt string) string {
	r := a.Run([]string{rt, "compose", "version"})
	switch {
	case r.Code != 0:
		return "`" + rt + " compose` missing"
	case strings.Contains(r.Stdout+r.Stderr, "podman-compose version"):
		return "`" + rt + " compose` is podman-compose, which om cannot use: it needs docker-compose v2"
	}
	return ""
}

const composeAdvice = "Install docker-compose v2 as Podman's compose provider (it only talks to Podman's socket; podman-compose is not enough)."

// installCommands are the commands that install what is wanted ("podman", "compose", "git") with this machine's own
// package manager; nil when it has none om knows.
func (a *App) installCommands(want []string) [][]string {
	has := func(name string) bool { _, err := a.LookPath(name); return err == nil }
	line := func(prefix []string, names map[string]string) [][]string {
		cmd := append([]string{}, prefix...)
		for _, w := range want {
			cmd = append(cmd, names[w])
		}
		return [][]string{cmd}
	}
	switch a.GOOS {
	case "windows":
		if !has("winget") {
			return nil
		}
		ids := map[string]string{"podman": "RedHat.Podman", "compose": "Docker.DockerCompose", "git": "Git.Git"}
		var out [][]string
		for _, w := range want { // winget asks about each package's terms itself
			out = append(out, []string{"winget", "install", "-e", "--id", ids[w]})
		}
		return out
	case "darwin":
		if !has("brew") {
			return nil
		}
		return line([]string{"brew", "install"}, map[string]string{"podman": "podman", "compose": "docker-compose", "git": "git"})
	}
	names := map[string]string{"podman": "podman", "compose": "docker-compose", "git": "git"}
	switch {
	case has("apt-get"):
		if a.Run([]string{"apt-cache", "show", "docker-compose-v2"}).Code == 0 { // Ubuntu's name for it
			names["compose"] = "docker-compose-v2"
		}
		return line([]string{"sudo", "apt-get", "install", "-y"}, names)
	case has("dnf"):
		return line([]string{"sudo", "dnf", "install", "-y"}, names)
	case has("pacman"):
		return line([]string{"sudo", "pacman", "-S", "--needed", "--noconfirm"}, names)
	}
	return nil
}

// installMissing asks once, then installs. done reports that every command ran and succeeded; otherwise steps are
// what the user does instead.
func (a *App) installMissing(why string, want []string) (done bool, steps []string) {
	commands := a.installCommands(want)
	if commands == nil {
		switch a.GOOS {
		case "windows":
			return false, []string{"winget is not available in this session (over SSH it usually is not): run `om setup` at this PC's own desktop, or install Podman Desktop (https://podman-desktop.io) there and let it set up Podman, its machine and Compose", "open a new terminal"}
		case "darwin":
			return false, []string{"install Homebrew (https://brew.sh) and run `om setup` again, or install Podman Desktop (https://podman-desktop.io)"}
		}
		return false, []string{"install podman, docker-compose v2 and git with your package manager"}
	}
	shown := make([]string, len(commands))
	for i, c := range commands {
		shown[i] = strings.Join(c, " ")
	}
	if !a.Confirm("  " + why + ". Install it now? om runs:\n      " + strings.Join(shown, "\n      ") + "\n ") {
		return false, shown
	}
	for _, c := range commands {
		if code := a.Passthrough(c, "", nil); code != 0 {
			a.warn("`%s` failed (exit %d).", strings.Join(c, " "), code)
			return false, shown
		}
	}
	return true, nil
}
