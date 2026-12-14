# ADR 0011 — The proof: what om guarantees, how it is checked, and what is not yet checked

- **Status:** accepted
- **Date:** 2026-12-12
- **Relates to:** ADR 0010 (the formula)

## Context

ADR 0010 says what om is: Gate → Derive → Deliver → Verify. It does not say what om promises, and a promise that is
only written down is a claim. Podman, Compose and Caddy do the heavy work and can fail; om's own part is small enough to
check completely. The goal is that om is never the cause of a problem it could have seen.

## Decision

om makes six promises. For a declaration D and an engine in any state:

1. **Honest.** om says a command worked only if the engine's own facts, read afterwards, show what D asked for.
2. **Scoped.** What the command was not asked to touch is untouched: other workspaces, other containers, the core.
3. **Evidence.** When a command did not work, om says so and prints what it observed, or says it does not know and names
   the command that would tell.
4. **Gated.** A declaration the laws refuse never reaches a call that changes the engine.
5. **Idempotent.** Running a command again on a state it already produced changes nothing.
6. **Reversible.** A sync whose new commit does not come up returns to the commit that ran before it. A failed `om update` does not go back by itself: it says so and names `om rollback`.

Where an engine fact cannot be read, a command may say less (3), never more (1).

**Method.** The engine is replaced by a stand-in (`testdata/e2e/fakeengine`) that keeps containers and networks and can
break at the k-th call (`FAKE_FAIL_AT=k`). A command makes a finite number of calls, so the proof runs it once for each
k and checks the promises after each run (`internal/cli/proof_test.go`, run with `OM_PROOF=1`). That covers every single
failure of one call inside the command, not a sample of them. Two calls failing together were run for every proof below
and all held: neighbours (`OM_PROOF_PAIRS=1`, every second pair) and calls seven apart (`OM_PROOF_PAIRS=7`, every fifth).
An engine that answers wrongly instead of failing was run too: `OM_PROOF_EMPTY=1` makes the k-th call answer nothing and
exit 0 (`FAKE_EMPTY_AT`), and it is caught everywhere: after a `down` (of a folder, of the core, of a preview) om looks at what
runs, and after a `restore` it reads the data back and compares it with the archive, so "stopped" and "restored" are
never taken from an exit 0 alone. The commands that change the machine, not the engine, are broken the same way at each
call of the host tools (`systemctl`, `loginctl`, `sudo`: stand-ins that fail at the k-th call, `FAKE_HOST_FAIL_AT`), and
`secrets`, `upgrade` and `run` at each call of their own tools. A stand-in is only as faithful as its code, so the same
promises are checked against a real engine before a release; the proof fixes of 2026-12-13 were (a second core, single
faults injected into the real `podman` and `systemctl` calls), which found two bugs the stand-in could not (below).

**Where it stands (2026-12-13).**

