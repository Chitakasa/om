package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/routes"
)

func TestLoginHintOnlyForAPrivateServiceBehindTheLogin(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer
	a := &App{Out: &out}
	a.D.Auth, a.D.Routes = dir, dir
	said := func(o routes.Options, public bool) bool {
		out.Reset()
		os.WriteFile(filepath.Join(dir, "ws-app.caddy"), []byte(routes.RenderVhost("ws", "app", 80, o, 0, public)), 0o644)
		a.loginHint("ws", "app")
		return strings.Contains(out.String(), "--label om.auth=off")
	}
	if said(routes.Options{}, false) {
		t.Fatal("hint although the login is off")
	}
	said(routes.Options{AuthOff: true}, false)
	if !strings.Contains(out.String(), "--unset om.auth") {
		t.Fatal("no warning for a service that skips the login")
	}
	os.WriteFile(filepath.Join(dir, "private.conf"), []byte("basic_auth {\n    me $2a$14$abcdefghijklmnopqrstuv\n}\n"), 0o644)
	if !said(routes.Options{}, false) {
		t.Fatal("no hint for a private service behind the login")
	}
	if said(routes.Options{AuthOff: true}, false) || said(routes.Options{}, true) {
		t.Fatal("hint for a service that skips the login, or a public one")
	}
}
