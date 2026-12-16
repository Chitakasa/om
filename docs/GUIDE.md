# om — Guide

Everything you do with om, task by task. Read it in the terminal with `om docs guide`.

- **New to om?** Read [START.md](START.md) first: ten minutes from install to a running service.
- **Looking something up?** [COMMANDS.md](COMMANDS.md), [SETTINGS.md](SETTINGS.md), [LABELS.md](LABELS.md) and [GLOSSARY.md](GLOSSARY.md).
- **Something broken?** [TROUBLESHOOTING.md](TROUBLESHOOTING.md), then `om doctor` ([DOCTOR.md](DOCTOR.md)).
- **How it is built, and why:** `om docs architecture` and `om docs design`.

---

## 1. om in one page

om works like git, for the containers your code runs.

| git | om | What it is |
| :--- | :--- | :--- |
| `/usr/bin/git` | `~/.local/bin/om` | The program, one file. Reinstall or update it freely. |
| `~/.gitconfig` | `~/.config/om/om.env` | Your machine settings (`auto` / `off` / value). Mode 0600: `OM_NOTIFY_URL` (a webhook or ntfy topic) is a bearer-like secret; `om doctor` warns if the file is readable by others. |
| `.git/` | `.om/` in a workspace | Marks a folder as a workspace; `.om/config.json` is the only required file. |
| — | `~/.local/state/om/` | Generated state: routes, keys, registry, logs. Never edit by hand. |
| `git init` / `status` / `log` | `om init` / `om status` / `om log` | Create a workspace, see what runs, see what was deployed. |
| `git pull` | `om sync` | Pull, apply, health-check, roll back if unhealthy. |
| `git fsck` | `om doctor` | Check the install and every security promise, with a fix for each problem. |

On Windows, settings and state both live in `%LOCALAPPDATA%\om`; `OM_CONFIG_DIR` / `OM_STATE_DIR`
move them on any OS.

A **workspace** is a git repository of compose files. A **service** is one compose project in it:
its container is `<workspace>_<service>`, it sits on the sealed network `<workspace>_net`, and you
open it at `http://<workspace>.<service>.localhost`. om runs as your own user — never with `sudo`;
it asks for sudo itself for the few host steps that need it.

```text
browser ─► om_caddy (edge) ─► om_router (token check) ─► <ws>_net ─► <ws>_<svc>:<port>
                         routes are generated from your compose labels
```

---

## 2. Install

```bash
curl -fsSL https://github.com/Chitakasa/om/releases/latest/download/install.sh | sh     # Linux, macOS
```

```powershell
irm https://github.com/Chitakasa/om/releases/latest/download/install.ps1 | iex           # Windows
```

The installer also sets up Tab completion for bash, zsh and fish (`om completion <shell>` prints the script); it
completes commands, options and your service names by asking the installed om, so an update needs no new script.

On Linux and macOS the installer asks where to put om: only for you (`~/.local/bin`), or for all users
(`/usr/local/bin`, one sudo step); settings, state and containers stay per user either way. Scripts choose with
`| sh -s -- --user` or `--system`. Rerun it to update a system install.
A pre-release is not "latest": take its installer from its own address (`…/releases/download/vX.Y.Z-rc.N/install.sh`).
From a checkout, `./install.sh` (Windows: `install.ps1`) builds with Go instead of downloading.

om is one file that carries the core's compose file and these documents (it writes them to `<state>/program/`).
The installer checks its SHA-256, puts it where you chose (Windows: `~/.local/bin`) and runs `om setup`.

`om setup` is the same on every OS and safe to repeat: it checks Podman and a compose provider (on macOS and Windows
it offers to create and start Podman's VM), offers to allow rootless containers ports 80/443 (one sudo step), sets up
SSH-signed git commits (then unsigned deploys are refused), asks which VPNs to trust, and offers to start the core,
start it at boot and apply the host firewall. Without a terminal it changes nothing of the system. Afterwards,
`om doctor` must show no `FAIL`.

**Moving an older `~/.om` install:** `git -C ~/.om pull && ~/.om/install.sh`. It replaces the wrapper with the binary;
settings, state and workspaces stay. When it asks, let it restart the core; `~/.om` is then only a source checkout.

**What is missing, `om setup` offers to install**, after one question, with the machine's own package manager (winget,
Homebrew, apt, dnf or pacman): Podman, docker-compose v2 and git; on macOS and Windows it then creates and starts
Podman's VM. Windows may show an administrator prompt, and a missing WSL needs `wsl --install` and a restart.
Without such a package manager (winget is usually unavailable over SSH) it says what to do by hand.

**Podman on macOS and Windows** runs in a Linux VM. macOS: `brew install podman docker-compose`, `podman machine init`,
`podman machine start`. Windows (11 or later, which Podman's current release needs; `om setup` says so on an older one): install [Podman Desktop](https://podman-desktop.io) at the PC itself (its installers
show prompts) and let it set up Podman, its machine and Compose. Then, in a new terminal, `om setup`; until the engine
answers it ends with `Setup is NOT finished` and the steps that are left.

**After an update** every account follows by itself, also when someone else installed it system-wide: at its next
self-heal run (`om boot enable`) or `om start`, its scheduled jobs and dashboard move to the new om, and its core
restarts when the core's files changed.

**System packages** ship the one binary (Arch: `makepkg -si` in `packaging/arch`); each user then runs `om setup`.
Update with the package manager, then `om core restart`; `om upgrade` refuses. One core per machine can hold ports
80/443: a second user's om takes a free set of ports ([TROUBLESHOOTING.md](TROUBLESHOOTING.md)).

**Several users on one Linux machine.** Each user has their own om: core, services, settings, VPN trust and
allow-list. Two things are shared:

- **Port numbers.** `om setup` offers to create `/var/lib/om/ports.d` (sudo, once). Each om records its ports there, so
  another user's om avoids them even while that core is stopped, and one still on the default ports moves without
  asking.
- **The host firewall.** `om firewall apply` saves your rules in `/etc/om-firewall.d` and builds the one table from
  every user's rules; `om firewall remove` takes out only yours. Your rules are as new as your last apply, so apply
  again after your ports, VPN address or address rules change. Extra ports (`OM_FIREWALL_EXTRA_TCP`) open for every
  device on every network. Upgrading from an om without this: the user who applied the firewall runs
  `om firewall apply` first, then the others.

An existing workspace on another machine: `git clone <repo> && cd <repo> && om start` — om registers
it, starts the core and pins nothing new (the lock comes with the repo). Secrets: see §8.

### Platform notes

Linux only by design: `om core watch` (instant restart via pidfd), connection logging and
`om firewall log` (macOS and Windows log refusals only), and the firewall's forward path for rootful
engines. VPN device discovery is complete for mesh VPNs that route each device (Tailscale, Headscale on
Linux) and partial elsewhere (see docs/REMAINING.md).

- VPN discovery and names are verified on Linux; the macOS (`ifconfig`, `scutil`) and Windows (`Get-NetAdapter`) paths are unit-tested only. Per-service port ranges are verified with rootless Podman; on Podman machine they are untested.
- Linux rootless engines must be allowed to bind 80/443 (`net.ipv4.ip_unprivileged_port_start=80`); the installer and `om doctor` handle it.
- `*.localhost` names resolve natively in all major browsers; on some OSes CLI tools need `curl --resolve` (see `om doctor`).
- Several people: share a workspace through git (each runs om on their machine), give each person a login with `om auth add` (`om doctor` fails while another account can log in here and the private tier has no login; list accounts that are yours in `OM_TRUSTED_USERS`), and let a second OS user on the same machine use other front-door ports (`OM_HTTP_PORT` / `OM_HTTPS_PORT` in `om.env`).
- A VPN is optional: any VPN of your own devices works (Tailscale, Headscale, NetBird, WireGuard, ZeroTier…); om finds it and `om vpn trust <iface>` lets it in. Without one, the private tier is this machine only. Machine settings live in `~/.config/om/om.env` (`auto` / `off` / value); generated state in `~/.local/state/om/`, so `~/.om` is only the program.

---

## 3. Workspaces

