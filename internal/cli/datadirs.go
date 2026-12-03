package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/Chitakasa/om/internal/workspace"
)

// subuidFile lists the user ranges each account may use in its containers (a test replaces it).
var subuidFile = "/etc/subuid"

// containerCanBe reports whether uid exists inside this account's rootless containers: the account itself, or one of
// the ranges /etc/subuid gives it. known is false when it gives none there (they may come from elsewhere).
func containerCanBe(uid, own uint32, subuid string, names ...string) (can, known bool) {
	for _, line := range strings.Split(subuid, "\n") {
		f := strings.Split(strings.TrimSpace(line), ":")
		if len(f) != 3 || !containsStr(names, f[0]) {
			continue
		}
		from, err1 := strconv.ParseUint(f[1], 10, 32)
		n, err2 := strconv.ParseUint(f[2], 10, 32)
		if err1 != nil || err2 != nil {
			continue
		}
		known = true
		can = can || (uint64(uid) >= from && uint64(uid) < from+n)
	}
	return can || uid == own, known
}

// dataMount is a folder inside the workspace that a service mounts writable.
type dataMount struct{ dir, service, source, user, image string }

func within(base, path string) bool {
	rel, err := filepath.Rel(base, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func dataMounts(root string, configs map[string]map[string]any) []dataMount {
	var out []dataMount
	for _, dir := range sortedKeys(configs) {
		services, _ := configs[dir]["services"].(map[string]any)
		for _, name := range sortedKeys(services) {
			svc, _ := services[name].(map[string]any)
			user, _ := svc["user"].(string)
			image, _ := svc["image"].(string)
			volumes, _ := svc["volumes"].([]any)
			for _, v := range volumes {
				m, _ := v.(map[string]any)
				source, _ := m["source"].(string)
				if m["type"] != "bind" || m["read_only"] == true || source == "" || !within(root, source) {
					continue
				}
				out = append(out, dataMount{dir, name, source, user, image})
			}
		}
	}
	return out
}

// isData reports a folder om may offer to hand to a service: not the workspace or a folder holding the compose file
// (that is the project itself), not one with files git tracks (source or configuration someone edits), and not a link
// that leads out of the workspace.
func (a *App) isData(root string, m dataMount) bool {
	real, err := filepath.EvalSymlinks(m.source)
	realRoot, err2 := filepath.EvalSymlinks(root)
	if err != nil || err2 != nil || real == realRoot || !within(realRoot, real) || within(m.source, m.dir) {
		return false
	}
	if st, err := os.Stat(real); err != nil || !st.IsDir() {
		return false
	}
	tracked := a.Run([]string{"git", "-C", root, "ls-files", "--", m.source})
	return tracked.Code != 0 || strings.TrimSpace(tracked.Stdout) == ""
}

var idOutput = regexp.MustCompile(`uid=(\d+)(?:\([^)]*\))? gid=(\d+)`)

// appUser is the user and group a service's process starts as: its `user:`, else the image's. A name is looked up in
// the image itself. ok is false when neither tells.
func (a *App) appUser(rt string, m dataMount) (uid, gid int, ok bool) {
	if m.image == "" {
		return 0, 0, false
	}
	user := m.user
	if user == "" {
		r := a.Run([]string{rt, "image", "inspect", "--format", "{{.Config.User}}", m.image})
		if r.Code != 0 {
			return 0, 0, false
		}
		user = strings.TrimSpace(r.Stdout)
	}
	if user == "" {
		return 0, 0, true
	}
	name, group, _ := strings.Cut(user, ":")
	n, errN := strconv.Atoi(name)
	g, errG := strconv.Atoi(group)
	if errN == nil && errG == nil {
		return n, g, true
	}
	r := a.Run([]string{rt, "run", "--rm", "--pull", "never", "--network", "none", "--cap-drop", "all", "--user", user, "--entrypoint", "id", m.image})
	if f := idOutput.FindStringSubmatch(r.Stdout); r.Code == 0 && f != nil {
		uid, _ = strconv.Atoi(f[1])
		gid, _ = strconv.Atoi(f[2])
		return uid, gid, true
	}
	if errN == nil {
		return n, n, true // an image without `id`: the usual pairing
	}
	return 0, 0, false
}

// checkDataFolders names the folders services mount but cannot write, which they report in errors of their own that
// do not say why. A folder of an account the containers do not have (root, after a copy made with sudo) needs sudo,
// so om prints the commands. A folder of this account, while the app runs as a user of its own, om hands to that user
// on a yes.
func (a *App) checkDataFolders(rt, root string, configs map[string]map[string]any, env []string) {
	if a.GOOS != "linux" {
		return
	}
	subuid, err := os.ReadFile(subuidFile)
	if err != nil {
		return
	}
	own, account := uint32(os.Getuid()), a.Getenv("USER")
	names := []string{account, strconv.Itoa(os.Getuid())}
	if _, known := containerCanBe(own, own, string(subuid), names...); !known {
		return
	}
	a.judgeDataFolders(rt, root, configs, env, own, account, fileOwner, func(uid uint32) bool {
		can, _ := containerCanBe(uid, own, string(subuid), names...)
		return can
	})
}

func (a *App) judgeDataFolders(rt, root string, configs map[string]map[string]any, env []string, own uint32, account string,
	owner func(string) (uint32, fs.FileMode, bool), can func(uint32) bool) {
	for _, m := range dataMounts(root, configs) {
		uid, mode, ok := owner(m.source)
		if !ok || mode&0o002 != 0 {
			continue
		}
		foreign := !can(uid)
		if !foreign && (uid != own || !a.isData(root, m)) { // another container user's folder was given to it on purpose
			continue
		}
		appUID, appGID, known := a.appUser(rt, m)
		quoted := "'" + strings.ReplaceAll(m.source, "'", `'\''`) + "'"
		if foreign {
			a.p("  \033[33m⚠ %s: %s belongs to uid %d, which your containers cannot write as (copied with sudo?).\033[0m\n      sudo chown -R %s: %s", m.service, m.source, uid, account, quoted)
			if known && appUID != 0 {
				a.p("      %s unshare chown -R %d:%d %s", rt, appUID, appGID, quoted)
			}
			continue
		}
		// container root is this account: only an app with a user of its own is shut out
		if !known || appUID == 0 || (appGID == 0 && mode&0o020 != 0) {
			continue
		}
		command := []string{rt, "unshare", "chown", "-R", strconv.Itoa(appUID) + ":" + strconv.Itoa(appGID), m.source}
		shown := strings.Join(command[:5], " ") + " " + quoted
		a.p("  \033[33m⚠ %s runs as user %d and cannot write %s, which is yours.\033[0m", m.service, appUID, m.source)
		if !a.Confirm("  Hand that folder to the app? om runs `" + shown + "` (you then reach its files through `" + rt + " unshare`)") {
			a.p("      %s", shown)
			continue
		}
		if r := a.Run(command); r.Code != 0 {
			a.p("  \033[31m✗ %s\033[0m", strings.TrimSpace(r.Stderr))
			continue
		}
		cf, _ := workspace.FindComposeFile(m.dir)
		a.RunIn(workspace.Compose(rt, cf, "restart", m.service), m.dir, env)
		a.p("  \033[32m✓ %s can write its folder now; restarted.\033[0m", m.service)
	}
}
