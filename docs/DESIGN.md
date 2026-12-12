# om — Design

> **git made code trustworthy, portable and easy to reason about. om does the same for the services
> that code runs — on your own computer, for you and the few people you choose.**

Why om is built the way it is, what it promises, and how each promise is checked. Read it with
`om docs design`. The decisions behind it are recorded in `docs/adr/` (0002: outbound access;
0003: the VPN as the network boundary; 0004: one origin per service).

---

## The problem

Self-hosting is easy to start and hard to trust. A few containers and a reverse proxy run in an
afternoon. Then the questions begin. Who can reach this, and from where? What exactly is running,
and who changed it? What happens when an image is re-pushed, an update breaks, a container is
compromised, or the machine dies?

Most setups answer with an open port and a login page, or by trusting the whole home network. om
answers with **keys** (only devices you approved reach it), **history** (every deploy is a signed,
numbered generation) and **proof** (`om doctor` probes every promise live).

## Role models

| Role model | What om takes from it |
| :-- | :-- |
| **git** | What should run lives in a repository: pinned by hash, history kept, commits signed; status and log answer every question. |
| **NixOS** | Deploys are numbered generations; rolling back means returning to the previous one. |
| **Sandstorm** | Every app is sandboxed by default and has no internet unless granted. |
| **WireGuard / Tailscale** | A network where every device is bound to a key you approve — used as it is, not rebuilt. |
| **Unix** | Small tools, plain text files, composing proven parts. |

Two lessons from where they struggled: Sandstorm required apps to be repackaged — **om runs ordinary
compose files** unchanged. And building your own network identity (om tried: a WireGuard door, a
passkey gate, its own certificate authority) made every new device a chore — **om uses the VPN you
already have** (ADR 0003).

---

## Six ideas, each with its check

A goal is finished only when `om doctor` proves it with a live probe. Anything that cannot be probed
is not a goal, it is a hope.

### 1. Every deploy is a generation

A workspace is a git repository. A commit plus `.om/lock.json` (image index digests) fully describes
what runs; a re-pushed tag changes nothing. Every `om start`, `sync`, `update` and `rollback` is a
numbered generation — commit, lock, signer, time, result — hash-chained, because git does not record
what was deployed when. A clean commit must be signed by a key in `.om/allowed_signers`, checked
against om's copy from the last deploy, so a commit cannot trust itself. Uncommitted work still runs,
as a dirty, unsigned dev generation. Updates arrive as commits (`om update`); nothing updates itself
unless a service opts in with `om.update=auto`: then the scheduled sync commits the new digest,
health-checks it and reverts the commit if it fails. `om.update=hold` pins a service where it is.

**Checked by:** *Generations*, *Running = lock*; `om fsck`.

### 2. The host is a cache

Everything on the host is derived from three things: the **workspace repositories**, the **host
key** (`<state>/data/age.key`, decrypts the age secrets kept in the repositories), and the **service
data**. Routes, certificates, networks and containers are generated and disposable. Recovery is a
new machine, the clones, the key, the data, and `om start`. Secrets reach a service only in memory,
read-only at `/run/secrets/`, never as environment variables.

**Checked by:** the policy gate refuses plaintext secret files; *State* (no machine state in the
program folder).

### 3. Your VPN is the door

Nothing om serves is on the internet. The private tier answers on loopback and on the VPN addresses
you trust (`om vpn trust <iface>`): om finds every VPN by itself, with no product names, but trusts
none without your yes — a tunnel may also be a commercial or company VPN, which would let its
provider or your coworkers in. The VPN does what it is good at: keys,
NAT traversal, device approval. With Tailscale's Tailnet Lock a device joins only when one of *your*
devices signs it. A new phone needs the VPN app and nothing more.

Every web service gets its own port — its own browser origin — so a compromised service's scripts
can never read another service or the dashboard through your browser (ADR 0004). The LAN reaches
only services marked `dashboard.scope=public`, on their public ports (21000+n). Someone elsewhere
sees exactly those when your VPN shares the machine with them on the public ports only.

**Checked by:** *Private tier*, *DNS rebinding*, *LAN tier*, *VPN*, *Firewall*.

### 4. Signatures change what runs

A signed commit changes what runs; nothing else can. The edge, the router and the dashboard read and
answer — none can start, stop or change a container. Caddy's admin API listens only on loopback
inside its container; the dashboard sees the engine only through `om_sockguard`'s read-only filter.

**Checked by:** *Admin surface*, *Engine filter*, *Router token*.

### 5. Every app is sandboxed

