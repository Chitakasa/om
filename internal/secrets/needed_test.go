package secrets

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestASecretNeedsAValueBeforeItsServiceStarts(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "secrets"), 0o755)
	os.WriteFile(filepath.Join(dir, "secrets", "set.age"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "secrets", "plain"), []byte("x"), 0o644)
	os.MkdirAll(filepath.Join(dir, "secrets", "folder"), 0o755) // what compose makes for a missing file
	f := func(n string) map[string]any { return map[string]any{"file": filepath.Join(dir, "secrets", n)} }
	cfg := map[string]any{
		"services": map[string]any{
			"app": map[string]any{"secrets": []any{"set", "plain", "missing", map[string]any{"source": "folder"}, "fromenv"}},
			"db":  map[string]any{"secrets": []any{"missing"}},
		},
		"secrets": map[string]any{
			"set": f("set"), "plain": f("plain"), "missing": f("missing"), "folder": f("folder"), "unused": f("unused"),
			"fromenv": map[string]any{"environment": "TOKEN"},
		},
	}
	if got := Missing(cfg); !reflect.DeepEqual(got, []string{"folder", "missing"}) {
		t.Fatalf("missing: %v", got)
	}
	if n := Needed(cfg); len(n) != 4 || n["unused"] != "" || n["fromenv"] != "" {
		t.Fatalf("needed: %v", n)
	}
	if Missing(map[string]any{}) != nil {
		t.Fatal("an empty config needs nothing")
	}
}

func TestABuiltValueNeedsOnlyItsParts(t *testing.T) {
	dir := t.TempDir()
	f := func(n string) map[string]any { return map[string]any{"file": filepath.Join(dir, n)} }
	url := f("database_url")
	url[TemplateKey] = "postgres://app:{db_password}@db/app"
	cfg := map[string]any{
		"services": map[string]any{"app": map[string]any{"secrets": []any{"database_url"}}},
		"secrets":  map[string]any{"database_url": url},
	}
	if got := Missing(cfg); !reflect.DeepEqual(got, []string{"db_password"}) {
		t.Fatalf("missing: %v", got)
	}
	os.WriteFile(filepath.Join(dir, "db_password.age"), []byte("x"), 0o644)
	if got := Missing(cfg); got != nil {
		t.Fatalf("still missing: %v", got)
	}
	out, err := Fill("postgres://app:{db_password}@db/{x}", func(n string) (string, error) { return "<" + n + ">", nil })
	if err != nil || out != "postgres://app:<db_password>@db/<x>" {
		t.Fatalf("%q %v", out, err)
	}
	if _, err := Fill("{a}", func(string) (string, error) { return "", os.ErrNotExist }); err == nil {
		t.Fatal("a part without a value must fail")
	}
}

func TestGeneratedPasswordsAreLongAndDiffer(t *testing.T) {
	a, b := Generate(), Generate()
	if len(a) != 32 || a == b || strings.Trim(a, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789") != "" {
		t.Fatalf("%q %q", a, b)
	}
}
