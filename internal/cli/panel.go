package cli

import (
	"fmt"
	"strings"

	"github.com/Chitakasa/om/internal/localui"
)

// panelRule is how the control panel (`om ui`) treats one command, or one action of a command that has them. Every
// command and action needs one: TestPanelCoversEveryCommand fails otherwise, so the panel never falls behind the CLI.
type panelRule struct {
	class   localui.Class
	ws      string                   // "need": runs in a workspace's folder; "may": in one when chosen; "folder": in a folder the user names
	only    []string                 // the arguments the panel offers (nil: all of them but hide; none: no argument)
	hide    []string                 // arguments the panel never sends (the scheduler's, a terminal's, --yes it adds itself)
	need    []string                 // optional arguments this action needs
	raise   map[string]localui.Class // setting this argument makes the command this class
	help    map[string]string        // an argument's help, when the command's own fits another action
	confirm string                   // Danger's word: "" = the workspace (else the command); "@arg" = that argument's value
	yes     string                   // added once the user has confirmed
	stdin   string                   // "line", "twice" or "raw": a secret goes to stdin, never onto the command line
	secret  string                   // the secret's label
	reason  string                   // why a Sudo, Terminal or Never command is not run from the panel
	about   string                   // what this action does (an action's row would otherwise repeat its command's help)
}

const (
	pRead     = localui.Read
	pChange   = localui.Change
	pDanger   = localui.Danger
	pSudo     = localui.Sudo
	pTerminal = localui.Terminal
	pNever    = localui.Never
)

var none = []string{}

// The vpn command's one name argument means a tunnel for some actions and a device for others.
var (
	vpnIface  = map[string]string{"name": "The VPN's interface (wg0, zt…) or address"}
	vpnDevice = map[string]string{"name": "A device's address, a range, or a VPN's name"}
)

// panelActions are the action words of a command whose parser takes any word there (om preview <branch>).
var panelActions = map[string][]string{"preview": {"start", "list", "rm"}}

