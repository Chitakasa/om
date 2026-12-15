// Package scaffold is the scaffolding for `om add`: validate the request, then render the compose file and project
// files. Pure functions (no engine, no registry); the CLI applies them and starts the routes. It also holds the label
// editing of `om edit`. Port of lib/gitops/scaffold.py.
package scaffold

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/Chitakasa/om/internal/py"
	"github.com/Chitakasa/om/internal/workspace"
)

// ProjectServerJS is the minimal dev server scaffolded by `om add --project`.
const ProjectServerJS = "// Minimal dev server scaffolded by `om add --project`. Edit freely: `node --watch` restarts on save.\n" +
	"const http = require(\"http\");\n" +
	"const port = Number(process.env.PORT || 3000);\n" +
	"http.createServer((req, res) => {\n" +
	"  res.writeHead(200, { \"Content-Type\": \"text/html; charset=utf-8\" });\n" +
	"  res.end(`<h1>${process.env.PROJECT_NAME} is running</h1><p>Edit server.js — it reloads automatically.</p>`);\n" +
	"}).listen(port, () => console.log(`listening on :${port}`));\n"

// Non-root images that run with no capabilities and a read-only filesystem.
const (
	DefaultServiceImage = "docker.io/nginxinc/nginx-unprivileged:1.31-alpine" // listens on 8080
	DefaultProjectImage = "docker.io/library/node:24-alpine"
)

// Label is a label, an example value and what it does.
type Label struct{ Name, Example, Note string }

// ActiveLabels are the labels every scaffold sets; docs/LABELS.md lists them with LabelMenu.
var ActiveLabels = []Label{
	{"workspace.id", "my-workspace", "the workspace the service belongs to; keeps names unique across workspaces"},
	{"dashboard.name", "Web", "the card's title on the dashboard"},
	{"dashboard.icon", "🌐", "the card's icon"},
	{"dashboard.description", "A small web server", "the card's description"},
	{"dashboard.port", "8080", "the container port om routes to"},
	{"dashboard.domain", "web.my-workspace.localhost", "the address shown for the service (informational)"},
	{"dashboard.scope", "private", "`private` (this machine and your VPN) or `public` (the LAN too)"},
	{"dashboard.web", "true", "`false` for a background service with no web address"},
}

// LabelGroup is a heading of the label menu.
type LabelGroup struct {
	Name  string
	Items []Label
}

// MoreLabels are labels for particular services (a database), documented with the others but not in every scaffold's
// commented menu.
var MoreLabels = []LabelGroup{
	{"Backups (om backup)", []Label{
		{"om.backup", "off", "leave this service's volumes and data folders out of om backup (a rebuildable cache, a large download); never for data that cannot be fetched or made again"},
		{"om.backup.cmd", "pg_dump -U app --clean --if-exists app", "run inside the running container at om backup: its output is the service's copy (a database dump); the service is not stopped and its volumes are not copied"},
		{"om.backup.restore", "psql -U app app", "at om restore, fed that dump on its stdin once the service runs (and is healthy)"},
	}},
	{"Start at boot or login (om boot enable)", []Label{
		{"om.boot", "login", "when it runs by itself, even after om stop: boot | login | session (stops at logout) | manual (Linux)"},
	}},
	{"Public domains (om public)", []Label{
		{"om.domain", "app.example.org", "serve this name on the internet, once public domains are on (om public enable)"},
		{"om.domain.tls", "external", "auto (default): om gets the certificate; external: a tunnel or CDN in front holds it"},
	}},
}

