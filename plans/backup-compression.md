# Off-server copies: a folder, a name, compressed

Branch: `backup-compression`, merged with `--no-ff`.

## Problem

`scripts/backup-pull <file>` makes the operator type a full file name each time, and stores the database raw. The user asked for: a folder argument with the name chosen by the script, a git-ignored `backups/` in the repo, and compressed copies. The obstacles raised earlier:
- `git worktree remove` deletes ignored files, so a `backups/` inside a worktree would lose copies;
- the checks (`check_db` in `scripts/prod-lib.sh`) and the upload read a plain SQLite file, so a compressed copy would need a decompressed temporary file, one more sensitive copy to clean up.

Measured on the newest nightly (`ssh … 'gzip -9c … | wc -c'`): 270 336 bytes raw, gzip -9 71 252 (3.8×), zstd -19 44 511, xz -9 41 212. gzip, zstd, xz, sha256sum and sqlite3 are on the server; gzip, zstd and sha256sum locally. The operator's checkout is on a LUKS-encrypted disk (`findmnt`).

Solution to the second obstacle: check where the bytes are raw (on the server), and carry a SHA-256 of the raw bytes across the compressed transfer. The local side only ever compresses or decompresses into a pipe, never into a file (but `prod-copy`, whose job is a raw file).

## Items

1. `scripts/prod-lib.sh`: checks run on the server.
   - `remote_quote` (the argument quoting loop of `scripts/admin`, moved here) quotes every remote argument: `scripts/admin`, `on_exit`'s `rm -f` (today ad hoc at `prod-lib.sh:54`), the `gzip -9c` and `cat >` commands, `remote_db` (S4).
   - `remote_db <path>`: one `ssh -n` (O3) printing `key=value` lines: `integrity` (`SELECT * FROM pragma_integrity_check(1)`, so one line; empty for a non-database), `groups_table`, `version` (`user_version`), `groups`, `subscriptions` (counted from a shell `if` on the server when the table exists, else `-1`: O3), `sha256` (first field of `sha256sum`). The file is opened `-init /dev/null -readonly -safe -batch -noheader -list -cmd 'PRAGMA trusted_schema=OFF'` (S5) as `file:<uri>?immutable=1`, the path URI-escaped (`%`, `?`, `#`, as `db_sql`) before `remote_quote` (S4). `immutable` only for the scripts' own `pull-*`/`offsite-*` files (O1, S2).
   - `live_version`: `user_version` of `data/concerts.db` read with plain `-readonly`, no URI, as `backup-restore:113` today: immutable would ignore the live `-wal` (O1, S2).
   - `remote_check`: fails with the current messages unless `integrity=ok` and `groups_table=1`. `sha_ok <a> <b>`: both exactly 64 hex characters and equal, else « checksum mismatch » (S1).
   - `on_exit` also `rm -rf "$tmpdir"` when set (O2, S8). `check_db` deleted; `db_sql` and `local_path` stay (`local_path` keeps a leading `-` from reaching gzip: O5; gzip calls also get `--`).
   - Proven by: shellcheck clean; harness cases: damaged, foreign, empty server file refused with their message; a path with `%`, `?`, space reaches the right file; `scripts/admin list-groups` and `scripts/prod-query` against production `cmp`-equal to the main checkout's scripts' output.

2. `scripts/backup-pull [folder]`.
   - Writes `<folder>/concerts-<UTC time>.db.gz`; refuses before any ssh a missing or non-writable folder, an existing target or `.part`. No folder: the main checkout's `backups/`, found with `GIT_DIR`/`GIT_WORK_TREE` unset and `git rev-parse --path-format=absolute --git-common-dir` from the script's directory (a bare repository refused), created mode 700; an existing one readable by group or others refused (« chmod 700 it »: S7, O8), its mode read with GNU `stat -c %a` (Linux only, documented: O11). A run from a worktree still lands in the main checkout, which `git worktree remove` never touches.
   - Flow: `admin backup backups/pull-…` → `remote_db` + `remote_check` → `ssh -n … 'gzip -9c -- backups/pull-…' > <name>.part` (ssh's exit is gzip's) → `gzip -t -- <name>.part` (trailing garbage: O4) and `sha_ok` of `gzip -dc -- <name>.part | sha256sum` against the server's → `ln`/`mv` → prints path, compressed size, group count. `umask 077`. The raw database never lands on the operator's disk.
   - Proven by: harness: default run from a worktree of a temp git repo lands in the main checkout's `backups/` (folder 700, file 600) and `gzip -dc` of it equals the server snapshot byte for byte; explicit folder with a space; missing folder, existing 755 and 750 default folders, existing target (same second) refused with no ssh; snapshot failing `remote_check`, stub corrupting the gzip stream, stub appending garbage, stub `sha256sum` printing nothing (server or local) each refused with no `.part` and no remote `pull-*`; SIGINT during the download same; interrupted snapshot still warns. One real run against production.

