package dashboard

// The wallpaper picker: the wallpapers folder browsed folder by folder, or flattened, and the user's favorites. A
// request names a path inside that folder and nothing else: relative, no "..", nothing hidden, and what it resolves to
// (symlinks followed) must still be inside.

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Chitakasa/om/internal/py"
)

const (
	browsePictures = 2000  // most pictures one answer lists
	browseEntries  = 20000 // most files and folders one flattened walk looks at
	browseDepth    = 6
	maxFavorites   = 500
)

var favoritesMu sync.Mutex

func cleanRel(rel string) (string, bool) {
	if rel == "" {
		return "", true
	}
	if strings.ContainsAny(rel, "\\\x00") {
		return "", false
	}
	for _, part := range strings.Split(rel, "/") {
		if part == "" || strings.HasPrefix(part, ".") { // a leading, trailing or double slash, "..", ".hidden"
			return "", false
		}
	}
	return rel, true
}

// within is the real path of rel in the wallpapers folder, or "".
func (s *Server) within(rel string) string {
	rel, ok := cleanRel(rel)
	if !ok {
		return ""
	}
	root := realpath(s.C.WallpapersDir)
	real := realpath(filepath.Join(s.C.WallpapersDir, filepath.FromSlash(rel)))
	if real != root && !strings.HasPrefix(real, root+string(filepath.Separator)) {
		return ""
	}
	return real
}

// picture is one listed picture, or nil when rel is not a picture inside the folder.
func (s *Server) picture(rel string) *py.Object {
	real := s.within(rel)
	if rel == "" || real == "" || !imageExts[strings.ToLower(path.Ext(rel))] {
		return nil
	}
	st, err := os.Stat(real)
	if err != nil || !st.Mode().IsRegular() || !strings.HasPrefix(DetectImageMime(real), "image/") {
		return nil
	}
	return obj("name", rel, "time", st.ModTime().Unix())
}

// browse lists dir: its folders and pictures, or with flat the pictures of every folder below it.
func (s *Server) browse(dir string, flat bool) (*py.Object, bool) {
	if s.within(dir) == "" {
		return nil, false
	}
	folders, pictures := []any{}, []any{}
	seen, truncated := 0, false
	var walk func(rel string, depth int) bool
	walk = func(rel string, depth int) bool {
		ents, err := os.ReadDir(s.within(rel)) // sorted by name
		if err != nil {
			return rel != dir
		}
		for _, e := range ents {
			if strings.HasPrefix(e.Name(), ".") {
				continue
			}
			child := path.Join(rel, e.Name())
			if seen++; seen > browseEntries || len(pictures) >= browsePictures {
				truncated = true
				return true
			}
			switch {
			case e.IsDir() && !flat: // a link to a folder is not a folder here: the walk never follows one
				folders = append(folders, e.Name())
			case e.IsDir() && depth < browseDepth:
				walk(child, depth+1)
			case !e.IsDir():
				if p := s.picture(child); p != nil {
					pictures = append(pictures, p)
				}
			}
		}
		return true
	}
	if !walk(dir, 0) {
		return nil, false
	}
	favorites := []any{}
	for _, name := range s.favorites() {
		if p := s.picture(name); p != nil {
			favorites = append(favorites, p)
		}
	}
	return obj("dir", dir, "home", s.startFolder(), "folders", folders, "pictures", pictures, "favorites", favorites, "truncated", truncated), true
}

// The folder the picker opens at: the one the user set from the dashboard, while it is still there, else the top.
func (s *Server) startFile() string { return filepath.Join(s.C.DataDir, "wallpaper_folder") }

func (s *Server) isFolder(rel string) bool {
	real := s.within(rel)
	if real == "" {
		return false
	}
	st, err := os.Stat(real)
	return err == nil && st.IsDir()
}

func (s *Server) startFolder() string {
	b, err := os.ReadFile(s.startFile())
	if err != nil || !s.isFolder(string(b)) {
		return ""
	}
	return string(b)
}

func (s *Server) setStartFolder(rel string) error {
	if err := os.MkdirAll(s.C.DataDir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(s.startFile(), []byte(rel), 0o600)
}

func (q *req) startAt(d *py.Object) {
	v, _ := d.Get("dir")
	rel, ok := v.(string)
	if !ok || !q.s.isFolder(rel) {
		q.json(404, obj("error", "No such folder in the wallpapers folder"), "")
		return
	}
	if err := q.s.setStartFolder(rel); err != nil {
		q.json(400, obj("error", err.Error()), "")
		return
	}
	q.json(200, obj("success", true), "")
}

// Favorites are kept with om's own data, one list per user, not in the pictures folder (mounted read-only).
func (s *Server) favoritesFile() string {
	return filepath.Join(s.C.DataDir, "wallpaper_favorites.json")
}

func (s *Server) favorites() []string {
	var out []string
	if b, err := os.ReadFile(s.favoritesFile()); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

func (s *Server) setFavorite(name string, on bool) error {
	favoritesMu.Lock()
	defer favoritesMu.Unlock()
	list := []string{}
	for _, f := range s.favorites() {
		if f != name {
			list = append(list, f)
		}
	}
	if on && len(list) < maxFavorites {
		list = append(list, name)
	}
	b, err := json.Marshal(list)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.C.DataDir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(s.favoritesFile()+".tmp", b, 0o600); err != nil {
		return err
	}
	return os.Rename(s.favoritesFile()+".tmp", s.favoritesFile())
}

func (q *req) favorite(d *py.Object) {
	name, _ := d.Get("name")
	on, _ := d.Get("on")
	rel, _ := name.(string)
	// removing is allowed for a picture that is gone, so a list never keeps what cannot be cleared
	if _, ok := cleanRel(rel); !ok || rel == "" || (py.Truthy(on) && q.s.picture(rel) == nil) {
		q.json(404, obj("error", "No such picture in the wallpapers folder"), "")
		return
	}
	if err := q.s.setFavorite(rel, py.Truthy(on)); err != nil {
		q.json(400, obj("error", err.Error()), "")
		return
	}
	q.json(200, obj("success", true), "")
}