// LabelMenu lists the labels a user can add to a service beyond the ones every scaffold sets. RenderCompose writes
// them as a commented menu; a test holds this table to the labels om documents, so a label cannot be added to om
// without appearing here.
var LabelMenu = []LabelGroup{
	{"Routing", []Label{
		{"om.route.aliases", "/a,/b", "redirect these top-level paths on the dashboard's address to this service"},
		{"om.route.keep_prefix", "true", "the app serves itself under /<service>/"},
		{"om.route.dashboard_paths", "/api/x*", "paths on this service's address answered by the dashboard"},
		{"om.tcp", "5432", "publish this container port as a raw TCP route"},
		{"om.tcp.port", "15432", "the host port for om.tcp (default: a free slot)"},
		{"om.udp", "47998-48000", "publish these container ports as raw UDP routes (a list, a range or host:container pairs)"},
	}},
	{"Who can reach it", []Label{
		{"om.net.allow", "vpn", "only these addresses reach its own ports (vpn = your VPN allow-list)"},
		{"om.net.deny", "203.0.113.0/24", "never these addresses"},
		{"om.auth", "off", "no om login here: only for an app with accounts of its own"},
		{"om.link", "<ws>/<svc>", "a private network with exactly one other service"},
		{"om.link.allow", "<ws>/<svc>", "who may link to this service (both sides must agree)"},
		{"om.network", "shared", "join the workspace-wide network instead of this folder's own"},
	}},
	{"Outbound traffic", []Label{
		{"om.egress", "audit", "audit | learn | internet | host,*.host: where it may connect out (default: nowhere)"},
		{"om.egress.learn_ttl", "24h", "how long learn mode records"},
		{"om.egress.jvm", "true", "hand the proxy settings to a JVM service"},
	}},
	{"Resources and updates", []Label{
		{"om.mem", "256m", "memory limit"},
		{"om.pids", "200", "process limit"},
		{"om.cpus", "0.5", "CPU limit"},
		{"om.update", "hold", "hold: keep the image's pin; auto: the scheduled sync updates it"},
	}},
	{"Logging and policy", []Label{
		{"om.log", "off", "leave no trace: no access or connection log, no output kept"},
		{"om.policy.allow", "mounts", "waive these deploy-gate rules for this service (om policy check)"},
	}},
	{"Dashboard", []Label{
		{"dashboard.hide", "true", "keep it off the dashboard"},
		{"dashboard.path", "/x/", "where the dashboard link opens on the service's address"},
		{"dashboard.url", "https://example.org/", "open this address instead of the service's own port"},
		{"dashboard.search", "true", "the service is the browser's search engine"},
		{"dashboard.search_url", "/search?q={searchTerms}", "its search address"},
		{"workspace.category", "tools", "reported by /api/services"},
	}},
}

func runeLen(s string) int { return len([]rune(s)) }

func ljust(s string, w int) string {
	if n := runeLen(s); n < w {
		return s + strings.Repeat(" ", w-n)
	}
	return s
}

// MenuText is LabelMenu as commented compose list entries, one line each, grouped under a heading.
func MenuText(indent string) string { return menuText(indent, LabelMenu) }

func menuText(indent string, groups []LabelGroup) string {
	type entry struct{ text, note, group string }
	var entries []entry
	width := 0
	for _, g := range groups {
		for _, l := range g.Items {
			t := `- "` + l.Name + "=" + l.Example + `"`
			entries = append(entries, entry{t, l.Note, g.Name})
			if n := runeLen(t); n > width {
				width = n
			}
		}
	}
	out := []string{indent + "# More om labels, uncomment what you need (om docs guide):"}
	last := ""
	for _, e := range entries {
		if e.group != last {
			out = append(out, indent+"# "+e.group)
			last = e.group
		}
		out = append(out, indent+"# "+ljust(e.text, width)+"  # "+e.note)
	}
	return strings.Join(out, "\n") + "\n"
}

