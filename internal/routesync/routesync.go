// Package routesync generates a workspace's route files: compose files → Caddy route files in the state dir, and
// pruning of routes whose workspace is gone. Port of lib/gitops/routesync.py.
//
// Python prints as it goes; here every message goes to Out (the CLI passes stdout).
package routesync

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/Chitakasa/om/internal/engine"
	"github.com/Chitakasa/om/internal/policy"
	"github.com/Chitakasa/om/internal/py"
	"github.com/Chitakasa/om/internal/registry"
	"github.com/Chitakasa/om/internal/routes"
	"github.com/Chitakasa/om/internal/state"
	"github.com/Chitakasa/om/internal/stream"
	"github.com/Chitakasa/om/internal/workspace"
)

// RouteSuffixes of generated route files. The *_subpath ones are routes of om before per-service ports; they are
// still listed so a sync prunes them.
var RouteSuffixes = []string{".caddy", ".private_alias", ".public_alias", ".public_subpath", ".private_subpath", ".domain"}

var ownerRE = regexp.MustCompile(`^# (?:Service|Domain|Public Alias|Private Alias|Public Subpath|Private Subpath): [a-z0-9-]+ \(([a-z0-9-]+)\)`)

// Syncer carries what route generation needs from the rest of om.
type Syncer struct {
	D      state.Dirs
	Reg    registry.Registry
	Eng    *engine.Engine
	Stream *stream.Stream
	Out    io.Writer
	// StreamFailed is set when the last sync could not validate the raw TCP routes: the HTTP routes were still written,
	// but a caller that is about to say "done" must not.
	StreamFailed bool
	// Run runs `compose config` (policy.DefaultRun, or a double).
	Run policy.RunFunc
	// VPNAllow is OM_VPN_ALLOW (what `om.net.allow=vpn` means).
	VPNAllow func() []string
	// PublicDomains reports OM_DOMAINS=on: only then are om.domain names served.
	PublicDomains func() bool
	// ACME returns OM_ACME_CA and OM_ACME_EMAIL for the domain sites.
	ACME func() routes.ACME
	// NetPolicyEnforced reports whether the host firewall carries a service's address rule.
	NetPolicyEnforced func(key string, pol map[string]any) bool
	// ReloadCaddy hot-reloads the edge's route table.
	ReloadCaddy func(runtime, workspaceID string, quiet bool) bool
}

func (s *Syncer) confD() string { return s.D.Routes }

func (s *Syncer) println(line string) { fmt.Fprintln(s.Out, line) }
func (s *Syncer) warn(text string)    { s.println("  \033[33m⚠ " + text + "\033[0m") }
func (s *Syncer) refuse(text string, problems []string) {
	s.println("  \033[31m✗ " + text + "\033[0m")
	if len(problems) > 5 {
		problems = problems[:5]
	}
	for _, p := range problems {
		s.println("      " + p)
	}
}

func hasSuffix(name string) bool {
	ext := filepath.Ext(name)
	for _, s := range RouteSuffixes {
		if ext == s {
			return true
		}
	}
	return false
}

// RouteOwner returns the workspace id recorded in a generated route file's header ("" if none).
func RouteOwner(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	lines := strings.SplitN(py.UniversalNewlines(strings.ToValidUTF8(string(b), "�")), "\n", 5)
	for i := 0; i < 4 && i < len(lines); i++ {
		if m := ownerRE.FindStringSubmatch(lines[i]); m != nil {
			return m[1]
		}
	}
	return ""
}

func sortedDir(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, filepath.Join(dir, e.Name()))
	}
	return out
}

// FindAliasConflict returns the route file of another workspace that already redirects one of these paths.
func (s *Syncer) FindAliasConflict(paths []string, wsID string) string {
	files, _ := filepath.Glob(filepath.Join(s.confD(), "*_alias"))
	sort.Strings(files)
	for _, f := range files {
		if RouteOwner(f) == wsID {
			continue
		}
		text, err := py.ReadText(f)
		if err != nil {
			continue
		}
		for _, p := range paths {
			if regexp.MustCompile(`(?m)^redir ` + regexp.QuoteMeta(p) + ` `).MatchString(text) {
				return filepath.Base(f)
			}
		}
	}
	return ""
}

