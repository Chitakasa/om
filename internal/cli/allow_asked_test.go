package cli

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/policy"
	"github.com/Chitakasa/om/internal/state"
)

func askedFile(t *testing.T) (string, map[string]any, []policy.Ask) {
	t.Helper()
	f := filepath.Join(t.TempDir(), "compose.yml")
	os.WriteFile(f, []byte("services:\n  app:\n    image: i\n    labels:\n      - \"dashboard.name=App\"\n"), 0o644)
	cfg := map[string]any{"services": map[string]any{"app": map[string]any{"image": "i", "labels": map[string]any{"dashboard.name": "App"}}}}
	return f, cfg, []policy.Ask{{Service: "app", Rule: "mounts", Msg: "app: volume /home/u/.ssh — engine socket or sensitive host path"}, {Service: "app", Rule: "devices", Msg: "app: devices: passes host devices into the container"}}
}

func TestADangerousRuleNeedsAYesAndTheYesIsWrittenToTheFile(t *testing.T) {
	a, _, _, _ := bootStartApp(t)
	var out bytes.Buffer
	a.Out, a.Err = &out, &out
	a.Interactive = true
	a.In = bufio.NewReader(strings.NewReader("y\n"))
	f, cfg, asks := askedFile(t)
	if !a.allowAsked("ws", f, cfg, policy.Verdict{Ask: asks, Found: map[string][]policy.Found{"app": {{Rule: "mounts", Msg: asks[0].Msg}, {Rule: "devices", Msg: asks[1].Msg}}}}) {
		t.Fatalf("a yes must allow it:\n%s", out.String())
	}
	b, _ := os.ReadFile(f)
	if !strings.Contains(string(b), `om.policy.allow=mounts,devices`) || !strings.Contains(string(b), `om.policy.seen=`) || !strings.Contains(out.String(), "sensitive host path") {
		t.Fatalf("file:\n%s\nout:\n%s", b, out.String())
	}
}

func TestWithoutATerminalOrWithANoTheAnswerIsNo(t *testing.T) {
	for _, in := range []string{"", "n\n", "\n"} {
		a, _, _, _ := bootStartApp(t)
		var out bytes.Buffer
		a.Out, a.Err = &out, &out
		a.Interactive = in != ""
		a.In = bufio.NewReader(strings.NewReader(in))
		f, cfg, asks := askedFile(t)
		if a.allowAsked("ws", f, cfg, policy.Verdict{Ask: asks, Found: map[string][]policy.Found{"app": {{Rule: "mounts", Msg: asks[0].Msg}, {Rule: "devices", Msg: asks[1].Msg}}}}) {
			t.Fatalf("%q must not allow it", in)
		}
		if b, _ := os.ReadFile(f); strings.Contains(string(b), policy.AllowLabel) {
			t.Fatalf("%q wrote the label:\n%s", in, b)
		}
	}
}

