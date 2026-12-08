package cli

import (
	"strings"

	"github.com/Chitakasa/om/internal/composefix"
	"github.com/Chitakasa/om/internal/py"
	"github.com/Chitakasa/om/internal/scaffold"
	"github.com/Chitakasa/om/internal/workspace"
)

// serviceLabels are the labels of the folder's service that carries them, as the engine resolves the compose file.
func (a *App) serviceLabels(root, name string) (map[string]string, error) {
	dir, err := workspace.ResolveTarget(root, name)
	if err != nil {
		return nil, err
	}
	wsID, err := a.wsID(root)
	if err != nil {
		return nil, err
	}
	rt := a.Runtime()
	cf, _ := workspace.FindComposeFile(dir)
	proj, err := loadProject(dir, cf)
	if err != nil {
		return nil, err
	}
	res := a.composeConfig(rt, cf, a.wsEnv(root, wsID, rt))
	if res.cfg == nil {
		return nil, Die("the compose file cannot be read by the engine, so its settings cannot be shown: %s", firstLine(res.err))
	}
	var order []string
	for _, f := range proj.files {
		if d, e := composefix.Parse(proj.orig[f]); e == nil {
			order = append(order, d.Services()...)
		}
	}
	return cfgLabelMap(cfgServices(res.cfg)[labelCarrier(res.cfg, order)]), nil
}

// cmdLabels lists every label om reads, with a service's values when one is named. The panel's form is built from it.
func (a *App) cmdLabels(root string, ns Namespace) error {
	name := strings.ToLower(py.Strip(ns.Str("service")))
	values := map[string]string{}
	if name != "" {
		var err error
		if values, err = a.serviceLabels(root, name); err != nil {
			return Die("%s", err)
		}
	}
	var rows []any
	for _, g := range scaffold.AllLabels() {
		if !ns.Bool("json") {
			a.p("\n\033[1m%s\033[0m", g.Name)
		}
		for _, l := range g.Items {
			input, choices := scaffold.LabelInput(l.Name)
			v, set := values[l.Name]
			row := map[string]any{"name": l.Name, "group": g.Name, "help": l.Note, "example": l.Example, "input": input, "choices": strList(choices)}
			if set {
				row["value"] = v
			}
			rows = append(rows, row)
			if !ns.Bool("json") {
				shown := "\033[2mnot set\033[0m"
				if set {
					shown = "\033[32m" + v + "\033[0m"
				}
				if name == "" {
					a.p("  %s  %s", ljust(l.Name, 26), l.Note)
				} else {
					a.p("  %s  %s", ljust(l.Name, 26), shown)
				}
			}
		}
	}
	if ns.Bool("json") {
		a.EmitJSON(map[string]any{"service": name, "labels": rows})
	} else if name != "" {
		a.p("\n  Change one: om edit %s --label <name>=<value>   (--unset <name> removes it)\n", name)
	}
	return nil
}
