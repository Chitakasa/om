package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Chitakasa/om/internal/secrets"
)

// Apps need passwords and keys (the compose file calls them secrets). om keeps each one encrypted next to the
// service, asks for it where it is needed (om add, om start) and can make a random one, so nobody has to know the
// commands first.

// rootOf is the workspace folder that holds dir, "" when there is none.
func rootOf(dir string) string {
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ".om", "config.json")); err == nil {
			return d
		}
		if filepath.Dir(d) == d {
			return ""
		}
	}
}

// secretsReady makes this machine able to encrypt for the workspace: its key, and its entry in the recipients.
func (a *App) secretsReady(root, rt string) (host, owner string, added bool, err error) {
	if host, err = a.Age.HostRecipient(rt); err != nil {
		return
	}
	if f := strings.Fields(a.mySignerLine()); len(f) > 2 {
		owner = strings.Join(f[2:min(4, len(f))], " ")
	}
	added, err = secrets.WriteRecipients(root, host, owner)
	return
}

// writeSecret stores a value encrypted as dir/secrets/<name>.age, and removes the empty folder the compose engine makes
// where it found no file.
func (a *App) writeSecret(root, rt, dir, name string, value []byte) error {
	enc, err := a.Age.Encrypt(rt, root, value)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(dir, "secrets"), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "secrets", name+".age"), enc, 0o644); err != nil {
		return err
	}
	if st, err := os.Stat(filepath.Join(dir, "secrets", name)); err == nil && st.IsDir() {
		os.Remove(filepath.Join(dir, "secrets", name))
	}
	return nil
}

// makePasswords gives each of names a strong random password, kept encrypted next to the service, and says so: nobody has
// to invent one (a typed one is often too short or too simple for the app), and nobody has to run a command first. The
// values are shown once and `om secrets show` prints one later. Only in a terminal: a scheduled start or a sync that
// finds a value missing (a machine that was never given the encrypted file) must not make a new password, which would
// no longer match what an existing database was created with. It returns false when it cannot.
func (a *App) makePasswords(root, rt, dir string, names []string) bool {
	if root == "" || (!a.Interactive && !a.makeSecrets) {
		return false
	}
	project := filepath.Base(dir)
	if _, _, _, err := a.secretsReady(root, rt); err != nil {
		a.p("  \033[31m%s\033[0m", err)
		return false
	}
	var made []string
	for _, n := range names {
		v := secrets.Generate()
		if err := a.writeSecret(root, rt, dir, n, []byte(v)); err != nil {
			a.p("  \033[31m%s\033[0m", err)
			return false
		}
		made = append(made, fmt.Sprintf("    %-20s %s", n, v))
	}
	a.p("\n  \033[1m%s\033[0m needs %d password%s or key%s: om made %s and keeps %s encrypted on this machine.", project, len(names),
		pick(len(names) == 1, "", "s"), pick(len(names) == 1, "", "s"), pick(len(names) == 1, "it", "them"), pick(len(names) == 1, "it", "them"))
	for _, m := range made {
		a.p("%s", m)
	}
	a.p("  Copy any you need to sign in. Lost one? `om secrets show %s/<name>` prints it again.", project)
	return true
}

// passwordHint tells how to give names a value when nobody could be asked.
func (a *App) passwordHint(project string, names []string) {
	for _, n := range names {
		a.p("        om secrets set %s/%s     (add --generate for a random password)", project, n)
	}
}

// existingData names the data a service already keeps: a named volume the engine has, or a writable bind folder that
// is not empty. A password made now would not match what an existing database was created with, so a person's
// `--make-secrets` is refused while any is found.
func (a *App) existingData(rt string, cfg map[string]any) []string {
	var found []string
	vols, _ := cfg["volumes"].(map[string]any)
	for _, k := range sortedKeys(vols) {
		spec, _ := vols[k].(map[string]any)
		if name, _ := spec["name"].(string); name != "" && a.Run([]string{rt, "volume", "inspect", name}).Code == 0 {
			found = append(found, k)
		}
	}
	services, _ := cfg["services"].(map[string]any)
	for _, s := range sortedKeys(services) {
		svc, _ := services[s].(map[string]any)
		list, _ := svc["volumes"].([]any)
		for _, v := range list {
			m, _ := v.(map[string]any)
			src, _ := m["source"].(string)
			if m["type"] != "bind" || src == "" || m["read_only"] == true {
				continue
			}
			if entries, err := os.ReadDir(src); err == nil && len(entries) > 0 {
				found = append(found, filepath.Base(src))
			}
		}
	}
	return found
}