func TestAnImportedFileCannotAllowItselfExceptions(t *testing.T) {
	text := "services:\n  app:\n    image: i\n    expose:\n      - \"80\"\n    labels:\n      - \"dashboard.name=App\"\n      - \"om.policy.allow=mounts,egress\"\n      - \"om.policy.seen=abc123abc123\"\n"
	p := &project{dir: t.TempDir(), files: []string{"compose.yml"}, orig: map[string]string{"compose.yml": text}}
	texts, changes, _, err := p.apply(nil, "app", "ws", "app", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := texts["compose.yml"]
	if strings.Contains(got, "om.policy") || !strings.Contains(got, "dashboard.name=App") {
		t.Fatalf("the waiver must go and the rest stay:\n%s", got)
	}
	if !strings.Contains(strings.Join(changes, "\n"), "removed om.policy.allow") {
		t.Fatalf("the user must be told: %v", changes)
	}
	if !strings.Contains(strings.Join(changes, "\n"), "already-approved workspace service") {
		t.Fatalf("when om.policy.seen is present, message should reconcile om check vs om start: %v", changes)
	}
}

func TestTheImportProofAcceptsTheRemovedWaiver(t *testing.T) {
	svc := func(labels ...any) map[string]any {
		return map[string]any{"image": "i", "container_name": "ws_app", "expose": []any{"80"}, "networks": map[string]any{"default": nil}, "labels": labels}
	}
	before := map[string]any{"services": map[string]any{"app": svc("om.policy.allow=mounts", "om.policy.seen=x", "dashboard.name=App")}}
	after := map[string]any{"services": map[string]any{"app": svc("dashboard.name=App")}, "networks": map[string]any{"default": map[string]any{"external": true}}}
	for _, bad := range verifyImport(before, after, nil, "app", "ws", "app") {
		if strings.Contains(bad, "om.policy") {
			t.Errorf("the removed waiver must not count as a loss: %s", bad)
		}
	}
}

func TestAServiceGetsStrongPasswordsWithoutBeingAsked(t *testing.T) {
	a, _, _, _ := bootStartApp(t)
	var out bytes.Buffer
	a.Out, a.Err = &out, &out
	a.Interactive = true
	a.In = bufio.NewReader(strings.NewReader("")) // nothing is read: no question is asked
	a.Age.Run = func([]string) state.Result { return state.Result{} }
	var encrypted [][]byte
	a.Age.Exec = func(cmd []string, stdin []byte) (int, []byte, string) {
		if strings.Contains(strings.Join(cmd, " "), "age-keygen") {
			return 0, []byte("# public key: age1abc\nAGE-SECRET-KEY-1\n"), ""
		}
		encrypted = append(encrypted, stdin)
		return 0, []byte("ENCRYPTED"), ""
	}
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, ".om"), 0o755)
	dir := filepath.Join(root, "services", "app")
	os.MkdirAll(filepath.Join(dir, "secrets", "db_password"), 0o755) // the empty folder compose leaves for a missing file
	if !a.makePasswords(root, "podman", dir, []string{"db_password", "admin_password"}) {
		t.Fatalf("not made:\n%s", out.String())
	}
	if len(encrypted) != 2 || len(encrypted[0]) != 32 || string(encrypted[0]) == string(encrypted[1]) {
		t.Fatalf("two different 32-character passwords were expected, got %d", len(encrypted))
	}
	for _, n := range []string{"db_password", "admin_password"} {
		if st, err := os.Stat(filepath.Join(dir, "secrets", n+".age")); err != nil || !st.Mode().IsRegular() {
			t.Errorf("%s was not stored: %v", n, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "secrets", "db_password")); err == nil {
		t.Error("the empty folder compose made must go")
	}
	if !strings.Contains(out.String(), "om secrets show app/<name>") || !strings.Contains(out.String(), string(encrypted[0])) {
		t.Errorf("the passwords are shown once on a terminal:\n%s", out.String())
	}
}

func TestSecretsShowPrintsAStoredSecretThroughTheCommand(t *testing.T) {
	a, _, _, _ := bootStartApp(t)
	var out bytes.Buffer
	a.Out, a.Err = &out, &out
	a.Interactive = true
	a.Age.Run = func([]string) state.Result { return state.Result{} }
	a.Age.Exec = func(cmd []string, stdin []byte) (int, []byte, string) {
		return 0, []byte("s3cretvalue\n"), ""
	}
	os.MkdirAll(filepath.Dir(a.Age.KeyFile()), 0o755)
	os.WriteFile(a.Age.KeyFile(), []byte("AGE-SECRET-KEY-1\n"), 0o600)
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, ".om"), 0o755)
	os.WriteFile(filepath.Join(root, ".om", "config.json"), []byte(`{"workspace_id":"ws"}`), 0o644)
	dir := filepath.Join(root, "services", "app")
	os.MkdirAll(filepath.Join(dir, "secrets"), 0o755)
	os.WriteFile(filepath.Join(dir, "compose.yml"), []byte("services:\n  app:\n    image: i\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "secrets", "db_password.age"), []byte("x"), 0o644)
	if err := a.cmdSecrets(root, Namespace{"action": "show", "file": "app/db_password"}); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out.String()) != "s3cretvalue" {
		t.Fatalf("got %q", out.String())
	}
	out.Reset()
	if err := a.cmdSecrets(root, Namespace{"action": "show", "file": "app/missing"}); err == nil || strings.Contains(out.String()+err.Error(), "No such file") {
		t.Fatalf("a missing secret must say so, not look for an old file: %v %q", err, out.String())
	}
}

func TestDoctorSaysSoWhenAGateIsLowered(t *testing.T) {
	a, _, _, _ := bootStartApp(t)
	if r := a.docGenerations(""); strings.Contains(r.msg, "=warn") {
		t.Fatalf("a default install must not say a gate is lowered: %q", r.msg)
	}
	os.MkdirAll(filepath.Dir(a.D.UserEnv), 0o755)
	os.WriteFile(a.D.UserEnv, []byte("OM_POLICY=warn\nOM_SIGNED=warn\n"), 0o644)
	r := a.docGenerations("")
	if r.status != docWarn || !strings.Contains(r.msg, "OM_POLICY=warn") || !strings.Contains(r.msg, "OM_SIGNED=warn") {
		t.Fatalf("a lowered gate must be a warning that names it: %+v", r)
	}
}