// Orphans are route files of a workspace that is gone.
type Orphans struct {
	Owners []string
	Files  map[string][]string
}

// OrphanRouteOwners splits the route files whose workspace is gone into (prunable, stillRunning). A workspace is
// gone when it is unregistered or its folder no longer has .om/config.json (deleted without `om remove`, or on an
// unplugged drive). Workspaces that still have running containers are never pruned: their routes may be the only
// way in.
func (s *Syncer) OrphanRouteOwners(runtime string) (prunable, running Orphans) {
	reg := s.Reg.Read()
	byOwner := map[string][]string{}
	var order []string
	for _, f := range sortedDir(s.confD()) {
		if !hasSuffix(f) {
			continue
		}
		owner := RouteOwner(f)
		if owner != "" && owner != "core" {
			if _, seen := byOwner[owner]; !seen {
				order = append(order, owner)
			}
			byOwner[owner] = append(byOwner[owner], f)
		}
	}
	prunable.Files, running.Files = map[string][]string{}, map[string][]string{}
	for _, ws := range order {
		if p, _ := reg[ws]["path"].(string); p != "" {
			if st, err := os.Stat(filepath.Join(p, ".om", "config.json")); err == nil && st.Mode().IsRegular() {
				continue
			}
		}
		r := s.Eng.Run([]string{runtime, "ps", "-q", "--filter", "label=workspace.id=" + ws})
		// Engine unreachable = can't prove nothing runs: keep the routes
		if r.Code != 0 || py.Strip(r.Stdout) != "" {
			running.Owners = append(running.Owners, ws)
			running.Files[ws] = byOwner[ws]
		} else {
			prunable.Owners = append(prunable.Owners, ws)
			prunable.Files[ws] = byOwner[ws]
		}
	}
	return
}

// PruneOrphanRoutes deletes routes of workspaces that no longer exist (see OrphanRouteOwners). It keeps the
// registry entry, so a workspace that comes back is re-routed by its next `om start`. force (an explicit
// `om list --prune`) also drops workspaces whose containers may still run.
func (s *Syncer) PruneOrphanRoutes(runtime string, reload, quiet, force bool) ([]string, error) {
	prunable, running := s.OrphanRouteOwners(runtime)
	if force {
		for _, ws := range running.Owners {
			prunable.Owners = append(prunable.Owners, ws)
			prunable.Files[ws] = running.Files[ws]
		}
		running = Orphans{Files: map[string][]string{}}
	}
	removed := []string{}
	for _, ws := range prunable.Owners {
		files := prunable.Files[ws]
		for _, f := range files {
			if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
				return removed, err
			}
			removed = append(removed, f)
		}
		if err := s.Reg.ReleaseSlots(ws); err != nil {
			return removed, err
		}
		if _, err := s.Stream.PruneFragments(ws, runtime); err != nil {
			return removed, err
		}
		s.syncUDP()
		if !quiet {
			s.println("  \033[36m- Pruned " + strconv.Itoa(len(files)) + " route file(s) of missing workspace '" + ws + "'\033[0m")
		}
	}
	if !quiet {
		for _, ws := range running.Owners {
			s.println("  \033[33m⚠ Workspace '" + ws + "' folder is missing but its containers may still run; routes kept." +
				" Stop them, then `om core reload`.\033[0m")
		}
	}
	if len(removed) > 0 && reload {
		s.ReloadCaddy(runtime, "", true)
	}
	s.releaseGoneUDP()
	return removed, nil
}

// releaseGoneUDP frees the datagram ports of workspaces that are no longer registered (a service with only datagram
// ports has no route file, so the pruning above never names its workspace) and re-renders the relays' configs when
// anything was freed.
func (s *Syncer) releaseGoneUDP() {
	have := s.Reg.Read()
	freed := false
	for k := range s.Reg.UDPPorts() {
		ws, _, _ := strings.Cut(k, "/")
		if _, ok := have[ws]; ok {
			continue
		}
		if err := s.Reg.ReleaseUDPPorts(ws); err == nil {
			freed = true
		}
	}
	if freed {
		s.syncUDP()
	}
}

