// Package release downloads om's published binaries and checks them against the release's SHA256SUMS.
package release

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	repo = "https://github.com/Chitakasa/om"
	api  = "https://api.github.com/repos/Chitakasa/om"
)

// Source is where releases come from. Base, when set (OM_RELEASE_URL), is a folder URL holding one release's files
// and a VERSION file.
type Source struct {
	Base string
	Get  func(url string) (io.ReadCloser, error)
}

// New is the real source.
func New(base string) Source {
	client := &http.Client{Timeout: 10 * time.Minute}
	return Source{Base: strings.TrimRight(base, "/"), Get: func(url string) (io.ReadCloser, error) {
		r, err := client.Get(url)
		if err != nil {
			return nil, err
		}
		if r.StatusCode != http.StatusOK {
			r.Body.Close()
			return nil, fmt.Errorf("%s: %s", url, r.Status)
		}
		return r.Body, nil
	}}
}

func (s Source) read(url string) ([]byte, error) {
	body, err := s.Get(url)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	return io.ReadAll(io.LimitReader(body, 1<<20))
}

// Latest is the newest published version; with pre, pre-releases count too.
func (s Source) Latest(pre bool) (string, error) {
	if s.Base != "" {
		b, err := s.read(s.Base + "/VERSION")
		return strings.TrimPrefix(strings.TrimSpace(string(b)), "v"), err
	}
	url := api + "/releases/latest"
	if pre {
		url = api + "/releases?per_page=1"
	}
	b, err := s.read(url)
	if err != nil {
		return "", err
	}
	type rel struct {
		Tag string `json:"tag_name"`
	}
	var one rel
	if pre {
		var list []rel
		if err := json.Unmarshal(b, &list); err != nil {
			return "", err
		}
		if len(list) > 0 {
			one = list[0]
		}
	} else if err := json.Unmarshal(b, &one); err != nil {
		return "", err
	}
	if one.Tag == "" {
		return "", fmt.Errorf("no release is published yet")
	}
	return strings.TrimPrefix(one.Tag, "v"), nil
}

func (s Source) base(version string) string {
	if s.Base != "" {
		return s.Base
	}
	return repo + "/releases/download/v" + version
}

// Sum is the SHA-256 the release version lists for its file name.
func (s Source) Sum(version, name string) (string, error) {
	sums, err := s.read(s.base(version) + "/SHA256SUMS")
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(sums), "\n") {
		if f := strings.Fields(line); len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			return strings.ToLower(f[0]), nil
		}
	}
	return "", fmt.Errorf("the release's SHA256SUMS does not list %s", name)
}

// FileSum is the SHA-256 of a file.
func FileSum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Fetch downloads the file name of the release version to dest, only if its SHA-256 matches the release's list.
func (s Source) Fetch(version, name, dest string) error {
	want, err := s.Sum(version, name)
	if err != nil {
		return err
	}
	body, err := s.Get(s.base(version) + "/" + name)
	if err != nil {
		return err
	}
	defer body.Close()
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".om-download-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(tmp, h), body)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != want {
		return fmt.Errorf("checksum mismatch for %s: not installing it", name)
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dest)
}

// Newer reports whether version a comes after b (semantic versions; a pre-release comes before its release).
func Newer(a, b string) bool {
	an, ap, _ := strings.Cut(a, "-")
	bn, bp, _ := strings.Cut(b, "-")
	if c := compare(an, bn); c != 0 {
		return c > 0
	}
	if ap == "" || bp == "" {
		return ap == "" && bp != ""
	}
	return compare(ap, bp) > 0
}

// compare orders dot-separated versions, numbers by value.
func compare(a, b string) int {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(x) && i < len(y); i++ {
		n, errN := strconv.Atoi(x[i])
		m, errM := strconv.Atoi(y[i])
		switch {
		case errN == nil && errM == nil && n != m:
			return n - m
		case (errN != nil || errM != nil) && x[i] != y[i]:
			return strings.Compare(x[i], y[i])
		}
	}
	return len(x) - len(y)
}
