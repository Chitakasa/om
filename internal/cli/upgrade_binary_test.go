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

// A system-wide install (a folder this user cannot write to) is replaced with sudo, after the download was checked.
func TestUpgradeAsRootForASystemInstall(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a folder this user cannot write to")
	}
	setup := func(t *testing.T) (*App, *[]string) {
		a, _, ran := binaryApp(t, "1.1.0", "new")
		dir := filepath.Dir(a.Exe)
		os.Chmod(dir, 0o555)
		t.Cleanup(func() { os.Chmod(dir, 0o755) })
		a.Interactive = true
		a.Passthrough = func(c []string, _ string, _ []string) int {
			*ran = append(*ran, strings.Join(c, " "))
			if len(c) == 6 && c[0] == "sudo" && c[1] == "install" { // what sudo install would do
				b, err := os.ReadFile(c[4])
				if err != nil {
					return 1
				}
				os.Chmod(filepath.Dir(c[5]), 0o755)
				defer os.Chmod(filepath.Dir(c[5]), 0o555)
				return map[bool]int{true: 0, false: 1}[os.WriteFile(c[5], b, 0o755) == nil]
			}
			return 0
		}
		return a, ran
	}
	t.Run("in a terminal", func(t *testing.T) {
		a, ran := setup(t)
		if err := a.cmdUpgrade(Namespace{}); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(a.Exe); string(b) != "new" {
			t.Errorf("binary: %q", b)
		}
		if len(*ran) != 2 || !strings.HasPrefix((*ran)[0], "sudo install -m 0755 ") || !strings.HasSuffix((*ran)[0], " "+a.Exe) || !strings.HasSuffix((*ran)[1], "_prepare") {
			t.Errorf("ran %q", *ran)
		}
	})
	t.Run("a bad download is never copied", func(t *testing.T) {
		a, ran := setup(t)
		a.Releases.Get = func(url string) (io.ReadCloser, error) {
			if strings.HasSuffix(url, "SHA256SUMS") {
				return io.NopCloser(strings.NewReader(fmt.Sprintf("%x  om-linux-%s\n", sha256.Sum256([]byte("other")), runtime.GOARCH))), nil
			}
			if strings.HasSuffix(url, "VERSION") {
				return io.NopCloser(strings.NewReader("1.1.0")), nil
			}
			return io.NopCloser(strings.NewReader("new")), nil
		}
		if err := a.cmdUpgrade(Namespace{}); err == nil || !strings.Contains(err.Error(), "checksum") {
			t.Errorf("err = %v", err)
		}
		if b, _ := os.ReadFile(a.Exe); string(b) != "old" || len(*ran) != 0 {
			t.Errorf("binary %q, ran %q", b, *ran)
		}
	})
	t.Run("sudo refused", func(t *testing.T) {
		a, _ := setup(t)
		a.Passthrough = func([]string, string, []string) int { return 1 }
		if err := a.cmdUpgrade(Namespace{}); err == nil {
			t.Error("a refused sudo was not reported")
		}
		if b, _ := os.ReadFile(a.Exe); string(b) != "old" {
			t.Errorf("binary: %q", b)
		}
	})
	t.Run("without a terminal", func(t *testing.T) {
		a, ran := setup(t)
		a.Interactive = false
		err := a.cmdUpgrade(Namespace{})
		if err == nil || !strings.Contains(err.Error(), "install.sh --system") || len(*ran) != 0 {
			t.Errorf("err=%v ran=%q", err, *ran)
		}
	})
}

// The proof for `om upgrade` (docs/adr/0011-the-proof.md): whichever download or step fails, it says so and exits
// nonzero, and the installed binary is still the old one until a checked new one was put in its place.
func TestUpgradeFailsAtEveryStepOutLoud(t *testing.T) {
	for _, steps := range []string{"get", "run"} {
		for k := 1; k <= 8; k++ {
			a, out, ran := binaryApp(t, "1.1.0", "new")
			good, n := a.Releases.Get, 0
			if steps == "get" {
				a.Releases.Get = func(url string) (io.ReadCloser, error) {
					if n++; n == k {
						return nil, fmt.Errorf("injected failure")
					}
					return good(url)
				}
			} else {
				a.Passthrough = func(c []string, dir string, env []string) int {
					*ran = append(*ran, strings.Join(c[1:], " "))
					if n++; n == k {
						return 1
					}
					return 0
				}
			}
			err := a.cmdUpgrade(Namespace{"core": true})
			failed := n >= k // the k-th step existed, so it failed
			if failed && (err == nil || strings.TrimSpace(err.Error()) == "") {
				t.Errorf("%s step %d failed and om did not say so (err %v)\n%s", steps, k, err, out.String())
			}
			if !failed && err != nil {
				t.Errorf("%s step %d: nothing failed, but %v", steps, k, err)
			}
			if b, _ := os.ReadFile(a.Exe); steps == "get" && failed && string(b) != "old" {
				t.Errorf("%s step %d: the binary was replaced by %q though a download failed", steps, k, b)
			}
		}
	}
}
