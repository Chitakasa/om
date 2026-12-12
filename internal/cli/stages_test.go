package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Every command says which stage of the formula it belongs to, and no tag outlives its command.
func TestEveryCommandHasAStage(t *testing.T) {
	known := map[string]bool{stageDeclare: true, stageGate: true, stageDerive: true, stageDeliver: true, stageVerify: true, stageLife: true, stageFace: true}
	seen := map[string]bool{}
	for _, c := range commands {
		seen[c.Name] = true
		if s, ok := stageOf[c.Name]; !ok || !known[s] {
			t.Errorf("om %s: add it to stageOf (internal/cli/stages.go): declare, gate, derive, deliver, verify, lifecycle or interface", c.Name)
		}
	}
	for name := range stageOf {
		if !seen[name] {
			t.Errorf("stageOf names %q, which is not a command", name)
		}
	}
}

// om is generic, like git: its code never names a product. A product may appear as an example in a comment or a hint
// ("such as", "for example"), and in the catalog, whose job is to list apps; anywhere else it would be a special case.
func TestOmCodeNamesNoProduct(t *testing.T) {
	products := regexp.MustCompile(`(?i)\b(miniflux|memos|jellyfin|searxng|nextcloud|immich|vaultwarden|freshrss|grafana|wordpress|gitea|plex|syncthing|mysql|mariadb|redis|postgres|postgresql|mongodb|pihole|pi-hole|homeassistant|home-assistant|uptime-kuma|uptime kuma)\b`)
	example := regexp.MustCompile(`(?i)such as|for example|e\.g\.|Example:|^\s*//`)
	filepath.WalkDir("../..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && (d.Name() == ".git" || d.Name() == "build" || d.Name() == "testdata") {
			return filepath.SkipDir
		}
		slash := filepath.ToSlash(path)
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || strings.HasSuffix(slash, "internal/scaffold/catalog.go") {
			return nil
		}
		b, _ := os.ReadFile(path)
		for i, ln := range strings.Split(string(b), "\n") {
			if products.MatchString(ln) && !example.MatchString(ln) {
				t.Errorf("%s:%d names a product: behaviour comes from labels, never from om's code (add \"such as\" if it is only an example): %s", slash, i+1, strings.TrimSpace(ln))
			}
		}
		return nil
	})
}