// SyncUDP re-renders the UDP tier's relay configs from the registry (after ports were released).
func (s *Syncer) SyncUDP() { s.syncUDP() }

// SyncCaddyRoutes regenerates this workspace's route files from its compose files and prunes stale ones. It is
// serialized: two `om` processes (a scheduled sync and a manual start) never write routes at once. configs holds
// the normalized config of compose dirs the caller already read (saves a `compose config` each).
func (s *Syncer) SyncCaddyRoutes(root, runtime string, reload bool, configs map[string]map[string]any) (bool, error) {
	unlock, err := state.FileLock(filepath.Join(s.D.State, "routes.lock"))
	if err != nil {
		return false, err
	}
	defer unlock()
	return s.sync(root, runtime, reload, configs)
}

type service struct {
	name     string
	port     int
	public   bool
	opts     routes.Options
	hasLabel func(string) bool
}

type read struct {
	port          int
	public, noWeb bool
	labels        map[string]string
	opts          routes.Options
	warnings      []routes.Warning
}

// readService returns (port, public, no_web, labels, options) of one compose folder from the engine's normalized
// config, or from the file itself when there is no engine. ok=false when it cannot be read.
func (s *Syncer) readService(root, dir, runtime, wsID string, configs map[string]map[string]any) (r read, ok bool) {
	sname := filepath.Base(dir)
	cf, found := workspace.FindComposeFile(dir)
	if !found {
		s.warn("Skipping routes for '" + sname + "': no compose file")
		return read{}, false
	}
	cfg, have := configs[dir]
	if !have {
		var msg string
		env := workspace.EnvList(workspace.Env(root, wsID, s.Eng.Info(runtime).Socket))
		cfg, msg = policy.ComposeConfig(s.Run, runtime, cf, env)
		_ = msg
	}
	vpn := s.VPNAllow()
	if len(cfg) > 0 {
		port, public, noWeb, labels := routes.ConfigMeta(cfg, sname)
		opts, w := routes.RouteOptions("", sname, labels, vpn)
		return read{port, public, noWeb, labels, opts, w}, true
	}
	content, err := py.ReadText(cf)
	if err != nil {
		s.warn("Skipping routes for '" + sname + "': " + err.Error())
		return read{}, false
	}
	port, public, noWeb := routes.ParseServiceMeta(content, sname)
	opts, w := routes.RouteOptions(content, sname, nil, vpn)
	return read{port, public, noWeb, routes.ComposeLabels(content), opts, w}, true
}

// loadSnippet adds the folder's om.caddy to opts. False (no route) when it is refused: fail closed, because the
// snippet may be what protects the service (e.g. basic_auth).
func (s *Syncer) loadSnippet(dir string, opts *routes.Options) bool {
	file := filepath.Join(dir, routes.SnippetFile)
	if st, err := os.Stat(file); err != nil || !st.Mode().IsRegular() {
		return true
	}
	snippet, err := py.ReadText(file)
	if err != nil {
		s.warn("Skipping routes for '" + filepath.Base(dir) + "': " + err.Error())
		return false
	}
	if problems := routes.ValidateSnippet(snippet); len(problems) > 0 {
		s.refuse(filepath.Base(dir)+": "+routes.SnippetFile+" refused — no route until fixed:", problems)
		return false
	}
	opts.Snippet = strings.Trim(snippet, "\n") + "\n"
	return true
}

// Candidate is a stream service the labels ask for.
type Candidate struct {
	stream.Meta
	Net *routes.NetPolicy
}

// isPreviewRoot: the folder is an `om preview` worktree (its .om/local.json says what it previews).
func isPreviewRoot(root string) bool {
	l := workspace.ReadLocal(root)
	if l == nil {
		return false
	}
	_, ok := l.Get("preview_of")
	return ok
}

// UDPCandidate is a datagram service the labels ask for.
type UDPCandidate struct {
	*stream.DatagramMeta
	Net *routes.NetPolicy
}

