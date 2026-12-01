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
	if RenderDomain("ws", "web", 8080, Options{}, ACME{}) != "" {
		t.Error("no domains, no output")
	}
	out := RenderDomain("ws", "web", 8080, Options{Domains: []string{"a.example.com", "b.example.com"}}, ACME{})
	for _, want := range []string{"a.example.com:8443, b.example.com:8443 {", "alt_tlsalpn_port 8443", "import to_workspace ws_web:8080", "security_headers"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "private_auth") {
		t.Error("a domain is public scope only")
	}
}

func TestACMESettings(t *testing.T) {
	good := []string{"", "default", "staging", "https://acme.example.org/directory", "https://ca.internal:9000/acme/acme/directory"}
	bad := []string{"http://x.example/dir", "https://", "https://u:p@x.example/d", "https://x.example/d?a=b", "https://x.example/d#f",
		"https://x.example/a b", "https://x.example/{x}", "ftp://x", "letsencrypt", "https://x.example/\"\n", "https://x.example/$x"}
	for _, v := range good {
		if ValidACMECA(v) != nil {
			t.Errorf("CA %q should be valid", v)
		}
	}
	for _, v := range bad {
		if ValidACMECA(v) == nil {
			t.Errorf("CA %q should be invalid", v)
		}
	}
	for _, v := range []string{"", "me@example.com", "a.b+c@sub.example.org"} {
		if ValidACMEEmail(v) != nil {
			t.Errorf("email %q should be valid", v)
		}
	}
	for _, v := range []string{"me", "me@", "@example.com", "me@example", "a b@example.com", "me@example.com\nx", "me@example.com {"} {
		if ValidACMEEmail(v) == nil {
			t.Errorf("email %q should be invalid", v)
		}
	}
	o := Options{Domains: []string{"a.example.com"}}
	if out := RenderDomain("ws", "web", 80, o, ACME{}); strings.Contains(out, "dir ") || strings.Contains(out, "email ") {
		t.Errorf("defaults write no dir or email:\n%s", out)
	}
	out := RenderDomain("ws", "web", 80, o, ACME{CA: "staging", Email: "me@example.com"})
	for _, want := range []string{"dir " + LetsEncryptStaging, "email me@example.com", "alt_http_port 8080"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
}
