package localui

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Chitakasa/om/internal/workspace"
)

// The operate endpoints: a console in a service (om shell, its input sent line by line), a service's details (the
// engine's inspect, reduced so no environment value leaves), the workspace's compose files (read, and saved only
// after `om check` passes on the new text), a staging folder for a pasted compose file, and the engine's images,
// volumes and networks (read-only).

const (
	maxConsoles = 2
	consoleTime = 60 * time.Minute
	maxLine     = 4096
	maxFile     = 256 << 10
	maxStages   = 20
)

type console struct {
	in     *io.PipeWriter
	cancel context.CancelFunc
}

// decodeJSON reads a small JSON request body with no unknown fields.
func decodeJSON(w http.ResponseWriter, r *http.Request, limit int64, v any) bool {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		http.Error(w, "JSON only", http.StatusUnsupportedMediaType)
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return false
	}
	return true
}

// consoleStart is POST /api/console {workspace, service}: `om shell <service>` with no terminal (the engine's
// `exec -i`, so a shell reads its commands from stdin), kept open until it ends, the page stops reading or an hour
// passes. The first line is "session <id>"; POST /api/console/<id> sends it a line.
func (s *Server) consoleStart(w http.ResponseWriter, r *http.Request) {
	var req struct{ Workspace, Service string }
	if !decodeJSON(w, r, maxBody, &req) {
		return
	}
	if !serviceRE.MatchString(req.Service) {
		http.Error(w, "not a service name", http.StatusBadRequest)
		return
	}
	dir := s.workspaceDir(r, req.Workspace)
	if dir == "" {
		http.Error(w, "no such workspace", http.StatusNotFound)
		return
	}
	pr, pw := io.Pipe()
	ctx, cancel := context.WithTimeout(r.Context(), consoleTime)
	defer cancel()
	id := NewToken()[:32]
	s.cmu.Lock()
	if len(s.consoles) >= maxConsoles {
		s.cmu.Unlock()
		http.Error(w, fmt.Sprintf("at most %d consoles at a time", maxConsoles), http.StatusTooManyRequests)
		return
	}
	s.consoles[id] = &console{in: pw, cancel: cancel}
	s.cmu.Unlock()
	defer func() {
		s.cmu.Lock()
		delete(s.consoles, id)
		s.cmu.Unlock()
		pw.Close()
	}()
	s.active.Add(1)
	defer s.active.Add(-1)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	fw := &flusher{w: w}
	if f, ok := w.(http.Flusher); ok {
		fw.f = f
	}
	fmt.Fprintf(fw, "session %s\n", id)
	code := s.Run(ctx, dir, []string{s.Om, "shell", req.Service}, pr, fw)
	s.touch()
	fmt.Fprintf(fw, "\n[om exited with code %d]\n", code)
}