var panelRules = map[string]panelRule{
	"init":     {class: pChange, ws: "folder"},
	"undeinit": {class: pChange, ws: "folder"},
	"list":     {class: pRead, raise: map[string]localui.Class{"prune": pChange}},
	"ports":    {class: pRead},
	"status":   {class: pRead, ws: "may"},
	"scripts":  {class: pRead, ws: "need"},
	"script":   {class: pNever, reason: "the same as scripts"},

	"core start":   {class: pChange, only: none, about: "Start the Global Core (edge, router, proxy, dashboard)"},
	"core stop":    {class: pDanger, only: none, about: "Stop the Global Core: every service goes offline until it starts again"},
	"core restart": {class: pDanger, about: "Restart the core, or only the containers you name"},
	"core reload":  {class: pChange, only: none, about: "Regenerate every route and hot-reload the proxy"},
	"core update":  {class: pChange, only: none, about: "Pull the core's pinned images and recreate what changed"},
	"core heal":    {class: pChange, only: none, about: "Revive dead containers; restart what an address change left behind"},
	"core watch":   {class: pTerminal, only: none, reason: "runs until it is stopped (the boot timer starts it)", about: "Restart a container the moment its process dies"},
	"core status":  {class: pRead, only: none, about: "The core's containers and their state"},

	"start":   {class: pChange, ws: "need", raise: map[string]localui.Class{"make_secrets": pDanger}},
	"stop":    {class: pChange, ws: "need", raise: map[string]localui.Class{"all": pDanger}},
	"down":    {class: pDanger, ws: "need"},
	"restart": {class: pChange, ws: "need"},
	"update":  {class: pChange, ws: "need", hide: []string{"choose"}},
	"check":   {class: pRead, ws: "may"},
	"add":     {class: pChange, ws: "need", hide: []string{"interactive"}},
	"remove":  {class: pDanger, ws: "need", hide: []string{"yes"}, confirm: "@service", yes: "--yes"},
	"disable": {class: pChange, ws: "need"},
	"enable":  {class: pChange, ws: "need"},
	"edit":    {class: pChange, ws: "need"},
	"labels":  {class: pRead, ws: "may"},
	"dev":     {class: pTerminal, ws: "need", reason: "starts a project and follows its logs: use Start, then Logs"},
	"logs":    {class: pRead, ws: "need", hide: []string{"follow"}},
	"shell":   {class: pTerminal, ws: "need", reason: "open it from the service's Console instead (its ⋯ menu)"},
	"run":     {class: pChange, ws: "need"},
	"reload":  {class: pChange, ws: "need"},
	"routes":  {class: pRead, ws: "need"},

	"network show":   {class: pRead, ws: "need", about: "This workspace's networks and who is on them"},
	"network harden": {class: pDanger, ws: "need", about: "Make the workspace network internal: no direct way out"},

	"drift":    {class: pRead, ws: "need"},
	"lock":     {class: pChange, ws: "need"},
	"log":      {class: pRead, ws: "need"},
	"rollback": {class: pDanger, ws: "need"},
	"fsck":     {class: pRead, ws: "need"},
	"scan":     {class: pRead, ws: "need"},
	"egress":   {class: pRead, ws: "may", raise: map[string]localui.Class{"apply": pChange}},

	"policy check": {class: pRead, ws: "may", about: "Check compose files against the policy gate"},

	"sync": {class: pChange, ws: "need", hide: []string{"scheduled"}, raise: map[string]localui.Class{"force": pDanger}},

	"autosync on":     {class: pChange, ws: "need", about: "Sync this workspace from git on a timer"},
	"autosync off":    {class: pChange, ws: "need", only: none, about: "Stop syncing this workspace on a timer"},
	"autosync status": {class: pRead, ws: "need", only: none, about: "Whether this workspace syncs on a timer, and how often"},

	"doctor":   {class: pRead},
	"exposure": {class: pRead},

	"auth set":    {class: pChange, need: []string{"user"}, stdin: "twice", secret: "Password", about: "Require this login (and only this one) for the private tier"},
	"auth add":    {class: pChange, need: []string{"user"}, stdin: "twice", secret: "Password", about: "Add a login for the private tier"},
	"auth remove": {class: pDanger, need: []string{"user"}, confirm: "@user", about: "Remove a login (the last one turns the login off)"},
	"auth list":   {class: pRead, only: none, about: "The private tier's logins"},
	"auth off":    {class: pDanger, only: none, about: "Turn the private tier's login off"},
	"auth status": {class: pRead, only: none, about: "Whether the private tier asks for a login"},

	"links": {class: pRead},

	"preview start": {class: pChange, ws: "need", need: []string{"branch"}, about: "Run a branch as its own throw-away workspace"},
	"preview list":  {class: pRead, ws: "need", only: none, about: "The previews of this workspace"},
	"preview rm":    {class: pDanger, ws: "need", need: []string{"branch"}, confirm: "@branch", about: "Stop a preview and remove its folder"},

	"vpn list":     {class: pRead, only: []string{"json"}, about: "The VPN tunnels on this machine, and which are trusted"},
	"vpn devices":  {class: pRead, only: none, about: "The devices seen through the trusted VPNs"},
	"vpn trust":    {class: pDanger, only: []string{"name"}, need: []string{"name"}, confirm: "@name", help: vpnIface, about: "Let a VPN's devices reach the private tier"},
	"vpn untrust":  {class: pChange, only: []string{"name"}, need: []string{"name"}, help: vpnIface, about: "Stop trusting a VPN"},
	"vpn allow":    {class: pSudo, only: []string{"name"}, need: []string{"name"}, help: vpnDevice, reason: "it updates the host firewall", about: "Let only listed VPN devices reach the private tier: add one"},
	"vpn disallow": {class: pSudo, only: []string{"name"}, need: []string{"name"}, help: vpnDevice, reason: "it updates the host firewall", about: "Take a device off the VPN's allow list"},

	"firewall show":   {class: pRead, only: none, about: "The host firewall rules om would load"},
	"firewall status": {class: pRead, only: none, about: "Whether om's host firewall is loaded and current"},
	"firewall log":    {class: pRead, only: []string{"since"}, about: "Who was refused, who connected"},
	"firewall apply":  {class: pSudo, only: none, reason: "it loads the host firewall", about: "Load the host firewall: only om's front door reachable"},
	"firewall remove": {class: pSudo, only: none, reason: "it unloads the host firewall", about: "Unload om's host firewall"},

	"backup now":      {class: pChange, ws: "may", only: []string{"arg", "live", "all", "keep"}, help: map[string]string{"arg": "Only this service"}, about: "Back up a workspace's data now (or every workspace's)"},
	"backup list":     {class: pRead, ws: "need", only: []string{"json"}, about: "A workspace's backups, newest first"},
	"backup verify":   {class: pRead, ws: "need", only: []string{"arg"}, need: []string{"arg"}, help: map[string]string{"arg": "The backup: its name (from backup list) or its folder"}, about: "Check a backup's files against its manifest"},
	"backup schedule": {class: pChange, only: []string{"arg", "live", "at", "day", "month", "every"}, need: []string{"arg"}, help: map[string]string{"arg": "daily, weekly, monthly, yearly, off or status"}, about: "Back up every workspace on a timer"},
	"schedule on":     {class: pChange, ws: "need", only: []string{"script", "when", "at", "day", "month", "every", "terminal"}, need: []string{"script", "when", "at"}, about: "Run a workspace script on a timer"},
	"schedule off":    {class: pChange, ws: "need", only: []string{"script"}, need: []string{"script"}, about: "Stop running a script on a timer"},
	"schedule list":   {class: pRead, only: none, about: "The scripts that run on a timer"},
	"schedule run":    {class: pNever, reason: "the scheduler starts it", about: "What the timer runs for a scheduled script"},
	"restore":         {class: pDanger, ws: "need", hide: []string{"yes"}, yes: "--yes"},
	"rename":          {class: pDanger, ws: "need", hide: []string{"yes"}, yes: "--yes"},
	"deinit":          {class: pDanger, ws: "need", hide: []string{"yes"}, yes: "--yes"},

	"boot enable":  {class: pSudo, reason: "it may run loginctl enable-linger with sudo", about: "Start the containers when this machine boots"},
	"boot disable": {class: pSudo, hide: []string{"at"}, reason: "it may need sudo", about: "Stop starting the containers at boot"},
	"boot status":  {class: pRead, only: none, about: "Whether the containers start at boot"},

	"ui": {class: pNever, reason: "this is the panel"},

	"public enable":  {class: pDanger, confirm: "on", about: "Serve services' om.domain names on the internet (and rewrite their sites)"},
	"public disable": {class: pChange, about: "Take every om.domain name off the internet"},
	"public status":  {class: pRead, about: "Whether public domains are on, and which names are served"},

	"secrets init":    {class: pChange, ws: "need", only: none, about: "Create this workspace's secrets key"},
	"secrets set":     {class: pChange, ws: "need", only: []string{"file", "generate"}, need: []string{"file"}, stdin: "raw", secret: "Value", help: map[string]string{"file": "<project>/<name>: the service folder and the secret's name"}, about: "Store a secret a service reads from /run/secrets"},
	"secrets show":    {class: pTerminal, ws: "need", only: []string{"file"}, reason: "it prints a secret", about: "Print a stored secret"},
	"secrets list":    {class: pRead, ws: "need", only: none, about: "The secrets stored for this workspace (names only)"},
	"secrets rekey":   {class: pDanger, ws: "need", only: none, about: "Encrypt every secret again for the current keys"},
	"secrets decrypt": {class: pTerminal, ws: "need", only: []string{"file", "allow_unauthenticated"}, reason: "it prints a secret", about: "Print an old om-v2 secret file"},
	"secrets migrate": {class: pChange, ws: "need", only: []string{"file", "destination", "allow_unauthenticated"}, need: []string{"file", "destination"}, stdin: "line", secret: "Passphrase of the old file", about: "Move an old om-v2 secret file into age secrets"},

	"docs":    {class: pRead},
	"catalog": {class: pRead},
	"prune":   {class: pRead, raise: map[string]localui.Class{"yes": pDanger}},

	"config show":  {class: pRead, only: []string{"reveal", "json"}, about: "Every setting in om.env"},
	"config get":   {class: pRead, only: []string{"arg", "reveal"}, need: []string{"arg"}, help: map[string]string{"arg": "The setting, such as OM_POLICY"}, about: "One setting's value"},
	"config set":   {class: pChange, only: []string{"arg"}, need: []string{"arg"}, help: map[string]string{"arg": "KEY=value"}, about: "Change a setting (checked before it is saved)"},
	"config unset": {class: pChange, only: []string{"arg"}, need: []string{"arg"}, help: map[string]string{"arg": "The setting, such as OM_POLICY"}, about: "Put a setting back to its default"},

	"notify test": {class: pChange, about: "Send a test notification on every channel"},

	"completion": {class: pNever, reason: "it prints a script for your shell's setup"},
	"setup":      {class: pTerminal, reason: "it asks questions and some steps need sudo"},
	"upgrade":    {class: pDanger},
	"uninstall":  {class: pNever, reason: "it removes om, and this panel with it"},
	"version":    {class: pRead},
}

