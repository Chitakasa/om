package cli

import (
	"bytes"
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
	if a.verifyProject("podman", t.TempDir(), []string{"podman", "ps"}, map[string]any{}) {
		t.Fatal("a failed container must fail the start")
	}
	for _, want := range []string{"db exited (1)", "password is not specified", "Likely: it wants a password", "app was not started: it waits for a service that failed"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in\n%s", want, out.String())
		}
	}
}
