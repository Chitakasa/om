package state

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestNewDirsEnvOverrides(t *testing.T) {
	t.Setenv("OM_HOME", "/h")
	t.Setenv("OM_CONFIG_DIR", "/c")
	t.Setenv("OM_STATE_DIR", "/s")
	d := NewDirs()
	if d.Home != "/h" || d.UserEnv != filepath.Join("/c", "om.env") || d.Registry != filepath.Join("/s", "registry", "workspaces.json") {
		t.Fatalf("bad dirs: %+v", d)
	}
	if d.CoreRoutes != filepath.Join("/h", "core", "caddy", "conf.d") {
		t.Fatal(d.CoreRoutes)
	}
}

func TestXDGDefaults(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip()
	}
	t.Setenv("OM_CONFIG_DIR", "")
	t.Setenv("OM_STATE_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", "/x/c")
	t.Setenv("XDG_STATE_HOME", "/x/s")
	d := NewDirs()
	if d.Config != "/x/c/om" || d.State != "/x/s/om" {
		t.Fatalf("%+v", d)
	}
}

func TestParseEnvFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "om.env")
	os.WriteFile(p, []byte("# c\n\nA=1\n B = \"x y\" \nC='q'\nnoeq\nD=a=b\nE=\n"), 0o644)
	got, err := ParseEnvFile(p)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"A": "1", "B": "x y", "C": "q", "D": "a=b", "E": ""}
	if len(got) != len(want) {
		t.Fatalf("%v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s=%q want %q", k, got[k], v)
		}
	}
	if m, err := ParseEnvFile(p + ".missing"); err != nil || len(m) != 0 {
		t.Fatal("missing file must be empty, no error")
	}
}

func TestIsNumber(t *testing.T) {
	for s, want := range map[string]bool{"80": true, "": false, "²": false, "８０": false, "8a": false, "-1": false} {
		if IsNumber(s) != want {
			t.Errorf("%q", s)
		}
	}
}

func TestWritePrivateMode(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a", "secret")
	if err := WritePrivate(p, "x"); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if st, _ := os.Stat(p); st.Mode().Perm() != 0o600 {
			t.Fatalf("mode %v", st.Mode())
		}
	}
	if _, err := os.Stat(p + ".tmp"); err == nil {
		t.Fatal("tmp left behind")
	}
}

func TestRunMissingBinary(t *testing.T) {
	r := Run([]string{"/nonexistent/om-test-bin"})
	if r.Code != 127 || r.Stderr == "" {
		t.Fatalf("%+v", r)
	}
	if r := Run([]string{"sh", "-c", "echo hi; exit 3"}); runtime.GOOS != "windows" && (r.Code != 3 || r.Stdout != "hi\n") {
		t.Fatalf("%+v", r)
	}
}

func TestFileLockExclusive(t *testing.T) {
	p := filepath.Join(t.TempDir(), "l")
	var wg sync.WaitGroup
	var inside, n atomic.Int32
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			un, err := FileLock(p)
			if err != nil {
				t.Error(err)
				return
			}
			if inside.Add(1) != 1 {
				t.Error("two holders at once")
			}
			time.Sleep(time.Millisecond)
			inside.Add(-1)
			n.Add(1)
			un()
		}()
	}
	wg.Wait()
	if n.Load() != 8 {
		t.Fatal(n.Load())
	}
}

func TestTryFileLock(t *testing.T) {
	p := filepath.Join(t.TempDir(), "core.lock")
	un1, ok, err := TryFileLock(p)
	if err != nil || !ok {
		t.Fatalf("first TryFileLock: ok=%v err=%v", ok, err)
	}
	// A second non-blocking acquire while held must return ok=false immediately.
	un2, ok2, err2 := TryFileLock(p)
	if err2 != nil || ok2 || un2 != nil {
		t.Fatalf("contended TryFileLock: ok=%v err=%v", ok2, err2)
	}
	un1()
	// After release, acquiring again succeeds.
	un3, ok3, err3 := TryFileLock(p)
	if err3 != nil || !ok3 {
		t.Fatalf("re-acquire TryFileLock: ok=%v err=%v", ok3, err3)
	}
	un3()
}

func TestCoreNamesAreTodaysByDefaultAndAPrefixIsChecked(t *testing.T) {
	if CorePrefix != "om" || CorePrefixError != "" {
		t.Skip("OM_CORE_PREFIX is set in this environment")
	}
	for got, want := range map[string]string{Edge: "om_caddy", Router: "om_router", Egress: "om_egress", StreamEdge: "om_stream_edge",
		StreamRouter: "om_stream_router", Sockguard: "om_sockguard", Dashboard: "om_dashboard", CoreNet: "om_core_net", RouterSock: "om_router_sock"} {
		if got != want {
			t.Errorf("default name %q, want %q", got, want)
		}
	}
	for _, v := range []string{"omt", "t1", "a", "abcdefghijkl"} {
		if p, e := corePrefix(v); p != v || e != "" {
			t.Errorf("%q must be accepted: %q %q", v, p, e)
		}
	}
	for _, v := range []string{"Om", "1om", "om_x", "om-x", "abcdefghijklm", "om/x", "om x", "ö", "..", "-f"} {
		if _, e := corePrefix(v); e == "" {
			t.Errorf("%q must be refused", v)
		}
	}
	if p, e := corePrefix(""); p != "om" || e != "" {
		t.Errorf("unset is the default: %q %q", p, e)
	}
}