// Invariant 2: om touches only what it was asked to touch. Stopping one folder runs `down` for that folder's file and
// nothing else: no other folder, and not the core.
func TestStoppingOneFolderTouchesOnlyThatFolder(t *testing.T) {
	a, started, _, _ := bootStartApp(t)
	var out bytes.Buffer
	a.Out, a.Err = &out, &out
	var calls [][]string
	var dirs []string
	a.RunIn = func(c []string, dir string, env []string) state.Result {
		calls = append(calls, c)
		dirs = append(dirs, dir)
		return state.Result{}
	}
	root, _ := a.Reg.Read()["ws"]["path"].(string)
	if err := a.cmdStop(root, Namespace{"target": "plain"}, false); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 || !strings.Contains(strings.Join(calls[1], " "), " ps ") { // the down, then a look that it worked
		t.Fatalf("one folder, one down and one look; got %d calls: %v", len(calls), calls)
	}
	joined := strings.Join(calls[0], " ")
	if !strings.Contains(joined, filepath.Join("services", "plain")) || !strings.HasSuffix(joined, "down") {
		t.Fatalf("not a down of the plain folder: %s", joined)
	}
	for _, other := range []string{"early", "late", "never", "while", "om_caddy", "om_router"} {
		if strings.Contains(joined, other) || strings.Contains(dirs[0], other) {
			t.Fatalf("stopping plain touched %s: %s in %s", other, joined, dirs[0])
		}
	}
	if len(*started) != 0 {
		t.Fatalf("nothing else may be started: %v", *started)
	}
}

func TestPasswordsWithNoTerminalNeedAPersonsFlagAndNoExistingData(t *testing.T) {
	a, _, _, _ := bootStartApp(t)
	var out bytes.Buffer
	a.Out, a.Err = &out, &out
	a.Interactive = false
	a.Age.Run = func([]string) state.Result { return state.Result{} }
	a.Age.Exec = func(cmd []string, stdin []byte) (int, []byte, string) {
		if strings.Contains(strings.Join(cmd, " "), "age-keygen") {
			return 0, []byte("# public key: age1abc\nAGE-SECRET-KEY-1\n"), ""
		}
		return 0, []byte("ENCRYPTED"), ""
	}
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, ".om"), 0o755)
	dir := filepath.Join(root, "services", "app")
	os.MkdirAll(dir, 0o755)
	if a.makePasswords(root, "podman", dir, []string{"db_password"}) {
		t.Fatal("a scheduled start with no terminal must never make a password")
	}
	a.makeSecrets = true
	if !a.makePasswords(root, "podman", dir, []string{"db_password"}) {
		t.Fatalf("a person's --make-secrets makes it:\n%s", out.String())
	}

	// Data the service already keeps: a named volume the engine has, a writable folder with files in it.
	data := filepath.Join(root, "data")
	os.MkdirAll(data, 0o755)
	os.WriteFile(filepath.Join(data, "PG_VERSION"), []byte("16"), 0o644)
	empty := filepath.Join(root, "empty")
	os.MkdirAll(empty, 0o755)
	a.Run = func(c []string) state.Result {
		if strings.Join(c, " ") == "podman volume inspect ws_db" {
			return state.Result{}
		}
		return state.Result{Code: 1}
	}
	cfg := map[string]any{
		"volumes": map[string]any{"db": map[string]any{"name": "ws_db"}, "other": map[string]any{"name": "ws_other"}},
		"services": map[string]any{"app": map[string]any{"volumes": []any{
			map[string]any{"type": "bind", "source": data},
			map[string]any{"type": "bind", "source": empty},
			map[string]any{"type": "bind", "source": data, "read_only": true},
		}}},
	}
	got := a.existingData("podman", cfg)
	if strings.Join(got, ",") != "db,data" {
		t.Fatalf("data found: %v", got)
	}
	if got := a.existingData("podman", map[string]any{}); len(got) != 0 {
		t.Fatalf("no data, none found: %v", got)
	}
}

