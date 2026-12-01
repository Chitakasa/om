# ADR 0007 — Public domains: opt-in HTTPS for a name you own

- **Status:** proposed
- **Date:** 2026-12-01
- **Relates to:** ADR 0003 ("The internet: nothing"), ADR 0004 (one origin per service)

## Context

ADR 0003 left the internet out: the VPN is the boundary and om builds no login system and no device CA. That
stays. What it did not rule out is the other case: a developer with a server and a domain who wants a service
reachable by anyone, over HTTPS, with a certificate every browser already trusts (Let's Encrypt). Without it
om cannot host anything for other people.

## Decision

- A service label `om.domain=app.example.com[,www.example.com]` names the hosts it answers on. No wildcards,
  no IP addresses, no internal or local names (`localhost`, `.local`, `.internal`, `.lan`, `.home.arpa`, ...),
  at most 10 names; an invalid value is a warning and the service gets no domain (fail closed).
- Off by default. Nothing is served for a domain until the host-wide switch `OM_DOMAINS=on` is set by an explicit
  command (`om public enable`), like `om firewall` and `om boot`.
- A domain serves the **public** view only: `X-Access-Scope: public`, the dashboard's public paths, no
  `private_auth` bypass. Traffic still reaches the service only through the router with the edge token
  (ADR 0004 and the security model are unchanged); the edge never joins a workspace network.
- Certificates: Caddy's automatic ACME (HTTP-01; DNS-01 through a module named in `OM_ACME_DNS`, its secret in
  the state folder). No provider is special-cased in om's code.
- Tunnels (CGNAT, home servers): `om.domain.tls=external` serves the name as plain HTTP on the public tier
  (`http://<name>:8080`, reached through the LAN address's port 80) and asks for no certificate, for a tunnel or
  CDN that ends TLS in front of om. om runs and names no tunnel; the client runs on the host, never on a workspace
  network. Any other value of the label serves no domain.

## Consequences

- om gains one new exposure, bounded by an opt-in, a validated name and the existing public-scope rules.
- `om doctor` gets probes: a foreign Host on 443 is aborted, private services do not answer on a domain.
- Open: rootless 80/443 binding, IPv6 `AAAA`, ACME rate limits (use the staging CA until a probe passes).
