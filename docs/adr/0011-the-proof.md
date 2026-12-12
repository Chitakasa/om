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
failure of one call inside the command, not a sample of them. Two neighbouring calls failing together (`FAKE_FAIL_AT=k,j`,
`OM_PROOF_PAIRS=1`, every second pair) were run for every proof below and all held. An engine that answers wrongly
instead of failing, and two calls far apart failing together, are not covered. A stand-in is only as faithful as its code, so the same
promises are checked against a real engine before a release.

**Where it stands (2026-12-12).**

| Command | Promises checked at every call point | Found and fixed |
|---|---|---|
| `start` (and `restart`) | 1, 2, 3, 4, 5 (also a start of what is already up, which disturbs nothing at any call) | "✓ running" was printed for a folder om had not been able to look at |
| `stop` | 1, 2, 3, 5 (a stop of what is stopped changes nothing) | a failed `compose down` was ignored and om printed "stopped" |
| `sync` | 1, 2, 3, 4 (a refused commit is never delivered), 5 (a sync with nothing new makes no engine call), and 6 (a release that does not come up is rolled back) | none |
| `rollback` | 1, 2, 3 | none |
| `restore` | 1, 2, 3 (a service that did not start again is named) | none |
| `update` | 1, 2, 3 at every call point (93) and the rebuild step at its call; 4 (a refused file is never delivered) at every call | a failed source refresh or rebuild ended with "all healthy" and exit 0 |
| `status`, `ports`, `routes`, `logs`, `core status`, `doctor`, `check`, `secrets list`, `policy check`, `labels` | 2 (nothing changes) | none |

Not covered: promise 5 (idempotent) for `rollback`, `restore` and `update` (each changes what it runs by its
nature), two calls far apart failing together, and any command not listed. Nothing in om or its docs may claim
more than this table.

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
- The next work is the rows of "Not covered".
