# om — Remaining before a public release

## Start here

State on 2026-12-14. `main` and the published `v1.0.0` are the same commit (the tag is moved at each release; see
`CONTRIBUTING.md`, "Releasing"). The whole proof matrix, `gofmt`, `go vet` on three OSes, the race
tests and the real-engine script (26 compose shapes, the whole lifecycle) all passed on the code of 2026-12-14.
Since 2026-12-15 the full proof is periodic, not a release gate (rule 2). Nothing of the
earlier plans is half done: every change is committed, merged and published. What is left is listed below, in the order
to take it. Section 0 onward is the detail; section 10 is the checklist of every case, and a test keeps it honest.

### How to work on om (the short list; CLAUDE.md has all of it)

1. **Work on a branch, one change at a time.** A change to a command, a label, a rule or anything om generates goes
   through CLAUDE.md's checklist before it is called done: its class in `proofClass`, the proof tests, a row in ADR
   0011, a shape in `testdata/e2e/realshapes/`, and the docs. Two tiers: one command's proof while developing; a release needs `go test ./...` and the real-engine
   script. The full matrix is periodic (`proof.yml`).
2. **Times to plan around.** The full matrix (the `Proof` workflow runs its four modes as parallel jobs; by hand it is one after the other) takes about five hours: every call failing 2.7 h, the silent engine 1.1
   h, pairs (distance 1) 0.9 h, pairs (distance 7) 0.7 h; then the race tests (a few minutes, `-timeout 0`) and the
   real-engine script (about 15 minutes). Start them in the background with a log; do not edit non-test source or
   docs while the matrix runs (each test builds om from source; the docs only matter to `internal/repocheck`, which
   runs last).
3. **Never touch live state.** Real-engine runs only through `testdata/e2e/realengine.sh` (a second core under
   `OM_CORE_PREFIX=tst`, its own folders and ports). Never run a development build against the user's core, state or
   systemd units. `om upgrade` is the user's to run.
4. **Goldens are edited by hand for a deliberate behaviour change and never re-recorded** (CLAUDE.md lists them).
5. **A refusal is a design decision, not a bug.** Every law and rule has a row in section 10 (I) with its reason and
   its way forward; a new one needs a row or `internal/repocheck` fails. A deliberate gap in the checklist (`open` or
   `planned`) is work to do, not a state to accept.
6. **Release** (`CONTRIBUTING.md`): `main` green, changelog entry, then `packaging/release.sh` (it waits for every CI
   job except the macOS ones, which have queued for hours on the free runners, signs and pushes the tag, and checks
   that the `Release` workflow published 9 files); say in the notes that the macOS jobs were not waited for. After it,
   `git ls-remote origin 'refs/tags/v1.0.0^{}'` must name the commit that was released.
7. **Habits that cost hours when forgotten:** `go test -timeout 0` for anything long; a background command that
   contains its own `&` reports "finished" at once, so wait for a marker line in its log instead; never start a new
   scratch run while a cleanup of the last one is still running; `\cp -f` and `\rm -f` in scripts (aliases ask
   questions); the fake engine fails at the k-th call (`FAKE_FAIL_AT`), so a fix to the fake that the goldens do not
   expect goes behind an environment switch.

### The work queue, in order

Each item says what it is, the first step, when it is done and how it ships. A step marked **(user)** needs the owner:
a machine, an account, a domain or a device that cannot be faked.

| # | Work | First step | Done when | Ships as |
|---|---|---|---|---|
| 1 | ~~Folders that are not git, and large data~~ (section 3, item 8) | done 2026-12-15 | `om.backup=off`, the local-only line in `om status`, the setup wording and two real-engine cases (git with ignored data, no repository) are built and run | a patch release |
| 2 | **Every protocol a router can carry** (section 9: `om.udp`, lists, ranges) | **Built on the fake engine, 2026-12-15, branch `udp-router`:** ADR 0012 (accepted), `om.udp` (lists, ranges, pairs), `om_udp_edge` and `om_udp_router` (the om relay), `OM_UDP_PORT_BASE`, the firewall, `om doctor` checks, docs. Previews refuse fixed numbers; the real-engine run passed (66 checks, 2026-12-15). `om.tcp` lists and ranges built; the proof matrix passed (2026-12-15; deinit fixed). **Left:** a real-engine shape for the TCP lists | a datagram goes through the router on a real engine; one number on TCP and UDP; a range; a fixed port; two workspaces collide with the owner named; nothing left after stop, down, rename and deinit | its own minor release |
| 3 | **Graphical and streamed workloads verified** (section 3, item 9) | Run a browser desktop image as an ordinary web folder, then a streamed session once item 2 exists; add a shape for each | both run on a real engine with the VPN in the loop **(user: a client device)** | patch or with item 2 |
| 4 | **Host devices and the GPU for a container** (section 10, A) | Design a narrow per-device rule (a label naming one device, visible to one service) so `privileged` stays a law | one device and the GPU reach one service and no other; a refusal when the host has none | minor |
| 5 | **The machine stays usable** (section 10, B) | Start with the cheapest rows: one command that pauses heavy workspaces and brings them back; CPU and disk priority for server workloads; a warning before the disk fills | a stress workload runs while a desktop benchmark stays within a stated loss | minor |
| 6 | **Run the `unverified` rows of section 10 once on a real engine** | Take them in the order of the table: hot reload, debugger attach, a CI runner, a registry or forge as a workspace, suspend and resume | each row becomes `built` with a shape or a recorded run, or becomes `open` with the cause | patches |
| 7 | **Security opens** (section 2, and section 10, F) | Item 4 of section 2 first (real client addresses at the edge), then the HTTP redirect on public names (section 6, known gaps): they unlock the per-source limits | each attacker row in section 10 (F) has its control proven; a threat-model document exists | minor |
| 8 | **Public names against a real authority** (section 6) | Add a `.domain` file to the `caddy-config` job's fixtures and validate it | the runbook in section 6 is recorded, on a staging authority first **(user: a VPS and a domain)** | patch |
| 9 | **A second machine, a second user, the platforms** (section 1, items 2, 3 and 8; section 10, D and G) | Run the live test plan for macOS and Windows; sync between two real machines | each platform and the two-machine sync are recorded **(user: the machines)** | patches |
| 10 | **Working with others** (section 5: om collab; section 10, D) | Write the ADR and the design of accounts and roles first (section 2, item 1) | two machines edit one folder both ways with no loss, and a collaborator cannot read secrets or deploy | a major or minor |

Row 1 is done. Row 2 is the biggest change to the core since the stream tier and takes a release of its own.

### What only the owner can do

`om upgrade` to a new release; a VPN client or a second device for any test marked (user); a VPS and a domain for
section 6; a macOS and a Windows machine for section 1; a second machine for sync; signing keys and the platform's own
publishing (package managers).

### Where things are

| Need | Look in |
|---|---|
| the rules of the code, the proof, the checklist for a change | `CLAUDE.md` |
| why om is built this way, the formula, the laws | `docs/DESIGN.md`, `docs/adr/` |
| every case, its status and its exit test | section 10 of this file |
| every refusal, its reason and the way forward | section 10 (I) of this file |
| what to give a chat AI that writes compose files | `docs/COMPOSE-RULES.md` |
| the release steps | `CONTRIBUTING.md`, "Releasing" |

(Section 0 onward is the full record; the paragraph that stood here before 2026-12-14, written on 2026-11-21 about the Python version, is superseded by section 0 and the list above. Items below are ordered by how much they block a release.)

---

## 0. The Go rewrite (2026-11-22): what is verified and what is not

