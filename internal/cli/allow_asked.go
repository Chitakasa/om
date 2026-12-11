package cli

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Chitakasa/om/internal/composefix"
	"github.com/Chitakasa/om/internal/labels"
	"github.com/Chitakasa/om/internal/policy"
	"github.com/Chitakasa/om/internal/py"
)

// allowAsked puts what could hand the host to a container in front of the user: each rule with its plain reason, and one
// question. A yes is written to the compose file as the service's waiver label, so the exception is reviewed like any
// change and the question is not asked again; without a terminal the answer is no.
func (a *App) allowAsked(wsID, composeFile string, cfg map[string]any, verdict policy.Verdict) bool {
	asks := verdict.Ask
	a.p("    \033[33m? This file asks for something that can give a container the run of this machine:\033[0m")
	for _, k := range asks {
		a.p("      - %s", k.Msg)
	}
	if !a.Confirm("    Start it anyway?") {
		return false
	}
	rules := map[string][]string{}
	for _, k := range asks {
		rules[k.Service] = append(rules[k.Service], k.Rule)
	}
	b, err := os.ReadFile(composeFile)
	if err != nil {
		return true
	}
	doc, err := composefix.Parse(string(b))
	if err != nil {
		a.p("    (could not write your yes into the file, so you will be asked again next time: %v)", err)
		return true
	}
	services, _ := cfg["services"].(map[string]any)
	names := make([]string, 0, len(rules))
	for n := range rules {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		svc, _ := services[n].(map[string]any)
		have := map[string]bool{}
		var all []string
		raw := ""
		if v := labels.Service(svc)[policy.AllowLabel]; py.Truthy(v) {
			raw = py.Str(v)
		}
		for _, r := range strings.Split(raw, ",") {
			if r = strings.ToLower(py.Strip(r)); r != "" && !have[r] {
				have[r] = true
				all = append(all, r)
			}
		}
		for _, r := range rules[n] {
			if !have[r] {
				have[r] = true
				all = append(all, r)
			}
		}
		final := map[string]bool{}
		for _, r := range all {
			final[r] = true
		}
		kvs := []composefix.KV{{Key: policy.AllowLabel, Value: strings.Join(all, ",")}, {Key: policy.SeenLabel, Value: policy.Fingerprint(verdict.Found[n], final)}}
		if err := doc.AddLabels(n, kvs, true); err != nil {
			a.p("    (could not write your yes for %s into the file, so you will be asked again next time: %v)", n, err)
			return true
		}
	}
	if err := os.WriteFile(composeFile, []byte(doc.String()), 0o644); err != nil {
		a.p("    (could not write your yes into the file: %v)", err)
		return true
	}
	a.p("    Written to the file as %s (and %s, which ties it to exactly what you saw), so it is not asked again.", policy.AllowLabel, policy.SeenLabel)
	if root := rootOf(filepath.Dir(composeFile)); root != "" && a.Gen != nil {
		for _, n := range names {
			a.Gen.Record(wsID, root, "allow", "allowed "+n+": "+strings.Join(rules[n], ","), "")
		}
	}
	return true
}
