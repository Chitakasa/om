package cli

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/state"
)

func setupApp(t *testing.T, answers string) (*App, *bytes.Buffer, *[]string) {
	t.Helper()
	a := sandboxApp(t)
	var out bytes.Buffer
	a.Out, a.GOOS = &out, "linux"
	a.Interactive, a.In = answers != "", bufio.NewReader(strings.NewReader(answers))
	a.Core.ProcRoot = t.TempDir()
	a.PortTaken = func(string, int) bool { return false }
	a.UDPPortTaken = func(string, int) bool { return false }
	port := filepath.Join(a.Core.ProcRoot, "sys", "net", "ipv4", "ip_unprivileged_port_start")
	os.MkdirAll(filepath.Dir(port), 0o755)
	os.WriteFile(port, []byte("1024\n"), 0o644)
	var calls []string
	fake := func(c []string) state.Result {
		calls = append(calls, strings.Join(c, " "))
		return state.Result{Code: 1}
	}
	a.Run, a.Det.Run, a.Eng.Run, a.Sched.Run = fake, fake, fake, fake
	a.LookPath = func(string) (string, error) { return "", errors.New("missing") }
	a.Passthrough = func(c []string, _ string, _ []string) int {
		calls = append(calls, "TTY "+strings.Join(c, " "))
		return 0
	}
	return a, &out, &calls
}

func TestSetupWithoutATerminalChangesNothingOfTheSystem(t *testing.T) {
	a, out, calls := setupApp(t, "")
	if err := a.cmdSetup(); err == nil {
		t.Fatal("setup without an engine read as finished")
	}
	if got := strings.Join(*calls, "\n"); strings.Contains(got, "TTY") || strings.Contains(got, "sudo") {
		t.Errorf("ran:\n%s", got)
	}
	for _, want := range []string{"Podman is missing", "sudo sh -c", "git is missing", "Setup is NOT finished: Podman is missing", "2. om setup"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in\n%s", want, out.String())
		}
	}
	if _, err := os.Stat(a.D.UserEnv); err != nil {
		t.Error("no settings file")
	}
}

func TestSetupAllowsThePortsOnAYes(t *testing.T) {
	a, _, calls := setupApp(t, "y\n")
	a.cmdSetup() // no engine here: it ends unfinished
	if got := strings.Join(*calls, "\n"); !strings.Contains(got, "TTY sudo sh -c echo net.ipv4.ip_unprivileged_port_start=80") {
		t.Errorf("ran:\n%s", got)
	}
}

func TestRunOmJudgesASilentExitByItsCode(t *testing.T) {
	for sudo, failed := range map[bool]bool{true: false, false: true} {
		a, out, _ := setupApp(t, "")
		a.FW.OS, a.FW.Out, a.FW.NftInstalled = "linux", out, filepath.Join(t.TempDir(), "om-firewall.nft")
		a.FW.LookPath = func(string) (string, error) { return "nft", nil }
		a.FW.Sudo = func([]string) bool { return sudo }
		if err := a.Core.EnsureCorePrerequisites(); err != nil {
			t.Fatal(err)
		}
		err := a.runOm("firewall", "apply")
		if (err != nil) != failed || (err != nil && !strings.Contains(err.Error(), "om firewall apply")) {
			t.Errorf("sudo %v: %v\n%s", sudo, err, out.String())
		}
	}
}

func TestSetupInstallsWhatIsMissingAfterOneYes(t *testing.T) {
	for _, c := range []struct {
		goos, manager string
		want          []string
	}{
		{"linux", "pacman", []string{"TTY sudo pacman -S --needed --noconfirm podman docker-compose git"}},
		{"darwin", "brew", []string{"TTY brew install podman docker-compose git"}},
		{"windows", "winget", []string{"TTY winget install -e --id RedHat.Podman", "TTY winget install -e --id Docker.DockerCompose", "TTY winget install -e --id Git.Git"}},
	} {
		for answer, installs := range map[string]bool{"y\n": true, "n\n": false} {
			a, out, calls := setupApp(t, answer)
			a.GOOS = c.goos
			a.Core.ProcRoot = t.TempDir() // no port question
			a.LookPath = func(name string) (string, error) {
				if name == c.manager {
					return "/bin/" + name, nil
				}
				return "", errors.New("missing")
			}
			_, missing := a.setupEngine()
			ran := strings.Join(*calls, "\n")
			if missing == nil { // the tools still cannot be seen
				t.Fatalf("%s %q: finished", c.goos, answer)
			}
			for _, w := range c.want {
				if strings.Contains(ran, w) != installs {
					t.Errorf("%s %q: ran\n%s\n%s", c.goos, answer, ran, out.String())
				}
			}
			if installs != strings.Contains(missing.what, "does not see it yet") {
				t.Errorf("%s %q: %s", c.goos, answer, missing.what)
			}
		}
	}
}

func TestPodmanComposeIsNotEnough(t *testing.T) {
	a, _, _ := setupApp(t, "")
	a.Run = func([]string) state.Result { return state.Result{Stdout: "podman-compose version 1.6.0\n"} }
	if p := a.composeProblem("podman"); !strings.Contains(p, "docker-compose v2") {
		t.Error(p)
	}
	a.Run = func([]string) state.Result { return state.Result{Stdout: "Docker Compose version v2.30.0\n"} }
	if p := a.composeProblem("podman"); p != "" {
		t.Error(p)
	}
}

func TestSetupNamesAWindowsTooOldForPodman(t *testing.T) {
	for ver, old := range map[string]bool{
		"\r\nMicrosoft Windows [Version 10.0.18363.1500]\r\n": true, "Microsoft Windows [Version 6.1.7601]": true,
		"Microsoft Windows [Version 10.0.22631.4317]": false, "something else": false,
	} {
		a, out, calls := setupApp(t, "y\n")
		a.GOOS = "windows"
		a.LookPath = func(name string) (string, error) {
			if name == "winget" {
				return name, nil
			}
			return "", errors.New("missing")
		}
		a.Run = func(c []string) state.Result {
			if strings.Join(c, " ") == "cmd /c ver" {
				return state.Result{Stdout: ver}
			}
			return state.Result{Code: 1}
		}
		_, missing := a.setupEngine()
		if missing == nil {
			t.Fatal(ver)
		}
		offered := strings.Contains(strings.Join(*calls, "\n"), "winget install")
		if strings.Contains(missing.what, "needs Windows 11") != old || offered == old {
			t.Errorf("%q: %s (install offered: %v)\n%s", ver, missing.what, offered, out.String())
		}
	}
}
