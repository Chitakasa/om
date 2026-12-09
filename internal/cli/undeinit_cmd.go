package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"

	"github.com/Chitakasa/om/internal/workspace"
)

type deinitEntry struct {
	Name string // the trash entry's folder name
	Dir  string
	deinitRecord
}

// deinitEntries reads the records `om deinit` left in <state>/trash, oldest first.
func (a *App) deinitEntries() []deinitEntry {
	base := filepath.Join(a.D.State, "trash")
	ents, _ := os.ReadDir(base)
	var out []deinitEntry
	for _, e := range ents {
		b, err := os.ReadFile(filepath.Join(base, e.Name(), deinitRecordFile))
		if err != nil {
			continue
		}
		var r deinitRecord
		if json.Unmarshal(b, &r) == nil && r.ID != "" {
			out = append(out, deinitEntry{e.Name(), filepath.Join(base, e.Name()), r})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// cmdUndeinit brings back a workspace that `om deinit` removed: .om moves back into the folder (the current one) and
// the workspace is registered again. Nothing starts; volumes it kept reattach by themselves under the same id.
func (a *App) cmdUndeinit(ns Namespace) error {
	rt := a.Runtime()
	entries := a.deinitEntries()
	volumeState := func(v string) string {
		if a.Run([]string{rt, "volume", "inspect", v}).Code == 0 {
			return "present"
		}
		return "gone"
	}
	if ns.Bool("list") {
		a.p("\n\033[1mDEINITED WORKSPACES\033[0m")
		if len(entries) == 0 {
			a.p("  None. `om deinit` leaves a record here.\n")
			return nil
		}
		for _, e := range entries {
			a.p("  %s  %s  %s", ljust(e.Name, 32), ljust(e.ID, 14), e.Path)
			for _, v := range e.Volumes {
				a.p("      volume %s (%s)", v, volumeState(v))
			}
			for _, v := range e.Deleted {
				a.p("      volume %s (deleted by deinit)", v)
			}
		}
		a.p("")
		return nil
	}
	wd, err := os.Getwd()
	if err != nil {
		return Die("%s", err)
	}
	if _, err := os.Stat(filepath.Join(wd, ".om")); err == nil {
		return Die("%s already has an .om folder.", wd)
	}
	var pick *deinitEntry
	for i := range entries {
		e := &entries[i]
		if name := ns.Str("entry"); name != "" {
			if e.Name == name {
				pick = e
			}
		} else if sameDir(e.Path, wd) {
			pick = e // the newest: entries are oldest first
		}
	}
	if pick == nil {
		return Die("No deinited workspace for %s. `om undeinit --list` shows what can be brought back.", wd)
	}
	if _, err := os.Stat(pick.Moved); err != nil {
		return Die("Its .om is no longer at %s.", pick.Moved)
	}
	if err := os.Rename(pick.Moved, filepath.Join(wd, ".om")); err != nil { // another drive: copy, then delete
		if err := copyTree(pick.Moved, filepath.Join(wd, ".om")); err != nil {
			os.RemoveAll(filepath.Join(wd, ".om"))
			return Die("Not restored: %s", err)
		}
		os.RemoveAll(pick.Moved)
	}
	id, err := workspace.WorkspaceID(wd)
	if err == nil {
		err = workspace.Register(a.Reg, wd, id)
	}
	if err != nil {
		os.Rename(filepath.Join(wd, ".om"), pick.Moved)
		return Die("Not restored: %s", err)
	}
	os.RemoveAll(pick.Dir)
	a.p("\033[32m✓ %s is an om workspace again.\033[0m Run `om start` to bring its services up.", id)
	for _, v := range pick.Volumes {
		if volumeState(v) == "present" {
			a.p("  Volume %s is still there and is picked up again.", v)
		} else {
			a.p("  \033[33m⚠ Volume %s is gone: its data is not restored.\033[0m", v)
		}
	}
	for _, v := range pick.Deleted {
		a.p("  \033[33m⚠ Volume %s was deleted by deinit: its data is not restored.\033[0m", v)
	}
	if !pick.History {
		a.p("  \033[33m⚠ The deploy history and trusted signers were deleted with `--history`.\033[0m")
	}
	return nil
}

func sameDir(a, b string) bool {
	ra, ea := filepath.EvalSymlinks(a)
	rb, eb := filepath.EvalSymlinks(b)
	if ea != nil || eb != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return ra == rb
}
