package cli

import (
	"testing"

	"github.com/Chitakasa/om/internal/scaffold"
)

// Every label om offers is either asked about by the guided edit or listed here as written by hand, so a new one
// cannot be left out without anyone deciding.
func TestEveryLabelIsGuidedOrByHand(t *testing.T) {
	byHand := []string{"om.route.aliases", "om.route.keep_prefix", "om.route.dashboard_paths", "om.tcp", "om.tcp.port", "om.udp",
		"om.net.deny", "om.link", "om.link.allow", "om.network", "om.egress.learn_ttl", "om.egress.jvm", "om.pids",
		"om.policy.allow", "om.boot", "om.backup", "om.backup.cmd", "om.backup.restore", "om.domain", "om.domain.tls", "dashboard.hide",
		"dashboard.path", "dashboard.url", "dashboard.search", "dashboard.search_url", "workspace.category"}
	for _, g := range append(append([]scaffold.LabelGroup{}, scaffold.LabelMenu...), scaffold.MoreLabels...) {
		for _, l := range g.Items {
			if !contains(managedLabels, l.Name) && !contains(byHand, l.Name) {
				t.Errorf("%s: add it to the guided edit (managedLabels) or to byHand", l.Name)
			}
		}
	}
}
