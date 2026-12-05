# Off-server copies: a folder, a name, compressed

Branch: `backup-compression`, merged with `--no-ff`.

## Problem

`scripts/backup-pull <file>` makes the operator type a full file name each time, and stores the database raw. The user asked for: a folder argument with the name chosen by the script, a git-ignored `backups/` in the repo, and compressed copies. The obstacles raised earlier:
- `git worktree remove` deletes ignored files, so a `backups/` inside a worktree would lose copies;
- the checks (`check_db` in `scripts/prod-lib.sh`) and the upload read a plain SQLite file, so a compressed copy would need a decompressed temporary file, one more sensitive copy to clean up.

Measured on the newest nightly (`ssh … 'gzip -9c … | wc -c'`): 270 336 bytes raw, gzip -9 71 252 (3.8×), zstd -19 44 511, xz -9 41 212. gzip, zstd, xz, sha256sum and sqlite3 are on the server; gzip, zstd and sha256sum locally.

Solution to the second obstacle: check where the bytes are raw (on the server), and carry a SHA-256 of the raw bytes across the compressed transfer. The local side only ever compresses or decompresses into a pipe, never into a file.

## Items

1. `scripts/prod-lib.sh`: run checks on the server instead of locally.
   - `remote_db <path>`: one ssh running `sqlite3 -init /dev/null -readonly -safe -batch -noheader -list "file:<path>?immutable=1"` on the server; prints `integrity`, whether `groups` exists, `user_version`, the group count and the push subscription count (`-1` when the table is missing), plus `sha256sum` of the file. `remote_check <path>` fails with the current messages unless integrity is `ok` and `groups` exists.
   - The argument quoting loop of `scripts/admin` moves here (`remote_quote`), used by `scripts/admin` and `remote_db`; paths are the scripts' own (`backups/pull-…`, `backups/offsite-…`, `data/concerts.db`) but quoted anyway.
   - `check_db` and `local_path` are deleted (no local check, no `scp` left); `db_sql` stays for `prod-copy`.
   - Proven by: shellcheck clean; harness (below) cases for a damaged, foreign and empty server file refused with their messages; `scripts/admin list-groups` and `scripts/prod-query` against production give the same output as before (`cmp` with the main checkout's scripts).

2. `scripts/backup-pull [folder]`.
   - Writes `<folder>/concerts-<UTC time>.db.gz`; refuses a missing or non-writable folder before any ssh. No folder: the main checkout's `backups/` (`git rev-parse --path-format=absolute --git-common-dir` run from the script's directory, as `scripts/ui-lib.sh` finds the shared tools), created mode 700 if missing; so a run from a worktree still lands in the main checkout, which `git worktree remove` never touches.
   - Flow: `admin backup backups/pull-…` (as now) → `remote_check` and the raw SHA-256 → `ssh … 'gzip -9c backups/pull-…' > <name>.part` (ssh's exit is gzip's) → `gzip -dc <name>.part | sha256sum` must equal the server's (a truncated or corrupt stream changes it; no pipefail needed) → `ln`/`mv` as now → prints the path, compressed size and group count. The raw database never lands on the operator's disk.
   - Cleanup unchanged (remote `pull-*` deleted on any exit, `.part` deleted); the file is `umask 077`.
   - Proven by: harness: default run from a git worktree of a temp repo lands in the main checkout's `backups/` (mode 700 folder, 600 file); `gzip -dc` of it equals the server snapshot byte for byte; explicit folder; missing folder refused with no ssh; a stub `ssh` corrupting the gzip stream → refused, no `.part`, no remote `pull-*`; SIGINT during the download → same; interrupted snapshot still warns. One real run against production.

3. `scripts/backup-restore <file.db.gz>`.
   - Before any upload: stdin is a terminal; `gzip -t <file>`; the local raw SHA-256 (`gzip -dc | sha256sum`).
   - `gzip -dc <file> | ssh … 'umask 077; cat > backups/offsite-…db'`; then `remote_db` on the upload: SHA-256 must match the local one (catches a failed `gzip -dc`, which the pipe hides), `remote_check`, `user_version` not above the live database's, warning when push subscriptions are `0`. Then the confirmation (host, group count), then `admin restore` as now. Any refusal deletes the upload (`on_exit`), a failed or interrupted restore keeps and names it, as now.
   - The `-wal`/`-journal` refusal goes: a `.gz` has no sibling log, and the server checks the exact bytes it will restore. A plain `.db` is refused with « compress it first: gzip -9 <file> » (only `prod.db`-like files are plain now).
   - Proven by: harness: success replaces the live database, upload removed; not a terminal, not gzip, truncated gzip, damaged or foreign database, newer `user_version`, declined confirmation each refused, upload (if any) removed; no subscriptions warns; failing and interrupted restore keep and name the upload. Not run against production.

4. `scripts/prod-copy`: `backup-pull` into a `mktemp -d` folder (mode 700, deleted on exit), then `gzip -dc` into `prod.db.new`, the guarded `DELETE`, `mv` as now.
   - Proven by: harness: `prod.db` has no subscriptions and the server's groups; failing pull or `DELETE` keeps the old `prod.db`, leaves no `prod.db.new` nor temp folder. One real run.

5. `.gitignore` gains `/backups/`; `docs/operations.md` « A copy off the server » and « Restore a backup »: the default folder, `scripts/backup-pull /media/…` for another disk, `gzip -dc copy.db.gz > copy.db` to open one (then delete it), and that `git clean -fdx` in the main checkout deletes `backups/`; the encrypted-disk and out-of-sync-folders warnings stay. `CLAUDE.md` Structure updated.
   - Proven by: reading the diff; every command the docs give runs in the harness or was run.

6. Harness (scratchpad, as for the previous branch): `scp` stub dropped, `ssh` stub passes stdin; a temp git repo with one worktree for the default folder case; stubs that corrupt the gzip stream or fail `sha256sum`.
   - Proven by: every case above seen failing against the current `main` scripts where the behaviour is new, passing on the branch.

## Dropped

- zstd (44 KB vs gzip's 71 KB on today's 270 KB): better ratio, but gzip is on every system, ssh streams it without extra flags, and at this size the difference is irrelevant; switch if copies reach megabytes.
- A decompressed temporary file for the local checks: one more sensitive copy to clean up; the server checks the raw bytes and the SHA-256 proves the transfer.
- Python's `sqlite3.deserialize` to check a copy in memory: a new language in the scripts for a check the server can run.
- Compressing on the operator's side after a raw download: the raw copy would land on disk first.
- Pruning old local copies: the operator's call for now; a count or age limit can come once copies pile up.

## Open questions

- None.
