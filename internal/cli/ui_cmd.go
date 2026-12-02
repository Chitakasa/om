package cli

import (
	"context"
	"os"
	"os/signal"
	"strconv"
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