// AITemplate is the compose file a chat AI fills in (docs/COMPOSE-RULES.md holds it verbatim): the layout and label
// form of RenderCompose, with every optional part and every label om offers commented out, so a file the AI wrote
// and one written by hand from `om add` read the same. container_name and networks are left out: om adds them.
func AITemplate() string {
	return "services:\n" +
		"  app:                                     # the app's name, lowercase; the service with the web page comes first\n" +
		"    image: docker.io/owner/app:1.2.3       # the full image name and an exact version\n" +
		"    restart: unless-stopped\n" +
		"    expose:\n" +
		"      - \"8080\"                             # the port the app listens on inside the container\n" +
		"    security_opt:\n" +
		"      - no-new-privileges:true\n" +
		"    cap_drop:\n" +
		"      - ALL\n" +
		"    # Most images start as root and switch to their own user, which needs these five;\n" +
		"    # leave them commented if the image runs as non-root from the start.\n" +
		"    # cap_add:\n" +
		"    #   - CHOWN\n" +
		"    #   - DAC_OVERRIDE\n" +
		"    #   - FOWNER\n" +
		"    #   - SETGID\n" +
		"    #   - SETUID\n" +
		"    # environment:\n" +
		"    #   - \"TZ=Etc/UTC\"\n" +
		"    # volumes:\n" +
		"    #   - data:/data                       # what the app keeps: a named volume, listed again at the end\n" +
		"    #   - ${HOME}/Pictures:/pictures:ro    # one of the user's folders: read-only unless the app must change it\n" +
		"    # secrets:\n" +
		"    #   - db_password                      # the app reads /run/secrets/db_password; listed again at the end\n" +
		"    # healthcheck:\n" +
		"    #   test: [\"CMD-SHELL\", \"wget -q -O /dev/null http://127.0.0.1:8080/ || exit 1\"]\n" +
		"    #   interval: 30s\n" +
		"    #   timeout: 5s\n" +
		"    #   retries: 3\n" +
		"    #   start_period: 30s\n" +
		"    labels:\n" +
		"      - \"dashboard.name=App\"\n" +
		"      - \"dashboard.icon=📦\"\n" +
		"      - \"dashboard.description=What it is, in a few words\"\n" +
		"      - \"dashboard.scope=private\"\n" +
		"      - \"dashboard.web=true\"\n" +
		menuText("      ", append(append([]LabelGroup{}, LabelMenu...), MoreLabels...)) +
		"\n" +
		"# volumes:\n" +
		"#   data:\n" +
		"# secrets:\n" +
		"#   db_password:\n" +
		"#     file: ./secrets/db_password\n"
}

// YAMLLabelSafe reports a value that can sit inside a double-quoted compose label.
func YAMLLabelSafe(v string) bool { return !strings.ContainsAny(v, "\"\\\n\r") }

// AddArgs are the `om add` options.
type AddArgs struct {
	Name, Image, Domain, Icon, Desc string
	Port                            int // 0: not given
	Project, NoWeb, Public          bool
	Extra                           []KV     // more labels to write as active ones (the interactive `om add` chooses them); each key must be a known label
	Volumes                         []string // data the service keeps, as "name:/path/in/the/container" (a named volume the engine manages)
	Env                             []KV     // environment variables
	Secrets                         []string // names of secrets the service reads from /run/secrets/<name> (see `om secrets`)
	Health                          string   // a health check command run inside the container; "" for none
	NonRoot                         bool     // the image runs as non-root from the start: drop every capability, add none
	Caps                            []string // capabilities the image needs on top (NET_BIND_SERVICE for a server on port 80)
	Build                           bool     // a project built from its own Dockerfile (build: .) instead of an image
	Start                           string   // a project's start command: its code is mounted at /app and this runs there
}

// Plan is the validated `om add` request.
type Plan struct {
	WSID, Name, Dest, Image, Domain, Icon, Desc string
	Port                                        int
	IsProject, CustomImage, Public, NoWeb       bool
	Extra                                       []KV
	Volumes                                     []string
	Env                                         []KV
	Secrets                                     []string
	Health                                      string
	NonRoot                                     bool
	Caps                                        []string
	Build                                       bool
	Start                                       string
}

