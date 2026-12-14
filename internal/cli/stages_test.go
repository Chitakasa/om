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

// The proof (docs/adr/0011-the-proof.md) knows every command: one that changes the engine is proved at every call point
// (covered), one that only looks is proved to change nothing (reads), one that changes the machine, not the engine,
// is named as not covered (host), and a few cannot be run by the proof (limit). A new command must say which it is.
// Every command is covered now: the commands that change the machine are broken at each call of systemctl, loginctl and
// sudo (TestProofHostCommandsAtEveryCallPoint), and `secrets`, `upgrade` and `run` at each call of their own tools.
var proofClass = map[string]string{
	"rename": "covered", "deinit": "covered", "start": "covered", "stop": "covered", "down": "covered", "restart": "covered",
	"update": "covered", "add": "covered", "disable": "covered", "enable": "covered", "edit": "covered", "dev": "covered",
	"reload": "covered", "network": "covered", "lock": "covered", "rollback": "covered", "egress": "covered", "sync": "covered",
	"preview": "covered", "backup": "covered", "restore": "covered", "public": "covered", "auth": "covered", "prune": "covered",
	"core": "covered", "remove": "covered", "setup": "covered", "script": "covered", "run": "covered", "autosync": "covered",
	"firewall": "covered", "schedule": "covered", "boot": "covered", "upgrade": "covered", "uninstall": "covered", "secrets": "covered",

	"list": "reads", "ports": "reads", "status": "reads", "scripts": "reads", "check": "reads", "catalog": "reads", "logs": "reads",
	"routes": "reads", "drift": "reads", "log": "reads", "fsck": "reads", "scan": "reads", "policy": "reads", "doctor": "reads",
	"exposure": "reads", "links": "reads", "labels": "reads", "shell": "reads",

	"init": "nothing", "undeinit": "nothing", "docs": "nothing", "config": "nothing", "notify": "nothing", "completion": "nothing",
	"version": "nothing", "vpn": "nothing", "ui": "nothing",
}

func TestEveryCommandIsInTheProof(t *testing.T) {
	adr, err := os.ReadFile("../../docs/adr/0011-the-proof.md")
	if err != nil {
		t.Fatal(err)
	}
	text := string(adr)
	cut := strings.Index(text, "Not covered:")
	end := strings.Index(text, "## Consequences")
	if cut < 0 || end < cut {
		t.Fatal("ADR 0011 lost its \"Not covered:\" paragraph")
	}
	named := func(part string) map[string]bool {
		m := map[string]bool{}
		for _, span := range regexp.MustCompile("`([^`]+)`").FindAllStringSubmatch(part, -1) {
			for _, piece := range strings.Split(span[1], ",") {
				if f := strings.Fields(strings.TrimPrefix(strings.TrimSpace(piece), "om ")); len(f) > 0 {
					m[f[0]] = true
				}
			}
		}
		return m
	}
	table, notCovered := named(text[:cut]), named(text[cut:end])
	seen := map[string]bool{}
	for _, c := range commands {
		seen[c.Name] = true
		switch class := proofClass[c.Name]; class {
		case "covered", "reads":
			if !table[c.Name] {
				t.Errorf("om %s is %s: name it (in backticks) in the table of docs/adr/0011-the-proof.md", c.Name, class)
			}
		case "host", "limit":
			if !notCovered[c.Name] {
				t.Errorf("om %s is %s: name it (in backticks) after \"Not covered:\" in docs/adr/0011-the-proof.md", c.Name, class)
			}
		case "nothing":
		default:
			t.Errorf("om %s: add it to proofClass (internal/cli/stages_test.go): covered, reads, nothing, host or limit", c.Name)
		}
	}
	for name := range proofClass {
		if !seen[name] {
			t.Errorf("proofClass names %q, which is not a command", name)
		}
	}
}