func (s *Syncer) collectServices(root, runtime, wsID string, configs map[string]map[string]any) ([]service, map[string]Candidate, []string, map[string]UDPCandidate) {
	var services []service
	cands := map[string]Candidate{}
	udp := map[string]UDPCandidate{}
	var candOrder []string
	for _, p := range workspace.DiscoverComposeDirs(root, "") {
		sname := filepath.Base(p.Dir)
		if !workspace.IsSafeName(sname) {
			s.warn("Skipping routes for '" + sname + "': name must match ^[a-z0-9][a-z0-9-]{0,62}\\Z")
			continue
		}
		r, ok := s.readService(root, p.Dir, runtime, wsID, configs)
		if !ok {
			continue
		}
		for _, w := range r.warnings {
			s.println(w.String())
		}
		opts, noWeb := r.opts, r.noWeb
		if len(opts.NetProblems) > 0 {
			// Fail closed, for the web route and the raw TCP route alike: an address rule that cannot be read
			// must not leave the service open to everyone.
			s.refuse(sname+": om.net labels refused — no route until fixed:", opts.NetProblems)
			continue
		}
		meta, probs := stream.ParseMeta(r.labels, sname, 80, 443)
		if len(probs) > 0 {
			s.refuse(sname+": om.tcp labels refused — no stream route until fixed:", probs)
			meta = nil
		}
		dm, dprobs := stream.ParseDatagramMeta(r.labels, sname, 443, state.GuestHTTPSPort)
		if dm != nil && len(dprobs) == 0 && isPreviewRoot(root) {
			for _, p := range dm.Ports {
				if p.Host != 0 { // two checkouts of one branch would ask for the same number
					dprobs = append(dprobs, fmt.Sprintf("a preview takes its datagram ports from the block: %d:%d fixes host port %d (remove the host port from om.udp in this branch, or run it without a preview)", p.Container, p.Host, p.Host))
					break
				}
			}
		}
		if len(dprobs) > 0 {
			s.refuse(sname+": om.udp labels refused — no UDP route until fixed:", dprobs)
			dm = nil
		}
		if dm != nil {
			udp[sname] = UDPCandidate{dm, opts.Net}
			if _, has := r.labels["dashboard.port"]; !has && strings.ToLower(r.labels["dashboard.web"]) != "true" {
				noWeb = true
			}
		}
		if meta != nil {
			if _, seen := cands[sname]; !seen {
				candOrder = append(candOrder, sname)
			}
			cands[sname] = Candidate{*meta, opts.Net}
			for i, ex := range meta.Extra { // the further ports of a list or range: one registered name each
				en := stream.ExtraName(sname, i+2)
				if _, seen := cands[en]; !seen {
					candOrder = append(candOrder, en)
				}
				cands[en] = Candidate{stream.Meta{ContainerPort: ex.ContainerPort, HostPort: ex.HostPort, Scope: meta.Scope, Log: meta.Log}, opts.Net}
			}
			if _, has := r.labels["dashboard.port"]; !has && strings.ToLower(r.labels["dashboard.web"]) != "true" {
				noWeb = true
			}
		}
		if !s.loadSnippet(p.Dir, &opts) {
			for n := range cands { // a refused om.caddy is a refused service: no web route and no TCP route either
				if stream.BaseName(n) == sname {
					delete(cands, n)
				}
			}
			delete(udp, sname)
			continue
		}
		if !noWeb {
			services = append(services, service{name: sname, port: r.port, public: r.public, opts: opts})
		}
	}
	return services, cands, candOrder, udp
}

func (s *Syncer) assignPorts(wsID string, services []service, cands map[string]Candidate) (map[string]int, map[string]registry.StreamEntry) {
	names := make([]string, len(services))
	for i, sv := range services {
		names[i] = sv.name
	}
	slots, err := s.Reg.AssignSlots(wsID, names)
	if err != nil {
		s.warn(err.Error() + "; services without one are reachable on this machine only")
		slots = s.Reg.ServiceSlots()
	}
	var assigned map[string]registry.StreamEntry
	if len(cands) > 0 {
		metas := map[string]registry.StreamMeta{}
		for n, c := range cands {
			metas[n] = registry.StreamMeta{HostPort: c.HostPort, ContainerPort: c.ContainerPort, Scope: c.Scope, Log: c.Log}
		}
		assigned, err = s.Reg.AssignStreamSlots(wsID, metas)
		if err != nil {
			s.warn(err.Error() + "; stream services not routed")
		}
	} else if err := s.Reg.ReleaseStreamSlots(wsID); err != nil {
		s.warn(err.Error())
	}
	return slots, assigned
}

