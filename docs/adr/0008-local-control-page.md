# ADR 0008 — `om ui`: a control page for the user at this machine, started on demand

- **Status:** proposed (read-only first version built)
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
- It is **read-only in this version**: the page asks for a named view, and each view is a fixed om command
  (`list`, `core status`, `public status`, `exposure`, `ports`, `firewall status`, `doctor --json`, `version`) run
  in-process. There is no way to name another command. Actions (start, stop, settings) come later, one at a time,
  each as the same function the CLI calls, behind the same confirmations.
- Every request is checked: peer on loopback, Host is this server (DNS rebinding), a random 256-bit session token in
  the `X-Om-Token` header (a cross-origin page cannot send it without a CORS preflight, which is never granted),
  `Origin` and `Sec-Fetch-Site` same-origin when present, GET only, a CSP that allows only the page's own files.
  The token travels in the URL fragment, so the browser never sends it anywhere and the page removes it from
  the address bar.
- Remote use is not offered: use the VPN or `ssh -L` to the loopback port.

## Consequences

- Another account on the same machine can connect to the loopback port; without the token it gets 401. The token is
  printed in the terminal that started it, like an `ssh-agent` socket path: whoever reads that terminal is the user.
- Open: a second user on a shared machine could be handled with a unix socket instead of TCP, at the price of
  browsers not speaking to it; writes need typed confirmations and streaming output for long jobs.
