package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/state"
	"github.com/Chitakasa/om/internal/workspace"
)

// renameSandbox is a stopped workspace "old" with one volume of its own and one external one, on a fake engine.
func renameSandbox(t *testing.T, copyFails bool) (*App, string, *[]string) {
	a := sandboxApp(t)
	root := t.TempDir()
	write := func(p, s string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, ".om", "config.json"), `{"workspace_id": "old", "tracked_branch": "main"}`)
	write(filepath.Join(root, "services", "db", "compose.yml"), "services:\n  db:\n    image: x\n    labels:\n      - om.link=old/web\n")
	calls := &[]string{}
	fake := func(c []string) state.Result {
		k := strings.Join(c, " ")
		*calls = append(*calls, k)
		switch {
		case strings.Contains(k, "volume inspect"):
			if strings.HasSuffix(k, " old_data") {
				return state.Result{}
			}
			return state.Result{Code: 1}
		case copyFails && strings.Contains(k, "old_data:/from:ro"):
			return state.Result{Code: 1, Stderr: "disk full"}
		}
		return state.Result{}
	}
	a.Run, a.Egress.Run, a.Eng.Run = fake, fake, fake
	a.RunIn = func(c []string, _ string, env []string) state.Result {
		if !strings.Contains(strings.Join(c, " "), " config") {
			return fake(c)
		}
		ws := ""
		for _, kv := range env {
			if v, ok := strings.CutPrefix(kv, "COMPOSE_PROJECT_NAME="); ok {
				ws = v
			}
		}
		b, _ := json.Marshal(map[string]any{"services": map[string]any{"db": map[string]any{"image": "x"}},
			"volumes": map[string]any{"data": map[string]any{"name": ws + "_data"}, "shared": map[string]any{"name": "shared", "external": true}}})
		return state.Result{Stdout: string(b)}
	}
	a.Syncer.Run = a.RunIn
	if err := workspace.Register(a.Reg, root, "old"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Reg.AssignSlots("old", []string{"db"}); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(a.D.State, "generations", "old", "allowed_signers"), "k")
	return a, root, calls
}

func TestRenameTakesDataPortsAndHistoryAlong(t *testing.T) {
	a, root, calls := renameSandbox(t, false)
	slot := a.Reg.ServiceSlots()["old/db"]
	var out strings.Builder
	a.Out = &out
	if err := a.cmdRename(root, Namespace{"new_id": "fresh", "yes": true}); err != nil {
		t.Fatal(err, out.String())
	}
	if id, _ := workspace.WorkspaceID(root); id != "fresh" {
		t.Errorf("id is %s", id)
	}
	if got, ok := a.Reg.ServiceSlots()["fresh/db"]; !ok || got != slot {
		t.Errorf("slots: %v", a.Reg.ServiceSlots())
	}
	reg := a.Reg.Read()
	if _, ok := reg["old"]; ok || reg["fresh"] == nil {
		t.Errorf("registry: %v", reg)
	}
	if _, err := os.Stat(filepath.Join(a.D.State, "generations", "fresh", "allowed_signers")); err != nil {
		t.Error("the trusted signers did not move")
	}
	got := strings.Join(*calls, "\n")
	for _, want := range []string{"com.docker.compose.project=fresh --label com.docker.compose.volume=data fresh_data", "old_data:/from:ro -v fresh_data:/to"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "volume rm") || strings.Contains(got, "shared:") {
		t.Errorf("removed a volume, or touched an external one:\n%s", got)
	}
	if !strings.Contains(out.String(), "still names old") || !strings.Contains(out.String(), "volume rm old_data") {
		t.Errorf("output:\n%s", out.String())
	}
}

func TestRenameUndoesAFailedCopy(t *testing.T) {
	a, root, calls := renameSandbox(t, true)
	if err := a.cmdRename(root, Namespace{"new_id": "fresh", "yes": true}); err == nil {
		t.Fatal("no error")
	}
	if id, _ := workspace.WorkspaceID(root); id != "old" {
		t.Errorf("id is %s", id)
	}
	if _, ok := a.Reg.ServiceSlots()["old/db"]; !ok {
		t.Error("the slot moved")
	}
	if got := strings.Join(*calls, "\n"); !strings.Contains(got, "volume rm fresh_data") || strings.Contains(got, "volume rm old_data") {
		t.Errorf("calls:\n%s", got)
	}
}

func TestRenameRefuses(t *testing.T) {
	a, root, calls := renameSandbox(t, false)
	for _, id := range []string{"old", "Bad_Name", "core"} {
		if err := a.cmdRename(root, Namespace{"new_id": id, "yes": true}); err == nil {
			t.Errorf("%s accepted", id)
		}
	}
	if err := a.cmdRename(root, Namespace{"new_id": "fresh"}); err == nil {
		t.Error("renamed without a terminal or --yes")
	}
	if got := strings.Join(*calls, "\n"); strings.Contains(got, "volume create") {
		t.Errorf("created a volume:\n%s", got)
	}
}
