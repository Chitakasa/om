package routes

import (
	"strings"
	"testing"
)

func TestValidDomain(t *testing.T) {
	good := []string{"example.com", "app.example.com", "a-b.example.co.uk", "xn--bcher-kva.org"}
	bad := []string{"", "localhost", "app.localhost", "x.local", "x.internal", "10.0.0.1", "::1", "*.example.com",
		"Example.com", "-a.example.com", "a-.example.com", "a..com", "a.com.", "a b.com", "a_b.example.com",
		"a.example.com\n", "a.example", strings.Repeat("a", 64) + ".com", "single"}
	for _, d := range good {
		if !ValidDomain(d) {
			t.Errorf("%q should be valid", d)
		}
	}
	for _, d := range bad {
		if ValidDomain(d) {
			t.Errorf("%q should be invalid", d)
		}
	}
}

func TestDomainsFailClosed(t *testing.T) {
	got, w := Domains(map[string]string{"om.domain": "a.example.com, b.example.com,a.example.com"}, "web")
	if len(got) != 2 || len(w) != 0 {
		t.Fatalf("got %v %v", got, w)
	}
	for _, v := range []string{"a.example.com,localhost", "", "a.example.com,,", "a.com,b.com,c.com,d.com,e.com,f.com,g.com,h.com,i.com,j.com,k.com"} {
		if got, w := Domains(map[string]string{"om.domain": v}, "web"); got != nil || len(w) != 1 {
			t.Errorf("%q: got %v %v", v, got, w)
		}
	}
	if got, w := Domains(map[string]string{}, "web"); got != nil || w != nil {
		t.Error("no label, no domain")
	}
}

func TestRenderDomain(t *testing.T) {
	if RenderDomain("ws", "web", 8080, Options{}) != "" {
		t.Error("no domains, no output")
	}
	out := RenderDomain("ws", "web", 8080, Options{Domains: []string{"a.example.com", "b.example.com"}})
	for _, want := range []string{"a.example.com:8443, b.example.com:8443 {", "alt_tlsalpn_port 8443", "import to_workspace ws_web:8080", "security_headers"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "private_auth") {
		t.Error("a domain is public scope only")
	}
}