// MakePlan validates the request. The error text is what to show.
func MakePlan(a AddArgs, wsID, root string, exists func(string) bool) (Plan, error) {
	name := strings.ReplaceAll(strings.ToLower(a.Name), " ", "-")
	if !workspace.IsSafeName(name) {
		return Plan{}, fmt.Errorf("Error: invalid name '%s' (allowed: lowercase letters, digits, '-')", name)
	}
	kind := "services"
	if a.Project {
		kind = "projects"
	}
	dest := filepath.Join(root, kind, name)
	if exists(dest) {
		return Plan{}, fmt.Errorf("Error: '%s' already exists at %s", name, dest)
	}
	if a.Image != "" && a.Port == 0 && !a.NoWeb {
		return Plan{}, fmt.Errorf("Error: with --image, also pass --port (the port that image listens on inside the container).")
	}
	if (a.Build || a.Start != "") && !a.Project {
		return Plan{}, fmt.Errorf("Error: --build and --start are for a project (--project)")
	}
	if a.Build && a.Image != "" {
		return Plan{}, fmt.Errorf("Error: a project is built from its Dockerfile (--build) or runs an image (--image), not both")
	}
	if a.Start != "" && (!OneLine(a.Start) || !YAMLLabelSafe(a.Start)) {
		return Plan{}, fmt.Errorf("Error: the start command must be one line, without quotes, backslashes or line breaks")
	}
	image, port := a.Image, a.Port
	if a.Build {
		image = ""
		if port == 0 {
			port = 8080
		}
	} else if a.Project {
		if image == "" {
			image = DefaultProjectImage
		}
		if port == 0 {
			port = 3000
		}
	} else {
		if image == "" {
			image = DefaultServiceImage
		}
		if port == 0 {
			port = 8080
		}
	}
	domain := a.Domain
	if domain == "" {
		domain = wsID + "." + name + ".localhost"
	}
	domain = strings.ToLower(domain)
	icon := a.Icon
	if icon == "" {
		icon = "📦"
		if a.Project {
			icon = "⚡"
		}
	}
	desc := a.Desc
	if desc == "" {
		desc = "Self-hosted service: " + name
		if a.Project {
			desc = "Developer project: " + name
		}
	}
	if !workspace.SafeDomainRE.MatchString(domain) {
		return Plan{}, fmt.Errorf("Error: invalid domain '%s'", domain)
	}
	space := false
	for _, r := range image {
		space = space || py.IsSpace(r) || unicode.IsSpace(r)
	}
	if space || !YAMLLabelSafe(image) {
		return Plan{}, fmt.Errorf("Error: invalid image '%s'", image)
	}
	if !(YAMLLabelSafe(icon) && YAMLLabelSafe(desc)) {
		return Plan{}, fmt.Errorf("Error: --icon/--desc must not contain quotes, backslashes or newlines")
	}
	for _, kv := range a.Extra {
		if !KnownLabel(kv.Key) {
			return Plan{}, fmt.Errorf("Error: '%s' is not a label om knows (see docs/LABELS.md)", kv.Key)
		}
		if kv.Value == "" || !YAMLLabelSafe(kv.Value) {
			return Plan{}, fmt.Errorf("Error: invalid value for %s: it must not be empty or contain quotes, backslashes or newlines", kv.Key)
		}
	}
	for _, v := range a.Volumes {
		if err := CheckVolume(v); err != nil {
			return Plan{}, err
		}
	}
	for _, kv := range a.Env {
		if !envKeyRE.MatchString(kv.Key) || !YAMLLabelSafe(kv.Value) {
			return Plan{}, fmt.Errorf("Error: invalid environment variable '%s' (a name in capitals, digits and _; a value without quotes, backslashes or line breaks)", kv.Key)
		}
	}
	for _, sec := range a.Secrets {
		if !secretNameRE.MatchString(sec) {
			return Plan{}, fmt.Errorf("Error: invalid secret name '%s' (lowercase letters, digits and _)", sec)
		}
	}
	if a.Health != "" && !YAMLLabelSafe(a.Health) {
		return Plan{}, fmt.Errorf("Error: the health check must not contain quotes, backslashes or line breaks")
	}
	return Plan{WSID: wsID, Name: name, Dest: dest, IsProject: a.Project, Image: image, Port: port, Domain: domain, Icon: icon, Desc: desc,
		CustomImage: a.Image != "" || a.Build, Public: a.Public, NoWeb: a.NoWeb, Extra: a.Extra, Volumes: a.Volumes, Env: a.Env, Secrets: a.Secrets, Health: a.Health, NonRoot: a.NonRoot, Caps: a.Caps,
		Build: a.Build, Start: a.Start}, nil
}

var (
	envKeyRE     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	secretNameRE = regexp.MustCompile(`^[a-z0-9_]+$`)
	volumeRE     = regexp.MustCompile(`^([a-z0-9][a-z0-9_.-]*):(/[A-Za-z0-9_./-]*)$`)
)

