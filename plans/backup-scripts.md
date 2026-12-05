# Manual off-server backup and restore from the checkout, and scripts upkeep

Branch: `backup-scripts`, merged with `--no-ff`.

## Problem

First step toward `docs/later.md` « Off-server backups and failure alerts »: from a checkout, take a fresh copy of the production database onto the operator's machine, and restore such a copy, one command each. Today `scripts/admin backup <file>` and `scripts/admin restore backups/…` only act on files on the server; `scripts/prod-copy` downloads the nightly snapshot but deletes the push subscriptions (not a backup); the upload is a hand-written `scp` in `docs/operations.md:173`. The user also asked for upkeep of the existing scripts (merge, split, delete, add) in the same branch.

## Items

1. `scripts/backup-pull <file>` (POSIX sh, sourcing item 4's `prod-lib.sh`).
   - `<file>` required; refused before any `ssh` if it or `<file>.part` exists, or its directory is missing or not writable (O7, S4). No default location: the copy holds names, answers, the VAPID private key and push endpoints, so the operator picks where it lives, and a default inside the checkout would sit in worktrees whose `git worktree remove` deletes ignored files. A relative path gets `./` in front for `scp` (`a:b.db`, `-x.db`: O4, S2).
   - Remote: `scripts/admin backup backups/pull-<UTC time>-$$.db` (fresh `VACUUM INTO`; `$$` so two runs never share a name, S7). The remote file is deleted only once this run's `backup` succeeded (S7), in an EXIT trap that keeps `$?`; `trap 'exit 130' INT`, `'exit 143' TERM`, `'exit 129' HUP` make dash run it on signals (O2, S1); if the remote `rm` fails it prints « remote copy left: backups/pull-… » on stderr, and « may be left » when ssh dropped during `backup` (exit 255, O13).
   - Local: `umask 077`, `scp` to `<file>.part`, item 4's `check_db` on it, then `ln <file>.part <file> && rm <file>.part` (never replaces a file created meanwhile, O7, S4), falling back to `[ -e <file> ] || mv` where hard links fail (FAT, some FUSE mounts: O11); `.part` deleted on any failure. Prints the path, `wc -c` size (O8) and group count.
   - Proven by: shellcheck clean; a fake host in the scratchpad: `PATH` stubs for `ssh` (runs the command with `sh` from a temp home holding `deploy/admin` as `bin/admin` and a built `bin/concerts`), `scp` (maps `host:` to that home), `systemctl` (`show`/`cat` used at `deploy/admin:49-54`), `sudo` and `curl`; `DEPLOY_HOST` from the environment (O3, S8). Cases: success (file mode 600, `check_db` passes, no `pull-*` left remotely); existing `<file>`, existing `.part`, missing directory refused with no `ssh` call; failing `scp`, failing check, SIGINT sent from the stubbed `scp`: neither `.part` nor remote file left; failing cleanup `rm` prints the leftover path; `a:b.db` lands locally. Then one real run against production and `list-groups` on the copy.

2. `scripts/backup-restore <file>`.
   - Before touching the server: `<file>` passes `check_db`; refused if `<file>-wal` or `<file>-journal` exists, since `scp` would send the main file alone (S3a, O5); its `user_version` (migration count) must not exceed the server's, read with `ssh … sqlite3 -init /dev/null -readonly -batch -noheader -list data/concerts.db 'PRAGMA user_version'` and refused unless a bare integer (R4), else the restored service would refuse it after stopping (O open question); a warning when `push_subscriptions` is empty (`prod.db`, a dev database: S3b, O9).
   - A confirmation naming the host and the copy's group count, read on stdin, refused when stdin is not a terminal (R3, O12; no override variable: no scripted restore is needed), unlike `scripts/admin restore`: that one takes only files already in the server's `backups/`, this one any local file (S open question, O9).
   - `scp` (no `-p`: fresh date; `./` prefix as item 1) to `backups/offsite-<UTC time>-$$.db` (not `concerts-`: the nightly pruning would take it), then `scripts/admin restore backups/offsite-…`, its messages passed through untouched and its exit code kept (O6, S6). On success the uploaded file is deleted; on failure it is kept and its path printed, with no retry line (after `stop_all` a retry would move the restored database aside again).
   - Proven by: shellcheck clean; the fake host of item 1, `sudo` stub making `systemctl` a no-op and the health check pass: live DB replaced by the copy's content, uploaded file removed, previous DB kept as `data/concerts.db.pre-restore-*`; missing, empty, non-concerts SQLite file, `-wal` sibling, newer `user_version` declined confirmation and stdin not a terminal each refused before any `scp` (accept and decline driven through `script` for a pty); empty `push_subscriptions` warns; a failing restore keeps the uploaded file, prints its path and exits non-zero. Not run against production.

3. Docs. `docs/operations.md` « Backup » and « Restore a backup » name both scripts, replacing the hand-written `scp`; copies: keep them out of synced or cloud folders, delete them once done, restore only a copy you pulled yourself (also in `backup-restore`'s usage); a lost copy exposes names and answers, and the VAPID key with the endpoints lets its holder push to members' phones, with no rotation yet (also under « Leaked link »; rotation recorded in `docs/later.md`); a leftover `pull-*`/`offsite-*` on the server is deleted by hand (S9). The check by hand lists `backups/concerts-*` so leftovers don't hide the newest nightly (`operations.md:102`, O10). `CLAUDE.md` Structure lists the new scripts and `prod-lib.sh`; `docs/later.md` notes the manual first step.
   - Proven by: reading the diff; every command the docs give exists in the scripts' usage.

4. `scripts/prod-lib.sh`, sourced: the `DEPLOY_HOST` lookup copied today in `scripts/admin`, `prod-copy` and `prod-query` (and needed by items 1, 2), and `check_db <file>`: `test -s`, then `sqlite3 -init /dev/null -readonly -safe -batch -noheader -list` (fails on a missing file instead of creating one, refuses `.shell`/ATTACH from a hostile file: O1, S5) printing `ok` for `integrity_check` and finding the `groups` table; no `-wal`/`-shm` left beside the file. Those three scripts source it instead.
   - Proven by: shellcheck clean; `scripts/prod-query 'select count(*) from groups'` and `scripts/admin list-groups` against production give the same answers as before; `check_db` cases run in item 1's harness: 0-byte, missing, non-concerts, corrupt file refused; a real `bin/concerts backup` output and a WAL-mode file pass, leaving no `-wal`/`-shm` (R2, O16).

5. `scripts/prod-copy` built on `backup-pull`: removes a stale `prod.db.new` and `.part` (O14), pulls a fresh snapshot to `prod.db.new`, deletes its push subscriptions, then replaces `prod.db` (and drops its `-wal`/`-shm`); a trap (EXIT and signals) deletes `prod.db.new` until it is renamed, so real endpoints never stay in the checkout (R1). It gains the checks and cleanup of item 1, loses its own `scp` path, and stops depending on last night's snapshot.
   - Proven by: one real run; `prod.db` has 0 push subscriptions and the same group count as `scripts/prod-query`; harness: a failing pull or a failing `DELETE` leaves the previous `prod.db` in place and no `prod.db.new`; a stale `prod.db.new.part` does not block the next run.

6. Small fixes: `scripts/measure-scroll.sh`'s `PAGE` error goes to stderr; `# shellcheck shell=` directives in `scripts/ui-lib.sh` and `deploy/lib.sh`, and `source=` hints in their callers, so `shellcheck -x -S warning` on `scripts/` and `deploy/` reports 0.
   - Proven by: `shellcheck -x -S warning scripts/admin scripts/prod-* scripts/backup-* scripts/*.sh deploy/admin deploy/*.sh` exit 0 (O15).

7. `scripts/og-image.mjs` finds the shared tools itself (the main checkout's `bin/tools`, as `ui-lib.sh` computes it) when no argument is given, so the usage drops the hand-typed path.
   - Proven by: `node scripts/og-image.mjs` with no argument regenerates the PNGs byte-identical (`git status` clean) and `TestPreviewImages` passes.

## Dropped

- One script with subcommands, or commands in `deploy/admin`: they run on the operator's machine, not the server; separate scripts match `prod-copy`/`prod-query`.
- Encrypting copies in the scripts: left to the disk (decided with the user).
- Reusing the newest nightly instead of a fresh snapshot: up to a day stale; a manual backup before a risky step wants a fresh one.
- Uploading a fresh `VACUUM INTO` of the local file instead of refusing a `-wal` sibling (S3a): the uploaded bytes would no longer be the checked ones; refusing is simpler.
- Periodic pulls and alerts: stay in `docs/later.md`.
- shellcheck in `make lint`: a new tool, not in ADR 0004; proposed to the user separately.
- `scripts/prod-mem` (untracked in the main checkout): not this branch's; it can source `prod-lib.sh` once committed.

## Open questions

- None.
