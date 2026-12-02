package cli

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/Chitakasa/om/internal/state"
)

// TestUIOverSSH: the remote panel runs with the same port on both ends, the host is never read as an ssh option, and
// the address with its token is the one opened here.
func TestUIOverSSH(t *testing.T) {
	a := sandboxApp(t)
	out := &bytes.Buffer{}
	a.Out = out
	var ssh []string
	var opened []string
	var mu sync.Mutex
	a.Run = func(c []string) state.Result {
		mu.Lock()
		opened = append(opened, strings.Join(c, " "))
		mu.Unlock()
		return state.Result{}
	}
	a.Lines = func(_ context.Context, c []string, onLine func(string)) int {
		ssh = c
		onLine("\033[32m✓ om control panel (this machine only):\033[0m\r")
		onLine("    http://127.0.0.1:45123/#" + strings.Repeat("ab", 32) + "\r")
		onLine("  The part after # is this session's secret: anyone who has the whole address can use the panel.\r")
		onLine("  Ctrl-C stops it; it also stops after 30 minute(s) without a request.\r")
		onLine("  Control page closed.\r")
		return 0
	}
	if err := a.uiOverSSH("me@server", "om", "45123", 30, true); err != nil {
		t.Fatal(err)
	}
	want := "ssh -tt -o ExitOnForwardFailure=yes -L 127.0.0.1:45123:127.0.0.1:45123 -- me@server om ui --no-open --port 45123 --idle 30"
	if got := strings.Join(ssh, " "); got != want {
		t.Errorf("ssh:\n got %s\nwant %s", got, want)
	}
	s := out.String()
	if !strings.Contains(s, "http://127.0.0.1:45123/#"+strings.Repeat("ab", 32)+"\n") || strings.Count(s, "http://127.0.0.1:45123/#") != 1 {
		t.Errorf("the address is shown once, without \\r:\n%s", s)
	}
	if strings.Contains(s, "this machine only") || !strings.Contains(s, "Control page closed.") {
		t.Errorf("the remote's banner is replaced, the rest passed on:\n%s", s)
	}
	if len(opened) != 0 {
		t.Errorf("--no-open opened %v", opened)
	}
}

func TestUIOverSSHRefusesOptionsAndReportsAFailedStart(t *testing.T) {
	a := sandboxApp(t)
	out := &bytes.Buffer{}
	a.Out = out
	ran := false
	a.Lines = func(_ context.Context, c []string, onLine func(string)) int {
		ran = true
		onLine("bash: om: command not found")
		return 127
	}
	for _, h := range []string{"-oProxyCommand=touch /tmp/x", "-L1:2:3", "host name", "host;id", ""} {
		if h == "" {
			continue
		}
		if err := a.uiOverSSH(h, "om", "45123", 30, true); err == nil || ran {
			t.Errorf("host %q accepted", h)
		}
	}
	for _, r := range []string{"-c", "om;id", "$(id)"} {
		if err := a.uiOverSSH("server", r, "45123", 30, true); err == nil || ran {
			t.Errorf("remote om %q accepted", r)
		}
	}
	err := a.uiOverSSH("server", "om", "0", 30, true)
	if err == nil || !ran || !strings.Contains(out.String(), "command not found") || !strings.Contains(out.String(), "--remote-om") {
		t.Errorf("a failed start: %v\n%s", err, out.String())
	}
}

func TestMachinesSettingAndTunnel(t *testing.T) {
	ms, err := parseMachines(" vps=me@vps.example.org , pi=raspberrypi,")
	if err != nil || len(ms) != 2 || ms[0].Name != "vps" || ms[0].Host != "me@vps.example.org" || ms[1].Host != "raspberrypi" {
		t.Fatalf("%v %v", ms, err)
	}
	if ms, err := parseMachines(""); err != nil || len(ms) != 0 {
		t.Errorf("empty: %v %v", ms, err)
	}
	for _, bad := range []string{"vps", "VPS=x", "a=-oProxyCommand=id", "a=x,a=y", "a=host name", "a b=x"} {
		if _, err := parseMachines(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	a := sandboxApp(t)
	var argv []string
	a.Background = func(ctx context.Context, c []string, onLine func(string)) int {
		argv = c
		onLine("    http://127.0.0.1:" + c[len(c)-3] + "/#" + strings.Repeat("cd", 32) + "\r")
		<-ctx.Done()
		return 0
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	url, err := a.machineTunnel(ctx, "me@vps", "om", 30)
	if err != nil || !strings.HasSuffix(url, strings.Repeat("cd", 32)) {
		t.Fatalf("%q %v", url, err)
	}
	line := strings.Join(argv, " ")
	if !strings.Contains(line, "-tt -o BatchMode=yes") || !strings.Contains(line, "-- me@vps om ui --no-open --port") {
		t.Errorf("ssh: %s", line)
	}
	a.Background = func(ctx context.Context, c []string, onLine func(string)) int {
		onLine("Permission denied (publickey).")
		return 255
	}
	if _, err := a.machineTunnel(ctx, "me@vps", "om", 30); err == nil || !strings.Contains(err.Error(), "publickey") {
		t.Errorf("a refused login: %v", err)
	}
	if _, err := a.machineTunnel(ctx, "-oProxyCommand=id", "om", 30); err == nil {
		t.Error("an option as host")
	}
}
