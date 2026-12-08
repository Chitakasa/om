package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Chitakasa/om/internal/state"
)

func TestCompleteFollowsTheCommandTable(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, ".om"), 0o755)
	os.MkdirAll(filepath.Join(root, "services", "web"), 0o755)
	os.WriteFile(filepath.Join(root, ".om", "config.json"), []byte(`{"id": "lab"}`), 0o644)
	os.WriteFile(filepath.Join(root, "services", "web", "compose.yml"), []byte("services: {}\n"), 0o644)
	for _, bad := range []string{"$(id)", "a;b", "-rf"} {
		os.MkdirAll(filepath.Join(root, "services", bad), 0o755)
		os.WriteFile(filepath.Join(root, "services", bad, "compose.yml"), []byte("services: {}\n"), 0o644)
	}
	t.Chdir(root)
	a := &App{Parser: NewParser("test", state.Dirs{})}
	for _, c := range []struct {
		words []string
		want  string
	}{
		{[]string{""}, "restart"},
		{[]string{"auth", ""}, "add"},
		{[]string{"restart", ""}, "web"},
		{[]string{"edit", "web", "--"}, "--label"},
		{[]string{"edit", "web", "--scope", ""}, "private"},
		{[]string{"edit", "web", "--label", ""}, "om.auth="},
		{[]string{"add", "x", "--app", ""}, "jellyfin"},
		{[]string{"config", "set", ""}, "OM_HTTP_PORT="},
	} {
		if got := a.complete(c.words); !contains(got, c.want) {
			t.Errorf("%q: no %q in %q", c.words, c.want, got)
		}
	}
	if got := a.complete([]string{"restart", ""}); len(got) != 1 || got[0] != "web" {
		t.Errorf("only plain folder names may be offered, got %q", got)
	}
	// every command om has is offered
	for _, c := range a.Parser.Commands {
		if c.Name != "script" && !contains(a.complete([]string{""}), c.Name) {
			t.Errorf("om %s is not completed", c.Name)
		}
	}
}
