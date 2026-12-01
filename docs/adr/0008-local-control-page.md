# ADR 0008 — `om ui`: a control panel for the user at this machine, started on demand

- **Status:** accepted; first version read-only (2026-12-02), controls added the same day
- **Date:** 2026-12-02
- **Relates to:** ADR 0003 (no login system), ADR 0007 (public domains)

## Context

om is a CLI plus a dashboard for guests. People coming from Coolify and similar panels expect a page to look at
their machine. A panel that can change things is an admin plane; the ones that sit on the internet are the usual
way such tools get taken over. om has no daemon and no login system, and must not grow either.

## Decision

- `om ui` starts a small HTTP server **in the foreground**, as the user, on `127.0.0.1` (a random port), opens the
  browser and ends on Ctrl-C or after 30 quiet minutes. No container, no unit, nothing for the core to keep alive.
  It is not the dashboard (`om_dashboard`, which serves guests on the LAN and VPN with a filtered engine socket).
- **Every view and button is an om command line**, run as a child process of the same `om` binary in the
  workspace's folder (so it is exactly what the user would type, output streamed, ended when the page stops
  reading). Reports: `list`, `status`, `routes`, `config show` (JSON), `exposure`, `ports`, `firewall status`,
  `public status`, `doctor --json`, `version`, plus the engine's `stats` for CPU and memory. Actions, from a fixed
  table: `start|stop|restart [service]`, `core restart <container>`, `public enable|disable`,
  `config set|unset`, `logs [-f]`, `backup now`, `backup verify <name>` and `restore <name> --yes` (the
  restore needs the workspace's name typed, checked by the server). Arguments are checked before om sees them (names by pattern, no leading `-`,
  one-line values), one action runs at a time, and the risky ones (`public enable`, `core restart`) need a word typed
  by the user that the **server** compares, not just the page.
- Not offered: anything that needs sudo (`firewall apply`, `boot`), secrets' values (settings marked `***` stay
  hidden), a shell, `remove`, `update`, `rollback` and `sync` (a later version, with the same confirmations).
- Every request is checked: peer on loopback, Host is this server (DNS rebinding), a random 256-bit session token in
  the `X-Om-Token` header (a cross-origin page cannot send it without a CORS preflight, which is never granted),
  `Origin` and `Sec-Fetch-Site` same-origin when present, GET except the one JSON-only action endpoint, a CSP that
  allows only the page's own files.
  The token travels in the URL fragment, so the browser never sends it anywhere and the page removes it from
  the address bar.
- Remote use is not offered: use the VPN or `ssh -L` to the loopback port.

## Consequences

- Another account on the same machine can connect to the loopback port; without the token it gets 401. The token is
  printed in the terminal that started it, like an `ssh-agent` socket path: whoever reads that terminal is the user,
  and can do what the panel offers (no more than that user could do with `om` itself).
- On a VPS: `ssh -L <port>:127.0.0.1:<port> host om ui --no-open --port <port>`; the panel is never on the internet.
- Open: a unix socket instead of TCP for shared machines (browsers cannot speak to one); forms for `om add` and
  `om edit`, and `update`/`rollback`/`sync` with streamed output.