om is now one Go binary. The Python version is no longer in the tree (removed 2026-11-22): it is in this history, its last commit being `9b19235`, and `testdata/e2e/record.sh` checks that commit out into a throwaway git worktree to re-record the end-to-end goldens. Everything below this section was written about the Python version: the live findings and the limits still hold, because the Go program prints and generates the same things. What is new, and open:

1. **First real-engine run: done on Linux with rootless Podman only (2026-11-22).** CI's `integration` job (ubuntu-latest, Podman 5.7.0 with `podman system service`) ran `om core start`, `om start` of a sample workspace, a request through the edge (200 for the workspace's host name, not 200 for a foreign Host) and `om doctor --json`: 31 PASS, 6 WARN, 0 FAIL (warnings expected on a runner: host firewall not applied, boot disabled, no healthcheck in the sample, the sample is not a git repository, address drift after `om start`). Still to run: rootful Podman, Podman with SELinux, macOS and Windows with a VM engine. Not run on the author's machine: a core of the Python version holds ports 20000-20199 there, and the port layout is fixed, so two cores cannot run side by side.
2. **The commands that need an engine are compared with the Python version against a fake engine** (`testdata/e2e/engine.sh`, `internal/cli/e2e_test.go`: about 1,300 lines of output and 1,800 engine calls: start, stop, restart, update, core, logs, shell, rollback, fsck, reload, down, dev, ports, boot, autosync, firewall, previews, sync, doctor, uninstall, an engine that is down). That checks what om asks the engine and what it prints; it cannot check what a real engine answers (the fake is ours). Not in the fake-engine scenario: `om core watch`, `om uninstall --purge`, `om update` against newer registry digests (the fake has no registry), `om scan` with a real scanner. Since 2026-11-22 the real-Podman CI job runs the first three: a workspace stop/start, `om core reload`/`restart`, `om core watch` (15 s), `om core heal` and `om uninstall --purge` (state, settings and program folder gone, no om container left) all pass, and `om update --dry-run` reads the real registries ("0 update(s) available"). The case of a *newer* digest and the update itself run in the CI job `update-flow` against a registry of its own (a local registry:2 with TLS): image one is pinned, another is pushed under the same tag, `om update --dry-run` reports it, `om update` pins it, commits the lock and recreates the container (which then runs the new image), and a second dry run reports none. `om scan` runs with a real scanner in the same job (trivy 0.76.2, pinned by checksum; non-blocking because the vulnerability database comes from the network): it printed `1 critical, 13 high` for the sample's image. Still unrun: `om update` against Docker Hub's or another real registry's changed digest, and `om scan` with grype. The comparison found and fixed three bugs of the port (a /dev/null stdin counted as a terminal, the autosync switch read wrongly so scheduled sync never ran, `rm` missing from the completions).
3. **`om doctor`'s perimeter probes ran live only in that one Linux job** (`om probe …` inside the pinned Alpine image with the binary mounted at `/om`): Edge isolation, Router token, Token not logged, Engine filter, Egress, Project isolation, VPN isolation, Stream ports and Stream isolation all PASS. Unverified: the same on SELinux, and on macOS and Windows, where the clipboard commands of `om add --ai` are untested too (nobody on the project has those machines: the README asks users for a [platform report](https://github.com/Chitakasa/om/issues/new?template=platform_report.yml), an issue template that collects `om doctor` output).
4. **The dashboard container** (Alpine image, `om-dashboard` binary from `<state>/bin`, mounted `:ro,z`) ran in that job: `om_dashboard` was running and the doctor's *Engine filter* confirmed its engine access is read-only (writes get 403). Nobody has fetched the page itself from a browser, and SELinux hosts (the `z` relabel of `<state>/bin`) and macOS/Windows (the `om-linux-<arch>` build the installers make) need a live check.
5. **Coverage:** the library is at 88%, the command layer at 64% and the whole program at 79% of statements (floors in `ci.yml`: 80%, 55%, 70%). The figure merges the unit tests with the end-to-end scenarios, which run the binary with coverage counters (`OM_E2E_COVERDIR`).
6. **Not ported one by one:** the Python unit tests of `securitycmds` (login and secret flows with a mocked engine), `settingscmd`, `exposure` wording and `test_cli.py`'s small cases are covered by the e2e scenario and the golden replays, not by their own Go tests. Their risky inputs (hostile names, labels, snippets, settings) are in `internal/attacks`.
7. **The Python tests are gone with the Python program.** What they checked lives on in Go: the docs, the CI workflows and the installers against the repository in `internal/repocheck` (which also fails if a `.py` file or a Python call returns), the rest in the library tests and the end-to-end scenarios. The Python suite can still be run from the old commit (`git worktree add ../om-python 9b19235`).
8. **Installers:** `install.sh` and `install.ps1` run on a Linux, a macOS and a Windows runner (CI job `installers`, a throwaway HOME): they build the binary with Go; with Go hidden they download it from a local stand-in for the release, check its SHA-256 and install it; with a wrong checksum they refuse and install nothing. The first Windows run found that `install.ps1` did not parse (a UTF-8 em dash read as ANSI by PowerShell 5.1: the file is ASCII now, and a repocheck test keeps it so). The real download URL and the real `SHA256SUMS` were checked by hand on Linux amd64 (2026-12-03). Not covered: the optional steps that need sudo or a terminal (sysctl, firewall, signing key), and any engine on macOS and Windows.
9. **Releases:** `v1.0.0` is published (2026-12-03) and has been published again under the same number with later fixes (`CONTRIBUTING.md`, "Releasing"). Installs from before 2026-12-03's last publication do not see a republished release with `om upgrade`: rerun the install line once.
10. **Several users on one machine** (2026-12-08): shared port records and the shared firewall are covered by unit tests, and a two-user ruleset was loaded by `nft` in a throwaway network namespace. Not yet run with two real users: apply, remove and reboot as each, and check access from the LAN, an allowed VPN device and another one. Linux only.

---

## 1. Release blockers

1. ~~CI has never run~~ — done 2026-11-21: `.github/workflows/ci.yml` (lint, 3 OS,
   `caddy-config`, `firewall-syntax`, and the Podman `integration` job with `om doctor`) is green on `main`.
   Windows needed real fixes (UTF-8 console output) plus POSIX-only tests skipped there. One Windows
   dashboard test (`test_public_scope_restrictions`) was seen failing once on a socket abort and passed on rerun:
   if it recurs, make its socket handling retry.
2. **No run on a real macOS or Windows host.** Unit tests need no engine, so these are unverified
   with Podman machine: the router's unix socket shared between two containers
   inside the VM, per-folder networks, `logging: driver: none`, whether pf / Windows Firewall see
   the *real* source address at the engine's port forwarder (address rules depend on it), and VPN
   device discovery (the route shapes Tailscale uses there). Minimum: `om core start`, a sample
   workspace with `om start`, `om doctor` on each. The full steps are in "Live test plan" below.
3. **Linux beyond Arch + rootless Podman is unverified.**
   - **Rootful engines are refused** (Podman running as root): the core's containers run as container-root with `cap_drop: ALL`, so they cannot write the user-owned state folders (`<state>/data/caddy`), the edge crash-loops and every request hangs; `om core start` refuses a rootful engine and `om doctor` fails it. Supporting it means running the core as the user's uid: it touches the hardened compose file and the router's socket permissions, a design change of its own. The forward-chain address rules (DNAT path) stay `nft -c`-checked only and matter only if rootful support is ever added. **Docker support was removed (2026-11-24):** rootless Docker could not publish the same port on loopback and on the LAN address in CI, and om now runs on Podman only.
   - SELinux (Fedora/RHEL): the named volume `om_router_sock` is shared by two containers with
     different MCS labels; the socket may be denied. AppArmor (Ubuntu) likewise.
   - Coexistence with firewalld / ufw; iptables-only systems (no `nft`).
   - Non-systemd distros: `om boot` timers, `om core heal`, `om firewall log` (reads the journal) and
     the OOM-score lookup (`systemd-run`) have no equivalent there.
