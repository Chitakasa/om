package cli

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Chitakasa/om/internal/egress"
	"github.com/Chitakasa/om/internal/flow"
	"github.com/Chitakasa/om/internal/routes"
	"github.com/Chitakasa/om/internal/runcmd"
	"github.com/Chitakasa/om/internal/scaffold"
	"github.com/Chitakasa/om/internal/scripts"
	"github.com/Chitakasa/om/internal/wizard"
	"github.com/Chitakasa/om/internal/workspace"
)

// The questions of `om add`, as data (internal/flow): the terminal asks them through flow.Asker and the control panel
// draws them from /api/flows, so neither has its own copy. Every answer becomes an `om add` argument, and the command
// then runs as if typed: TestTheAddFlowCoversEveryAddOption holds the two together.

func choice(id, ask string, opts ...flow.Option) flow.Step {
	return flow.Step{ID: id, Kind: flow.Choice, Ask: ask, Options: opts}
}

// serviceSections are the "Customise more" questions of a service om writes or brings in. own adds the ones an
// imported compose file answers itself (its data, settings and health check).
func serviceSections(own bool) []flow.Step {
	sec := func(id, ask, help string, steps ...flow.Step) flow.Step {
		return flow.Step{ID: id, Kind: flow.Section, Ask: ask, Help: help, Steps: steps}
	}
	out := []flow.Step{
		sec("access", "Who can reach it", "this machine, your VPN, the LAN; from which addresses; om's login",
			choice("public", "Who can reach it?",
				flow.Option{Label: "This machine and your VPN devices", Hint: "private (dashboard.scope=private)", Value: "private"},
				flow.Option{Label: "Also your local network", Hint: "public (dashboard.scope=public)", Value: "public", Set: map[string]string{"public": "true"}}),
			flow.Step{ID: "allow", Kind: flow.Text, Ask: "Only from these addresses", Help: "vpn, or addresses and ranges like 10.0.0.5, 192.168.1.0/24; empty: no restriction", Label: "om.net.allow", Check: "net"},
			flow.Step{ID: "auth", Kind: flow.Choice, Ask: "om's login", Label: "om.auth", When: []flow.Cond{flow.Is("kind", "web", "")}, Options: []flow.Option{
				{Label: "Ask for it", Hint: "the default", Value: ""},
				{Label: "Skip it here", Hint: "om.auth=off: only for an app with accounts of its own", Value: "off"}}}),
		sec("outbound", "Outbound traffic", "what the service may connect to",
			flow.Step{ID: "egress", Kind: flow.Choice, Ask: "Outbound traffic", Label: "om.egress", Options: []flow.Option{
				{Label: "Nothing", Hint: "the default: no route out", Value: ""},
				{Label: "Let om learn what it uses", Hint: "om.egress=learn, then `om egress log --apply` writes the list", Value: "learn"},
				{Label: "Only these hosts", Hint: "om.egress=host,host", Value: "hosts", Then: []flow.Step{
					{ID: "hosts", Kind: flow.Text, Ask: "Hosts, separated by commas", Example: "api.example.org,*.example.org", Label: "om.egress", Required: true, Check: "hosts"}}},
				{Label: "Anything on the internet", Hint: "om.egress=internet; only for services that hold no secrets", Value: "internet"},
				{Label: "Anything, and om records it", Hint: "om.egress=audit", Value: "audit"}}}),
		sec("limits", "Limits", "memory and CPU",
			flow.Step{ID: "mem", Kind: flow.Text, Ask: "Memory limit", Help: "for example 256m or 2g; empty: none", Label: "om.mem", Check: "mem"},
			flow.Step{ID: "cpus", Kind: flow.Text, Ask: "CPU limit", Help: "for example 0.5 or 2; empty: none", Label: "om.cpus", Check: "cpus"}),
		sec("updates", "Updates", "",
			flow.Step{ID: "update", Kind: flow.Choice, Ask: "Updates", Label: "om.update", Options: []flow.Option{
				{Label: "Keep the default", Hint: "you run `om update` when you want", Value: ""},
				{Label: "Hold", Hint: "om.update=hold: the image never changes unless you say", Value: "hold"},
				{Label: "Automatic", Hint: "om.update=auto: the scheduled sync updates it and reverts if the health check fails", Value: "auto"}}}),
		sec("logging", "Logging", "",
			flow.Step{ID: "log", Kind: flow.Choice, Ask: "Logging", Label: "om.log", Options: []flow.Option{
				{Label: "Keep the default", Hint: "access logs hold no URLs or client addresses", Value: ""},
				{Label: "Leave no trace", Hint: "om.log=off: no access or connection log, no output kept", Value: "off"}}}),
		sec("card", "Dashboard card", "icon, description and the address it shows",
			flow.Step{ID: "icon", Kind: flow.Text, Ask: "Icon", Help: "an emoji", Arg: "icon", Check: "card"},
			flow.Step{ID: "desc", Kind: flow.Text, Ask: "Description", Arg: "desc", Check: "card"},
			flow.Step{ID: "domain", Kind: flow.Text, Ask: "Address shown on the card", Help: "informational; empty: <workspace>.<name>.localhost", Arg: "domain", Check: "domain"}),
	}
	if own {
		out = append(out,
			sec("data", "Data it keeps", "folders that survive updates",
				flow.Step{ID: "data", Kind: flow.List, Ask: "Folders inside the container", Example: "/var/lib/app", Help: "each is kept in a managed volume", Arg: "data", Check: "abs-path", Suggest: "data"}),
			sec("settings", "Settings and secrets", "environment variables, passwords, tokens",
				flow.Step{ID: "env", Kind: flow.List, Ask: "Settings, KEY=value", Example: "TZ=Europe/Berlin", Arg: "env", Check: "env"},
				flow.Step{ID: "secret", Kind: flow.List, Ask: "Secrets, kept encrypted (name, or name=SETTING that points the image at the file)", Example: "db_password=POSTGRES_PASSWORD_FILE", Arg: "secret", Check: "secret"}),
			sec("health", "Health check", "how om tells it is working",
				flow.Step{ID: "health", Kind: flow.Choice, Ask: "Health check", Arg: "health", Options: []flow.Option{
					{Label: "None", Hint: "the image's own, if it has one", Value: ""},
					{Label: "A web page answers", Hint: "its port (needs curl or wget inside the image)", Value: "http"},
					{Label: "Run a command", Hint: "healthy when it exits 0", Value: "cmd", Then: []flow.Step{
						{ID: "health_cmd", Kind: flow.Text, Ask: "Command (runs inside the container)", Arg: "health", Required: true, Check: "command"}}}}}))
	}
	return out
}

