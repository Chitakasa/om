# Changelog

## 1.0.0 — 2026-12-03

The first published release. The core has run for real on Linux (Arch, rootless Podman), also from the published single
binary installed system-wide; macOS, Windows, other Linux setups, two-machine sync and public domains against a real
certificate authority are not verified yet (docs/REMAINING.md). `v1.0.0` has been published again since, with later
fixes; `om version` names the commit. An install from before these fixes is replaced by rerunning the install line.

### Core lifecycle recovery and watch coordination (2026-12-28)
- `om core start`, `restart`, `stop`, `update`, `heal`, and edge recreate now coordinate via `$OM_STATE_DIR/core.lock`
  so `om core watch` and `om core heal` never race with an in-progress recreate.
- `om core watch` and `ReviveZombies` skip containers renamed by compose for replacement (`<hash>_<name>`), and
  `om core start` removes orphaned hash-prefixed core replacement containers left by aborted recreates before
  running `compose up`.
- When `compose up` itself fails, `om core start` skips attaching the router to avoid burying the real compose/bind
  failure under `no such container` errors, and `om core heal` includes the failure reason in its log/notification.
- Candidate LAN/VPN bind addresses are re-verified right before writing `ports.yml` (and in `portsDrift` so heal does
  not loop on a vanished static IP), and `om core start` retries once after re-detecting addresses when compose fails
  with `cannot assign requested address`.
- Before `podman-restart.service` runs at login (`--at login`), `om core heal` re-decrypts missing ephemeral secret
  files referenced by `<state>/secrets/overrides/*.yml`, caps `podman-restart.service` retries at 3, and reports
  missing `om-secrets` mounts clearly.
- Later fixes (2026-12-29): `om routes` reads `OM_PRIVATE_PORT_BASE` / `OM_PUBLIC_PORT_BASE` directly from settings;
  `om check` no longer flags `*_SECRETFILE=/run/secrets/...` as plaintext secrets; `om exposure` reports direct
  egress via external non-internal networks; `om doctor` checks explicit health statuses and notes sidecars sharing a
  monitored container's network namespace; `om check` reconciles `om.policy.allow` / `om.policy.seen` wording with
  `om start`.

### UDP services: `om.udp` (2026-12-15)
- A service can publish UDP ports with `om.udp=<spec>`: one port, a list, a range or `container:host` pairs, from a block
  of 200 at `OM_UDP_PORT_BASE` (default 22200-22399) or fixed. Two core containers carry them (`om_udp_edge` and
  `om_udp_router`, the om binary as a relay); nothing is published until a service asks.
- `om.tcp` takes the same lists, ranges and `container:host` pairs (a single number and `om.tcp.port` are unchanged);
  `om status` shows a service's further ports. A preview refuses a fixed datagram port number.
- **Private TCP and UDP ports are no longer bound on the LAN address.** The default stream block (22000-22199) used to be
  published on the LAN too and was closed to it only by `om firewall`, so on a machine without the firewall applied a
  private `om.tcp` service was reachable from the LAN. Both default blocks are now bound on loopback and the VPN; a
  public service's port is bound on the LAN by itself. After upgrading run `om core restart` once.
- `om rename` keeps a service's UDP port numbers.
- Second accounts no longer collide on UDP ports: `om` probes UDP ports (the `OM_UDP_PORT_BASE` block, fixed `om.udp`
  ports and the HTTPS/QUIC port) when checking for taken or free ports, moves only an unset `OM_UDP_PORT_BASE` (keeping
  an account configured before UDP on its existing ports, e.g. `25400` after `OM_STREAM_PORT_BASE=25000`), and names
  `OM_UDP_PORT_BASE=25400` in the `address already in use` hint.
- `om deinit` looked at the engine's "network removed" answer only by its exit code; it now reads the network list, names
  a network that stayed and says when it cannot confirm (found by the proof's silent engine).
- `om firewall` opens the datagram ports by scope (VPN addresses for the default block, every address for a public
  service), `om.net` and `OM_VPN_ALLOW` apply to them, and `om doctor` gains *UDP firewall* and *UDP isolation* while
  the tier is in use. Not for multicast, broadcast, LAN discovery, SCTP or ICMP. See docs/GUIDE.md and ADR 0012.

### Folders that are not git, and large data (2026-12-15)
- `om.backup=off` on a service leaves its volumes and data folders out of every backup and says so in the list of what
  a backup does not hold (a rebuildable cache, a large download).
- `om status` says when a workspace is local-only (not a git repository): no signed deploys, rollback or sync, and
  backups hold everything. `om setup` no longer says that workspaces are git repositories.
- The real-engine script runs a git repository whose data git ignores and a folder with no repository: start, backup,
  restore of a small and a large file, the refusals of `om sync` and `om preview`, and stop.

### Found with 26 compose shapes on a real engine (2026-12-13)
- A preview of a workspace with a `./data` volume was refused by the `om-state` law, because previews live in om's state
  folder: the preview's own folders are now the workspace's, not om's state.
- Two folders with a service of the same name (every stack has a `db`) share one compose project, so starting the second
  replaced the first folder's container while om said "running": om now refuses the later folder, says which names clash
  and starts nothing. A web folder with no container named `<workspace>_<folder>` (where the edge routes to) is started
  with a warning that nothing can reach it.
- `om preview rm`, pruning a folder that is gone and `om network harden` left the stream router on the networks they
  removed, so the networks stayed for ever: all three disconnect it now.
- `om stop` and `om preview rm` counted other folders' services when they looked after a `compose down`; a backup whose
  helper wrote nothing says so, and restarts the stopped services once more if the engine hiccups.
- A stored egress address that no longer fits the folder's network (the engine gives a recreated network a new subnet)
  made compose refuse the start with "requested static ip … not in any subnet": om now replaces it. Found in a real
  workspace.
- After every start the edge could not reach a service with a fixed egress address for about ten seconds, although om
  said it was live: the new container had the old address and a new hardware address, and the router kept the old
  one. The fixed address now comes with a fixed hardware address.
- `testdata/e2e/realengine.sh` repeats this check (CLAUDE.md says when).

### Nothing left open in the proof (2026-12-13)
- `om stop`, `down`, `deinit`, `uninstall`, `core stop` and `preview rm` look at what runs after a `compose down` that said
  it worked, and say "was not stopped" when it did nothing; `om restore` reads the data back and compares it with the
  archive before it says "restored"; `om network harden` treats an answer it cannot read as unknown and changes nothing.
- The commands that change the machine say so when the scheduler or the host refuses, and exit 1: `om autosync on` no
  longer switches on without a timer behind it, `om boot enable|disable`, `om schedule on|off`, `om backup schedule
  daily|off`, `om firewall apply|remove` and `om uninstall` print ✗ and exit 1 (a job the scheduler would not let go of
  keeps its files, so the next try finds it; `uninstall` removes nothing else then); the watcher that did not start is
  said.
- `om secrets` no longer stores an empty "encrypted" secret when the tools image answers nothing.
- The proof now covers every command, also with two faults together, an engine that answers nothing, and the commands that
  change the machine (`docs/adr/0011-the-proof.md`); `rollback`, `restore` and `update` are proved idempotent.

### Found on a real engine (2026-12-13)
- A failed `om core stop` no longer leaves the "stopped on purpose" mark behind: the core still ran, and `om core heal`
  ignored a dead container until the next `om core start`.
- A second core (`OM_CORE_PREFIX`) no longer rewrites the machine's scheduled jobs to point at its own `om`.

### Every command is in the proof (2026-12-13)
- `om preview rm` keeps the preview and says so when its containers could not be stopped, instead of deleting the
  worktree under a running container.
- The proof covers `restart <service>`, `dev`, `lock`, `prune`, `public`, `auth`, `add`, `egress --apply`, `preview` and more,
  and a test fails for a command that is not classed in `docs/adr/0011-the-proof.md`. The commands that change the host,
  not the engine (`autosync`, `boot`, `schedule`, `firewall`, `setup`, `upgrade`, `uninstall`, `script`, `run`) and `secrets` are
  named there as not covered.

### More of the proof: the core and the workspace commands (2026-12-13)
- `om core stop`, `om stop --all`, `om down` and `om uninstall` say "was not stopped" and exit 1 when `compose down` fails;
  `uninstall` then removes nothing.
- `om core reload`, `om reload` exit 1 when the edge did not take the routes or the stream config did not validate, and
  `om start` ends with a warning instead of "✓ live" in those cases, and when it could not confirm a service runs.
- `om core heal` exits 1 when the core did not restart (a timer then shows the unit as failed).
- `om disable` keeps the service enabled when it could not stop it; `om remove` keeps the folder when it could not stop
  the service; `om network harden` changes nothing when the engine cannot read the network; `om rename` exits 1 when what
  was running did not start again.
- The proof now covers the core commands and the workspace commands (`docs/adr/0011-the-proof.md`), with two faults
  together far apart and with an engine that answers nothing.

### A network that exists is not a failure (2026-12-12)
- When the engine was busy for one call, om could print "Could not attach to <workspace>_net" for a network that was there:
  its check failed once and the create then said it exists. That answer now counts as success.

### The core says so before it restarts (2026-12-12)
- When a newly installed om finds that the core's program files changed, it now prints "⚠ This om changed the core's
  program files: restarting the core now" before it recreates the core, not only "restarted the core" after. Your
  services keep running; their addresses pause for a few seconds.
- The same for a restart that compose decides on from this om's settings: a dry run names the containers it would recreate
  before it does (when the compose in use has no dry run, it stays silent). `om upgrade` now says that the next om
  command may restart the core, and that `om core restart` does it now.
- A second core (`OM_CORE_PREFIX`) is now its own compose project (`<prefix>_core`). Before, it shared the project `core`
  with the first core, and its `om core start` stopped and removed the first core's containers. Found on a real engine;
  the first core keeps its project name, so nothing is orphaned by the upgrade.

### The proof: the engine is broken at every call a command makes (2026-12-12)
- `docs/adr/0011-the-proof.md` states six promises (honest, scoped, evidence, gated, idempotent, reversible) and checks
  them for `start`, `stop` and the commands that only read, by breaking a stand-in engine at each call
  (`OM_PROOF=1 go test ./internal/cli -run TestProof`), and the same for `sync`, `rollback`, `restore` and `update`
  (`update` at every 4th call). What is not covered is listed in the ADR.
- More proofs, each at every engine call: a start of what is already up, a stop of what is stopped and a sync with nothing
  new disturb nothing, and an `om update` or an `om sync` never delivers a file the gate refuses; `om update` at all 93
  of its calls; and every proof again with two neighbouring calls failing together (`OM_PROOF_PAIRS=1`). All held.
- `om start` no longer says "✓ running" for a folder it could not look at: it says it could not check. `om update` no
  longer ends with "all healthy" when a source refresh or a rebuild failed: it names the folder and exits 1.
- `om stop` no longer says "stopped" when `compose down` failed: it names the folder and the cause, exits 1, and leaves
  the secrets and the core alone.
- `om start --make-secrets` (the control panel's way to make missing passwords; refused when the service already has
  data), a secret written in the compose file (`content:`) is refused like a plaintext file, `om doctor` warns when
  `OM_POLICY` or `OM_SIGNED` is `warn`, and `OM_CORE_PREFIX` gives a second core its own container, network and volume
  names (default `om`; `om firewall`, `boot`, `autosync`, `schedule`, `setup`, `upgrade` and `uninstall` refuse while it is
  set, because they change the whole machine).

### om is never the cause of a problem it could have seen (2026-12-12)
- `om restore` no longer goes on when it cannot list the services that use the data: it changes nothing and says so (it used
  to warn and restore under running services). `om backup` and `om restore` check that the services they started again
  are up, and name any that are not. A failed `om update` names `om rollback`.

### `om start` really checks what it started (2026-12-12)
- The check after `compose up` asked compose for the containers without the workspace's project name, so it found none
  and passed. It now asks the way `up` did, looks about three times over six seconds (a container that dies a moment
  after it starts is "running" on the first look), reports only the folder's own containers, and prints each distinct log
  line once with a count. Run for real against five throwaway apps (one that crashes, one reachable only on 127.0.0.1,
  one that waits for a missing database, one that cannot write its folder, one healthy): each failure was named with a cause.
- A container that fails once and then stays up (many apps do, while they wait for their database) is not a failure, so
  `om sync` and `om update` no longer take it for a failed update: om gives a failed container with a restart policy time
  to come back, and calls it a restart loop only when it keeps failing or never stays up (3 looks in a row, 5 seconds).

### The formula (2026-12-12)
- `docs/DESIGN.md` states what om is as one formula, Gate → Derive → Deliver → Verify, with a boundary that does not date: om
  owns the envelope and never an app's inner state (`docs/adr/0010-the-formula.md`). Two tests hold it: every command
  names its stage, and om's code names no product outside an example or the catalog.

### Passwords and keys: om asks for them, and the AI rules are complete (2026-12-11)
- A decrypted secret is mode 0644 (in folders only you can enter), so an image that drops from root to its own user can
  read `/run/secrets/…`; before, such an app stopped with "permission denied".
- An app that needs passwords or keys (a compose `secrets:` entry) no longer starts with an empty folder where the file
  should be, which made a database exit. `om add --from` and `om start` make a strong random password for each one, keep
  it encrypted and show it once (no questions: a typed password is often too short for the app). `om secrets show
  <folder>/<name>` prints one again in a terminal; `om secrets set` still stores one you type, `--generate` makes one.
- A secret built from others (a database URL holding the database password) says so with a `om.template` label on the
  secret (`labels: {om.template: "postgres://app:{db_password}@db/app"}`); om builds it when the service starts, so nobody types it.
- The deploy gate refuses only what breaks om's own boundary (`privileged`, `ports`, `om_*` names, plaintext secret
  files). What could hand the host to a container (host namespaces, the engine socket and sensitive mounts, extra
  capabilities, devices, unconfined settings) asks for your yes once in a terminal, and the yes is written to the file as
  `om.policy.allow=<rule>`; without a terminal it does not start. The same goes for open internet on a service with
  secrets or data, `NET_RAW`, and another stack's network.