3. `scripts/backup-restore <file.db.gz>`.
   - Before any upload: stdin is a terminal; a plain `.db` refused with « close every program using it, then gzip -9k -- <file> » (gzip ignores a `-wal`: O6); `gzip -t --`; the raw size at most 1 GB, else refused (decompression bomb filling the server's disk: S6), counted as `gzip -dc | head -c <1 GB + 1> | wc -c` so a bomb is read only up to the cap (O12); the raw SHA-256 (`gzip -dc | sha256sum`).
   - Upload: `remote` and `pending=1` set first (O7, S3), then `gzip -dc -- <file> | head -c <1 GB + 1> | ssh … 'umask 077; set -C; cat > backups/offsite-….db'` (noclobber: S3; the cap rides the upload too, S6), `pending=` as soon as the pipe returns, whatever its status, so only an interrupted upload warns (O10). Then `remote_db` on the upload: `sha_ok` against the local hash (catches a failed `gzip -dc`, which the pipe hides, and a file swapped after hashing), `remote_check`, `version` not above `live_version`, warning when `subscriptions=0`. Then the confirmation with the host and the verified group count, then `admin restore` as now. Any refusal deletes the upload (`on_exit`); a failed or interrupted restore keeps and names it, as now. The confirmation comes after the upload so it shows verified figures; a declined restore leaves nothing on the server.
   - The `-wal`/`-journal` sibling refusal goes: a `.gz` has none, and the server checks the exact bytes it will restore. Usage still says « a copy you pulled yourself » (S11).
   - Proven by: harness: success replaces the live database, upload removed; not a terminal, plain `.db`, not gzip, truncated gzip, over the 1 GB cap (gzip of 1 GB + 1 zero bytes, about 1 MB), damaged or foreign database, newer `version`, declined confirmation each refused, upload (if any) removed; stub dropping bytes from the upload → mismatch, refused, upload removed; SIGINT during the upload → nothing left or named; no subscriptions warns; failing and interrupted restore keep and name the upload. Not run against production.

4. `scripts/prod-copy`: `umask 077` (O2); `tmpdir=$(mktemp -d prod.db.tmp.XXXXXX)` next to `prod.db`, not in `/tmp` (S8; git-ignored by `*.db*`), removed by `on_exit`; `backup-pull "$tmpdir"`, `gzip -dc` into `prod.db.new`, the guarded `DELETE`, `mv` as now.
   - Proven by: harness: `prod.db` mode 600, no subscriptions, the server's groups; failing pull, failing `DELETE`, SIGINT during the pull each keep the old `prod.db` and leave no `prod.db.new` nor temp folder. One real run.

5. Docs. `.gitignore` gains `/backups/`. `docs/operations.md` « A copy off the server » and « Restore a backup »: the default folder and `scripts/backup-pull /media/…` for another disk; the checks now run on the server, on the uploaded copy, before the confirmation (S5); to open a copy `(umask 077; gzip -dc -- copy.db.gz > copy.db)`, then delete it (S10); the main checkout must be on an encrypted disk, and is read by editors, indexers, agents and laptop backup tools (S7); `git clean -fdx` and `git stash -a` in the main checkout delete or move `backups/` (S7); Linux tools (`sha256sum`, GNU `stat`): not for macOS as is (O9). `CLAUDE.md` Structure updated.
   - Proven by: reading the diff; every command the docs give runs in the harness or was run.

6. Harness (scratchpad, as for the previous branch): `scp` stub dropped, `ssh` stub passes stdin; a temp git repo with one worktree; stubs that corrupt, truncate or extend streams, drop upload bytes, or silence `sha256sum`.
   - Proven by: every case above seen failing against the current `main` scripts where the behaviour is new, passing on the branch.

## Dropped

- zstd (44 KB vs gzip's 71 KB on today's 270 KB): gzip is on every system and at this size the difference is irrelevant; switch if copies reach megabytes.
- A decompressed temporary file for local checks: one more sensitive copy to clean up; the server checks the raw bytes and the SHA-256 proves the transfer.
- Python's `sqlite3.deserialize` to check in memory: a new language in the scripts for a check the server can run.
- Compressing locally after a raw download: the raw copy would land on disk first.
- Hashing the upload stream itself through a FIFO or `tee` (S9): the server compares the uploaded bytes with the local hash, so a file swapped between the passes is refused anyway.
- Confirmation before the upload (O open question): it could only show unverified figures; a declined restore deletes the upload.
- A `.sha256` sidecar (S open question): gzip's CRC and `gzip -t` cover disk corruption.
- Pruning old local copies: the operator's call for now.

## Open questions

- None.