// addFlow is `om add` as questions.
func (a *App) addFlow() flow.Flow {
	name := flow.Step{ID: "name", Kind: flow.Text, Ask: "Name", Help: "lowercase letters, digits and -", Arg: "name", Required: true, Check: "name"}
	ownName := flow.Step{ID: "name", Kind: flow.Text, Ask: "Name", Help: "empty: the one it brings", Arg: "name", Check: "name"}
	image := func(required bool, when ...flow.Cond) flow.Step {
		s := flow.Step{ID: "image", Kind: flow.Text, Ask: "Image", Example: "docker.io/library/redis:7", Arg: "image", Required: required, Check: "image", When: when}
		if !required {
			s.Help = "empty: a small nginx to try"
		}
		return s
	}
	look := flow.Step{ID: "look", Kind: flow.Suggest, Ask: "Look inside the image for its port and data folders", Help: "downloads it, which om start would do anyway", Source: "image", From: "image", When: []flow.Cond{flow.IsSet("image", true)}}
	port := func(when ...flow.Cond) flow.Step {
		return flow.Step{ID: "port", Kind: flow.Text, Ask: "Port it listens on inside the container", Arg: "port", Required: true, Check: "port", Suggest: "port", When: when}
	}
	keeps := flow.Step{ID: "data", Kind: flow.List, Ask: "Folders it keeps data in (kept in managed volumes)", Arg: "data", Check: "abs-path", Suggest: "data", When: []flow.Cond{flow.IsSet("suggest.data", true)}}
	var apps []flow.Option
	for _, x := range scaffold.Catalog {
		apps = append(apps, flow.Option{Label: x.Icon + " " + x.Title, Hint: x.Desc, Value: x.Name})
	}
	langs := func(list []string, arg string) flow.Step {
		s := flow.Step{ID: "lang", Kind: flow.Choice, Ask: "Language", Arg: arg, Default: scaffold.DefaultScriptLang(a.GOOS)}
		about := map[string]string{"bash": "the usual shell on Linux and macOS", "sh": "the plainest shell, on every Unix", "python": "python3 on this machine", "powershell": "Windows, or pwsh elsewhere"}
		for _, l := range list {
			s.Options = append(s.Options, flow.Option{Label: l, Hint: about[l], Value: l})
		}
		return s
	}
	app := flow.Option{Label: "An app or service", Hint: "runs in containers: a web app, a database, a game server, …", Value: "app", Then: []flow.Step{
		choice("how", "How should its compose file be written?",
			flow.Option{Label: "Describe it, a chat AI writes it", Hint: "any free chat AI; om copies the request and checks the answer", Value: "ai", Set: map[string]string{"ai": "true"}, Then: []flow.Step{
				name,
				{ID: "about", Kind: flow.Text, Ask: "What should it run?", Help: "the app, its website, the folders it uses; empty: say it in the chat", Arg: "about", Check: "card"},
				{ID: "answer", Kind: flow.File, Ask: "The AI's answer, if you already have it", Help: "empty: om copies the request first and reads the answer from the clipboard", Arg: "from", Check: "file"}}},
			flow.Option{Label: "From om's catalog", Hint: "apps om adds in one step, least-privileged and pinned", Value: "catalog", Then: append([]flow.Step{
				{ID: "app", Kind: flow.Choice, Ask: "Which app?", Arg: "app", Options: apps},
				{ID: "name", Kind: flow.Text, Ask: "Name", Help: "lowercase letters, digits and -", Arg: "name", Default: "{app}", Required: true, Check: "name"}},
				serviceSections(false)...)},
			flow.Option{Label: "Step by step here", Hint: "a few questions: one container, from a small nginx to an image you pick", Value: "steps", Then: append([]flow.Step{
				name,
				choice("kind", "What kind?",
					flow.Option{Label: "A web app or site", Hint: "reached in the browser; a small nginx to try, or an image you pick", Value: "web"},
					flow.Option{Label: "A TCP server", Hint: "a game server or database that other devices connect to", Value: "tcp", Set: map[string]string{"no_web": "true", "label:om.tcp": "{port}"}},
					flow.Option{Label: "A background service", Hint: "runs on its own, with no network address", Value: "worker", Set: map[string]string{"no_web": "true"}}),
				image(false, flow.Is("kind", "web")), image(true, flow.Is("kind", "tcp", "worker")), look,
				port(flow.Is("kind", "web"), flow.IsSet("image", true)), port(flow.Is("kind", "tcp")), keeps},
				serviceSections(true)...)},
			flow.Option{Label: "A compose file you have", Hint: "a file or folder: ports become expose, om adds its labels and checks it", Value: "compose", Then: []flow.Step{
				{ID: "from", Kind: flow.File, Ask: "The compose file, or the folder that has it", Arg: "from", Required: true, Check: "file"}, ownName}},
			flow.Option{Label: "A docker run line", Hint: "the whole docker run or podman run command", Value: "run", Then: []flow.Step{
				{ID: "run", Kind: flow.Text, Ask: "The docker run or podman run command", Example: "docker run -d -p 8080:80 nginx:1.27", Arg: "run", Required: true, Check: "run"}, ownName}},
			flow.Option{Label: "A git repository", Hint: "its compose file, or its Dockerfile built here; om update fetches it again", Value: "git", Then: []flow.Step{
				{ID: "git", Kind: flow.Text, Ask: "Repository address", Example: "https://codeberg.org/you/app.git", Arg: "git", Required: true, Check: "git"},
				{ID: "ref", Kind: flow.Text, Ask: "Branch or tag", Help: "empty: its default branch", Arg: "ref", Check: "ref"},
				{ID: "gport", Kind: flow.Text, Ask: "Port", Help: "only for a Dockerfile without EXPOSE; empty: from its Dockerfile", Arg: "port", Check: "port"},
				ownName}}),
	}}
	script := flow.Option{Label: "A script", Hint: "in scripts/<folder>/: templates to fill in, run with om run, scheduled with om schedule", Value: "script", Then: []flow.Step{
		{ID: "folder", Kind: flow.Text, Ask: "Folder below scripts/", Help: "empty: scripts/ itself", Example: "backups", Arg: "folder", Check: "script-folder"},
		{ID: "script", Kind: flow.List, Ask: "Script names", Example: "nightly", Arg: "script", Required: true, Check: "script-name"},
		langs(scaffold.ScriptLangs, "lang"),
		{ID: "sdesc", Kind: flow.Text, Ask: "What they do, in one line", Help: "om scripts shows it; empty: fill it in later", Arg: "desc", Check: "card"},
	}}
	project := flow.Option{Label: "A project: your own code", Hint: "in projects/<name>/: in a container, or on this machine", Value: "project", Set: map[string]string{"project": "true"}, Then: []flow.Step{
		name,
		choice("where", "Where does it run?",
			flow.Option{Label: "In a container", Hint: "reached in the browser through om, like a service", Value: "container", Then: append([]flow.Step{
				choice("runtime", "How is it run?",
					flow.Option{Label: "Node.js with live reload", Hint: "a starter server.js; edits show at once", Value: "node"},
					flow.Option{Label: "Its own Dockerfile", Hint: "om writes one to start from and builds it", Value: "build", Set: map[string]string{"build": "true"}, Then: []flow.Step{
						{ID: "port", Kind: flow.Text, Ask: "Port it listens on inside the container", Arg: "port", Default: "8080", Required: true, Check: "port"}}},
					flow.Option{Label: "An image you pick, with the code mounted", Hint: "your code at /app inside, started by your command", Value: "image", Then: []flow.Step{
						image(true), look, port(),
						{ID: "start", Kind: flow.Text, Ask: "Command that starts it, run in /app", Example: "npm run dev", Arg: "start", Required: true, Check: "start"}}}),
				keeps}, serviceSections(true)...)},
			flow.Option{Label: "On this machine", Hint: "no container: a start script, run with om run projects/<name>", Value: "host", Set: map[string]string{"host": "true"}, Then: []flow.Step{
				{ID: "start", Kind: flow.Text, Ask: "Command that starts it, run in its folder", Example: "npm run dev", Arg: "start", Required: true, Check: "start"},
				langs(scaffold.HostLangs, "lang")}}),
	}}
	return flow.Flow{Key: "add", Title: "Add", Command: "add",
		Intro: "nothing is written until you confirm",
		Steps: []flow.Step{choice("what", "What are you adding?", app, script, project)},
		Derive: []flow.Derive{ // keeping data and reaching the whole internet needs the operator's explicit waiver
			{When: []flow.Cond{flow.Is("egress", "learn", "internet", "audit"), flow.IsSet("data", true)}, To: "label:om.policy.allow", Value: "egress"},
			{When: []flow.Cond{flow.Is("egress", "learn", "internet", "audit"), flow.IsSet("secret", true)}, To: "label:om.policy.allow", Value: "egress"},
		}}
}