4. ~~Personal data in tracked files~~ — done: real addresses and names replaced by example
   values (`100.64.0.x`, `192.168.1.10`, `myhost`). Re-check before each release:
   `git grep -nE '<your real addresses or host name>'`.
5. ~~Git history carries personal data~~ — audited 2026-11-21, accepted: the repository is already public.
   History has the author e-mail on all 172 commits (none in file contents) and a `/home/cyber/` path in two
   old doc commits; addresses and tailnet names in history are placeholders. A regex scan of every added line
   (cloud and chat tokens, private-key headers, age keys, JWTs, `password=` forms) and of every file name ever
   tracked found no secrets; the 64-hex strings are image digests and test vectors. New commits should use the
   GitHub no-reply address. `gitleaks git` over all 178 commits (2026-11-21) found no leaks.
6. ~~The egress proxy's image channel~~ — done: `core/egress/Containerfile` builds Squid 7.6 on the
   pinned Alpine 3.24 (`squid=7.6-r0`), like `om-tools`; `om core start` builds it, the tag is a hash of
   the file. Bump the package pin when Alpine publishes a security update.
7. **The first public release is `1.0.0`** (2026-12-03). Upgrade notes start with it.
8. **Multi-machine sync: run end to end on one machine (2026-12-02), not yet on two.** With a bare repository
   as the remote, a workspace deploying from it on the live core (Arch, rootless Podman, `OM_SIGNED=enforce`)
   and a second clone pushing: the first deploy confirmed its signer; a signed change was pulled and deployed;
   an unsigned commit was refused before pulling; a good change after a broken one deployed; `om autosync on`,
   the scheduled sync (`om sync --scheduled`) and `autosync off` worked. It found a bug, fixed the same day: a
   change whose service did not start left the old container answering the health probe, so `om sync` said
   "healthy" and did not roll back. Still to run: two real machines (or a second user) on one shared remote,
   adding the second machine's key to `.om/allowed_signers`, and `om secrets init` + `rekey` for a second
   recipient.

### Live test plan for macOS and Windows (item 2)

Use a clean machine or user. Engine: Podman (macOS: a running `podman machine`; Windows:
Podman Desktop with compose). Record the OS, engine version and `om version`. Run the steps in
order on each platform; a VM does everything except step 8 (it needs a second device on a real LAN).

1. **Install.** macOS: `curl -fsSL https://github.com/Chitakasa/om/releases/latest/download/install.sh | sh`. Windows
   (PowerShell): `irm https://github.com/Chitakasa/om/releases/latest/download/install.ps1 | iex`, then open a new
   terminal. Pass: no error, `om version` prints.
