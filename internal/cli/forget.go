package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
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
	a.Syncer.Stream.PruneFragments(ws, rt) // a service with only stream ports has no route file that pruning would name
	a.Syncer.SyncUDP()
	a.Reg.SetEgressNetworks(ws, nil)
	a.Age.Wipe(ws)
	for _, n := range append([]string{ws + "_net"}, a.Eng.ProjectNetworks(rt, ws)...) {
		for _, c := range []string{state.Router, state.Egress, state.StreamRouter, state.UDPRouter} {
			a.Run([]string{rt, "network", "disconnect", n, c})
		}
		// not -f: a network a container still uses stays. The engine's word is looked at, not believed (an engine that
		// answers "removed" and keeps the network, or answers nothing): the list of networks decides, and when it
		// cannot be read om says it could not confirm.
		rmOK := a.Run([]string{rt, "network", "rm", n}).Code == 0
		ls := a.Run([]string{rt, "network", "ls", "--format", "{{.Name}}"})
		switch {
		case ls.Code != 0:
			a.p("  \033[33m⚠ Could not confirm that the network %s was removed: `%s network ls` shows.\033[0m", n, rt)
		case slices.Contains(strings.Fields(ls.Stdout), n):
			a.reportKeptNetwork(rt, n)
		case rmOK:
			removed = append(removed, "network "+n)
		}
	}
	if dropHistory {
		gone(filepath.Join(a.D.State, "generations", ws))
	}
	return removed
}

// reportKeptNetwork says that a forgotten workspace's network had to stay, what still uses it and how to finish.
func (a *App) reportKeptNetwork(rt, network string) {
	var users []string
	for _, c := range strings.Fields(a.Run([]string{rt, "ps", "-a", "--filter", "network=" + network, "--format", "{{.Names}}"}).Stdout) {
		if !slices.Contains(state.CoreContainers, c) {
			users = append(users, c)
		}
	}
	if len(users) == 0 {
		a.p("  \033[33m⚠ The network %s could not be removed: `%s network rm %s` shows why.\033[0m", network, rt, network)
		return
	}
	a.p("  \033[33m⚠ The network %s stays: these containers still use it, and om no longer knows them: %s.\033[0m", network, strings.Join(users, ", "))
	a.p("    When you do not need them: %s rm -f %s && %s network rm %s", rt, strings.Join(users, " "), rt, network)
}
