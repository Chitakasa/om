package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Chitakasa/om/internal/state"
)

// With two VPNs trusted, both must be offered: one name alone hides the other.
func TestEveryTrustedVPNHasAnAddressShown(t *testing.T) {
	a := &App{D: state.Dirs{RuntimeEnv: filepath.Join(t.TempDir(), "runtime.env")}}
	for env, want := range map[string][]string{
		"10.8.0.1":                       {"10.8.0.1"},
		"10.8.0.1,box.example,box":       {"box"},
		"100.64.0.1,10.8.0.1":            {"100.64.0.1", "10.8.0.1"},
		"100.64.0.1,10.8.0.1,box.ts,box": {"box", "100.64.0.1", "10.8.0.1"},
	} {
		if err := os.WriteFile(a.D.RuntimeEnv, []byte("VPN_HOSTS="+env+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := a.shownVPNHosts(); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %q, want %q", env, got, want)
		}
	}
}
