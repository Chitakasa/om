package scaffold

import "strings"

// App is one entry of om's app catalog: what `om add --app <name>` fills in for the image scaffold. Everything else
// (expose, never ports; the workspace network; no-new-privileges; dropped capabilities) is the scaffold's own.
type App struct {
	Name, Title, Icon, Desc, Category string
	Image                             string // an exact version, never latest
	Port                              int    // the port its web interface listens on
	Data                              []string
	Env                               []KV
	Labels                            []KV     // om labels: outbound access, limits, raw TCP ports
	Health                            string   // a command that exits 0 when it is healthy ("" when the image has its own)
	NonRoot                           bool     // the image runs as non-root from the start: no capability at all
	Caps                              []string // capabilities it needs on top, named (NET_BIND_SERVICE for a server on port 80)
	// ImageStarts: the image ran here with these settings and this hardening and answered on its port, under plain
	// Podman: not through om (no internal network, no outbound proxy, no routes), so it says nothing of the app doing
	// its job under om.
	ImageStarts bool
	// ThroughOm is what was checked with the app added by `om add --app` and started by om on a live core (its
	// internal network, its outbound proxy, its routes); "" when it was not run through om.
	ThroughOm string
	Note      string // what to do once it runs
}

// Catalog is om's app catalog, in the order it is listed. A version is moved by `om update` once added; the catalog's
// own versions move with om.
var Catalog = []App{
	{Name: "uptime-kuma", ImageStarts: true, ThroughOm: webThroughOm + "; it reached the internet through om's outbound proxy", Title: "Uptime Kuma", Icon: "📈", Category: "monitoring", Desc: "Watch websites and services and get told when one goes down",
		Image: "docker.io/louislam/uptime-kuma:2.5.13-slim-rootless", Port: 3001, Data: []string{"/app/data"}, NonRoot: true,
		Labels: []KV{{"om.egress", "internet"}, {"om.policy.allow", "egress"}, {"om.mem", "512m"}},
		Note:   "Open it and create the admin account. It reaches any public host (that is what it monitors): om.policy.allow=egress says so."},
	{Name: "vaultwarden", ImageStarts: true, ThroughOm: webThroughOm, Title: "Vaultwarden", Icon: "🔐", Category: "security", Desc: "A password manager server for the Bitwarden apps",
		Image: "docker.io/vaultwarden/server:1.37.5", Port: 8080, Data: []string{"/data"},
		Env:    []KV{{"ROCKET_PORT", "8080"}, {"SIGNUPS_ALLOWED", "true"}},
		Labels: []KV{{"om.mem", "256m"}}, Note: "Create your account, then set SIGNUPS_ALLOWED=false. The Bitwarden apps need HTTPS: use it through a domain (om public) or your VPN with a certificate."},
	{Name: "it-tools", ImageStarts: true, ThroughOm: webThroughOm, Title: "IT Tools", Icon: "🧰", Category: "tools", Desc: "Handy tools for developers: converters, generators, formatters",
		Image: "docker.io/corentinth/it-tools:2024.10.22-7ca5933", Port: 80, Caps: []string{"NET_BIND_SERVICE"}, Labels: []KV{{"om.mem", "64m"}}},
	{Name: "freshrss", ImageStarts: true, ThroughOm: webThroughOm + "; it reached the internet through om's outbound proxy", Title: "FreshRSS", Icon: "📰", Category: "reading", Desc: "A feed reader: follow sites and read them in one place",
		Image: "docker.io/freshrss/freshrss:1.31.0", Port: 8080, Data: []string{"/var/www/FreshRSS/data", "/var/www/FreshRSS/extensions"},
		Env:    []KV{{"LISTEN", "0.0.0.0:8080"}, {"CRON_MIN", "*/20"}, {"TZ", "UTC"}},
		Labels: []KV{{"om.egress", "internet"}, {"om.policy.allow", "egress"}, {"om.mem", "256m"}},
		Note:   "Open it and follow the installer (SQLite is fine). It reaches any public host (the feeds you follow): om.policy.allow=egress says so."},
	{Name: "syncthing", ImageStarts: true, ThroughOm: webThroughOm + "; *.syncthing.net answered through om's outbound proxy; relays and dialling out to a device do not work (raw TCP)", Title: "Syncthing", Icon: "🔄", Category: "files", Desc: "Keep folders in sync between your devices, with no cloud",
		Image: "docker.io/syncthing/syncthing:2.1.7", Port: 8384, Data: []string{"/var/syncthing"},
		Labels: []KV{{"om.egress", "*.syncthing.net"}, {"om.tcp", "22000"}, {"om.mem", "256m"}},
		Note: "Set a GUI password in its settings first. Other devices must connect to it, on its om.tcp port (LAN or VPN): it finds them through *.syncthing.net, " +
			"but under om it cannot dial out to a device or use relays (those are raw TCP, and om's outbound proxy carries only HTTP and HTTPS)."},
	{Name: "actual", ImageStarts: true, ThroughOm: webThroughOm, Title: "Actual Budget", Icon: "💰", Category: "finance", Desc: "A local-first personal budgeting app",
		Image: "docker.io/actualbudget/actual-server:26.12.0", Port: 5006, Data: []string{"/data"}, Labels: []KV{{"om.mem", "256m"}},
		Note: "Its web app needs HTTPS or this machine's own address (http://<ws>.actual.localhost works here)."},
	{Name: "navidrome", ImageStarts: true, ThroughOm: webThroughOm, Title: "Navidrome", Icon: "🎵", Category: "media", Desc: "Stream your music collection to any device",
		Image: "docker.io/deluan/navidrome:0.65.0", Port: 4533, Data: []string{"/data", "/music"}, Labels: []KV{{"om.mem", "256m"}},
		Note: "Copy your music into its music volume (or edit the compose file to mount a folder), then create the admin account."},
	{Name: "forgejo", ImageStarts: true, ThroughOm: webThroughOm, Title: "Forgejo", Icon: "🦊", Category: "development", Desc: "Your own Git forge: repositories, issues, pull requests",
		Image: "codeberg.org/forgejo/forgejo:17.0.2-rootless", Port: 3000, Data: []string{"/var/lib/gitea", "/etc/gitea"}, NonRoot: true,
		Labels: []KV{{"om.tcp", "2222"}, {"om.mem", "512m"}}, Note: "Open it and finish the installer (SQLite is fine); Git over SSH uses the om.tcp port."},
	{Name: "jellyfin", Title: "Jellyfin", Icon: "🎬", Category: "media", Desc: "A media server for your films, shows and music",
		Image: "docker.io/jellyfin/jellyfin:12.4.20261026-211555", Port: 8096, Data: []string{"/config", "/cache", "/media"},
		Labels: []KV{{"om.egress", "api.themoviedb.org,image.tmdb.org,musicbrainz.org,coverartarchive.org,*.archive.org,www.omdbapi.com,www.theaudiodb.com,repo.jellyfin.org"}, {"om.mem", "2g"}}, Note: "Large image (about 750 MB). Copy media into its media volume, then follow the setup wizard."},
	{Name: "stirling-pdf", Title: "Stirling PDF", Icon: "📄", Category: "tools", Desc: "Edit, merge, split, convert and sign PDFs, privately",
		Image: "docker.io/stirlingtools/stirling-pdf:3.5.0", Port: 8080, Data: []string{"/configs"}, Labels: []KV{{"om.mem", "1g"}},
		Note: "Large image (about 1.1 GB)."},
}

// webThroughOm is what the 2026-12-02 run through om showed for every app it covered.
const webThroughOm = "2026-12-02: its web page answered through om's front door"

// FindApp is the catalog entry of that name.
func FindApp(name string) (App, bool) {
	for _, a := range Catalog {
		if a.Name == strings.ToLower(name) {
			return a, true
		}
	}
	return App{}, false
}