// A second core (OM_CORE_PREFIX) must never reach the first: a bad prefix is refused, not replaced by "om", and the
// commands that change the whole machine are not available while it is set.
func TestASecondCoreNeverReachesTheFirst(t *testing.T) {
	oldP, oldE := state.CorePrefix, state.CorePrefixError
	defer func() { state.CorePrefix, state.CorePrefixError = oldP, oldE }()
	a, _, _, _ := bootStartApp(t)
	var out bytes.Buffer
	a.Out, a.Err = &out, &out

	state.CorePrefix, state.CorePrefixError = "om", "OM_CORE_PREFIX must be 1 to 12 lowercase letters or digits, starting with a letter"
	if err := a.Dispatch(Namespace{"command": "status"}); err == nil || !strings.Contains(err.Error(), "OM_CORE_PREFIX") {
		t.Fatalf("a bad prefix must stop everything: %v", err)
	}
	state.CorePrefix, state.CorePrefixError = "omt", ""
	for _, c := range []string{"firewall", "boot", "autosync", "schedule", "setup", "upgrade", "uninstall"} {
		if err := a.Dispatch(Namespace{"command": c}); err == nil || !strings.Contains(err.Error(), "changes this machine") {
			t.Errorf("%s must be refused for a second core: %v", c, err)
		}
	}
}

// Invariant 1: om never says it stopped what it could not stop.
func TestStopSaysSoWhenAFolderWillNotStop(t *testing.T) {
	a, _, _, _ := bootStartApp(t)
	var out bytes.Buffer
	a.Out, a.Err = &out, &out
	a.RunIn = func(c []string, dir string, env []string) state.Result {
		if strings.HasSuffix(strings.Join(c, " "), "down") && strings.HasSuffix(dir, "plain") {
			return state.Result{Code: 125, Stderr: "Error: cannot remove container"}
		}
		return state.Result{}
	}
	root, _ := a.Reg.Read()["ws"]["path"].(string)
	err := a.cmdStop(root, Namespace{"target": nil}, false)
	if err == nil {
		t.Fatalf("a stop that failed must not succeed:\n%s", out.String())
	}
	if strings.Contains(out.String(), "User workloads stopped") || !strings.Contains(out.String(), "plain was not stopped: Error: cannot remove container") {
		t.Fatalf("it must name the folder and the cause:\n%s", out.String())
	}
}

// The proof for `om secrets` (docs/adr/0011-the-proof.md): at each call of the tools image, failing or answering
// nothing, om says so and exits nonzero, and exits 0 only with an encrypted file in place. No half-written secret.
func TestSecretsFailAtEveryCallOutLoud(t *testing.T) {
	hits := 0
	defer func() {
		if hits < 4 {
			t.Errorf("only %d fault points were reached: the test does not reach the tools image", hits)
		}
	}()
	for _, silent := range []bool{false, true} {
		for k := 1; k <= 8; k++ {
			a, _, _, _ := bootStartApp(t)
			var out bytes.Buffer
			a.Out, a.Err = &out, &out
			n := 0
			hit := func() bool { n++; return n == k }
			a.Age.Run = func([]string) state.Result {
				if hit() {
					return state.Result{Code: 1, Stderr: "injected failure"}
				}
				return state.Result{}
			}
			a.Age.Exec = func(cmd []string, stdin []byte) (int, []byte, string) {
				if hit() {
					if silent {
						return 0, nil, ""
					}
					return 1, nil, "injected failure"
				}
				for _, c := range cmd {
					if c == "age-keygen" {
						return 0, []byte("# public key: age1abc\nAGE-SECRET-KEY-1\n"), ""
					}
				}
				return 0, []byte("ENCRYPTED"), ""
			}
			root := t.TempDir()
			os.MkdirAll(filepath.Join(root, ".om"), 0o755)
			os.WriteFile(filepath.Join(root, ".om", "config.json"), []byte(`{"workspace_id":"ws"}`), 0o644)
			dir := filepath.Join(root, "services", "app")
			os.MkdirAll(dir, 0o755)
			os.WriteFile(filepath.Join(dir, "compose.yml"), []byte("services:\n  app:\n    image: i\n"), 0o644)
			a.In = bufio.NewReader(strings.NewReader("a-value\n"))
			os.WriteFile(filepath.Join(root, "recipients.txt"), nil, 0o644)
			err := a.cmdSecrets(root, Namespace{"action": "set", "file": "app/db_password"})
			enc := filepath.Join(dir, "secrets", "db_password.age")
			b, statErr := os.ReadFile(enc)
			switch {
			case n < k: // no k-th call existed: nothing was broken
			case func() bool { hits++; return false }():
			case err == nil && (statErr != nil || len(b) == 0):
				t.Errorf("silent=%v call %d: om exited 0 and no encrypted secret is there:\n%s", silent, k, out.String())
			case err != nil && statErr == nil:
				t.Errorf("silent=%v call %d: om failed (%v) and left a secret file behind", silent, k, err)
			case err != nil && strings.TrimSpace(err.Error()+out.String()) == "":
				t.Errorf("silent=%v call %d: om failed and said nothing", silent, k)
			}
		}
	}
}