func toAnyInts(l []int) []any {
	out := make([]any, len(l))
	for i, x := range l {
		out[i] = x
	}
	return out
}

func toAnyStrs(l []string) any {
	if l == nil {
		return nil
	}
	out := make([]any, len(l))
	for i, x := range l {
		out[i] = x
	}
	return out
}

func policyMap(ports []int, n *routes.NetPolicy) map[string]any {
	return map[string]any{"ports": toAnyInts(ports), "allow": toAnyStrs(n.Allow), "deny": toAnyStrs(n.Deny)}
}

// httpRoutes returns {file name: content}, the address policies and the ports that are not logged of the web
// services.
func (s *Syncer) httpRoutes(wsID string, services []service, slots map[string]int) (map[string]string, map[string]map[string]any, map[string][]int) {
	expected := map[string]string{}
	netPolicies := map[string]map[string]any{}
	noLog := map[string][]int{}
	claimed := map[string]string{}
	for _, sv := range services {
		slot, hasSlot := slots[wsID+"/"+sv.name]
		var own []int
		if hasSlot {
			own = []int{state.PrivatePortBase + slot}
			if sv.public {
				own = append(own, state.PublicPortBase+slot)
			}
		}
		if sv.opts.Log == "off" && hasSlot {
			noLog[sv.name] = append([]int{}, own...)
		}
		if sv.opts.Net != nil && hasSlot {
			pol := policyMap(own, sv.opts.Net)
			netPolicies[sv.name] = pol
			if !s.NetPolicyEnforced(wsID+"/"+sv.name, pol) {
				// Fail closed: until the host firewall carries its rules, the service has no port of its own (it
				// stays reachable on this machine through <ws>.<svc>.localhost).
				s.refuse(sv.name+": its om.net rules are not in the host firewall yet; its own ports stay closed until `om firewall apply`.", nil)
				hasSlot = false
			}
		}
		slotArg := -1
		if hasSlot {
			slotArg = slot
		}
		expected[wsID+"-"+sv.name+".caddy"] = routes.RenderVhost(wsID, sv.name, sv.port, sv.opts, slotArg, sv.public)
		if len(sv.opts.Domains) > 0 {
			s.domainRoute(wsID, sv, expected, claimed)
		}
		if !hasSlot {
			continue
		}
		if routes.AliasIsReserved("/" + sv.name) {
			s.warn("/" + sv.name + " is a path of the dashboard itself; no /" + sv.name + " redirect for " + wsID + "/" + sv.name + " (its own ports still work).")
			continue
		}
		if conflict := s.FindAliasConflict(append([]string{"/" + sv.name}, sv.opts.Aliases...), wsID); conflict != "" {
			// Another workspace's service holds /<svc> (or one of this service's aliases). The service is still
			// reached at /<workspace>.<service>, which cannot be taken, besides <ws>.<svc>.localhost and its own port.
			// The bare /<svc> is a convenience om makes by itself, so missing it is not worth a warning; the paths the
			// service asked for with om.route.aliases are, because it expects them to work.
			if len(sv.opts.Aliases) > 0 {
				s.warn("/" + sv.name + " or an alias is already redirected by " + conflict + "; no redirects for " + wsID + "/" + sv.name + " except " + routes.QualifiedAlias(wsID, sv.name) + " (its own ports still work).")
			}
			if s.FindAliasConflict([]string{routes.QualifiedAlias(wsID, sv.name)}, wsID) == "" {
				expected[wsID+"-"+sv.name+".private_alias"] = routes.RenderQualifiedAlias(wsID, sv.name, state.PrivatePortBase+slot, false)
				if sv.public {
					expected[wsID+"-"+sv.name+".public_alias"] = routes.RenderQualifiedAlias(wsID, sv.name, state.PublicPortBase+slot, true)
				}
			}
			continue
		}
		expected[wsID+"-"+sv.name+".private_alias"] = routes.RenderAlias(wsID, sv.name, state.PrivatePortBase+slot, false, sv.opts)
		if sv.public {
			expected[wsID+"-"+sv.name+".public_alias"] = routes.RenderAlias(wsID, sv.name, state.PublicPortBase+slot, true, sv.opts)
		}
	}
	return expected, netPolicies, noLog
}