// ValidEnvKey reports whether s is usable as an environment variable name.
func ValidEnvKey(s string) bool { return envKeyRE.MatchString(s) }

// ValidSecretName reports whether s is usable as a secret name.
func ValidSecretName(s string) bool { return secretNameRE.MatchString(s) }

// CheckVolume validates "name:/path" (a named volume mounted at an absolute path in the container).
func CheckVolume(v string) error {
	if !volumeRE.MatchString(v) {
		return fmt.Errorf("Error: invalid data folder '%s' (use name:/path/in/the/container, for example data:/var/lib/app)", v)
	}
	return nil
}

// runtimeBlocks are the compose lines for environment, data, secrets and the health check, and the top-level sections
// they need.
func runtimeBlocks(p Plan) (service, top string) {
	if len(p.Env) > 0 {
		service += "    environment:\n"
		for _, kv := range p.Env {
			service += "      - \"" + kv.Key + "=" + strings.ReplaceAll(kv.Value, "$", "$$") + "\"\n"
		}
	}
	if p.Start != "" || len(p.Volumes) > 0 {
		service += "    volumes:\n"
	}
	if p.Start != "" {
		service += "      - ./:/app:Z\n" // the project's code, where its start command runs
	}
	if len(p.Volumes) > 0 {
		top += "volumes:\n"
		for _, v := range p.Volumes {
			service += "      - " + v + "\n"
			top += "  " + v[:strings.Index(v, ":")] + ":\n"
		}
		top += "\n"
	}
	if len(p.Secrets) > 0 {
		service += "    secrets:\n"
		top += "secrets:\n"
		for _, sec := range p.Secrets {
			service += "      - " + sec + "\n"
			top += "  " + sec + ":\n    file: ./secrets/" + sec + "\n"
		}
		top += "\n"
	}
	if p.Health != "" {
		service += "    healthcheck:\n      test: [\"CMD-SHELL\", \"" + p.Health + "\"]\n      interval: 30s\n      timeout: 5s\n      retries: 3\n      start_period: 30s\n"
	}
	return service, top
}

// KnownLabel reports whether key is one of the labels `om add` sets or offers (ActiveLabels and LabelMenu).
func KnownLabel(key string) bool {
	for _, l := range ActiveLabels {
		if l.Name == key {
			return true
		}
	}
	for _, g := range append(append([]LabelGroup{}, LabelMenu...), MoreLabels...) {
		for _, l := range g.Items {
			if l.Name == key {
				return true
			}
		}
	}
	return false
}

// ProjectFiles are the files written next to the compose file of a project: the Node starter for the default image, a
// Dockerfile to edit for one built here.
func ProjectFiles(p Plan) map[string]string {
	if p.Build {
		return map[string]string{"Dockerfile": DockerfileText(p.Name, p.Port)}
	}
	if !(p.IsProject && !p.CustomImage) {
		return nil
	}
	scripts := py.NewObject()
	scripts.Set("dev", "node --watch server.js")
	pkg := py.NewObject()
	pkg.Set("name", p.Name)
	pkg.Set("private", true)
	pkg.Set("scripts", scripts)
	return map[string]string{"server.js": ProjectServerJS, "package.json": py.Dumps(pkg) + "\n"}
}

// Hardening is the least-privilege block. om's own images are known to run with no capabilities and a read-only
// filesystem; an image of your choice usually starts as root and switches user, so it keeps only the five
// capabilities that needs.
func Hardening(customImage bool) string {
	if customImage {
		return "    # Most images start as root and switch to their own user, which needs these five;\n" +
			"    # remove them if your image runs as non-root from the start.\n" +
			"    cap_drop:\n      - ALL\n    cap_add:\n      - CHOWN\n      - DAC_OVERRIDE\n      - FOWNER\n      - SETGID\n      - SETUID\n"
	}
	return "    cap_drop:\n      - ALL\n    read_only: true\n    tmpfs:\n      - /tmp\n"
}

