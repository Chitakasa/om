// Package localui is the server behind `om ui`: a control panel for the user at this machine, started on demand and
// gone when it ends (no daemon, no container). It listens on loopback only and holds no logic of its own: every view
// and every button runs the om program as a child process, in the workspace's folder, exactly as the user would type
// it, and streams what it prints.
//
// Anything on this machine can open a loopback port, and so can a web page in the user's browser, so every request
// is checked: loopback peer, a Host header of this server (DNS rebinding), a random per-session token in a custom
// header (a cross-origin page cannot send one without a CORS preflight, which is never granted), a same-origin Origin
// and Sec-Fetch-Site, GET everywhere but the one run endpoint (POST, JSON). What can run is the CLI's own command
// table (Ops), each command classed: its arguments are checked against the table before they reach om, the risky
// ones need a typed confirmation the server checks itself, and nothing that needs sudo or a terminal is run from
// here. The token travels in the URL fragment, which a browser never sends.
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
	"github.com/Chitakasa/om/internal/flow"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed web/*
var web embed.FS

// Runner runs argv in dir with stdin (nil: nothing to read) and its output (stdout and stderr) going to w, until it
// ends or ctx is done, and returns its exit code.
type Runner func(ctx context.Context, dir string, argv []string, stdin io.Reader, w io.Writer) int

var (
	wsRE      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	serviceRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
)

const (
	maxOutput  = 256 << 10
	maxBody    = 32 << 10
	maxLogs    = 8
	maxReads   = 8
	maxWatch   = 2
	actionTime = 15 * time.Minute
	logsTime   = 30 * time.Minute
	readTime   = 2 * time.Minute
)

// Server is one `om ui` session.
type Server struct {
	Om     string // the om program
	Engine string // the container engine's command, for live CPU and memory and container events
	Run    Runner
	Ops    []Op // what the panel can run: the CLI's command table, classed
	// Flows are the CLI's question flows (om add); FlowCheck and FlowSuggest are its checks and image suggestions.
	Flows       []flow.Flow
	FlowCheck   func(dir, check, value string, ans flow.Answers) string
	FlowSuggest func(source, value string) (map[string]string, error)
	// Idle ends the session after this long without a request while nothing is streaming (default 30 minutes).
	Idle time.Duration

	token  string
	host   string // the listener's address, "127.0.0.1:port"
	mu     sync.Mutex
	seen   time.Time
	active atomic.Int32
	busy   sync.Mutex // one change at a time
	logs   chan struct{}
	reads  chan struct{}
	watch  chan struct{}
	ops    map[string]Op

	cmu      sync.Mutex
	consoles map[string]*console
	smu      sync.Mutex
	stageDir string // this session's pasted compose files, removed when it ends
	stages   int

	// Machines are the user's other machines; Tunnel opens one's panel here (until ctx ends) and answers its address.
	Machines []Machine
	Tunnel   func(ctx context.Context, m Machine) (string, error)
	tmu      sync.Mutex
	tunnels  map[string]string
	opening  sync.Mutex
	base     context.Context // this session: tunnels end with it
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
	defer s.cleanup()
	base, endTunnels := context.WithCancel(context.Background())
	s.base = base
	defer endTunnels() // the tunnels to other machines end with this session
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
		s.reads = make(chan struct{}, maxReads)
		s.watch = make(chan struct{}, maxWatch)
		s.consoles = map[string]*console{}
		s.tunnels = map[string]string{}
		s.ops = map[string]Op{}
		for _, op := range s.Ops {
			s.ops[op.Key] = op
		}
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
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("GET /api/commands", s.api(func(w http.ResponseWriter, r *http.Request) { writeJSON(w, s.Ops) }))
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
	mux.HandleFunc("GET /api/events", s.api(s.events))
	mux.HandleFunc("GET /api/backups/{id}", s.api(func(w http.ResponseWriter, r *http.Request) {
		dir := s.workspaceDir(r, r.PathValue("id"))
		if dir == "" {
			http.NotFound(w, r)
			return
		}
		s.jsonOf(w, r, dir, "backup", "list", "--json")
	}))
	mux.HandleFunc("GET /api/logs/{ws}/{svc}", s.api(s.logsOf))
	mux.HandleFunc("POST /api/run", s.api(s.runOp))
	s.flowRoutes(mux)
	mux.HandleFunc("POST /api/console", s.api(s.consoleStart))
	mux.HandleFunc("POST /api/console/{id}", s.api(s.consoleInput))
	mux.HandleFunc("GET /api/inspect/{ws}/{svc}", s.api(s.inspect))
	mux.HandleFunc("GET /api/files/{ws}", s.api(s.files))
	mux.HandleFunc("GET /api/file/{ws}", s.api(s.fileRead))
	mux.HandleFunc("POST /api/file", s.api(s.fileSave))
	mux.HandleFunc("POST /api/stage", s.api(s.stage))
	mux.HandleFunc("GET /api/resources", s.api(s.resources))
	mux.HandleFunc("GET /api/machines", s.api(s.machines))
	mux.HandleFunc("POST /api/machine", s.api(s.openMachine))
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
		if r.Method != http.MethodGet && !(r.Method == http.MethodPost && postPath(r.URL.Path)) {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// postPath: the only paths a POST may name (each takes JSON only).
func postPath(p string) bool {
	switch p {
	case "/api/run", "/api/console", "/api/file", "/api/stage", "/api/machine", "/api/flow/check", "/api/flow/suggest", "/api/flow/args":
		return true
	}
	return strings.HasPrefix(p, "/api/console/") && !strings.Contains(p[len("/api/console/"):], "/")
}

// hostOK accepts the listener's own address or localhost on its port: any other Host is a DNS-rebinding page.
// used keeps the session alive, except for a check the page made by itself while nobody was using it.
func (s *Server) used(r *http.Request) {
	if r.Header.Get("X-Om-Poll") == "" {
		s.touch()
	}
}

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
		s.used(r)
		next(w, r)
	}
}

// neutral is a folder that is no workspace, for the commands about the whole machine.
func neutral() string { return os.TempDir() }

func (s *Server) capture(r *http.Request, dir string, timeout time.Duration, argv ...string) (string, int) {
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	var b bytes.Buffer
	code := s.Run(ctx, dir, argv, nil, &capped{w: &b, left: maxOutput})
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

// stateEvents are the container events that change what the page shows (a health check's exec is not one).
var stateEvents = []string{"create", "start", "died", "stop", "remove", "pause", "unpause", "restart"}

// events streams "change" (at most once a second) while containers start, stop or go away, and "ping" now and then,
// until the page stops reading. It does not keep the session from idling out: an open page that nobody uses ends.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	if s.Engine == "" {
		http.Error(w, "no container engine", http.StatusNotFound)
		return
	}
	select {
	case s.watch <- struct{}{}:
		defer func() { <-s.watch }()
	default:
		http.Error(w, fmt.Sprintf("at most %d live views at a time", maxWatch), http.StatusTooManyRequests)
		return
	}
	argv := []string{s.Engine, "events", "--format", "json"}
	for _, e := range stateEvents {
		argv = append(argv, "--filter", "event="+e)
	}
	ctx, cancel := context.WithTimeout(r.Context(), logsTime)
	defer cancel()
	seen := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		s.Run(ctx, neutral(), argv, nil, &signal{ch: seen})
		close(done)
	}()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	fw := &flusher{w: w}
	if f, ok := w.(http.Flusher); ok {
		fw.f = f
	}
	io.WriteString(fw, "ready\n")
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	pending := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-done:
			io.WriteString(fw, "end\n")
			return
		case <-seen:
			pending = true
		case <-tick.C:
			if pending {
				pending = false
				io.WriteString(fw, "change\n")
			}
		case <-ping.C:
			io.WriteString(fw, "ping\n")
		}
	}
}

// signal turns lines of output into a wake-up, dropping the content.
type signal struct{ ch chan struct{} }

func (g *signal) Write(p []byte) (int, error) {
	if bytes.IndexByte(p, '\n') >= 0 {
		select {
		case g.ch <- struct{}{}:
		default:
		}
	}
	return len(p), nil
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
	s.stream(w, r, dir, logsTime, argv, nil)
}

// stream runs argv and sends its output as it comes, then a last line with the exit code. The child ends when the page
// stops reading (the request's context).
func (s *Server) stream(w http.ResponseWriter, r *http.Request, dir string, limit time.Duration, argv []string, stdin io.Reader) {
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
	code := s.Run(ctx, dir, argv, stdin, fw)
	s.used(r)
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