// Flows are every flow the CLI has, for the panel.
func (a *App) Flows() []flow.Flow { return []flow.Flow{a.addFlow()} }

// flowChecks names every check flowCheck knows; a flow may use no other (TestEveryFlowCheckIsKnown).
var flowChecks = []string{"name", "image", "port", "abs-path", "env", "secret", "net", "hosts", "mem", "cpus", "card", "command", "start",
	"domain", "file", "run", "git", "ref", "script-folder", "script-name"}

// flowCheck is the named checks of the flows' answers, in a workspace folder (root; "" when there is none).
func (a *App) flowCheck(root string) func(check, v string, ans flow.Answers) string {
	return func(check, v string, ans flow.Answers) string {
		safe := "No quotes, backslashes or line breaks."
		switch check {
		case "name":
			if !workspace.IsSafeName(v) {
				return "Use lowercase letters, digits and - only."
			}
			for _, kind := range []string{"services", "projects"} {
				if _, err := os.Stat(filepath.Join(root, kind, v)); root != "" && err == nil {
					return v + " already exists here."
				}
			}
		case "image":
			if strings.ContainsAny(v, " \t") || !scaffold.YAMLLabelSafe(v) {
				return "An image has no spaces, quotes or backslashes."
			}
		case "port":
			return portCheck(v)
		case "abs-path":
			if !absPathRE.MatchString(v) || v == "/" {
				return "Type an absolute path such as /data."
			}
		case "env":
			k, val, ok := strings.Cut(v, "=")
			switch {
			case !ok || !scaffold.ValidEnvKey(k):
				return "Type it as KEY=value, with a name in capitals, digits and _."
			case !scaffold.YAMLLabelSafe(val):
				return "The value must not contain quotes, backslashes or line breaks."
			case secretishRE.MatchString(k) && !strings.HasSuffix(k, "_FILE"):
				return k + " looks like a secret: add it as a secret instead, so it is kept encrypted (" + strings.ToLower(k) + "=" + k + "_FILE)."
			}
		case "secret":
			n, via, has := strings.Cut(v, "=")
			if !scaffold.ValidSecretName(n) {
				return "A secret's name: lowercase letters, digits and _."
			}
			if has && !scaffold.ValidEnvKey(via) {
				return "After =, the setting's name: capitals, digits and _, such as POSTGRES_PASSWORD_FILE."
			}
		case "net":
			if _, problems := routes.ParseNetPolicy(map[string]string{routes.NetAllow: v}, a.Settings().VPNAllow()); len(problems) > 0 {
				return problems[0]
			}
		case "hosts":
			for _, h := range strings.Split(v, ",") {
				if h = strings.ToLower(strings.TrimSpace(h)); !egress.ValidHost(h) {
					return "'" + h + "' is not a host name (a leading *. is allowed)."
				}
			}
		case "mem":
			n := len(v)
			if _, err := strconv.Atoi(v[:max(n-1, 0)]); n < 2 || !strings.ContainsRune("kKmMgG", rune(v[n-1])) || err != nil {
				return "Use a number with k, m or g, for example 256m."
			}
		case "cpus":
			if f, err := strconv.ParseFloat(v, 64); err != nil || f <= 0 {
				return "Type a number above 0, for example 0.5."
			}
		case "card", "command", "start":
			if !scaffold.YAMLLabelSafe(v) || !scaffold.OneLine(v) {
				return safe
			}
		case "domain":
			if !workspace.SafeDomainRE.MatchString(strings.ToLower(v)) {
				return "An address such as app.example.org: letters, digits, - and dots."
			}
		case "file":
			if _, err := os.Stat(expandUser(v)); err != nil {
				return "There is no such file or folder."
			}
		case "run":
			if _, err := runcmd.Parse(v); err != nil {
				return err.Error()
			}
		case "git":
			if err := checkGit(v, ""); err != nil {
				return err.Error()
			}
		case "ref":
			if err := checkGit("https://example.org/x.git", v); err != nil {
				return err.Error()
			}
		case "script-folder":
			if !scaffold.ValidScriptFolder(v) {
				return "Up to three folder names joined by /: letters, digits, - and _."
			}
		case "script-name":
			if !scaffold.ValidScriptName(v) {
				return "Letters, digits, - and _ (the language gives the extension)."
			}
			if root != "" {
				for e := range scripts.ScriptExts {
					if _, err := os.Stat(filepath.Join(root, "scripts", filepath.FromSlash(ans["folder"]), v+e)); err == nil {
						return "scripts/" + strings.TrimPrefix(ans["folder"]+"/", "/") + v + e + " already exists."
					}
				}
			}
		}
		return ""
	}
}

