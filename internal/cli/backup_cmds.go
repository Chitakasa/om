package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Chitakasa/om/internal/backup"
	"github.com/Chitakasa/om/internal/sched"
	"github.com/Chitakasa/om/internal/settings"
	"github.com/Chitakasa/om/internal/workspace"
)

// backupBase is OM_BACKUP_DIR: where backups go.
func (a *App) backupBase() string {
	v := strings.TrimSpace(a.Settings().Get("OM_BACKUP_DIR", "auto"))
	if v == "" || v == "auto" {
		return filepath.Join(a.D.State, "backups")
	}
	return v
}

// backupKeep is --keep, or OM_BACKUP_KEEP, or 7.
func (a *App) backupKeep(ns Namespace) int {
	if n := ns.Int("keep"); n > 0 {
		return n
	}
	if n, err := strconv.Atoi(strings.TrimSpace(a.Settings().Get("OM_BACKUP_KEEP", "7"))); err == nil && n >= 1 {
		return n
	}
	return 7
}

func (a *App) backupEngine(rt string) backup.Engine {
	return backup.Engine{RT: rt, Image: a.probeImage(),
		Run: func(argv []string) (string, int) {
			r := a.Run(argv)
			return r.Stdout + r.Stderr, r.Code
		},
		HostPath: settings.ComposePath,
		Running:  func(n string) bool { return a.Eng.ContainerRunning(rt, n) },
		Stop:     func(names []string) bool { return a.Run(append([]string{rt, "stop", "-t", "30"}, names...)).Code == 0 },
		Start: func(names []string) bool {
			return a.Run(a.Eng.Lifecycle(rt, append([]string{"start"}, names...)...)).Code == 0
		},
		Dump: func(container, cmd, file string) (string, int) {
			f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
			if err != nil {
				return err.Error(), 1
			}
			errText, code := a.Pipe([]string{rt, "exec", container, "sh", "-c", cmd}, nil, f)
			if cerr := f.Close(); cerr != nil && code == 0 {
				return cerr.Error(), 1
			}
			return errText, code
		},
		Feed: func(container, cmd, file string) (string, int) {
			f, err := os.Open(file)
			if err != nil {
				return err.Error(), 1
			}
			defer f.Close()
			return a.Pipe([]string{rt, "exec", "-i", container, "sh", "-c", cmd}, f, io.Discard)
		},
		Ready: func(container string) bool { return a.backupReady(rt, container) },
	}
}

// backupReady waits (up to 90 s) for a started container to run and, when it has a health check, to be healthy.
func (a *App) backupReady(rt, container string) bool {
	for i := 0; i < 45; i++ {
		r := a.Run([]string{rt, "inspect", "-f", "{{.State.Running}} {{if .State.Health}}{{.State.Health.Status}}{{end}}", container})
		f := strings.Fields(r.Stdout)
		switch {
		case r.Code != 0:
		case len(f) == 1 && f[0] == "true":
			return true // running, no health check
		case len(f) == 2 && f[0] == "true" && f[1] == "healthy":
			return true
		case len(f) == 2 && f[1] == "unhealthy":
			return false
		}
		a.Sleep(2 * time.Second)
	}
	return false
}

// backupFolders reads every compose folder of the workspace (or the one target) through the engine's compose config.
func (a *App) backupFolders(root, target, rt string) ([]backup.Folder, error) {
	wsID, err := a.wsID(root)
	if err != nil {
		return nil, err
	}
	env := a.wsEnv(root, wsID, rt)
	dirs := workspace.DiscoverComposeDirs(root, target)
	if target != "" && len(dirs) == 0 {
		return nil, fmt.Errorf("no service or project named %q", target)
	}
	var out []backup.Folder
	for _, t := range dirs {
		cf, _ := workspace.FindComposeFile(t.Dir)
		c := a.composeConfig(rt, cf, env)
		if c.err != "" {
			return nil, fmt.Errorf("%s: %s", filepath.Base(t.Dir), c.err)
		}
		names, _ := workspace.ServiceContainers(rt, root, t.Dir)
		out = append(out, backup.Folder{Name: filepath.Base(t.Dir), Containers: names, Config: c.cfg})
	}
	return out, nil
}

