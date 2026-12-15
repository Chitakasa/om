package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/state"
)

// TestForgettingAWorkspaceClearsItsStateButKeepsItsTrust: what om wrote for "fgt" goes; "fgt-x" (a name that starts
// the same) keeps everything; fgt's deploy history and trusted signers stay; networks are never removed by force.
func TestForgettingAWorkspaceClearsItsStateButKeepsItsTrust(t *testing.T) {
	a := sandboxApp(t)
	var calls []string
	fake := func(c []string) state.Result {
		k := strings.Join(c, " ")
		calls = append(calls, k)
		if strings.Contains(k, "network ls") {
			return state.Result{Stdout: "fgt_services-web_net\n"}
		}
		return state.Result{}
	}
	a.Run, a.Egress.Run, a.Eng.Run = fake, fake, fake
	if run := os.Getenv("XDG_RUNTIME_DIR"); !strings.Contains(run, t.Name()) { // the sandbox's, never the real one
		t.Fatalf("decrypted secrets would be wiped in a real folder: %s", run)
	}
	st := a.D.State
	write := func(rel string) string {
		p := filepath.Join(st, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o644)
		return p
	}
	mine := []string{"egress/fgt.rules", "egress/ips/fgt.json", "egress/learn/fgt_web.json", "egress/overrides/fgt-0123456789ab.yml",
		"networks/overrides/fgt-0123456789ab.yml", "lock/overrides/fgt-aaaaaaaaaaaa.yml", "limits/overrides/fgt-bbbbbbbbbbbb.yml",
		"nolog/overrides/fgt-cccccccccccc.yml", "secrets/overrides/fgt-dddddddddddd.yml", "registry/updates/fgt.json"}
	others := []string{"egress/fgt-x.rules", "egress/learn/fgt-x_web.json", "networks/overrides/fgt-x-0123456789ab.yml",
		"lock/overrides/fgt-x-aaaaaaaaaaaa.yml", "registry/updates/fgt-x.json", "generations/fgt/log.jsonl", "generations/fgt/allowed_signers"}
	for _, p := range append(append([]string{}, mine...), others...) {
		write(p)
	}
	removed := a.forgetWorkspace("podman", "fgt", false)
	for _, p := range mine {
		if _, err := os.Stat(filepath.Join(st, p)); !os.IsNotExist(err) {
			t.Errorf("%s was kept", p)
		}
	}
	for _, p := range others {
		if _, err := os.Stat(filepath.Join(st, p)); err != nil {
			t.Errorf("%s was removed", p)
		}
	}
	got := strings.Join(calls, "\n")
	for _, want := range []string{"podman network disconnect fgt_net om_router", "podman network rm fgt_net", "podman network rm fgt_services-web_net"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "network rm -f") || strings.Contains(got, "fgt-x") {
		t.Errorf("a forced removal, or another workspace touched:\n%s", got)
	}
	if len(removed) < len(mine) {
		t.Errorf("reported %d removals: %v", len(removed), removed)
	}
	a.forgetWorkspace("podman", "fgt", true)
	if _, err := os.Stat(filepath.Join(st, "generations", "fgt")); !os.IsNotExist(err) {
		t.Error("dropHistory keeps the history")
	}
	if _, err := os.Stat(filepath.Join(st, "generations", "fgt")); err == nil {
		t.Error("history")
	}
}

// A network a container still uses is never forced away, and the user is told: which containers, and how to finish.
func TestForgettingSaysWhichNetworkHadToStay(t *testing.T) {
	a := sandboxApp(t)
	var out strings.Builder
	a.Out = &out
	fake := func(c []string) state.Result {
		switch k := strings.Join(c, " "); {
		case strings.Contains(k, "network rm"):
			return state.Result{Code: 1, Stderr: "in use"}
		case strings.Contains(k, "network ls"):
			return state.Result{Stdout: "fgt_net\n"}
		case strings.Contains(k, "ps -a --filter network=fgt_net"):
			return state.Result{Stdout: "om_router\nfgt_web\n"}
		}
		return state.Result{}
	}
	a.Run, a.Egress.Run, a.Eng.Run = fake, fake, fake
	a.forgetWorkspace("podman", "fgt", false)
	if got := out.String(); !strings.Contains(got, "podman rm -f fgt_web && podman network rm fgt_net") || strings.Contains(got, "om_router") {
		t.Errorf("output:\n%s", got)
	}
}