// streamRoutes returns the stream services that get a route; it fills netPolicies and noLog with their ports.
func (s *Syncer) streamRoutes(wsID string, cands map[string]Candidate, assigned map[string]registry.StreamEntry,
	netPolicies map[string]map[string]any, noLog map[string][]int) map[string]stream.Service {
	active := map[string]stream.Service{}
	names := make([]string, 0, len(cands))
	for n := range cands {
		names = append(names, n)
	}
	sort.Strings(names)
	// A service's own rule covers every port of its list: the policies and the unlogged ports are recorded under the
	// service, and the host firewall is asked about all of them at once.
	for _, name := range names {
		meta, base := cands[name], stream.BaseName(name)
		entry, ok := assigned[wsID+"/"+name]
		if !ok {
			continue
		}
		hp := entry.HostPort
		if meta.Log == "off" {
			noLog[base] = append(noLog[base], hp)
		}
		if meta.Net == nil {
			continue
		}
		pol, ok := netPolicies[base]
		if !ok {
			pol = map[string]any{"ports": []any{}}
			netPolicies[base] = pol
		}
		ports := map[int]bool{hp: true}
		for _, p := range pol["ports"].([]any) {
			ports[p.(int)] = true
		}
		var plist []int
		for p := range ports {
			plist = append(plist, p)
		}
		sort.Ints(plist)
		pol["ports"] = toAnyInts(plist)
		if meta.Net.Allow != nil { // an empty allow-list means nobody, not "no rule"
			pol["allow"] = toAnyStrs(meta.Net.Allow)
		}
		if meta.Net.Deny != nil {
			pol["deny"] = toAnyStrs(meta.Net.Deny)
		}
	}
	closed := map[string]bool{}
	for _, name := range names {
		meta, base := cands[name], stream.BaseName(name)
		if _, ok := assigned[wsID+"/"+name]; !ok {
			continue
		}
		if meta.Net != nil && !closed[base] {
			key := wsID + "/" + base
			var all []int // this service's stream ports (its web ports are checked with its web routes)
			for _, n2 := range names {
				if e, ok := assigned[wsID+"/"+n2]; ok && stream.BaseName(n2) == base {
					all = append(all, e.HostPort)
				}
			}
			sort.Ints(all)
			if !s.NetPolicyEnforced(key, policyMap(all, meta.Net)) {
				what := "stream port " + joinInts(all) + " stays"
				if len(all) > 1 {
					what = "stream ports " + joinInts(all) + " stay"
				}
				s.refuse(base+": its om.net rules are not in the host firewall yet; "+what+" closed until `om firewall apply`.", nil)
				closed[base] = true
			}
		}
		if closed[base] {
			continue
		}
		entry := assigned[wsID+"/"+name]
		active[name] = stream.Service{HostPort: entry.HostPort, ContainerPort: meta.ContainerPort, Log: meta.Log, Target: base}
	}
	return active
}

func joinInts(l []int) string {
	out := make([]string, len(l))
	for i, x := range l {
		out[i] = strconv.Itoa(x)
	}
	return strings.Join(out, ", ")
}

