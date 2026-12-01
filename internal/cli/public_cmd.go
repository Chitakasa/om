package cli

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/Chitakasa/om/internal/routes"
	"github.com/Chitakasa/om/internal/settings"
)

// cmdPublic switches OM_DOMAINS (docs/adr/0007-public-domains.md) and regenerates every workspace's routes, so
// the om.domain sites appear or disappear at once.
func (a *App) cmdPublic(ns Namespace) error {
	rt := a.Runtime()
	on := strings.ToLower(a.Settings().Get("OM_DOMAINS", "off")) == "on"
	switch ns.Str("action") {
	case "enable", "disable":
		want := "off"
		if ns.Str("action") == "enable" {
			want = "on"
		}
		if (want == "on") == on {
			if want == "on" { // run again after changing OM_ACME_CA / OM_ACME_EMAIL: the routes are rewritten
				a.resyncAllRoutes(rt)
				a.p("  Public domains are already on; every route was refreshed.")
				return nil
			}
			a.p("  Public domains are already off.")
			return nil
		}
		if err := settings.Set(a.D, "OM_DOMAINS", want); err != nil {
			return Die("%s", err)
		}
		a.resyncAllRoutes(rt)
		if want == "on" {
			a.p("\033[32m✓ Public domains on.\033[0m Services with `om.domain=<name>` are served over HTTPS, public view only.")
			a.p("  The name must point at this machine's LAN address, and the router must forward ports 80 and 443 to it;")
			a.p("  the front door's ports are already open to every source in the host firewall, so `om firewall apply` needs no change.")
		} else {
			a.p("\033[32m✓ Public domains off.\033[0m Every domain route is removed.")
		}
	default:
		state := "off"
		if on {
			state = "on"
		}
		a.p("  Public domains: %s", state)
		files, _ := filepath.Glob(filepath.Join(a.D.Routes, "*.domain"))
		for _, f := range files {
			text, err := readFirstLines(f, 2)
			if err == nil && len(text) == 2 {
				a.p("    %s  (%s)", strings.Join(routes.DomainHosts(text[1]), ", ")+externalNote(text[1]), strings.TrimPrefix(text[0], "# Domain: "))
			}
		}
		if len(files) == 0 {
			a.p("    no domain is served")
		}
	}
	return nil
}

func readFirstLines(path string, n int) ([]string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	lines := strings.SplitN(string(b), "\n", n+1)
	if len(lines) > n {
		lines = lines[:n]
	}
	return lines, nil
}

// externalNote marks a name served behind a tunnel or CDN (plain HTTP on the public tier).
func externalNote(site string) string {
	if strings.HasPrefix(strings.TrimSpace(site), "http://") {
		return " [TLS ends in front of om]"
	}
	return ""
}
