package scaffold

import (
	"regexp"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/workspace"
)

var (
	qualifiedPinned = regexp.MustCompile(`^[a-z0-9.-]+\.[a-z]+/[a-z0-9._/-]+:[A-Za-z0-9._-]*[0-9][A-Za-z0-9._-]*$`)
	knownCatalogKey = map[string]bool{"om.egress": true, "om.mem": true, "om.cpus": true, "om.pids": true, "om.tcp": true, "om.policy.allow": true}
)

// TestCatalogIsPinnedQualifiedAndLeastPrivileged: every app names its registry (Podman will not guess one without a
// terminal), an exact version (never latest), a port, absolute data folders, known labels, and a memory limit; one that
// reaches any public host says so with the policy waiver.
func TestCatalogIsPinnedQualifiedAndLeastPrivileged(t *testing.T) {
	seen := map[string]bool{}
	for _, a := range Catalog {
		if !workspace.IsSafeName(a.Name) || seen[a.Name] {
			t.Errorf("%q: not a safe, unique name", a.Name)
		}
		seen[a.Name] = true
		if !qualifiedPinned.MatchString(a.Image) || strings.Contains(a.Image, ":latest") {
			t.Errorf("%s: image %q is not registry/name:exact-version", a.Name, a.Image)
		}
		for _, c := range a.Caps {
			if c != "NET_BIND_SERVICE" {
				t.Errorf("%s: capability %s: the catalog adds only NET_BIND_SERVICE", a.Name, c)
			}
		}
		if a.Port < 1 || a.Port > 65535 || a.Title == "" || a.Desc == "" || a.Icon == "" || a.Category == "" {
			t.Errorf("%s: port, title, description, icon and category are needed", a.Name)
		}
		for _, d := range a.Data {
			if !strings.HasPrefix(d, "/") || d == "/" {
				t.Errorf("%s: data %q", a.Name, d)
			}
		}
		labels := map[string]string{}
		for _, l := range a.Labels {
			if !knownCatalogKey[l.Key] {
				t.Errorf("%s: label %s is not one the catalog uses", a.Name, l.Key)
			}
			labels[l.Key] = l.Value
		}
		if labels["om.mem"] == "" {
			t.Errorf("%s: no memory limit", a.Name)
		}
		if labels["om.egress"] == "internet" && labels["om.policy.allow"] != "egress" {
			t.Errorf("%s: reaches any host without saying so (om.policy.allow=egress)", a.Name)
		}
		if _, ok := FindApp(strings.ToUpper(a.Name)); !ok {
			t.Errorf("%s: FindApp", a.Name)
		}
	}
	if _, ok := FindApp("nope"); ok {
		t.Error("FindApp found nope")
	}
}

func TestNonRootImagesGetNoCapability(t *testing.T) {
	p := Plan{CustomImage: true, NonRoot: true}
	if h := hardening(p); strings.Contains(h, "cap_add") || !strings.Contains(h, "- ALL") {
		t.Errorf("non-root: %q", h)
	}
	if h := hardening(Plan{CustomImage: true}); !strings.Contains(h, "SETUID") {
		t.Errorf("root image: %q", h)
	}
	if h := hardening(Plan{CustomImage: true, Caps: []string{"NET_BIND_SERVICE"}}); !strings.HasSuffix(h, "      - SETUID\n      - NET_BIND_SERVICE\n") {
		t.Errorf("an added capability: %q", h)
	}
	if h := hardening(Plan{CustomImage: true, NonRoot: true, Caps: []string{"NET_BIND_SERVICE"}}); !strings.Contains(h, "cap_add:\n      - NET_BIND_SERVICE\n") {
		t.Errorf("non-root with one capability: %q", h)
	}
	if hardening(Plan{}) != Hardening(false) {
		t.Error("om's own image keeps its hardening")
	}
}
