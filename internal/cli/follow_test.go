package cli

import (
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