2. **Core.** `om core start`, `om core status`. Pass: `om_caddy`, `om_router`, `om_egress`, `om_sockguard`
   and `om_dashboard` run (this exercises the router's unix socket shared by two containers in the VM).
3. **Sample workspace.** `mkdir om-live-test; cd om-live-test; om init; om add web; om start; om routes`.
   Pass: the URL answers with the nginx page (if `*.localhost` does not resolve for `curl`, use
   `curl --resolve <host>:80:127.0.0.1 http://<host>/`).
4. **Per-folder networks.** `om add api --project`, `om start`, `om network`. Pass: each folder has its own
   network and the services do not share one.
5. **No-log services.** Put the label `om.log=off` on a service, `om start`, `om logs <svc>`. Pass: it shows
   nothing (`logging: driver: none` works on the VM engines).
6. **Doctor.** `om doctor --json > doctor.json`. Pass: no FAIL; list the warnings and keep the file.
7. **Exposure.** `om exposure`. Pass: it matches reality (private on this machine, nothing on the LAN unless
   a service is public).
8. **Firewall and the real source address** (the riskiest claim: do pf and Windows Firewall see the client's
   address behind the engine's port forwarder?). Make a service public (`om edit web --scope public`) and open
   `http://<LAN address>:8080/` from a second device on the LAN. macOS: `om firewall show`, then
   `om firewall apply` (sudo). Windows: `om firewall show`, then run the generated script from an elevated
   PowerShell (the installer says to; whether `om firewall apply` works there directly is unconfirmed). Add
   `om.net.deny=<second device's address>` to a service, apply again and retry. Pass: that device is blocked
   and this machine is not, and the refusal shows the real source address (macOS: the pf log shown by
   `om firewall log`; Windows: `pfirewall.log`). If every client looks like one internal address, record that:
   address rules cannot work on that engine.
9. **VPN discovery** (if you use one). `om vpn`, `om vpn devices`. Pass: the VPN's interface is listed and
   your other devices appear with names.
10. **Teardown.** `om down`, `om uninstall` (`--purge` to remove state), delete `om-live-test`. Pass: no
    containers left (`podman ps -a`).

Report each step as pass, fail or skipped with the exact output of any failure, plus `doctor.json`; redact
addresses, host names and tokens first. A step that fails goes back into this list as a bug, and the platform
stays marked "not yet verified" in the README until steps 1-8 pass on it.

## 2. Security — open decisions

1. **Local accounts.** The private tier's only identity is optional HTTP Basic auth, and some
   browsers never show its prompt (Zen, including new-tab extension pages). Options: keep Basic auth
   and document the browser limits; add a minimal session login (conflicts with ADR 0003: om builds
   no login system); or rely on OS-user separation (one om per user, `OM_HTTP_PORT`).
2. **Accounts in `wheel` / `adm` / `systemd-journal` read every journal.** om's own logs are now
   content-free, but a service's own output is not unless it carries `om.log=off`. Document it.
3. **The LAN tier is plain HTTP, and LAN source addresses can be borrowed**, so `om.net` rules on LAN
   addresses are weak. Options: HTTPS on public ports with the local CA, LAN tier off by default, or
   documentation only.
4. **The edge cannot see client addresses** (rootless port forwarding hands it one internal address):
   no per-client rate limiting or Basic-auth brute-force throttling at the edge; only the firewall
   sees sources. Investigate source-preserving forwarding, or per-source rate limits in the firewall.
5. **`om_egress` (Squid) is the one hub with a reachable parser** — for every service allowed out.
   Keep it pinned and updated; consider one egress proxy per workspace.
6. **Legacy secrets reader** (`om-v1`/`om-v2`, a hand-rolled keystream) is still there for old
   files. Set a deprecation date, then remove it.
7. **Supply chain:** images are pinned by digest, but upstream signatures (cosign/sigstore) are not
   verified and there is no SBOM; `om-tools` is built locally from a pinned Alpine. The CI itself is hardened
   (2026-11-21): every action is pinned to a full commit SHA with Dependabot keeping the pins current, the token is
   read-only, checkouts keep no credentials, every job has a timeout, and `gitleaks` scans every commit
   (`internal/repocheck` keeps all of that from regressing).
8. **Signed deploys trust a workspace's `.om/allowed_signers` on first use** (TOFU). Say so plainly.
9. **Old logs:** entries written before the log filters (request URLs, a service's own output, the
   edge token in error logs) stay in the system journal until it rotates.

## 3. Known limits to document for users

1. **VPN device discovery** is generic in method (kernel routes + the VPN's own DNS, no product
   tool), not in coverage:

   | VPN | Online devices | Offline devices |
   |---|---|---|
   | Tailscale / Headscale on Linux | yes (one route each) | yes |
   | Tailscale on macOS / Windows | unverified (likely one route for the whole range) | unverified |
   | NetBird | no (routes its whole /16) | no |
   | Plain WireGuard / OpenVPN | only if its DNS has reverse names | same |
   | ZeroTier | recently active only (neighbour cache) | no |
   | Nebula | no (no DNS by default) | no |
   | Tailscale userspace-networking mode | not detected as a VPN (no interface) | — |

2. **Platform matrix.** Linux only: `om core watch`; connection logging and reading it in
   `om firewall log` (macOS logs refusals to `pflog0`, Windows to `pfirewall.log`); the OOM-score fix
   and the forward chain (only needed on Linux). On macOS the pf anchor needs a manual `pf.conf` entry
   to survive reboots (plus `rdr-anchor "om"` for the VPN fallback). Windows Firewall cannot redirect:
   VPN devices outside `OM_VPN_ALLOW` get no answer at the private address there and use `:8080`.
3. **IPv6:** the VPN and LAN tiers bind IPv4 addresses only.
4. **`om logs` shows nothing for `om.log=off` services** (by design).
5. **A dashboard tab fills the edge access log** (about 1,000 entries a day per open tab, from its
   polling). Consider `log_skip` for the dashboard's own API calls.
6. **`om prune` covers the whole engine**, not only om's images: it lists everything no container uses
   and no workspace lock pins, so read the list before `--yes`.
7. **Auto-updates and failed syncs are only noticed through notifications or the log** — no
   dashboard panel shows them yet.
8. **Folders that are not git repositories, or hold more data than git should carry.** A workspace folder may be
   a git repository, a git repository with large ignored directories, or no repository at all; there is no
   switch to turn git off, a folder simply is or is not one (do not `git init` it). What om does, from the code:

   | Command | Git repository | Not a git repository |
   |---|---|---|
   | `start`, `stop`, `restart`, `status`, `logs`, `rename`, `down` | works | works |
   | `backup`, `restore` | files git tracks are code; the rest is data | **everything is data**: the whole folder, large files included, goes into every backup |
   | `sync`, drift in `status` | works | refuses ("not a git repository"); shown as local-only |
   | `preview` | works (a git worktree) | refuses ("Previews need the workspace to be a git repository") |
   | `add --git`, `update` of a git source | works | not applicable (the source is the git repository) |

   Checked on a real engine (2026-12-15, in `testdata/e2e/realengine.sh`): a git repository whose data git ignores and a
   folder with no repository both start, back up (the data folder, a small and a 3 MB file), restore and stop; with
   no repository `om sync` and `om preview` refuse and say why and `om status` says local-only. Built:
   `om.backup=off` (a rebuildable service's volumes and folders left out of backups, listed as left out on purpose),
   and `om setup` no longer says workspaces are git repositories. Still to check: the deploy gate and signed
   generations on a folder with no repository (`om start` runs and says the deploy cannot be signed or rolled back).
9. **Interactive and graphical workloads (a desktop or a streamed session in a container).** Two kinds of image
   fit: a browser desktop (`lscr.io/linuxserver/webtop`, KasmVNC: any PC or Android browser, one HTTP route, low
   effort) and a streaming session (`josh5/steam-headless`, Sunshine and Moonlight: low latency and controller
   support, needs a GPU through `/dev/dri` under rootless Podman). The first is an ordinary web folder for om. The
   second needs UDP ports besides its web page, and om cannot carry them today (checked in the code, 2026-12-14): the
   stream tier is TCP only (HAProxy has no UDP proxy), `ports:` in a compose file is a law, and
   `OM_FIREWALL_EXTRA_UDP` only opens the host firewall. There is no stopgap: joining the host network
   would break om's isolation, so a UDP workload waits for section 9. Test both images on the
   real engine, with the VPN in the loop, and add a shape for each to the script; record the result here.

## 4. Code health

0. **Written 2026-10-24, covered by unit tests with mocks but not yet run live:**
   - `om.update=auto` was run live on 2026-10-28 on a throw-away workspace: signed lock commit, redeploy, failed health check, `git revert`, redeploy of the old image all worked. The success path (health check passes) was not run.
   - The webhook channel (only a mocked POST), the macOS (`osascript`) and Windows (PowerShell toast) desktop channels; on Linux `notify-send` works from a shell, not yet from the timer on a headless machine.
   - `om scan` with a real `grype` (trivy runs in CI's integration job since 2026-11-22; for grype only the parsing of its JSON is tested).
   - `om.mem` / `om.pids` were checked live (the engine reports 64 MB and 50 pids on the running container). `om prune --yes` was not run: it lists every unused image on the engine, other projects' included.
   - The RAM tile's cache-free figure on macOS/Windows: there the engine's figure, which includes file cache, is shown.
1. The Go code is split by job: one package per area under `internal/` (`CLAUDE.md` names each), the command layer in `internal/cli` (`ws.go` is the largest file: start, stop, update and lock), and a layering test (`internal/repocheck`) that keeps libraries from importing the command layer. A function that needs the outside world (a command, the clock, the terminal) takes it from `App` or a field, so tests replace it.
2. Lint is `gofmt` and `go vet` on three OSes (the CI `lint` job); there is no other linter to keep clean.
3. ~~The `integration` job~~ — ran 2026-11-21 (Python version) and is green: Podman, `om core start`, a sample workspace, `om doctor`. Its first run failed on the *Login* check (the runner's other account); the job sets `OM_TRUSTED_USERS`. It builds the Go binary now: read its first run.
4. Compose parsing falls back to regex when the engine is unavailable.
5. The dashboard (`internal/dashboard`) is a small handler set, with every endpoint pinned by a replay of 70 requests recorded from the Python server and by attack tests. The front end (`internal/dashboard/index.html`, ~1,900 lines) was not reviewed in this hardening pass. Unlabelled services get a generic card (the product preset table is gone).
6. The installers (`install.sh`, `install.ps1`) were rewritten for the binary and are checked only for syntax (`bash -n`) and for the `om` commands they run (`internal/repocheck`); nothing runs them. A behavioural test needs a sandbox: `install.sh` looks for an engine and can reach `sudo` (only when a terminal answers), so run it by hand on a throwaway user or VM, once with Go and once without (the download path).
7. Reviewed 2026-11-21 and left as they are: the engine-kind cache (engine kind and the systemd `oom_score_adj` do not change under a running process in practice; revisit only if `om core watch` is seen with a stale value) and the VPN peer DNS scan (only `om vpn` / `om vpn devices` call it, not `om doctor` or `om exposure`; a hub VPN with no answering DNS costs about 8 s there).
8. Parser coverage: the kernel-log, VPN-device and edge-log parsers are tested in `internal/cli` and `internal/netdetect` against recorded Python inputs, including truncated and hostile lines.

Coverage (2026-11-22, Go): the library (every package except `internal/cli`) is at 88% of statements, the command layer at 64% and the whole program at 79%, with CI floors of 80%, 55% and 70%; the end-to-end scenarios that run the binary are counted (section 0). (The Python version was at 73% of `lib/gitops`, with `bin/om` not measured.)

---

## 5. Planned, not started: om collab (live folder sync between developers)

Decided on 2026-11-24 to leave this for a fresh start: it is the biggest change planned, so nothing is built yet. Source: the author's `FOLDER_SYNC_SPEC.md` (not in the repository; ask the author for it before starting).

1. **Design in one line:** a peer-to-peer, offline-first sync of a workspace folder between about 10 developers, with no server or hosting. Every peer is identical; "server" is only a role. Version vectors (never clocks) decide newer against concurrent; content-hash chunks; a conflict keeps both versions as a deterministic `name (conflict-<hash8>).ext` copy. Invariants I1 to I6 in the spec (no data loss, convergence, idempotence, verified chunks, no clock ordering, never clobber an unscanned edit).
2. **Fit with om (agreed adaptation):** a new `internal/collab` package behind om collab init|join|run|status|conflicts|forget|enable|disable; stdlib only (no bbolt, fsnotify or zeroconf: a JSON log index, a polling scan, peers by `--peer` or from `Settings.VPNPeers`); index, trash and room key in `<state>/collab/<ws>/`, only `tmp/` under the workspace's `.om/`; the listener binds loopback and trusted VPN addresses only, with a registry port slot and an `om firewall` rule; opt-in user unit through `internal/sched`, no container, no sudo; refuses root.
3. **Additions the spec lacks:** pause sync when `git` `HEAD` changes branch (a checkout must not be pushed to everyone); `.git/` and `.om/` never synced; conflict copies make the tree dirty, so om collab conflicts lists them and a keep/drop command clears them (`om sync` refuses a dirty tree); an `om doctor` check for listener exposure, a missing firewall rule and stale peers.
4. **Open decisions:** build the simulation harness around milestone M5, not M9 (recommended); whether a review/approval and ownership layer (protected trunk, owners per path, quality gate) comes after v1; character-level co-editing (a CRDT and an editor plugin) is a later phase, not v1; branch name `collab`, and whether to delete it after the merge.
5. **Cost:** about 8 to 10 files in `internal/collab`, CLI wiring (`commands.go`, a new `collab_cmds.go`, `doctor.go`), regenerated reference docs, `GUIDE.md`, `ARCHITECTURE.md`, a new ADR, a `CHANGELOG` entry, and coverage and layering checks that `internal/repocheck` enforces. Known limit to tell users: two people editing the same binary file offline cannot be merged, both versions are kept.

---

## 6. Public domains (`om.domain`, ADR 0007): built 2026-12-01, never run against a real certificate authority

What exists: the `om.domain` label, `OM_DOMAINS`, `om public enable|disable|status`, the `.domain` route files (a site on edge `:8443` with `alt_http_port 8080` / `alt_tlsalpn_port 8443`), the one-owner-per-name rule, and the "Public domains" doctor check. What has not been seen to work: the Caddy syntax in a running edge, and any certificate issued. Caddy is not installed on the author's machine; CI's `caddy-config` job validates the static Caddyfile, but no job renders a `.domain` file.

**Test plan (in this order):**

1. **Caddy accepts the generated site.** Add a `.domain` file to the `caddy-config` job's fixtures (or render one with `routes.RenderDomain`) and run `caddy validate` with the real Caddyfile. Also validate with two workspaces and the `:8443` catch-all present, to prove the sites do not collide.
2. **Staging issuance on a real host.** A VPS with a public IP (so the LAN address is the public one), a domain you own with an A record, ports 80/443 open at the provider. Set the staging CA first (`om config set OM_ACME_CA=staging`, otherwise rate limits bite): `om public enable`, a sample service with `om.domain`, `curl -v https://<name>/`. Expected: a staging certificate, the service's public view, `X-Access-Scope: public`.
3. **Which challenge wins.** Check the edge log: TLS-ALPN-01 on 8443 and HTTP-01 on 8080 must both work behind the host's 80/443 → 8080/8443 mapping; if only one does, drop the other `alt_*` line.
4. **Isolation.** From outside: a foreign Host or SNI on 443 gets nothing (the `:8443` catch-all aborts); `https://<name>/` never reaches a service that is not labelled; `<ws>.<svc>.localhost` and the private ports do not answer on the public address; a request carrying a forged `X-Om-Edge-Token` is still aborted by the router. Add these as `om doctor` probes once they pass by hand (today the check is static: names valid, DNS present).
5. **Lifecycle.** `om public disable` removes the sites and the edge stops answering the name; renewal after 60 days (or force it with a short-lived staging cert); an edge restart keeps the certificates (check that `om_caddy`'s data volume is not wiped by `om core restart`).
6. **Home NAT and IPv6.** Port-forward from a router to a machine whose LAN address is private; confirm it works and that `AAAA` records need the same forward. Not run on rootful Podman, SELinux, macOS or Windows.

### Real-domain trial (runbook for items 2 to 5)

**Needs:** a cheap VPS with a public IPv4 (Linux, a normal user, rootless Podman, om installed from this branch's binary), a domain you own with access to its DNS, and 30 minutes. Use a throwaway subdomain (`trial.example.com`). Run the first attempts against Let's Encrypt's test CA: `om config set OM_ACME_CA=staging` (and `OM_ACME_EMAIL=you@example.com`) before `om public enable`; its certificates are not trusted by browsers (use `curl -k`). Switch to `default` (production, 5 duplicate certificates per name per week) only for the final run.

**0. Prepare**
1. DNS: an `A` record `trial.example.com` → the VPS's public IP (and no `AAAA` unless the host has IPv6 and you want it tested). Wait until `dig +short trial.example.com` from elsewhere shows it.
2. Provider firewall / security group: allow TCP 80 and 443 (and UDP 443 for HTTP/3). On the host: `om firewall apply` (the front door ports are open to every source by default).
3. Root-less low ports: `om doctor` must show **Ports** PASS (a rootless engine may bind 80/443; if not, `sysctl net.ipv4.ip_unprivileged_port_start=80`).
4. `om core start`, then `om doctor`: no FAIL before you begin. Note the LAN address om detected (`om doctor`, *LAN tier*): it must be the public IP, otherwise the engine does not publish 80/443 where the internet arrives.

**1. Serve one service**
1. In a scratch workspace: `om add site --image nginx:alpine --port 80`, then add the label `om.domain=trial.example.com` to its compose file (`om edit site --label om.domain=trial.example.com`).
2. `om public enable`. Expected: `✓ Public domains on.`, and `om public status` lists `trial.example.com`.
3. `om doctor`: *Public domains* PASS (WARN "no DNS record yet" means step 0.1 is not finished).

**2. Check what the outside sees** (from a machine that is not the VPS, not on its LAN or VPN)
| # | Command | Expected |
|---|---|---|
| a | `curl -sv https://trial.example.com/ 2>&1 \| grep -E 'issuer\|subject\|HTTP/'` | A Let's Encrypt certificate for the name (the first request may take a few seconds while it is issued), `HTTP/2 200`, nginx's page |
| b | `curl -sI https://trial.example.com/ \| grep -i 'x-access-scope\|strict-transport'` | the public scope reaches the service as designed; no `X-Om-Edge-Token` anywhere |
| c | `curl -sk --resolve evil.example:443:<ip> https://evil.example/` and `curl -sk https://<ip>/` | no content: connection closed / aborted (the `:8443` catch-all) |
| d | `curl -s http://<ip>/` and `curl -s http://trial.example.com/` | nothing useful (no redirect to HTTPS is a known gap) |
| e | `curl -s --connect-timeout 5 http://<ip>:20000/`, `:21000`, `:22000` | closed (own ports are loopback/VPN/LAN-tier only; check `om firewall` if one answers) |
| f | `curl -s -H 'X-Om-Edge-Token: 0000000000000000000000000000000000000000000000000000000000000000' https://trial.example.com/` | the same page as without it: the edge replaces the header, the router never sees a client token |
| g | `curl -s https://trial.example.com/dashboard/` and `/api/` | the dashboard's public view only, no private data (`X-Access-Scope: public`) |

**3. Logs and privacy:** `podman logs om_caddy 2>&1 | tail -20` must show the issuance (`certificate obtained successfully`) and access entries without URL, headers or client address; `om firewall log` shows the connection with its real source address.

**4. Lifecycle**
1. `om public disable`; repeat 2a: the name no longer answers (connection closed), `om public status` says `no domain is served`, no `.domain` file is left in `<state>/routes/`.
2. `om public enable` again: the same certificate is reused (no new issuance in the log), proving the data volume survives.
3. `om core restart`; repeat 2a: still served, certificate kept.
4. Optional, 60 days later or by hand: renewal (`podman logs om_caddy | grep -i renew`).

**5. Record the result:** per row of 2: pass/fail with the output; the Podman version, the VPS image, whether the LAN address was the public IP, and whether TLS-ALPN-01 or HTTP-01 was used (the issuance log line says which). Then update this section: tick what passed, and for anything that failed open an issue with the log. If the issuance fails with a connection error from the CA, the likeliest cause is the `alt_http_port` / `alt_tlsalpn_port` pair: try one at a time (edit `RenderDomain`).

**Third trial, behind a tunnel (`om.domain.tls=external`):** on a machine without a reachable address, run a tunnel client on the host pointed at `http://<LAN address>:80` with the public name; label the service `om.domain=<name>` and `om.domain.tls=external`, `om public enable`. Expected: the name answers through the tunnel with the service's public view; `curl -H 'Host: <name>' http://<LAN address>/` works from the LAN, `curl -H 'Host: <name>' http://127.0.0.1/` does not (private tier); no certificate is requested (the edge log has no ACME line for the name). Check that the client can reach the LAN address from where it runs (a container on a bridge network may not).

**Second trial, behind home NAT:** same steps with the router forwarding TCP 80/443 (and UDP 443) to the machine's LAN address; the A record points at the router's public IP. Expect failure behind CGNAT (the ISP does not give a public address): that case is the tunnel work in *Known gaps*.

**Known gaps to decide or build:** no DNS-01 setting (wildcards impossible); no rate limit or body limit on a domain; the real client address is not passed to the service (the edge sees one internal address; no header is added because it would carry that address for every visitor: 2026-12-01, Podman 6.2.1 with pasta on the author's machine, a default-network container published on loopback, the LAN and a VPN address and reached from the same host saw 192.168.1.2, 169.254.1.2 and 100.117.253.5, so what a container sees depends on the path; the case that matters, a *remote* client reaching a container on `om_core_net` (a bridge network), could not be tried without a second machine. To settle it: from another host `curl` an `om_core_net` container that answers `{remote_host}`; if it prints the client's address, an `X-Forwarded-For` from the edge becomes safe to build); `om.net.deny` is not applied to domain traffic; a name behind a tunnel (`om.domain.tls=external`, built 2026-12-01) has never been tried with a real tunnel client: see the second trial above; `dashboard.port` is used as for every route, with no check that the service answers; HTTP→HTTPS redirect is off (`auto_https disable_redirects`), so `http://<name>/` gets nothing.

---

## 7. After 1.0, not started: a sandbox mode for `om preview`

Design recorded 2026-12-03; build it only after the release, when someone needs to run a branch they do not trust
(a pull request, an AI agent's work). `om preview <branch> --sandbox`, a flag on an existing command:

- **The repository cannot loosen anything:** `om.policy.allow`, `om.egress` and `om.link` are ignored, so running
  containers get no outbound access.
- **This machine only:** no VPN, LAN or public-domain route. **No secrets** are decrypted.
- **Fixed ceilings** for memory, processes and CPU that labels cannot raise.
- **The mode is recorded in om's state,** never in the repository, so a restart or `om core heal` cannot drop it.
- **Checked** by a hostile compose file in `internal/attacks` and a live run showing that the running container
  reaches neither the internet, the LAN nor another workspace.
- **Limits to state:** containers share the kernel (not VM-grade isolation); image builds can reach the network, so
  the first version refuses services that need a build.

---

## 8. One-binary install (built 2026-12-03)

om is one file with `om setup`, one-line installers and a self-replacing `om upgrade`. `1.0.0` was published and run on
2026-12-03 (Arch, rootless Podman): the published installer in an isolated folder (checksum, `om upgrade` says up to
date), then the author's `~/.om` install moved to a system-wide `/usr/local/bin/om`: the core started from
`<state>/program`, the boot units name the new binary and `om doctor` showed no FAIL. Not yet run: start at boot after a
reboot of that install, `om upgrade` to a newer release, `om setup` and `om upgrade` on macOS and Windows (including
the download of the dashboard's Linux build), `pacman -U` of `om-git`, and two users on one machine. A release's `SHA256SUMS` catches a damaged download, not a compromised
release: signed releases are open. Publishing to package managers is the author's step.

`om rename` on a running workspace was verified live on 2026-12-03 (signed deploys enforced: volume data and owner,
port slot, trusted signers and the generation chain carried over).

## 9. UDP built, TCP lists left: every protocol a router can carry (`om.udp`, lists, ranges)

Any workload that talks over UDP, or needs several ports, cannot be reached through om today: remote play and game
streaming, voice and video calls, DNS or VPN endpoints, media servers, QUIC. The cause is om's design, not a bug: the
edge routes HTTP, the stream tier routes TCP one container port per service (`om.tcp`, optionally a fixed host port
with `om.tcp.port`, from 200 slots at `OM_STREAM_PORT_BASE`), and the `ports` law stops a compose file from publishing
host ports itself. Opening more TCP ports is not the answer; om must open exactly what a service asks for, on private
addresses, and close it when the service goes.

Coverage, stated so nobody expects more than it gives:

| Protocol | Today | After this item |
|---|---|---|
| HTTP, HTTPS, WebSocket, streaming responses | yes (Caddy) | yes |
| gRPC, HTTP/3 to a service | not tested by om (HTTP/3 only for om's own edge) | a real-engine check, then documented |
| Raw TCP | yes, one port per service | several ports, ranges, fixed numbers |
| UDP | no | yes |
| The same number on TCP and UDP | no | yes |
| Fixed port numbers a client cannot change | TCP only | TCP and UDP; refused with the owner named when taken |
| Multicast, broadcast, LAN discovery, SCTP, ICMP | no | no: they cannot cross a proxy or a VPN; the docs say so and the client types the address |
| Host network | refused (policy) | still refused |

Use, once built: put `om.udp=47998-48000` and `om.tcp=47989` (lists and ranges allowed) in the service's labels, run
`om start`; `om status` prints the address a client types. Nothing else is configured.

Decide first (each answer goes in ADR 0012):

1. The UDP router: HAProxy cannot proxy UDP and om has no daemon, so it is a core container (candidate: nginx
   stream), as one container or as an edge and a router like the TCP tier. Measure latency, idle timeout, memory and
   restart behaviour before choosing.
2. One label shape for TCP and UDP (lists, ranges, `host:container` pairs), strict and fail closed like `om.tcp`.
3. Previews: their own slots, or a refusal when the workspace asks for fixed numbers.
4. Scope: private (VPN and LAN addresses) by default; `public` stays an explicit opt-in, as for `om.tcp`.

Build: label parsing and validation; config generation; allocation across workspaces from a block
(`OM_UDP_PORT_BASE`); `om firewall` opens exactly these ports and closes them when the service goes; `om status`,
the dashboard and an `om doctor` probe show and check them; the `ports` law is unchanged.

Prove (CLAUDE.md's checklist, all of it): the commands' classes in `proofClass` and the proof tests at every call
point, with the silent engine and with pairs; the row in ADR 0011's table; hand-edited goldens for the new core
containers (deliberate behaviour change, listed in CLAUDE.md); real-engine shapes that send and receive a datagram
through the router, use TCP and UDP on one number, a range and a fixed port, collide two workspaces, preview, and
leave nothing behind after stop, down, rename and deinit; and one run with a VPN client in the loop (the user's side).
The refusals (a taken port, a port outside the block, a service on the host network) each say why and what to change.

Document: this section's table in the user docs, `OM_UDP_PORT_BASE` in SETTINGS.md, CHANGELOG, and a generic example
(a remote desktop, a streamed session), never shaped around one product. It ships as its own release.

## 10. The checklist: a PC that is a server and a workstation at once, for any developer

The aim: one machine serves workloads (for itself, for a VPN, for the public) while its owner keeps using it for
ordinary work and for every development tool, and later works with other developers on it. This section lists what
that needs, by category, with where each stands. It is a map, not a promise of perfection: nobody can show that no case
is missing, so what it promises is a method that makes missing cases visible and closes each one only with proof.

Legend: **built** (proven on the fake engine and on a real one), **partly** (built, with the gap named), **planned**
(a design is written here or in an ADR), **open** (a question to decide first), **unverified** (believed to work,
never tried), **no** (will not be built, with the reason).

### The closed model: why every case has a place

Every case is a combination of four things, and each of the four is a finite list: **what is used** (a resource of
the machine), **what is done** (a step of a workload's life), **who is involved** (an actor), and **what goes wrong**
(a failure). Two are closed by tests that already exist: every command is in the proof
(`TestEveryCommandIsInTheProof`) and every failure point of every command is injected (ADR 0011). The other two are
the lists below; `TestTheChecklistHasAPlaceForEveryCase` fails when a row has no status or no covering section.

| Resource | Covered by |
|---|---|
| Processor time | B |
| Graphics processor | A, B |
| Memory | B |
| Storage: files, volumes, backups, logs | A, B, H |
| Network in: web (HTTP, WebSocket, gRPC) | A, E |
| Network in: TCP | A, E |
| Network in: UDP | A, E |
| Network in: other IP protocols, multicast, broadcast, ICMP | E |
| Network out | F |
| Devices: USB, serial, audio, input | A |
| Display and graphical sessions | A |
| Time: schedules, clocks, jumps | A, B, H |
| Power: sleep, battery, heat | B |
| Identity and secrets | C, D, F |
| Other processes, users and sockets on the host | C, F, H |
| Software supply: images, packages, builds | C, F |
| The platform itself: operating system, engine, hardware | G |

| Actor | Covered by |
|---|---|
| The owner at the keyboard | B, C |
| The owner's tools: editors, scripts, AI assistants | C |
| A collaborator | D |
| A peer on the LAN | E, F |
| A peer on the VPN | E, F |
| The public internet | E, F |
| Another account on the machine | F, H |
| The workload itself (a container that misbehaves) | A, F |
| The supply chain | F |
| om itself failing half-way | F, H |
| The platform failing: crash, reboot, full disk, no network | G, H |

A case that fits no row means the list is missing a value: that is not a failure of the method but its defined
event. The value is added with its rows and its test the same day, before the case is called handled.

### How a category is closed, and how new cases enter

Every capability om gives is one category with the same parts (CLAUDE.md's checklist is the same list): a way to ask
for it (a label or a command), a policy (a law, which nothing waives, or a rule a user may waive in
`om.policy.allow`), the code that provides it, a class in `proofClass` and the proof at every call point, a shape in
`testdata/e2e/realshapes/` run on a real engine, and a row in the docs. A category is **closed** only when its exit
test below passes on a real engine; until then it stays in this table.

A case found later (a bug in use, a compose file om broke, a request nobody listed) is added here the same day, with
its category, then given its test before the fix is called done. Nothing is dropped because it is unusual: a service
that cannot work under om's laws is either refused with the reason and the way out, or the law is shown to forbid
something legitimate and is changed (a law forbids only what is never legitimate).

### A. Workload kinds: what can run

| Case | Status | Exit test |
|---|---|---|
| Web apps, several folders, one workspace | built | the 26-shape real-engine run |
| Raw TCP, one port per service (ADR 0005) | partly: one port, no ranges | section 9 |
| UDP, several ports, ranges, fixed numbers | planned (section 9) | a datagram through the router on a real engine, with a VPN client |
| Graphical sessions: a browser desktop, a streamed session | unverified (section 3, item 9) | both run on a real engine; the second needs section 9 |
| GPU use by a container (compute, rendering, video) | open: device access under rootless Podman, and a rule for it that does not weaken `privileged` | a workload that uses the GPU, a refusal when the host has none |
| Host devices (serial, USB, audio, input) | open: needs a narrow, per-device rule, never `privileged` | one device, named in a label, visible to one service only |
| Large data, folders that are not git (section 3, item 8) | built (2026-12-15); the signed-deploy gate without a repository is unchecked | the real-engine script's two cases, `om.backup=off` |
| Databases and stateful services with consistent backups (ADR 0009) | built | restore twice, in the script |
| Scheduled and one-off jobs | built (`om schedule`, init jobs) | the script's init job; schedules at every call point |
| Build and test runners (CI on the machine itself) | unverified | a runner service that builds an image and cleans up |
| Virtual machines, other operating systems as guests | no: om orchestrates containers; a VM is a container's job to host | the docs say so |

### B. Coexistence: the machine stays usable for normal work

| Case | Status | Exit test |
|---|---|---|
| Memory, process and CPU limits per service (`om.mem`, `om.pids`, `om.cpus`) | built | limits shown by the engine, in the script |
| The desktop wins under pressure (OOM score, Linux) | built on Linux | the user's session survives a memory-hungry workload |
| CPU and disk priority for server workloads, so the desktop stays smooth | open: weights and idle classes | a stress workload while a desktop benchmark stays within a stated loss |
| Network fairness (a download must not ruin a video call) | open | bandwidth limits per workspace, measured |
| Suspend, lid close, battery, wake, clock jump | unverified | suspend and resume with workspaces running: all healthy, no stale facts |
| Host ports taken by the owner's own dev servers | built (port blocks, checks) | a taken port is named with its owner |
| Disk guard: images, volumes, backups, logs cannot fill the disk unnoticed | partly (`om prune`, backup rotation) | a warning before the disk is full, tested |
| GPU shared between the desktop and containers | open (with GPU above) | both use it at once |
| A pause for heavy workspaces while the owner works (and back) | open | one command each way, nothing lost, nothing left half-stopped |

### C. Developer tools: any tool a developer uses must work, not only be allowed

| Case | Status | Exit test |
|---|---|---|
| Hot reload from the host's files into a container (bind mounts, file-watch events) | unverified | edit a file, see it in the running service within a second |
| Attach a debugger or an IDE to a container | unverified (needs the TCP tier, section 9 for ranges) | attach, break, step, on a real engine |
| Dev containers (a repository's own definition of its environment) | open: decide whether to read them or to document the equivalent | one real repository, started from its own definition |
| Toolchains and caches in volumes (package, build, model caches) | partly: volumes work; cache sharing between workspaces is not designed | a rebuild after `down` reuses the cache |
| Programs that expect a Docker-style socket | partly: a socket guard exists in the core | a known tool works through it, and what it may not do is refused |
| Local TLS and names for development | partly: a local CA exists; wildcard names per service are not designed | a service at a stable name over HTTPS with no browser warning |
| Package registries, mirrors, a forge, a CI service as workloads | unverified | each runs as an ordinary workspace |
| Reviewing a branch in its own environment (`om preview`) | built (needs git; section 3, item 8) | the script's preview |
| Secrets for development (`om secrets`) | built | rekey with a second recipient (still to run) |
| Reproducing a problem: `om logs`, shell into a service, a copy of the data | partly | each documented, each at every call point |

### D. Working with others (section 5, om collab, and multi-machine sync)

| Case | Status | Exit test |
|---|---|---|
| Two machines on one repository, signed deploys (item 8 of section 1) | partly: one machine only | two real machines or a second user |
| Live folder sync between developers (section 5) | planned, not started | two machines, edits both ways, a conflict that loses nothing |
| Who may do what: owner, collaborator, read-only | open (section 2, item 1: local accounts, ADR 0003) | a collaborator cannot read secrets or deploy |
| A shared environment on the VPN (the same preview for a reviewer) | partly: previews exist; reviewer access is the VPN's | a reviewer opens a preview, sees only that |
| Trust in a collaborator's key (TOFU today, section 2, item 8) | open | adding and removing a signer, tested both ways |
| Working while the other machine is off | open | sync resumes with no loss after days offline |

### E. Reach: who can connect, and how

| Case | Status | Exit test |
|---|---|---|
| Private tiers: loopback, LAN, VPN | built; VPN coverage varies (section 3, item 1) | the VPN table filled for every VPN listed |
| Public names with certificates (ADR 0007) | partly: never run against a real authority (section 6) | the runbook in section 6, recorded |
| Behind home routers and CGNAT (no inbound ports) | open: an outbound tunnel as an option | a public name reached with no router change |
| IPv6 | open (section 3, item 3) | a service reached over IPv6 on each tier |
| Raw TCP and UDP for any workload | partly / planned (section 9) | see A |
| Redirect from HTTP to HTTPS on public names | open (section 6, row d) | a plain request is redirected |
| Real client addresses at the edge, for limits and logs | open (section 2, item 4) | a per-source limit that works |
| Multicast, broadcast, LAN discovery, SCTP, ICMP | no: they cannot cross a proxy or a VPN; the docs say so | the docs row |

### F. Security: a threat list, each with its control and its proof

"Best security" is shown, not claimed: for every attacker below, the control, where it is proven, and what is still
open. A new threat is added the day it is thought of.

| Attacker or failure | Control today | Open |
|---|---|---|
| A scanner on the internet | one front door, closed ports, public scope opt-in, firewall rules, no edge token to clients | rate limits need real client addresses (section 2, item 4); the HTTP redirect |
| A neighbour on the LAN | LAN tier is opt-in per service | plain HTTP and borrowable addresses (section 2, item 3) |
| A peer on the VPN | per-service scope and `om.net` rules | accounts (section 2, item 1) |
| A hostile image | rootless, laws (`privileged`, `ports`, host namespaces refused by default), egress proxy, `om scan` | upstream signatures and an SBOM (section 2, item 7) |
| A hostile or careless compose file (written by an AI, or pulled from git) | the laws and rules, the deploy gate, signed deploys | none known; every escape found is a new case here |
| A service that goes out to the internet | egress proxy and its learn mode | one egress proxy per workspace (section 2, item 5) |
| Another account on the machine | per-user state, rootless | journals readable by some groups (section 2, item 2) |
| A stolen or lost disk or backup | secrets are encrypted at rest | whether backups are encrypted, and off-machine copies: decide and test |
| A compromised developer dependency | the laws apply to what it starts; the egress proxy limits what it sends | build-time isolation of untrusted builds (see the preview sandbox, section 7) |
| om itself failing half-way | the formula and the proof of six promises (ADR 0010, 0011) | each failure found in use is added to the proof |
| Panic button | `om public disable`, `om firewall` | one command that closes everything exposed and says what it closed: check and add |
| An audit trail (what changed, when, by whom) | signed generations | a readable history command: planned |

A threat model document (who, what they want, what stops them) is written before 2.0 and kept next to this table.

### G. Platforms

| Case | Status | Exit test |
|---|---|---|
| Linux, rootless Podman (Arch) | built | the real-engine script |
| Other distributions, SELinux, AppArmor, firewalld, non-systemd (section 1, item 3) | unverified | the script on each |
| Rootful engines | no (refused, with the reason) | the refusal's test |
| macOS, Windows (section 1, item 2) | unverified | the live test plan |
| Other CPU architectures | unverified | the script on one |

### H. Operating a server

| Case | Status | Exit test |
|---|---|---|
| Upgrade with rollback (`om upgrade`, generations) | built | an upgrade that fails half-way leaves the old version running |
| Backups and a restore drill | built | restore twice; off-machine copy: open |
| Alerts (desktop, webhook) | partly: never run live (section 4, item 0) | each channel fires on a real failure |
| Self-healing after reboot and crash (`om boot`, `om core heal`) | built on systemd | reboot with workspaces running; a killed core container |
| Moving a workspace to another machine | open | export, import, same data, same state |
| Several users on one machine | unverified (section 8) | two accounts, two cores, no interference |
| Watching what is happening (status, logs, dashboard) | built | the dashboard shows what the CLI shows |

### I. Refusals on purpose: every rule om enforces, with its reason and the way forward

A bug in om is forgiven when it is found and fixed. A refusal written into the code is not a bug, so it must justify
itself: each one below says why it exists and what a user does instead, and a refusal with no way forward is a defect in
the design, to be fixed before the release that claims to cover that case. A test fails when a law or a rule exists in
the code without a row here (`policy.Laws`, `policy.Waivable`), or when a row has no reason or no way forward.

| Refusal | Why | The way forward |
|---|---|---|
| `privileged` (law) | root on the host from inside the container | ask for only what is needed: `caps` for one capability, `devices` for one device |
| `ports` (law) | a published host port skips the front door, the scope and the firewall | web names by label; raw TCP with `om.tcp`; UDP and ranges with `om.udp` (section 9, planned) |
| `core-names` (law) | the names starting `om_` belong to the core containers | any other `container_name`, or none |
| `om-state` (law) | an engine socket or om's own folders hand over every workspace | none needed by a workload; tools that need an engine socket use the core's socket guard (section C) |
| `host-namespace` | the container shares the host's network, processes or hostname and loses its isolation | waive for one service in a signed, reviewed `om.policy.allow`; a UDP workload does not need it once section 9 is built |
| `caps` | a capability beyond the engine's default set | waive for the one service that needs it, by name |
| `devices` | a host device handed to a container | waive for one service; a narrow per-device rule is planned (section A) |
| `unconfined` | switches off seccomp, AppArmor or SELinux for a container | waive for one service, with the reason in a comment |
| `mounts` | a sensitive host folder (home dot-folders, system paths, removable media) inside a container | mount a narrower sub-folder, read-only, or waive for one service |
| `networks` | joining another stack's network breaks the workspace's boundary | put both services in one workspace, or waive for one service |
| `egress`, `egress-caps` | direct internet access with raw-socket power would bypass the egress proxy | list the hosts with `om.egress`, or `om.egress=learn` with a comment saying why |
| Raw ports beyond one TCP port per service | the stream tier routes TCP only, one port per service (ADR 0005) | section 9 builds lists, ranges and UDP |
| More than 200 stream ports in one core | the stream block is `OM_STREAM_PORT_BASE` plus 200 slots | a slot is freed when its service is removed; section 9 sizes the block to what is needed |
| `om sync` on a folder that is not a git repository, and no signed deploy or rollback there | signatures and rollback are built on git commits | the folder runs as local-only with a plain notice; it is backed up as data; `git init` is the user's choice, never om's |
| A rootful engine | om's isolation rests on rootless | use rootless Podman |

### What this checklist promises, and what it does not

It promises, and a test enforces, that **no case is unplaced**: every resource, every step of a workload's life, every
actor and every failure point has a row or a proof, and every row has a status. It promises that nothing is marked
built without a real-engine run, that a case found later is added and tested the same day (a case that fits no row
adds a row), and that a release says which rows are still open. For security it promises that every actor has a named
control or a named, accepted open item, never silence.

It does not promise that every row is built (a row can be open or no, with its reason), that no bug is left, or that
the machine cannot be attacked. The proof shows how om answers every fault it can inject; the real engine shows how it
treats the compose files tried; each new failure becomes a new row and a new test.
