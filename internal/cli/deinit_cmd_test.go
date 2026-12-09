package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/state"
)

func TestDeinitForgetsTheWorkspaceAndKeepsTheRest(t *testing.T) {
	a, root, calls := renameSandbox(t, false)
	var out strings.Builder
	a.Out = &out
	if err := a.cmdDeinit(root, Namespace{"yes": true}); err != nil {
		t.Fatal(err, out.String())
	}
	if _, err := os.Stat(filepath.Join(root, ".om")); !os.IsNotExist(err) {
		t.Error(".om is still there")
	}
	if _, err := os.Stat(filepath.Join(root, "services", "db", "compose.yml")); err != nil {
		t.Error("a service was touched")
	}
	if _, ok := a.Reg.Read()["old"]; ok {
		t.Error("still registered")
	}
	if _, ok := a.Reg.ServiceSlots()["old/db"]; ok {
		t.Error("port slot kept")
	}
	if _, err := os.Stat(filepath.Join(a.D.State, "generations", "old", "allowed_signers")); err != nil {
		t.Error("the trusted signers were removed without --history")
	}
	moved, _ := filepath.Glob(filepath.Join(a.D.State, "trash", "old-*", ".om", "config.json"))
	if len(moved) != 1 {
		t.Errorf("config.json not in the trash: %v", moved)
	}
	if got := strings.Join(*calls, "\n"); strings.Contains(got, "volume rm") {
		t.Errorf("removed a volume without --volumes:\n%s", got)
	}
	if !strings.Contains(out.String(), "volume rm old_data") || strings.Contains(out.String(), "shared") {
		t.Errorf("the kept volumes are not named:\n%s", out.String())
	}
}

func TestDeinitHistoryAndVolumes(t *testing.T) {
	a, root, calls := renameSandbox(t, false)
	if err := a.cmdDeinit(root, Namespace{"yes": true, "history": true, "volumes": true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(a.D.State, "generations", "old")); !os.IsNotExist(err) {
		t.Error("history kept with --history")
	}
	got := strings.Join(*calls, "\n")
	if !strings.Contains(got, "volume rm old_data") || strings.Contains(got, "volume rm shared") {
		t.Errorf("calls:\n%s", got)
	}
}

func TestDeinitAsksFirst(t *testing.T) {
	a, root, _ := renameSandbox(t, false)
	if err := a.cmdDeinit(root, Namespace{}); err == nil {
		t.Error("deinit without a terminal or --yes")
	}
	if _, err := os.Stat(filepath.Join(root, ".om", "config.json")); err != nil {
		t.Error(".om removed without asking")
	}
}

func TestUndeinitBringsTheWorkspaceBack(t *testing.T) {
	a, root, _ := renameSandbox(t, false)
	if err := a.cmdDeinit(root, Namespace{"yes": true}); err != nil {
		t.Fatal(err)
	}
	if es := a.deinitEntries(); len(es) != 1 || es[0].Path != root || len(es[0].Volumes) != 1 || es[0].Volumes[0] != "old_data" {
		t.Fatalf("records: %+v", es)
	}
	var out strings.Builder
	a.Out = &out
	t.Chdir(root)
	if err := a.cmdUndeinit(Namespace{"list": true}); err != nil || !strings.Contains(out.String(), "volume old_data (present)") {
		t.Fatalf("list: %v\n%s", err, out.String())
	}
	if err := a.cmdUndeinit(Namespace{}); err != nil {
		t.Fatal(err, out.String())
	}
	if _, err := os.Stat(filepath.Join(root, ".om", "config.json")); err != nil {
		t.Error(".om did not come back")
	}
	if e, ok := a.Reg.Read()["old"]; !ok || e["path"] == "" {
		t.Error("not registered again")
	}
	if len(a.deinitEntries()) != 0 {
		t.Error("the trash entry is still there")
	}
	if !strings.Contains(out.String(), "old_data is still there") {
		t.Errorf("output:\n%s", out.String())
	}
	if err := a.cmdUndeinit(Namespace{}); err == nil {
		t.Error("restored over an existing .om")
	}
}

func TestUndeinitWithoutARecord(t *testing.T) {
	a, root, _ := renameSandbox(t, false)
	os.RemoveAll(filepath.Join(root, ".om"))
	t.Chdir(root)
	if err := a.cmdUndeinit(Namespace{}); err == nil {
		t.Error("restored something that was never deinited")
	}
}

func TestDeinitFindsVolumesByLabelWhenComposeFails(t *testing.T) {
	a, root, _ := renameSandbox(t, false)
	runIn, run := a.RunIn, a.Run
	a.RunIn = func(c []string, d string, env []string) state.Result {
		if strings.Contains(strings.Join(c, " "), " config") {
			return state.Result{Code: 1, Stderr: "bad compose file"}
		}
		return runIn(c, d, env)
	}
	a.Run = func(c []string) state.Result {
		k := strings.Join(c, " ")
		switch {
		case strings.Contains(k, "volume ls") && strings.Contains(k, "com.docker.compose.project=old"):
			return state.Result{Stdout: "old_data\nold_extra\n"}
		case strings.Contains(k, "volume inspect"):
			return state.Result{}
		}
		return run(c)
	}
	var out strings.Builder
	a.Out = &out
	if err := a.cmdDeinit(root, Namespace{"yes": true}); err != nil {
		t.Fatal(err, out.String())
	}
	es := a.deinitEntries()
	if len(es) != 1 || strings.Join(es[0].Volumes, ",") != "old_data,old_extra" {
		t.Errorf("records: %+v", es)
	}
	if !strings.Contains(out.String(), "volume rm old_data old_extra") {
		t.Errorf("output:\n%s", out.String())
	}
}
