package backup

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// dumpFolder: "db" makes its own copy (pg_dump), "web" keeps a data folder; both in one compose folder.
func dumpFolder(root, cmd, restore string) Folder {
	lbl := []any{}
	if cmd != "" {
		lbl = append(lbl, DumpLabel+"="+cmd)
	}
	if restore != "" {
		lbl = append(lbl, RestoreLabel+"="+restore)
	}
	return Folder{Name: "app", Containers: []string{"ws_db", "ws_web"}, Config: map[string]any{
		"services": map[string]any{
			"db": map[string]any{"container_name": "ws_db", "labels": lbl,
				"volumes": []any{map[string]any{"type": "volume", "source": "pgdata", "target": "/var/lib/postgresql/data"}}},
			"web": map[string]any{"container_name": "ws_web",
				"volumes": []any{map[string]any{"type": "bind", "source": filepath.Join(root, "data", "uploads"), "target": "/up"}}},
		},
		"volumes": map[string]any{"pgdata": map[string]any{}},
	}}
}

func withDumps(f *fakeEngine, dumped, fed *[]string, dumpOut string, code int) Engine {
	e := f.engine()
	e.Dump = func(c, cmd, file string) (string, int) {
		*dumped = append(*dumped, c+": "+cmd)
		os.WriteFile(file, []byte(dumpOut), 0o600)
		return "pg_dump: error: connection refused", code
	}
	e.Feed = func(c, cmd, file string) (string, int) {
		b, _ := os.ReadFile(file)
		*fed = append(*fed, c+": "+cmd+" < "+string(b))
		return "", 0
	}
	e.Ready = func(string) bool { return true }
	return e
}

func TestADumpIsTheServicesCopyAndItKeepsRunning(t *testing.T) {
	root := workspace(t)
	f := &fakeEngine{running: map[string]bool{"ws_db": true, "ws_web": true}, volumes: map[string]bool{}}
	var dumped, fed []string
	e := withDumps(f, &dumped, &fed, "CREATE TABLE x;", 0)
	folders := []Folder{dumpFolder(root, "pg_dump -U app --clean app", "psql -U app app")}
	var out bytes.Buffer
	o := Options{Base: t.TempDir(), Workspace: "ws", Root: root, OM: "test", Now: time.Unix(1700000000, 0), Out: &out}
	dir, m, err := Create(e, o, folders, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(dumped, ",") != "ws_db: pg_dump -U app --clean app" {
		t.Errorf("dumped %v", dumped)
	}
	if strings.Join(f.stopped, ",") != "ws_web" || strings.Join(f.started, ",") != "ws_web" {
		t.Errorf("only the service without a dump stops: stopped %v started %v", f.stopped, f.started)
	}
	var kinds []string
	for _, it := range m.Items {
		kinds = append(kinds, it.Kind+":"+it.Name)
	}
	if strings.Join(kinds, ",") != "dump:db,folder:data/uploads" {
		t.Errorf("items %v (db's volume is not copied: its dump is)", kinds)
	}
	skipped := false
	for _, s := range m.NotIncluded {
		if s.Source == "pgdata" && strings.Contains(s.Reason, DumpLabel) {
			skipped = true
		}
	}
	if !skipped {
		t.Errorf("db's volume is listed as left out because of its dump: %+v", m.NotIncluded)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "dump-db.out")); string(b) != "CREATE TABLE x;" {
		t.Errorf("dump file %q", b)
	}
	if st, _ := os.Stat(filepath.Join(dir, "dump-db.out")); st.Mode().Perm() != 0o600 && os.PathSeparator == '/' {
		t.Errorf("dump mode %v", st.Mode())
	}
	if _, problems := Verify(dir); len(problems) != 0 {
		t.Errorf("verify: %v", problems)
	}
	os.WriteFile(filepath.Join(dir, "dump-db.out"), []byte("DROP TABLE x;"), 0o600)
	if _, problems := Verify(dir); len(problems) == 0 {
		t.Error("a changed dump verifies")
	}
	os.WriteFile(filepath.Join(dir, "dump-db.out"), []byte("CREATE TABLE x;"), 0o600)

	f.stopped, f.started = nil, nil
	if err := Restore(e, o, dir, folders); err != nil {
		t.Fatal(err)
	}
	if strings.Join(fed, ",") != "ws_db: psql -U app app < CREATE TABLE x;" {
		t.Errorf("fed %v", fed)
	}
	if !strings.Contains(out.String(), "dump of db: psql") {
		t.Errorf("output:\n%s", out.String())
	}

	// no restore command: the user is told where the dump is
	out.Reset()
	fed = nil
	if err := Restore(e, o, dir, []Folder{dumpFolder(root, "pg_dump -U app app", "")}); err != nil {
		t.Fatal(err)
	}
	if len(fed) != 0 || !strings.Contains(out.String(), filepath.Join(dir, "dump-db.out")) {
		t.Errorf("fed %v, output:\n%s", fed, out.String())
	}
	// a service that does not come back: the dump is not fed, and the error says where it is
	e.Ready = func(string) bool { return false }
	if err := Restore(e, o, dir, folders); err == nil || !strings.Contains(err.Error(), "dump-db.out") {
		t.Errorf("not ready: %v", err)
	}
}

