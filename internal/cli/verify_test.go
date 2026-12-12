package cli

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Chitakasa/om/internal/state"
)

func TestPSReadsAnArrayAndLines(t *testing.T) {
	arr := `[{"Name":"w_db_1","Service":"db","State":"exited","ExitCode":1},{"Name":"w_app_1","Service":"app","State":"created"}]`
	lines := `{"Name":"w_db_1","Service":"db","State":"exited","ExitCode":1}` + "\n" + `{"Name":"w_app_1","Service":"app","State":"created"}`
	for _, in := range []string{arr, lines} {
		got := parsePS(in)
		if len(got) != 2 || got[0].Service != "app" || got[1].ExitCode != 1 || !got[1].failed() || got[0].failed() {
			t.Fatalf("%q: %+v", in, got)
		}
	}
	if parsePS("") != nil && len(parsePS("")) != 0 {
		t.Fatal("empty output has no containers")
	}
}

func TestSettledWaitsForStartingAndRestarting(t *testing.T) {
	for _, s := range []svcState{{State: "restarting"}, {State: "created"}, {State: "running", Health: "starting"}} {
		if settled([]svcState{s}) {
			t.Errorf("%+v is not settled", s)
		}
	}
	if !settled([]svcState{{State: "running", Health: "healthy"}, {State: "exited", ExitCode: 1}, {State: "running"}}) {
		t.Error("these are settled")
	}
}

func TestADiagnosisComesFromTheExitCodeAndTheLogsNeverTheApp(t *testing.T) {
	cases := []struct {
		exit int
		logs string
		want string
	}{
		{127, "", "does not exist in the image"},
		{126, "", "cannot run"},
		{137, "", "memory"},
		{1, "mkdir /data: permission denied", "owner of the volume"},
		{1, "listen tcp :80: bind: permission denied", "below 1024"},
		{1, "Error: Database is uninitialized and superuser password is not specified.", "password"},
		{1, "cat: /run/secrets/x: Is a directory", "folder is there"},
		{1, "listen tcp :8080: bind: address already in use", "already taken"},
		{1, "dial tcp: lookup db: no such host\nname or service not known", "could not reach"},
		{1, "open /etc/app.conf: no such file or directory", "missing"},
		{1, "write /tmp/x: read-only file system", "read-only"},
		{1, "something odd", ""},
	}
	for _, c := range cases {
		got := diagnose(c.exit, c.logs)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("exit %d %q: %q, want %q", c.exit, c.logs, got, c.want)
		}
	}
}

func TestListenersTellLoopbackFromEveryInterface(t *testing.T) {
	l := listening{}
	parseListeners("  sl  local_address rem_address   st\n   0: 0100007F:1F90 00000000:0000 0A x\n   1: 00000000:0050 00000000:0000 0A x\n   2: 0100007F:0051 00000000:0000 01 x\n", l)
	parseListeners("  sl  local_address rem_address   st\n   0: 00000000000000000000000001000000:1BB8 00000000000000000000000000000000:0000 0A x\n   1: 00000000000000000000000000000000:0BB8 00000000000000000000000000000000:0000 0A x\n", l)
	if reach, ok := l[8080]; !ok || reach {
		t.Errorf("8080 is loopback only: %v", l)
	}
	if reach, ok := l[80]; !ok || !reach {
		t.Errorf("80 is open: %v", l)
	}
	if _, ok := l[81]; ok {
		t.Errorf("81 is not listening (state 01): %v", l)
	}
	if l[7096] || !l[3000] {
		t.Errorf("ipv6: %v", l)
	}
}

func TestExposedPortsReadsNumbersAndProtocols(t *testing.T) {
	got := exposedPorts(map[string]any{"expose": []any{"8080", 3000, "53/udp", "x"}})
	if len(got) != 3 || got[0] != 8080 || got[1] != 3000 || got[2] != 53 {
		t.Fatalf("%v", got)
	}
}

