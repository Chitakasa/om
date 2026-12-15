package cli

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/Chitakasa/om/internal/udprelay"
)

// udpRelay is `om udp-relay run|check <config>`, the program of the UDP tier's two core containers (ADR 0012). It is
// not in the command table: nobody types it, the core's compose file does.
func (a *App) udpRelay(args []string) int {
	if len(args) != 2 || (args[0] != "run" && args[0] != "check") {
		fmt.Fprintln(a.Err, "usage: om udp-relay run|check <config>")
		return 2
	}
	if args[0] == "check" {
		if err := udprelay.Check(args[1]); err != nil {
			fmt.Fprintln(a.Err, "error:", err)
			return 1
		}
		return 0
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := udprelay.Run(ctx, args[1], udprelay.Options{Log: a.Err}); err != nil {
		fmt.Fprintln(a.Err, "error:", err)
		return 1
	}
	return 0
}