// actionArg is a command's action argument (its first positional, named action), if it has one.
func actionArg(c *Command) (Arg, bool) {
	for _, g := range c.Args {
		if g.Dest == "action" && !g.isOption() {
			return g, true
		}
	}
	return Arg{}, false
}

// panelKeys are the rule keys a command needs: one per action, or the command alone.
func panelKeys(c *Command) []string {
	acts := panelActions[c.Name]
	if g, ok := actionArg(c); ok && acts == nil {
		acts = g.Choices
	}
	if len(acts) == 0 {
		return []string{c.Name}
	}
	keys := make([]string, len(acts))
	for i, a := range acts {
		keys[i] = c.Name + " " + a
	}
	return keys
}

// panelParam is how the panel's form offers one argument.
func panelParam(g Arg, rule panelRule) localui.Param {
	p := localui.Param{Name: g.Dest, Help: g.Help, Choices: g.Choices, Raise: rule.raise[g.Dest]}
	if h, ok := rule.help[g.Dest]; ok {
		p.Help = h
	}
	if g.isOption() {
		p.Flag = g.Flags[len(g.Flags)-1]
		switch {
		case g.Action == "store_true":
			p.Kind = "bool"
		case g.Action == "append":
			p.Kind = "list"
		case g.Type == "int":
			p.Kind = "int"
		default:
			p.Kind = "text"
		}
	} else {
		switch {
		case g.Nargs == "*" || g.Nargs == "...":
			p.Kind = "list"
		case g.Type == "int":
			p.Kind = "int"
		default:
			p.Kind = "text"
		}
		p.Required = g.Nargs == ""
	}
	if contains(rule.need, g.Dest) {
		p.Required = true
	}
	switch d := g.Default.(type) {
	case nil, bool:
	case int:
		if d != 0 {
			p.Default = fmt.Sprint(d)
		}
	default:
		p.Default = fmt.Sprint(d)
	}
	return p
}

