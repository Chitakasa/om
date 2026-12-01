package cli

import (
	"bytes"
	"context"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"time"

	"github.com/Chitakasa/om/internal/localui"
)

// cmdUI serves the read-only control page (internal/localui) until Ctrl-C or until nobody has used it for a while.
// Each view runs an ordinary om command in-process, so the page can do nothing the CLI cannot.
func (a *App) cmdUI(ns Namespace) error {
	idle, err := strconv.Atoi(ns.Str("idle"))
	if err != nil || idle < 1 || idle > 1440 {
		return Die("--idle: minutes, 1 to 1440")
	}
	port := ns.Str("port")
	if n, err := strconv.Atoi(port); err != nil || n < 0 || n > 65535 {
		return Die("--port: 0 (any free one) to 65535")
	}
	s := &localui.Server{Idle: time.Duration(idle) * time.Minute}
	s.Run = func(args []string) (string, int) {
		var buf bytes.Buffer
		sub := NewApp(a.Version, strings.NewReader(""), &buf, &buf)
		sub.Interactive = false // a page cannot answer a prompt
		code := sub.Main(args)
		return ansiRE.ReplaceAllString(buf.String(), ""), code
	}
	ln, url, err := s.Listen(port)
	if err != nil {
		return Die("%s", err)
	}
	a.p("\033[32m✓ Control page (read-only, this machine only):\033[0m\n\n    %s\n", url)
	a.p("  The part after # is this session's secret; anyone who has the address can read these views.")
	a.p("  Ctrl-C stops it; it also stops after %d minute(s) without a request.", idle)
	if !ns.Bool("no_open") {
		go a.openBrowser(url)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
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