// imageSuggestion is what an image says about itself, as a flow's suggestions: its first port and its data folders.
func imageSuggestion(info imageInfo) map[string]string {
	out := map[string]string{}
	if len(info.Ports) > 0 {
		out["port"] = strconv.Itoa(info.Ports[0])
	}
	if len(info.Volumes) > 0 {
		out["data"] = strings.Join(info.Volumes, "\n")
	}
	return out
}

// FlowSuggest looks inside an image for the panel, which asked by a click: from the engine, else downloaded first.
func (a *App) FlowSuggest(source, v string) (map[string]string, error) {
	if source != "image" {
		return nil, fmtErr("nothing to look inside: %s", source)
	}
	if strings.ContainsAny(v, " \t") || strings.HasPrefix(v, "-") || !scaffold.YAMLLabelSafe(v) {
		return nil, fmtErr("not an image: %s", v)
	}
	rt := a.Runtime()
	if info, ok := a.inspectImage(rt, v); ok {
		return imageSuggestion(info), nil
	}
	if r := a.RunIn([]string{rt, "pull", "-q", v}, "", nil); r.Code != 0 {
		return nil, fmtErr("could not download %s: %s", v, firstLine(strings.TrimSpace(r.Stderr)))
	}
	info, _ := a.inspectImage(rt, v)
	return imageSuggestion(info), nil
}