Each workspace runs on its own internal network: no host, no edge, no other workspace, no internet —
unless its labels list the exact hosts it needs (`om.egress`), reached through `om_egress` with the
service's own credential. A policy gate at every deploy refuses `privileged`, published ports and `om_*` names, which break
om's own boundary, asks once before host namespaces, the engine socket, sensitive mounts, extra
capabilities, devices, unconfined settings, open internet for a service with secrets or data, `NET_RAW` and
another stack's network (the yes is written to the file as `om.policy.allow`, a visible label, with a fingerprint of
what was approved, and recorded in the generation log). The engine socket and om's own folders are a law (`om-state`),
and an imported file cannot allow itself an exception.
Open internet only for services that neither write nor receive secrets.

**Checked by:** *Egress* (DNS, direct and host addresses blocked from inside; the proxy demands a
credential), *Published ports*, *Edge isolation*.

### 6. Development is no slower than plain compose

Security that slows the edit loop gets switched off, so: nothing network-related is hand-written
(routes, hostnames, networks, egress rules are generated from at most two labels); a new device
needs only the VPN app; every refusal names its fix (`om egress log` prints the exact label line);
`om init` / `om add` scaffold a working service in minutes; uncommitted work runs unsigned.
Services compose across workspaces (`om.link`, consented by both sides); a service may carry its own
proxy rules (`om.caddy`, from an allow-list); any branch runs beside the original as a throw-away
workspace (`om preview`); every status answer is also JSON (`--json`) for scripts and editors; and a
clone on another machine runs with `om start` (`om secrets rekey` for its secrets).

**Checked by:** the test suite (every refusal carries a fix); a new project runs from `om init`
with zero hand-written network configuration.

---

## Parts: orchestrate, don't reinvent

om's own code is the glue, never the lock. The parts that keep attackers out are proven projects,
pinned by digest and hardened (read-only, all capabilities dropped).

| Part | Job | Filled by |
| :-- | :-- | :-- |
| **VPN** | which devices reach the machine | the one you use (Tailscale with Tailnet Lock by default) |
| **Edge** `om_caddy` | tiers, routing, header hygiene (HTTP) | Caddy |
| **Router** `om_router` | admit only requests carrying the edge's token | Caddy |
| **Stream Edge** `om_stream_edge` | host stream port forwarding over unix sockets (raw TCP) | HAProxy |
| **Stream Router** `om_stream_router` | route stream sockets to container TCP ports without network listeners | HAProxy |
| **Egress proxy** `om_egress` | let each service reach only its listed hosts | Squid |
| **Engine filter** `om_sockguard` | read-only engine API for the dashboard | Caddy on a unix socket |
| **Engine** | run containers, rootless | Podman |
| **Signatures, secrets** | trust commits, encrypt secrets | git + SSH keys, age |

om itself verifies signatures, renders labels into each part's configuration, records generations
and proves the result. It writes no cryptography, no VPN, no login system, no certificate authority
for devices. The edge and the router stay two containers: the edge never joins a workspace network,
so a service cannot use it to reach another workspace by sending a different `Host` header.

```
            your devices (VPN)                      guests on your Wi-Fi
                    │                                        │
  ┌─ 1. SILENCE ────┴────────────────────────────────────────┴───────────┐
  │  Firewall: only om's web ports. Nothing listens on the internet.     │
  └─────────────────┬────────────────────────────────────────┬───────────┘
  ┌─ 2. TIERS ──────┴────────────────────────────────────────┴───────────┐
  │  Loopback and VPN addresses → private tier (every route).            │
  │  LAN address → public tier: public routes only, whatever Host sent.  │
  └─────────────────┬────────────────────────────────────────────────────┘
  ┌─ 3. ROUTER ─────┴─── forwards only requests carrying the edge token ─┐
  └─────────────────┬────────────────────────────────────────────────────┘
  ┌─ 4. SANDBOX ────┴─── internal network; outbound only to listed hosts ┐
  └──────────────────────────────────────────────────────────────────────┘
```

## Why Podman, and not Docker

om runs on Podman only. This is about what om can prove, not a verdict on Docker.

**What om needs from an engine.** Containers that belong to your user, not to a root daemon: the core's containers drop
every capability and rely on container-root being *you*, so they can write your state folders and nothing else. The engine
socket the dashboard reads through `om_sockguard` should be yours too (`/run/user/<uid>/podman/podman.sock`), not a
root-equivalent one. And no daemon of its own, which suits a program that runs and exits. Rootless Podman gives all three
by default.

**What Docker did not give us.** Both ways we tested on Linux failed:

- *Rootful Docker* (the default install) runs the core's containers as real root with every capability dropped, so they
  cannot write the user-owned state folders: the edge crash-looped and every request hung. om now refuses any rootful
  engine. Making it work means running the core as your uid, a design change of its own.
