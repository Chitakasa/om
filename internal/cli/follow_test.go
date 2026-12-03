package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOnlyAccountsOfTheContainersCanWrite(t *testing.T) {
	sub := "other:100000:65536\nme:165536:65536\n"
	for uid, want := range map[uint32]bool{1001: true, 165536: true, 166535: true, 0: false, 100000: false, 231072: false} {
		if can, known := containerCanBe(uid, 1001, sub, "me", "1001"); can != want || !known {
			t.Errorf("%d: %v %v", uid, can, known)
		}
	}
	if _, known := containerCanBe(0, 1001, sub, "nobody-here"); known {
		t.Error("no range must read as unknown")
	}
}

func TestForeignFolders(t *testing.T) {
	root := filepath.FromSlash("/ws")
	bind := func(src string, ro bool) any {
		return map[string]any{"type": "bind", "source": filepath.FromSlash(src), "read_only": ro}
	}
	cfg := map[string]map[string]any{"d": {"services": map[string]any{"app": map[string]any{"volumes": []any{
		bind("/ws/data", false), bind("/ws/ro", true), bind("/elsewhere", false), bind("/ws/open", false), bind("/ws/mine", false),
		map[string]any{"type": "volume", "source": "named"},
	}}}}}
	owner := func(p string) (uint32, fs.FileMode, bool) {
		switch filepath.Base(p) {
		case "open":
			return 0, 0o777, true
		case "mine":
			return 1001, 0o755, true
		}
		return 0, 0o755, true
	}
	got := foreignFolders(root, cfg, owner, func(uid uint32) bool { return uid == 1001 })
	if len(got) != 1 || got[0] != "app\t"+filepath.FromSlash("/ws/data")+"\t0" {
		t.Error(got)
	}
}

func TestFollowInstallOnlyOncePerBinary(t *testing.T) {
	a := sandboxApp(t)
	a.D.Embedded = true
	a.Exe = filepath.Join(t.TempDir(), "om")
	os.WriteFile(a.Exe, []byte("one"), 0o755)
	if note, later := a.followInstall(false); note != "" || later { // no core was ever started: nothing to follow
		t.Error(note, later)
	}
	had, err := os.ReadFile(filepath.Join(a.D.Data, "followed"))
	if err != nil || !strings.HasPrefix(string(had), "3 ") {
		t.Fatal(string(had), err)
	}
	if followsInstall(Namespace{"command": "status", "json": true}) || !followsInstall(Namespace{"command": "start"}) {
		t.Error("which commands follow")
	}
}