- The yes is tied to what you approved (`om.policy.seen`, a fingerprint of the findings): a later edit that adds another
  dangerous thing under an allowed rule asks again. It is recorded in the generation log. A compose file brought in by
  `om add` (`--from`, `--ai`, `--git`, `--run`) loses any `om.policy.allow` it carries, so a file cannot allow itself an
  exception. A mount of the engine socket or of om's own folders is a law (`om-state`): no label allows it.
- `om start` now checks what it started: a container that exited, restarts or is unhealthy is named with its last log
  lines and a likely cause (from the exit code and generic log patterns, never from the app), and a web port that
  nothing answers on (the app listens on 127.0.0.1) is reported.
- `docs/COMPOSE-RULES.md` was rewritten: research first, one block per container, what the web page must listen on, every
  rule the deploy gate refuses (a test fails when the gate has a rule, capability, namespace or path the file does not
  name), folders, passwords, internet access and the healthcheck.

### `om add`: an app, a script or your own code, in the terminal and the panel alike (2026-12-11)
- `om add` asks first what you are adding. **An app or service**: by a chat AI, from the catalog, step by step, from a
  compose file, a `docker run` line or a git repository. **A script**: a folder in `scripts/`, one or more names, a
  language and a description, each written from a template (`--script NAME`, repeatable, `--folder`, `--lang
  bash|sh|python|powershell`). **Your own code**: in a container (Node.js, a Dockerfile om builds with `--build`, or an
  image with your code mounted and `--start` as its command) or on this machine (`--host`: the folder and a start
  script).
- Each choice says the flags it stands for and the end shows the whole command, so the questions teach the
  command. Customise more now also covers data folders, settings, secrets and the health check.
- The questions are one description (`internal/flow`) that the terminal and the panel both draw: the panel's
  **Add a service** sheet is replaced by **Add…**, with every option of the command. A test fails when an `om add`
  option has no question, so the panel follows the command.
- `--secret name=SETTING` also sets the setting to the secret's file; `--health http` checks the service's web page;
  `--ai` and `--ai --from FILE` let a script ask for the request and hand the answer back.
- The chat AI path is short: om copies the request, asks for the path of the compose.yml the AI wrote and shows what it
  changes. It no longer asks what the app is, reads the clipboard or asks what to change.

### A scheduled script that succeeds says so (2026-12-11)
- A script scheduled with `om schedule` that exits 0 now ends with "finished" in its terminal window and sends no
  "om scheduled script failed" notification: `om run` reported every exit code, 0 included, as an error.

### `om add --ai`: a chat AI writes the compose file, om checks it (2026-12-11)
- `om add NAME --ai`, or the first answer for an app in `om add`: om shows the path of its rules file (the rules and
  template, to attach to any chat AI: no link, many cannot open one), copies a short request with the app's name, takes the file the AI wrote, and checks
  and shows it like `om add --from`. A file om would refuse gets a request to fix it, copied for the AI. om calls no AI
  itself. `om add NAME` alone, which makes the small nginx example, ends with a line saying how to get a full app instead.
- The request and the rules tell the AI to search for the newest stable release instead of answering from memory, and
  not to add `om.net.allow` just to keep a service to this machine and the VPN.
- `docs/COMPOSE-RULES.md` now holds a template in the same layout and label form as the file `om add` writes, with
  every om label commented out, so a file from the AI can be finished by hand by uncommenting lines. In an app with
  several containers the label menu is written once, in the first service.
- om's edits to a compose file now put a new key (`container_name`) after the commented lines under the last key,
  not in the middle of them, so those lines can still be uncommented.
- A compose folder with several services takes its web page from the service om routes to (named
  `<workspace>_<folder>`). Before, another service's `dashboard.web=false` that sorted after it in the alphabet turned
  the whole folder's route off (found by adding Immich: its `redis` service hid `immich-server`).

### A compose file written by a chat AI (2026-12-11)
- `docs/COMPOSE-RULES.md` (also `om docs compose-rules`): give it to any chat AI with a request, then bring the
  answer in with `om add --from`.
- The preview of `om add --from` now shows what the file's own labels set. Before, it said `Outbound: nothing` and
  `Reached by: this machine and your VPN devices` even when the file's labels said otherwise.

