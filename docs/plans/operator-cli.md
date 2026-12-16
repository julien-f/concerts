# Plan: the operator's CLI by member id (slice 49)

Branch `operator-cli`. Breaking the CLI is allowed (owner, 2026-12-16): one operator, who deploys `bin/concerts` and `bin/admin` together (`make deploy`). Deleted before the merge.

## Problem

- A person is designated by `<group-id> "<name>"` (`cmd/concerts/main.go:78-119`): two arguments, a quoted accented name over ssh; `docs/later.md:38-43`'s next step (also take `<account-id>`, picked by argument count, `main.go:218`) would make dispatch ambiguous.
- `deploy/admin:177-188` snapshots before `delete-group` and `merge-members` only, recounting their arguments in shell; `delete-member` and `unfollow-venue` also lose data, unsnapshotted.
- A wrong call prints the whole usage (~40 lines) then `level=ERROR msg=fatal err="invalid arguments"` (`main.go:199,223`); outputs are uneven (`follow-venue` silent, `unfollow-venue` on `os.Stderr`, `main.go:544`).

## Items

1. **Members by id in the store.** `store.Member` gains `GroupID` (in `memberColumns`, `internal/store/members.go:24`); `store.MemberByID(ctx, id)` returns it, or `ErrNotFound`. The CLI resolves an id, then calls today's store functions with group and name (no store rewrite). Proven by: a store test of `MemberByID` (found, unknown id).
2. **`list-members <group-id>` shows an `ID` first column.** Proven by: `TestListMembers` checks the column.
3. **Member commands by id**: `rename-member <member-id> "<new-name>"`; `merge-members <member-id> <into-member-id>` (refused across groups, and the same id twice); `delete-member <member-id> "<name>"` (the name confirms, case-insensitively, as `delete-group`'s does; a mismatch deletes nothing). Outputs name `member <id> "<name>" of group <id>`. Proven by: `cmd/concerts` tests: unknown id, non-numeric id, rename, delete with a wrong name refused then the right one, merge across groups refused, same-group merge with its conflict listing.
4. **Account commands by id**: `device-code`, `sign-out`, `release`, `set-operator` take `<member-id>`; `printAccount` and `sources` list each member as `#<id> "<name>" in group <id> "<group>"`. Proven by: `TestAccountCommands` and `TestOperatorCommands` rewritten by id, outputs compared whole.
5. **`list-accounts`**: per account its id, members (`#12 Léa (1 Les copains), #40 Léa B. (2 Boulot)`), signed-in devices and last visit (latest `devices.seen_on`, `-` if none), from one store query; accounts holding no member listed too. Account ids are shown, never typed: a member id reaches the account. Proven by: a test with two accounts, one across two groups, one with no device.
6. **Snapshot in Go.** A `snapshot` flag on `delete-group`, `delete-member`, `merge-members`, `unfollow-venue`. With `CONCERTS_SNAPSHOT_DIR` set, `run` writes `<dir>/concerts-pre-<command>-<time>.db` after the argument check, before the command, and prints `backup: <path>`; a failed snapshot runs nothing. The name stays under the nightly pruning (`concerts-*.db`, 14 days, `deploy/concerts-backup.service`). The usage's environment section lists the snapshotting commands, generated like `needsURL`'s. Proven by: a child `run` of `delete-member` with the variable: the file exists and still holds the member; a missing directory: error, member kept; without the variable: no file; `TestCommands` checks the generated list.
7. **`deploy/admin` exports `CONCERTS_SNAPSHOT_DIR=backups`** and loses its `delete-group | merge-members` case and usage line. Proven by: `TestAdmin` (stub `bin/concerts` logs the variable) and `TestAdminScript` with `adminCommands` updated.
8. **Errors.** Wrong arguments to a known command: `usage: concerts <name> <args>` and its help on stderr, exit 2; unknown or no command: the full usage, exit 2. Any other error: `concerts: <err>` on stderr, exit 1 (no slog line; the journal still captures stderr). Proven by: `TestCommands` (the usage error names only that command) and a child run checking exit codes 2 and 1 and the stderr text.
9. **Outputs.** Every changing command prints one line on stdout: `follow-venue` (`group 1 follows mc2: imported from the next sync`), `unfollow-venue`'s count to stdout. `rotate-secret` keeps its notes on stderr (the link alone on stdout, for copying). Proven by: `TestVenueCommands` checks both lines.
10. **verify-ui** calls `set-operator` with Léa's id, read from `list-members 2` (`scripts/verify-ui.mjs:267`). Proven by: `make verify-ui` passes.
11. **Docs**: `docs/operations.md` examples by id (`list-members <group-id>` gives it) and the snapshot sentence; `docs/later.md` « Accounts in the operator's CLI » removed; `docs/design.md` slice 49; README `CONCERTS_SNAPSHOT_DIR`. ADRs 0017/0018 stay as written (records of their time). Proven by: `grep -rn '<group-id> "<name>"' docs README.md` finds nothing outside ADRs and plans.

## Dropped

- Noun-verb commands (`member rename`): taste, and a second break of every doc example for little gain.
- `--json`: no consumer; scripts query SQL through `scripts/prod-query`.
- A flags library: a dependency, the table is enough.
- `help <command>`: the usage error already shows it.
- Account ids as arguments: a member id reaches the account; one designation only.
- Moving the store functions to ids: wider change for no behaviour gain.

## Open questions

- None blocking. Merge confirmation: ids only (snapshotted, refused across groups) rather than ids plus both names.
