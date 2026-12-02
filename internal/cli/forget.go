package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Chitakasa/om/internal/state"
)

// overrideDirs hold the compose overrides om writes per project, named <ws>-<12 hex>.yml.
var overrideDirs = []string{"egress", "nolog", "limits", "networks", "lock", "secrets"}

// forgetWorkspace clears what om keeps for a workspace it no longer knows: its outbound-proxy rules and addresses,
// learn records, port slots and address policies, the compose overrides it wrote, its update cache, its decrypted
// secrets, and its networks (only those nothing still uses: a network is never removed by force). Its deploy history
// and trusted signers (<state>/generations/<ws>) are kept unless dropHistory, so a new workspace of the same name
// cannot silently deploy with other keys. It returns what it removed.
func (a *App) forgetWorkspace(rt, ws string, dropHistory bool) []string {
	var removed []string
	rm := func(p string) {
		if err := os.RemoveAll(p); err == nil {
			if _, statErr := os.Lstat(p); os.IsNotExist(statErr) {
				removed = append(removed, p)
			}
		}
	}
	gone := func(p string) {
		if _, err := os.Lstat(p); err == nil {
			rm(p)
		}
	}
	a.Egress.RenderWorkspace(rt, ws, nil, true, nil) // drops its proxy rule (acl/<ws>.conf) and reloads the proxy
	eg := filepath.Join(a.D.State, "egress")
	gone(filepath.Join(eg, ws+".rules"))
	gone(filepath.Join(eg, "ips", ws+".json"))
	if ents, err := os.ReadDir(filepath.Join(eg, "learn")); err == nil {
		for _, e := range ents { // <ws>_<service>.json: a workspace id has no "_", so the prefix is exact
			if strings.HasPrefix(e.Name(), ws+"_") {
				rm(filepath.Join(eg, "learn", e.Name()))
			}
		}
	}
	own := regexp.MustCompile(`^` + regexp.QuoteMeta(ws) + `-[0-9a-f]{12}\.yml$`) // never another workspace's "<ws>-x-…"
	for _, d := range overrideDirs {
		dir := filepath.Join(a.D.State, d, "overrides")
		if ents, err := os.ReadDir(dir); err == nil {
			for _, e := range ents {
				if own.MatchString(e.Name()) {
					rm(filepath.Join(dir, e.Name()))
				}
			}
		}
	}
	gone(filepath.Join(a.D.State, "registry", "updates", ws+".json"))
	a.Reg.ReleaseSlots(ws)
	a.Reg.SetEgressNetworks(ws, nil)
	a.Age.Wipe(ws)
	for _, n := range append([]string{ws + "_net"}, a.Eng.ProjectNetworks(rt, ws)...) {
		for _, c := range []string{state.Router, state.Egress, state.StreamRouter} {
			a.Run([]string{rt, "network", "disconnect", n, c})
		}
		if a.Run([]string{rt, "network", "rm", n}).Code == 0 { // not -f: a network a container still uses stays
			removed = append(removed, "network "+n)
		}
	}
	if dropHistory {
		gone(filepath.Join(a.D.State, "generations", ws))
	}
	return removed
}
