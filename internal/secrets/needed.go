package secrets

import (
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/Chitakasa/om/internal/py"
)

// TemplateLabel is the label om reads on a secret of a compose file: a value built from other secrets, such as a
// database URL that holds the database password, written `postgres://app:{db_password}@db/app`. om fills it in when the
// service starts, so nobody builds it by hand and no value of its own is ever stored. It is a label because the compose
// engine keeps a secret's labels in `compose config --format json` and drops an `x-` extension there.
const TemplateLabel = "om.template"

// TemplateKey is the extension that was tried first; it is still read from a resolved config that has it.
const TemplateKey = "x-om-template"

var placeholderRE = regexp.MustCompile(`\{([A-Za-z0-9][A-Za-z0-9_.-]{0,63})\}`)

// Template is the built-value template of a secret definition of cfg, "" for an ordinary secret.
func Template(spec map[string]any) string {
	switch l := spec["labels"].(type) {
	case map[string]any:
		if t, ok := l[TemplateLabel].(string); ok {
			return t
		}
	case []any:
		for _, e := range l {
			if s, ok := e.(string); ok && strings.HasPrefix(s, TemplateLabel+"=") {
				return strings.TrimPrefix(s, TemplateLabel+"=")
			}
		}
	}
	if t, ok := spec[TemplateKey].(string); ok {
		return t
	}
	return ""
}

// Parts are the secret names a template uses.
func Parts(template string) []string {
	var out []string
	for _, m := range placeholderRE.FindAllStringSubmatch(template, -1) {
		out = append(out, m[1])
	}
	return out
}

// Fill replaces each {name} of a template by value(name); a name without a value is an error.
func Fill(template string, value func(name string) (string, error)) (string, error) {
	var err error
	out := placeholderRE.ReplaceAllStringFunc(template, func(m string) string {
		v, e := value(m[1 : len(m)-1])
		if e != nil && err == nil {
			err = e
		}
		return v
	})
	return out, err
}

// Needed lists the secrets a service of cfg (a normalized `compose config`) mounts from a file, by name, with that
// file. A secret that no service mounts, or that comes from an environment variable or inline content, is not needed.
func Needed(cfg map[string]any) map[string]string {
	defined, _ := cfg["secrets"].(map[string]any)
	services, _ := cfg["services"].(map[string]any)
	out := map[string]string{}
	for _, v := range services {
		svc, _ := v.(map[string]any)
		list, _ := svc["secrets"].([]any)
		for _, ref := range list {
			var key any = ref
			if r, ok := ref.(map[string]any); ok {
				key = r["source"]
			}
			spec, _ := defined[py.Str(key)].(map[string]any)
			if f := py.Str(spec["file"]); spec["file"] != nil && f != "" {
				out[py.Str(key)] = f
			}
		}
	}
	return out
}

// HasValue reports whether a secret's file has a value: its encrypted `<file>.age`, or the plain file itself.
func HasValue(file string) bool {
	for _, f := range []string{file + ".age", file} {
		if st, err := os.Stat(f); err == nil && st.Mode().IsRegular() {
			return true
		}
	}
	return false
}

// PartFile is where a secret named in a template keeps its value: next to the file of the secret that names it.
func PartFile(of, name string) string { return filepath.Join(filepath.Dir(of), name) }

// Missing lists, sorted, the secrets that have no value yet and that someone has to give one: starting without them
// would mount an empty folder where the app expects a file. A built value needs none of its own, only its parts.
func Missing(cfg map[string]any) []string {
	defined, _ := cfg["secrets"].(map[string]any)
	need := map[string]bool{}
	for name, file := range Needed(cfg) {
		spec, _ := defined[name].(map[string]any)
		if tpl := Template(spec); tpl != "" {
			for _, p := range Parts(tpl) {
				if !HasValue(PartFile(file, p)) {
					need[p] = true
				}
			}
		} else if !HasValue(file) {
			need[name] = true
		}
	}
	out := make([]string, 0, len(need))
	for n := range need {
		out = append(out, n)
	}
	sort.Strings(out)
	if len(out) == 0 {
		return nil
	}
	return out
}

// Generate is a random password of letters and digits (they need no quoting in a URL, a file or a command).
func Generate() string {
	const chars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(fmt.Sprintf("om: no random numbers: %v", err))
	}
	var s strings.Builder
	for _, c := range b {
		s.WriteByte(chars[int(c)%len(chars)]) // 256 is not a multiple of 62: the slight bias does not matter for a password this long
	}
	return s.String()
}
