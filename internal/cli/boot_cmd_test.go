package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/state"
)

// bootApp is a Linux/Podman machine whose linger setting and unit commands are fakes that record themselves.
func bootApp(t *testing.T, linger bool) (*App, *bytes.Buffer, *[]string, *bool) {
	t.Helper()
	a := sandboxApp(t)
	var out bytes.Buffer
	var ran []string
	on := linger
	a.Out, a.GOOS = &out, "linux"
	a.Sched.OS = "linux"
	a.Sched.LookPath = func(n string) (string, error) { return "/usr/bin/" + n, nil }
	a.Sched.User = func() string { return "me" }
	a.Sched.Run = func(c []string) state.Result {
		k := strings.Join(c, " ")
		ran = append(ran, k)
		switch {
		case k == "loginctl show-user me --property=Linger":
			return state.Result{Stdout: "Linger=" + map[bool]string{true: "yes", false: "no"}[on] + "\n"}
		case k == "loginctl enable-linger me":
			on = true
		case k == "loginctl disable-linger me":
			on = false
		case strings.Contains(k, "is-enabled podman-restart"):
			return state.Result{Stdout: "enabled\n"}
		case strings.Contains(k, "is-active om-heal"):
			return state.Result{Stdout: "active\n"}
		}
		return state.Result{}
	}
	return a, &out, &ran, &on
}

func has(ran []string, want string) bool {
	for _, c := range ran {
		if c == want {
			return true
		}
	}
	return false
}

func TestBootAtLoginKeepsRunningAfterLogout(t *testing.T) {
	a, out, ran, linger := bootApp(t, false)
	if err := a.cmdBoot(Namespace{"action": "enable", "at": "login"}); err != nil {
		t.Fatal(err)
	}
	if !*linger || !has(*ran, "systemctl --user disable podman-restart.service") || !strings.Contains(out.String(), "keep running when you log out") {
		t.Errorf("linger=%v\n%s\n%v", *linger, out.String(), *ran)
	}
	if c := a.bootChoice(); c.At != "login" || !c.LingerOurs {
		t.Errorf("choice %+v", c)
	}
	// it is a choice, not a fault: status and doctor say so
	out.Reset()
	a.cmdBoot(Namespace{"action": "status"})
	if !strings.Contains(out.String(), "at login (chosen with `om boot enable --at login`)") {
		t.Errorf("status: %q", out.String())
	}
	if r := a.docBoot("podman"); r.status != docPass {
		t.Errorf("doctor: %+v", r)
	}
}

func TestBootDisableUndoesOnlyWhatOmDid(t *testing.T) {
	// om turned linger on: disable turns it off again
	a, _, ran, linger := bootApp(t, false)
	a.cmdBoot(Namespace{"action": "enable", "at": "boot"})
	if !*linger || !a.bootChoice().LingerOurs {
		t.Fatalf("linger=%v choice %+v", *linger, a.bootChoice())
	}
	a.cmdBoot(Namespace{"action": "enable", "at": "boot"}) // enabling again does not forget whose linger it is
	*ran = nil
	a.cmdBoot(Namespace{"action": "disable"})
	if *linger || !has(*ran, "systemctl --user disable podman-restart.service") {
		t.Errorf("linger=%v %v", *linger, *ran)
	}
	for _, c := range *ran {
		if strings.Contains(c, "disable --now podman-restart") {
			t.Error("disabling stopped the unit: that stops the running containers")
		}
	}
	if _, err := os.Stat(filepath.Join(a.D.State, "boot.json")); err == nil {
		t.Error("the choice is still recorded")
	}

	// linger was on before om: it stays, and om says so
	a, out, _, linger := bootApp(t, true)
	a.cmdBoot(Namespace{"action": "enable", "at": "boot"})
	out.Reset()
	a.cmdBoot(Namespace{"action": "disable"})
	if !*linger || !strings.Contains(out.String(), "Linger stays on") {
		t.Errorf("linger=%v %q", *linger, out.String())
	}
}
