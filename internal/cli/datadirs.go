package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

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

// foreignFolders lists the writable folders inside the workspace that services mount but no container can write as,
// as "service\tpath\towner".
func foreignFolders(root string, configs map[string]map[string]any, owner func(string) (uint32, fs.FileMode, bool), can func(uint32) bool) []string {
	var out []string
	for _, dir := range sortedKeys(configs) {
		services, _ := configs[dir]["services"].(map[string]any)
		for _, name := range sortedKeys(services) {
			svc, _ := services[name].(map[string]any)
			volumes, _ := svc["volumes"].([]any)
			for _, v := range volumes {
				m, _ := v.(map[string]any)
				source, _ := m["source"].(string)
				if m["type"] != "bind" || m["read_only"] == true || source == "" {
					continue
				}
				if rel, err := filepath.Rel(root, source); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
					continue
				}
				if uid, mode, ok := owner(source); ok && mode&0o002 == 0 && !can(uid) {
					out = append(out, name+"\t"+source+"\t"+strconv.FormatUint(uint64(uid), 10))
				}
			}
		}
	}
	return out
}

// warnForeignData names data folders that belong to an account containers cannot write as (root, after a copy made
// with sudo): the service then fails with an error of its own that does not say so. om changes no ownership itself.
func (a *App) warnForeignData(root string, configs map[string]map[string]any) {
	if a.GOOS != "linux" {
		return
	}
	subuid, err := os.ReadFile("/etc/subuid")
	if err != nil {
		return
	}
	own, user := uint32(os.Getuid()), a.Getenv("USER")
	names := []string{user, strconv.Itoa(os.Getuid())}
	if _, known := containerCanBe(own, own, string(subuid), names...); !known {
		return
	}
	for _, f := range foreignFolders(root, configs, fileOwner, func(uid uint32) bool {
		can, _ := containerCanBe(uid, own, string(subuid), names...)
		return can
	}) {
		p := strings.Split(f, "\t")
		a.p("  \033[33m⚠ %s: %s belongs to uid %s, which your containers cannot write as (copied with sudo?).\033[0m\n"+
			"      sudo chown -R %s: '%s'\n      and, if the app runs as its own user (often 1000):  podman unshare chown -R 1000:1000 '%s'",
			p[0], p[1], p[2], user, p[1], p[1])
	}
}
