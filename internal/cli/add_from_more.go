package cli

import (
	"fmt"
	"sort"
	"strings"

	"github.com/Chitakasa/om/internal/labels"
	"github.com/Chitakasa/om/internal/py"
	"github.com/Chitakasa/om/internal/scaffold"
	"github.com/Chitakasa/om/internal/wizard"
)

// customiseOther asks for the per-container choices of a service that is not the web page.
func (a *App) customiseOther(p *wizard.Prompter, s *importSpec) error {
	var others []string
	for _, svc := range s.services {
		if svc != s.main {
			others = append(others, svc)
		}
	}
	opts := make([]wizard.Option, len(others))
	for i, svc := range others {
		opts[i] = wizard.Option{Label: svc}
	}
	i, err := p.Choose("\nWhich service?", opts, 0)
	if err != nil {
		return err
	}
	svc := others[i]
	if s.others == nil {
		s.others = map[string]addAnswers{}
	}
	w := s.others[svc]
	w.kind = "web"
	args := scaffold.AddArgs{Name: svc}
	if err := a.addCustomise(p, &args, &w, false); err != nil {
		return err
	}
	s.others[svc] = w
	return nil
}

// importChoices prints what each service of an imported file will get. final is the edited file as the engine resolves
// it: the file may carry labels of its own, which om keeps, so the answers given here are not the whole truth.
func (a *App) importChoices(s *importSpec, final map[string]any, args scaffold.AddArgs, w addAnswers) {
	services := cfgServices(final)
	if len(services) > 0 {
		args, w = labelAnswers(services[s.main])
	}
	a.summaryChoices(args, w)
	for _, svc := range s.services {
		if svc == s.main {
			continue
		}
		ow, chosen := s.others[svc]
		chosen = chosen && len(ow.labels()) > 0
		oargs := scaffold.AddArgs{}
		if len(services) > 0 {
			oargs, ow = labelAnswers(services[svc])
			chosen = oargs.Public || ow != (addAnswers{})
		}
		if chosen {
			a.p("  %s:", svc)
			a.summaryChoices(oargs, ow)
		}
	}
	if len(services) == 0 {
		a.p("  (No compose engine to read the file: labels it already has are not reflected above.)")
	}
}

// labelAnswers reads the choices of the add questions back from a service's labels.
func labelAnswers(svc map[string]any) (scaffold.AddArgs, addAnswers) {
	l := labels.Service(svc)
	get := func(k string) string {
		if v, ok := l[k]; ok && v != nil {
			return py.Strip(py.Str(v))
		}
		return ""
	}
	return scaffold.AddArgs{Public: strings.EqualFold(get("dashboard.scope"), "public")}, addAnswers{
		allow: get("om.net.allow"), egress: get("om.egress"), mem: get("om.mem"), cpus: get("om.cpus"),
		update: get("om.update"), authOff: get("om.auth") == "off", logOff: get("om.log") == "off"}
}

// isSecretFileEnv reports whether k/val is a file-pointer env var rather than a plaintext secret value.
func isSecretFileEnv(k, val string) bool {
	if strings.HasSuffix(k, "_FILE") {
		return true
	}
	return strings.HasSuffix(k, "_SECRETFILE") && strings.HasPrefix(val, "/run/secrets/")
}

// plainSecrets lists settings in the compose file that look like passwords or tokens written in plain text.
func plainSecrets(cfg map[string]any, folder string) []string {
	var out []string
	for name, sv := range cfgServices(cfg) {
		env, _ := sv["environment"].(map[string]any)
		for k, v := range env {
			if val, _ := v.(string); val != "" && secretishRE.MatchString(k) && !isSecretFileEnv(k, val) {
				out = append(out, fmt.Sprintf("%s sets %s in plain text in the compose file (and in git, if you commit it). To keep it encrypted: om secrets set %s/%s, then read /run/secrets/%s (many images take %s_FILE).",
					name, k, folder, strings.ToLower(k), strings.ToLower(k), k))
			}
		}
	}
	sort.Strings(out)
	return out
}
