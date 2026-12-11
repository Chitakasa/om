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

// askPasswords gives each of names a value: a random password when the user presses Enter, or what they type (nothing
// shows). It returns false when it cannot (no terminal, a cancel, no workspace, the keys do not work).
func (a *App) askPasswords(root, rt, dir string, names []string) bool {
	if !a.Interactive || root == "" {
		return false
	}
	project := filepath.Base(dir)
	a.p("\n  \033[1m%s\033[0m needs %d password%s or key%s, kept encrypted on this machine.", project, len(names),
		pick(len(names) == 1, "", "s"), pick(len(names) == 1, "", "s"))
	a.p("  For each: press Enter and om makes a random one, or type your own (nothing shows as you type).")
	if _, _, _, err := a.secretsReady(root, rt); err != nil {
		a.p("  \033[31m%s\033[0m", err)
		return false
	}
	var made []string
	for _, n := range names {
		v := a.ReadPassword("    " + n + ": ")
		gen := v == ""
		if gen {
			v = secrets.Generate()
		}
		if err := a.writeSecret(root, rt, dir, n, []byte(v)); err != nil {
			a.p("  \033[31m%s\033[0m", err)
			return false
		}
		if gen {
			made = append(made, fmt.Sprintf("    %-20s %s", n, v))
		}
	}
	if len(made) > 0 {
		a.p("\n  om made these for you. Copy any you need to sign in; they are not shown again:")
		for _, m := range made {
			a.p("%s", m)
		}
	}
	return true
}

// passwordHint tells how to give names a value when nobody could be asked.
func (a *App) passwordHint(project string, names []string) {
	for _, n := range names {
		a.p("        om secrets set %s/%s     (add --generate for a random password)", project, n)
	}
}
