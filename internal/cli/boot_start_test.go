package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/registry"
	"github.com/Chitakasa/om/internal/state"
)

// bootStartApp is a registered workspace with a boot, a login, a session, a manual, a plain and a disabled folder. The engine's
// `compose config` is a fake that answers with the file's own label; the user is logged in unless *state says not.
func bootStartApp(t *testing.T) (a *App, started *[]string, code *int, state_ *string) {
	t.Helper()
	a = sandboxApp(t)
	a.GOOS = "linux"
	root := t.TempDir()
	write := func(rel, text string) {
		p := filepath.Join(root, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".om/config.json", `{"workspace_id":"ws"}`)
	for folder, when := range map[string]string{"early": "boot", "late": "login", "never": "manual", "off": "boot", "while": "session"} {
		write("services/"+folder+"/compose.yml", "services:\n  "+folder+":\n    labels:\n      - om.boot="+when+"\n")
	}
	write("services/plain/compose.yml", "services:\n  plain:\n    image: x\n")
	write("services/off/.omignore", "disabled\n")
	if err := a.Reg.Update(func(w registry.Workspaces) error { w["ws"] = map[string]any{"path": root}; return nil }); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(a.marker(bootPhase)), 0o700) // the session's runtime folder
	a.RunIn = func(c []string, dir string, env []string) state.Result {
		for i, arg := range c {
			if arg == "-f" {
				b, _ := os.ReadFile(c[i+1])
				_, when, _ := strings.Cut(strings.TrimSpace(string(b)), "om.boot=")
				return state.Result{Stdout: `{"services":{"s":{"labels":{"om.boot":"` + when + `"}}}}`}
			}
		}
		return state.Result{}
	}
	state_, code, started = new(string), new(int), &[]string{}
	*state_ = "active"
	a.Sched.User = func() string { return "me" }
	a.Sched.Run = func([]string) state.Result { return state.Result{Stdout: "State=" + *state_ + "\n"} }
	a.Passthrough = func(c []string, dir string, env []string) int {
		*started = append(*started, strings.Join(c[1:], " "))
		return *code
	}
	return a, started, code, state_
}

