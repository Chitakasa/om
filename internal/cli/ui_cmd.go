package cli

import (
	"context"
	"net"
	"os"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Chitakasa/om/internal/localui"
)

// cmdUI serves the control panel (internal/localui) until Ctrl-C or until nobody has used it for a while. Each view
// and button runs this om as a child process, so the page can do nothing the CLI cannot.
func (a *App) cmdUI(ns Namespace) error {
	idle, err := strconv.Atoi(ns.Str("idle"))
	if err != nil || idle < 1 || idle > 1440 {
		return Die("--idle: minutes, 1 to 1440")
	}
	port := ns.Str("port")
	if n, err := strconv.Atoi(port); err != nil || n < 0 || n > 65535 {
		return Die("--port: 0 (any free one) to 65535")
	}
	if host := ns.Str("ssh"); host != "" {
		return a.uiOverSSH(host, ns.Str("remote_om"), port, idle, ns.Bool("no_open"))
	}
	exe, err := os.Executable()
	if err != nil {
		return Die("cannot find the om program: %s", err)
	}
	// Every view and button runs this same om as a child process, in the workspace's folder.
	s := &localui.Server{Om: exe, Engine: a.Runtime(), Run: localui.Exec, Idle: time.Duration(idle) * time.Minute,
		Ops: PanelOps(a.Parser.Commands, a.Parser.Groups)}
	ln, url, err := s.Listen(port)
	if err != nil {
		return Die("%s", err)
	}
	a.p("\033[32m✓ om control panel (this machine only):\033[0m\n\n    %s\n", url)
	a.p("  The part after # is this session's secret: anyone who has the whole address can use the panel.")
	a.p("  Ctrl-C stops it; it also stops after %d minute(s) without a request.", idle)
	if !ns.Bool("no_open") {
		go a.openBrowser(url)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM) // both end it cleanly (pasted files removed)
	defer stop()
	if err := s.Serve(ctx, ln); err != nil {
		return Die("%s", err)
	}
	a.p("  Control page closed.")
	return nil
}

var (
	sshHostRE  = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.@%:\[\]-]{0,252}$`) // [user@]host or an ssh config alias; never an option
	remoteOmRE = regexp.MustCompile(`^[A-Za-z0-9_~./][A-Za-z0-9_~./-]{0,255}$`)
)

// uiOverSSH runs `om ui` on another machine and brings its loopback port here: `ssh -L p:127.0.0.1:p host om ui
// --port p`, the same port number on both ends (so the remote panel's Host check sees the address the browser uses).
// The remote panel's address (with its token) is read from its output and opened here. With -tt the remote om ui ends
// when this ssh does (Ctrl-C reaches it), so nothing is left running there.
func (a *App) uiOverSSH(host, remoteOm, port string, idle int, noOpen bool) error {
	if !sshHostRE.MatchString(host) {
		return Die("--ssh: a host, user@host or ssh config name")
	}
	if !remoteOmRE.MatchString(remoteOm) {
		return Die("--remote-om: a command name or path")
	}
	if port == "0" {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return Die("cannot find a free port here: %s", err)
		}
		_, p, _ := net.SplitHostPort(ln.Addr().String())
		ln.Close()
		port = p
	}
	fwd := "127.0.0.1:" + port + ":127.0.0.1:" + port
	argv := []string{"ssh", "-tt", "-o", "ExitOnForwardFailure=yes", "-L", fwd, "--", host,
		remoteOm, "ui", "--no-open", "--port", port, "--idle", strconv.Itoa(idle)}
	a.p("  Opening the panel of %s through SSH (%s here is its loopback port %s there)…", host, "127.0.0.1:"+port, port)
	want := "http://127.0.0.1:" + port + "/#"
	opened := false
	// Ctrl-C reaches the remote through ssh -tt; a signal to this om ends ssh, which ends the remote panel with it.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	code := a.Lines(ctx, argv, func(line string) {
		line = strings.TrimRight(line, "\r")
		if i := strings.Index(line, want); i >= 0 && !opened {
			url := strings.Fields(line[i:])[0]
			opened = true
			a.p("\033[32m✓ om control panel of %s (through SSH):\033[0m\n\n    %s\n", host, url)
			a.p("  The part after # is that session's secret. Ctrl-C here ends it there too.")
			if !noOpen {
				go a.openBrowser(url)
			}
			return
		}
		if strings.Contains(line, "om control panel") || strings.Contains(line, "is this session's secret") || strings.Contains(line, "Ctrl-C stops it") {
			return // the remote's own banner: the one above replaces it
		}
		a.p("%s", line)
	})
	if !opened {
		a.p("  The panel did not start there. Is om installed on %s (else --remote-om <path>), and is port %s free there (else --port <another>)?", host, port)
		return Exit(max(code, 1))
	}
	if code != 0 && code != 130 {
		return Exit(code)
	}
	return nil
}

func (a *App) openBrowser(url string) {
	switch a.GOOS {
	case "darwin":
		a.Run([]string{"open", url})
	case "windows":
		a.Run([]string{"rundll32", "url.dll,FileProtocolHandler", url})
	default:
		a.Run([]string{"xdg-open", url})
	}
}
