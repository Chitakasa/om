package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestFillFromAppKeepsWhatTheUserGave(t *testing.T) {
	ns := Namespace{"app": "vaultwarden", "name": "vault", "port": nil, "label": []string{"om.mem=1g"}, "data": []string(nil)}
	x, err := fillFromApp(ns)
	if err != nil {
		t.Fatal(err)
	}
	if ns.Str("name") != "vault" || ns.Str("image") != x.Image || ns.Int("port") != 8080 || ns.Str("icon") != x.Icon {
		t.Errorf("filled %v", ns)
	}
	if got := strings.Join(ns.List("label"), " "); got != "om.mem=256m om.mem=1g" {
		t.Errorf("labels %q: the user's come last, so they win", got)
	}
	if strings.Join(ns.List("env"), " ") != "ROCKET_PORT=8080 SIGNUPS_ALLOWED=true" || strings.Join(ns.List("data"), " ") != "/data" {
		t.Errorf("env %v data %v", ns.List("env"), ns.List("data"))
	}
	ns = Namespace{"app": "vaultwarden"}
	fillFromApp(ns)
	if ns.Str("name") != "vaultwarden" {
		t.Errorf("name defaults to the app: %q", ns.Str("name"))
	}
	for _, bad := range []Namespace{{"app": "nope"}, {"app": "it-tools", "image": "x:1"}, {"app": "it-tools", "from": "."}, {"app": "it-tools", "run": "docker run x"}, {"app": "it-tools", "project": true}} {
		if _, err := fillFromApp(bad); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

func TestCatalogCommand(t *testing.T) {
	a := sandboxApp(t)
	out := &bytes.Buffer{}
	a.Out = out
	if err := a.cmdCatalog(Namespace{"json": true}); err != nil {
		t.Fatal(err)
	}
	var list []map[string]any
	if json.Unmarshal(out.Bytes(), &list) != nil || len(list) < 10 || list[0]["image"] == "" {
		t.Fatalf("%s", out.String())
	}
	out.Reset()
	if err := a.cmdCatalog(Namespace{"app": "forgejo"}); err != nil || !strings.Contains(out.String(), "no capability at all") || !strings.Contains(out.String(), "om add forgejo --app forgejo") {
		t.Errorf("%v\n%s", err, out.String())
	}
	if err := a.cmdCatalog(Namespace{"app": "nope"}); err == nil {
		t.Error("unknown app")
	}
}
