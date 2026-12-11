package cli

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/Chitakasa/om/internal/scaffold"
)

var (
	absPathRE   = regexp.MustCompile(`^/[A-Za-z0-9_./-]*$`)
	secretishRE = regexp.MustCompile(`(?i)(^|_)(PASS(WORD)?|PASSWD|SECRET|TOKEN|API_?KEY|PRIVATE_?KEY|ACCESS_?KEY|KEY|CREDENTIALS?)($|_)`)
)

func volumeName(service string, taken []string) string {
	base := strings.ReplaceAll(strings.ToLower(service), " ", "-") + "-data"
	name := base
	for n := 2; ; n++ {
		clash := false
		for _, v := range taken {
			clash = clash || strings.HasPrefix(v, name+":")
		}
		if !clash {
			return name
		}
		name = base + strconv.Itoa(n)
	}
}

// healthHTTP is a check that works with whichever of curl and wget the image has.
func healthHTTP(port int) string {
	url := "http://127.0.0.1:" + strconv.Itoa(port) + "/"
	return "curl -fsS -o /dev/null " + url + " || wget -q -O /dev/null " + url
}

// addFlagArgs reads --label, --data, --env, --secret and --health into the request (--health http is resolved once the
// port is known).
func (a *App) addFlagArgs(args *scaffold.AddArgs, ns Namespace) error {
	for _, l := range ns.List("label") {
		k, v, ok := strings.Cut(l, "=")
		if !ok || k == "" || v == "" {
			return fmtErr("--label %q: write it as KEY=VALUE", l)
		}
		args.Extra = mergeKV(args.Extra, scaffold.KV{Key: k, Value: v})
	}
	for _, d := range ns.List("data") {
		if !absPathRE.MatchString(d) || d == "/" {
			return fmtErr("--data %q: give an absolute path inside the container, such as /var/lib/app", d)
		}
		args.Volumes = append(args.Volumes, volumeName(args.Name, args.Volumes)+":"+d)
	}
	for _, e := range ns.List("env") {
		k, v, ok := strings.Cut(e, "=")
		if !ok || !scaffold.ValidEnvKey(k) {
			return fmtErr("--env %q: write it as KEY=VALUE, with a name in capitals, digits and _", e)
		}
		args.Env = append(args.Env, scaffold.KV{Key: k, Value: v})
	}
	for _, s := range ns.List("secret") {
		name, via, has := strings.Cut(s, "=")
		if !scaffold.ValidSecretName(name) || has && !scaffold.ValidEnvKey(via) {
			return fmtErr("--secret %q: a name in lowercase letters, digits and _, optionally =SETTING (capitals, digits and _)", s)
		}
		args.Secrets = appendUnique(args.Secrets, name)
		if has {
			args.Env = append(args.Env, scaffold.KV{Key: via, Value: "/run/secrets/" + name})
		}
	}
	if h := ns.Str("health"); h != "" {
		args.Health = h
	}
	return nil
}

func fmtErr(format string, a ...any) error { return fmt.Errorf(format, a...) }

// mergeKV sets a label, replacing one with the same key.
func mergeKV(list []scaffold.KV, kv scaffold.KV) []scaffold.KV {
	for i := range list {
		if list[i].Key == kv.Key {
			list[i] = kv
			return list
		}
	}
	return append(list, kv)
}

func shellQuote(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\"'\\$`!&|;<>()*?[]{}#~") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
