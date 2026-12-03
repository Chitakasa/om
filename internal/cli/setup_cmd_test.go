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