- *Rootless Docker* (29.4.2 with slirp4netns and rootlesskit's port driver, in CI): publishing the same port on `127.0.0.1`
  and on the LAN address failed with "port is already allocated", and the tiers need exactly that. We did not get further.

Faced with an engine om could not verify, we removed it (2026-11-24) instead of shipping a path nobody had tested.
Docker support could return with a design for both problems; none is planned.

**Do I need Docker installed?** No. om needs Podman and a compose provider. The standalone `docker-compose` binary (v2) is the
provider: it only talks to Podman's socket. `podman-compose` is not enough, because it cannot print the resolved
configuration as JSON, which om's checks and routes are read from. Some Docker names remain because they are not
the engine: `docker.io` is a registry, compose sets `com.docker.compose.*` labels, `docker-compose.yml` is a file name, and
the policy gate still asks before a mount of `/var/lib/docker` or `~/.docker`, or of any engine socket, and starts nothing without a yes.

**macOS and Windows** use Podman machine or Podman Desktop (designed for, not yet verified live).

---

## Fixed laws

No setting overrides these.

- **Fail closed:** unknown, unlabelled, unsigned or unverifiable means private, refused or denied —
  including a mistyped `OM_POLICY` / `OM_SIGNED`.
- **No open internet for anything with something to lose.**
- **Containers stay in their workspace** unless `om.egress` lists a host.
- **Admin is local:** the console; the engine socket is never reachable through the edge.
- **No secrets in configuration.**
- **om never runs as root;** containers run rootless under your user.
- **om builds no VPN, login system or device CA.**

## Principles

- **Generic.** om knows protocols, never products: behaviour comes from labels, never from special
  cases in om's code.
- **No daemon on the host.** om runs when invoked; long-lived parts are hardened containers.
- **Plain files.** Everything can be read, diffed and backed up with ordinary tools.
- **Go standard library only,** one static binary, no dependencies to install.
- **The same on Linux, macOS and Windows.**
- **Runs on your daily computer;** no dedicated server required.

## The formula

**om(declaration) = Gate → Derive → Deliver → Verify.** Everything om does is one of these on what the user declared
(compose files and labels), or is om's own lifecycle and settings (`setup`, `upgrade`, `uninstall`, `config`), or an
interface that shows or reads (`docs`, `version`, `completion`, `ui`). `internal/cli/stages.go` tags
every command with its stage and a test fails for one that has none; decision: `docs/adr/0010-the-formula.md`.
What it promises, and how that is checked by breaking the engine at every call a command makes: `docs/adr/0011-the-proof.md`.

- **Declare.** The compose file and its labels are the only source of facts about an app. om holds no knowledge of any
  product (a test fails if its code names one outside an example or the catalog).
- **Gate.** A few laws about om's own boundary are refused, whatever the file says. Everything else dangerous is
  consent: asked once, written into the file, tied to what was seen, logged.
- **Derive.** What the declaration implies but does not spell out (pins, networks, routes, secret values) is worked out
  by om, by one ladder: stored, else built from other values, else generated. Nobody types what a machine can make.
- **Deliver.** Each resource reaches the app in a generic form (a file, a network, a route) that the app can use, and
  the same declaration reaches the host when asked: at boot, on a timer, in the firewall.
- **Verify.** After delivery om reads the engine's own facts (state, exit code, health, listening ports) and explains a
  failure from that evidence.

**The boundary that does not date:** om owns the envelope (isolation, routing, delivery, evidence) and never the app's
inner state (the data inside a database, an app's own password rules, how it reads a setting). Whatever needs that
knowledge is not om's job: om reports the evidence and stops. This holds until the idea of what om handles changes.

## What om is not

Not Kubernetes (one machine, no cluster). Not a hosting platform (no tenants, no anonymous public
websites). Not a VPN, identity provider or certificate authority — it uses yours. Not a replacement
for the container engine or Caddy — it orchestrates them.

## Scope: what gets in

om does not compete on breadth. Portainer, Coolify and the like will always have more screens; om's claim is
narrower and does not date: **a self-hosted setup that is secure by construction and proven so, on one binary
with no daemon.** A change belongs in om only if it passes three tests:

1. **It is a consequence of a fixed law or principle above**, not a new capability bolted on. A feature that
   needs a special case for one product is refused; one that a label can express is welcome.
2. **It has a CLI form first.** The control panel, the catalog and `om ui --ssh` are conveniences over commands
   that already exist (every panel action runs an om command line); none of them may do what the terminal cannot.
3. **It is checked.** A promise without a probe in `om doctor`, a test or an attack case is a hope, not a
   feature.

What has been proven on real machines is stated in `docs/REMAINING.md`; what has not (macOS and Windows hosts,
`om ui --ssh` over a real SSH server, two-machine sync) stays listed there until someone has run it.

---

## Threat model

What om protects, from whom, and where it stops. `om exposure` prints the current answer for your machine;
`om doctor` probes it; `internal/attacks` attacks it.

**Assets.** The services and their data; the host (files, the engine socket, your SSH keys); the edge token and the
age host key; what runs (the commit, the compose files, the image digests).

**Who is trusted.** You, and every account that can act as your user (om is rootless: whoever is your uid owns
everything, including the generation log). Accounts you list in `OM_TRUSTED_USERS`. Devices you put on the VPN
allow-list. Nobody else.

| Actor | What they can do | What stops them | Where it stops |
| :-- | :-- | :-- | :-- |
| Internet | Nothing: no port faces it | the host firewall, nothing published but the edge | a hole in the engine or the kernel |
| Someone on the LAN | The public tier of services you made public | private routes do not exist there; per-service `om.net.*` | a public service's own bugs |
| A device on the VPN | The private tier, if it is on the allow-list (or, with no allow-list, any device on a trusted VPN) | `om vpn allow`, `om.net.allow`, a login (`om auth`), a per-service `basic_auth` | whoever can add devices to your VPN |
| Another account on this machine | Everything on loopback | a login on the private tier (not on a service labelled `om.auth=off`, which relies on its own); `om doctor` fails without one | an account in `OM_TRUSTED_USERS`, or root |
| The author of a compose file or `om.caddy` you pulled | Whatever labels and files can express | the policy gate (laws cannot be waived; dangerous rules need a yes), the snippet allow-list, strict label validators, no `om_*` names, reserved paths | a waiver you wrote (`om.policy.allow`), which `om policy check` keeps listing |
| A container you run | Its own network and its listed outbound hosts | internal networks, source-IP egress ACLs, no capabilities, read-only core | open egress modes (`internet`, `learn`, `audit`) allow any public host; use them only where nothing sensitive is mounted |
| Whoever controls the git remote | Push commits | signed deploys (`OM_SIGNED=auto` enforces when you sign), the first-deploy signer check, image digests | a key you trusted |
| Someone who edits om's state files as your user | Rewrite local state | the hash-chained, signed generation log makes it visible | they are your uid: they can also remove the log |

**Out of scope, by design.** Root on the host; a compromised VPN account; your own mistakes in a waiver; denial of
service by a trusted device. Each is named in *Honest limits* below.

**What changed the model.** An attack suite found holes that review had not (trailing-newline validators, a snippet
hiding a placeholder in a multi-line string, mounts through named volumes and `configs:`, a stream port published
without its address rule); they are closed and each has a regression test. The perimeter test keeps the generators
(routes, ports, firewall, `om exposure`) from drifting apart.

## Risks and answers

| Risk | Answer |
| :-- | :-- |
| Remote attacker | Nothing listens on the internet. |
| Someone on the LAN | Public tier only; private routes do not exist there. |
| A device slipped into your VPN | Your VPN's device approval (with Tailscale: Tailnet Lock) or keys only you hold; `om doctor` reminds you. |
| Another person with a login on this machine | `om doctor` *Login* fails (unless the accounts are yours: `OM_TRUSTED_USERS`); `om auth add` puts a password on the private tier. |
| Hijacked image or re-pushed tag | Digests in the lock; updates arrive as commits you sign. |
| Bad update | Health check and rollback to the previous generation. |
| Hostile container | No host, no socket, internal network, listed egress only. |

## Honest limits

- **Your uid is the boundary.** Anything running as you can read and rewrite om's state. The signed generation log
  head (when git signs with an SSH key available without a prompt) makes a rewrite visible; it cannot stop one.
- **Root on the host wins.** om makes a change visible (signed commits, the generation log) and
  recovery routine, because the host is a cache.
- **The VPN account is the lock.** Whoever can add a device to your VPN reaches the private tier.
- **Plain HTTP on other devices.** The VPN encrypts the traffic, but browsers keep HTTPS-only
  features (app install, offline mode, camera and clipboard) off; trusted certificates per service
  would need a domain or a CA installed on every device.
- **Data is not code.** The host is truly disposable only when its data is backed up.
- **Proven parts still have bugs.** Layering means one bug alone opens nothing; pinned digests with
  reviewed updates keep them current. A pin never gets a security fix until it moves: `om status` and
  the dashboard say when a newer digest exists, `om scan` (with trivy or grype) says which pins have
  findings, and `om.update=auto` moves the ones you trust it with.
- **Notifications are best effort.** Desktop toasts need a graphical session; a webhook leaves the
  machine, so it is never switched on for you. Nothing depends on being notified.

## Horizons

- **Data snapshots:** `om data snapshot | restore`, encrypted, to an off-host remote.
- **Publishing one service to the internet** through a relay that terminates TLS on this machine
  (e.g. Tailscale Funnel), opt-in per service, never touching the private path.

## How we will know it worked

From the internet nothing answers; from the LAN only the public services. A new device needs the VPN
app and nothing else; a new service needs no hand-written network configuration. `om status`,
`om log` and `om egress log` each answer their question in one command. A lost host costs an
afternoon and leaks nothing. `om doctor` proves every promise, every time.
