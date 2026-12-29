package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/registry"
	"github.com/Chitakasa/om/internal/state"
)

// A service with `network_mode: none` has no route, so the report would never name it: it says so.
func TestExposureNamesTheServicesWithoutANetwork(t *testing.T) {
	a := sandboxApp(t)
	root := t.TempDir()
	d := filepath.Join(root, "services", "backup")
	os.MkdirAll(d, 0o755)
	os.WriteFile(filepath.Join(d, "compose.yml"), []byte("services:\n  backup-host:\n    image: b\n    network_mode: none\n  helper:\n    image: h\n"), 0o644)
	if err := a.Reg.Update(func(w registry.Workspaces) error { w["ws"] = map[string]any{"id": "ws", "path": root}; return nil }); err != nil {
		t.Fatal(err)
	}
	data := a.exposureData()
	nn := anyStrings(data["no_network"])
	if len(nn) != 1 || nn[0] != "ws/backup-host" {
		t.Fatalf("no_network = %v", nn)
	}
	var out bytes.Buffer
	a.Out = &out
	a.printExposure(data)
	if !strings.Contains(out.String(), "No network") || !strings.Contains(out.String(), "    ws/backup-host") {
		t.Errorf("report:\n%s", out.String())
	}
	// with nothing to report the key is absent: the JSON stays what it was
	a2 := sandboxApp(t)
	if _, ok := a2.exposureData()["no_network"]; ok {
		t.Error("no_network present with no workspace")
	}
}

