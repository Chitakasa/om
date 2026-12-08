package routes

import (
	"strings"
	"testing"
)

func TestAuthOffSkipsTheLoginButNotForTheDashboard(t *testing.T) {
	on, _ := RouteOptions("", "app", map[string]string{"om.route.dashboard_paths": "/api/x*"}, nil)
	if got := RenderVhost("ws", "app", 80, on, 0, false); AuthOff(got) || strings.Count(got, "import private_auth") != 2 {
		t.Fatalf("login missing by default:\n%s", got)
	}
	off, _ := RouteOptions("", "app", map[string]string{"om.auth": "off"}, nil)
	if got := RenderVhost("ws", "app", 80, off, 0, true); !AuthOff(got) || strings.Contains(got, "private_auth") {
		t.Fatalf("login not skipped:\n%s", got)
	}
	off.DashboardPaths = []string{"/api/x*"}
	got := RenderVhost("ws", "app", 80, off, 0, true)
	if n := strings.Count(got, "import private_auth\n"); n != 2 || strings.Count(got, "import to_dashboard\n") != 2 {
		t.Fatalf("dashboard paths must keep the login on both private addresses, got %d:\n%s", n, got)
	}
}
