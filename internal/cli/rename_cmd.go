package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/Chitakasa/om/internal/backup"
	"github.com/Chitakasa/om/internal/workspace"
)

// renamedVolume is a named volume whose engine name changes with the workspace id.
type renamedVolume struct{ key, from, to string }

// volumeNames maps "<folder>/<volume key>" to the engine's name for it, as compose resolves the folders under the
// workspace id ws. External volumes are not the workspace's own and are left out.
func (a *App) volumeNames(root, ws, rt string) (map[string]string, error) {
	env := a.wsEnv(root, ws, rt)
	out := map[string]string{}
	for _, t := range workspace.DiscoverComposeDirs(root, "") {
		cf, _ := workspace.FindComposeFile(t.Dir)
		c := a.composeConfig(rt, cf, env)
		if c.err != "" {
			return nil, fmt.Errorf("%s: %s", filepath.Base(t.Dir), c.err)
		}
		top, _ := c.cfg["volumes"].(map[string]any)
		for key, v := range top {
			def, _ := v.(map[string]any)
			if ext, ok := def["external"]; ok && ext != false {
				continue
			}
			name, _ := def["name"].(string)
			if name == "" {
				name = ws + "_" + key
			}
			out[filepath.Base(t.Dir)+"/"+key] = name
		}
	}
	return out, nil
}

// linksNaming lists the compose files of every registered workspace whose om.link labels name the workspace ws.
func (a *App) linksNaming(root, ws string) []string {
	re := regexp.MustCompile(`om\.link(\.allow)?\b.*(^|[^a-z0-9-])` + regexp.QuoteMeta(ws) + `/`)
	roots := map[string]bool{root: true}
	for _, e := range a.Reg.Read() {
		if p, _ := e["path"].(string); p != "" {
			roots[p] = true
		}
	}
	var out []string
	for r := range roots {
		for _, t := range workspace.DiscoverComposeDirs(r, "") {
			cf, _ := workspace.FindComposeFile(t.Dir)
			b, err := os.ReadFile(cf)
			if err != nil {
				continue
			}
			for _, line := range strings.Split(string(b), "\n") {
				if re.MatchString(line) {
					out = append(out, cf)
					break
				}
			}
		}
	}
	sort.Strings(out)
	return out
}