func TestStartVerificationNamesTheContainerThatFailedAndWhy(t *testing.T) {
	a, _, _, _ := bootStartApp(t)
	var out bytes.Buffer
	a.Out, a.Err = &out, &out
	a.Sleep = func(time.Duration) {}
	a.Run = func(c []string) (r state.Result) {
		switch {
		case len(c) > 1 && c[1] == "logs":
			r.Stdout = "Error: password is not specified"
		default:
			r.Stdout = `[{"Name":"ws_db","Service":"db","State":"exited","ExitCode":1},{"Name":"ws_app","Service":"app","State":"created"}]`
		}
		return
	}
	a.RunIn = func(c []string, dir string, env []string) (r state.Result) { return a.Run(c) }
	if a.verifyProject("podman", t.TempDir(), []string{"podman", "ps"}, nil, map[string]any{}) {
		t.Fatal("a failed container must fail the start")
	}
	for _, want := range []string{"db exited (1)", "password is not specified", "Likely: it wants a password", "app was not started: it waits for a service that failed"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in\n%s", want, out.String())
		}
	}
}

// A container that dies a second after it starts is "running" on the first look. om looks again, and a container that
// failed and is running again with no health check is a restart loop, not a success.
func TestStartVerificationCatchesAContainerThatCrashesAfterTheFirstLook(t *testing.T) {
	looks := func(states ...string) (*App, *bytes.Buffer, *int) {
		a, _, _, _ := bootStartApp(t)
		var out bytes.Buffer
		a.Out, a.Err = &out, &out
		a.Sleep = func(time.Duration) {}
		n := 0
		a.Run = func(c []string) (r state.Result) {
			if len(c) > 1 && c[1] == "logs" {
				r.Stdout = "fatal: config file missing"
				return
			}
			st := states[min(n, len(states)-1)]
			n++
			r.Stdout = `[{"Name":"ws_app","Service":"app",` + st + `}]`
			return
		}
		a.RunIn = func(c []string, dir string, env []string) state.Result { return a.Run(c) }
		return a, &out, &n
	}
	a, out, _ := looks(`"State":"running"`, `"State":"exited","ExitCode":3`)
	if a.verifyProject("podman", t.TempDir(), []string{"podman", "ps"}, nil, map[string]any{}) || !strings.Contains(out.String(), "app exited (3)") {
		t.Fatalf("a crash on the second look must fail the start:\n%s", out.String())
	}
	// Fails once, then stays up (an app waiting for its database): not a failure, and no rollback for it.
	a, out, _ = looks(`"State":"restarting"`, `"State":"running"`, `"State":"running"`)
	if !a.verifyProject("podman", t.TempDir(), []string{"podman", "ps"}, nil, map[string]any{}) {
		t.Fatalf("a container that failed once and has stayed up is well:\n%s", out.String())
	}
	// A loop: it is "running" on some looks and dead on the others, and it never stays up.
	a, out, _ = looks(`"State":"running"`, `"State":"exited","ExitCode":3`, `"State":"running"`, `"State":"exited","ExitCode":3`, `"State":"running"`, `"State":"exited","ExitCode":3`, `"State":"running"`, `"State":"exited","ExitCode":3`)
	if a.verifyProject("podman", t.TempDir(), []string{"podman", "ps"}, nil, map[string]any{}) {
		t.Fatalf("a container that keeps dying is a failure:\n%s", out.String())
	}
	a, out, n := looks(`"State":"running"`)
	if !a.verifyProject("podman", t.TempDir(), []string{"podman", "ps"}, nil, map[string]any{}) || *n != verifyLooks {
		t.Fatalf("a steady container is looked at %d times and passes: looks=%d\n%s", verifyLooks, *n, out.String())
	}
	a, out, n = looks(`"State":"running","Health":"healthy"`)
	if !a.verifyProject("podman", t.TempDir(), []string{"podman", "ps"}, nil, map[string]any{}) {
		t.Fatalf("a healthy container passes:\n%s", out.String())
	}
}

