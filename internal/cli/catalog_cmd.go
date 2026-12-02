package cli

import (
	"strings"

	"github.com/Chitakasa/om/internal/scaffold"
)

func appJSON(x scaffold.App) map[string]any {
	kv := func(l []scaffold.KV) []any {
		out := []any{}
		for _, e := range l {
			out = append(out, e.Key+"="+e.Value)
		}
		return out
	}
	data := []any{}
	for _, d := range x.Data {
		data = append(data, d)
	}
	return map[string]any{"name": x.Name, "title": x.Title, "icon": x.Icon, "category": x.Category, "description": x.Desc,
		"image": x.Image, "port": x.Port, "data": data, "caps": append([]string{}, x.Caps...), "env": kv(x.Env), "labels": kv(x.Labels), "non_root": x.NonRoot,
		"verified": x.Verified, "note": x.Note}
}

// cmdCatalog lists the apps `om add --app` knows, or shows one.
func (a *App) cmdCatalog(ns Namespace) error {
	if name := ns.Str("app"); name != "" {
		x, ok := scaffold.FindApp(name)
		if !ok {
			return Die("No app %q in the catalog: `om catalog` lists them.", name)
		}
		if ns.Bool("json") {
			a.EmitJSON(appJSON(x))
			return nil
		}
		a.p("%s %s — %s", x.Icon, x.Title, x.Desc)
		a.p("  image:   %s", x.Image)
		a.p("  port:    %d", x.Port)
		if len(x.Data) > 0 {
			a.p("  data:    %s (managed volumes)", strings.Join(x.Data, ", "))
		}
		for _, e := range x.Env {
			a.p("  setting: %s=%s", e.Key, e.Value)
		}
		for _, e := range x.Labels {
			a.p("  label:   %s=%s", e.Key, e.Value)
		}
		if x.NonRoot {
			a.p("  runs as non-root: no capability at all")
		} else {
			a.p("  starts as root and switches user: keeps CHOWN, DAC_OVERRIDE, FOWNER, SETGID, SETUID")
		}
		if !x.Verified {
			a.p("  \033[33mnot yet started by om's own tests: tell us how it goes\033[0m")
		}
		if x.Note != "" {
			a.p("  then:    %s", x.Note)
		}
		a.p("\n  Add it: om add %s --app %s", x.Name, x.Name)
		return nil
	}
	if ns.Bool("json") {
		out := []any{}
		for _, x := range scaffold.Catalog {
			out = append(out, appJSON(x))
		}
		a.EmitJSON(out)
		return nil
	}
	for _, x := range scaffold.Catalog {
		mark := " "
		if !x.Verified {
			mark = "?"
		}
		a.p("  %s %s %-14s %-12s %s", x.Icon, mark, x.Name, x.Category, x.Desc)
	}
	a.p("\n  om catalog <app> shows one; om add <name> --app <app> adds it (? = not yet started by om's own tests).")
	return nil
}

// fillFromApp puts a catalog app's image, port, data, settings, labels and card into the `om add` arguments the user
// left out; what the user gave wins (a --label of the same key replaces the app's).
func fillFromApp(ns Namespace) (scaffold.App, error) {
	x, ok := scaffold.FindApp(ns.Str("app"))
	if !ok {
		return x, Die("No app %q in the catalog: `om catalog` lists them.", ns.Str("app"))
	}
	if ns.Str("image") != "" || ns.Str("from") != "" || ns.Str("run") != "" || ns.Bool("project") {
		return x, Die("--app brings its own image: it does not go with --image, --from, --run or --project")
	}
	set := func(k string, v any) {
		if cur, ok := ns[k]; !ok || cur == nil || cur == "" || cur == 0 {
			ns[k] = v
		}
	}
	set("name", x.Name)
	set("image", x.Image)
	set("port", x.Port)
	set("icon", x.Icon)
	set("desc", x.Desc)
	set("health", x.Health)
	pre := func(k string, vals []string) {
		ns[k] = append(append([]string{}, vals...), ns.List(k)...)
	}
	kv := func(l []scaffold.KV) []string {
		out := []string{}
		for _, e := range l {
			out = append(out, e.Key+"="+e.Value)
		}
		return out
	}
	pre("data", x.Data)
	pre("env", kv(x.Env))
	pre("label", kv(x.Labels))
	return x, nil
}