// gitHead is the workspace's commit and whether its tree has changes ("" outside git).
func (a *App) gitHead(root string) (string, bool) {
	r := a.Run([]string{"git", "-C", root, "rev-parse", "HEAD"})
	if r.Code != 0 {
		return "", false
	}
	d := a.Run([]string{"git", "-C", root, "status", "--porcelain"})
	return strings.TrimSpace(r.Stdout), strings.TrimSpace(d.Stdout) != ""
}

// inGit reports a folder that has files git tracks (nil outside a git repository: everything is data).
func (a *App) inGit(root string) func(string) bool {
	if a.Run([]string{"git", "-C", root, "rev-parse", "--is-inside-work-tree"}).Code != 0 {
		return nil
	}
	return func(abs string) bool {
		r := a.Run([]string{"git", "-C", root, "ls-files", "--", abs})
		return r.Code == 0 && strings.TrimSpace(r.Stdout) != ""
	}
}

func sizeText(n int64) string {
	f, units := float64(n), []string{"B", "kB", "MB", "GB", "TB"}
	i := 0
	for f >= 1000 && i < len(units)-1 {
		f /= 1000
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f %s", f, units[i])
}

// backupWorkspace makes one backup of a workspace and keeps the newest keep (keep < 1: removes nothing).
func (a *App) backupWorkspace(root, target string, live bool, keep int) (string, error) {
	wsID, err := a.wsID(root)
	if err != nil {
		return "", err
	}
	rt := a.Runtime()
	folders, err := a.backupFolders(root, target, rt)
	if err != nil {
		return "", err
	}
	commit, dirty := a.gitHead(root)
	a.p("\n\033[1m💾 Backing up %s\033[0m", wsID)
	o := backup.Options{Base: a.backupBase(), Workspace: wsID, Root: root, OM: a.Version, Commit: commit, Dirty: dirty,
		Live: live, Now: a.Now(), Out: a.Out}
	dir, m, err := backup.Create(a.backupEngine(rt), o, folders, a.inGit(root))
	if err != nil {
		return "", err
	}
	var total int64
	for _, it := range m.Items {
		total += it.Size
	}
	a.p("\033[32m✓ Backup %s\033[0m  %d file(s), %s\n    %s", filepath.Base(dir), len(m.Items), sizeText(total), dir)
	for _, s := range m.NotIncluded {
		a.p("  \033[90mnot included: %s (%s): %s\033[0m", s.Source, s.Folder, s.Reason)
	}
	if live {
		a.p("  \033[33m⚠ Copied while running (--live): a database may need its own repair when restored.\033[0m")
	}
	if keep >= 1 {
		if removed, err := backup.Prune(o.Base, wsID, keep); err != nil {
			a.p("  \033[33m⚠ Could not remove older backups: %s\033[0m", err)
		} else if len(removed) > 0 {
			a.p("  Removed %d older backup(s); keeping %d.", len(removed), keep)
		}
	}
	return dir, nil
}

func (a *App) cmdBackup(root string, ns Namespace) error {
	switch ns.Str("action") {
	case "list":
		return a.backupList(root, ns)
	case "verify":
		return a.backupVerify(root, ns.Str("arg"))
	case "schedule":
		return a.backupSchedule(ns)
	}
	if every := ns.Int("every"); ns.Bool("scheduled") && every > 1 {
		// every N years: the timer fires each year, this run only goes ahead when N years have passed
		if last, ok := a.lastScheduledBackup(); ok && !scheduledBackupDue(last, a.Now(), every) {
			a.p("  Not due: the last scheduled backup was in %d, and this schedule runs every %d years.", last.Year(), every)
			return nil
		}
		err := a.backupNow(root, ns)
		if err == nil {
			a.markScheduledBackup()
		}
		return err
	}
	return a.backupNow(root, ns)
}

// scheduledBackupDue: a schedule of every N years runs when N calendar years have passed since the last scheduled run.
func scheduledBackupDue(last, now time.Time, everyYears int) bool {
	return now.Year()-last.Year() >= everyYears
}

// scheduledBackupStamp is the file that remembers when a scheduled backup last ran (for "every N years").
func (a *App) scheduledBackupStamp() string { return filepath.Join(a.D.State, "backup-scheduled.last") }

func (a *App) lastScheduledBackup() (time.Time, bool) {
	b, err := os.ReadFile(a.scheduledBackupStamp())
	if err != nil {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(string(b)))
	return t, err == nil
}

func (a *App) markScheduledBackup() {
	_ = os.WriteFile(a.scheduledBackupStamp(), []byte(a.Now().Format(time.RFC3339)+"\n"), 0o600)
}

func (a *App) backupNow(root string, ns Namespace) error {
	live, keep := ns.Bool("live"), a.backupKeep(ns)
	if ns.Bool("all") {
		reg := a.Reg.Read()
		var failed []string
		for _, id := range sortedKeys(reg) {
			p, _ := reg[id]["path"].(string)
			if st, err := os.Stat(filepath.Join(p, ".om", "config.json")); err != nil || st.IsDir() {
				continue
			}
			if _, err := a.backupWorkspace(p, "", live, keep); err != nil {
				if errors.Is(err, backup.ErrNothing) {
					a.p("\n  %s: nothing to back up", id)
					continue
				}
				a.p("  \033[31m✗ %s: %s\033[0m", id, err)
				failed = append(failed, id)
			}
		}
		if len(failed) > 0 {
			if ns.Bool("scheduled") {
				a.Notify.Notify("om backup failed", strings.Join(failed, ", ")+": run `om backup` in that workspace to see why", "backup-failed")
			}
			return Exit(1)
		}
		return nil
	}
	if root == "" {
		return Die("%s", notWorkspace)
	}
	_, err := a.backupWorkspace(root, ns.Str("arg"), live, keep)
	if errors.Is(err, backup.ErrNothing) {
		a.p("  %s", err)
		return nil
	}
	if err != nil {
		if ns.Bool("scheduled") {
			a.Notify.Notify("om backup failed", err.Error(), "backup-failed")
		}
		return Die("%s", err)
	}
	return nil
}

func (a *App) backupList(root string, ns Namespace) error {
	if root == "" {
		return Die("%s", notWorkspace)
	}
	wsID, err := a.wsID(root)
	if err != nil {
		return err
	}
	entries := backup.List(a.backupBase(), wsID)
	if ns.Bool("json") {
		out := []any{}
		for _, e := range entries {
			item := map[string]any{"name": e.Stamp, "folder": e.Dir, "ok": e.Err == nil, "created": e.Manifest.Created,
				"files": len(e.Manifest.Items), "size": e.Size(), "live": e.Manifest.Live, "commit": e.Manifest.Commit}
			if e.Err != nil {
				item["error"] = e.Err.Error()
			}
			out = append(out, item)
		}
		a.EmitJSON(out)
		return nil
	}
	a.p("\n\033[1mBACKUPS of %s\033[0m  (%s)", wsID, filepath.Join(a.backupBase(), wsID))
	a.p("%s", strings.Repeat("═", 78))
	if len(entries) == 0 {
		a.p("  None yet. `om backup` makes one.\n")
		return nil
	}
	for _, e := range entries {
		if e.Err != nil {
			a.p("  %s  \033[31munreadable: %s\033[0m", e.Stamp, e.Err)
			continue
		}
		note := ""
		if e.Manifest.Live {
			note = "  (live)"
		}
		a.p("  %s  %3d file(s)  %10s%s", e.Stamp, len(e.Manifest.Items), sizeText(e.Size()), note)
	}
	a.p("\n  Check one: om backup verify <name>    Put one back: om restore <name>\n")
	return nil
}

func (a *App) backupVerify(root, arg string) error {
	if arg == "" {
		return Die("Usage: om backup verify <backup>")
	}
	wsID := ""
	if root != "" {
		wsID, _ = workspace.WorkspaceID(root)
	} else if backup.IsStamp(arg) {
		return Die("%s", notWorkspace)
	}
	dir, err := backup.Resolve(a.backupBase(), wsID, arg)
	if err != nil {
		return Die("%s", err)
	}
	m, problems := backup.Verify(dir)
	if len(problems) > 0 {
		a.p("\033[31m✗ %s does not check out:\033[0m", dir)
		for _, p := range problems {
			a.p("    %s", p)
		}
		return Exit(1)
	}
	a.p("\033[32m✓ %s checks out\033[0m: %d file(s) of workspace %s, made %s.", dir, len(m.Items), m.Workspace, m.Created)
	return nil
}

// backupCalendar turns `schedule <kind>` and its flags into a fixed time; ok is false for plain `daily` and `weekly`,
// which keep running at an interval since the last run, as before. It also says it in words.
func backupCalendar(kind string, ns Namespace) (cal sched.Calendar, words string, ok bool, err error) {
	at, day, month := ns.Str("at"), ns.Str("day"), ns.Str("month")
	every := 1
	if ns.Has("every") {
		every = ns.Int("every")
	}
	if kind != "yearly" && ns.Has("every") {
		return cal, "", false, fmt.Errorf("--every is for yearly (every N years)")
	}
	if every < 1 {
		return cal, "", false, fmt.Errorf("--every needs 1 or more years")
	}
	if month != "" && kind != "yearly" {
		return cal, "", false, fmt.Errorf("--month is for yearly")
	}
	if day != "" && kind == "daily" {
		return cal, "", false, fmt.Errorf("daily takes no --day (use weekly for a weekday, monthly for a day of the month)")
	}
	if (kind == "daily" || kind == "weekly") && at == "" && day == "" {
		return cal, "", false, nil // as before: every 24 hours / 7 days since the last run
	}
	if at == "" {
		at = "03:00"
	}
	h, m, good := sched.ParseClock(at)
	if !good {
		return cal, "", false, fmt.Errorf("--at is the time of day as HH:MM, for example 03:00 (got %q)", at)
	}
	cal = sched.Calendar{Hour: h, Minute: m}
	clock := fmt.Sprintf("%02d:%02d", h, m)
	dayNum := func() (int, error) {
		if day == "" {
			return 1, nil
		}
		n, e := strconv.Atoi(day)
		if e != nil || n < 1 || n > 31 {
			return 0, fmt.Errorf("--day is the day of the month, 1-31 (got %q)", day)
		}
		return n, nil
	}
	switch kind {
	case "daily":
		words = "every day at " + clock
	case "weekly":
		if day == "" {
			day = "mon"
		}
		wd, good := sched.ParseWeekday(day)
		if !good {
			return cal, "", false, fmt.Errorf("--day is a weekday for weekly: mon, tue, wed, thu, fri, sat or sun (got %q)", day)
		}
		cal.Weekday = wd
		words = "every " + wd + " at " + clock
	case "monthly":
		if cal.Day, err = dayNum(); err != nil {
			return cal, "", false, err
		}
		words = fmt.Sprintf("on day %d of every month at %s (months without that day are skipped)", cal.Day, clock)
	case "yearly":
		cal.Month = 1
		if month != "" {
			if cal.Month, good = sched.ParseMonth(month); !good {
				return cal, "", false, fmt.Errorf("--month is 1-12 or jan to dec (got %q)", month)
			}
		}
		if cal.Day, err = dayNum(); err != nil {
			return cal, "", false, err
		}
		when := fmt.Sprintf("on day %d of month %d at %s", cal.Day, cal.Month, clock)
		if every == 1 {
			words = "every year " + when
		} else {
			words = fmt.Sprintf("every %d years %s", every, when)
		}
	}
	return cal, words, true, cal.Validate()
}

func (a *App) backupSchedule(ns Namespace) error {
	switch kind := ns.Str("arg"); kind {
	case "daily", "weekly", "monthly", "yearly":
		cal, words, fixed, err := backupCalendar(kind, ns)
		if err != nil {
			return Die("%s", err)
		}
		args := []string{"backup", "now", "--all", "--scheduled"}
		if ns.Bool("live") {
			args = append(args, "--live")
		}
		if kind == "yearly" && ns.Int("every") > 1 {
			args = append(args, "--every", strconv.Itoa(ns.Int("every")))
		}
		var ok bool
		if fixed {
			ok, err = a.Sched.ScheduleCalendar("backup", args, cal, "om scheduled backups")
		} else {
			minutes := 1440
			if kind == "weekly" {
				minutes = 7 * 1440
			}
			words = kind
			ok, err = a.Sched.Schedule("backup", args, minutes, "om scheduled backups", "15min")
		}
		if err != nil {
			return Die("%s", err)
		}
		if !ok {
			a.p("\033[31m✗ Backups are not scheduled: the scheduler would not start its timer (see above).\033[0m")
			return Exit(1)
		}
		a.p("\033[32m✓ Every workspace is backed up %s\033[0m (to %s; the services with data stop for a moment).", words, a.backupBase())
		a.p("  A failed backup sends a notification (om notify).")
	case "off":
		if !a.Sched.Unschedule("backup") {
			a.p("\033[31m✗ Scheduled backups are still on: the scheduler would not remove them (see above). Try again.\033[0m")
			return Exit(1)
		}
		a.p("\033[32m✓ Scheduled backups off.\033[0m")
	case "", "status":
		a.p("  Scheduled backups: %s", a.Sched.ScheduleStatus("backup"))
	default:
		return Die("Usage: om backup schedule daily|weekly|monthly|yearly|off|status")
	}
	return nil
}

// cmdRestore puts a backup back: it must check out, the user types the workspace's name (or passes --yes), and the
// data as it is now is backed up first so a mistaken restore can be undone.
func (a *App) cmdRestore(root string, ns Namespace) error {
	wsID, err := a.wsID(root)
	if err != nil {
		return err
	}
	dir, err := backup.Resolve(a.backupBase(), wsID, ns.Str("backup"))
	if err != nil {
		return Die("%s", err)
	}
	m, problems := backup.Verify(dir)
	if len(problems) > 0 {
		return Die("Not restored: %s does not check out: %s", dir, strings.Join(problems, "; "))
	}
	if m.Workspace != wsID {
		return Die("Not restored: %s is a backup of workspace %q, and this is %q.", dir, m.Workspace, wsID)
	}
	a.p("\n\033[1m♻️  Restore %s from %s\033[0m  (made %s)", wsID, filepath.Base(dir), m.Created)
	for _, it := range m.Items {
		a.p("    %s %s (%s)", it.Kind, it.Name, it.Folder)
	}
	if head, _ := a.gitHead(root); m.Commit != "" && head != "" && head != m.Commit {
		a.p("  \033[33m⚠ The workspace is now at commit %.8s; the backup was made at %.8s. Data from another version may need that version's code.\033[0m", head, m.Commit)
	}
	if !ns.Bool("yes") {
		if !a.Interactive {
			return Die("om restore replaces data: run it in a terminal, or add --yes.")
		}
		fmt.Fprintf(a.Out, "  This replaces the data above. Type the workspace's name (%s) to go on: ", wsID)
		line, _ := a.In.ReadString('\n')
		if strings.TrimSpace(line) != wsID {
			a.p("  Not restored.")
			return Exit(1)
		}
	}
	a.p("  First, a backup of the data as it is now (so this can be undone):")
	safety, err := a.backupWorkspace(root, "", false, 0)
	if err != nil && !errors.Is(err, backup.ErrNothing) {
		return Die("Not restored: backing up the current data failed: %s", err)
	}
	rt := a.Runtime()
	folders, err := a.backupFolders(root, "", rt)
	if err != nil {
		return restoreRefusal(err)
	}
	a.p("\n  Restoring:")
	if err := backup.Restore(a.backupEngine(rt), backup.Options{Workspace: wsID, Root: root, Out: a.Out}, dir, folders); err != nil {
		msg := "Restore failed: " + err.Error()
		if safety != "" {
			msg += "\n  The data as it was before is in " + safety + " (om restore " + filepath.Base(safety) + ")."
		}
		return Die("%s", msg)
	}
	a.p("\033[32m✓ Restored %s from %s.\033[0m", wsID, filepath.Base(dir))
	if safety != "" {
		a.p("  To undo: om restore %s", filepath.Base(safety))
	}
	a.p("  If a service was not running before, `om start` starts it on the restored data.")
	return nil
}

// restoreRefusal is what om says when it cannot list the services that use the data: putting data under a service that
// is running can corrupt it, so without that list nothing is changed.
func restoreRefusal(cause error) error {
	return Die("Not restored: om cannot tell which services use this data (%s), so it cannot stop them first.\n  Fix that, or stop the services with `om stop`, and run it again.", cause)
}