// ps must run with the environment `up` ran with: it carries COMPOSE_PROJECT_NAME, and without it compose looks for a
// project named after the folder, finds no containers and the check passes without looking at anything.
func TestStartVerificationAsksPsWithTheProjectsEnvironment(t *testing.T) {
	a, _, _, _ := bootStartApp(t)
	var out bytes.Buffer
	a.Out, a.Err = &out, &out
	a.Sleep = func(time.Duration) {}
	var got []string
	a.RunIn = func(c []string, dir string, env []string) (r state.Result) {
		got = env
		r.Stdout = `[{"Name":"ws_app","Service":"app","State":"running"}]`
		return
	}
	a.verifyProject("podman", t.TempDir(), []string{"podman", "ps"}, []string{"COMPOSE_PROJECT_NAME=ws"}, map[string]any{})
	if len(got) != 1 || got[0] != "COMPOSE_PROJECT_NAME=ws" {
		t.Fatalf("ps ran with %v", got)
	}
}

func TestStartVerificationReportsOnlyThisFoldersContainersAndEachLogLineOnce(t *testing.T) {
	a, _, _, _ := bootStartApp(t)
	var out bytes.Buffer
	a.Out, a.Err = &out, &out
	a.Sleep = func(time.Duration) {}
	a.RunIn = func(c []string, dir string, env []string) (r state.Result) {
		r.Stdout = `[{"Name":"ws_app","Service":"app","State":"exited","ExitCode":3},{"Name":"ws_other","Service":"other","State":"exited","ExitCode":1}]`
		return
	}
	a.Run = func(c []string) (r state.Result) {
		r.Stdout = "boom\nboom\nboom\nlast words"
		return
	}
	cfg := map[string]any{"services": map[string]any{"app": map[string]any{}}}
	a.verifyProject("podman", t.TempDir(), []string{"podman", "ps"}, nil, cfg)
	got := out.String()
	if strings.Contains(got, "other") || !strings.Contains(got, "boom (×3)") || strings.Count(got, "boom") != 1 || !strings.Contains(got, "last words") {
		t.Fatalf("only this folder's container, and each line once:\n%s", got)
	}
}

func TestRestoreRefusesWhenItCannotStopTheServicesFirst(t *testing.T) {
	err := restoreRefusal(errors.New("web: compose config failed"))
	if err == nil || !strings.Contains(err.Error(), "Not restored") || !strings.Contains(err.Error(), "web: compose config failed") || !strings.Contains(err.Error(), "om stop") {
		t.Fatalf("got %v", err)
	}
}

// With a restart policy, one look at "exited" is not the end: the engine brings it back, and om waits for that. Without
// one, nothing will, and it is reported at once.
func TestStartVerificationWaitsForARestartPolicyButNotForNothing(t *testing.T) {
	run := func(restart string, states ...string) (bool, string) {
		a, _, _, _ := bootStartApp(t)
		var out bytes.Buffer
		a.Out, a.Err = &out, &out
		sleeps := 0
		a.Sleep = func(time.Duration) { sleeps++ }
		n := 0
		a.Run = func(c []string) (r state.Result) { return }
		a.RunIn = func(c []string, dir string, env []string) (r state.Result) {
			r.Stdout = `[{"Name":"ws_app","Service":"app",` + states[min(n, len(states)-1)] + `}]`
			n++
			return
		}
		svc := map[string]any{}
		if restart != "" {
			svc["restart"] = restart
		}
		ok := a.verifyProject("podman", t.TempDir(), []string{"podman", "ps"}, nil, map[string]any{"services": map[string]any{"app": svc}})
		return ok, out.String()
	}
	if ok, out := run("unless-stopped", `"State":"exited","ExitCode":1`, `"State":"restarting"`, `"State":"running"`); !ok {
		t.Fatalf("it exited once, the policy brought it back and it stayed up:\n%s", out)
	}
	if ok, out := run("", `"State":"exited","ExitCode":1`, `"State":"running"`); ok || !strings.Contains(out, "app exited (1)") {
		t.Fatalf("with no restart policy nothing brings it back: reported at once\n%s", out)
	}
}
