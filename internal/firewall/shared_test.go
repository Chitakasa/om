package firewall

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/state"
)

func other() Entry {
	return Entry{Owner: "/home/them/om.env", Front: []string{"8081", "8444"}, Guest: []string{"8181", "8544"},
		Private: "23000-23199", Public: "24000-24199", VPNIPs: []string{"10.0.0.1"},
		Restrictions: []Restriction{{"lab/app", Policy{"ports": []string{"23003"}, "allow": []string{}}}}}
}

// Another account's ports and limits are part of the table.
func TestEveryAccountIsInTheTable(t *testing.T) {
	f := &Firewall{}
	got := f.renderNft([]Entry{{Owner: "/home/me/om.env", Front: []string{"80", "443"}, Private: "20000-20199", Public: "21000-21199"}, other()})
	for _, want := range []string{"tcp dport { 80, 443, 8081, 8444 } accept", "tcp dport 21000-21199 accept", "tcp dport 24000-24199 accept",
		"# other account's rule: lab/app", "dport { 23003 } meta nfproto ipv4 drop"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q\n%s", want, got)
		}
	}
}

// Nothing but ports, addresses and names reaches the ruleset, and a bad entry is refused, not skipped.
func TestAHostileEntryIsRefused(t *testing.T) {
	for name, spoil := range map[string]func(*Entry){
		"port":         func(e *Entry) { e.ExtraTCP = []string{"22 } accept; flush ruleset; {"} },
		"owner":        func(e *Entry) { e.Owner = "x\nflush ruleset" },
		"address":      func(e *Entry) { e.VPNIPs = []string{"any"} },
		"rule name":    func(e *Entry) { e.Restrictions[0].Key = "a\nflush ruleset" },
		"source":       func(e *Entry) { e.Restrictions[0].Pol["allow"] = []string{"0.0.0.0/0 } accept"} },
		"foreign port": func(e *Entry) { e.Restrictions[0].Pol["ports"] = []string{"22"} },
	} {
		e := other()
		spoil(&e)
		dir := t.TempDir()
		b, _ := json.Marshal(e)
		os.WriteFile(filepath.Join(dir, "999999.json"), b, 0o644)
		f := &Firewall{OS: "linux", EntryDir: dir, D: state.Dirs{}}
		if _, err := f.others(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := other().check(); err != nil {
		t.Error(err)
	}
}

// Removing takes out this account only: the table stays, without a question.
func TestRemoveKeepsTheOtherAccounts(t *testing.T) {
	dir, out := t.TempDir(), t.TempDir()
	b, _ := json.Marshal(other())
	os.WriteFile(filepath.Join(dir, "999999.json"), b, 0o644)
	var ran []string
	f := &Firewall{OS: "linux", EntryDir: dir, D: state.Dirs{Firewall: out}, Out: io.Discard,
		Sudo: func(c []string) bool { ran = append(ran, strings.Join(c, " ")); return true }}
	if !f.Remove() || strings.Contains(strings.Join(ran, ";"), "disable") {
		t.Fatal(ran)
	}
	got, _ := os.ReadFile(filepath.Join(out, "om.nft"))
	if !strings.Contains(string(got), "/home/them/om.env") || !strings.Contains(string(got), "tcp dport 24000-24199 accept") {
		t.Errorf("%s", got)
	}
}

// An entry survives being written and read back, with ports as the registry holds them and a limit on a stream port.
func TestARealEntryReadsBack(t *testing.T) {
	e := other()
	e.StreamPriv = []string{"25000-25199"}
	e.Restrictions = []Restriction{{"lab/app", plain(Policy{"ports": []any{23003, 25007}, "allow": []any{}, "deny": []any{}})}}
	dir := t.TempDir()
	b, _ := json.Marshal(e)
	os.WriteFile(filepath.Join(dir, "999999.json"), b, 0o644)
	got, err := (&Firewall{OS: "linux", EntryDir: dir}).others()
	if err != nil {
		t.Fatal(err)
	}
	if text := (&Firewall{}).renderNft(got); !strings.Contains(text, "dport { 23003, 25007 } meta nfproto ipv4 drop") {
		t.Error(text)
	}
}