func TestAFailedOrEmptyDumpFailsTheBackup(t *testing.T) {
	root := workspace(t)
	folders := []Folder{dumpFolder(root, "pg_dump app", "")}
	base := t.TempDir()
	o := Options{Base: base, Workspace: "ws", Root: root, Now: time.Unix(1700000000, 0)}
	for name, c := range map[string]struct {
		out  string
		code int
		want string
	}{"failed": {"partial", 1, "connection refused"}, "empty": {"", 0, "printed nothing"}} {
		f := &fakeEngine{running: map[string]bool{"ws_db": true, "ws_web": true}, volumes: map[string]bool{}}
		var d, fed []string
		if _, _, err := Create(withDumps(f, &d, &fed, c.out, c.code), o, folders, nil); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
		if ents, _ := os.ReadDir(filepath.Join(base, "ws")); len(ents) != 0 {
			t.Errorf("%s: a half-made backup was left", name)
		}
		if len(f.stopped) != 0 {
			t.Errorf("%s: services were stopped before the dump", name)
		}
	}
	f := &fakeEngine{running: map[string]bool{"ws_web": true}, volumes: map[string]bool{}}
	var d, fed []string
	if _, _, err := Create(withDumps(f, &d, &fed, "x", 0), o, folders, nil); err == nil || !strings.Contains(err.Error(), "must run") {
		t.Errorf("a stopped service cannot dump: %v", err)
	}
}

func TestDumpLabelsAreChecked(t *testing.T) {
	root := workspace(t)
	for _, c := range []struct{ cmd, restore, want string }{
		{"", "psql app", "needs " + DumpLabel},
		{"pg_dump app\nrm -rf /", "", "more than one line"},
		{strings.Repeat("a", 1025), "", "longer"},
		{"pg_dump app", "psql\x00", "control"},
		{"   ", "", "empty"},
	} {
		_, problems := Dumps(dumpFolder(root, c.cmd, c.restore))
		if len(problems) == 0 || !strings.Contains(strings.Join(problems, ";"), c.want) {
			t.Errorf("%q / %q: %v", c.cmd, c.restore, problems)
		}
	}
	if ds, problems := Dumps(dumpFolder(root, "pg_dump app", "psql app")); len(problems) != 0 || len(ds) != 1 || ds[0].Container != "ws_db" {
		t.Errorf("%v %v", ds, problems)
	}
	if DumpFile("my db") != "dump-my_db.out" || !dumpFileRE.MatchString(DumpFile("db")) {
		t.Error("dump file names")
	}
}