func TestAtLoginWaitsForTheFirstLoginOnly(t *testing.T) {
	a, _, _, state_ := bootStartApp(t)
	if err := os.WriteFile(a.bootFile(), []byte(`{"at":"login"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var starts int
	a.Sched.Run = func(c []string) state.Result {
		if strings.Join(c, " ") == "systemctl --user start podman-restart.service" {
			starts++
		}
		return state.Result{Stdout: "State=" + *state_ + "\n"}
	}
	*state_ = "lingering"
	if waiting, _ := a.beforeFirstLogin("podman"); !waiting || starts != 0 {
		t.Fatalf("before login: waiting=%v starts=%d", waiting, starts)
	}
	*state_ = "active"
	if waiting, _ := a.beforeFirstLogin("podman"); waiting || starts != 1 {
		t.Fatalf("at login: waiting=%v starts=%d", waiting, starts)
	}
	*state_ = "lingering" // logged out: nothing waits or starts again until the next boot
	if waiting, _ := a.beforeFirstLogin("podman"); waiting || starts != 1 {
		t.Fatalf("after logout: waiting=%v starts=%d", waiting, starts)
	}
}

func TestBootStartsEachServiceAtItsTime(t *testing.T) {
	a, started, _, session := bootStartApp(t)
	*session = "lingering" // booted, nobody logged in
	msg := a.startBootServices("podman")
	if got := strings.Join(*started, ";"); got != "start early" || !strings.Contains(msg, "started ws/early (om.boot, at boot)") {
		t.Fatalf("at boot: %q %q", got, msg)
	}
	*started, *session = nil, "active"
	a.startBootServices("podman")
	if got := strings.Join(*started, ";"); got != "start late;start while" {
		t.Fatalf("at login: %q", got)
	}
	// what the real `om start while` does on its way
	a.startProject("podman", "ws", nil, t.TempDir(), map[string]any{"services": map[string]any{"w": map[string]any{"labels": map[string]any{"om.boot": "session"}}}}, false, nil, nil, "", "")
	// 2 minutes later: what the user stopped meanwhile stays stopped
	*started = nil
	if a.startBootServices("podman") != "" || len(*started) != 0 {
		t.Errorf("started again: %v", *started)
	}
	// log out: only the session service stops, once
	*session = "lingering"
	msg = a.startBootServices("podman")
	a.startBootServices("podman")
	if got := strings.Join(*started, ";"); got != "stop while" || !strings.Contains(msg, "stopped ws/while (om.boot=session, logged out)") {
		t.Errorf("at logout: %q %q", got, msg)
	}
	// and in again
	*started, *session = nil, "online"
	a.startBootServices("podman")
	if got := strings.Join(*started, ";"); got != "start late;start while" {
		t.Errorf("second login: %q", got)
	}
}

func TestBootStartTriesThreeTimes(t *testing.T) {
	a, started, code, session := bootStartApp(t)
	*code, *session = 1, "lingering"
	if m := a.startBootServices("podman"); m != "" {
		t.Errorf("first failure already reported: %q", m)
	}
	a.startBootServices("podman")
	if m := a.startBootServices("podman"); !strings.Contains(m, "could not start ws/early") {
		t.Errorf("third failure: %q", m)
	}
	a.startBootServices("podman")
	if len(*started) != bootTries {
		t.Errorf("tried %d times", len(*started))
	}
}

func TestBootEnableStartsNothingNowAndNeedsASession(t *testing.T) {
	a, started, _, _ := bootStartApp(t)
	a.markStarted(bootPhase, loginPhase) // what om boot enable does
	a.startBootServices("podman")
	if len(*started) != 0 {
		t.Errorf("enabling started services at once: %v", *started)
	}
	os.RemoveAll(filepath.Dir(a.marker(bootPhase))) // nowhere to remember
	a.startBootServices("podman")
	if len(*started) != 0 {
		t.Errorf("started without remembering it: %v", *started)
	}
	a.Getenv = func(string) string { return "" } // no per-session folder (not Linux)
	if a.startBootServices("podman") != "" || len(*started) != 0 {
		t.Errorf("without a session folder: %v", *started)
	}
}

func TestBootStartRetriesAFileTheEngineCannotRead(t *testing.T) {
	a, started, _, session := bootStartApp(t)
	*session = "lingering"
	a.RunIn = func([]string, string, []string) state.Result { return state.Result{Code: 1, Stderr: "not ready"} }
	a.startBootServices("podman")
	a.startBootServices("podman")
	if m := a.startBootServices("podman"); !strings.Contains(m, "could not start") || len(*started) != 0 {
		t.Errorf("%q %v", m, *started)
	}
}

func TestLoginAndManualServicesAreNotStartedAtBootByPodman(t *testing.T) {
	a := sandboxApp(t)
	svc := func(when string) any { return map[string]any{"labels": map[string]any{"om.boot": when}} }
	cfg := map[string]any{"services": map[string]any{"a": svc("login"), "b": svc("Manual"), "c": svc("boot"), "d": svc("always"), "e": map[string]any{}, "f": svc("session")}}
	path, problems, err := a.restartOverride("ws", "/p", cfg)
	b, _ := os.ReadFile(path)
	if err != nil || strings.Count(string(b), `restart: "on-failure"`) != 3 || !strings.Contains(string(b), `"a":`) || !strings.Contains(string(b), `"b":`) {
		t.Errorf("%v\n%s", err, b)
	}
	if len(problems) != 1 || !strings.Contains(problems[0], "d: om.boot=always") {
		t.Errorf("problems %v", problems)
	}
	// the label removed: so is the override
	if p, _, _ := a.restartOverride("ws", "/p", map[string]any{}); p != "" {
		t.Error("path for nothing")
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("stale override left")
	}
}

func TestAServiceWithASecretThatHasNoValueIsNotStarted(t *testing.T) {
	a, started, _, _ := bootStartApp(t)
	dir := filepath.Join(t.TempDir(), "miniflux")
	os.MkdirAll(dir, 0o755)
	cfg := map[string]any{
		"services": map[string]any{"db": map[string]any{"secrets": []any{"db_password"}}},
		"secrets":  map[string]any{"db_password": map[string]any{"file": filepath.Join(dir, "secrets", "db_password")}},
	}
	var out bytes.Buffer
	a.Out = &out
	if a.startProject("podman", "ws", nil, dir, cfg, false, nil, nil, "", "") {
		t.Fatal("started with no value for its secret")
	}
	if len(*started) != 0 || !strings.Contains(out.String(), "om secrets set miniflux/db_password") || !strings.Contains(out.String(), "needs passwords or keys") {
		t.Fatalf("%v\n%s", *started, out.String())
	}
}

func TestBeforeFirstLoginRestoresMissingSecretsAndCapsRetries(t *testing.T) {
	a, _, _, state_ := bootStartApp(t)
	if err := os.WriteFile(a.bootFile(), []byte(`{"at":"login"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	*state_ = "active"
	// Set up an override file referencing a missing tmpfs secret.
	ovDir := filepath.Join(a.D.State, "secrets", "overrides")
	os.MkdirAll(ovDir, 0o755)
	missing := filepath.Join(t.TempDir(), "om-secrets", "ws", "deadbeef", "key")
	if err := os.WriteFile(filepath.Join(ovDir, "ws-000000000000.yml"), []byte("secrets:\n  \"key\":\n    file: \""+filepath.ToSlash(missing)+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	starts := 0
	a.Sched.Run = func(c []string) state.Result {
		if strings.Join(c, " ") == "systemctl --user start podman-restart.service" {
			starts++
			return state.Result{Code: 1, Stderr: "open /run/user/1001/om-secrets/ws/key: no such file or directory"}
		}
		return state.Result{Stdout: "State=" + *state_ + "\n"}
	}
	var lastMsg string
	for i := 0; i < 4; i++ {
		_, msg := a.beforeFirstLogin("podman")
		if msg != "" {
			lastMsg = msg
		}
	}
	if starts != bootTries {
		t.Fatalf("expected podman-restart retries capped at %d, got %d", bootTries, starts)
	}
	if !strings.Contains(lastMsg, "om-secrets") {
		t.Fatalf("expected clear om-secrets error, got %q", lastMsg)
	}
	// Once marked done, subsequent heal runs do not re-trigger podman-restart.service.
	if w, msg := a.beforeFirstLogin("podman"); w || msg != "" || starts != bootTries {
		t.Fatalf("expected no further retries after cap: w=%v msg=%q starts=%d", w, msg, starts)
	}
}

func TestBeforeFirstLoginReDecryptsMissingSecretBeforePodmanRestart(t *testing.T) {
	a, _, _, state_ := bootStartApp(t)
	if err := os.WriteFile(a.bootFile(), []byte(`{"at":"login"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	*state_ = "active"
	reg := a.Reg.Read()
	root := reg["ws"]["path"].(string)
	projDir := filepath.Join(root, "services", "vpn")
	secFile := filepath.Join(projDir, "secrets", "wg_key")
	os.MkdirAll(filepath.Dir(secFile), 0o755)
	os.WriteFile(filepath.Join(projDir, "compose.yml"), []byte("services:\n  vpn:\n    image: x\nsecrets:\n  wg_key:\n    file: ./secrets/wg_key\n"), 0o644)
	os.WriteFile(secFile+".age", []byte("ciphertext"), 0o644)
	os.MkdirAll(filepath.Dir(a.Age.KeyFile()), 0o700)
	os.WriteFile(a.Age.KeyFile(), []byte("AGE-SECRET-KEY-TEST\n"), 0o600)

	sum := sha256.Sum256([]byte(projDir))
	hash12 := hex.EncodeToString(sum[:])[:12]
	ovDir := filepath.Join(a.D.State, "secrets", "overrides")
	os.MkdirAll(ovDir, 0o755)
	runtimeDir, err := a.Age.RuntimeDir("ws", projDir)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(runtimeDir, "wg_key")
	os.Remove(target) // simulate cleared tmpfs after reboot/logout
	if err := os.WriteFile(filepath.Join(ovDir, "ws-"+hash12+".yml"), []byte("secrets:\n  \"wg_key\":\n    file: \""+filepath.ToSlash(target)+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a.RunIn = func(c []string, dir string, env []string) state.Result {
		return state.Result{Stdout: `{"services":{"vpn":{"image":"x"}},"secrets":{"wg_key":{"file":"` + filepath.ToSlash(secFile) + `"}}}`}
	}
	a.Age.Exec = func(cmd []string, stdin []byte) (int, []byte, string) {
		return 0, []byte("decrypted-wg-key"), ""
	}
	secretPresentAtRestart := false
	starts := 0
	a.Sched.Run = func(c []string) state.Result {
		if strings.Join(c, " ") == "systemctl --user start podman-restart.service" {
			starts++
			b, err := os.ReadFile(target)
			secretPresentAtRestart = err == nil && string(b) == "decrypted-wg-key"
			return state.Result{}
		}
		return state.Result{Stdout: "State=" + *state_ + "\n"}
	}

	if waiting, msg := a.beforeFirstLogin("podman"); waiting || msg != "" {
		t.Fatalf("unexpected result: waiting=%v msg=%q", waiting, msg)
	}
	if !secretPresentAtRestart || starts != 1 {
		t.Fatalf("secretPresentAtRestart=%v starts=%d", secretPresentAtRestart, starts)
	}
	// Second run must not re-invoke podman-restart.service.
	if waiting, msg := a.beforeFirstLogin("podman"); waiting || msg != "" || starts != 1 {
		t.Fatalf("second run: waiting=%v msg=%q starts=%d", waiting, msg, starts)
	}
}