// hardening is Hardening, with no capability at all for an image that runs as non-root from the start.
func hardening(p Plan) string {
	h := Hardening(p.CustomImage)
	if p.CustomImage && p.NonRoot {
		h = "    # This image runs as non-root from the start: no capability at all.\n    cap_drop:\n      - ALL\n"
	}
	if !p.CustomImage || len(p.Caps) == 0 {
		return h
	}
	if !strings.Contains(h, "cap_add:") {
		h += "    cap_add:\n"
	}
	for _, c := range p.Caps {
		h += "      - " + c + "\n"
	}
	return h
}

// RenderCompose is the service's compose.yml: 'expose' (never 'ports') keeps it off host interfaces; the edge is the
// only ingress.
func RenderCompose(p Plan) string {
	port := strconv.Itoa(p.Port)
	project := ""
	if p.IsProject && !p.CustomImage {
		project = "    working_dir: /app\n    command: [\"node\", \"--watch\", \"server.js\"]\n    environment:\n      - PORT=" + port + "\n      - PROJECT_NAME=" + p.Name +
			"\n    volumes:\n      - ./:/app:Z\n"
	}
	scope, web := "private", "true"
	if p.Public {
		scope = "public"
	}
	if p.NoWeb {
		web = "false"
	}
	rtService, rtTop := "", ""
	if !(p.IsProject && !p.CustomImage) {
		rtService, rtTop = runtimeBlocks(p)
	}
	extra := ""
	for _, kv := range p.Extra {
		extra += "      - \"" + kv.Key + "=" + kv.Value + "\"\n"
	}
	source := "    image: " + p.Image + "\n"
	if p.Build {
		source = "    build: .\n"
	}
	if p.Start != "" {
		source += "    working_dir: /app\n    command: [\"sh\", \"-c\", \"" + p.Start + "\"]\n"
	}
	return "# priority: 50\nservices:\n  " + p.Name + ":\n" + source + "    container_name: ${WORKSPACE_ID:-" + p.WSID + "}_" + p.Name +
		"\n    restart: unless-stopped\n" + project + rtService + "    security_opt:\n      - no-new-privileges:true\n" + hardening(p) +
		"    labels:\n      - \"workspace.id=${WORKSPACE_ID:-" + p.WSID + "}\"\n      - \"dashboard.name=" + py.Title(p.Name) + "\"\n" +
		"      - \"dashboard.icon=" + p.Icon + "\"\n      - \"dashboard.description=" + p.Desc + "\"\n      - \"dashboard.port=" + port + "\"\n" +
		"      - \"dashboard.domain=" + p.Domain + "\"\n      - \"dashboard.scope=" + scope + "\"\n      - \"dashboard.web=" + web + "\"\n" + extra +
		MenuText("      ") + "    expose:\n      - \"" + port + "\"\n    networks:\n      - default\n\n" + rtTop + "networks:\n  default:\n    name: ${WORKSPACE_NET:-" + p.WSID +
		"_net}\n    external: true\n"
}

// EditArgs are the `om edit` options.
type EditArgs struct {
	Scope, Icon, Desc, Name string
	Port                    int
}

// KV is one label and its new value.
type KV struct{ Key, Value string }

// LabelUpdates returns the dashboard labels `om edit` was asked to set, in the order they are applied.
func LabelUpdates(a EditArgs) ([]KV, error) {
	port := ""
	if a.Port != 0 {
		port = strconv.Itoa(a.Port)
	}
	wanted := []KV{{"dashboard.scope", strings.ToLower(a.Scope)}, {"dashboard.port", port}, {"dashboard.icon", a.Icon},
		{"dashboard.description", a.Desc}, {"dashboard.name", a.Name}}
	var updates []KV
	for _, kv := range wanted {
		if kv.Value != "" {
			updates = append(updates, kv)
		}
	}
	if len(updates) == 0 {
		return nil, fmt.Errorf("No edits specified. Use --scope, --port, --icon, --desc, or --name.")
	}
	for _, kv := range updates {
		if !YAMLLabelSafe(kv.Value) {
			return nil, fmt.Errorf("Error: values must not contain quotes, backslashes or newlines")
		}
	}
	return updates, nil
}