func TestRoutesUsesConfiguredPortBases(t *testing.T) {
	a := sandboxApp(t)
	oldPriv, oldPub, oldStream := state.PrivatePortBase, state.PublicPortBase, state.StreamPortBase
	t.Cleanup(func() { state.SetPortBases(oldPriv, oldPub, oldStream) })
	// Leave the global defaults untouched to prove routesData reads the configured settings directly.
	state.SetPortBases(20000, 21000, 22000)
	os.MkdirAll(filepath.Dir(a.D.UserEnv), 0o755)
	if err := os.WriteFile(a.D.UserEnv, []byte("OM_PRIVATE_PORT_BASE=26000\nOM_PUBLIC_PORT_BASE=27000\nOM_STREAM_PORT_BASE=28000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(a.D.RuntimeEnv), 0o755)
	os.WriteFile(a.D.RuntimeEnv, []byte("LAN_IP=192.168.1.10\nVPN_HOSTS=100.64.0.10\n"), 0o600)
	os.MkdirAll(a.D.Routes, 0o755)
	os.WriteFile(filepath.Join(a.D.Routes, "ws-web.caddy"), []byte("to_workspace ws_web:8080\n"), 0o644)
	os.WriteFile(filepath.Join(a.D.Routes, "ws-web.public_alias"), []byte(""), 0o644)
	os.MkdirAll(filepath.Dir(a.D.ServicePorts), 0o755)
	os.WriteFile(a.D.ServicePorts, []byte(`{"ws/web": 3}`+"\n"), 0o644)

	data := a.routesData("ws")
	if len(data) != 1 {
		t.Fatalf("expected 1 route, got %v", data)
	}
	urls := data[0]["urls"].(map[string]any)
	if got := anyStrings(urls["vpn"]); len(got) != 1 || got[0] != "http://100.64.0.10:26003/" {
		t.Errorf("vpn urls = %v, want [http://100.64.0.10:26003/]", got)
	}
	if got := anyStrings(urls["lan"]); len(got) != 1 || got[0] != "http://192.168.1.10:27003/" {
		t.Errorf("lan urls = %v, want [http://192.168.1.10:27003/]", got)
	}
	if got := anyStrings(urls["vpn_guests"]); len(got) != 1 || got[0] != "http://100.64.0.10:27003/" {
		t.Errorf("vpn_guests urls = %v, want [http://100.64.0.10:27003/]", got)
	}
}

func TestPlainSecretsSkipsRunSecretsFileVars(t *testing.T) {
	cfg := map[string]any{
		"services": map[string]any{
			"vpn": map[string]any{
				"environment": map[string]any{
					"WIREGUARD_PRIVATE_KEY_SECRETFILE": "/run/secrets/wireguard_private_key",
					"DB_PASSWORD_FILE":                 "/run/secrets/db_password",
					"API_TOKEN_SECRETFILE":             "not-a-secret-path",
					"PLAIN_API_TOKEN":                  "supersecret",
				},
			},
		},
	}
	got := plainSecrets(cfg, "vpn")
	joined := strings.Join(got, "\n")
	if strings.Contains(joined, "WIREGUARD_PRIVATE_KEY_SECRETFILE") {
		t.Errorf("false positive on WIREGUARD_PRIVATE_KEY_SECRETFILE:\n%s", joined)
	}
	if strings.Contains(joined, "DB_PASSWORD_FILE") {
		t.Errorf("false positive on DB_PASSWORD_FILE:\n%s", joined)
	}
	if !strings.Contains(joined, "API_TOKEN_SECRETFILE") || !strings.Contains(joined, "PLAIN_API_TOKEN") {
		t.Errorf("expected real plaintext secrets to still warn:\n%s", joined)
	}
}

func TestExposureReportsExternalNonInternalNetwork(t *testing.T) {
	a := sandboxApp(t)
	root := t.TempDir()
	d := filepath.Join(root, "services", "vpn-browser")
	os.MkdirAll(d, 0o755)
	compose := "services:\n  gluetun:\n    image: g\n    networks:\n      - default\n      - ext_vpn\n      - ext_priv\nnetworks:\n  ext_vpn:\n    external: true\n  ext_priv:\n    external: true\n"
	os.WriteFile(filepath.Join(d, "compose.yml"), []byte(compose), 0o644)
	if err := a.Reg.Update(func(w registry.Workspaces) error { w["ws"] = map[string]any{"id": "ws", "path": root}; return nil }); err != nil {
		t.Fatal(err)
	}
	a.Eng.Run = func(c []string) state.Result {
		k := strings.Join(c, " ")
		if strings.Contains(k, "network inspect --format {{.Internal}} ext_vpn") {
			return state.Result{Stdout: "false\n"}
		}
		if strings.Contains(k, "network inspect --format {{.Internal}} ext_priv") {
			return state.Result{Stdout: "true\n"}
		}
		return state.Result{Code: 1}
	}
	got := a.egressSummary("ws", "gluetun")
	if got != "direct (via external network ext_vpn)" {
		t.Fatalf("egressSummary = %q, want direct (via external network ext_vpn)", got)
	}
}

func TestDocHealthchecksInspectsAllContainersAndSidecars(t *testing.T) {
	a := sandboxApp(t)
	root := t.TempDir()
	d := filepath.Join(root, "services", "vpn-browser")
	os.MkdirAll(d, 0o755)
	compose := "services:\n  gluetun:\n    image: g\n  mullvad-browser:\n    image: b\n    network_mode: \"service:gluetun\"\n"
	os.WriteFile(filepath.Join(d, "compose.yml"), []byte(compose), 0o644)
	if err := a.Reg.Update(func(w registry.Workspaces) error { w["ws"] = map[string]any{"id": "ws", "path": root}; return nil }); err != nil {
		t.Fatal(err)
	}
	// Sidecar sharing a healthy container's netns passes with an explicit note.
	a.Run = func(c []string) state.Result {
		return state.Result{Stdout: "ws_gluetun\tUp 5 minutes (healthy)\tws\nws_mullvad-browser\tUp 5 minutes\tws\n"}
	}
	res := a.docHealthchecks("podman")
	if res.status != docPass || !strings.Contains(res.msg, "ws_mullvad-browser") || !strings.Contains(res.msg, "gluetun") {
		t.Fatalf("expected PASS noting sidecar, got %+v", res)
	}
	// A standalone container without a healthcheck (or with unrelated parentheses in Status) warns.
	a.Run = func(c []string) state.Result {
		return state.Result{Stdout: "ws_gluetun\tUp 5 minutes (healthy)\tws\nws_extra\tUp 2 minutes (about an hour)\tws\n"}
	}
	res = a.docHealthchecks("podman")
	if res.status != docWarn || !strings.Contains(res.msg, "ws_extra") {
		t.Fatalf("expected WARN for ws_extra, got %+v", res)
	}
}
