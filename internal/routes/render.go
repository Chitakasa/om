package routes

import (
	"strconv"
	"strings"

	"github.com/Chitakasa/om/internal/state"
)

// authOffMark is the line in a route file that says the service skips om's login.
const authOffMark = "# om.auth=off: no om login, the service has its own"

// AuthOff reports whether a rendered route skips om's login.
func AuthOff(route string) bool { return strings.Contains(route, authOffMark) }

func serviceBody(upstream, sname string, o Options, dashboard string) string {
	body := "    import to_workspace " + upstream + "\n"
	if len(o.DashboardPaths) > 0 {
		var handles strings.Builder
		for _, p := range o.DashboardPaths {
			login := ""
			if o.AuthOff && dashboard == "to_dashboard" { // om.auth=off is about the service, not the dashboard
				login = "        import private_auth\n"
			}
			handles.WriteString("    handle " + p + " {\n" + login + "        import " + dashboard + "\n    }\n")
		}
		body = handles.String() + "    handle {\n        import to_workspace " + upstream + "\n    }\n"
	}
	if o.KeepPrefix {
		body = "    redir / /" + sname + "/\n" + body
	}
	if o.Snippet != "" { // the service's om.caddy runs first, in order, then om's own handling
		body = "    route {\n" + indent(o.Snippet) + indent(body) + "    }\n"
	}
	return body
}

func indent(text string) string {
	var b strings.Builder
	for _, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		if line != "" {
			b.WriteString("    " + line + "\n")
		} else {
			b.WriteString("\n")
		}
	}
	return b.String()
}

// RenderVhost renders the service's *.localhost vhost, plus — with a slot (>= 0) — its own ports: 20000+slot on
// loopback and the VPN, and if public 21000+slot on the LAN and the VPN. One origin per service, so one
// service's scripts can never read another's pages; a foreign Host is aborted (DNS rebinding). Pass slot < 0 for
// no own ports.
func RenderVhost(ws, sname string, port int, o Options, slot int, public bool) string {
	upstream := ws + "_" + sname + ":" + strconv.Itoa(port)
	body := serviceBody(upstream, sname, o, "to_dashboard")
	if o.Log == "off" { // om.log=off: the edge keeps no trace of this service's requests
		body = "    log_skip\n" + body
	}
	custom := ""
	if o.Snippet != "" {
		custom = "\n# custom: " + SnippetFile + " of this service is included below"
	}
	login := "    import private_auth\n"
	if o.AuthOff {
		login = ""
		custom += "\n" + authOffMark
	}
	out := "# ==============================================================================\n" +
		"# Service: " + sname + " (" + ws + ")" + custom + "\n" +
		"# ==============================================================================\n" +
		"http://" + ws + "." + sname + ".localhost {\n" +
		"    import security_headers\n" +
		login +
		body + "}\n"
	if slot < 0 {
		return out
	}
	out += "\nhttp://:" + strconv.Itoa(state.PrivatePortBase+slot) + " {\n" +
		"    import security_headers\n" +
		login +
		"    @foreign not host {$PRIVATE_NAMES}\n" +
		"    handle @foreign {\n        abort\n    }\n" +
		"    handle {\n" + indent(body) + "    }\n}\n"
	if public {
		pbody := serviceBody(upstream, sname, o, "to_dashboard_public")
		if o.Log == "off" {
			pbody = "    log_skip\n" + pbody
		}
		out += "\nhttp://:" + strconv.Itoa(state.PublicPortBase+slot) + " {\n" +
			"    import security_headers\n" +
			"    @foreign not host {$PUBLIC_NAMES}\n" +
			"    handle @foreign {\n        abort\n    }\n" +
			"    handle {\n" + indent(pbody) + "    }\n}\n"
	}
	return out
}

// QualifiedAlias is the redirect path that is always free: /<workspace>.<service> cannot be taken by another workspace.
func QualifiedAlias(ws, sname string) string { return "/" + ws + "." + sname }

// RenderQualifiedAlias renders only the /<workspace>.<service> redirect: what a service gets when another workspace's
// service of the same name already holds /<svc> (and its om.route.aliases are not made).
func RenderQualifiedAlias(ws, sname string, port int, public bool) string {
	title := "# Private Alias: " + sname + " (" + ws + ")"
	if public {
		title = "# Public Alias: " + sname + " (" + ws + ")"
	}
	p, q := strconv.Itoa(port), QualifiedAlias(ws, sname)
	return strings.Join([]string{title, "redir " + q + " http://{host}:" + p + "/", "redir " + q + "/* http://{host}:" + p + "/"}, "\n") + "\n"
}

// RenderAlias renders the redirects on the dashboard's address: /<svc> and each om.route.aliases path go to the
// service's own port, on the same host the visitor used.
func RenderAlias(ws, sname string, port int, public bool, o Options) string {
	title := "# Private Alias: " + sname + " (" + ws + ")"
	if public {
		title = "# Public Alias: " + sname + " (" + ws + ")"
	}
	root := "/"
	if o.KeepPrefix {
		root = "/" + sname + "/"
	}
	p := strconv.Itoa(port)
	lines := []string{title, "redir /" + sname + " http://{host}:" + p + root, "redir /" + sname + "/* http://{host}:" + p + root}
	for _, a := range o.Aliases {
		lines = append(lines, "redir "+a+" http://{host}:"+p+"{uri}", "redir "+a+"/* http://{host}:"+p+"{uri}")
	}
	return strings.Join(lines, "\n") + "\n"
}