func (a *App) cmdRename(root string, ns Namespace) error {
	old, err := a.wsID(root)
	if err != nil {
		return err
	}
	id := ns.Str("new_id")
	if v, ok := workspace.ReadLocal(root).Get("workspace_id"); ok && v != "" {
		return Die("%s is a preview: its id follows its branch. Rename the workspace it was made from.", old)
	}
	if !workspace.IsValidWorkspaceID(id) {
		return Die("Invalid workspace id '%s' (allowed: lowercase letters, digits, '-'; 'core' and 'om' are reserved).", id)
	}
	if id == old {
		return Die("The workspace is already called %s.", id)
	}
	if e, ok := a.Reg.Read()[id]; ok {
		p, _ := e["path"].(string)
		return Die("Workspace id '%s' is already used by %s.", id, p)
	}
	history := func(ws string) string { return filepath.Join(a.D.State, "generations", ws) }
	if _, err := os.Stat(history(id)); err == nil {
		return Die("A deploy history of an earlier workspace called %s is still in %s: pick another id, or delete that folder.", id, history(id))
	}
	rt := a.Runtime()
	before, err := a.volumeNames(root, old, rt)
	if err != nil {
		return Die("Not renamed: %s", err)
	}
	after, err := a.volumeNames(root, id, rt)
	if err != nil {
		return Die("Not renamed: %s", err)
	}
	exists := func(volume string) bool { return a.Run([]string{rt, "volume", "inspect", volume}).Code == 0 }
	var volumes []renamedVolume
	seen := map[string]bool{}
	for _, k := range sortedKeys(before) {
		from, to := before[k], after[k]
		if to == "" || from == to || seen[from] || !exists(from) {
			continue
		}
		seen[from] = true
		if exists(to) {
			return Die("Not renamed: the volume %s already exists. Remove it, or pick another id.", to)
		}
		_, key, _ := strings.Cut(k, "/")
		volumes = append(volumes, renamedVolume{key, from, to})
	}
	folders, err := a.backupFolders(root, "", rt)
	if err != nil {
		return Die("Not renamed: %s", err)
	}
	running := func() []string {
		var out []string
		for _, f := range folders {
			for _, c := range f.Containers {
				if a.Eng.ContainerRunning(rt, c) {
					out = append(out, c)
				}
			}
		}
		return out
	}
	wasRunning := len(running()) > 0

	a.p("\n\033[1m✏️  Rename %s to %s\033[0m", old, id)
	for _, v := range volumes {
		a.p("    volume %s → %s", v.from, v.to)
	}
	a.p("  Services stop while the data is copied. Addresses become %s.<service>.localhost.", id)
	if !ns.Bool("yes") {
		if !a.Interactive {
			return Die("om rename stops services and moves data: run it in a terminal, or add --yes.")
		}
		fmt.Fprintf(a.Out, "  Type the new name (%s) to go on: ", id)
		line, _ := a.In.ReadString('\n')
		if strings.TrimSpace(line) != id {
			a.p("  Not renamed.")
			return Exit(1)
		}
	}
	links := a.linksNaming(root, old)
	if wasRunning {
		if err := a.cmdStop(root, ns, false); err != nil {
			return err
		}
		if still := running(); len(still) > 0 {
			return Die("Not renamed: still running: %s.", strings.Join(still, ", "))
		}
	}

	var made []string
	undo := func(reason error) error {
		for _, v := range made {
			a.Run([]string{rt, "volume", "rm", v})
		}
		if wasRunning {
			if ok, err := a.startWorkspace(root, "", false, "start"); err != nil || !ok {
				reason = errors.Join(reason, fmt.Errorf("and %s did not start again: run `om start`", old))
			}
		}
		return Die("Not renamed: %s", reason)
	}
	e := a.backupEngine(rt)
	for _, v := range volumes {
		a.p("  ↳ copying %s", v.from)
		r := a.Run([]string{rt, "volume", "create", "--label", "com.docker.compose.project=" + id,
			"--label", "com.docker.compose.volume=" + v.key, v.to})
		if r.Code != 0 {
			return undo(fmt.Errorf("creating volume %s failed: %s", v.to, strings.TrimSpace(r.Stderr)))
		}
		made = append(made, v.to)
		if out, code := e.Run(e.CopyArgs(v.from, v.to)); code != 0 {
			return undo(fmt.Errorf("copying %s failed (exit %d): %s", v.from, code, strings.TrimSpace(out)))
		}
	}
	cfg := workspace.ReadConfig(root)
	cfg.Set("workspace_id", id)
	if err := workspace.WriteConfig(root, cfg); err != nil {
		return undo(err)
	}

	// From here the workspace is the new one: what fails below is reported, not undone.
	if _, err := os.Stat(history(old)); err == nil {
		if err := os.Rename(history(old), history(id)); err != nil {
			a.p("  \033[33m⚠ The deploy history stays in %s: %s\033[0m", history(old), err)
		}
	}
	if err := a.Reg.RenameSlots(old, id); err != nil {
		a.p("  \033[33m⚠ Port numbers are assigned anew: %s\033[0m", err)
	}
	a.Reg.Update(func(w registry_Workspaces) error { delete(w, old); return nil })
	if err := workspace.Register(a.Reg, root, id); err != nil {
		a.p("  \033[33m⚠ %s\033[0m", err)
	}
	if _, err := a.Syncer.PruneOrphanRoutes(rt, true, true, false); err != nil {
		a.p("  \033[33m⚠ Old routes remain: %s\033[0m", err)
	}
	a.forgetWorkspace(rt, old, false)

	a.p("\033[32m✓ Renamed %s to %s.\033[0m", old, id)
	notStarted := false
	if wasRunning {
		if ok, err := a.startWorkspace(root, "", false, "start"); err != nil || !ok {
			a.p("  \033[33m⚠ It did not start: see above, then run `om start`.\033[0m")
			notStarted = true
		}
	}
	a.p("  Commit the change: git add .om/config.json && git commit")
	if len(volumes) > 0 {
		var names []string
		for _, v := range volumes {
			names = append(names, v.from)
		}
		a.p("  The old volumes are kept. Once the data checks out: %s volume rm %s", rt, strings.Join(names, " "))
	}
	for _, f := range links {
		a.p("  \033[33m⚠ om.link in %s still names %s: change it to %s.\033[0m", f, old, id)
	}
	if len(backup.List(a.backupBase(), old)) > 0 {
		a.p("  Backups made as %s stay in %s and restore only under that name.", old, filepath.Join(a.backupBase(), old))
	}
	if notStarted { // renamed, but what was running is not: a script must be able to tell
		return Exit(1)
	}
	return nil
}
