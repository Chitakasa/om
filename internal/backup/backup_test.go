package backup

import (
	"archive/tar"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fakeEngine plays the helper container: a save writes "<source>" into the tar file it names, a restore records
// what it would unpack where. Every command line is kept.
type fakeEngine struct {
	calls   [][]string
	running map[string]bool
	volumes map[string]bool
	fail    string // a command line containing this fails
	stopped []string
	started []string
}

func (f *fakeEngine) run(argv []string) (string, int) {
	f.calls = append(f.calls, argv)
	line := strings.Join(argv, " ")
	if f.fail != "" && strings.Contains(line, f.fail) {
		return "boom", 1
	}
	if len(argv) > 2 && argv[1] == "volume" {
		switch argv[2] {
		case "inspect":
			if f.volumes[argv[3]] {
				return "", 0
			}
			return "no such volume", 1
		case "create":
			f.volumes[argv[len(argv)-1]] = true
			return argv[len(argv)-1], 0
		}
	}
	if len(argv) > 1 && argv[1] == "run" {
		var src, out string
		for i, a := range argv {
			if a == "-v" {
				if strings.HasSuffix(argv[i+1], ":/out") {
					out = strings.TrimSuffix(argv[i+1], ":/out")
				} else if strings.HasSuffix(argv[i+1], ":/data:ro") {
					src = strings.TrimSuffix(argv[i+1], ":/data:ro")
				}
			}
			if a == "-cf" {
				os.WriteFile(filepath.Join(out, strings.TrimPrefix(argv[i+1], "/out/")), []byte("tar of "+src), 0o600)
			}
		}
	}
	return "", 0
}

func (f *fakeEngine) engine() Engine {
	return Engine{RT: "podman", Image: "alpine@sha256:x", Run: f.run,
		Running: func(n string) bool { return f.running[n] },
		Stop:    func(n []string) bool { f.stopped = append(f.stopped, n...); return true },
		Start:   func(n []string) bool { f.started = append(f.started, n...); return true }}
}

func workspace(t *testing.T) string {
	root := t.TempDir()
	for _, d := range []string{"data/db", "data/uploads", "config"} {
		os.MkdirAll(filepath.Join(root, d), 0o755)
	}
	os.WriteFile(filepath.Join(root, "config", "app.yml"), []byte("x"), 0o644)
	return root
}

func cfg(root string) map[string]any {
	vol := func(typ, src, target string) map[string]any {
		return map[string]any{"type": typ, "source": src, "target": target}
	}
	return map[string]any{
		"services": map[string]any{
			"db": map[string]any{"volumes": []any{
				vol("volume", "pgdata", "/var/lib/postgresql"),
				vol("bind", filepath.Join(root, "data", "db"), "/dump"),
				vol("volume", "", "/anon"),
			}},
			"web": map[string]any{"volumes": []any{
				vol("bind", filepath.Join(root, "data", "uploads"), "/up"),
				vol("bind", filepath.Join(root, "config"), "/etc/app"),
				vol("bind", filepath.Join(root, "config", "app.yml"), "/etc/app.yml"),
				vol("bind", root, "/src"),
				vol("bind", "/srv/media", "/media"),
				vol("bind", filepath.Join(root, "data", "missing"), "/m"),
				vol("volume", "cache", "/cache"),
				vol("volume", "pgdata", "/again"),
				vol("tmpfs", "", "/tmp"),
			}},
		},
		"volumes": map[string]any{"pgdata": map[string]any{"name": "custom_pg"}, "cache": map[string]any{}},
	}
}

func inGit(root string) func(string) bool {
	return func(abs string) bool { return abs == filepath.Join(root, "config") }
}

func TestPlan(t *testing.T) {
	root := workspace(t)
	mounts, skips := Plan(Folder{Name: "app", Config: cfg(root)}, "ws", root, inGit(root))
	var got []string
	for _, m := range mounts {
		got = append(got, m.Kind+":"+m.Name)
	}
	want := []string{"volume:custom_pg", "folder:data/db", "folder:data/uploads", "volume:ws_cache"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("mounts %v, want %v", got, want)
	}
	reasons := map[string]string{}
	for _, s := range skips {
		reasons[s.Source] = s.Reason
	}
	for src, want := range map[string]string{
		"/anon":                                  "anonymous",
		filepath.Join(root, "config"):            "kept in git",
		filepath.Join(root, "config", "app.yml"): "single file",
		root:                                     "whole workspace",
		"/srv/media":                             "outside",
		filepath.Join(root, "data", "missing"):   "does not exist",
	} {
		if !strings.Contains(reasons[src], want) {
			t.Errorf("%s: reason %q, want %q", src, reasons[src], want)
		}
	}
	for _, m := range mounts {
		if m.Kind == "volume" && m.Key == "" {
			t.Errorf("%s has no compose key", m.Name)
		}
	}
}

func TestPlanRefusesAPathThatOnlyLooksInside(t *testing.T) {
	root := workspace(t)
	sibling := root + "-other"
	os.MkdirAll(sibling, 0o755)
	c := map[string]any{"services": map[string]any{"a": map[string]any{"volumes": []any{
		map[string]any{"type": "bind", "source": sibling},
		map[string]any{"type": "bind", "source": filepath.Join(root, "data", "..", "..", "etc")},
	}}}}
	mounts, skips := Plan(Folder{Name: "a", Config: c}, "ws", root, nil)
	if len(mounts) != 0 || len(skips) != 2 {
		t.Errorf("mounts %v skips %v", mounts, skips)
	}
}

func TestFileNames(t *testing.T) {
	names := map[string]bool{}
	for _, m := range []Mount{
		{Kind: "volume", Name: "ws_pg"}, {Kind: "folder", Name: "data/db"}, {Kind: "folder", Name: "data_db"},
		{Kind: "folder", Name: "data/../../etc"}, {Kind: "volume", Name: strings.Repeat("v", 300)},
	} {
		f := FileName(m)
		if !fileRE.MatchString(f) || strings.ContainsAny(f, "/\\") {
			t.Errorf("%q is not a plain backup file name", f)
		}
		if names[f] {
			t.Errorf("%q repeats", f)
		}
		names[f] = true
	}
}

func opts(t *testing.T, root string) Options {
	return Options{Base: t.TempDir(), Workspace: "ws", Root: root, OM: "1.0.0", Commit: "abc", Now: time.Date(2026, 12, 2, 1, 2, 3, 0, time.UTC)}
}

func TestCreateStopsCopiesHashesAndStarts(t *testing.T) {
	root := workspace(t)
	f := &fakeEngine{running: map[string]bool{"ws_db": true, "ws_web": true}}
	o := opts(t, root)
	folders := []Folder{{Name: "app", Containers: []string{"ws_db", "ws_web", "ws_idle"}, Config: cfg(root)}, {Name: "nodata", Containers: []string{"ws_other"}, Config: map[string]any{}}}
	dir, m, err := Create(f.engine(), o, folders, inGit(root))
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(dir) != "20261202T010203Z" || filepath.Dir(dir) != filepath.Join(o.Base, "ws") {
		t.Errorf("dir %s", dir)
	}
	if !reflect.DeepEqual(f.stopped, []string{"ws_db", "ws_web"}) || !reflect.DeepEqual(f.started, f.stopped) {
		t.Errorf("stopped %v started %v (only running containers of folders with data)", f.stopped, f.started)
	}
	if len(m.Items) != 4 || m.Commit != "abc" || m.Live {
		t.Errorf("manifest %+v", m)
	}
	if _, problems := Verify(dir); len(problems) != 0 {
		t.Errorf("a fresh backup must verify: %v", problems)
	}
	st, _ := os.Stat(dir)
	if runtime.GOOS != "windows" && st.Mode().Perm() != 0o700 { // Windows has no Unix modes
		t.Errorf("a backup holds data: mode %v", st.Mode().Perm())
	}
	for _, c := range f.calls {
		line := strings.Join(c, " ")
		if c[1] == "run" && (!strings.Contains(line, "--network none") || !strings.Contains(line, "--cap-drop ALL") || !strings.Contains(line, ":/data:ro")) {
			t.Errorf("helper not locked down: %s", line)
		}
	}
}

func TestCreateLiveDoesNotStop(t *testing.T) {
	root := workspace(t)
	f := &fakeEngine{running: map[string]bool{"ws_db": true}}
	o := opts(t, root)
	o.Live = true
	_, m, err := Create(f.engine(), o, []Folder{{Name: "app", Containers: []string{"ws_db"}, Config: cfg(root)}}, inGit(root))
	if err != nil || len(f.stopped) != 0 || !m.Live {
		t.Errorf("err %v stopped %v live %v", err, f.stopped, m.Live)
	}
}

func TestCreateFailureCleansUpAndStartsAgain(t *testing.T) {
	root := workspace(t)
	f := &fakeEngine{running: map[string]bool{"ws_db": true}, fail: "ws_cache"}
	o := opts(t, root)
	_, _, err := Create(f.engine(), o, []Folder{{Name: "app", Containers: []string{"ws_db"}, Config: cfg(root)}}, inGit(root))
	if err == nil || !strings.Contains(err.Error(), "ws_cache") {
		t.Fatalf("err %v", err)
	}
	if !reflect.DeepEqual(f.started, []string{"ws_db"}) {
		t.Errorf("a failed backup must start the services again: %v", f.started)
	}
	if ents, _ := os.ReadDir(filepath.Join(o.Base, "ws")); len(ents) != 0 {
		t.Errorf("half-made backup left: %v", ents)
	}
}

func TestCreateWithNothingToCopy(t *testing.T) {
	f := &fakeEngine{}
	if _, _, err := Create(f.engine(), opts(t, t.TempDir()), []Folder{{Name: "a", Config: map[string]any{}}}, nil); err != ErrNothing {
		t.Errorf("err %v", err)
	}
	if len(f.calls) != 0 {
		t.Error("nothing to copy runs nothing")
	}
}

func makeBackup(t *testing.T) (Options, string, *fakeEngine, []Folder) {
	root := workspace(t)
	f := &fakeEngine{running: map[string]bool{"ws_db": true}, volumes: map[string]bool{}}
	o := opts(t, root)
	folders := []Folder{{Name: "app", Containers: []string{"ws_db"}, Config: cfg(root)}}
	dir, _, err := Create(f.engine(), o, folders, inGit(root))
	if err != nil {
		t.Fatal(err)
	}
	return o, dir, f, folders
}

func TestVerifyCatchesTampering(t *testing.T) {
	_, dir, _, _ := makeBackup(t)
	m, _ := Read(dir)
	os.WriteFile(filepath.Join(dir, m.Items[0].File), []byte("changed"), 0o600)
	if _, p := Verify(dir); len(p) != 1 || !strings.Contains(p[0], "changed") {
		t.Errorf("tampered file: %v", p)
	}
	for _, bad := range []Item{
		{Kind: "volume", File: "../../etc/passwd"},
		{Kind: "folder", Name: "../outside", File: "folder-x.tar"},
		{Kind: "folder", Name: "/abs", File: "folder-y.tar"},
		{Kind: "script", File: "volume-z.tar"},
	} {
		m.Items = []Item{bad}
		writeManifest(dir, m)
		if _, p := Verify(dir); len(p) == 0 {
			t.Errorf("%+v must not verify", bad)
		}
	}
	os.WriteFile(filepath.Join(dir, ManifestFile), []byte(`{"format":99}`), 0o600)
	if _, p := Verify(dir); len(p) == 0 {
		t.Error("an unknown format must not verify")
	}
}

func TestRestore(t *testing.T) {
	o, dir, f, folders := makeBackup(t)
	f.calls, f.stopped, f.started = nil, nil, nil
	os.RemoveAll(filepath.Join(o.Root, "data")) // the data is gone
	if err := Restore(f.engine(), o, dir, folders); err != nil {
		t.Fatal(err)
	}
	if !f.volumes["custom_pg"] || !f.volumes["ws_cache"] {
		t.Errorf("missing volumes must be created: %v", f.volumes)
	}
	var create string
	for _, c := range f.calls {
		if c[1] == "volume" && c[2] == "create" && c[len(c)-1] == "ws_cache" {
			create = strings.Join(c, " ")
		}
	}
	if !strings.Contains(create, "com.docker.compose.project=ws") || !strings.Contains(create, "com.docker.compose.volume=cache") {
		t.Errorf("a recreated volume carries compose's labels: %q", create)
	}
	if _, err := os.Stat(filepath.Join(o.Root, "data", "uploads")); err != nil {
		t.Error("a missing data folder must be created")
	}
	if !reflect.DeepEqual(f.stopped, []string{"ws_db"}) || !reflect.DeepEqual(f.started, []string{"ws_db"}) {
		t.Errorf("stopped %v started %v", f.stopped, f.started)
	}
	restores := 0
	for _, c := range f.calls {
		if c[1] == "run" && strings.Contains(strings.Join(c, " "), "sha256sum") { // the read-back of each restore
			continue
		}
		if c[1] == "run" {
			restores++
			if line := strings.Join(c, " "); !strings.Contains(line, `find /data -mindepth 1 -delete && tar -C /data -xpf "/in/$1"`) || !strings.Contains(line, ":/in:ro") {
				t.Errorf("restore helper: %s", line)
			}
		}
	}
	if restores != 4 {
		t.Errorf("%d restores", restores)
	}
}

func TestRestoreRefuses(t *testing.T) {
	o, dir, f, folders := makeBackup(t)
	other := o
	other.Workspace = "other"
	if err := Restore(f.engine(), other, dir, folders); err == nil || !strings.Contains(err.Error(), "workspace") {
		t.Errorf("another workspace's backup: %v", err)
	}
	m, _ := Read(dir)
	os.WriteFile(filepath.Join(dir, m.Items[1].File), []byte("x"), 0o600)
	f.calls = nil
	if err := Restore(f.engine(), o, dir, folders); err == nil {
		t.Error("a backup that does not verify must not be restored")
	}
	if len(f.calls) != 0 {
		t.Error("nothing may run before the backup verifies")
	}
}

func TestListPruneResolve(t *testing.T) {
	base := t.TempDir()
	mk := func(ws, stamp string, good bool) {
		d := filepath.Join(base, ws, stamp)
		os.MkdirAll(d, 0o700)
		if good {
			writeManifest(d, Manifest{Format: Format, Workspace: ws, Items: []Item{}})
		}
	}
	for _, s := range []string{"20261201T000000Z", "20261202T000000Z", "20261203T000000Z", "20261204T000000Z"} {
		mk("ws", s, true)
	}
	mk("ws", "20261130T000000Z", false)                                     // unreadable: left alone
	mk("ws", "not-a-backup", true)                                          // not a stamp: left alone
	mk("other", "20261101T000000Z", true)                                   // another workspace
	os.WriteFile(filepath.Join(base, "ws", "20261205T000000Z"), nil, 0o600) // a file, not a folder
	l := List(base, "ws")
	if len(l) != 5 || l[0].Stamp != "20261204T000000Z" || l[4].Err == nil {
		t.Fatalf("list %+v", l)
	}
	removed, err := Prune(base, "ws", 2)
	if err != nil || !reflect.DeepEqual(removed, []string{"20261202T000000Z", "20261201T000000Z"}) {
		t.Errorf("removed %v %v", removed, err)
	}
	for _, keep := range []string{"20261204T000000Z", "20261203T000000Z", "20261130T000000Z", "not-a-backup"} {
		if _, err := os.Stat(filepath.Join(base, "ws", keep)); err != nil {
			t.Errorf("%s must stay", keep)
		}
	}
	if _, err := os.Stat(filepath.Join(base, "other", "20261101T000000Z")); err != nil {
		t.Error("another workspace's backups are never pruned")
	}
	if removed, _ := Prune(base, "ws", 0); len(removed) != 1 {
		t.Errorf("keep is at least 1: %v", removed)
	}
	if d, err := Resolve(base, "ws", "20261204T000000Z"); err != nil || filepath.Base(d) != "20261204T000000Z" {
		t.Errorf("resolve stamp: %s %v", d, err)
	}
	if _, err := Resolve(base, "ws", "/nonexistent"); err == nil {
		t.Error("a folder without a manifest is not a backup")
	}
}

// "Started again" is not "up": a service that dies a moment after its data came back must be named, not passed.
func TestCreateSaysSoWhenAServiceIsNotUpAfterItStartedAgain(t *testing.T) {
	root := workspace(t)
	f := &fakeEngine{running: map[string]bool{"ws_db": true, "ws_web": true}}
	e := f.engine()
	e.Ready = func(c string) bool { return c != "ws_db" }
	var out strings.Builder
	o := opts(t, root)
	o.Out = &out
	folders := []Folder{{Name: "app", Containers: []string{"ws_db", "ws_web"}, Config: cfg(root)}}
	if _, _, err := Create(e, o, folders, inGit(root)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "ws_db was started again but is not up") || strings.Contains(out.String(), "ws_web was started again") {
		t.Fatalf("only the service that is not up is named:\n%s", out.String())
	}
}

func TestARestoreThatPutNothingBackIsCaught(t *testing.T) {
	dir := t.TempDir()
	f, _ := os.Create(filepath.Join(dir, "m.tar"))
	tw := tar.NewWriter(f)
	tw.WriteHeader(&tar.Header{Name: "./rows.db", Typeflag: tar.TypeReg, Mode: 0o644, Size: 4})
	tw.Write([]byte("rows"))
	tw.Close()
	f.Close()
	sum := sha256.Sum256([]byte("rows"))
	for listing, wantErr := range map[string]bool{
		fmt.Sprintf("%x  ./rows.db\n", sum): false,
		"":                                  true, // the engine said "done" and the folder is empty
		fmt.Sprintf("%x  ./rows.db\n", sha256.Sum256([]byte("lost"))): true,
	} {
		e := Engine{RT: "podman", Image: "img", Run: func([]string) (string, int) { return listing, 0 }}
		err := e.restored(Mount{Kind: "folder", Source: dir}, dir, "m.tar")
		if (err != nil) != wantErr {
			t.Errorf("listing %q: error %v, want error %v", listing, err, wantErr)
		}
	}
}

// om.backup=off leaves one service's volumes and data folders out, and says so; another service that uses the same
// volume still has it backed up, and a service that merely has the label with another value is backed up.
func TestPlanLeavesOutAServiceWithBackupOff(t *testing.T) {
	root := workspace(t)
	vols := func(extra ...any) []any {
		return append([]any{
			map[string]any{"type": "volume", "source": "cache"},
			map[string]any{"type": "bind", "source": filepath.Join(root, "data", "uploads")},
		}, extra...)
	}
	c := map[string]any{"services": map[string]any{
		"worker": map[string]any{"labels": map[string]any{"om.backup": "off"}, "volumes": vols(map[string]any{"type": "volume", "source": "scratch"})},
		"web":    map[string]any{"volumes": []any{map[string]any{"type": "volume", "source": "cache"}}},
		"other":  map[string]any{"labels": []any{"om.backup=yes"}, "volumes": []any{map[string]any{"type": "volume", "source": "kept"}}},
	}}
	mounts, skips := Plan(Folder{Name: "app", Config: c}, "ws", root, nil)
	var got []string
	for _, m := range mounts {
		got = append(got, m.Kind+":"+m.Name)
	}
	if want := []string{"volume:ws_kept", "volume:ws_cache"}; !reflect.DeepEqual(got, want) {
		t.Errorf("mounts %v, want %v", got, want)
	}
	left := map[string]bool{}
	for _, s := range skips {
		if strings.Contains(s.Reason, "om.backup=off") {
			left[s.Source] = true
		}
	}
	for _, src := range []string{"cache", "scratch", filepath.Join(root, "data", "uploads")} {
		if !left[src] {
			t.Errorf("%s is not listed as left out on purpose: %v", src, skips)
		}
	}
}
