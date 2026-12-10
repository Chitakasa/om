package dashboard

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/py"
)

func pickerServer(t *testing.T) *Server {
	t.Helper()
	root, outside := t.TempDir(), t.TempDir()
	write := func(p string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte("\x89PNG\r\n\x1a\nx"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{"top.png", "nature/hill.png", "nature/sea/wave.jpg", ".hidden/no.png", "notes.txt"} {
		write(filepath.Join(root, p))
	}
	write(filepath.Join(outside, "private.png"))
	_ = os.Symlink(outside, filepath.Join(root, "way-out"))
	_ = os.Symlink(filepath.Join(outside, "private.png"), filepath.Join(root, "link.png"))
	return &Server{C: Config{WallpapersDir: root, DataDir: t.TempDir()}}
}

func listing(t *testing.T, s *Server, dir string, flat bool) string {
	t.Helper()
	l, ok := s.browse(dir, flat)
	if !ok {
		return ""
	}
	return string(py.DumpsCompact(l))
}

func TestPickerBrowsesAndFlattensTheWallpapersFolderOnly(t *testing.T) {
	s := pickerServer(t)
	top, nature, all := listing(t, s, "", false), listing(t, s, "nature", false), listing(t, s, "", true)
	for _, want := range []string{"top.png", "nature"} {
		if !strings.Contains(top, want) {
			t.Errorf("top lacks %s: %s", want, top)
		}
	}
	if !strings.Contains(nature, "nature/hill.png") || !strings.Contains(nature, "sea") || strings.Contains(nature, "wave") {
		t.Errorf("nature: %s", nature)
	}
	if !strings.Contains(all, "nature/sea/wave.jpg") || strings.Contains(all, "notes.txt") {
		t.Errorf("flat: %s", all)
	}
	for _, l := range []string{top, all} {
		for _, no := range []string{"private", "link.png", ".hidden", "no.png"} {
			if strings.Contains(l, no) {
				t.Errorf("lists %s: %s", no, l)
			}
		}
	}
	for _, dir := range []string{"..", "../..", "nature/../..", "/etc", "way-out", ".hidden", "nature/", `nature\..`, "gone"} {
		if l := listing(t, s, dir, true); l != "" {
			t.Errorf("browsed %q: %s", dir, l)
		}
	}
	if s.resolveHostPath("nature/sea/wave.jpg") == "" {
		t.Error("a picture in a subfolder cannot be chosen")
	}
	for _, p := range []string{"way-out/private.png", "nature/../../private.png", "link.png"} {
		if got := s.resolveHostPath(p); got != "" {
			t.Errorf("%q resolved to %s", p, got)
		}
	}
}

func TestPickerFavorites(t *testing.T) {
	s := pickerServer(t)
	if err := s.setFavorite("nature/hill.png", true); err != nil {
		t.Fatal(err)
	}
	s.setFavorite("nature/hill.png", true)
	if f := s.favorites(); len(f) != 1 {
		t.Fatalf("favorites %v", f)
	}
	if l := listing(t, s, "", false); !strings.Contains(l, "nature/hill.png") {
		t.Errorf("a favorite is not listed from the top folder: %s", l)
	}
	// a deleted picture drops out of the listing and can still be removed
	os.Remove(filepath.Join(s.C.WallpapersDir, "nature", "hill.png"))
	if l := listing(t, s, "", false); strings.Contains(l, "hill") {
		t.Errorf("lists a deleted favorite: %s", l)
	}
	s.setFavorite("nature/hill.png", false)
	if f := s.favorites(); len(f) != 0 {
		t.Errorf("favorites %v", f)
	}
}

func TestPickerStartFolder(t *testing.T) {
	s := pickerServer(t)
	if s.startFolder() != "" {
		t.Error("a start folder before one was set")
	}
	if err := s.setStartFolder("nature/sea"); err != nil {
		t.Fatal(err)
	}
	if got := s.startFolder(); got != "nature/sea" {
		t.Errorf("start %q", got)
	}
	for _, no := range []string{"way-out", "..", "top.png", "gone"} {
		if s.isFolder(no) {
			t.Errorf("%q accepted as a folder", no)
		}
	}
	// removed since: the picker opens at the top again
	os.RemoveAll(filepath.Join(s.C.WallpapersDir, "nature"))
	if got := s.startFolder(); got != "" {
		t.Errorf("start %q for a folder that is gone", got)
	}
}

// Only pictures leave the folder: not a document by its path, not one renamed to look like a picture.
func TestPickerServesAndListsPicturesOnly(t *testing.T) {
	s := pickerServer(t)
	s.C.Registry = filepath.Join(s.C.DataDir, "registry.json")
	os.WriteFile(filepath.Join(s.C.WallpapersDir, "nature", "diary.txt"), []byte("private"), 0o644)
	os.WriteFile(filepath.Join(s.C.WallpapersDir, "nature", "fake.png"), []byte("private"), 0o644)
	os.WriteFile(filepath.Join(s.C.WallpapersDir, "nature", "moving.gif"), []byte("GIF89a......"), 0o644)
	all := listing(t, s, "", true)
	if !strings.Contains(all, "moving.gif") || strings.Contains(all, "fake.png") || strings.Contains(all, "diary") {
		t.Errorf("listed: %s", all)
	}
	for path, want := range map[string]int{"nature/diary.txt": 404, "nature/fake.png": 404, "nature/moving.gif": 200, "nature/hill.png": 200} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "http://localhost/api/wallpaper/preview_host?path="+path, nil)
		s.Handler().ServeHTTP(w, r)
		if w.Code != want || (want == 404 && strings.Contains(w.Body.String(), "private")) {
			t.Errorf("%s: %d %q", path, w.Code, w.Body.String())
		}
	}
}