| Command | Promises checked at every call point | Found and fixed |
|---|---|---|
| `start` (and `restart`) | 1, 2, 3, 4, 5 (also a start of what is already up, which disturbs nothing at any call) | "✓ running" was printed for a folder om had not been able to look at |
| `stop` | 1, 2, 3, 5 (a stop of what is stopped changes nothing) | a failed `compose down` was ignored and om printed "stopped" |
| `sync` | 1, 2, 3, 4 (a refused commit is never delivered), 5 (a sync with nothing new makes no engine call), and 6 (a release that does not come up is rolled back) | none |
| `rollback` | 1, 2, 3 | none |
| `restore` | 1, 2, 3 (a service that did not start again is named), also with an engine that answers nothing (the data is read back and compared) | a `restore` whose engine said "done" and put nothing back printed "restored" |
| `update` | 1, 2, 3 at every call point (93) and the rebuild step at its call; 4 (a refused file is never delivered) at every call | a failed source refresh or rebuild ended with "all healthy" and exit 0 |
| `core start`, `stop`, `restart`, `reload`, `update`, `heal` | 1, 2 (the workspaces' containers are untouched), 3, and for `reload` that nothing is recreated | `core stop` (also `stop --all`, `uninstall`) printed "stopped" when `compose down` failed; `core reload` exited 0 after "Caddy config invalid"; `core heal` printed "FAILED to restart" and exited 0 |
| `reload` | 1, 2, 3 (ids unchanged) | exit 0 after a failed route reload or a stream config that did not validate; `start` said "✓ live" in the same cases and when it could not confirm a service ran |
| `disable`, `enable`, `remove` | 1, 2, 3 | `disable` wrote its marker when the service had not stopped; `remove` moved the folder to the trash while the container ran |
| `down`, `stop --all`, `deinit`, `uninstall` | the same, also with an engine that exits 0 and does nothing (om looks at what runs afterwards) | "stopped" after a `down` that did nothing; a failed `core stop` left the "stopped on purpose" mark, so `core heal` never revived the core that still ran (found on a real engine) |
| `network harden`, `edit`, `egress apply`, `rename`, `backup` | 1, 2, 3 (a failed backup never leaves services stopped; `rename` names what did not start again) | `network harden` stopped the workspace and recreated its network when the engine could not read it (or answered nothing); `rename` exited 0 when the restart after it failed |
| `restart <service>` (with and without `--build`), `dev`, `lock`, `prune`, `public`, `auth`, `add`, `egress --apply`, `preview start` | 1, 2, 3 (the other services keep their containers) | none |
| `preview rm` | 1, 2, 3, also with an engine that exits 0 and does nothing | a failed `compose down -v` was ignored, then the worktree was deleted: a running container with no compose file left to stop it |
| `autosync`, `boot`, `schedule`, `backup schedule`, `uninstall`, `firewall`, `setup` | at every call of the host tools: a failed call is said and exits nonzero (no ✓ after a ✗, no switch left on without the timer behind it), and an exit 0 leaves the jobs as asked | `autosync on` printed "on" with no timer; `boot enable` and `boot disable` printed ✗ and exited 0; `schedule off`, `backup schedule off` and `uninstall` ignored a timer the scheduler would not let go of; `firewall remove` and `schedule on` and `backup schedule` exited 1 or 0 without a word; the watcher failing to start was silent; a second core (`OM_CORE_PREFIX`) rewrote the machine's scheduled jobs to point at its own `om` (found on a real engine) |
| `secrets` (`init`, `set`, `rekey`, `migrate`) | at every call of the tools image, failing or answering nothing: it says so, and no secret file is left half written or empty | an engine that exits 0 and prints nothing was stored as an empty "encrypted" secret |
| `upgrade`, `run`, `script` | every download and step of `upgrade` fails out loud and leaves the old binary until a checked one is in place; `run` hands on the script's exit code | none |
| `rollback`, `restore`, `update` | 5: the same command again changes nothing | none |
| `status`, `ports`, `routes`, `logs`, `core status`, `doctor`, `check`, `secrets list`, `policy check`, `labels`, `list`, `scripts`, `catalog`, `drift`, `log`, `fsck`, `scan`, `exposure`, `links`, `shell`, `network` (the view) | 2 (nothing changes) | none |

Not covered: what no program can see. An engine or host that lies in the call and again, and in the same way, in the
look om takes after it, cannot be told from one that works. What runs inside a container (the app itself) is the app's
to get right: om owns the envelope. The real `systemd`, `nft` and the engine's own behaviour (timing, restart policies,
image pulls) are only as checked as the stand-ins and the real-engine runs. `TestEveryCommandIsInTheProof` fails for a
command that is in none of these lists. Nothing in om or its docs may claim more than this table.

The real engine. The fake engine shows how om answers a fault; it cannot show om's own rules refusing or breaking a
valid compose file. `testdata/e2e/realengine.sh` does: a second core (`OM_CORE_PREFIX=tst`, its own state, config and
ports) on the real Podman, a workspace of 26 compose shapes (a build, named and bind volumes, the file's own networks, a
non-root user, a read-only root, limits in the file and in om's labels, egress, an init job, anchors, a service with no
`container_name`, a folder with three services), and the lifecycle of all of them: start, start again, restart, stop,
backup, restore twice, preview and its removal, a stop the engine only pretends to do, rename, and a start with stale stored facts
(an egress address outside the network, unreadable records), after which every web folder must answer at once. It proves that the
user's own core and systemd units are unchanged. It found, the first time it ran: a preview of any workspace with a
`./data` volume refused by the `om-state` law; a second folder with the same service name replacing the first folder's
containers while om said "running"; a web folder nothing could reach started without a word; networks left behind by
`preview rm`; and an `om stop` that counted other folders' services. A rule that refuses must forbid only what is never
legitimate, and say why and what to change.

## Consequences

- A promise is not "met" until a test breaks the engine at every call and it holds. A fix without that test is not done.
- Each failure the proof finds is a bug in om, fixed in om. A stand-in that hides a failure is a bug in the stand-in:
  `down` removed a whole project, `up caddy` recreated every core container, and `compose ps` printed names instead of the
  JSON om reads, so every earlier run had passed without om looking at anything. All three were fixed there, behind
  environment switches (`FAKE_SCOPED_DOWN`, `FAKE_ONLY_SERVICES`, `FAKE_PS_JSON`, and the others in `proof_test.go`)
  so the hand-edited goldens stay as they are.
- The stand-in does not prove behaviour that only a real engine has (timing, restart policies, image pulls). Those stay
  covered by the real-engine runs and the verification of `om start`.
- The real engine found what the stand-in could not: a second core (`OM_CORE_PREFIX`) shared the first core's compose
  project, so its `om core start` removed the first core's containers. Fixed (the second core is `<prefix>_core`), with a
  unit test and a dry run on the real engine. The panel's `--make-secrets` button, `om start --make-secrets` and its
  refusal when a service has data were checked on a real engine too.
- Nothing is left open in the table: a new gap is a new row.