// consoleInput is POST /api/console/<id> {line} (one line to the shell), {eof: true} (end its input) or
// {stop: true} (end it).
func (s *Server) consoleInput(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Line      string
		EOF, Stop bool
	}
	if !decodeJSON(w, r, maxBody, &req) {
		return
	}
	s.cmu.Lock()
	c := s.consoles[r.PathValue("id")]
	s.cmu.Unlock()
	if c == nil {
		http.Error(w, "no such console", http.StatusNotFound)
		return
	}
	switch {
	case req.Stop:
		c.cancel()
	case req.EOF:
		c.in.Close()
	default:
		if len(req.Line) > maxLine || strings.ContainsFunc(req.Line, func(r rune) bool { return (r < 32 && r != '\t') || r == 127 }) {
			http.Error(w, fmt.Sprintf("one line of at most %d characters", maxLine), http.StatusBadRequest)
			return
		}
		done := make(chan error, 1)
		go func() { _, err := io.WriteString(c.in, req.Line+"\n"); done <- err }()
		select {
		case err := <-done:
			if err != nil {
				http.Error(w, "the console has ended", http.StatusGone)
				return
			}
		case <-time.After(5 * time.Second):
			http.Error(w, "the console is not reading", http.StatusServiceUnavailable)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// containersOf are the containers of one service of a workspace, from `om status --json` in its folder.
func (s *Server) containersOf(r *http.Request, dir, svc string) []string {
	out, _ := s.om(r, dir, "status", "--json")
	var st struct {
		Workspace struct {
			Services []struct {
				Service    string            `json:"service"`
				Containers map[string]string `json:"containers"`
			} `json:"services"`
		} `json:"workspace"`
	}
	if json.Unmarshal([]byte(out), &st) != nil {
		return nil
	}
	var names []string
	for _, x := range st.Workspace.Services {
		if x.Service == svc {
			for n := range x.Containers {
				names = append(names, n)
			}
		}
	}
	sort.Strings(names)
	return names
}

func dig(m any, keys ...string) any {
	for _, k := range keys {
		mm, ok := m.(map[string]any)
		if !ok {
			return nil
		}
		m = mm[k]
	}
	return m
}

// Detail is what the panel shows of one container: no environment value, only the variables' names.
type Detail struct {
	Name     string            `json:"name"`
	Image    any               `json:"image"`
	ImageID  any               `json:"image_id"`
	Created  any               `json:"created"`
	State    any               `json:"state"`
	Started  any               `json:"started"`
	Restarts any               `json:"restarts"`
	Health   any               `json:"health"`
	User     any               `json:"user"`
	Command  any               `json:"command"`
	ReadOnly any               `json:"read_only"`
	CapAdd   any               `json:"cap_add"`
	CapDrop  any               `json:"cap_drop"`
	Security any               `json:"security_opt"`
	Memory   any               `json:"memory"`
	CPUs     any               `json:"nano_cpus"`
	Pids     any               `json:"pids_limit"`
	Mounts   []map[string]any  `json:"mounts"`
	Networks []string          `json:"networks"`
	EnvNames []string          `json:"env_names"`
	Labels   map[string]string `json:"labels"`
}

func reduce(c map[string]any) Detail {
	d := Detail{Name: strings.TrimPrefix(fmt.Sprint(c["Name"]), "/"), Image: dig(c, "Config", "Image"), ImageID: c["Image"], Created: c["Created"],
		State: dig(c, "State", "Status"), Started: dig(c, "State", "StartedAt"), Restarts: c["RestartCount"], Health: dig(c, "State", "Health", "Status"),
		User: dig(c, "Config", "User"), Command: dig(c, "Config", "Cmd"), ReadOnly: dig(c, "HostConfig", "ReadonlyRootfs"),
		CapAdd: dig(c, "HostConfig", "CapAdd"), CapDrop: dig(c, "HostConfig", "CapDrop"), Security: dig(c, "HostConfig", "SecurityOpt"),
		Memory: dig(c, "HostConfig", "Memory"), CPUs: dig(c, "HostConfig", "NanoCpus"), Pids: dig(c, "HostConfig", "PidsLimit"),
		Mounts: []map[string]any{}, Networks: []string{}, EnvNames: []string{}, Labels: map[string]string{}}
	if d.Health == nil {
		d.Health = dig(c, "State", "Healthcheck", "Status")
	}
	if ms, ok := c["Mounts"].([]any); ok {
		for _, m := range ms {
			if mm, ok := m.(map[string]any); ok {
				d.Mounts = append(d.Mounts, map[string]any{"type": mm["Type"], "name": mm["Name"], "source": mm["Source"], "destination": mm["Destination"], "rw": mm["RW"]})
			}
		}
	}
	if ns, ok := dig(c, "NetworkSettings", "Networks").(map[string]any); ok {
		for n := range ns {
			d.Networks = append(d.Networks, n)
		}
		sort.Strings(d.Networks)
	}
	if env, ok := dig(c, "Config", "Env").([]any); ok {
		for _, e := range env {
			name, _, _ := strings.Cut(fmt.Sprint(e), "=")
			d.EnvNames = append(d.EnvNames, name)
		}
		sort.Strings(d.EnvNames)
	}
	if ls, ok := dig(c, "Config", "Labels").(map[string]any); ok {
		for k, v := range ls {
			d.Labels[k] = fmt.Sprint(v)
		}
	}
	return d
}

// inspect is GET /api/inspect/<ws>/<svc>: the service's containers as the engine sees them, reduced to Detail.
func (s *Server) inspect(w http.ResponseWriter, r *http.Request) {
	svc := r.PathValue("svc")
	dir := s.workspaceDir(r, r.PathValue("ws"))
	if !serviceRE.MatchString(svc) || dir == "" || s.Engine == "" {
		http.NotFound(w, r)
		return
	}
	names := s.containersOf(r, dir, svc)
	if len(names) == 0 {
		http.Error(w, "this service has no container yet: start it first", http.StatusNotFound)
		return
	}
	out, code := s.capture(r, neutral(), 30*time.Second, append([]string{s.Engine, "inspect"}, names...)...)
	var raw []map[string]any
	if code != 0 || json.Unmarshal([]byte(out), &raw) != nil {
		http.Error(w, strings.TrimSpace(out), http.StatusBadGateway)
		return
	}
	details := []Detail{}
	for _, c := range raw {
		details = append(details, reduce(c))
	}
	writeJSON(w, details)
}

// composeFiles are a workspace's compose files, as om finds them, relative to its folder with forward slashes.
func composeFiles(root string) []string {
	var out []string
	for _, p := range workspace.DiscoverComposeDirs(root, "") {
		if f, ok := workspace.FindComposeFile(p.Dir); ok {
			if rel, err := filepath.Rel(root, f); err == nil {
				out = append(out, filepath.ToSlash(rel))
			}
		}
	}
	return out
}

// composeFile resolves a path the page names to one of the workspace's compose files ("" if it is not one).
func composeFile(root, rel string) string {
	for _, f := range composeFiles(root) {
		if f == rel {
			return filepath.Join(root, filepath.FromSlash(f))
		}
	}
	return ""
}

func hashOf(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

// files is GET /api/files/<ws>: the compose files the editor may open.
func (s *Server) files(w http.ResponseWriter, r *http.Request) {
	dir := s.workspaceDir(r, r.PathValue("ws"))
	if dir == "" {
		http.NotFound(w, r)
		return
	}
	list := composeFiles(dir)
	if list == nil {
		list = []string{}
	}
	writeJSON(w, list)
}

// fileRead is GET /api/file/<ws>?path=<one of files>: its text and a hash the save must quote back.
func (s *Server) fileRead(w http.ResponseWriter, r *http.Request) {
	dir := s.workspaceDir(r, r.PathValue("ws"))
	f := ""
	if dir != "" {
		f = composeFile(dir, r.URL.Query().Get("path"))
	}
	if f == "" {
		http.NotFound(w, r)
		return
	}
	b, err := os.ReadFile(f)
	if err != nil || len(b) > maxFile {
		http.Error(w, "cannot read this file", http.StatusBadGateway)
		return
	}
	writeJSON(w, map[string]string{"path": r.URL.Query().Get("path"), "content": string(b), "hash": hashOf(b)})
}

// fileSave is POST /api/file {workspace, path, content, hash, save}: the new text is written beside the file and
// checked there with `om check` (so its relative paths mean the same); with save, and only when the check passes and
// the file is still the one the page read (hash), it replaces the file. The answer is {ok, saved, output}.
func (s *Server) fileSave(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Workspace, Path, Content, Hash string
		Save                           bool
	}
	if !decodeJSON(w, r, maxFile+maxBody, &req) {
		return
	}
	dir := s.workspaceDir(r, req.Workspace)
	f := ""
	if dir != "" {
		f = composeFile(dir, req.Path)
	}
	if f == "" {
		http.Error(w, "not one of this workspace's compose files", http.StatusNotFound)
		return
	}
	if len(req.Content) > maxFile || !utf8.ValidString(req.Content) || strings.ContainsRune(req.Content, 0) {
		http.Error(w, fmt.Sprintf("a compose file is UTF-8 text of at most %d bytes", maxFile), http.StatusBadRequest)
		return
	}
	if req.Save {
		if !s.busy.TryLock() {
			http.Error(w, "another action is still running", http.StatusConflict)
			return
		}
		defer s.busy.Unlock()
	}
	old, err := os.ReadFile(f)
	if err != nil {
		http.Error(w, "cannot read this file", http.StatusBadGateway)
		return
	}
	if req.Save && hashOf(old) != req.Hash {
		http.Error(w, "the file changed since you opened it: open it again", http.StatusConflict)
		return
	}
	st, _ := os.Stat(f)
	cand, err := os.CreateTemp(filepath.Dir(f), ".om-ui-check-*.yml")
	if err != nil {
		http.Error(w, "cannot write beside the file", http.StatusBadGateway)
		return
	}
	defer os.Remove(cand.Name())
	_, err = cand.WriteString(req.Content)
	if cerr := cand.Close(); err == nil {
		err = cerr
	}
	if err == nil && st != nil {
		err = os.Chmod(cand.Name(), st.Mode().Perm())
	}
	if err != nil {
		http.Error(w, "cannot write beside the file", http.StatusBadGateway)
		return
	}
	out, code := s.capture(r, dir, readTime, s.Om, "check", cand.Name())
	out = strings.ReplaceAll(out, cand.Name(), f)
	res := map[string]any{"ok": code == 0, "saved": false, "output": out}
	if req.Save && code == 0 {
		if err := os.Rename(cand.Name(), f); err != nil {
			http.Error(w, "cannot replace the file: "+err.Error(), http.StatusBadGateway)
			return
		}
		res["saved"] = true
	}
	writeJSON(w, res)
}

// stage is POST /api/stage {content}: a pasted compose file, written to a private folder of this session (removed
// when it ends), so `om check` and `om add --from` can read it. It answers {path} (the folder).
func (s *Server) stage(w http.ResponseWriter, r *http.Request) {
	var req struct{ Content string }
	if !decodeJSON(w, r, maxFile+maxBody, &req) {
		return
	}
	if req.Content == "" || len(req.Content) > maxFile || !utf8.ValidString(req.Content) || strings.ContainsRune(req.Content, 0) {
		http.Error(w, fmt.Sprintf("a compose file is UTF-8 text of at most %d bytes", maxFile), http.StatusBadRequest)
		return
	}
	s.smu.Lock()
	defer s.smu.Unlock()
	if s.stages >= maxStages {
		http.Error(w, "too many pasted files in this session", http.StatusTooManyRequests)
		return
	}
	if s.stageDir == "" {
		d, err := os.MkdirTemp("", "om-ui-")
		if err != nil {
			http.Error(w, "cannot make a private folder", http.StatusBadGateway)
			return
		}
		s.stageDir = d
	}
	d, err := os.MkdirTemp(s.stageDir, "paste-")
	if err == nil {
		err = os.WriteFile(filepath.Join(d, "compose.yml"), []byte(req.Content), 0o600)
	}
	if err != nil {
		http.Error(w, "cannot write the pasted file", http.StatusBadGateway)
		return
	}
	s.stages++
	writeJSON(w, map[string]string{"path": d})
}

// cleanup removes what this session staged.
func (s *Server) cleanup() {
	s.smu.Lock()
	defer s.smu.Unlock()
	if s.stageDir != "" {
		os.RemoveAll(s.stageDir)
		s.stageDir = ""
	}
}

// resources is GET /api/resources: the engine's images, volumes and networks, as it lists them.
func (s *Server) resources(w http.ResponseWriter, r *http.Request) {
	res := map[string]json.RawMessage{"images": json.RawMessage("[]"), "volumes": json.RawMessage("[]"), "networks": json.RawMessage("[]")}
	if s.Engine != "" {
		for key, args := range map[string][]string{"images": {"images", "--format", "json"}, "volumes": {"volume", "ls", "--format", "json"}, "networks": {"network", "ls", "--format", "json"}} {
			if out, code := s.capture(r, neutral(), 30*time.Second, append([]string{s.Engine}, args...)...); code == 0 && json.Valid([]byte(out)) && strings.TrimSpace(out) != "" {
				res[key] = json.RawMessage(out)
			}
		}
	}
	writeJSON(w, res)
}
