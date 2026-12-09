package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Chitakasa/om/internal/workspace"
)

// deinitRecordFile is what om deinit leaves in the trash entry: where the workspace was, where its .om went and which
// volumes it kept or deleted, so `om undeinit` can bring it back and `om undeinit --list` can account for the volumes.
const deinitRecordFile = "deinit.json"

type deinitRecord struct {
	ID      string   `json:"id"`
	Path    string   `json:"path"`
	Time    string   `json:"time"`
	Moved   string   `json:"moved"`             // where .om went
	Volumes []string `json:"volumes,omitempty"` // kept in the engine, no longer tracked by a workspace
	Deleted []string `json:"deleted,omitempty"`
	History bool     `json:"history"` // the deploy history and trusted signers were kept
}

// cmdDeinit is the opposite of `om init`: it stops the workspace, forgets what om keeps for it and moves its .om folder
// out of the way. Services, data, volumes (unless --volumes) and .git are never touched.
func (a *App) cmdDeinit(root string, ns Namespace) error {
	id, err := a.wsID(root)
	if err != nil {
		return err
	}
	if v, ok := workspace.ReadLocal(root).Get("workspace_id"); ok && v != "" {
		return Die("%s is a preview: remove it with `om preview rm <branch>`.", id)
	}
	rt := a.Runtime()
	var own []string // the workspace's own named volumes that exist in the engine
	names, err := a.volumeNames(root, id, rt)
	if err != nil && ns.Bool("volumes") {
		return Die("Not removed: %s", err)
	}
	seen := map[string]bool{}
	candidates := make([]string, 0, len(names))
	for _, k := range sortedKeys(names) {
		candidates = append(candidates, names[k])
	}
	// What compose created carries its project label even when a compose file no longer parses.
	labelled := a.Run([]string{rt, "volume", "ls", "--filter", "label=com.docker.compose.project=" + id, "--format", "{{.Name}}"})
	if labelled.Code == 0 {
		candidates = append(candidates, strings.Fields(labelled.Stdout)...)
	}
	for _, v := range candidates {
		if !seen[v] && a.Run([]string{rt, "volume", "inspect", v}).Code == 0 {
			seen[v] = true
			own = append(own, v)
		}
	}
	var volumes []string
	if ns.Bool("volumes") {
		volumes = own
	}

	a.p("\n\033[1m🧹 Deinit %s\033[0m", id)
	a.p("  Stops its services%s, forgets its routes, ports, outbound rules and networks, and moves %s to the trash.",
		map[bool]string{true: " and the Global Core", false: ""}[ns.Bool("core")], filepath.Join(root, ".om"))
	if len(volumes) > 0 {
		a.p("  Kept: services, data, .git. \033[31mDeleted for good: volumes %s\033[0m", strings.Join(volumes, ", "))
	} else {
		a.p("  Kept: services, data, volumes, .git.")
	}
	if !ns.Bool("yes") {
		if !a.Interactive {
			return Die("om deinit stops services and removes om's records: run it in a terminal, or add --yes.")
		}
		fmt.Fprintf(a.Out, "  Type the workspace name (%s) to go on: ", id)
		line, _ := a.In.ReadString('\n')
		if strings.TrimSpace(line) != id {
			a.p("  Not removed.")
			return Exit(1)
		}
	}

	trash := filepath.Join(a.D.State, "trash", id+"-"+a.Now().Format("20060102-150405"))
	if err := os.MkdirAll(trash, 0o755); err != nil {
		return Die("Not removed: %s", err)
	}
	if err := a.cmdStop(root, Namespace{"target": nil}, ns.Bool("core")); err != nil {
		return err
	}
	for _, v := range volumes {
		if r := a.Run([]string{rt, "volume", "rm", v}); r.Code != 0 {
			a.p("  \033[33m⚠ Volume %s stays: %s\033[0m", v, strings.TrimSpace(r.Stderr))
		}
	}

	dest := filepath.Join(trash, ".om")
	os.Rename(filepath.Join(root, ".om"), dest)
	if _, err := os.Stat(filepath.Join(root, ".om")); err == nil { // another drive: keep it beside the original
		dest = filepath.Join(root, ".om.removed-"+a.Now().Format("20060102-150405"))
		if err := os.Rename(filepath.Join(root, ".om"), dest); err != nil {
			return Die("Not removed: %s", err)
		}
	}

	rec := deinitRecord{ID: id, Path: root, Time: a.Now().Format(time.RFC3339), Moved: dest, History: !ns.Bool("history")}
	if len(volumes) > 0 {
		rec.Deleted = volumes
	} else {
		rec.Volumes = own
	}
	if b, err := json.MarshalIndent(rec, "", "  "); err == nil {
		os.WriteFile(filepath.Join(trash, deinitRecordFile), append(b, '\n'), 0o600)
	}
	a.Reg.Update(func(w registry_Workspaces) error { delete(w, id); return nil })
	if _, err := a.Syncer.PruneOrphanRoutes(rt, true, true, false); err != nil {
		a.p("  \033[33m⚠ Old routes remain: %s\033[0m", err)
	}
	a.forgetWorkspace(rt, id, ns.Bool("history"))

	a.p("\033[32m✓ %s is no longer an om workspace.\033[0m Bring it back with `om undeinit` in %s.", id, root)
	a.p("  .om/config.json and .om/lock.json may be tracked in git: `git status` shows them as deleted.")
	if len(own) > 0 && len(volumes) == 0 {
		a.p("  \033[33mIts volumes are kept, and om no longer tracks them: %s\033[0m", strings.Join(own, ", "))
		a.p("  A workspace with the same id and compose files picks them up again. To delete them for good: %s volume rm %s", rt, strings.Join(own, " "))
	}
	if !ns.Bool("history") {
		a.p("  Its deploy history and trusted signers stay in %s (--history removes them).", filepath.Join(a.D.State, "generations", id))
	}
	return nil
}
