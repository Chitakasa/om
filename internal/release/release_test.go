package release

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fake(files map[string]string) Source {
	return Source{Base: "x", Get: func(url string) (io.ReadCloser, error) {
		s, ok := files[strings.TrimPrefix(url, "x/")]
		if !ok {
			return nil, fmt.Errorf("404 %s", url)
		}
		return io.NopCloser(strings.NewReader(s)), nil
	}}
}

func TestFetchKeepsOnlyACheckedFile(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "om")
	files := map[string]string{"om-linux-amd64": "bin", "VERSION": "v2.0.0\n",
		"SHA256SUMS": fmt.Sprintf("%x  om-linux-amd64\n", sha256.Sum256([]byte("bin")))}
	s := fake(files)
	if v, err := s.Latest(false); v != "2.0.0" || err != nil {
		t.Fatal(v, err)
	}
	if err := s.Fetch("2.0.0", "om-linux-amd64", dest); err != nil {
		t.Fatal(err)
	}
	files["om-linux-amd64"] = "evil"
	if err := s.Fetch("2.0.0", "om-linux-amd64", dest); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Error(err)
	}
	if b, _ := os.ReadFile(dest); string(b) != "bin" {
		t.Errorf("replaced by %q", b)
	}
	if ents, _ := os.ReadDir(filepath.Dir(dest)); len(ents) != 1 {
		t.Errorf("left behind: %v", ents)
	}
	if err := s.Fetch("2.0.0", "om-plan9", dest); err == nil {
		t.Error("an unlisted file")
	}
}

func TestNewer(t *testing.T) {
	for _, c := range [][2]string{{"1.0.0", "1.0.0-rc.1"}, {"1.0.0-rc.2", "1.0.0-rc.1"}, {"1.0.0-rc.10", "1.0.0-rc.9"}, {"1.10.0", "1.9.9"}, {"1.0.1-rc.1", "1.0.0"}} {
		if !Newer(c[0], c[1]) || Newer(c[1], c[0]) {
			t.Errorf("%s should come after %s", c[0], c[1])
		}
	}
	if Newer("1.0.0", "1.0.0") {
		t.Error("equal")
	}
}