// addCommand is the add command's table entry.
func addCommand() *Command {
	for _, c := range commands {
		if c.Name == "add" {
			return c
		}
	}
	panic("no add command")
}

// givenArgs are the add options set on the command line, as a flow's arguments (to answer their questions first).
func givenArgs(ns Namespace) map[string]string {
	out := map[string]string{}
	for _, x := range addCommand().Args {
		switch v := ns[x.Dest].(type) {
		case bool:
			if v && x.Dest != "interactive" {
				out[x.Dest] = "true"
			}
		case string:
			if v != "" {
				out[x.Dest] = v
			}
		case int:
			if v != 0 {
				out[x.Dest] = strconv.Itoa(v)
			}
		case []string:
			if len(v) > 0 {
				out[x.Dest] = strings.Join(v, "\n")
			}
		}
	}
	return out
}

// flowNamespace turns a flow's arguments into what the parser would have made of the same command line.
func flowNamespace(args map[string]any) Namespace {
	ns := Namespace{}
	for _, x := range addCommand().Args {
		switch v := args[x.Dest].(type) {
		case bool:
			ns[x.Dest] = v
		case []any:
			l := []string{}
			for _, e := range v {
				l = append(l, e.(string))
			}
			ns[x.Dest] = l
		case string:
			if x.Type == "int" {
				n, _ := strconv.Atoi(v)
				ns[x.Dest] = n
			} else {
				ns[x.Dest] = v
			}
		}
	}
	return ns
}

