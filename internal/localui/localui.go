// Package localui is the server behind `om ui`: a control page for the user at this machine, started on demand and
// gone when it ends (no daemon, no container). It listens on loopback only and shows the output of read-only om
// commands; it holds no logic of its own (the program runs the same commands in-process, through Run).
//
// Anything on this machine can open a loopback port, and so can a web page in the user's browser, so every request
// is checked: loopback peer, a Host header of this server (DNS rebinding), a random per-session token in a custom
// header (so a cross-origin page needs a CORS preflight, which is never granted), a same-origin Origin / Sec-Fetch-Site
// and nothing but GET. The token travels in the URL fragment, which the browser never sends anywhere.
package localui

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

//go:embed web/*
var web embed.FS

// View is one read-only page: a name, a title and the command it shows.
type View struct {
	Name, Title string
	Args        []string
	JSON        bool // the output is JSON the page can draw as a table
}

// Views is everything the page can ask for. There is no way to name another command: an unknown view is a 404.
var Views = []View{
	{"workspaces", "Workspaces", []string{"list"}, false},
	{"core", "Core", []string{"core", "status"}, false},
	{"domains", "Public domains", []string{"public", "status"}, false},
	{"exposure", "Who can reach what", []string{"exposure"}, false},
	{"ports", "Ports", []string{"ports"}, false},
	{"firewall", "Firewall", []string{"firewall", "status"}, false},
	{"doctor", "Doctor (runs live probes)", []string{"doctor", "--json"}, true},
	{"version", "Version", []string{"version"}, false},
}

const maxOutput = 256 << 10

// Server is one `om ui` session.
type Server struct {
	// Run executes an om command line and returns what it printed and its exit code.
	Run func(args []string) (out string, code int)
	// Idle ends the session after this long without a request to the API (default 30 minutes).
	Idle time.Duration

	token string
	host  string // the listener's address, "127.0.0.1:port"
	mu    sync.Mutex
	seen  time.Time
	runMu sync.Mutex
}

// NewToken returns a random session token.
func NewToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// Listen opens the loopback listener (port 0: any free one) and sets the session token.
func (s *Server) Listen(port string) (net.Listener, string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		return nil, "", err
	}
	s.token = NewToken()
	s.host = ln.Addr().String()
	s.seen = time.Now()
	return ln, "http://" + s.host + "/#" + s.token, nil
}

// Serve answers requests until ctx ends or the session has been idle for Idle.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	idle := s.Idle
	if idle <= 0 {
		idle = 30 * time.Minute
	}
	srv := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return s.shutdown(srv)
		case <-tick.C:
			s.mu.Lock()
			quiet := time.Since(s.seen)
			s.mu.Unlock()
			if quiet > idle {
				return s.shutdown(srv)
			}
		case err := <-done:
			if errors.Is(err, http.ErrServerClosed) {
				return nil
			}
			return err
		}
	}
}

func (s *Server) shutdown(srv *http.Server) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return srv.Shutdown(ctx)
}

// Handler is the request handler (exported for tests).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	static := func(name, ctype string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			b, _ := web.ReadFile("web/" + name)
			w.Header().Set("Content-Type", ctype)
			w.Write(b)
		}
	}
	mux.HandleFunc("/app.js", static("app.js", "text/javascript; charset=utf-8"))
	mux.HandleFunc("/app.css", static("app.css", "text/css; charset=utf-8"))
	mux.HandleFunc("/api/views", s.api(func(w http.ResponseWriter, r *http.Request) {
		var b strings.Builder
		b.WriteString("[")
		for i, v := range Views {
			if i > 0 {
				b.WriteString(",")
			}
			b.WriteString(`{"name":"` + v.Name + `","title":"` + v.Title + `","json":` + boolStr(v.JSON) + `}`)
		}
		b.WriteString("]")
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(b.String()))
	}))
	mux.HandleFunc("/api/view/", s.api(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/api/view/")
		for _, v := range Views {
			if v.Name != name {
				continue
			}
			s.runMu.Lock()
			out, code := s.Run(append([]string{}, v.Args...))
			s.runMu.Unlock()
			if len(out) > maxOutput {
				out = out[:maxOutput] + "\n… (output cut)\n"
			}
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			if code != 0 {
				w.Header().Set("X-Om-Exit", itoa(code))
			}
			w.Write([]byte(out))
			return
		}
		http.NotFound(w, r)
	}))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		b, _ := web.ReadFile("web/index.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(b)
	})
	return s.guard(mux)
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var d []byte
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		d = append([]byte{byte('0' + n%10)}, d...)
		n /= 10
	}
	if neg {
		d = append([]byte{'-'}, d...)
	}
	return string(d)
}

// guard is the check every request passes, page and API alike.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
		if host, _, err := net.SplitHostPort(r.RemoteAddr); err != nil || !net.ParseIP(host).IsLoopback() {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if !s.hostOK(r.Host) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			http.Error(w, "read-only", http.StatusMethodNotAllowed)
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
		s.mu.Lock()
		s.seen = time.Now()
		s.mu.Unlock()
		next(w, r)
	}
}