// writeRoutes writes the changed route files and removes this workspace's stale ones; true if anything changed.
func (s *Syncer) writeRoutes(wsID string, expected map[string]string) (bool, error) {
	changed := false
	names := make([]string, 0, len(expected))
	for n := range expected {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, fname := range names {
		content := expected[fname]
		target := filepath.Join(s.confD(), fname)
		owner := ""
		_, statErr := os.Stat(target)
		exists := statErr == nil
		if exists {
			owner = RouteOwner(target)
		}
		if owner != "" && owner != wsID {
			// `<ws>-<svc>` is ambiguous ('-' is in both ids): never overwrite another workspace's route
			s.refuse(fname+" already belongs to workspace '"+owner+"' (same <workspace>-<service> name);"+
				" no route for "+wsID+" until one of them is renamed.", nil)
			continue
		}
		same := false
		if exists {
			if cur, err := py.ReadText(target); err == nil && cur == content {
				same = true
			}
		}
		if !same {
			if err := state.WriteAtomic(target, content); err != nil {
				return changed, err
			}
			changed = true
		}
	}
	// Prune routes for removed services and flipped tiers (a stale public route keeps a service on the LAN)
	for _, f := range sortedDir(s.confD()) {
		name := filepath.Base(f)
		if _, keep := expected[name]; hasSuffix(name) && !keep && RouteOwner(f) == wsID {
			if err := os.Remove(f); err != nil {
				return changed, err
			}
			s.println("  \033[36m- Removed stale route " + name + "\033[0m")
			changed = true
		}
	}
	return changed, nil
}

func (s *Syncer) sync(root, runtime string, reload bool, configs map[string]map[string]any) (bool, error) {
	wsID, err := workspace.WorkspaceID(root)
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(s.confD(), 0o755); err != nil {
		return false, err
	}
	services, cands, _, udp := s.collectServices(root, runtime, wsID, configs)
	slots, assigned := s.assignPorts(wsID, services, cands)
	expected, netPolicies, noLog := s.httpRoutes(wsID, services, slots)
	active := s.streamRoutes(wsID, cands, assigned, netPolicies, noLog)
	s.StreamFailed = false
	if ok, problems, err := s.Stream.SyncRoutes(wsID, active, runtime); err != nil {
		return false, err
	} else if !ok {
		s.StreamFailed = true
		for _, p := range problems {
			s.println("  \033[31m✗ Stream config validation failed: " + p + "\033[0m")
		}
	}
	s.assignUDP(wsID, udp, netPolicies, noLog)
	pol := map[string]any{}
	for k, v := range netPolicies {
		pol[k] = v
	}
	if err := s.Reg.SetNetPolicies(wsID, pol); err != nil {
		return false, err
	}
	s.syncUDP() // after the address rules are recorded: it reads them
	nl := map[string]any{}
	for k, v := range noLog {
		nl[k] = toAnyInts(v)
	}
	if err := s.Reg.SetNoLog(wsID, nl); err != nil {
		return false, err
	}
	changed, err := s.writeRoutes(wsID, expected)
	if err != nil {
		return false, err
	}
	if removed, err := s.PruneOrphanRoutes(runtime, false, false, false); err != nil {
		return changed, err
	} else if len(removed) > 0 {
		changed = true
	}
	if changed && reload {
		s.ReloadCaddy(runtime, wsID, false)
	}
	return changed, nil
}

// domainRoute adds the service's om.domain site to expected. Fail closed: nothing without OM_DOMAINS=on, and no
// name another service already serves (Caddy refuses an ambiguous site and would take the whole edge's reload
// down with it).
func (s *Syncer) domainRoute(wsID string, sv service, expected map[string]string, claimed map[string]string) {
	if s.PublicDomains == nil || !s.PublicDomains() {
		return
	}
	var acme routes.ACME
	if s.ACME != nil {
		acme = s.ACME()
	}
	if err := acme.Check(); err != nil && !sv.opts.DomainExternal { // fail closed: nothing unchecked reaches the Caddyfile
		s.refuse(sv.name+": OM_ACME_CA / OM_ACME_EMAIL "+err.Error()+"; no domain for "+wsID+"/"+sv.name+".", nil)
		return
	}
	for _, d := range sv.opts.Domains {
		if other := claimed[d]; other != "" {
			s.refuse(sv.name+": om.domain "+d+" is already served by "+other+"; no domain for "+wsID+"/"+sv.name+".", nil)
			return
		}
		if other := s.domainOwner(d, wsID+"-"+sv.name+".domain"); other != "" {
			s.refuse(sv.name+": om.domain "+d+" is already served by "+other+"; no domain for "+wsID+"/"+sv.name+".", nil)
			return
		}
	}
	for _, d := range sv.opts.Domains {
		claimed[d] = wsID + "/" + sv.name
	}
	expected[wsID+"-"+sv.name+".domain"] = routes.RenderDomain(wsID, sv.name, sv.port, sv.opts, acme)
}

// domainOwner returns the file (without suffix) of another generated domain route that serves name, "" if none.
func (s *Syncer) domainOwner(name, self string) string {
	for _, f := range sortedDir(s.confD()) {
		base := filepath.Base(f)
		if filepath.Ext(base) != ".domain" || base == self {
			continue
		}
		text, err := py.ReadText(f)
		if err != nil {
			continue
		}
		lines := strings.Split(text, "\n")
		if len(lines) < 2 {
			continue
		}
		for _, h := range routes.DomainHosts(lines[1]) {
			if h == name {
				return strings.TrimSuffix(base, ".domain")
			}
		}
	}
	return ""
}

// assignUDP reserves the datagram ports of the workspace's services (releasing those of services that are gone) and
// fills their address rules and unlogged ports into netPolicies and noLog. A failure is said and leaves the tier as it
// was: the ports of the other services keep working.
func (s *Syncer) assignUDP(wsID string, udp map[string]UDPCandidate, netPolicies map[string]map[string]any, noLog map[string][]int) {
	metas := map[string]registry.UDPMeta{}
	for n, c := range udp {
		um := registry.UDPMeta{Scope: c.Scope, Log: c.Log}
		for _, p := range c.Ports {
			um.Ports = append(um.Ports, registry.UDPRequest{Container: p.Container, Host: p.Host})
		}
		metas[n] = um
	}
	assigned, err := s.Reg.AssignUDPPorts(wsID, metas)
	if err != nil {
		s.warn(err.Error() + "; this workspace's datagram services are not routed")
		if err := s.Reg.ReleaseUDPPorts(wsID); err != nil { // fail closed: no route keeps an address rule that was not recorded
			s.warn(err.Error())
		}
		return
	}
	for n, c := range udp {
		entry := assigned[wsID+"/"+n]
		var hosts []int
		for _, p := range entry.Ports {
			hosts = append(hosts, p.HostPort)
		}
		sort.Ints(hosts)
		if c.Log == "off" {
			noLog[n] = append(noLog[n], hosts...)
		}
		if c.Net == nil {
			continue
		}
		pol, ok := netPolicies[n]
		if !ok {
			pol = map[string]any{"ports": []any{}}
			netPolicies[n] = pol
		}
		pol["udp"] = toAnyInts(hosts)
		if c.Net.Allow != nil { // an empty allow-list means nobody, not "no rule"
			pol["allow"] = toAnyStrs(c.Net.Allow)
		}
		if c.Net.Deny != nil {
			pol["deny"] = toAnyStrs(c.Net.Deny)
		}
	}
}

// syncUDP renders the UDP tier's configs from the registry. A service whose address rules the host firewall does not
// carry yet gets no route (the same fail-closed rule as the stream tier's), until `om firewall apply`.
func (s *Syncer) syncUDP() {
	var routes []stream.UDPRoute
	entries, pols := s.Reg.UDPPorts(), s.Reg.NetPolicies()
	keys := make([]string, 0, len(entries))
	for k := range entries {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if pol, ok := pols[k]; ok {
			if u, _ := pol["udp"].([]any); len(u) > 0 && s.NetPolicyEnforced != nil && !s.NetPolicyEnforced(k, pol) {
				s.refuse(k+": its om.net rules are not in the host firewall yet; its datagram ports stay closed until `om firewall apply`.", nil)
				continue
			}
		}
		ws, svc, _ := strings.Cut(k, "/")
		for _, p := range entries[k].Ports {
			routes = append(routes, stream.UDPRoute{HostPort: p.HostPort, Workspace: ws, Service: svc, ContainerPort: p.ContainerPort})
		}
	}
	if _, err := s.Stream.SyncUDP(routes); err != nil {
		s.warn("the UDP tier's config was not written: " + err.Error())
	}
}