// commandLine is the om command line of a flow's arguments, as it would be typed.
func commandLine(cmd *Command, args map[string]any) string {
	parts := []string{"om", cmd.Name}
	for _, x := range cmd.Args {
		v, ok := args[x.Dest]
		if !ok {
			continue
		}
		vals := []string{}
		switch t := v.(type) {
		case bool:
			if t {
				parts = append(parts, x.Flags[len(x.Flags)-1])
			}
			continue
		case []any:
			for _, e := range t {
				vals = append(vals, e.(string))
			}
		case string:
			vals = append(vals, t)
		}
		for _, s := range vals {
			if len(x.Flags) > 0 {
				parts = append(parts, x.Flags[len(x.Flags)-1])
			}
			parts = append(parts, shellQuote(s))
		}
	}
	return strings.Join(parts, " ")
}

// addInteractive is `om add` on a terminal: the flow's questions, a summary, then the command they make.
func (a *App) addInteractive(root, wsID string, ns Namespace) error {
	f := a.addFlow()
	p := &wizard.Prompter{In: a.In, Out: a.Out}
	ans, fixed := f.Prefill(givenArgs(ns), "name")
	k := flow.Asker{P: p, Out: a.Out, Check: a.flowCheck(root), Suggest: func(_, image string) (map[string]string, error) {
		info, ok, err := a.imageHints(p, image)
		if err != nil || !ok {
			return nil, err
		}
		return imageSuggestion(info), nil
	}}
	k.Command = func(ans flow.Answers) string {
		args := f.Args(ans)
		if _, ok := args["name"]; !ok && args["script"] == nil && ans["what"] != "script" {
			args["name"] = "<name>"
		}
		return commandLine(addCommand(), args) + " …"
	}
	cancelled := func() error { a.p("Cancelled: nothing was written."); return Exit(1) }
	a.p("\033[1m%s\033[0m  (Enter takes the [default]; %s; Ctrl-D cancels)", f.Title, f.Intro)
	if err := k.Walk(f.Steps, ans, fixed); err != nil {
		return cancelled()
	}
	for {
		args := f.Args(ans)
		a.p("\n\033[1mAbout to run\033[0m")
		for _, r := range f.Summary(ans) {
			a.p("  \033[2m%s:\033[0m %s%s", strings.TrimSuffix(r.Ask, "?"), r.Answer, pick(r.Label != "", "   \033[2m["+r.Label+"]\033[0m", ""))
		}
		a.p("\n  The same without questions:\n    \033[1m%s\033[0m\n", commandLine(addCommand(), args))
		sections := flow.Sections(f.Steps, ans)
		opts := []wizard.Option{{Label: "Go ahead"}}
		if len(sections) > 0 {
			opts = append(opts, wizard.Option{Label: "Customise more", Hint: sectionHint(sections)})
		}
		opts = append(opts, wizard.Option{Label: "Cancel"})
		i, err := p.Choose("What next?", opts, 0)
		if err != nil || i == len(opts)-1 {
			return cancelled()
		}
		if i == 0 {
			out := flowNamespace(args)
			if out.Bool("ai") || out.Str("from") != "" || out.Str("run") != "" || out.Str("git") != "" {
				return a.addNow(root, wsID, out, false) // these show what they change and ask again
			}
			return a.addNow(root, wsID, out, true)
		}
		if err := k.Customise(sections, ans); err != nil {
			return cancelled()
		}
	}
}

