# ADR 0009 — Backups: a consistent copy into a plain folder, restored only after it checks out

- **Status:** accepted
- **Date:** 2026-12-02
- **Relates to:** ADR 0008 (the control panel shows them)

## Context

Every self-hosting tool people compare om with backs up data; om did not. A workspace's code is in git, but its
services' data is not: named volumes and the folders they mount. Under rootless Podman many of those files belong to
a container's sub-users, so the user cannot even read them directly.

## Decision

- `om backup` copies, for every compose folder (or one service), its **named volumes** and the **host folders inside
  the workspace that git does not track**. Left out, and listed in the manifest with the reason: folders with tracked
  files (git has them), single files, the workspace folder itself, anything outside it, anonymous volumes.
- The copy is made by a **helper container** from om's pinned Alpine image: `tar` with the volume or folder mounted
  read-only, `--network none`, a read-only root, `--cap-drop ALL` plus only what tar needs, and no SELinux relabelling
  of the user's folders (`label=disable`, for the helper only). Running inside the engine's user namespace keeps
  owners, modes and links exactly, and works the same inside a Podman VM.
- The services that hold data are **stopped during the copy** and started again in every case (through the engine's
  lifecycle, om's `oom_score_adj` rule). `--live` copies without stopping and says the copy is crash-consistent only.
- A backup is a folder `<OM_BACKUP_DIR>/<workspace>/<UTC stamp>/` (mode 0700): tar files plus `manifest.json`
  (om version, commit, every file's size and SHA-256). It is meant to be copied off the machine by the tool the user
  already has (borg, restic, rclone); om has no storage client.
- `om restore` **refuses a backup that does not check out** (sizes, hashes, plain file names, paths inside the
  workspace), asks for the workspace's name (or `--yes`), **backs up the current data first**, then empties and
  unpacks each volume and folder (recreating a missing volume with compose's labels) and starts what was running.
- Retention: `--keep` / `OM_BACKUP_KEEP` (7) newest readable backups per workspace, pruned only after a new one is
  written; a folder that cannot be read is never removed. `om backup schedule daily|weekly|monthly|yearly` (and `om schedule on <script> …` for a workspace script, with the same calendar words) uses om's scheduler: without a
  time it runs at an interval since the last run (`daily`, `weekly`), with `--at`, `--day`, `--month` it runs at that
  calendar time (systemd `OnCalendar`, launchd `StartCalendarInterval`, `schtasks`), and `yearly --every N` fires every year and
  lets the run itself skip the years in between, because no scheduler has an "every N years" (the last run is
  remembered in `<state>/backup-scheduled.last`).

## Consequences

- Data comes back with its owners on the same machine or another Linux host with the same default user namespace;
  a service that runs with its own `userns` mapping needs the same mapping where it is restored.
- Leaving a service out (2026-12-15): `om.backup=off` skips that service's volumes and data folders and lists them as
  left out on purpose; another service that uses the same volume still has it copied. Nothing about git changes: a
  folder with no repository is all data.
- Database dumps (2026-12-02): `om.backup.cmd` on a service is run inside its running container (`exec … sh -c`)
  and its stdout kept as `dump-<service>.out` in the backup, hashed like every file; the service is not stopped and
  its volumes and folders are not copied (listed as left out: a live copy of a database's files may not start, and
  the dump replaces them). A dump that fails or prints nothing fails the backup, which leaves nothing behind.
  `om restore` puts the other data back, starts the services, waits for the service to run (and be healthy, when it
  has a health check), then feeds the dump on stdin to `om.backup.restore`; without that label it prints where the
  dump is. Both labels are one line of at most 1024 characters. Generic, like the rest: om knows no database.
- Tested live on Linux rootless Podman; macOS and Windows (volumes inside the VM, folders shared from the host) are
  untested, like the rest of om there.
