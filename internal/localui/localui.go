// Package localui is the server behind `om ui`: a control panel for the user at this machine, started on demand and
// gone when it ends (no daemon, no container). It listens on loopback only and holds no logic of its own: every view
// and every button runs the om program as a child process, in the workspace's folder, exactly as the user would type
// it, and streams what it prints.
//
// Anything on this machine can open a loopback port, and so can a web page in the user's browser, so every request
// is checked: loopback peer, a Host header of this server (DNS rebinding), a random per-session token in a custom
// header (a cross-origin page cannot send one without a CORS preflight, which is never granted), a same-origin Origin
// and Sec-Fetch-Site, GET everywhere but the one action endpoint (POST, JSON). Actions come from a fixed table, their
// arguments are checked before they reach om, and the risky ones need a typed confirmation the server checks itself.
// Nothing that needs sudo is run from here. The token travels in the URL fragment, which a browser never sends.
package localui

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed web/*
var web embed.FS

// Runner runs argv in dir with its output (stdout and stderr) going to w, until it ends or ctx is done, and returns
// its exit code.
type Runner func(ctx context.Context, dir string, argv []string, w io.Writer) int

// View is one read-only report: a name, a title and the om command it shows.
type View struct {
	Name, Title string
	Args        []string
	JSON        bool // the output is the doctor's JSON, drawn as a table
}

// Views are the reports. There is no way to name another command: an unknown view is a 404.
var Views = []View{
	{"exposure", "Who can reach what", []string{"exposure"}, false},
	{"ports", "Ports", []string{"ports"}, false},
	{"firewall", "Firewall", []string{"firewall", "status"}, false},
	{"domains", "Public domains", []string{"public", "status"}, false},
	{"doctor", "Doctor (runs live probes)", []string{"doctor", "--json"}, true},
	{"version", "Version", []string{"version"}, false},
}

// Request is what the page posts to /api/action.
type Request struct {
	Action    string `json:"action"`
	Workspace string `json:"workspace"`
	Target    string `json:"target"`
	Key       string `json:"key"`
	Value     string `json:"value"`
	Confirm   string `json:"confirm"`
}

type action struct {
	workspace bool                              // runs in the workspace's folder
	argv      func(r Request) ([]string, error) // the om arguments, checked
	confirm   func(r Request) string            // the word the user must type ("" = none)
}

var (
	wsRE      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	serviceRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
	coreRE    = regexp.MustCompile(`^(om_)?[a-z][a-z_]{0,30}$`)
	keyRE     = regexp.MustCompile(`^OM_[A-Z0-9_]{1,40}$`)
	stampRE   = regexp.MustCompile(`^\d{8}T\d{6}Z$`)
)

func backupName(r Request) error {
	if !stampRE.MatchString(r.Value) {
		return errors.New("not a backup name")
	}
	return nil
}

func lifecycle(verb string) action {
	return action{workspace: true, argv: func(r Request) ([]string, error) {
		if r.Target == "" {
			return []string{verb}, nil
		}
		if !serviceRE.MatchString(r.Target) {
			return nil, errors.New("not a service name")
		}
		return []string{verb, r.Target}, nil
	}}
}

// Actions is every button of the page. Each one is an om command line, nothing else.
var Actions = map[string]action{
	"start":   lifecycle("start"),
	"stop":    lifecycle("stop"),
	"restart": lifecycle("restart"),
	"core.restart": {
		argv: func(r Request) ([]string, error) {
			if !coreRE.MatchString(r.Target) {
				return nil, errors.New("not a core container")
			}
			return []string{"core", "restart", r.Target}, nil
		},
		confirm: func(r Request) string { return r.Target },
	},
	"backup": {workspace: true, argv: func(Request) ([]string, error) { return []string{"backup", "now"}, nil }},
	"backup.verify": {workspace: true, argv: func(r Request) ([]string, error) {
		if err := backupName(r); err != nil {
			return nil, err
		}
		return []string{"backup", "verify", r.Value}, nil
	}},
	"restore": {
		workspace: true,
		argv: func(r Request) ([]string, error) {
			if err := backupName(r); err != nil {
				return nil, err
			}
			return []string{"restore", r.Value, "--yes"}, nil
		},
		confirm: func(r Request) string { return r.Workspace },
	},
	"domains.enable": {
		argv:    func(Request) ([]string, error) { return []string{"public", "enable"}, nil },
		confirm: func(Request) string { return "on" },
	},
	"domains.disable": {argv: func(Request) ([]string, error) { return []string{"public", "disable"}, nil }},
	"config.set": {argv: func(r Request) ([]string, error) {
		if !keyRE.MatchString(r.Key) {
			return nil, errors.New("not a setting name")
		}
		if len(r.Value) > 1024 || strings.ContainsFunc(r.Value, func(c rune) bool { return c < 32 || c == 127 }) {
			return nil, errors.New("a setting is one line of at most 1024 characters")
		}
		return []string{"config", "set", r.Key + "=" + r.Value}, nil
	}},
	"config.unset": {argv: func(r Request) ([]string, error) {
		if !keyRE.MatchString(r.Key) {
			return nil, errors.New("not a setting name")
		}
		return []string{"config", "unset", r.Key}, nil
	}},
}

const (
	maxOutput  = 256 << 10
	maxBody    = 8 << 10
	maxLogs    = 4
	actionTime = 15 * time.Minute
	logsTime   = 30 * time.Minute
	readTime   = 2 * time.Minute
)

// Server is one `om ui` session.
type Server struct {
	Om     string // the om program
	Engine string // the container engine's command, for live CPU and memory
	Run    Runner
	// Idle ends the session after this long without a request while nothing is streaming (default 30 minutes).
	Idle time.Duration

	token  string
	host   string // the listener's address, "127.0.0.1:port"
	mu     sync.Mutex
	seen   time.Time
	active atomic.Int32
	busy   sync.Mutex // one action at a time
	logs   chan struct{}
}

// NewToken returns a random session token.
func NewToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// Listen opens the loopback listener (port "0": any free one) and sets the session token.
func (s *Server) Listen(port string) (net.Listener, string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		return nil, "", err
	}
	s.token = NewToken()
	s.host = ln.Addr().String()
	s.touch()
	return ln, "http://" + s.host + "/#" + s.token, nil
}

func (s *Server) touch() {
	s.mu.Lock()
	s.seen = time.Now()
	s.mu.Unlock()
}

// Serve answers requests until ctx ends or the session has been idle for Idle.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	idle := s.Idle
	if idle <= 0 {
		idle = 30 * time.Minute
	}
	srv := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return stop(srv)
		case <-tick.C:
			s.mu.Lock()
			quiet := time.Since(s.seen)
			s.mu.Unlock()
			if s.active.Load() == 0 && quiet > idle {
				return stop(srv)
			}
		case err := <-done:
			if errors.Is(err, http.ErrServerClosed) {
				return nil
			}
			return err
		}
	}
}

// stop lets requests end for a moment, then closes every connection: a stream's child process ends with it.
func stop(srv *http.Server) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		return srv.Close()
	}
	return nil
}

// Handler is the request handler (exported for tests).
func (s *Server) Handler() http.Handler {
	if s.logs == nil {
		s.logs = make(chan struct{}, maxLogs)
	}
	mux := http.NewServeMux()
	static := func(name, ctype string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			b, _ := web.ReadFile("web/" + name)
			w.Header().Set("Content-Type", ctype)
			w.Write(b)
		}
	}
	mux.HandleFunc("GET /{$}", static("index.html", "text/html; charset=utf-8"))
	mux.HandleFunc("GET /app.js", static("app.js", "text/javascript; charset=utf-8"))
	mux.HandleFunc("GET /app.css", static("app.css", "text/css; charset=utf-8"))
	mux.HandleFunc("GET /api/views", s.api(s.views))
	mux.HandleFunc("GET /api/view/{name}", s.api(s.view))
	mux.HandleFunc("GET /api/workspaces", s.api(func(w http.ResponseWriter, r *http.Request) {
		s.jsonOf(w, r, "", "list", "--json")
	}))
	mux.HandleFunc("GET /api/workspace/{id}", s.api(s.workspace))
	mux.HandleFunc("GET /api/core", s.api(func(w http.ResponseWriter, r *http.Request) {
		s.jsonOf(w, r, "", "status", "--json")
	}))
	mux.HandleFunc("GET /api/settings", s.api(func(w http.ResponseWriter, r *http.Request) {
		s.jsonOf(w, r, "", "config", "show", "--json")
	}))
	mux.HandleFunc("GET /api/stats", s.api(s.stats))
	mux.HandleFunc("GET /api/backups/{id}", s.api(func(w http.ResponseWriter, r *http.Request) {
		dir := s.workspaceDir(r, r.PathValue("id"))
		if dir == "" {
			http.NotFound(w, r)
			return
		}
		s.jsonOf(w, r, dir, "backup", "list", "--json")
	}))
	mux.HandleFunc("GET /api/logs/{ws}/{svc}", s.api(s.logsOf))
	mux.HandleFunc("POST /api/action", s.api(s.action))
	return s.guard(mux)
}

// guard is the check every request passes, page and API alike.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
		if host, _, err := net.SplitHostPort(r.RemoteAddr); err != nil || !net.ParseIP(host).IsLoopback() {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if !s.hostOK(r.Host) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet && !(r.Method == http.MethodPost && r.URL.Path == "/api/action") {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// hostOK accepts the listener's own address or localhost on its port: any other Host is a DNS-rebinding page.
func (s *Server) hostOK(host string) bool {
	_, port, err := net.SplitHostPort(s.host)
	if err != nil {
		return false
	}
	return host == s.host || host == "localhost:"+port
}

// api wraps a handler that needs the session token on top of the guard.
func (s *Server) api(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if f := r.Header.Get("Sec-Fetch-Site"); f != "" && f != "same-origin" && f != "none" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		got := r.Header.Get("X-Om-Token")
		if s.token == "" || subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		s.touch()
		next(w, r)
	}
}

// neutral is a folder that is no workspace, for the commands about the whole machine.
func neutral() string { return os.TempDir() }

func (s *Server) capture(r *http.Request, dir string, timeout time.Duration, argv ...string) (string, int) {
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	var b bytes.Buffer
	code := s.Run(ctx, dir, argv, &capped{w: &b, left: maxOutput})
	return b.String(), code
}

func (s *Server) om(r *http.Request, dir string, args ...string) (string, int) {
	if dir == "" {
		dir = neutral()
	}
	return s.capture(r, dir, readTime, append([]string{s.Om}, args...)...)
}

// jsonOf answers with an om command's JSON output, or 502 with what it printed when that is no JSON.
func (s *Server) jsonOf(w http.ResponseWriter, r *http.Request, dir string, args ...string) {
	out, _ := s.om(r, dir, args...)
	if !json.Valid([]byte(out)) {
		http.Error(w, strings.TrimSpace(out), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, out)
}

func (s *Server) views(w http.ResponseWriter, r *http.Request) {
	type v struct {
		Name  string `json:"name"`
		Title string `json:"title"`
		JSON  bool   `json:"json"`
	}
	out := []v{}
	for _, x := range Views {
		out = append(out, v{x.Name, x.Title, x.JSON})
	}
	writeJSON(w, out)
}

func (s *Server) view(w http.ResponseWriter, r *http.Request) {
	for _, v := range Views {
		if v.Name == r.PathValue("name") {
			out, code := s.om(r, "", v.Args...)
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("X-Om-Exit", strconv.Itoa(code))
			io.WriteString(w, out)
			return
		}
	}
	http.NotFound(w, r)
}

// workspaceDir is the folder of a registered workspace that still exists ("" if none).
func (s *Server) workspaceDir(r *http.Request, id string) string {
	if !wsRE.MatchString(id) {
		return ""
	}
	out, _ := s.om(r, "", "list", "--json")
	var list []struct {
		ID     string `json:"id"`
		Path   string `json:"path"`
		Exists bool   `json:"exists"`
	}
	if json.Unmarshal([]byte(out), &list) != nil {
		return ""
	}
	for _, x := range list {
		if x.ID == id && x.Exists && x.Path != "" {
			return x.Path
		}
	}
	return ""
}

// workspace answers {"status": om status --json, "routes": om routes --json} for one workspace.
func (s *Server) workspace(w http.ResponseWriter, r *http.Request) {
	dir := s.workspaceDir(r, r.PathValue("id"))
	if dir == "" {
		http.NotFound(w, r)
		return
	}
	st, _ := s.om(r, dir, "status", "--json")
	rt, _ := s.om(r, dir, "routes", "--json")
	if !json.Valid([]byte(st)) {
		http.Error(w, strings.TrimSpace(st), http.StatusBadGateway)
		return
	}
	if !json.Valid([]byte(rt)) {
		rt = "null"
	}
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, `{"status":`+st+`,"routes":`+rt+`}`)
}

// stats is the engine's one-shot CPU and memory figures, or [] when it has none.
func (s *Server) stats(w http.ResponseWriter, r *http.Request) {
	out := "[]"
	if s.Engine != "" {
		if o, code := s.capture(r, neutral(), 30*time.Second, s.Engine, "stats", "--no-stream", "--format", "json"); code == 0 && json.Valid([]byte(o)) {
			out = o
		}
	}
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, out)
}

// logsOf streams `om logs <svc>` from the workspace's folder (following with ?follow=1) until the page stops reading.
func (s *Server) logsOf(w http.ResponseWriter, r *http.Request) {
	svc := r.PathValue("svc")
	if !serviceRE.MatchString(svc) {
		http.NotFound(w, r)
		return
	}
	dir := s.workspaceDir(r, r.PathValue("ws"))
	if dir == "" {
		http.NotFound(w, r)
		return
	}
	select {
	case s.logs <- struct{}{}:
		defer func() { <-s.logs }()
	default:
		http.Error(w, fmt.Sprintf("at most %d log views at a time", maxLogs), http.StatusTooManyRequests)
		return
	}
	argv := []string{s.Om, "logs", svc, "-n", "200"}
	if r.URL.Query().Get("follow") == "1" {
		argv = append(argv, "-f")
	}
	s.stream(w, r, dir, logsTime, argv)
}

// action runs one button: a checked request from Actions, one at a time, its output streamed.
func (s *Server) action(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		http.Error(w, "JSON only", http.StatusUnsupportedMediaType)
		return
	}
	var req Request
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	a, ok := Actions[req.Action]
	if !ok {
		http.Error(w, "unknown action", http.StatusNotFound)
		return
	}
	args, err := a.argv(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if a.confirm != nil {
		if want := a.confirm(req); req.Confirm != want {
			http.Error(w, fmt.Sprintf("type %q to confirm", want), http.StatusPreconditionFailed)
			return
		}
	}
	dir := neutral()
	if a.workspace {
		if dir = s.workspaceDir(r, req.Workspace); dir == "" {
			http.Error(w, "no such workspace", http.StatusNotFound)
			return
		}
	}
	if !s.busy.TryLock() {
		http.Error(w, "another action is still running", http.StatusConflict)
		return
	}
	defer s.busy.Unlock()
	s.stream(w, r, dir, actionTime, append([]string{s.Om}, args...))
}

// stream runs argv and sends its output as it comes, then a last line with the exit code. The child ends when the page
// stops reading (the request's context).
func (s *Server) stream(w http.ResponseWriter, r *http.Request, dir string, limit time.Duration, argv []string) {
	s.active.Add(1)
	defer s.active.Add(-1)
	ctx, cancel := context.WithTimeout(r.Context(), limit)
	defer cancel()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	fw := &flusher{w: w}
	if f, ok := w.(http.Flusher); ok {
		fw.f = f
	}
	code := s.Run(ctx, dir, argv, fw)
	s.touch()
	fmt.Fprintf(fw, "\n[om exited with code %d]\n", code)
}

type flusher struct {
	mu sync.Mutex
	w  io.Writer
	f  http.Flusher
}

func (f *flusher) Write(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n, err := f.w.Write(p)
	if f.f != nil {
		f.f.Flush()
	}
	return n, err
}

// capped keeps the first left bytes and drops the rest (a command's output can be large).
type capped struct {
	w    io.Writer
	left int
}

func (c *capped) Write(p []byte) (int, error) {
	n := len(p)
	if c.left <= 0 {
		return n, nil
	}
	if len(p) > c.left {
		p = p[:c.left]
	}
	c.left -= len(p)
	_, err := c.w.Write(p)
	return n, err
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}
