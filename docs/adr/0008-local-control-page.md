# ADR 0008 — `om ui`: a control panel for the user at this machine, started on demand

- **Status:** accepted; first version read-only (2026-12-02), controls added the same day, every command from the CLI's
  own table (2026-12-02)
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
  reading), plus the engine's `stats` for CPU and memory and its container `events` (start, stop, died…: the page
  refreshes itself; the stream carries no content and does not keep the session alive).
- **What can run is the CLI's own command table** (`internal/cli/commands.go`), so the panel offers every command and
  cannot fall behind: `internal/cli/panel.go` gives each command, or each action of one (`vpn trust`), a class, and
  `TestPanelCoversEveryCommand` fails while one has none. The classes: **read** (a report: runs at once, up to 4
  beside each other), **change** (one at a time), **danger** (runs once the user has typed a word the **server**
  compares: the workspace's name, the service's, `core`, `on`…; then `--yes` is added where the command has it),
  **sudo** (`firewall apply|remove`, `boot enable|disable`, `vpn allow|disallow`: shown to paste in a terminal, never
  run), **terminal** (`shell`, `dev`, `core watch`, `secrets decrypt`: shown, not run), **never** (`ui`,
  `uninstall`, `completion`). A setting can raise a class (`stop --all`, `sync --force`, `prune --yes` are danger).
  The page builds a form for every command from the table (`GET /api/commands`) and posts
  `{op, workspace, args, confirm}` to `POST /api/run`; the server checks each argument against the table (known names
  only, choices, whole numbers, one line, at most 32 values, no positional value starting with `-`, options sent as
  `--flag=value`), builds the argv itself (no shell) and runs it in the workspace's folder. `"dry": true` answers the
  exact command line, its class and the word to type without running anything: the page shows it before every
  command, in the confirmation and with a copy button. `TestPanelCommandLinesParse` fills every argument of every
  command and parses what the server would run with om's own parser.
- Secrets never go on a command line: `auth set|add` (the password, twice), `secrets set` (the value as it is) and
  `secrets migrate` (the old passphrase) get them on stdin, and a dry run never echoes them. A child runs in its own
  session with no controlling terminal and stdin `/dev/null` otherwise, so nothing it starts (sudo included) can prompt
  in the terminal `om ui` runs in. Settings marked `***` stay hidden.
- Every request is checked: peer on loopback, Host is this server (DNS rebinding), a random 256-bit session token in
  the `X-Om-Token` header (a cross-origin page cannot send it without a CORS preflight, which is never granted),
  `Origin` and `Sec-Fetch-Site` same-origin when present, GET except the one JSON-only run endpoint, a CSP that
  allows only the page's own files.
  The token travels in the URL fragment, so the browser never sends it anywhere and the page removes it from
  the address bar.
- Remote use is not offered: use the VPN or `ssh -L` to the loopback port.

## Consequences

- Another account on the same machine can connect to the loopback port; without the token it gets 401. The token is
  printed in the terminal that started it, like an `ssh-agent` socket path: whoever reads that terminal is the user,
  and can do what the panel offers (no more than that user could do with `om` itself).
- On a VPS: `ssh -L <port>:127.0.0.1:<port> host om ui --no-open --port <port>`; the panel is never on the internet.
- A command added to the CLI is in the panel the day it lands, with the class its rule gives it; a generic runner is
  more exposed than a fixed list of buttons, so the table fails closed (no rule, no command) and the argument checks
  and attack tests live in `internal/localui`.
- Open: a unix socket instead of TCP for shared machines (browsers cannot speak to one); a shell in the page (it
  needs a WebSocket, which Go's standard library lacks); the interactive wizards (`om add`, `om edit` alone).
