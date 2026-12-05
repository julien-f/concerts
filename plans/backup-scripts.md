# Manual off-server backup and restore from the checkout

Branch: `backup-scripts`, merged with `--no-ff`.

## Problem

First step toward `docs/later.md` « Off-server backups and failure alerts »: from a checkout, take a fresh copy of the production database onto the operator's machine, and restore such a copy, one command each. Today `scripts/admin backup <file>` and `scripts/admin restore backups/…` only act on files on the server; `scripts/prod-copy` downloads the nightly snapshot but deletes the push subscriptions (not a backup); the upload is a hand-written `scp` in `docs/operations.md` (« Restore a backup »).

## Items

1. `scripts/backup-pull <file>` (POSIX sh, host lookup and `ssh -n -T` as `scripts/prod-copy`). `<file>` required and must not exist (as `admin backup`); no default location: the copy holds names, answers, the VAPID private key and push endpoints, so the operator picks where it lives (encrypted disk), and a default inside the checkout would sit in worktrees whose `git worktree remove` deletes ignored files. Remote: `scripts/admin backup backups/pull-<UTC time>.db` (fresh `VACUUM INTO`), `scp` to `<file>.part`, `sqlite3 -init /dev/null -batch -noheader -list … 'PRAGMA integrity_check'` must print `ok`, then `mv` to `<file>`; local `umask 077`. The remote `pull-…` file is deleted once created whatever happens (trap on EXIT); a `.part` is deleted on failure. Prints the path and size.
   Proven by: shellcheck clean; a fake host in the scratchpad (stub `ssh`/`scp` in `PATH` running `deploy/admin` with a built `bin/concerts` in a temp home): file present, `integrity_check` ok, no `pull-*` left in the fake `backups/`; existing `<file>` refused before any `ssh`; a failing `scp` leaves neither `.part` nor remote file. Then one real run against production, and `list-groups` on the copy.

2. `scripts/backup-restore <file>`. Local `<file>` must exist and pass `integrity_check` before anything touches the server. `scp` (no `-p`: fresh date) to `backups/offsite-<UTC time>.db` (not `concerts-`: the nightly pruning would take it), then `scripts/admin restore backups/offsite-…` (stops everything, keeps the live DB as `data/concerts.db.pre-restore-<time>`, restores, restarts, checks `/healthz`). On success, deletes the uploaded file (`restore` copied it); on failure keeps it and prints the `scripts/admin restore …` line to retry. No confirmation prompt, as `scripts/admin restore`.
   Proven by: shellcheck clean; the fake host with `sudo` stubbed (systemctl no-op) and the health check satisfied: live DB replaced by the copy's content, uploaded file removed; a corrupt or missing local file refused before any `ssh`/`scp` call; a failing restore keeps the uploaded file and prints the retry line. Not run against production.

3. Docs: `docs/operations.md` « Backup » and « Restore a backup » name the two scripts (replacing the hand-written `scp` line) with the warning on where copies live; `CLAUDE.md` Structure's `scripts/` list gains both; `docs/later.md` notes the manual first step.
   Proven by: reading the diff; every command the docs give exists in the scripts' usage.

## Dropped

- One script with subcommands, or commands in `deploy/admin`: they run on the operator's machine, not the server; two scripts match `prod-copy`/`prod-query`.
- Encrypting copies in the scripts: left to the disk (decided with the user).
- Reusing the newest nightly instead of a fresh snapshot: up to a day stale; a manual backup before a risky step wants a fresh one.
- Periodic pulls and alerts: stay in `docs/later.md`.

## Open questions

- None.
