package cli

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/release"
)

// binaryApp is an installed single binary with a release folder to upgrade from.
func binaryApp(t *testing.T, latest, content string) (*App, *bytes.Buffer, *[]string) {
	t.Helper()
	a := sandboxApp(t)
	var out bytes.Buffer
	a.Out, a.GOOS, a.Version, a.D.Embedded = &out, "linux", "1.0.0", true
	a.Exe = filepath.Join(t.TempDir(), "om")
	os.WriteFile(a.Exe, []byte("old"), 0o755)
	name := "om-linux-" + runtime.GOARCH
	files := map[string]string{"VERSION": latest, name: content, "SHA256SUMS": fmt.Sprintf("%x  %s\n", sha256.Sum256([]byte("new")), name)}
	a.Releases = release.Source{Base: "x", Get: func(url string) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader(files[strings.TrimPrefix(url, "x/")])), nil
	}}
	var ran []string
	a.Passthrough = func(c []string, dir string, env []string) int { ran = append(ran, strings.Join(c[1:], " ")); return 0 }
	return a, &out, &ran
}

func TestUpgradeSwapsTheBinaryForACheckedRelease(t *testing.T) {
	a, out, ran := binaryApp(t, "1.1.0", "new")
	if err := a.cmdUpgrade(Namespace{"core": true}); err != nil {
		t.Fatal(err, out.String())
	}
	if b, _ := os.ReadFile(a.Exe); string(b) != "new" {
		t.Errorf("binary: %q", b)
	}
	if got := strings.Join(*ran, ";"); got != "_prepare;core restart" {
		t.Errorf("ran %q", got)
	}
}

func TestUpgradeKeepsTheBinaryOtherwise(t *testing.T) {
	for _, c := range []struct{ latest, content, err string }{
		{"1.1.0", "tampered", "checksum"}, {"0.9.0", "new", ""},
	} {
		a, _, ran := binaryApp(t, c.latest, c.content)
		err := a.cmdUpgrade(Namespace{})
		if (c.err == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), c.err)) {
			t.Errorf("%s/%s: %v", c.latest, c.content, err)
		}
		if b, _ := os.ReadFile(a.Exe); string(b) != "old" || len(*ran) != 0 {
			t.Errorf("%s/%s: binary %q, ran %v", c.latest, c.content, b, *ran)
		}
	}
}

func TestUpgradeTakesTheSameVersionPublishedAgain(t *testing.T) {
	for installed, replaced := range map[string]bool{"new": false, "old": true} { // "new" is what the release lists
		a, out, ran := binaryApp(t, "1.0.0", "new")
		os.WriteFile(a.Exe, []byte(installed), 0o755)
		if err := a.cmdUpgrade(Namespace{}); err != nil {
			t.Fatal(err, out.String())
		}
		if b, _ := os.ReadFile(a.Exe); string(b) != "new" || (len(*ran) != 0) != replaced {
			t.Errorf("%s: binary %q, ran %v\n%s", installed, b, *ran, out.String())
		}
	}
}