`om init [id]` turns the current folder into a workspace (id = folder name: lowercase letters,
digits, `-`; `core` is reserved). It creates `services/`, `projects/`, `scripts/`, `data/`, `docs/`
and `.om/`, writes `.om/config.json` and `.om/allowed_signers` (your signing key), and a `.gitignore`
if there is none. Machine-local files (`.om/local.json`, `.om/state.json`, `.om/trash/`) are kept out of
git through `.git/info/exclude`, so they never dirty the tree.

om finds compose files (`compose.yml|yaml`, `docker-compose.yml|yaml`) at the workspace root and
one or two folders down — `services/`, `projects/` and any names you like. Folders such as `data`,
`.om`, `.git`, `docs`, `scripts`, `overrides`, `node_modules` and any starting with `.` are skipped, and
so is any folder containing an `.omignore` file (with everything below it; `om disable <svc>` writes
one, `om enable <svc>` removes it). A skipped folder that has a compose file is named in `om status` ("not managed
by om"), so a service that seems to be missing is easy to find; to hand it to om, delete its `.omignore`.

```yaml
# priority: 10          # optional first line: lower starts first (default 50)
```

Workspaces never bind host ports, so any number of them — even with identically named services —
run side by side: `http://containers.web.localhost` and `http://perso.web.localhost`.
`om list` shows every workspace on the machine; `om list --prune` forgets those whose folder is gone, with what om kept for them, except their deploy history and trusted signers. A network that containers still use is never forced away: prune names it, the containers and the command that removes them.

`om rename <new-id>`, run in the workspace, gives it a new id and takes its data along: the services stop, every
named volume that carries the id is copied to its new name and compared with the original, and the port numbers and
deploy history move over. Services that were running
start again at once; until you commit `.om/config.json`, that generation is recorded as run from a changed tree. The old volumes are kept until you remove them (the command is printed),
`om.link` labels that name the old id are listed for you to change, and earlier backups restore only under the old
name. A failed copy leaves the workspace as it was.

`om deinit`, run in the workspace, undoes `om init`: the services stop, om forgets the workspace's routes, port numbers,
outbound rules and unused networks, and `.om/` moves to `<state>/trash/` with a record of the folder and its volumes
(the `.om` stays next to the folder if that is another drive). Services, data and `.git` are never touched. Its named
volumes stay in the engine and are listed, with the command that deletes them; `--volumes` deletes them instead
(permanent), `--history` deletes the deploy history and trusted signers, `--core` also stops the Global Core.
`.om/config.json` and `.om/lock.json` may be tracked in git: `git status` then shows them as deleted.

`om undeinit`, run in that folder, brings the workspace back: `.om/` moves home and the workspace is registered again;
`om start` then brings it up, and the volumes it kept reattach under the same id. `om undeinit --list` shows every
deinited workspace with its volumes (still there, or gone), and `om undeinit <entry>` picks one by name.

---

## 4. Create a service

### From om's catalog

```bash
om catalog                                # the apps om adds in one step
om catalog vaultwarden                    # what it sets: image, port, data, labels, notes
om add vaultwarden --app vaultwarden      # add it (any name: om add vault --app vaultwarden)
om start vaultwarden
```

### From a git repository

```bash
om add myapp --git https://codeberg.org/you/myapp.git [--ref main] [--port 8080]
om start myapp
om update myapp                           # fetches the ref again; rebuilds when it moved
om update --dry-run                       # also says which repositories have new commits
```

A repository with its own compose file comes in like `om add --from` (ports become expose, om adds its labels,
checks and proves it). One with only a Dockerfile (or Containerfile) is built here: om writes a compose file with
`build: ./src` and the port from `--port` or its `EXPOSE`. The copy has no `.git` of its own (your workspace's
repository holds plain files) and `.om-source.json` records the address, ref and commit; `om update` replaces the copy
when the ref moved (for a repository with its own compose file, yours, which om edited, is kept and a change to
theirs is reported). The panel's **Add…** offers *A git repository*, and each workspace's ⋯ menu
has **Previews** (`om preview`).

Each catalog app is the image scaffold below with its settings filled in: an exact version with its registry, its
data in managed volumes, a memory limit, no capability at all for images that run as non-root (else the five a
root image needs to switch user), and outbound access only where its job needs it (a host list; the two that reach
any host, Uptime Kuma and FreshRSS, say so with `om.policy.allow=egress`). Your own flags win: `--label om.mem=1g`,
`--public`, `--domain`. The panel (`om ui`) has them under **Catalog**. What was tested: every app passes `om check`. Eight (marked `✓`
in `om catalog`) were added with `om add --app` and started by om on a live core: each one's page answered through
om's front door, and Uptime Kuma and FreshRSS reached the internet through om's outbound proxy. Jellyfin and Stirling
PDF (`?`) only passed `om check`. An app that reaches out does so through om's proxy, which carries HTTP and HTTPS
only: Syncthing finds devices through it, but under om other devices must connect to it (no relays, no dialling out).

### a. Scaffold it
```bash
om add web                                # nginx → http://<ws>.web.localhost
om add api --project                      # Node app with live reload, in projects/api
om add search --image docker.io/searxng/searxng:<version> --port 8080 [--public]
om start                                  # starts everything (and the core if needed)
om routes                                 # prints every URL, the dashboard's too
```
**Or be asked.** `om add`, or `om add NAME` with no other option, on a terminal walks you through it. First, what you
are adding:

- **An app or service** (containers), then how its compose file is written: by a chat AI (see below), from om's catalog,
  step by step (a web app, a TCP server or a background service: the image, the port), from a compose file you have,
  from a `docker run` line, or from a git repository.
- **A script**: a folder in `scripts/` (`backups`, `tools/media`, …), one or more names, a language (bash, sh, Python,
  PowerShell) and a one-line description; each becomes `scripts/<folder>/<name>.<ext>` from a template, executable, for
  `om run <folder>/<name>` and `om schedule`. Without questions: `om add --script nightly --script weekly --folder backups --lang bash`.
- **Your own code** in `projects/<name>/`: in a container (Node.js with live reload, a Dockerfile om writes and
  builds (`--build`), or an image you pick with your code mounted at `/app` and a start command (`--image … --start …`)),
  or on this machine (`--host`): the folder and a start script `scripts/projects/<name>.sh` that runs your start command
  there, for `om run projects/<name>`.

Then the command it amounts to, with *Go ahead*, *Customise more* or *Cancel* (a chat AI, a compose file, a `docker run`
line and a git repository go straight on and show what they change instead). Customise covers who can reach it (and from which
addresses), outbound traffic (nothing, learn, only these hosts, the internet), memory and CPU, updates, logging, the
dashboard card and, for a container you describe, its data folders, settings, secrets and health check. Enter takes the
default, Ctrl-D cancels, bad answers are asked again, and nothing is written until you confirm. Each choice shows the
flags it stands for (`same as: om add <name> --project …`) and the end the whole command, labels included, so the next
time needs no questions; flags you pass answer their own question.
The panel's **Add…** asks the same questions: both are drawn from one description of `om add`, so a new option
appears in both.

**Let a chat AI write it.** For a real app (several containers, settings, folders), pick *Describe it, a chat AI writes it*,
the first answer of `om add` for an app, or run `om add NAME --ai`. om shows the path of its rules file
(`docs/COMPOSE-RULES.md`, with the rest of om's docs: the rules and a template with every om label commented out) and
copies a short request with the app's name. Attach the file to any chat AI (paste the path into its file picker), paste
the request, say what the app is, save the compose.yml it writes and give om its path (a saved chat answer works too).
om checks and shows it like `--from` below. If om would refuse it, the request to fix it is copied: paste it into the
same chat, save the new file and give its path. There is no link to open, because many chat AIs cannot. om sends nothing
anywhere itself; keep passwords and keys out of the chat. Without a terminal, `om add NAME --ai` prints the request and
`--ai --from FILE` takes the answer. Copying needs wl-clipboard, xclip or xsel on Linux (macOS and Windows have their
own); without one, om prints the request.

**Bring in what you already have.** `om add --from ./myapp` (a folder with a compose file, or the file itself) copies it to
`services/<name>` and makes only the edits om needs, shown line by line before anything is kept:

- `ports:` becomes `expose:` with the container port (the edge routes to the service; published host ports are refused). The
  long `ports:` syntax, one-line lists, ports with `${VARIABLES}` and an `expose:` you already have are all handled.
- The service with the web page is named `<workspace>_<folder>` and the file's `default` network becomes the workspace network
  (external), because that is how the edge finds it. Without these the route answers 502.
- The labels you choose go on that service: scope, dashboard card and the same *Customise more* menu as `om add`. Services
  that are not the web page can be customised one by one (limits, outbound traffic, updates and logging are per container).

Everything else stays as you wrote it, comments included. Flow-style services and labels (`web: {image: x}`, `labels: [..]`)
are rewritten as blocks, because om reads labels one per line. Anchors, aliases, `<<:` merge keys, `extends:` and `include:`
are followed: a service that inherits its ports or labels gets its own `ports: []` / `labels:` so the change cannot leak into
another service.

**Nothing is taken on trust.** After the edit om asks the compose engine to read both versions and compares them. If anything
besides the ports, the labels, the container name and the workspace network differs, nothing is added and it says what. It
also runs the deploy gate and tells you what `om start` would still refuse (a privileged container, the engine socket, a
sensitive mount): those are yours to fix, or to waive for one service with `om.policy.allow` where a waiver exists. A password
written in plain text in `environment:` is pointed out, with the `om secrets` way to keep it encrypted. Cancel, and the copy is
removed. Without a terminal, `--yes` applies the changes; without it, nothing is kept.

**Started it with `docker run`?** `om add --run 'docker run -d -p 8080:80 -v data:/data -e KEY=v nginx'` turns the command into
a compose file and brings it in the same way. `--name`, `-p`, `-e`, `--env-file`, `-v`/`--mount`, `--restart`, `-u`, `-w`,
`--entrypoint`, `--cap-add/--cap-drop`, `--read-only`, `--tmpfs`, `--health-*`, `--memory` and `--cpus` (they become
`om.mem` and `om.cpus`) and more are translated. An option with no compose equivalent is an error that names it; om never
drops one silently.

**Just look first.** `om check <file or folder>` (or `--run '…'`) does all of that in a scratch folder and writes nothing: what
would change, what the deploy gate would refuse, and exit status 1 when something would be refused.

**What the questions cover.** After the name, the kind and the image, om can look inside the image (it asks first, because it
downloads it) to suggest the port and the folders the image keeps data in. *Customise more* then offers who can reach it,
outbound traffic, limits, updates, logging and the dashboard card, and for a service om writes: *Data it keeps* (managed
volumes: no rootless permission trouble, and the data survives updates), *Settings and secrets* (a setting that looks like a
password is offered as an encrypted secret instead of plain text; set its value with `om secrets set <service>/<name>`) and a
*Health check*. Keeping data while allowing the whole internet needs your explicit waiver, so the summary adds
`om.policy.allow=egress` and says so. At the end om prints the equivalent `om add …` line (`--label`, `--data`, `--env`,
`--secret`, `--health`), so what you chose once you can repeat without being asked.

`om add` writes the compose file with labels, network and hardening already set, and pins the image
in `.om/lock.json`. Every other label om reads is in the file too, commented and grouped (routing, access,
outbound traffic, resources, logging, dashboard) with an example and one line on what it does: uncomment what you need. Edit the file freely afterwards; `om edit <svc> --scope public|private --port P`
(also `--name`, `--icon`, `--desc`) changes labels for you and recreates the service. More `om add`
flags: `--icon`, `--desc`, `--domain` (informational), `--no-web` (a background daemon without a web
page). `--project` scaffolds a **Node.js** server (`node:24-alpine`, port 3000, `node --watch`); there is
no other language template: for anything else give your own `build:` (below) or an image with
`--image` and `--port`.

`om disable <svc>` stops a service and keeps it off (it also drops its routes); `om enable <svc>`
brings it back; `om remove <svc>` moves it to the trash. `om restart` is a stop followed by a start.

### b. Your own image
```yaml
# services/hello/compose.yml
services:
  hello:
    build:
      context: .
      dockerfile: Containerfile     # any name; Dockerfile is the default
    container_name: myws_hello      # <workspace>_<service>
    restart: unless-stopped
    security_opt: [no-new-privileges:true]
    labels:                         # one label per line
      - "workspace.id=myws"
      - "dashboard.port=8000"       # the port the app listens on INSIDE the container
      - "dashboard.scope=private"   # or public (see §9)
    expose: ["8000"]                # never `ports:`
networks:
  default:
    name: ${WORKSPACE_NET}          # required, or the route returns 502
    external: true
```
Then `om start --build`.

### Changing a service later: `om edit`
`om edit <service>` alone, in a terminal, shows the service's current choices and asks the same questions as `om add`, with
what it has now as the answer you get by pressing Enter. It lists what it will set and clear, asks, writes, checks with the
compose engine that nothing but those labels changed (and puts the file back if it did), restarts the service, and prints the
equivalent line. It works on any compose file, however it is written (flow style, anchors, merge keys): a service that gets its
labels from an anchor is given its own `labels:`. Without questions: `om edit web --label om.mem=256m --unset om.log`, plus
`--scope`, `--port`, `--icon`, `--desc` and `--name`.

### c. Rules that save debugging time
- **`expose:`, never `ports:`.** A published port bypasses the edge; the policy gate refuses it.
- **Labels one per line** (`- "key=value"`): flow-style `labels: [...]` are not read for routing.
- **Pin image versions** (`nginx:1.31-alpine`, never `latest`); `om lock` pins the digest.
- **Mount only what a service needs**, never `/home` wholesale. Data goes in `data/<service>/`
  (`${WORKSPACE_DATA}`, git-ignored).
- The **policy gate** refuses only what would break om's own boundary: `privileged`, `ports:` and `om_*` container
  names. Host namespaces, the engine socket, sensitive mounts, added capabilities, devices, unconfined settings, open
  internet for a service with secrets or data, `NET_RAW` and another stack's network need your yes: om asks once in a
  terminal and writes `om.policy.allow=<rule>` and `om.policy.seen=<fingerprint>` into the file, which ties the yes to
  exactly what you saw: a later edit that adds another dangerous thing asks again (without a terminal it does not
  start). A mount of the engine socket or of om's own folders (`om-state`) is never allowed. A compose file you import
  cannot allow itself exceptions: om removes `om.policy.allow` from it. Every yes is recorded in the generation log.
  `om policy check` lists everything.

Other labels: `dashboard.name|icon|description|hide|web|path` (dashboard card), `dashboard.url` (open this address instead of the service's own port; `http(s)://` or a path), `dashboard.search=true` with `dashboard.search_url=/search?q={searchTerms}` (the service is the browser's search engine, `/opensearch.xml`), `workspace.category` (reported by `/api/services`; the page does not group by it),
`dashboard.path=/x/` (where the dashboard link opens on the service's address),
`om.route.keep_prefix=true` (the app serves under `/<svc>/`; its root redirects there),
`om.route.aliases=/a,/b` (paths on the dashboard's address that redirect to the service),
`om.route.dashboard_paths=/api/x*` (paths on the service's address answered by the dashboard),
`om.tcp=<container-port>` (publishes raw TCP stream port, assigning default slot in 22000–22199),
`om.tcp.port=<host-port>` (publishes an explicit host port like 25565, scoped via `dashboard.scope`).

### d. Your own Caddy rules
Put an `om.caddy` file next to the service's compose file. om adds it to all of the service's
addresses and runs it before passing the request on:

```caddy
header Strict-Transport-Security "max-age=31536000"
@old path /legacy/*
redir @old /new{uri}
@admin path /admin*
basic_auth @admin {
    me $2a$14$...                   # caddy hash-password
}
```

### e. Raw TCP services (game servers, databases)
Non-HTTP services (like Minecraft, SSH or Redis) cannot use Caddy virtual hosts. Instead, declare `om.tcp`:
```yaml
services:
  mc:
    image: docker.io/itzg/minecraft-server:latest
    container_name: ${WORKSPACE_ID}_mc
    labels:
      - "om.tcp=25565"                 # container port
      - "om.tcp.port=25565"            # explicit host port (or omit for slot 22000+n)
      - "dashboard.scope=public"       # public binds LAN; private binds loopback + VPN
    expose: ["25565"]                  # never ports:
```
`om.tcp` also takes a list, a range or `container:host` pairs, as `om.udp` does (section f): `om.tcp=5900-5902` publishes three container ports on three host ports of the 22000–22199 block, `om.tcp=22,8443:31443` fixes one. Every port of the list shares the service's scope, `om.log` and `om.net` rules. `om.tcp.port` goes with a single port only. `om` publishes the host port on `om_stream_edge`, routes it over private Unix sockets to `om_stream_router`, and enforces firewall filtering without compromising workspace isolation. For Java services needing outbound downloads through `om_egress`, provide proxy settings via `JAVA_TOOL_OPTIONS` (see ADR 0005).

### f. UDP services (remote desktop, voice, game and streaming servers)
A service that talks UDP, or needs several ports, declares `om.udp`: one port, a list, a range, or `container:host` pairs.
```yaml
services:
  stream:
    image: docker.io/example/stream-server:1.2.3
    container_name: ${WORKSPACE_ID}_stream
    labels:
      - "om.udp=47998-48000"           # a range: three container ports, three host ports from the block
      - "om.udp=47998-48000,5353:25353" # a list may mix ranges and container:host pairs
      - "dashboard.scope=private"      # private: loopback and the VPN; public also answers on the LAN
    expose: ["47998/udp", "48000/udp"] # never ports:
```
Host ports come from a block of 200 at `OM_UDP_PORT_BASE` (default 22200-22399); `container:host` fixes the host port
(1024 or above, and not 443, 8443 or 444, which carry HTTP/3). A fixed port another workspace holds is refused and the
message names the owner. A preview (`om preview`) takes its ports from the block only: a `container:host` pair in a preview is refused, because every checkout of the branch would ask for the same number. The same number may be used for TCP (`om.tcp.port`) and UDP. `om.net.allow`, `om.net.deny` and
`om.log=off` work as they do for TCP, and while the firewall lacks a service's address rules its datagram ports stay
closed. A private service's ports are never bound on the LAN address; a public one's are, after one `om core restart`
(`om start` says so). Run `om firewall apply` for `om.net` rules and the VPN allow-list to be enforced.

What it cannot do: multicast, broadcast, LAN discovery (mDNS, SSDP), SCTP and ICMP do not cross a proxy or a VPN, so the
client types the address. The service sees datagrams from the UDP router's address, not from the client's: rootless port
forwarding hides the real address from every program in a container, and so does om. A session that is quiet for 60
seconds is forgotten (the next datagram opens a new one with a new source port on the service's side); a service that
needs the same source port across a longer silence must send keepalives. Datagrams over 16 KB are dropped, not cut.

Allowed: `header`, `request_header`, `redir`, `rewrite`, `uri`, `respond`, `encode`, `basic_auth`,
`request_body`, `error`, `abort`, `vars`, `map`, `method`, the blocks `handle`, `handle_path`,
`route`, and named matchers (`@x path|host|method|header|query|remote_ip|expression|not…`). Refused:
anything that reads files, reaches another upstream or reads om's environment (`file_server`, `root`,
`reverse_proxy`, `import`, `{$…}`, `{env.…}`, `{file.…}`). A refused file leaves the service
**without a route** until it is fixed — the rules may be what protects it. `om routes` and
`om doctor` mark services that carry one.

---

## 5. Change, rebuild, update

om never rebuilds an image unless you ask, or `om sync` pulls new commits.

| You changed… | Do this |
| :--- | :--- |
| Code in a `--project` (bind-mounted) | nothing — the dev server reloads it (`om dev <svc>` shows live logs) |
| Code `COPY`'d into an image, the Dockerfile, dependencies | `om restart <svc> --build` |
| The compose file (image tag, env, volumes, labels) | `om start <svc>` |
| Only routing/dashboard labels | `om reload` |
| Nothing, but it is in a bad state | `om restart <svc>` |
| Cap a service's memory, processes or CPU | Labels on the service: `om.mem=256m`, `om.pids=200`, `om.cpus=0.5`. om passes them as a compose override at the next `om start`/`om update`; a value that does not parse is reported and ignored. They replace a limit the compose file sets itself |
| Free disk after updates | `om prune` lists images no container uses and no workspace lock pins (old digests, build leftovers); `om prune --yes` removes them with a plain `rmi`, never forced. It covers every project on this engine, so read the list first |
| Change a machine setting (ports, policy, notifications, extra firewall ports) | `om config show`, then `om config set OM_POLICY=warn`; `om config unset <KEY>` restores the default. Values are checked (a port must be 1-65535, `OM_NOTIFY_URL` https), the file stays 0600 and secrets print as `***` (`--reveal` shows them). The command says what to run next (`om core restart`, `om firewall apply`). `OM_VPN` / `OM_VPN_ALLOW` are set with `om vpn`. |
| Get told when something needs you | An image update, an auto-update applied or rolled back, a scheduled sync that failed (once per failing commit) and the core healing itself (a container restarted, the core recreated; at most once an hour per message) are announced. The dashboard card shows `⬆ update`. Messages go to `<state>/logs/notify.log`; desktop toasts are on by default (`OM_NOTIFY=auto`; `off` disables them); add `webhook` with `OM_NOTIFY_URL=https://ntfy.sh/<topic>` in `om.env` to get them on a phone too. Each new digest is announced once. `om notify test` tries every channel. The webhook leaves the machine and carries only the workspace and image names; desktop toasts need a graphical session, so a timer on a headless box may not reach them |
| See which pinned images have known vulnerabilities | `om scan` (needs trivy or grype on the machine; om ships neither). `om doctor` also warns about running services without a healthcheck, which updates and rollbacks cannot judge |
| Start services at boot, or only when you log in | `om boot enable` starts them when the machine boots (Linux: with `loginctl enable-linger`, nobody needs to log in). `om boot enable --at login` waits for your first login after a reboot instead: they start within a few minutes of it and keep running when you log out, so other machines reach your services from then until the next reboot (`om.boot=session` services still stop at logout). It also turns linger on, with Podman's own restart unit off. If `om boot status` says your containers stop at logout, you set this up with an older build: run it again. `om boot disable` stops containers coming back by themselves and turns off self-heal; it turns linger off only if om turned it on. Each account that runs workspaces needs its own `om boot enable`. A container you stopped yourself, and anything stopped with `om stop`, stays stopped until you start it again. To choose per service, label it (Linux, needs `om boot enable`): `om.boot=boot` starts it when the machine boots, `om.boot=login` only once you log in (and keeps it running after you log out), `om.boot=session` only while you are logged in (stopped within a few minutes of logging out of every session; a locked screen is still logged in), `om.boot=manual` never by itself. `boot`, `login` and `session` services are started even after `om stop`, by the self-heal job, within a few minutes. With `--at login`, services without a label behave like `om.boot=login`, and `om.boot=boot` ones still start at boot. The time applies to a compose folder as a whole (a folder with a `boot` service starts at boot, and a folder stops at logout only if it has no `boot` or `login` service), so give services with different times their own folders. Run `om start` once after changing the label; `om disable` keeps a service off, label or not. On macOS services start at login either way. |
| Change the dashboard's wallpaper | The appearance button on the dashboard opens a picker over your wallpapers folder: open subfolders, **Flatten** them into one grid, filter, sort by name or date or shuffle, and keep favorites (☆). It shows `~/Pictures`; open a folder and press **Set as my folder** to have the picker start there. For another folder, `om config set OM_WALLPAPERS_DIR=<folder>`, then `om core restart`: whoever can open the dashboard can browse it too, trusted VPN devices included, so om refuses `/`, your home folder (or one holding it) and hidden folders. Each account has its own setting, folder and favorites |
| Want newer images | `om update --dry-run` (per image: services using it, build date, size), then `om update` (pins new digests, commits the lock, redeploys). `om update --image REF` (repeatable) or `om update -i` (asks per image) moves only some. Label `om.update=hold` on a service keeps its image's pin where it is; `om update` skips it and `om status` stops listing it. Label `om.update=auto` (every service using the image must have it) lets the scheduled sync (`om autosync`) move that image at most every 6 hours: it commits the lock, redeploys and health-checks; if that fails it reverts the lock commit, redeploys the previous images and does not retry that digest (see `<state>/logs/autosync.log`) |
| Upgrade om itself | `om upgrade` downloads the newest release, checks its SHA-256, replaces the binary and refreshes the scheduled jobs and the dashboard (`--to X.Y.Z` picks a release). om also tells you when a newer release exists: at most once a day it asks GitHub for the newest release number (two seconds at most, in a terminal command or in the scheduled self-heal), and from then on every command in a terminal ends with a line `↑ om X is available: run om upgrade`, and the desktop gets one notification per release. A release published again under the number you already have is told too (`a rebuilt om X is available`): om compares the published checksum of your platform's binary with your own. Nothing is shown in scripts or with `--json`, and `OM_UPDATE_CHECK=off` stops the question altogether. On a system-wide install (`/usr/local/bin`) it downloads and checks the binary as you and shows the one `sudo install` that puts it in place; it needs a terminal for that, and without one it says to rerun `install.sh --system`. A release published again under the same number is taken too: om compares its own SHA-256 with the published one, and `om version` names the commit. The core keeps running on the old files until the next om command: if the new release changed the core's program files (or this om's settings change what compose would recreate), that command prints "⚠ This om changed the core's program files: restarting the core now" (or names the containers) before it restarts them. Your services keep running; the core's addresses pause for a few seconds. `om upgrade --core` or `om core restart` does it at a time you choose. Not `om update`, which moves service images. An om run from a git checkout (`OM_HOME`, or its `build/om`) is pulled and rebuilt instead. |

`om status` shows "updates N available" when the heal timer found newer digests (it looks every 6
hours; `om update --dry-run` looks right now). The self-heal timer needs `om boot enable`, the
scheduled sync `om autosync on`.
`om remove <svc> [--data]` stops a service and moves its folder to `.om/trash`. Its volumes stay, so adding it again finds its old data; `--volumes` deletes them for good, after a question that names them. If you already deleted the folder, `om remove <svc>` still finds and removes what is left running.

---

## 6. Deploy: signed commits and generations

Every `om start`, `sync`, `update` and `rollback` is a numbered **generation**: commit, dirty flag,
signer, lock and result. `om log` lists them; `om rollback [n]` deploys an earlier commit (volumes are
not rolled back); `om fsck` checks the log, the signature and that running images match the lock.

- A clean commit must be signed by a key in `.om/allowed_signers`. om checks it against its own copy
  from the last deploy, so a commit cannot add its own key; changing the list takes a commit signed
  by a key that is already trusted. With `OM_SIGNED=enforce` (set by the installer once signing
  works) unsigned or untrusted commits are refused.
- Uncommitted edits still run (`om start`, `om dev`), as a dirty, unsigned generation.

**Several machines:** push the workspace to a git remote; on each machine `om sync` pulls
(`--ff-only`, or `--rebase` / `--force`), redeploys, probes every route for 60 s and rolls back to the
previous commit if anything answers 5xx. It refuses a dirty tree. `om drift` shows ahead/behind/dirty.
`om autosync on --every 5` does it on a schedule (systemd timer, launchd or Task Scheduler); a commit
that fails its health check is rolled back once and skipped until a new one is pushed. The timer
fires every minute; each workspace's own interval (`--every`, kept in its machine-local
`.om/local.json`) decides whether it syncs. After a successful sync the same job also applies
`om.update=auto` image updates (§5). Log: `~/.local/state/om/logs/autosync.log`.

---

## 7. Let a service call the internet (Egress)

### What is Egress?
**Egress** is outbound network traffic that containers initiate towards the outside world — for example, fetching container assets, calling cloud APIs, downloading packages (npm/pip), syncing git repositories, or looking up external accounts/identities.

### Fail-Closed by Default
Workspace networks are created `--internal`:
- No route out to the internet or host network.
- No external DNS: external queries return `NXDOMAIN` to prevent data exfiltration.
- Containers can communicate only within their workspace network, with the router, and with `om_egress`.

### Granting Egress (`om.egress`)
To allow a service outbound access, declare `om.egress` in its labels:

```yaml
labels:
  - "om.egress=api.example.com,*.githubusercontent.com"   # *. covers subdomains
  # - "om.egress=audit"      # permanent: all public egress allowed & logged, no expiry (ideal for dynamic tools/extensions)
  # - "om.egress=learn"      # discovery: all public egress allowed & logged, expires after TTL (default 24h)
  # - "om.egress=internet"   # unlogged: any public destination (requires no writable volume/secrets or om.policy.allow=egress)
```

### Source-IP Identity (Zero Credentials)
`om` establishes container identity using deterministic **source-IP pinning**:
1. Each service with `om.egress` is automatically assigned a static IP on its internal network via an auto-generated compose override.
2. `om` renders Squid ACLs pairing each container's source IP with its declared destinations (`acl s_<id> src <ip>/32`).
3. Standard plain environment variables (`HTTP_PROXY`, `HTTPS_PROXY`, `NO_PROXY`) pointing to `http://om_egress:3128` are injected with **no credentials**.
4. Squid allows requests matching the source IP and destination allowlist; unlisted destinations return `403 Forbidden`. Private and link-local destination ranges are strictly blocked.

### Anti-Spoofing Requirement
To guarantee that one container cannot spoof another container's IP address on the shared bridge network, `om policy check` requires services with `om.egress` to drop `NET_RAW`:
```yaml
cap_drop:
  - NET_RAW # or ALL
```
Services keeping `cap_add: [NET_RAW]` or `NET_ADMIN` are refused by policy check. Services in one compose file share a trust domain.

### Java / JVM Runtimes
Most Linux runtimes (`curl`, Python, Node.js, Go) automatically use `HTTP_PROXY` and `HTTPS_PROXY`.
While the **Java Virtual Machine (JVM)** ignores lowercase environment variables by default, `om` automatically detects JVM services (or explicit `om.egress.jvm=true`, or its short form `om.jvm=true`) and merges standard proxy system properties into `JAVA_TOOL_OPTIONS`:
`-Dhttp.proxyHost=om_egress -Dhttp.proxyPort=3128 -Dhttps.proxyHost=om_egress -Dhttps.proxyPort=3128 -Dhttp.nonProxyHosts="localhost|127.0.0.1|::1"`

No manual proxy credentials or passwords (`proxyUser`, `proxyPassword`) are needed, preventing authentication failures in modern HTTP libraries such as OkHttp.

### The `learn` Workflow vs Permanent `audit` Mode
Don't know which hosts your application needs to reach?
1. **Discovery with `learn`:**
   Set `om.egress=learn`. In learn mode, outbound calls to any public destination are allowed, and every destination is recorded per service (`host`, `first_seen`, `count`).
2. Run `om egress log`: it displays all accessed hosts and prints the exact `om.egress=...` line to add.
3. Automatically apply the discovered hosts to your compose file:
   ```sh
   om egress log <svc> --apply
   ```
4. **Why Learn Mode Auto-Expires:**
   In secure production architectures, discovery is a transitional onboarding phase, not a permanent steady-state. Leaving open outbound access indefinitely creates a silent data-exfiltration risk. `learn` mode defaults to a 24-hour TTL (`DEFAULT_LEARN_TTL`) so that administrators review and pin the required domains into Git. If you want learn mode to run longer or never expire, set `om.egress.learn_ttl=7d` or `om.egress.learn_ttl=never`.
5. **Permanent Mode (`om.egress=audit`):**
   For applications that dynamically fetch external content (such as manga readers, scrapers, package managers, or apps with user-installable extensions like Suwayomi), static allowlists become brittle.
   `om.egress=audit` is the permanent, non-expiring mode:
   - Outbound traffic to any public destination is permanently permitted.
   - All contacted domains are continuously tracked and visible in `om egress log`.
   - Private networks (RFC 1918, loopback, link-local) remain strictly blocked by Squid.
   - Like `internet` and `learn`, services with writable volumes or secrets require `om.policy.allow=egress` to ensure deliberate operator waiver.
6. **Safety:** `om doctor` warns on any service in `learn` or `audit` mode, and fails if combined with writable volumes or secrets without explicit `om.policy.allow=egress`.

### Migration Note
Legacy basic authentication (`http://user:pass@om_egress:3128`) has been removed in favor of source-IP identity. Existing workspaces migrate automatically on `om start`. If your compose files have manual `JAVA_TOOL_OPTIONS` with `proxyUser` or `proxyPassword`, you can safely remove those credentials.

---

## 8. Secrets

```sh
om secrets init                       # once per workspace; commit .om/age-recipients
printf '%s' "$TOKEN" | om secrets set app/api_token
om secrets set app/db_password --generate   # a random password, shown once
om secrets show app/db_password       # print one again, in a terminal
```
`om add --from` and `om start` make a strong random password for every secret a service needs and has no value for yet,
keep it encrypted and show it once; nobody has to invent one. A secret built from others is declared with a `om.template` label and filled in at
start: `labels: {om.template: "postgres://app:{db_password}@db/app"}` under `database_url:`.
```
```yaml
services:
  app:
    secrets: [api_token]              # the service reads /run/secrets/api_token
secrets:
  api_token:
    file: ./secrets/api_token         # om decrypts ./secrets/api_token.age for it
```
Commit the `.age` file. It is decrypted only while the workspace runs, into memory, read-only, never
into environment variables. A plaintext secret file in the workspace is refused. Back up
`~/.local/state/om/data/age.key` off the machine; your SSH key can always decrypt as well.
`om secrets decrypt <file>` still reads files from the old built-in format.

**A second machine:** clone the workspace there and run `om secrets init` (it *adds* that machine to
`.om/age-recipients`); commit. Then, on a machine that can already decrypt — or there, if your SSH
key has no passphrase — `om secrets rekey` re-encrypts every secret for all recipients; commit.
`om start` then works on both.

---

## 9. Reach your services from other devices, and share them

| Who | URL | Sees |
| :--- | :--- | :--- |
| This machine | `http://<ws>.<svc>.localhost` | everything |
| Your devices on your VPN | `http://<machine>:<20000+n>/` (Tailscale name or VPN address) | everything |
| Anyone on your Wi-Fi | `http://<lan-ip>:<21000+n>/` | public services only |
| Guests your VPN lets in | `http://<vpn-ip>:<21000+n>/` | public services only |
| The internet | — | nothing |

Every web service gets its own port `n` (stable; `om routes` prints them, the dashboard links to
them), so each service is its own browser origin: one service's scripts can never read another's
pages or the dashboard's. The dashboard stays at `http://<machine>/` (public view on
`http://<lan-ip>/` or `http://<machine>.local/`), and `/<svc>` there redirects to the service's port. Two workspaces with a service of the same name share that one
shortcut: the first keeps `/<svc>`, and the other gets `/<workspace>.<service>` (for example `/restricted.suwayomi`),
which no other workspace can take; it is also reached at `<ws>.<svc>.localhost` and on its own port. om says nothing
about the missing bare name, but a service that sets `om.route.aliases` itself is told when one of them is taken.
Per-service *names* on other devices would need a DNS server every device is told to use, so om
doesn't do it; ports work with any VPN and no setup. Pages on other devices are plain HTTP — the VPN
encrypts the traffic, but browsers keep HTTPS-only features (installing as an app, offline mode,
camera/clipboard access) off there.

- **Your devices:** use any VPN whose members are only your devices (Tailscale, Headscale, NetBird,
  Nebula, ZeroTier, WireGuard, OpenVPN…). om finds every VPN on this machine by itself — the kernel
  reports each tunnel — but trusts none without your yes, because a tunnel can also be a commercial
  or company VPN or a public network: `om vpn` lists them, `om vpn trust <iface>` trusts one (the
  installer asks, `om doctor` reminds), `om vpn untrust <iface>` stops. Then `om firewall apply`.
  Devices use this machine's address on that VPN, or the name the VPN's own DNS gives it (om looks it
  up): `http://myhost:20001/`, `http://10.8.0.1:20001/`. Keep joining the VPN to devices you
  approve (with Tailscale: Tailnet Lock — `tailscale lock sign nodekey:…` for each new device).
- **Only your devices, not everything on the VPN:** `om vpn allow <device>` (an address, a range, or
  the name the VPN's DNS gives it, e.g. `om vpn allow my-tablet`). Only listed devices reach the
  private tier over the VPN; every other VPN device gets the public tier only — at the same address
  (`http://myhost/` shows it the public dashboard; Linux and macOS: the firewall sends it to the public
  tier) and at `http://myhost:8080/` (`OM_GUEST_HTTP_PORT`; the only way on Windows). Where om's firewall is
  installed, `allow` and `disallow` update it right away (one sudo prompt), so the change is in
  effect at once and nobody loses access in between. If that is not possible (declined, no sudo,
  `--no-apply`, firewall not installed yet), the VPN's private tier is not bound at all until
  `om firewall apply` carries the list — a removed device never keeps access (this machine is
  unaffected); `om vpn` shows the list, `om vpn disallow <device>` removes one, `om doctor` checks.
  `om vpn` lists every device on the trusted VPNs — found in the kernel's routes through the VPN (any
  VPN: a route per peer, or a small subnet whose DNS names its members), on the allow-list, or in the
  firewall log — named through the VPN's own DNS, allowed or not, last seen, connected/refused.
- **Make a service public:** `dashboard.scope=public` (or `om add --public`, `om edit --scope public`).
- **Share with someone elsewhere:** share this machine with their VPN account (Tailscale: *Share*)
  and allow them only ports 8080 (the public dashboard) and 21000–21199 (public services) in your
  VPN's access rules.
- **Several people on one machine:** `om auth add <user>` puts a login on the private tier (one per
  person; `om auth list|remove|off`). `om doctor` fails when other accounts can log in here and there
  is none; accounts that are yours go in `OM_TRUSTED_USERS` in `om.env`. A second OS user can run their own om on ports of its own (see [TROUBLESHOOTING.md](TROUBLESHOOTING.md)). Their `om setup` asks nothing about VPN trust or the host firewall: they run `om vpn trust` and `om firewall apply` themselves, and on Linux their rules join the others'.
- **An app with its own login:** om's login and an app that sends its own `Authorization` header (a media
  server, many apps with phone or TV clients) cannot both work: the page loads and then waits for ever. Label that
  service `om.auth=off` (`om edit <service> --label om.auth=off`): it stays on the private tier and every other
  service keeps the login. Do this only for a service that has accounts of its own: everyone who reaches this
  machine's private tier, other users of the machine included, can open it. Set up its account first.
  While the login is on, the guided `om add` and `om edit` ask about it; `om exposure` and the panel's Security
  page mark the services that skip it. In the panel, a service card's **⋯** menu has **Skip om's login…** and back. `om labels <service>` lists every
  label om reads with the service's values.
- **Only some devices, or not some devices:** label the service with the addresses (or ranges, IPv4
  or IPv6) that may reach it, or that never may; deny wins, and this machine is always allowed:

  ```yaml
  labels:
    - "om.net.allow=100.101.0.7,192.168.1.0/24"   # only these
    - "om.net.deny=192.168.1.66"                   # never these
    # - "om.net.allow=vpn"                         # exactly the devices on your VPN allow-list
  ```

  `vpn` stands for the VPN allow-list (`om vpn allow`) and follows it: change the list, run
  `om firewall apply`, and every service with `om.net.allow=vpn` has the new devices. Useful for a
  public service your own devices should reach but not the LAN. It mixes with addresses
  (`vpn,192.168.1.20`) and needs an allow-list (without one the service is refused).

  The host firewall enforces it on the service's own ports (`om firewall apply`): a refused address
  gets no answer at all, as if nothing were there. Until the firewall carries the rules the service
  has no port of its own (reachable on this machine only), and `om doctor` fails; `om routes` shows
  the rules. The edge cannot do this itself: rootless port forwarding hands it every connection from
  one internal address, so `om.caddy` refuses `remote_ip`/`client_ip`. Prefer VPN addresses: on a
  VPN an address belongs to a device's key, while anyone on your Wi-Fi can take a LAN address.
- **Logs, without your content:** the firewall logs refused connections and new connections to om's
  ports with their real source address (rate-limited; this machine's own connections never), and the
  edge logs what happened per request — site, method, status, size, time, login name — never the
  URL, query or headers — error entries included. `om firewall log` shows both. A service labelled
  `om.log=off` (e.g. a search engine) leaves no trace at all: no edge entry, no connection log, and
  the engine discards its own output (a search engine logs failed upstream URLs, query included), so
  `om logs` shows nothing for it; refusals are still logged, since a refused connection never used it.

### A real domain on the internet: `om.domain`

For a service other people should reach, over HTTPS, with a certificate every browser trusts. It is off
until you switch it on, and it serves the **public** view only (what a LAN guest sees), never the private tier.

1. Point a DNS record for your name (`app.example.com`) at this machine, and make ports 80 and 443 reach it
   from the internet (a VPS needs nothing more; behind a home router, forward both to this machine).
2. Label the service: `om.domain=app.example.com` (a comma list, at most 10 names; no wildcards, no IP
   addresses, no `.local`/`.internal`-style names: an invalid name means no domain at all).
3. `om public enable`. It sets `OM_DOMAINS=on` and rewrites every workspace's routes; the first request
   to the name gets a Let's Encrypt certificate automatically. `om public status` lists what is served,
   `om public disable` removes every domain route again.

A name can belong to one service only: a second service claiming it is refused with a message. `om doctor`
gets a "Public domains" line while this is in use: a name that is not valid, or has no DNS record yet.
The host firewall already lets ports 80/443 in from any source, so `om firewall apply` needs no change.
Reasons and limits: `docs/adr/0007-public-domains.md`. Use `om.net.allow` or a VPN for anything that must
stay private; a domain is for the whole internet.

#### No public IP (CGNAT, a home line)? Put a tunnel in front

If nobody can reach your ports, a tunnel or CDN that dials out from your side can: it owns the public name,
ends TLS on its own edge, and sends plain HTTP to you. om runs no tunnel and names none; it only serves the name
for one. Label the service:

```
om.domain=app.example.com
om.domain.tls=external
```

Then `om public enable` as before. The name is served as plain HTTP on the public tier (`http://app.example.com:8080`
on the edge) and no certificate is requested (`OM_ACME_CA` and `OM_ACME_EMAIL` do not apply). Same rules as any
domain: public view only, one owner per name, nothing without `OM_DOMAINS=on`. `om public status` marks these names.

Run the tunnel's client **on the host** (a systemd user unit, for instance) and point it at
`http://<this machine's LAN address>:80`, sending `Host: app.example.com`. Not at `127.0.0.1`: port 80 there is the
private tier, which answers only this machine's own names. The client is not an om service and joins no workspace
network (the edge never does). Anyone on your LAN can also reach the name over plain HTTP, which is no more than the
public view they already have. The tunnel provider sees the traffic in clear text: that is the price of CGNAT.

### Back up and restore your data

```
om backup                    # this workspace: every named volume and untracked data folder
om backup web                # one service
om backup list               # newest first
om backup verify <name>      # re-checks every file against its SHA-256
om restore <name>            # type the workspace's name to confirm
om backup schedule daily     # every workspace, by om's scheduler (weekly, monthly, yearly, off, status)
om backup schedule weekly --day sun --at 03:30      # at a fixed time instead of an interval
```

**When it runs.** Plain `daily` and `weekly` run every 24 hours or 7 days since the last run. Give a time, and the
backup runs at that time instead:

```
om backup schedule daily   --at 02:00                      # every day
om backup schedule weekly  --day fri --at 22:30            # every Friday (--day: mon to sun, default mon)
om backup schedule monthly --day 15 --at 03:00             # the 15th of every month (default: the 1st)
om backup schedule yearly  --month mar --day 15 --at 03:00 # every 15 March (default: 1 January)
om backup schedule yearly  --every 3 --month mar --day 15  # every 3 years, on 15 March
```

`--at` is a 24-hour `HH:MM` (default 03:00 whenever a day is given). `--month` is `1`-`12` or `jan` to `dec`. A
`monthly` day the month does not have (the 31st in April) skips that month; `yearly` refuses a date that never
exists (30 February). On Linux (systemd `OnCalendar`, with `Persistent=true`) and macOS (launchd), a run missed because
the machine was off is made up for when it is back; a Windows task created by om waits for the next time. A machine
with no supported scheduler gets the `crontab` line to add. `--every N` runs the yearly timer every year and skips the
years in between: om remembers the last scheduled run in `<state>/backup-scheduled.last`. `om backup schedule status`
says whether the schedule is active; `om backup schedule off` removes it.

A backup stops the services that hold data for the few seconds their data is copied, then starts them again
(`--live` copies without stopping: fine for files, risky for a database). It goes to
`~/.local/state/om/backups/<workspace>/<time>/` (`OM_BACKUP_DIR`), and the newest 7 are kept (`OM_BACKUP_KEEP`,
`--keep`). What git already holds is not copied; neither is anything outside the workspace folder (a media library
mounted from elsewhere): `om backup` prints what it left out. Copy the backup folder off the machine with what you use
for that (borg, restic, rclone): a backup on the same disk does not survive the disk.

**Leave a service out on purpose.** A rebuildable cache or a large download that nobody would restore does not belong in
every backup: put the label `om.backup=off` on the service. Its volumes and data folders are not copied, and `om backup`
lists them as "left out on purpose". A volume that another service of the workspace also uses is still copied for that
service. Never use it for data that cannot be fetched or made again.

**A folder that is not a git repository.** A workspace folder may be a git repository, a git repository with large
ignored folders, or no repository at all (do not `git init` it just for om). Without a repository everything is data:
the folder's data goes into every backup (so mark a rebuildable part `om.backup=off`), `om sync` and `om preview` refuse
and say why, and a deploy cannot be signed or rolled back; `om status` shows the workspace as local-only.

`om restore` checks the backup first, backs up the current data (so `om restore <that one>` undoes it), then puts
the volumes and folders back and starts what was running. The panel (`om ui`) has the same under **Backups**.

**A database makes its own copy.** A copy of a running database's files may not even start; its own dump is
consistent. Give the service the command that writes one, and the one that reads it back:

```yaml
    labels:
      - "om.backup.cmd=pg_dump -U app --clean --if-exists app"     # MySQL/MariaDB: mariadb-dump -u root --all-databases
      - "om.backup.restore=psql -U app -q -v ON_ERROR_STOP=1 app"  # MySQL/MariaDB: mariadb -u root
```

`om backup` runs `om.backup.cmd` inside the running container and keeps what it prints as a file of the backup (with
its SHA-256 like every file): that service is not stopped, and its volumes are not copied (the dump replaces them,
and `om backup` lists them as left out). `om restore` starts it again, waits for it to run (and be healthy, if it has a
health check: give a database one), and feeds the dump to `om.backup.restore`; with `--clean --if-exists` the dump
replaces what is there, and if the volume was lost, it fills the fresh empty database. Without `om.backup.restore`,
`om restore` says where the dump is. A dump that fails, or prints nothing, fails the backup.

### A control panel for this machine: `om ui`

`om ui` prints an address like `http://127.0.0.1:41233/#<secret>` and opens it:

- **Overview:** every workspace and its services with state, access, address, CPU and memory; start, stop, restart,
  edit a service or a whole workspace. It refreshes itself when a container starts or stops. A service's ⋯ menu has:
  - **Logs** (live, filter, errors and warnings only, pause, download; the workspace's menu merges every service);
  - **Console**: a shell in the service, a line at a time (`cd` and variables persist; vim and top need a terminal);
  - **Links**: **Dashboard addresses** at the top and **All links** on each service (this machine, each VPN, LAN);
  - **Service settings**: a switch, dropdown or text box for every label om reads, with the service's current values,
    built from `om labels <service>`; **Save and apply** shows what changes first and can send the same changes to
    other services of the workspace (`om edit` underneath);
  - **Details**: image, state, health, restarts, hardening, mounts, networks, labels, and the environment's names
    (never its values);
  - **Edit compose file**: an editor with line numbers, YAML colouring and indentation keys, with a diff of your changes (**Check and save** lights up while there are
    any, and leaving asks first); it is saved only when `om check` passes on the new text, then
    **Apply now** runs `om start`.
- **Add…:** the questions of `om add` (an app or service, a script, your own code), with a pasted compose file
  instead of a path; the command it amounts to is shown as you answer.
- **Resources:** the engine's images, volumes and networks; remove unused images (`om prune`).
- **Security:** a score from `om doctor`'s live attack probes, failures first with their fixes; a map of who can reach
  each service (this machine, VPN, LAN, internet) with one click to make it private or public; what each service
  reached outside, or was refused, with **Allow exactly these** (`om egress <svc> --apply`); VPN devices and the
  firewall (allowing a device needs sudo: the panel shows the command).
- **History:** every deploy of every workspace from its generation log, drift, `om fsck`, and **Roll back to this**
  (type the workspace's name first).
- **Core:** om's containers, restart one (type `core` to confirm), reload routes, update images, run `om doctor`.
- **Backups:** back up now, verify, restore, and the daily or weekly schedule.
- **Domains:** turn public domains on or off (type `on` to confirm), set the certificate authority and contact.
- **Settings:** every `om.env` value, checked by om before it is saved; secrets stay hidden.
- **All data:** every report om can give as JSON, taken from the command table, so a new one appears by itself. Every
  other page also ends in **Everything om reports on this page**: what it loaded, field by field, drawn or not.
- **All commands:** every om command, with a form built from the CLI's own command table: what you can type, you can
  run here. **Ctrl K** (⌘K) searches commands, pages and services from anywhere.

Each button runs the om command you would type, in that workspace's folder, and shows that exact command (with a
Copy button) and its output as it comes; JSON output is also shown as a table. Commands that are hard to undo
(`remove`, `restore`, `rollback`, `down`, `stop --all`, `sync --force`, `vpn trust`…) ask you to type a word first.
Passwords and secret values (`auth set`, `secrets set`) go to the command's input, never its command line. It
The page keeps itself current: CPU and memory every few seconds, and whatever else it shows about every ten seconds,
redrawn only when it changed (not while you type, select text or have a menu open). The security probes (`om doctor`)
run only when you ask. It
listens on this machine only, runs until Ctrl-C (or 30 minutes without anyone using it, `--idle`; the page's own
checks do not count), and never runs anything
that needs sudo or a terminal (`om firewall apply`, `om boot enable`, `om vpn allow`, `om shell`): it shows the
command to paste into one. Keep the address to yourself: the part after `#`
is the session's secret. A server's panel: `om ui --ssh you@server` runs `om ui` there and brings its loopback port
here through SSH, then opens it (`--remote-om <path>` when a non-interactive shell there does not find `om`); Ctrl-C
ends both. Nothing listens on the server's network. Name your servers once in `om.env`
(`om config set OM_MACHINES=vps=me@vps.example.com,pi=pi@raspberrypi`): then `om ui --ssh vps`, and the panel's
sidebar lists them under **Machines**: a click opens that machine's panel in a new tab (key-based SSH only, since
the panel has no terminal to ask for a password; `ssh-copy-id <host>` once).

---

## 10. Connect services across workspaces

A service in one workspace may use one service of another — a shared database, a cache, an API, any
protocol — when **both** say so:

```yaml
# app/services/web/compose.yml (the user)          # data/services/db/compose.yml (the provider)
labels:                                             labels:
  - "om.link=data/db"                                 - "om.link.allow=app/web"     # or app/*
```

om puts exactly those two containers on a private network of their own (no route out, nothing else
on it) and the user reaches the provider as `data-db` (e.g. `postgres://data-db:5432`). Nothing else
in either workspace becomes reachable. `om links` lists links and what blocks a one-sided one;
`om start` and the heal timer keep them attached when a container is recreated.

Inside one workspace the same holds between folders: each service folder runs on its own internal
network (`<ws>_<folder>_net`, `om network` lists them), so a compromised service cannot reach the
services of another folder. Services in one compose file share theirs (an app and its database).
Two folders that must talk use `om.link` (it works within a workspace too: `om.link=<ws>/<svc>`), or
`om.network=shared` on a service puts its folder back on the workspace-wide network.

This holds however the compose file is written: the workspace network and the implicit `default`
network become the folder's own network, networks the file defines itself become internal with a
per-folder name (so two folders' `backend` networks never meet), and every service joins the folder's
network so the edge can reach it. Joining another stack's network is refused by the policy gate
(rule `networks`, waivable with `om.policy.allow=networks`).

`om add` scaffolds start least-privileged: the default service is a non-root nginx
(`nginx-unprivileged`, port 8080) and the Node project run with no capabilities and a read-only
filesystem; an image of your choice keeps only the five capabilities most images need to start.
The scaffold lists the opt-in labels as comments: `om.egress`, `om.net.allow`, `om.log=off`.

---

## 11. Try a branch next to your workspace

```bash
om preview feature-x          # git worktree of the branch (created from here if new), started
                              # as workspace <ws>--feature-x: own network, data, ports
om preview                    # list previews
om preview rm feature-x       # stop it and delete its containers, data, routes, ports, worktree
```

The preview runs beside the original — open both at once — and never touches the original's data.
It needs container and network names written with the variables om sets
(`${WORKSPACE_ID:-…}_<svc>`, `${WORKSPACE_NET}`, as `om add` writes them); om says which line to change.

---

## 12. Scripts, data and scripting om

`om scripts` lists the workspace's `scripts/` (`.sh`, `.py`, `.ps1`); `om run <script> [args…]` runs
one with `WORKSPACE_ID`, `WORKSPACE_ROOT`, `WORKSPACE_DATA` and `WORKSPACE_NET` set.

### Scripts on a timer

`om schedule on <script> daily|weekly|monthly|yearly --at HH:MM` runs a script of this workspace by itself, with the
same words as `om backup schedule`: `daily --at 17:00`, `weekly --day fri --at 22:30`, `monthly --day 15 --at 03:00`,
`yearly --month mar --day 15 --at 09:00`, and `yearly --every 3 …` for every N years. `--at` is required: a script
should not run at an hour om picked. `om schedule list` shows what runs and whether its timer is active, and `om schedule
off <script>` stops one. Run these in the workspace folder; the job runs there, whatever folder the timer starts in.

A script that asks for a password or an answer (a system update, say) needs `--terminal auto` or `--terminal <program>`
(for example `--terminal foot`): the timer then opens that terminal window on your desktop and runs the script in it, and
the window stays open until you press Enter. `auto` asks the system: your `$TERMINAL`, then `xdg-terminal-exec` (the
freedesktop default-terminal tool), then `x-terminal-emulator`, and only then the first of kitty, foot, konsole,
alacritty, gnome-terminal and xterm that is installed; naming the program works for anything that runs a command after `-e` (gnome-terminal, ptyxis and
kgx after `--`, xfce4-terminal after `-x`, wezterm after `start --`). om refuses the schedule at once if the program is
not installed. If no desktop session is up at run time, om waits up to 5 minutes for one (a laptop that is still logging
in), then sends a notification (`om notify`) and skips that run; it does not retry later. A run missed because the
machine was off or asleep is a different case: on Linux the systemd timer is `Persistent=true`, so it starts once at the
next boot or login, whatever the hour (a run that is skipped for want of a session counts as run, not missed). Without `--terminal` the
script runs with no window and no way to answer, and a failure sends a notification. On macOS `--terminal` needs the
program's name; on Windows the window is `cmd`'s `start`. The scheduler is the same one `om backup schedule` and
`om autosync` use (systemd user timers, launchd, `schtasks`, or the `crontab` line printed when there is none).

A service that ships its own admin script next to its compose file is reached with a small wrapper *file* in
`scripts/` (`om run` refuses any script that resolves outside `scripts/`, so a symlink does not work), for example
`scripts/mytool/mytool.sh`: `#!/usr/bin/env bash` then `exec "$WORKSPACE_ROOT/services/mytool/admin" "$@"`, run as
`om run mytool status`. A tool that lives inside the container is `om shell <service> <command>`.

Service data lives in the workspace's `data/` (git-ignored): back it up and the workspace can be
rebuilt anywhere. om's own state lives in `~/.local/state/om/`; `data/caddy/pki/` there holds the
local CA key for `https://*.localhost` — keep it private.

Scripts, editors and CI can read om: `om status|routes|log|doctor|list|links|vpn --json` print JSON
(`om doctor --json` exits 1 on any failure).

---

## 13. Debugging

Run `om doctor`, then follow the path a request takes: [TROUBLESHOOTING.md](TROUBLESHOOTING.md) has the step-by-step
table, every common symptom with its cause and fix, and what not to do.

---

## 14. Everyday loop

```bash
cd ~/my-workspace
om start                       # bring it up
om dev api                     # live logs while you code (Ctrl+C detaches, keeps running)
om restart api --build         # after changing the Dockerfile or dependencies
git commit -am "…" && om start # a signed generation
om log                         # what ran when; om rollback if needed
```

Every command: `om --help`, or the table in `README.md`.