### Start at login keeps running after logout (2026-12-11)
- `om boot enable --at login` now waits for the first login after a boot and then keeps the containers running when
  you log out (Linux with Podman: linger on, Podman's restart unit off). Before, it turned linger off, so a logout
  stopped everything. A setup made with an older build needs the command run once more; `om doctor` says so.

### The wallpapers folder cannot expose your files (2026-12-10)
- **Security:** the dashboard served any file named by its path under the wallpapers folder to whoever could open it,
  not only pictures (since the folder picker; top-level files before that). It now serves files that are pictures by
  their contents, and nothing else. GIFs are listed too, and stay animated.
- `OM_WALLPAPERS_DIR` refuses `/`, your home folder, a folder holding it, and hidden folders; a hand-edited value of
  that kind is ignored (the default is used and `om core start` says so).

### An upgrade applies itself (2026-12-10)
- After a new om is installed, the running core takes its settings on its own; only containers whose configuration
  changed are recreated. Before, a changed default needed `om core restart`.

### Wallpaper picker with folders and favorites (2026-12-10)
- The default wallpapers folder is now `~/Pictures` (was `~/Pictures/Wallpapers`), so the dashboard shows what is
  in it; **Set as my folder** makes the picker start in any folder below it.
- The dashboard's appearance window browses the wallpapers folder's subfolders (or all of them flattened), sorts by
  name or date or shuffles, and keeps favorites.

### Start at login instead of at boot; `om boot disable` undoes enable (2026-12-10)
- Per service: `om.boot=boot`, `login`, `session` (stops at logout) or `manual` says when it runs by itself, even
  after `om stop` (Linux).
- `om boot enable --at login` starts the containers when you log in, not when the machine boots (Linux: linger off).
- `om boot disable` only removed om's own two jobs and left containers coming back at boot. It now also disables
  `podman-restart.service` (running containers keep running) and turns linger off if om turned it on.

### A newer release is announced (2026-12-10)
- At most once a day (two seconds at most, in a terminal command or in the scheduled self-heal) om asks GitHub for the
  newest release number. A newer one shows as a line after every command in a terminal (never in scripts or with
  `--json`) and as one desktop notification per release. A release published again under the number you have is told
  too: the published checksum of your platform's binary is compared with your own. `OM_UPDATE_CHECK=off` switches it
  off; `om upgrade` is unchanged.

### `om upgrade` on a system-wide install (2026-12-10)
- `om upgrade` refused when om was installed for all users (`/usr/local/bin`). It now downloads and verifies the
  release as your user, then shows and runs a single `sudo install` to put it in place, and goes on as usual. Without a
  terminal (or on Windows) it still tells you to rerun the installer.

### Scheduled jobs follow the binary (2026-12-10)
- `om upgrade`, `om setup` and the other places that refresh om's timers pointed only the watcher, autosync and heal
  at the new binary. The jobs you schedule yourself (`om backup schedule`, `om schedule on`) kept the path they were
  written with, so a moved or reinstalled om left them failing silently. They are now repointed too, on systemd,
  launchd and Windows, keeping their arguments and their timing.

### Scripts on a timer (2026-12-10)
- `om schedule on <script> daily|weekly|monthly|yearly --at HH:MM` runs a workspace script by itself, with the same
  day, month and `--every N` years words as `om backup schedule`. `om schedule list` and `om schedule off <script>`
  manage them.
- `--terminal auto` or `--terminal <program>` opens the script in a terminal window on the desktop (a script that asks
  for a password or an answer), waits up to 5 minutes for a desktop session to exist, and otherwise notifies and skips
  that run.

### Same service name in two workspaces (2026-12-10)
- Two workspaces with a service of the same name (`containers/suwayomi`, `restricted/suwayomi`) both want the
  dashboard's `/suwayomi` redirect, and `om start` warned that the second one had none. The second now gets
  `/<workspace>.<service>` (`/restricted.suwayomi`), which cannot collide, besides its own address and port, and the
  warning is gone: the bare `/<service>` is a convenience om adds on its own. A service that asks for paths with
  `om.route.aliases` is still told when one is taken, and that the qualified path was made instead.

### Backups at a time of day, monthly and yearly (2026-12-10)
- `om backup schedule` took only `daily` and `weekly`, each an interval since the last run. It now runs at a time you
  choose: `daily --at 02:00`, `weekly --day fri --at 22:30`, `monthly --day 15 --at 03:00`, `yearly --month mar --day 15
  --at 03:00`, and `yearly --every 3 …` for every N years. Plain `daily` and `weekly` behave as before.
- On Linux this is a systemd `OnCalendar` timer with `Persistent=true` (a run missed while the machine was off is made
  up for), on macOS launchd's `StartCalendarInterval`, on Windows `schtasks`; with no scheduler om prints the `crontab`
  line. No scheduler has "every N years", so that timer fires yearly and the run skips the years in between.
- The control panel's Backups page offers the same: daily, weekly, monthly or yearly with a time, a day, a month and
  every N years.

### `om deinit` (2026-12-09)
- `om deinit` undoes `om init`: it stops the workspace, forgets its routes, port numbers, outbound rules and unused
  networks, and moves `.om/` to the trash. Services, data and `.git` stay; `--volumes`, `--history` and `--core` go further.
  The volumes it keeps are named, with the command that deletes them.
- `om undeinit` brings it back (`.om/` home, registered again); `om undeinit --list` shows what was deinited and
  whether each kept volume is still there.

### Every address, also with two VPNs (2026-12-09)
- With more than one VPN trusted, `om routes` listed only one of them. It now lists each VPN's address (and the name).
- The panel lists every address: **Dashboard addresses** on Overview, **All links** on each service card, with who can
  use each and a Copy button.

### The panel is live (2026-12-09)
- CPU and memory update every few seconds, and CPU now means use at this moment: the engine's one-shot percentage,
  shown before, is the average since the container started.
- Everything else a page shows is checked about every ten seconds and redrawn only when it changed, as are the top
  bar, an open **Details** panel and a report loaded on **All data**.
- These checks do not count as activity: a panel nobody uses still ends after `--idle`.

### Service settings without typing label names (2026-12-09)
- A service card's **⋯** menu has **Service settings…**: a switch, dropdown or text box for every label om reads, with
  the current values and what each does. **Save and apply** shows the changes first and can send them to other services
  of the workspace too.
- New command: `om labels [service]` (`--json`), the list the form is built from.
- `om edit --label` now also accepts `om.domain` and `om.domain.tls`.

### The panel shows everything om reports (2026-12-09)
- A new **All data** page lists every read command that answers in JSON, from the command table, and each other page
  ends in a fold-out with all it loaded, so a new report or field needs no page code to be visible.

### Safer completion, and a warning for a service without the login (2026-12-09)
- Bash completion offered any folder name as it was, so one named like `$(...)` in a shared workspace would have run
  on Enter. Only plain names are offered.
- A compose file brought in with `om add --from` or `--git` could already say `om.auth=off`; om now warns about it.
- `install.sh` replaces a completion file only when it is one om wrote.

### A real editor for compose files (2026-12-09)
- The panel's compose editor was a plain text box. It now has line numbers, YAML colouring, line and column, Tab and
  Shift+Tab on whole selections, indentation kept on Enter, Ctrl+/ to comment and Ctrl+S to check and save.
- **Check and save** is coloured only while there are unsaved changes, and closing the editor, opening another panel
  or file, or leaving the page asks before they are lost. After a save the result and **Apply now** stay on screen
  (they disappeared at once).

### Tab completion (2026-12-08)
- `om completion` completed only the first word, and nothing installed it. It now completes subcommands, options,
  label and setting names and the workspace's services, and `install.sh` puts it in place for bash, zsh and fish. A
  completion file of that name that is not om's is left alone, and the installer says so.

### A service can skip om's login: `om.auth=off` (2026-12-08)
- With a login on the private tier (`om auth add`), an app that sends its own `Authorization` header loaded and then
  waited for ever. Labelled `om.auth=off`, that one service asks for no om login and stays private; `om routes` says so.
- `om auth add`, and `om add` of a private web service while the login is on, name the label.
- The guided `om add` and `om edit` ask about it while the login is on; `om exposure` and the panel's Security page
  mark the services that skip it. The command and the page show one list of notes per service, so they cannot differ; the
  Overview's service cards show the same notes, and their **⋯** menu has **Skip om's login…** and back.

### `om remove --volumes` (2026-12-08)
- `om remove` keeps a service's volumes, so adding it again brought back its old data and accounts. With `--volumes`
  they are deleted too, after a question that names them.
- A service whose folder you had deleted kept running, and om could not name it. `om remove` now finds its containers
  and removes them (and with `--volumes` their volumes), after the same question.

### One firewall for every account (2026-12-08)
- `om firewall apply` replaced the rules another account had applied. On Linux each account's rules are now kept as
  data in `/etc/om-firewall.d`, and every apply builds the one table from all of them; `om firewall remove` takes out
  only yours. An account's entry is as new as its last apply.

### Each account's ports are kept apart (2026-12-08)
- On Linux, om records its ports in `/var/lib/om/ports.d` (`om setup` creates it, with sudo). Another account's om
  avoids them even while that core is stopped, and moves to a free set without asking when it was still on the default ports.

### The VPN guest ports can move (2026-12-08)
- A second user's om could not use a VPN the first one's already did: ports 8080 and 8443 on the VPN address were
  fixed. They are now `OM_GUEST_HTTP_PORT` and `OM_GUEST_HTTPS_PORT`, and om offers free ones with its other ports.

### What replacing another user's firewall changes, and dashboard addresses in `om routes` (2026-12-08)
- Before replacing or removing a firewall another user applied, om lists the ports that will be blocked or opened and
  the address limits that will be lost (Linux).
- `om routes` (and `--json`) lists the dashboard's addresses, and public services also by the `.local` name.

### Wallpapers shown as cards (2026-12-04)
- The appearance window is wider and shows the wallpapers folder as large picture cards with names, all of them
  (48 at a time, with a name filter), not only the first 48. A chosen file or path gets a large preview with its
  size in pixels.

### The appearance window survives the file chooser (2026-12-03)
- Cancelling the file chooser, or a chooser that could not open, closed the whole appearance window. Only Escape and
  the buttons close it now. A picture can be dropped anywhere on the window, the same picture can be chosen again,
  and a drop that carries no file says so.

### `om setup` names a Windows too old for Podman (2026-12-03)
- On a Windows older than 11 without a working Podman, setup offered install steps that could not succeed. It now
  says the version is too old, installs nothing, and names the ways on. A Podman that already works is left alone.

### `om setup` installs what is missing (2026-12-03)
- After one question it installs Podman, docker-compose v2 and git with winget, Homebrew, apt, dnf or pacman, and on
  macOS and Windows creates and starts Podman's VM. Without a terminal, or without such a manager, it names the steps.
- Fix: the documents and the Arch package named `podman-compose` as a compose provider. om cannot use it (it cannot
  print the resolved configuration as JSON): `om setup` and `om doctor` say so, and the package depends on
  `docker-compose`.

### An unfinished setup says so (2026-12-03)
- Without a working Podman, `om setup` ended with "Setup done". It now ends with `Setup is NOT finished`, what is
  missing and the numbered steps, in words (colour may not show over SSH); the installers still install om.
- The next steps are one command per line: `&&` is not valid in Windows PowerShell 5.1.
- Release binaries other than Linux x86-64 called themselves `+changes`: the release's output folder is ignored now.

### Data folders an app cannot write (2026-12-03)
- An app that runs as a user of its own could not write a data folder you created, and `om start` said nothing. It now
  names the folder and offers to hand it to that user (`podman unshare chown`; only untracked data folders inside the
  workspace, only on a yes). For a folder of another account it prints the `sudo` command and the user number.

### A new dashboard (2026-12-03)
- Redesigned as a calm app launcher: services as tiles grouped by workspace, what needs attention first, one status
  line, the same colours as the control panel, light or dark as the system is, and tiles that stay readable over any
  wallpaper. Search, workspace tabs, focus mode, wallpapers and the public view work as before.

### Each account's om follows a new install (2026-12-03)
- After a system-wide install, every other user had to restart their dashboard or core by hand. Each account's om now
  catches up by itself, at its self-heal run or its next `om start`, `restart`, `reload`, `update` or `om status`: it
  points its scheduled jobs at the new program, refreshes the dashboard, and restarts the core when the core's files
  changed (a few seconds without ingress). Installed binaries only; a checkout is left to you.
- A first start on a machine whose ports are taken uses free ones and says which, without asking.
- `om start` names a data folder a service cannot write because another account owns it, with the commands to fix it.
- Fix: a container restarted by the self-heal or sync job lost its monitor when the job ended, and then looked up
  forever. The units now say `KillMode=process`; existing ones are updated.

### The dashboard says what is true (2026-12-03)
- The workspace tabs' counts were read once and stayed ("0 Online" beside a running service); they refresh now.
- The ingress tile always said ports 80 and 443; it shows the port the page came through.
- The workloads tile said "Active & Healthy" when no memory figure existed, also with crashed services; it counts them.
- A container compose named itself (`project-service-1`) is shown by its service name.

### `om setup` no longer prints an empty warning (2026-12-03)
- After applying the firewall successfully, `om setup` printed a lone warning sign: the command's successful exit was
  read as an error. A step that fails without a message of its own is now named.

### `om upgrade` takes a republished release (2026-12-03)
- With the same version published again, `om upgrade` said "up to date". It now compares its own SHA-256 with the
  release's and replaces a binary that differs (also one built locally from that version). The Arch package starts at
  1.0.0, and the documents name the published installers.

### Every port om publishes is checked (2026-12-03)
- The free-port offer looked only at the front door and the private block, so a start still failed on a taken raw TCP
  port (`[::1]:22000`). It now checks all three blocks, the reserved `om.tcp.port` ports and a trusted VPN's
  8080/8443, also where something listens on the LAN or VPN address only; ports it cannot move are named.
- A raw TCP service's default port follows `OM_STREAM_PORT_BASE`; one registered earlier kept the old block.

### Ports for a second om, and build commits (2026-12-03)
- When something else holds om's ports, `om setup` and `om core start` in a terminal offer a free set (front door and
  all three port blocks) and save it. A second user's `om setup` leaves VPN trust and the firewall to the first.
- `om version` names the commit the binary was built from, so two builds of one version can be told apart.

### `om list --prune` says which networks it had to leave (2026-12-03)
- A network that containers still use is never forced away, but prune said nothing and had already forgotten those
  containers. It now names the network, the containers and the command that removes them.
- On Linux, `om firewall apply` and `remove` ask before touching rules another user's om installed (without a
  terminal they leave them).
- A taken port now explains the second-user case, and the docs name all five port settings it needs, not two.
- Guide: `om rename` starts running services again at once, also with signed deploys.

### om is one file (2026-12-03)
- The binary carries the core's compose file and the documents. Install with one line (`install.sh` piped to `sh`,
  `install.ps1` to `iex`); `om setup`, the same on Linux, macOS and Windows, prepares the machine; `om upgrade`
  downloads the newest release, checks its SHA-256 and replaces the binary (`--to` picks one).
- `install.sh` (Linux, macOS) asks where to install: for you, or for every user in `/usr/local/bin` (`--user` and
  `--system` choose without asking). State stays per user.
- **An existing `~/.om` install:** `git -C ~/.om pull && ~/.om/install.sh`, and let it restart the core.

### Rename a workspace: `om rename <new-id>` (2026-12-03)
- The id names a workspace's containers, networks and volumes, so editing `.om/config.json` alone started it on empty
  volumes. `om rename` copies those volumes (and compares each copy with the original), moves the port numbers and the
  deploy history with its trusted signers, and keeps the old volumes.

### Consistent database backups: `om.backup.cmd` and `om.backup.restore` (2026-12-02)
- A service can make its own copy: `om.backup.cmd` (say `pg_dump -U app --clean --if-exists app`) runs inside its running container at `om backup`, and what it prints is kept in the backup with its SHA-256. That service keeps running and its volumes are not copied (a live copy of a database's files may not even start). `om restore` starts it, waits for it to be healthy, and feeds the dump to `om.backup.restore` (say `psql -U app app`); without that label it says where the dump is. A failed or empty dump fails the backup. Documented in `om docs labels` and the GUIDE's backups section.

### `om list --prune` forgets a workspace's state too (2026-12-02)
- Forgetting a workspace whose folder is gone used to remove only its registry entry and routes; its proxy rules and addresses, learn records, port slots, the compose overrides om wrote, its update cache, decrypted secrets and networks stayed behind. They are now removed too (a network only if nothing still uses it). Its deploy history and trusted signers are kept, and the command says so: a new workspace of the same name cannot deploy with other keys unnoticed.

### Fix: `om sync` rolls back an update that does not start (2026-12-02)
- When a pulled change's service did not start (an image that does not exist, say), the old container kept answering, so `om sync` passed its health probe, said "System healthy and verified", exited 0 and stayed on the broken commit. A service that does not start now fails the update: `om sync` says so, rolls back to the commit that ran, and exits 1 (so `om autosync` notifies). A rollback that does not start either is reported as such, not as a "last known good state".
- `om start` no longer prints "User workloads live" for a generation that failed; it says which generation failed and that what ran before keeps running.

### Catalog: run through om (2026-12-02)
- Eight catalog apps were added with `om add --app` and started by om on a live core: each one's page answered through om's front door, and Uptime Kuma and FreshRSS reached the internet through om's outbound proxy. `om catalog` marks them `✓` and says what was checked; the panel's badge reads "tested through om".
- Syncthing's note now says what om allows it: it finds devices through `*.syncthing.net`, but other devices must connect to it on its `om.tcp` port; relays and dialling out are raw TCP, which om's outbound proxy does not carry.

### Fix: a core container that fails no longer cuts every workspace off (2026-12-02)
- When a core container did not stay up after a core (re)start (say the dashboard), om stopped before attaching the router to the workspaces' networks: compose had already recreated the router, so every route of every workspace returned 502 until `om core heal`. The router is now attached in every case, and the failure is still reported.
- om refuses to install a dynamically linked om as the dashboard's binary (built without `CGO_ENABLED=0`, it cannot run in the dashboard's Alpine container) and keeps the copy in use, saying how to build it.
- `om doctor`'s `.localhost DNS` check asks the system resolver (`getent hosts` on Linux) when Go's own one does not resolve `*.localhost`: a static om no longer warns where curl and the browser resolve them. The end-to-end test now builds om static, as it ships.

