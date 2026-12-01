package routes

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// MaxDomains is how many om.domain names one service may carry.
const MaxDomains = 10

var localSuffixes = []string{".localhost", ".local", ".internal", ".lan", ".home.arpa", ".localdomain", ".test", ".invalid", ".example"}

// ValidDomain reports whether name is a public DNS host name om will ask a certificate for: lower-case LDH
// labels, at least two of them, no wildcard, no IP address, nothing local or reserved.
func ValidDomain(name string) bool {
	if name == "" || len(name) > 253 || name != strings.ToLower(name) || net.ParseIP(name) != nil {
		return false
	}
	for _, s := range localSuffixes {
		if strings.HasSuffix(name, s) {
			return false
		}
	}
	labels := strings.Split(name, ".")
	if len(labels) < 2 {
		return false
	}
	for _, l := range labels {
		if l == "" || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' {
			return false
		}
		for _, c := range l {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

// Domains reads om.domain: a comma list of valid names. Any invalid or surplus name makes the whole label
// void (fail closed) and returns a warning.
func Domains(labels map[string]string, sname string) ([]string, []Warning) {
	raw, ok := labels["om.domain"]
	if !ok {
		return nil, nil
	}
	var out []string
	seen := map[string]bool{}
	for _, d := range strings.Split(raw, ",") {
		d = strings.TrimSpace(d)
		if !ValidDomain(d) {
			return nil, []Warning{Warning(sname + ": om.domain " + quote(d) + " is not a public host name; no domain is served")}
		}
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	if len(out) == 0 || len(out) > MaxDomains {
		return nil, []Warning{Warning(sname + ": om.domain needs 1 to 10 names; no domain is served")}
	}
	return out, nil
}

func quote(s string) string {
	if len(s) > 60 {
		s = s[:60]
	}
	return "'" + strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return '?'
		}
		return r
	}, s) + "'"
}

// LetsEncryptStaging is the directory OM_ACME_CA=staging stands for.
const LetsEncryptStaging = "https://acme-staging-v02.api.letsencrypt.org/directory"

var emailRE = regexp.MustCompile(`^[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}$`)

// ACME is the certificate authority settings of the domain sites: OM_ACME_CA and OM_ACME_EMAIL, as set.
type ACME struct{ CA, Email string }

// Check refuses a value that could not be written into a Caddyfile as one plain word.
func (a ACME) Check() error {
	if err := ValidACMECA(a.CA); err != nil {
		return err
	}
	return ValidACMEEmail(a.Email)
}

// ValidACMECA accepts "", "default", "staging" or an https:// directory URL without credentials, query or anything
// that is not a plain URL character.
func ValidACMECA(v string) error {
	switch v {
	case "", "default", "staging":
		return nil
	}
	u, err := url.Parse(v)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("must be default, staging or an https:// directory URL")
	}
	for _, c := range v {
		if c <= ' ' || c == 127 || strings.ContainsRune("\"'`{}\\#$<>|;", c) {
			return fmt.Errorf("must be default, staging or an https:// directory URL")
		}
	}
	return nil
}

// ValidACMEEmail accepts "" or a plain address.
func ValidACMEEmail(v string) error {
	if v == "" || (len(v) <= 254 && emailRE.MatchString(v)) {
		return nil
	}
	return fmt.Errorf("must be empty or an address like you@example.com")
}

func (a ACME) issuerLines() string {
	dir := a.CA
	switch dir {
	case "", "default":
		dir = ""
	case "staging":
		dir = LetsEncryptStaging
	}
	out := ""
	if dir != "" {
		out += "            dir " + dir + "\n"
	}
	if a.Email != "" {
		out += "            email " + a.Email + "\n"
	}
	return out
}

// RenderDomain renders the service's site for its om.domain names: HTTPS by Caddy's automatic ACME, the public
// view only, through the router like every other route. Empty without domains.
func RenderDomain(ws, sname string, port int, o Options, a ACME) string {
	if len(o.Domains) == 0 {
		return ""
	}
	upstream := ws + "_" + sname + ":" + strconv.Itoa(port)
	body := serviceBody(upstream, sname, o, "to_dashboard_public")
	if o.Log == "off" {
		body = "    log_skip\n" + body
	}
	// Internet traffic reaches the edge on :8443 (host 443 → container 8443), so the site lives there; the CA still
	// connects to 80/443, the alt ports tell Caddy where its challenges actually arrive.
	hosts := make([]string, len(o.Domains))
	for i, d := range o.Domains {
		hosts[i] = d + ":8443"
	}
	return "# Domain: " + sname + " (" + ws + ")\n" + strings.Join(hosts, ", ") + " {\n" +
		"    import security_headers\n" +
		"    tls {\n        issuer acme {\n" + a.issuerLines() + "            alt_http_port 8080\n            alt_tlsalpn_port 8443\n        }\n    }\n" +
		body + "}\n"
}
