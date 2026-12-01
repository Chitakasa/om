package routesync

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/routes"
	"github.com/Chitakasa/om/internal/state"
)

func domainSyncer(t *testing.T, on bool) (*Syncer, *bytes.Buffer) {
	var out bytes.Buffer
	return &Syncer{D: state.Dirs{Routes: t.TempDir()}, Out: &out, PublicDomains: func() bool { return on }}, &out
}

func domainSvc(names ...string) service {
	return service{name: "web", port: 8080, opts: routes.Options{Domains: names}}
}

func TestDomainRouteOffByDefault(t *testing.T) {
	s, _ := domainSyncer(t, false)
	exp := map[string]string{}
	s.domainRoute("ws", domainSvc("a.example.com"), exp, map[string]string{})
	if len(exp) != 0 {
		t.Fatalf("OM_DOMAINS off must serve nothing: %v", exp)
	}
}

func TestDomainRouteConflicts(t *testing.T) {
	s, out := domainSyncer(t, true)
	exp, claimed := map[string]string{}, map[string]string{}
	s.domainRoute("ws", domainSvc("a.example.com"), exp, claimed)
	if _, ok := exp["ws-web.domain"]; !ok {
		t.Fatal("no domain route written")
	}
	// same name, second service of the same workspace
	other := domainSvc("a.example.com")
	other.name = "api"
	s.domainRoute("ws", other, exp, claimed)
	if _, ok := exp["ws-api.domain"]; ok || !strings.Contains(out.String(), "already served") {
		t.Fatalf("a claimed name must be refused: %v %q", exp, out.String())
	}
	// same name, another workspace's file on disk
	os.WriteFile(filepath.Join(s.D.Routes, "x-web.domain"), []byte(routes.RenderDomain("x", "web", 80, routes.Options{Domains: []string{"b.example.com", "c.example.com"}}, routes.ACME{})), 0o644)
	exp2 := map[string]string{}
	s.domainRoute("ws", domainSvc("c.example.com"), exp2, map[string]string{})
	if len(exp2) != 0 {
		t.Fatalf("a name on disk must be refused: %v", exp2)
	}
	if RouteOwner(filepath.Join(s.D.Routes, "x-web.domain")) != "x" {
		t.Error("domain files carry an owner header, so they are pruned with the workspace")
	}
}

func TestDomainRouteACME(t *testing.T) {
	s, out := domainSyncer(t, true)
	s.ACME = func() routes.ACME { return routes.ACME{CA: "staging", Email: "me@example.com"} }
	exp := map[string]string{}
	s.domainRoute("ws", domainSvc("a.example.com"), exp, map[string]string{})
	if !strings.Contains(exp["ws-web.domain"], "email me@example.com") || !strings.Contains(exp["ws-web.domain"], "acme-staging") {
		t.Fatalf("settings missing:\n%s", exp["ws-web.domain"])
	}
	s.ACME = func() routes.ACME { return routes.ACME{CA: "https://x.example/d\nimport evil"} }
	exp = map[string]string{}
	s.domainRoute("ws", domainSvc("a.example.com"), exp, map[string]string{})
	if len(exp) != 0 || !strings.Contains(out.String(), "OM_ACME_CA") {
		t.Fatalf("an invalid value must serve no domain: %v %q", exp, out.String())
	}
}

func TestDomainRouteExternalConflicts(t *testing.T) {
	s, out := domainSyncer(t, true)
	s.ACME = func() routes.ACME { return routes.ACME{CA: "http://bad"} } // ignored for a name behind a tunnel
	ext := domainSvc("a.example.com")
	ext.opts.DomainExternal = true
	exp := map[string]string{}
	s.domainRoute("ws", ext, exp, map[string]string{})
	if !strings.Contains(exp["ws-web.domain"], "http://a.example.com:8080") {
		t.Fatalf("external site missing: %v %q", exp, out.String())
	}
	os.WriteFile(filepath.Join(s.D.Routes, "ws-web.domain"), []byte(exp["ws-web.domain"]), 0o644)
	s.ACME = nil
	other := domainSvc("a.example.com") // the same name in automatic mode, another service
	other.name = "api"
	exp2 := map[string]string{}
	s.domainRoute("ws", other, exp2, map[string]string{})
	if len(exp2) != 0 {
		t.Fatalf("a name served behind a tunnel is taken: %v", exp2)
	}
}