### Machines: your servers in the panel (2026-12-02)
- **`OM_MACHINES`** (`name=[user@]host,…`) names your other machines. `om ui --ssh <name>` opens one's panel; the control panel's sidebar lists them under **Machines**, and a click opens that machine's panel in a new tab through SSH (key-based login; nothing listens on its network; the tunnel ends with your panel).

### Deploy from a git repository: `om add --git` (2026-12-02)
- **`om add <name> --git <url> [--ref <branch|tag>]`** brings in a repository: its own compose file (like `om add --from`), or, with only a Dockerfile, a compose file om writes around it (`build: ./src`, the port from `--port` or its `EXPOSE`). The copy has no `.git`; `.om-source.json` records the address, ref and commit. Addresses and refs that git would read as options are refused.
- **`om update`** fetches a git-sourced service's ref again and rebuilds when it moved; `om update --dry-run` says which repositories have new commits.
- The panel's **Add a service** gets a **From a git repository** tab, and each workspace's ⋯ menu gets **Previews** (`om preview`: start or remove a branch's throw-away workspace).

### App catalog: `om catalog` and `om add --app` (2026-12-02)
- **`om add <name> --app <app>`** adds an app from om's catalog in one step: Uptime Kuma, Vaultwarden, IT Tools, FreshRSS, Syncthing, Actual Budget, Navidrome, Forgejo, Jellyfin, Stirling PDF. Each is pinned to an exact version with its registry, keeps its data in managed volumes, has a memory limit, gets no capability at all when its image runs as non-root, and reaches out only where its job needs it. `om catalog` lists them, `om catalog <app>` shows what one sets; your own flags win.
- The panel (`om ui`) has a **Catalog** page: add an app to a workspace and start it in one click.
- What was tested: all ten pass `om check`, and eight images (all but Jellyfin and Stirling PDF) were started with these settings and this hardening, but with plain Podman, not through om. None has been run through om itself yet, so om's internal network and outbound proxy may still stop one doing its job. `om catalog` says this per app; the panel's badge reads "image starts", not "tested".
- The image scaffold can drop every capability for an image that runs as non-root.

### `om ui --ssh`: another machine's panel, through SSH (2026-12-02)
- **`om ui --ssh [user@]host`** runs `om ui` on that machine and brings its loopback port here through SSH, then opens it: a server's panel without anything listening on its network. Ctrl-C (or a signal) ends it there too. `--remote-om <path>` when a non-interactive shell there does not find `om`.

### `om ui`: Security and History (2026-12-02)
- **Security:** a score from `om doctor`'s live attack probes (failures first, each with its fix to copy); who can reach each service (this machine, VPN, LAN, internet), with one click to make it private or public; what each service reached outside or was refused, with **Allow exactly these**; VPN devices and the firewall.
- **History:** every deploy of every workspace (generation, time, commit, signer, result, dirty), drift, `om fsck`, and **Roll back to this** after typing the workspace's name.
- **`om egress --json`:** one entry per service (mode, hosts reached with counts, hosts refused, the `om.egress` line that would allow them).

### `om ui`: operate a service from the panel (2026-12-02)
- **Console:** a shell in a service from its ⋯ menu (`om shell`, a line at a time; `cd` and variables persist).
- **Details:** what the engine knows of a service (image, state, health, restarts, hardening, mounts, networks, labels); environment variables by name only, never their values.
- **Compose editor:** edit a service's compose file with a diff; it is saved only when `om check` passes on the new text and nobody changed the file meanwhile, then **Apply now** runs `om start`.
- **Add a service** from an image, a pasted compose file or a `docker run` line, checked by `om check` first.
- **Logs:** a whole workspace merged, each service in its colour; errors and warnings highlighted (or alone), pause, wrap, download.
- **Resources:** images, volumes and networks; remove unused images. `om ui` also ends cleanly on SIGTERM. Decision: `docs/adr/0008-local-control-page.md`.

### `om ui`: a new look (2026-12-02)
- A sidebar with icons and a health bar (services running, the core, om's version, CPU and memory). The Overview shows summary tiles and a card per service: status, address, CPU and memory bars, one main action and a ⋯ menu with the rest (edit labels, update image, disable, remove…); each workspace has its own menu (back up, sync, routes, history, fsck).
- **All commands** is a searchable list beside the selected command's form. Output and logs open in a panel at the side, styled like a terminal; a note pops up when an action ends while that panel is closed. Doctor results come with pass/warn/fail counts, failures first. Light and dark, and narrow screens.

### `om ui`: every om command, from the CLI's own table (2026-12-02)
- The control panel now runs **every om command**: an **All commands** page builds a form for each from the CLI's command table, so a new command is in the panel the day it lands (a test fails until it is classed). Each command shows the exact `om …` line before it runs, with a Copy button; JSON output is also shown as a table.
- **Ctrl K** (⌘K) searches commands, pages and services. The Overview refreshes itself when a container starts or stops (from the engine's events), and gains **Add a service** and **Edit** per service; Core gains reload and update; Backups gains the schedule; logs gain a filter.
- Commands that are hard to undo ask for a typed word the server checks (`remove` asks for the service's name, `restore`/`rollback`/`down` the workspace's); `stop --all`, `sync --force` and `prune --yes` count as such. Commands that need sudo or a terminal are shown to paste, never run. Passwords and secret values go to the command's input, never its command line. Decision: `docs/adr/0008-local-control-page.md`.

### Backups: `om backup` and `om restore` (2026-12-02)
- **`om backup`** copies a workspace's named volumes and its git-untracked data folders into `~/.local/state/om/backups/<workspace>/<time>/` (`OM_BACKUP_DIR`), with a manifest of every file's SHA-256. The services that hold data stop for the copy and start again (`--live` skips that). A locked-down helper container does the copy, so files owned by a container's sub-users keep their owners. `om backup list`, `om backup verify <name>`, `om backup schedule daily|weekly|off`; the newest 7 are kept (`OM_BACKUP_KEEP`, `--keep`).
- **`om restore <name>`** refuses a backup that does not check out, asks for the workspace's name (or `--yes`), backs up the current data first (so it can be undone), then puts the data back and starts what was running.
- The control panel (`om ui`) has a **Backups** section: back up now, verify, restore. Decision: `docs/adr/0009-backups.md`.

### `om ui`: a control panel for this machine (2026-12-02)
- **`om ui`** serves a control panel on `127.0.0.1` until you stop it (Ctrl-C, or 30 quiet minutes): an overview of every workspace and service with state, address, CPU and memory; start, stop and restart a service or workspace; live logs; restart a core container; public domains on/off and their certificate settings; every `om.env` setting; reports (exposure, ports, firewall, doctor). Each button runs the om command you would type, as a child process in the workspace's folder, with its output streamed. Risky buttons need a typed word the server checks; nothing that needs sudo is a button. Every request needs this session's token (in the address' `#` part), a loopback peer and this server's Host. Decision: `docs/adr/0008-local-control-page.md`.

### Public domains (2026-12-01)
- **`om.domain=<name>[,<name>]`** serves a service on the internet over HTTPS (Caddy's automatic certificates, public view only, still through the router and its edge token). Off by default: `om public enable` sets `OM_DOMAINS=on` and regenerates every workspace's routes; `om public disable` removes them. A name another service already serves is refused. Decision: `docs/adr/0007-public-domains.md`. Not yet verified against a real certificate authority. **`om.domain.tls=external`** serves the name as plain HTTP on the public tier for a tunnel or CDN that ends TLS in front of om (CGNAT); no certificate is asked for.

### Interactive everywhere, and complete import (2026-11-24)
- **`om edit <service>`** in a terminal asks the same questions as `om add`, starting from the current answers, and works on any compose file layout. New `--label KEY=VALUE` and `--unset KEY`. The edit is checked against the compose engine and the file is put back if anything but those labels changed.
- **`om add --run 'docker run …'`** brings in a container you started by hand; **`om check <file|folder>`** shows what `om add --from` would change and what the deploy gate would refuse, and writes nothing (exit 1 when something would be refused).
- `om add --from` now also sets the container name and workspace network the edge needs (without them the route answered 502), follows `include:` and `extends:`, handles anchors, aliases, merge keys, flow style and the long `ports:` syntax, offers per-service choices, flags passwords written in plain text, and compares the engine's reading of the file before and after.
- The `om add` wizard asks for **data folders** (managed volumes), **settings and secrets** (a password-like setting is offered as an encrypted secret), and a **health check**, can read an image's own port and data folders, adds the waiver when data and unrestricted outbound traffic are combined, and prints the equivalent command. New flags: `--label`, `--data`, `--env`, `--secret`, `--health`.

### Bring your own compose file (2026-11-24)
- **`om add --from <folder or file>`** copies a compose file you already have into `services/<name>` and makes only the edits om needs: `ports:` becomes `expose:` with the container port, and the labels you choose are added to the service that has the web page. Comments, layout and every other line stay as written; the edit is shown line by line, and so is what the deploy gate would still refuse, before anything is kept. It asks which service has the web page and offers the same *Customise more* menu as the interactive `om add`. `.git`, `node_modules` and symlinks are not copied, a folder that is itself a workspace or is too big is refused, and a cancelled or failed import leaves nothing behind. Without a terminal, `--yes` applies the changes; without it nothing is kept.
- New `internal/composefix` does the text edits (labels in the list or the map form, `ports:` as a block or one-line list, merging into an existing `expose:`, CRLF files). It has no YAML library, so a layout it does not handle (the long `ports:` syntax, labels written as an alias) comes back as advice instead of being rewritten. Its output was checked against a real YAML parser on 26 compose files found on a machine.

### An interactive `om add` (2026-11-24)
- **`om add` with no name (or `om add -i`) asks instead of needing flags.** Three questions (what you are adding, the image, the port) and a summary; *Customise more* covers who can reach it (and from which addresses), outbound traffic, memory and CPU, updates, logging and the dashboard card. Enter takes the default, Ctrl-D cancels, a bad answer is asked again, nothing is written until you confirm, and every answer shows the label it writes. Presets: a web app, a TCP server (`om.tcp`), a background service, a Node.js project. Flags you pass answer their own question; `om add <name> …` with flags works exactly as before, and without a terminal `om add` still needs a name.
- New `internal/wizard` holds the prompts (plain lines, no raw terminal mode, so they behave the same on every OS and tests feed them a script); the scaffold can write extra labels as active ones, validated against the known label set.

### Docker support removed: om runs on Podman only (2026-11-24)
- **Breaking.** om no longer detects, talks to or starts on Docker. There is no `docker` probe, no Docker Desktop or rootless-Docker handling, no `systemctl enable docker` for `om boot`, and the manual `integration-docker` CI job is gone. `OM_RUNTIME=docker` is refused with a message that says so; a machine with only Docker gets "om runs on Podman only" from the installers and `om doctor`. Linux means rootless Podman, macOS and Windows mean Podman machine or Podman Desktop.
- **`DOCKER_SOCK` is now `OM_ENGINE_SOCKET`** in the environment om gives a workspace's compose files: the variable the core's `runtime.env` already used, now holding Podman's socket (the fallback is `/run/podman/podman.sock`). Compose files that mounted `${DOCKER_SOCK}` must use `${OM_ENGINE_SOCKET}`.
- **A compose provider is still needed** (`podman compose` runs docker-compose v2 or podman-compose); the messages say so in those words. **Unchanged on purpose:** the `com.docker.compose.*` labels compose sets under Podman, the `docker-compose.yml` file names, `docker.io` image names and the registry API's headers, the `/var/lib/docker` and `~/.docker` entries in the sensitive-mount list, and the probe that checks no raw Docker socket is reachable from a container.
- The Caddy-config CI job validates with `podman run`; the Docker scenarios were removed from the recorded goldens (engine info, boot, preflight messages), and the end-to-end goldens were edited by hand where output intentionally changed (the `om prune` order, whose image IDs come from the fake engine's call counter, moved with the removed probes).

### om is a Go program (2026-11-22)
- **om was rewritten in Go**: one static binary (standard library only, no cgo) replaces the Python program, which is no longer in the tree (its last commit on `main`, `9b19235`, is the reference the goldens were recorded from; `testdata/e2e/record.sh` checks it out into a throwaway git worktree to re-record them, and `internal/repocheck` fails if a `.py` file returns). Commands, options, output, exit codes and every generated file (Caddy routes, nftables/pf/Windows rules, compose overrides, Squid ACLs, HAProxy fragments) are the same as before: each library package replays outputs recorded from the Python version (`testdata/`), and `internal/cli/e2e_test.go` runs about 60 commands through both programs and compares them.
- **`om upgrade`** upgrades om itself: it fast-forwards the checkout in `~/.om` (refusing one with uncommitted changes), rebuilds through the installer, and the installer now also restarts the dashboard container when it runs an older copy of the binary (as it already restarts a stale watcher), so an upgrade leaves nothing running the old build except the core's third-party containers; `om upgrade --core` restarts those too (`om core restart`). `om update` still moves service images.
- **The ports om opens can move:** the three blocks of per-service ports (private 20000, public 21000, streams 22000, 200 ports each) are now the settings `OM_PRIVATE_PORT_BASE`, `OM_PUBLIC_PORT_BASE` and `OM_STREAM_PORT_BASE` (the defaults are unchanged; blocks that overlap, leave 1024-65535 or hold a front-door port are refused by `om config set` and fail `om doctor`'s *Ports* check), and `OM_HTTP_PORT` / `OM_HTTPS_PORT` accept `auto`: `om core start` takes 80 and 443 when this machine can bind them, else the first free of 8000, 8888, 9080 (HTTP) and 8444, 9443, 9444 (HTTPS), and remembers the choice so URLs stay the same. Restart the core after changing any of them.
- **`om exposure` names the services without a network:** a service that runs with `network_mode: none` has no route, so the report never listed it and a reader could wonder where it went. It now ends with a "No network" block naming those services (and `--json` gets a `no_network` list, only when there is one).
- **Install:** `install.sh` / `install.ps1` build the binary with Go when it is installed, else download the release binary for your system and check its SHA-256 (`OM_RELEASE_URL` overrides the source). Python is not needed to install or run om. A signed tag `vX.Y.Z` now builds and publishes the binaries for Linux, macOS and Windows (amd64, arm64) with `SHA256SUMS`.
- **The dashboard is `om dashboard`:** the container runs the same binary (copied to `<state>/bin/om-dashboard` by `om core start`, mounted at `/om`) on the pinned Alpine image; the page is embedded in the binary. On macOS and Windows the installer also builds `bin/om-linux-<arch>` for it. `om doctor`'s in-container probes became `om probe …` (no Python in any container). `om doctor` runs 37 checks (the Python-version check is gone).
- **Fixed on the way** (found by comparing the Go port with the Python version, command by command): `om uninstall --help` named the folders of the machine the help was recorded on; a job with stdin or stdout on /dev/null (cron, a systemd unit) counted as interactive, so `om shell` asked for a tty there; the autosync switch was read wrongly, so scheduled sync never ran; `rm` was missing from the shell completions.
- **A rootful engine is refused:** found by the first live run on Docker (CI): with an engine that runs as root the core's containers (no capabilities) cannot write your state folders, so the edge restarted in a loop and every request hung. `om core start` now stops with the reason and the fix (rootless Podman), and `om doctor` fails the *Engine* row. Rootless engines and VM engines (macOS, Windows) are unchanged. Docker has no working mode on Linux yet: rootless Docker could not publish the edge's ports on loopback and the LAN address at once in CI (`docs/REMAINING.md`).
- **Tests and CI** are Go's: `go vet` on three OSes, `go test -race`, a coverage floor for the library and one for the whole program, static cross-builds of every target, the Caddy and firewall syntax checks (now rendered by Go tests), and the Podman integration job. The attack, fuzz, perimeter-consistency, registry and id-collision suites were ported to `internal/attacks` and `internal/cli`; `internal/repocheck` keeps the docs, the workflows' pinning and the package layering honest. The generated reference docs (`docs/COMMANDS.md`, `SETTINGS.md`, `LABELS.md`, `DOCTOR.md`) now come from `go test ./internal/cli -run TestReferenceDocs -update`.
- **Upgrade:** nothing to do for state or settings. Re-run `install.sh` (it replaces the Python wrapper with one for the binary), then `om core restart` once so the dashboard container runs the Go build. The jobs that `om boot enable` and `om autosync on` installed for the Python version (systemd timers and the watcher, launchd agents, Windows tasks) called a program that is gone: `install.sh` / `install.ps1` (through `om _prepare`) now point them at the new binary, rewriting only the command; it also restarts the container watcher when the running process is not the om just installed (an upgrade replaces the file, and the process keeps the old one), so an install leaves nothing running the old build. Without the refresh the self-heal timer would fail every time it fires.


### Logins, links and secrets are tested (2026-11-21)
- **`securitycmds` went from 39% to 100% line coverage** (`tests/test_securitycmds.py`, 20 tests, engine, Caddy and age replaced): the login file's format and its bcrypt-only parsing; adding, setting, removing and switching off logins; a password that is too short, mismatched or hashed without the edge is refused and nothing is written; the password reaches only `caddy hash-password` and appears in no file or output; secrets are stored encrypted and never as plaintext, an empty value or a bad target is refused, and `decrypt -o` writes a 0600 file.
- The tests were checked by breaking the code on purpose, seven ways (a leaked password, a plaintext line counted as a login, each password check removed, `set` no longer replacing, a bad login name accepted, an empty secret stored): every one failed the suite.
- The CI coverage floor rose to 70% (the library is at 73%).

### Coverage floor, releases and flaky tests (2026-11-21)
- **CI measures the library's line coverage** (Linux, Python 3.12, `coverage` pinned) and fails below a floor of 68%; it is about 71% today. `docs/REMAINING.md` names the thinnest modules.
- **A release process** is written down (`CONTRIBUTING.md`: semantic versioning, changelog fold, signed tag, release notes, a fresh-clone check) and a test fails when the changelog has no entry for the current `VERSION`.
- **The recorded `om status` outputs no longer hard-code the version**, so a release does not touch tests; and a policy for tests that fail sometimes is written down.

### Fuzzing found two bugs (2026-11-21)
- **A setting could write a second line into `om.env`.** `om config set OM_WALLPAPERS_DIR='a<newline>OM_POLICY=warn'` was accepted (and so was a webhook URL with a newline), which added a setting nobody asked for. Every value with a control character is now refused, and `set_setting` refuses it too.
- **An IPv6 scope id (`fe80::1%eth0`) passed as an address rule** (`om.net.allow` / `om.net.deny`, `OM_VPN_ALLOW`, `om vpn allow`) and would have reached the firewall as `…%eth0/128`, which `nft` cannot parse: one bad label could make `om firewall apply` fail. Scoped addresses are now refused.
- **`tests/test_fuzz.py`** feeds thousands of seeded hostile inputs to the name, host, route-label, `om.caddy`, address-rule, limit and setting validators: nothing may raise, nothing refused may reach a generated config, and a forbidden token anywhere makes a Caddy snippet fail. It runs in under a second and reproduces from its seed.

### CI hardening (2026-11-21)
- **Every GitHub Action is pinned to a full commit SHA** (version in a comment) and **Dependabot** opens a weekly pull request for each update; the workflow token is read-only (`permissions: contents: read`), checkouts keep no credentials, every job has a timeout, and a newer push supersedes a branch's running checks (`main` always finishes).
- **A `secrets` job runs `gitleaks` over the whole history** on every push.
- `tests/test_ci_hygiene.py` fails if an action is unpinned, a job loses its timeout, the token gains write access, or the secret scan or Dependabot goes missing.

### Docs for newcomers (2026-11-21)
- **`docs/START.md`** is a ten-minute path from install to a running service, a rollback and a VPN pointer; **`docs/GLOSSARY.md`** explains every om term in a line; **`docs/TROUBLESHOOTING.md`** holds the debugging path and every common symptom with its cause and fix (moved out of the Guide's section 13, plus the first-run problems: engine, compose, ports, signing, the policy gate, `.omignore`).
- **The README is a front page of about 130 lines** (was 267): what om is, install, a five-command quickstart, who reaches what, platforms, and a map of the docs. The architecture diagram and the checkpoints table moved to `ARCHITECTURE.md`, the platform notes to the Guide, and the full command list is the generated `COMMANDS.md`. The platform badge now says what is verified (Linux) and what is not.
- **A test checks every relative link and `#heading` anchor** in the README and docs; it found a README anchor that never matched its heading.
- `om --help` points newcomers to `om docs start`.

### Reference docs generated from the code (2026-11-21)
- **`docs/COMMANDS.md`, `SETTINGS.md`, `LABELS.md` and `DOCTOR.md`** list every command and argument, every `om.env` key (default, accepted values, what it does, how to change it), every label a service can carry, and what each of the 38 doctor checks verifies. `tests/gen_reference.py` writes them from the code and a test fails while they are stale, so they cannot drift. Read them with `om docs commands|settings|labels|doctor`.
- **Every argument now has help text** (`om <command> --help` was missing 45 descriptions), and every doctor check has a docstring.

### Easier first steps (2026-11-21)
- **`om --help` groups the commands** (Everyday, Services, Deploy and GitOps, Network and security, Platform and upkeep) and points newcomers to `om docs guide`. Same commands, no new ones; a test keeps every command in exactly one group.
- **`om status` ends with a `Next` block** when something obvious is missing (the core is not running; you are outside a workspace), says what `—` means in the URL column, and three error messages (`not in a workspace`, `no such login`, `not a trusted VPN`) now say what to run.

### Bug sweep (2026-11-21)
- **`om --help`** no longer prints a `==SUPPRESS==` line for the hidden `script` alias, and its title no longer says "Universal" (README and `bin/om` too): *self-host anything, privately and safely*.
- **`om status`** names the folders om skips because they hold an `.omignore` ("not managed by om"), and `om status --json` lists them under `workspace.ignored`. A folder with a compose file used to vanish from the list without a word.
- **Tests:** every command must answer `--help` cleanly, and the backticked `om <command>` names in the docs must exist (ideas sections excepted).

### `om add` offers every label (2026-11-21)
- **The compose file `om add` writes now lists every user label** as a commented, grouped menu (routing, access, outbound traffic, resources and updates, logging and policy, dashboard) with an example and one line each, generated from one table (`scaffold.LABEL_MENU`). A test fails if a label om documents is missing from the scaffold, or a menu label is missing from the docs.

### Public-readiness (2026-11-21)
- **README:** the install commands clone `https://github.com/Chitakasa/om.git` instead of a `<you>` placeholder.
- **`CODE_OF_CONDUCT.md`:** short rules for behaviour in the project's spaces; conduct reports go through GitHub's private reporting.
- **GitHub templates:** bug-report and feature-request issue forms (the bug form asks for `om version`, OS and engine, and `om doctor` output), an issue chooser that sends security reports to private reporting, and a pull-request checklist that mirrors `CONTRIBUTING.md`.

### `om config` (2026-11-21)
- **`om config show|get|set|unset`** reads and changes `om.env` without an editor (`lib/gitops/settingscmd.py`): unknown keys are refused with a "did you mean", every value is checked (ports, `OM_POLICY`, `OM_SIGNED`, `OM_NOTIFY`, `OM_NOTIFY_URL`, extra firewall ports, trusted users), the file is written 0600, `OM_NOTIFY_URL` is masked unless `--reveal`, and the command says what to run next. `OM_VPN` / `OM_VPN_ALLOW` keep `om vpn`, which also updates the firewall.

### Review fixes (2026-11-21)
- **`om.env` is written 0600** (`write_private`, also its first write by `om core start`): `OM_NOTIFY_URL` is a bearer-like secret. `om doctor`'s secret-file check now includes it; an existing 0644 file is fixed by the next `om` settings change or `chmod 600`.
- **`om uninstall`** leaves an unreadable launcher in place with a warning instead of crashing half way; **`om docs`** starts `$PAGER` without a shell.

### CI green on Linux, macOS and Windows (2026-11-21)
- **Windows console:** `bin/om` writes UTF-8 to stdout/stderr (`errors="replace"`), so the ✓ ✗ ⚠ marks no longer raise `UnicodeEncodeError` under the cp1252 console.
- **Policy gate:** `secret_findings` treats a declared secret path it may not stat (e.g. `/run/podman/podman.sock`) as no plaintext secret, instead of crashing the gate.
- **Tests:** a git identity for the sync `--rebase` test; POSIX-only tests are skipped on Windows (file modes, `select.poll`, kernel interface kinds, newline folder names, host firewall); recorded scenarios compare paths with forward slashes via `_env.scrub_paths`; `arm64` in the platform map.
- **CI:** the `integration` job's `om doctor` trusts the runner's own accounts through `OM_TRUSTED_USERS`.

### Code audit: fixes, tests and a smaller `bin/om`
- **Stream fragments are named `<workspace>.<service>.cfg`** and found by the owner in their header, not by file-name prefix. Workspace ids contain `-`, so syncing workspace `a` used to delete the stream routes of `a-b`, and `a`+`b-web` and `a-b`+`web` shared one file. Old `<ws>-<svc>.cfg` files are replaced at the workspace's next stream sync (`om start` / `om reload`).
- **A route file owned by another workspace is never overwritten.** The same `<ws>-<svc>` ambiguity made two workspaces flip `<ws>-<svc>.caddy` between them on every sync; the second one now gets an error and no route until one is renamed. Long preview branch names no longer truncate to one id (a hash of the branch is kept).
- **Egress:** `om.egress.learn_ttl` now takes effect (the first start stored the 24 h default and the label was ignored); reading the proxy log records learned hosts only for services in `learn` / `audit` mode and no longer counts a log line twice; an unreadable subnet falls back instead of crashing.
- **`om.link` networks are kept when the engine lists no containers** (a failed `ps` used to look like "no link declared" and removed every link network).
- **Dashboard:** a negative `Content-Length` on the wallpaper endpoints is treated as empty instead of blocking until the client disconnects.
- **Smaller fixes:** generation numbers are taken under a lock; a keyed notification that no channel delivered is retried; decrypted secrets go to `XDG_RUNTIME_DIR` or `/dev/shm`, never a symlinked or foreign folder; `om secrets decrypt -o` writes 0600 from the start; `om firewall remove` reports whether the firewall is really gone; `om status` lists all seven core containers.
- **`om doctor` *Login* is a failure**, not a warning, when another account can log in on this machine and the private tier has no login. `OM_TRUSTED_USERS=<user>,…` in `om.env` lists accounts that are yours.
- **Code and tests:** route generation, the VPN / firewall / boot commands and the auth / links / secrets commands moved out of `bin/om` into `lib/gitops/routesync.py`, `hostcmds.py` and `securitycmds.py`, text unchanged. New `tests/test_id_collisions.py` (colliding id pairs through routes, pruning, stream fragments and previews) and `tests/test_audit_fixes.py`.

### Security hardening
- **Attack suite** (`tests/test_attacks.py`) feeds hostile input to every place untrusted text becomes configuration; each hole it found is closed: a trailing newline passed every name, domain, host, path, digest and limit check (`$` → `\Z`); an `om.caddy` snippet could hide `{$OM_EDGE_TOKEN}` in a multi-line string on a `#` line (every line is scanned now); the policy gate now refuses a named volume binding a sensitive host path, `configs:` from sensitive paths, `volumes_from` a foreign container, `no-new-privileges:false` and `container_name: om_*`; `om.route.aliases=/` redirected the whole dashboard and a service named `api` broke `/api` (reserved paths); the workspace id `om` is reserved; `om.tcp=²` crashed the route sync (`is_number`); `om preview` validates branch names.
- **Fail-open fixed:** a service with unreadable `om.net.*` labels or a refused `om.caddy` was still published on its TCP port; it now gets no route of any kind. Found by `tests/test_perimeter_consistency.py`, which builds random workspaces and checks that routes, registries, published ports, the firewall and `om exposure` agree.
- **`om exposure`** shows who can reach what (this machine, the VPN's devices, the LAN; per service its address rules and whether the firewall carries them, own login, outbound access); the doctor gains *Private reach* (38 checks).
- **`OM_SIGNED=auto`** (the default) enforces signed deploys whenever git signs with an SSH key; the installer offers a private-tier login.
- **Safer secrets, webhook and first deploy:** `om-v1` secrets (no integrity check) are refused unless `--allow-unauthenticated`, and `om secrets migrate <file> <project>/<name>` moves an old file to age; `OM_NOTIFY_URL` must be `https://` (plain `http://` only to localhost or a private address); the first deploy of a workspace shows the fingerprints of the signers it will trust and, under `enforce`, asks you to confirm them (no terminal: refused); the generation log's head is signed with the git SSH key when that needs no prompt, and `om fsck` checks the signature against the trusted signers.
- **Threat model** in `docs/DESIGN.md`: assets, who is trusted, and per actor what they can do, what stops them and where it stops.
- **Installers fixed:** `install.sh` / `install.ps1` still called `core.set_setting` and `core.vpn_*` after `core.py` was split; `tests/test_installers.py` checks every library call they make.

### Code quality
- **Lint:** `pyproject.toml` configures ruff (errors, imports, bugbear, pyupgrade, comprehensions, simplify, pie, pylint warnings); the whole tree, `bin/om` included, is clean, and CI runs it as a `lint` job with the version it was checked with.
- **Long functions are short steps** (behaviour unchanged, each pinned by tests that ran on the old code first): the dashboard's `_handle_request` (266 lines), `do_POST` (179) and `_load_running_services` (150) became route tables and small handlers; `_sync_caddy_routes` (156) became eight functions; `start_workspace` (129) seven steps; `cmd_add` (113) 25 lines on a pure `scaffold.py`; `cmd_core` one function per action; `sync_workspace` `_pull` / `_workspace_id` / `_roll_back`; `main()` two dispatch tables; the parser lives in `cliparser.py` in five groups; the doctor's check list is data (`BASIC_CHECKS`, `PERIMETER_CHECKS`, `HOST_CHECKS`). `bin/om` is 1,807 lines (was 2,550).
- **Tests: 273** (was 222): every dashboard endpoint (35 recorded requests, both tiers, refusals and errors), `service_entry`, ten `start_workspace` scenarios, `sync_workspace` against real git repositories, `om add` output and refusals, the parser/handler parity, and `tests/test_docs_match_code.py`, which fails when the docs and the code disagree on commands, settings, the number of doctor checks, dashboard routes, modules, label names or unpinned core images.
- **Docs re-derived from the code:** the doctor runs 37 checks (the README said 34), `ARCHITECTURE.md` has the dashboard's route table, `CLAUDE.md` lists every module and the lint command, `GUIDE.md` lists `dashboard.url`, `dashboard.search_url`, `workspace.category` and `om.jvm`, and the stale `ports.generated.yml` / `.runtime.env` names in `core/compose.yml`, the edge Caddyfile and `CLAUDE.md` now say `<state>/ports.yml` / `runtime.env`.
- `om core status` lists the stream edge and router like `om status` does.
- **The remaining long functions are short steps** (the logic-heavy ones; tables and templates under 60 lines are left): `cmd_status`, `cmd_edit` (label editing is pure functions in `scaffold.py`), `cmd_egress`, `cmd_preview`, `scheduled_sync`, `cmd_vpn`, `core_up`, `watch` (a `_ContainerWatcher` in its own `corewatch.py`), `render_ports`, `validate_haproxy_syntax`, `assign_stream_slots`, the doctor's `check_egress` and `egress.write_override`. Each was recorded first (output, calls, return value, exit code, written files) and the split code reproduces the recording; the recordings are tests now (`test_status`, `test_edit_labels`, `test_egress_log`, `test_preview_command`, `test_scheduled_sync`, `test_vpn_command`, `test_core_up`, `test_core_watch`, `test_render_ports`, `test_haproxy_validation`, `test_registry_invariants`, `test_doctor_egress`, `test_egress_override`). The label-normalizing snippet that existed in six places is `svclabels.service_labels`; the registry's four atomic JSON writes share `_write_sorted_json`.
- **`om egress log` no longer suggests allowing the proxy itself.** An HTTP/3 client probing its proxy for MASQUE support (`GET http://om_egress:3128/.well-known/masque/...`, refused with 403) showed up as a refused host `om_egress`, and `--apply` would have written it into the compose file; requests aimed at the proxy are now ignored when reading its log.
- **`core.py` is split by job** (1,493 lines → 366 for the core's lifecycle): `omstate.py` (paths, constants, `file_lock`, `run`, atomic and private writes), `wsregistry.py` (workspace registry, port slots, address policies), `enginectl.py` (engine detection, networks, `connect_router`, reviving dead containers), `vpndetect.py` (LAN address, tunnels, PTR names), `omsettings.py` (`om.env`, the VPN as configured, `render_ports`, `write_runtime_files`) and `migration.py`. Moved verbatim, every caller and test points at the new home (625 module references resolve; none of the 141 old names is missing), and the modules are named so they never collide with the local variables `state`, `registry`, `runtime`, `vpn` and `settings`. `tests/test_layering.py` keeps the imports one-directional (`omstate` ← `wsregistry` / `vpndetect` / `migration` ← `enginectl` ← `omsettings` ← `core`), and `tests/test_docs_match_code.py` also fails on a doc that names a module attribute that does not exist (it found a stale `core.reserve_stream_port`).

### Egress audit mode & auto-apply fixes
- **Permanent egress audit mode (`om.egress=audit`):** Allows public egress permanently while continuously logging and tracking all contacted domains to disk (`<state>/egress/learn/`) for dynamic applications (scrapers, extensions, indexers) where static allowlists are too brittle. RFC 1918 private ranges remain hard-denied.
- **Configurable learn TTL (`om.egress.learn_ttl`):** Supports `never` (or `off`, `0`) to disable expiry on `om.egress=learn`.
- **Compose-aware `om egress log --apply`:** Resolves compose files accurately across all workspace project folders; safely targets only the service being modified without altering other services' labels; preserves indentation and quote styles.

### Updates you control, and told when it matters
- **Pick what to update:** `om update --image REF` (repeatable) and `om update -i` (asks per image); `--dry-run` now lists the services using each image and the registry's build date and compressed size of both digests.
- **`om.update=hold|auto`:** `hold` keeps an image's pin (`om update` skips it, `om status` stops listing it); `auto` lets the scheduled sync (`om autosync`) move it at most every 6 hours — commit the lock, redeploy, health-check, and on failure revert the lock commit, redeploy the previous images and do not retry that digest.
- **Dashboard badge:** `⬆ update` on a card when its image has a newer digest (private tier only). The list now lives in `<state>/registry/updates/<ws>.json`, which the dashboard mounts read-only.
- **Notifications** (`OM_NOTIFY`, default `auto` = desktop; `webhook` with `OM_NOTIFY_URL` is opt-in; `om notify test`): a new image update, an auto-update applied or rolled back, a failed scheduled sync (once per failing commit), the core healing itself (once an hour per message). Every message is also in `<state>/logs/notify.log`.
- **`om scan`** counts critical/high vulnerabilities in the pinned images with `trivy` or `grype` if installed. **`om prune`** lists (`--yes` removes) images no container uses and no workspace lock pins. **`om doctor`** warns about running workspace containers without a healthcheck (34 checks).
- **Per-service limits:** labels `om.mem`, `om.pids`, `om.cpus` become a compose override applied by `om start` / `om update`.

### The core's footprint
- **Memory and process limits on every core container** (`om_caddy` 256 MB / 256 pids, the others 128 MB / 128), a healthcheck on `om_egress` and `om_sockguard` too, and `om.heal=restart` on `om_egress` and `om_dashboard` (the Caddy containers' check validates configuration only, so a restart would not help them).
- **The dashboard's *Core RAM* tile** shows anonymous memory from `<state>/registry/core_memory.json`, written by `om core heal` from the cgroups (Linux, local engine), instead of the engine's figure, which includes shared file cache and swung between ~80 and ~150 MB for the same core. Elsewhere, or when the file is older than 10 minutes, it falls back to the engine's figure.
- The dashboard's stats worker polls the engine only while a request asked for stats in the last 30 seconds.

### Docs refreshed against the code
- ARCHITECTURE: the router listens on a unix socket only (the edge snippet and the container table still said port 8000); no UDP 41641 rule; the heal log lives in the state directory; the full settings list; all 34 doctor checks; a new section on updates, limits and notifications.
- GUIDE: what `om init` creates, which folders are skipped, `om disable|enable`, the `om add` flags and that `--project` is Node.js only; README: every command, the 34 checks, current RAM figures; DESIGN: opt-in auto-updates and the limits of pins and notifications; REMAINING: what is untested live.

### Review fixes
- **Secret files are 0600 from the first byte** (edge token, age host key, egress credentials): written through `core.write_private_bytes`, not written and then chmod'ed. `om doctor` checks the modes ("Secret files").
- **Route and lock files are replaced atomically** (`core.write_atomic`), so Caddy never reads half a file.
- **Generation log head:** `generations/<ws>/head` names the newest generation and its digest, so dropped or rewritten tail entries are noticed by `om fsck` / `om doctor` (the hash chain alone could not see them).
- **`om_egress` runs Squid 7.6 on a pinned Alpine** built by `om core start` from `core/egress/`, replacing the Ubuntu beta image; its private-range blocklist now also covers special-use IPv4/IPv6 ranges (benchmarking, documentation, reserved, NAT64, 6to4, unspecified, multicast).
- systemd units quote their paths; the launchd plist is XML-escaped; `restart_unhealthy` restarts through `engine_lifecycle`; the post-sync health check uses a preview's own id; route generation says when it skips a service.
- `bin/om` split into modules (2,700 → 2,200 lines); CI gets an `integration` job on Podman.

### Closer to absolute
- **Isolation for any compose file:** om no longer relies on a folder joining `${WORKSPACE_NET}`. The implicit `default` network becomes the folder's own network, networks a file defines itself become internal with a per-folder name (compose named them after the workspace, so two folders' `backend` networks were one), and every service joins the folder's network so the edge reaches it. New policy rule `networks`: joining another stack's external network (waivable).
- **Least-privileged scaffolds:** `om add` uses a non-root nginx (`nginx-unprivileged:1.31-alpine`, port 8080) and runs it and the Node project with `cap_drop: [ALL]`, `read_only`, tmpfs `/tmp`; `--image` keeps only CHOWN, DAC_OVERRIDE, FOWNER, SETGID, SETUID. Opt-in labels are listed as comments.
- **Core images:** Caddy 2.11.7, Python 3.14.9-alpine (dashboard), Alpine 3.24 (om-tools), pinned by multi-arch digest; `om core update` applies them. (Squid stayed on Ubuntu's `6.6-24.04_beta` at this point; the review fixes below replace it with Squid 7.6 on Alpine.)
- **The router listens on no network:** only on a unix socket shared with the edge, so no container can even connect to it; the edge token stays as a second lock. `om doctor` probes the socket (refused without the token) and that the router has no listener.
- **Disallowed VPN devices see the public tier at the same address:** a device outside `OM_VPN_ALLOW` that opens `http://<machine>/` is sent to the public tier by the firewall instead of getting no answer (Linux, macOS; Windows: `:8080` as before). Run `om firewall apply` once (or any `om vpn allow|disallow`); on macOS also add `rdr-anchor "om"` to `/etc/pf.conf`.
- **`om_egress` only where a service may go out:** networks without an `om.egress` service no longer reach the proxy at all.
- **Logs without content:** the firewall logs refused connections and new connections to om's ports with their real source (rate-limited); the edge logs site, method, status, size, time and login — never URLs, queries or headers. `om.log=off` on a service leaves no trace (no edge entry, no connection log, and the engine discards its own output: a search engine logs failed upstream URLs with the query). `om firewall log` shows who knocked, who got in, and per-site request and error counts.
- **Error logs no longer carry requests:** the edge's and router's error entries logged the full request — URL and headers, the edge token among them. Both loggers now keep only what happened; `om doctor` checks the token appears in no om log.
- **Rootful engines no longer bypass address rules:** Docker and rootful Podman publish ports by DNAT, so their connections are forwarded and never passed `om_guard`'s input chain — `om.net` rules silently did nothing there. Every address rule is now also rendered in a `forward` chain (matched on the original address and port; nothing else forwarded is touched), and "enforced" requires both.
- **A removed device loses connections it already had:** address rules (`om.net.*`, `OM_VPN_ALLOW`) now come before the firewall's `established` accept, scoped to the client side (`ct direction original`), so a disallowed device's open keep-alive connections (a dashboard tab polls forever) are cut at once; replies to this machine's own connections are untouched. On the forward path (rootful engines) the rules match the connection's initiator (`ct original ip saddr`): they used to drop the container's replies even to allowed clients.
- **`om vpn allow|disallow` update the firewall themselves** (one sudo prompt, where om's firewall is installed), before checking anything: the new list is in effect at once and no device loses access in between. Declined sudo, `--no-apply` or no installed firewall: fail closed as before (the VPN's private tier stays unbound until `om firewall apply`).
- **`om.net.allow=vpn`:** a service reachable by exactly the devices on the VPN allow-list, following it (expanded when the firewall renders; after a list change such services keep no own ports until `om firewall apply`). Mixes with addresses; refused without an allow-list.
- **CI checks the generated firewall with each OS's own parser:** `nft -c` (Linux), `pfctl -nf` (macOS), PowerShell parse plus `New-NetFirewallRule -WhatIf` (Windows), on rules with address lists, the VPN allow-list, logging and the forward chain (`tests/fw_render.py`). macOS VPN device discovery reads `netstat`'s interface column by its header and expands its abbreviated destinations (`100.64/10`).
- **`om vpn` lists every device on the trusted VPNs**, also ones that never contacted this machine: found in the kernel's routes through the VPN interface (a host route per peer for mesh VPNs; a subnet ≤ /24 whose DNS names its members for hub VPNs; neighbours for layer-2 VPNs), the allow-list and the firewall log; named through the VPN's own DNS (PTR), allowed or not, last seen, connected/refused counts. `om vpn devices` prints only that list; `--json`. No VPN product's tool is used.
- **VPN device allow-list:** `om vpn allow <device>` (address, range, or the VPN's own name for it) / `om vpn disallow`: only listed devices reach the private tier over the VPN; other VPN devices keep the public tier. Firewall-enforced; until it is, the VPN's private tier is not bound. `om vpn` and `om doctor` show it.
- **One network per service folder:** a compromised service can no longer reach another folder's services in the same workspace. om gives each folder its own internal network through a compose override (no compose edits), attaches the router and egress to each, and prunes networks of removed folders. `om.network=shared` opts a folder out; `om.link` connects two services within a workspace too. `om network` lists them; `om doctor` probes the isolation (by name and by address).
- **`om edit` recreates through `om start`'s path:** it used a bare `compose up`, which dropped the egress proxy settings, image pins, secrets — and would have dropped the project network.

### Who may reach a service, by address
- **`om.net.allow` / `om.net.deny` labels** (addresses or CIDR ranges, IPv4/IPv6; deny wins; this machine always allowed): the host firewall drops everyone else on that service's own ports — no answer at all. nft on Linux, pf on macOS (tables), Windows Firewall (block rules over the complement). Fail closed: an unreadable label leaves the service unrouted, and until `om firewall apply` carries its rules the service has no port of its own. `om routes` shows the rules; `om doctor` fails on rules missing from the firewall and warns on stale ones.
- **VPN devices no longer reach `*.localhost` sites:** VPN addresses land on their own edge ports (:81/:444; host ports unchanged), so `<ws>.<svc>.localhost` answers this machine only, whatever Host a VPN device sends. `om doctor` probes it. Needs `om core restart` once.
- **`om.caddy` refuses `remote_ip` / `client_ip`:** under rootless port forwarding the edge sees every client as one internal address, so such a rule matched everyone or no one.

### Self-heal sees dead containers
- **Podman containers whose process died unseen** (conmon killed, e.g. by systemd SIGKILLing `podman-restart.service` after a failed boot start) kept showing `Up` forever and were never restarted. `container_running` now checks the pid in `/proc` (local Podman) or asks the engine with `top` (Podman machine); Docker's daemon already supervises its containers; `om core heal` and `om core start` stop/start such containers, keeping their exact configuration.
- **`om core watch`** (a systemd user service, `om-watch`, installed by `om boot enable`): holds a pidfd per container, so a process that dies unseen is restarted within ~3 s instead of at the next 2-minute heal. Linux with a local Podman or Docker engine; `om core heal` stays the fallback elsewhere.
- **`om.heal=restart` label:** a service that stays unhealthy for 10 minutes is restarted by `om core heal`, at most once per hour.

### A developer engine
- **Cross-workspace links:** `om.link=<ws>/<svc>` on the user and `om.link.allow=<ws>/<svc>` (or `<ws>/*`) on the provider put exactly those two containers on a private network; the user reaches the provider as `<ws>-<svc>`, any protocol. `om links` lists them and what blocks a one-sided one; `om start` and the heal timer keep them attached; `om doctor` checks them.
- **Own Caddy rules:** `om.caddy` next to a service's compose file runs first on all its addresses — headers, redirects, rewrites, `basic_auth`, matchers — from an allow-list; anything that reads files, reaches another upstream or reads om's environment is refused, and a refused file leaves the service unrouted. Marked in `om routes` and `om doctor`.
- **Branch previews:** `om preview <branch>` runs a branch beside the workspace as `<ws>--<branch>` (git worktree; own network, data, ports); `om preview rm <branch>` removes all of it. `om add` writes `${WORKSPACE_ID}` / `${WORKSPACE_NET}` names so services can run twice.
- **`--json`** on `status`, `routes`, `log`, `doctor` (exit 1 on failure), `list`, `links`, `vpn`.
- **Clone to running on another machine:** `om secrets init` adds the machine to the recipients (never replaces them); `om secrets rekey` re-encrypts every secret for all of them; a failed decrypt says which steps to take. `om status` shows public services again.

### Any VPN, no product names
- om finds every VPN on the machine by itself — each tunnel the kernel reports (`tun`, `wireguard`), whatever its product or name — and trusts none without your yes: `om vpn` lists them, `om vpn trust|untrust <iface>` sets `OM_VPN` and restarts the core; the installer asks per VPN, `om doctor` reminds. `OM_VPN=auto` no longer trusts anything by itself.
- Discovery per OS: Linux by kernel kind, macOS every non-hardware interface with an address (finds ZeroTier's `feth`), Windows every non-hardware adapter (`Get-NetAdapter`); DNS servers from `resolv.conf`, `scutil --dns`, `Get-DnsClientServerAddress`.
- The names devices may use (e.g. `myhost`, `myhost.<tailnet>.ts.net`) come from the VPN's own DNS through a PTR query, plus the hostname. No Tailscale CLI, address range or port remains in om: the firewall's VPN transport rule is gone (conntrack answers peers), mDNS is accepted on Ethernet/Wi-Fi only (`iiftype ether`), and the dashboard trusts the VPN addresses you trusted.

### One origin per service (ADR 0004)
- Every web service gets a stable port of its own — `20000+n` (private: loopback and VPN) and, if public, `21000+n` (LAN and VPN) — so no service can read another, or the dashboard, through your browser. Each port aborts requests for unknown hosts (DNS rebinding). The ranges are published once: adding a service never restarts the edge. `om routes` and the dashboard show the ports.
- `/<svc>/` path routing over the VPN and the LAN is removed; `/<svc>` and `om.route.aliases` on the dashboard's address redirect to the service's port. `dashboard.path` now means the path on the service's own address (default `/`).
- `om firewall` opens 20000–20199 on VPN addresses and 21000–21199; `om doctor` checks that private service ports are closed on the LAN.

### Final setup and docs
- om refuses to run as root, with the reason: containers stay rootless under your user, and `sudo om` would create a second, root-owned om. Host steps ask for sudo themselves.
- The installer now also sets up SSH-signed git commits (then `OM_SIGNED=enforce`) and asks, for each VPN on the machine, whether to trust it; it refuses to run as root.
- `OM_POLICY=enforce` is the default; a mistyped `OM_POLICY` or `OM_SIGNED` enforces (fail closed). `om secrets encrypt` (old built-in format) is removed; `decrypt` stays to read old files. `om auth` accepts passwords of 4+ characters.
- Docs merged into three: `docs/GUIDE.md` (was DEVELOPER_GUIDE + PROJECT_GUIDE), `docs/ARCHITECTURE.md` (was NETWORK_ARCHITECTURE, now with outbound access and the policy gate), `docs/DESIGN.md` (was VISION + GOALS). `om docs guide|architecture|design`.

### Network: your VPN is the door (ADR 0003)
- `OM_VPN` (replaces `OM_TAILSCALE_IP`/`OM_TAILSCALE_HOST`): the private tier answers on loopback and on the addresses of the VPNs you trust (see *Any VPN, no product names* above), and on the names their DNS gives this machine, so `http://<machine>/` works from every device on that VPN.
- VPN addresses also serve the public tier (the public dashboard on `:8080`/`:8443`, public services on their own ports), so a VPN's own access rules (e.g. a Tailscale ACL allowing ports 8080 and 21000–21199 to a shared user) give a guest exactly the `dashboard.scope=public` services. `om firewall` opens 8080/8443 for VPN addresses only.
- `om doctor` *VPN*: which VPNs reach the private tier, and which tunnels are present but not trusted. *Admin surface* checks the edge's listeners. *Login* warns only when other people can log in to this machine.
- Removed, with everything they needed (ADR 0003 explains why): the WireGuard door (`om_wg`, dnsmasq, `om device`), the Authelia gate (`om_gate`, passkeys, `om invite/pending/approve/revoke`, `om grant/ungrant`), the signed access file (`om access`) and the `om.access` label, `OM_DOMAIN` and `.internal` names, `om tiers`, the off-host mirror (`om mirror`), the separate OS user (`om user`, `OM_RUN_AS`), `om host quiet`, and Portainer. `om core start` deletes their containers, their state and the gated sites in generated routes.

### Secrets
- Service secrets with age (GOALS G2): `om secrets init` (host key in `<state>/data/age.key`, recipients in `.om/age-recipients`: this host and your SSH key), `om secrets set <project>/<name>` (value from stdin; writes `<project>/secrets/<name>.age`), `om secrets list`. A service declares it with compose's own `secrets:` (`file: ./secrets/<name>`); `om start` decrypts into `$XDG_RUNTIME_DIR` (memory) and compose mounts it read-only at `/run/secrets/<name>` — never an environment variable. `om stop` wipes the decrypted copies. `age` runs in a locally built, pinned `om-tools` image, so the host needs nothing installed. A plaintext secret file in the workspace is refused by the policy gate. The built-in `om-v2` format is read-only (decrypt, for migration).

### Updates and new services
- `om update --dry-run` lists images whose tag now points at a newer digest; the heal timer checks every 6 hours and `om status` shows "updates N available".
- `om add` pins the new image in `.om/lock.json` right away.

### Generations (phase 2)
- `.om/lock.json` pins every pulled image to its registry index digest; `om start`/`sync` apply it through an om-generated override, so a re-pushed tag changes nothing. `om lock` pins what runs now; `om update` moves to the newest digests, commits the lock and redeploys through the normal start path (policy gate and egress included).
- Signed deploys: a clean commit must be signed by a key in the workspace's `.om/allowed_signers`, checked against om's trusted copy from the last deployed generation (a commit cannot trust itself). `OM_SIGNED=warn|enforce`; `om sync` checks the incoming commit before pulling. A dirty tree runs as an unsigned *dev* generation. `om init` writes your git SSH signing key into `.om/allowed_signers`.
- Every deploy is a numbered generation in `<state>/generations/<ws>/`, hash-chained. `om log`, `om rollback [n]` (detached checkout of that commit; data is not rolled back), `om fsck` (chain, signature, running images vs lock); `om status` shows the current generation and any change since; `om doctor` checks every workspace (*Generations*).

### Workspaces
- A folder containing an `.omignore` file is not part of the workspace: `om start/stop/sync/policy` skip it (for a compose project you run some other way).

### Hardening (phase 1)
- Dashboard sends a strict Content-Security-Policy (only its own inline script, by hash); inline event handlers removed; `dashboard.url` must be http(s) or a relative path.
- New `om_sockguard` (no network) gives the dashboard a read-only engine API: `GET` container list and stats only, everything else 403. The dashboard no longer mounts the engine socket. `om doctor` probes it (*Engine filter*).
- Policy gate: `om start`/`om sync` check each compose file (via `compose config`) for `privileged`, host namespaces, `ports:`, engine sockets and sensitive host mounts, capabilities beyond the engine default set, `devices`, and disabled seccomp/AppArmor/SELinux. `OM_POLICY=warn` (the default at the time; `enforce` since, see *Final setup and docs*) reports and starts anyway; `OM_POLICY=enforce` refuses the file. `om policy check [--all]` runs it alone. A service can waive a rule for itself with `om.policy.allow=host-namespace|caps|devices|unconfined|mounts` (comma-separated); waivers stay listed by `om policy check`. `privileged` and `ports` cannot be waived, and an unknown rule is itself a violation.
- Outbound access is per service (ADR 0002): new workspace networks are `internal` (no route out, no external DNS); `om network harden` converts an existing one. New core container `om_egress` (Squid, hardened, pinned) lets a service reach only the hosts in its `om.egress` label, with its own credential injected by om (`om.egress=internet` only without writable volumes or secrets; `om.egress=learn` temporarily allows any public host and records each one; `om doctor` warns while it is on). `om egress log` prints the hosts a learning service used, or the hosts a listed service was refused, with the label to set. `om doctor` probes each internal network (*Egress*).
- Core images pinned by multi-arch index digest as well as version (`caddy:2.11.6@sha256:…`), so a re-pushed tag cannot change what runs.

### Reproducible
- Core images pinned to exact versions (`caddy:2.11.6`, `python:3.14.8-alpine`); `om add` scaffolds `nginx:1.31-alpine` / `node:24-alpine` instead of moving tags. The same om version now runs the same core everywhere.

### Builds
- `om start --build` / `om restart --build` rebuild images of services with a `build:` section; `om dev` and `om sync` (incl. autosync) always rebuild, so a pulled Dockerfile change is applied.
- `om update` rebuilds any service with `build:` (any Dockerfile/Containerfile name), not only a file named `Dockerfile`, and reports build failures.
- `om start` warns when a compose file doesn't join `<ws>_net` (its routes would return 502).

### Several people
- `om auth add|remove|list <user>`: one private-tier login per person (`set` still replaces all).
- `OM_HTTP_PORT` / `OM_HTTPS_PORT` in `om.env` (default 80/443) let a second OS user run om on the same machine; firewall, doctor, health checks, CLI URLs and dashboard links follow them.

### Docs
- `om docs [name] [--path]` lists the guides or reads one in a pager.
- A developer guide (now part of `docs/GUIDE.md`): creating containers, when to rebuild an image, debugging a workspace.

### Known limitations
- Without a running engine, routes come from a line-based reader of the compose file that does not
  understand flow-style `labels: [...]`; with the engine (the normal case) any style works.
- Custom `OM_HTTP_PORT` / `OM_HTTPS_PORT` are unit-tested only, not yet with a real second OS user.
- Verified live on Arch Linux with rootless Podman only. macOS, Windows and other Linux setups are covered
  by the CI workflow, which has not run yet (see docs/REMAINING.md).
- Existing installs switch to the pinned core images on the next `om core update`.

### Before the first release (2026-10-06)

First release intended for use on any machine.

### Security
- **Edge/router split.** The edge proxy (`om_caddy`) is no longer attached to workspace networks; an internal router (`om_router`) is, and it forwards only requests carrying a 256-bit secret known to the edge. Containers can no longer reach the private tier, Portainer, or other workspaces. Works identically on Podman, Docker and Docker Desktop.
- Private tier answers only an explicit host list (DNS-rebinding safe); dashboard enforces a host allowlist and CSRF checks.
- Host firewall generator for Linux (nftables), macOS (pf) and Windows (`om firewall`).
- Optional login for the whole private tier (`om auth set <user>`).
- Services are scaffolded with `expose:` (never `ports:`); `om start`, `om ports` and `om doctor` flag published ports.
- Hardened core containers (read-only root, minimal capabilities, no-new-privileges); `trusted_proxies` removed at the edge.
- Dashboard: workspace ids validated (no path traversal), public scope pinned to core data, safe uploads, no SVG from the dashboard origin.
- Secrets vault `om-v2`: encrypt-then-MAC (HMAC-SHA256), PBKDF2 600k; `om-v1` still decrypts.
- Caddy CA keys, tokens and runtime state are git-ignored.

### Reliability
- Machine-specific values (LAN/Tailscale addresses, engine socket, wallpapers) are detected at `om core start` (`core/.env`: `auto`/`off`/value); no hard-coded user paths or IPs.
- `om core start/restart` reattaches the router to every workspace and verifies all core containers stay up.
- Self-heal (`om core heal`, scheduled by `om boot enable` at boot and every 2 minutes): recovers from a new LAN address, Tailscale coming up late, or a crashed core container; respects a deliberate `om core stop`.
- GitOps: refuses dirty trees, reconciles containers after a pull, health-checks every vhost, rolls back, and quarantines a failing remote commit for scheduled syncs.
- Route generator records ownership in each file, prunes stale routes (incl. on `om list --prune`), detects subpath collisions, validates names.
- Edge reload validates first and recreates the edge if its Caddyfile bind mount is stale.
- LAN HTTPS works (certificate for the LAN IP, used when clients send no SNI).

### New commands
`remove`, `logs`, `shell`, `update`, `doctor`, `auth`, `firewall`, `boot`, `autosync`, `secrets`, `completion`, `uninstall`, `version`/`--version`, `core update`, `list --prune`.

### Fixed
- `om add` produced services that answered 502 (nginx listens on 80) and projects that exited immediately.
- `om core start/restart` left workspaces unreachable.
- `om list` silently deleted registry entries for unplugged drives.
- Windows: no `fcntl`; scripts can be `.ps1`; colors via VT mode; installer `install.ps1`.