func sectionHint(sections []flow.Step) string {
	var names []string
	for _, s := range sections {
		names = append(names, strings.ToLower(s.Ask))
	}
	return strings.Join(names, ", ")
}

// customiseAnswers are a service's current choices as answers of serviceSections.
func customiseAnswers(args scaffold.AddArgs, w addAnswers) flow.Answers {
	ans := flow.Answers{"kind": w.kind, "public": pick(args.Public, "public", "private"), "allow": w.allow, "auth": pick(w.authOff, "off", ""),
		"mem": w.mem, "cpus": w.cpus, "update": w.update, "log": pick(w.logOff, "off", ""), "icon": args.Icon, "desc": args.Desc, "domain": args.Domain}
	switch w.egress {
	case "", "learn", "internet", "audit":
		ans["egress"] = w.egress
	default:
		ans["egress"], ans["hosts"] = "hosts", w.egress
	}
	var data, env, secrets []string
	for _, v := range args.Volumes {
		data = append(data, v[strings.Index(v, ":")+1:])
	}
	via := map[string]string{}
	for _, kv := range args.Env {
		if strings.HasPrefix(kv.Value, "/run/secrets/") {
			via[strings.TrimPrefix(kv.Value, "/run/secrets/")] = kv.Key
			continue
		}
		env = append(env, kv.Key+"="+kv.Value)
	}
	for _, s := range args.Secrets {
		secrets = append(secrets, s+pick(via[s] != "", "="+via[s], ""))
	}
	ans["data"], ans["env"], ans["secret"] = strings.Join(data, "\n"), strings.Join(env, "\n"), strings.Join(secrets, "\n")
	switch {
	case args.Health == "":
		ans["health"] = ""
	case args.Health == healthHTTP(max(args.Port, 1)) || args.Health == "http":
		ans["health"] = "http"
	default:
		ans["health"], ans["health_cmd"] = "cmd", args.Health
	}
	return ans
}

// addCustomise is the "Customise" menu of the add flow's sections, for a service being added or edited: it starts from
// the choices so far and writes the answers back.
func (a *App) addCustomise(p *wizard.Prompter, args *scaffold.AddArgs, w *addAnswers, own bool) error {
	ans := customiseAnswers(*args, *w)
	k := flow.Asker{P: p, Out: a.Out, Check: a.flowCheck("")}
	if err := k.Customise(flow.Sections(serviceSections(own), ans), ans); err != nil {
		return err
	}
	out := flowNamespace(flow.Flow{Steps: serviceSections(own)}.Args(ans))
	labels := map[string]string{}
	for _, l := range out.List("label") {
		k, v, _ := strings.Cut(l, "=")
		labels[k] = v
	}
	w.allow, w.egress, w.mem, w.cpus, w.update = labels["om.net.allow"], labels["om.egress"], labels["om.mem"], labels["om.cpus"], labels["om.update"]
	w.authOff, w.logOff = labels["om.auth"] == "off", labels["om.log"] == "off"
	args.Public, args.Icon, args.Desc, args.Domain = out.Bool("public"), out.Str("icon"), out.Str("desc"), out.Str("domain")
	if own {
		args.Volumes, args.Env, args.Secrets, args.Health = nil, nil, nil, ""
		if err := a.addFlagArgs(args, out); err != nil {
			return err
		}
	}
	return nil
}

// FlowCheck is a flow's check for the panel: the named check, in a workspace folder ("" for none).
func (a *App) FlowCheck(dir, check, v string, ans flow.Answers) string {
	return a.flowCheck(dir)(check, v, ans)
}
