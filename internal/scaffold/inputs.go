package scaffold

// How a form asks for each label. Every label in the tables has a line here (a test checks), so a new one reaches
// `om labels` and the panel's Settings form without any other change.
var labelInputs = map[string]struct {
	input   string // "switch" (one value, or unset), "choice", "text", or "fixed" (om writes it)
	choices []string
}{
	"workspace.id":             {"fixed", nil},
	"dashboard.domain":         {"fixed", nil},
	"dashboard.name":           {"text", nil},
	"dashboard.icon":           {"text", nil},
	"dashboard.description":    {"text", nil},
	"dashboard.port":           {"text", nil},
	"dashboard.scope":          {"choice", []string{"private", "public"}},
	"dashboard.web":            {"choice", []string{"true", "false"}},
	"om.backup":                {"switch", []string{"off"}},
	"om.backup.cmd":            {"text", nil},
	"om.boot":                  {"choice", []string{"boot", "login", "session", "manual"}},
	"om.backup.restore":        {"text", nil},
	"om.domain":                {"text", nil},
	"om.domain.tls":            {"choice", []string{"auto", "external"}},
	"om.route.aliases":         {"text", nil},
	"om.route.keep_prefix":     {"switch", []string{"true"}},
	"om.route.dashboard_paths": {"text", nil},
	"om.tcp":                   {"text", nil},
	"om.tcp.port":              {"text", nil},
	"om.udp":                   {"text", nil},
	"om.net.allow":             {"text", []string{"vpn"}},
	"om.net.deny":              {"text", nil},
	"om.auth":                  {"switch", []string{"off"}},
	"om.link":                  {"text", nil},
	"om.link.allow":            {"text", nil},
	"om.network":               {"switch", []string{"shared"}},
	"om.egress":                {"text", []string{"learn", "audit", "internet"}},
	"om.egress.learn_ttl":      {"text", nil},
	"om.egress.jvm":            {"switch", []string{"true"}},
	"om.mem":                   {"text", []string{"256m", "512m", "1g", "2g"}},
	"om.pids":                  {"text", nil},
	"om.cpus":                  {"text", []string{"0.5", "1", "2"}},
	"om.update":                {"choice", []string{"hold", "auto"}},
	"om.log":                   {"switch", []string{"off"}},
	"om.policy.allow":          {"text", nil},
	"dashboard.hide":           {"switch", []string{"true"}},
	"dashboard.path":           {"text", nil},
	"dashboard.url":            {"text", nil},
	"dashboard.search":         {"switch", []string{"true"}},
	"dashboard.search_url":     {"text", nil},
	"workspace.category":       {"text", nil},
}

// LabelInput says how a form asks for a label ("" for a label with no line yet) and the values it offers.
func LabelInput(name string) (string, []string) {
	in := labelInputs[name]
	return in.input, in.choices
}

// AllLabels is every label om reads, grouped, in the order the docs list them.
func AllLabels() []LabelGroup {
	groups := append([]LabelGroup{{"Basics", ActiveLabels}}, LabelMenu...)
	return append(groups, MoreLabels...)
}