// PanelOps is every command the panel knows, in the order `om --help` lists them, each with its class and the
// arguments its form offers.
func PanelOps(commands []*Command, groups []HelpGroup) []localui.Op {
	byName := map[string]*Command{}
	for _, c := range commands {
		byName[c.Name] = c
	}
	var order []*Command
	group := map[string]string{}
	for _, g := range groups {
		for _, n := range g.Names {
			if c, ok := byName[n]; ok && group[n] == "" {
				group[n] = g.Title
				order = append(order, c)
			}
		}
	}
	for _, c := range commands {
		if group[c.Name] == "" {
			group[c.Name] = "Other"
			order = append(order, c)
		}
	}
	var ops []localui.Op
	for _, c := range order {
		for _, key := range panelKeys(c) {
			rule, ok := panelRules[key]
			if !ok {
				continue // TestPanelCoversEveryCommand names it
			}
			help := c.Help
			if rule.about != "" {
				help = rule.about
			}
			op := localui.Op{Key: key, Words: strings.Fields(key), Group: group[c.Name], Help: help, Class: rule.class,
				Workspace: rule.ws, Confirm: rule.confirm, Yes: rule.yes, Stdin: rule.stdin, Reason: rule.reason, Params: []localui.Param{}}
			for _, g := range c.Args {
				if g.Dest == "action" && !g.isOption() && len(op.Words) > 1 {
					continue
				}
				if g.Action == "help" || contains(rule.hide, g.Dest) || (rule.only != nil && !contains(rule.only, g.Dest)) {
					continue
				}
				op.Params = append(op.Params, panelParam(g, rule))
			}
			if rule.stdin != "" {
				op.Params = append(op.Params, localui.Param{Name: localui.SecretParam, Kind: "secret", Required: true, Help: rule.secret})
			}
			ops = append(ops, op)
		}
	}
	return ops
}
