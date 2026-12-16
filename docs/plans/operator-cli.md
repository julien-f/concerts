# Plan: the operator's CLI: snapshots, errors, finding people (slice 49)

Branch `operator-cli`. Breaking the CLI is allowed (owner, 2026-12-16): one operator, who deploys `bin/concerts` and `bin/admin` together (`make deploy`); `rollback` puts back only the binary (`deploy/admin:121-127`). Deleted before the merge.

## Problem

- `deploy/admin:177-188` snapshots before `delete-group` and `merge-members` only, recounting their arguments in shell; `delete-member` and `unfollow-venue` also lose data, unsnapshotted.
- A wrong call prints the whole usage (~40 lines) then `level=ERROR msg=fatal err="invalid arguments"` (`main.go:199,223`); outputs are uneven (`follow-venue` silent, `unfollow-venue` on `os.Stderr`, `main.go:544`).
- Finding a person takes `list-groups` then `list-members <group-id>` per group when the operator doesn't know the group (lost phone, `docs/operations.md:116-120`); `docs/later.md:38-43` asks for `list-accounts`.

## Items

1. ~~Members by id in the store.~~ Dropped after review (U1, O1, F1): see Dropped.
2. ~~`list-members` shows an `ID` column.~~ Dropped with 1.
3. ~~Member commands by id.~~ Dropped with 1.
4. ~~Account commands by id.~~ Dropped with 1.
5. **`list-accounts`**: per account its id, members (`"Léa" in group 1 "Les copains", "Léa B." in group 2 "Boulot"`, oldest group first), signed-in devices and last visit (latest `devices.seen_on`; `-` when none or never refreshed), accounts holding no member (after `release`) included as `-`. New store function returning one row per account and member, grouped in Go (F5: no `group_concat`, whose order is unspecified). Proven by: a store test and a CLI output test with an account across two groups, one with a device never seen, one holding no member and no device.
6. **Snapshot in Go.** A `snapshot` flag on `delete-group`, `delete-member`, `merge-members`, `unfollow-venue`; `cli.snapshot func() error`, called by each of them after its checks (group exists, name or venue matches, F2/O4) and just before it changes anything; a no-op unless `CONCERTS_SNAPSHOT_DIR` is set. File `<dir>/concerts-pre-<command>-<group-id>-<time>.db`, time `2006-01-02T150405` as today (`deploy/admin:184`), so the nightly pruning (`concerts-*.db`, 14 days) and `docs/operations.md:110` still match; prints `backup: <path>`. An existing file (same command and group within a second) makes `Backup` fail: error, nothing changed (O3/F6). A failed snapshot changes nothing. A merge refused for conflicting answers leaves its snapshot (the conflict is found inside the store's transaction; accepted). The usage's environment section lists the snapshotting commands, generated like `needsURL`'s. Proven by: Go tests of `delete-member` with a temp dir: the file exists and still holds the member; wrong name and unknown group: no file; missing dir: error, member kept; existing file: error, member kept; without the variable: no file; `TestCommands` checks the generated list.
7. **`deploy/admin` exports `CONCERTS_SNAPSHOT_DIR=backups`** for every command and loses its `delete-group | merge-members` case and usage lines (`deploy/admin:21-22`). After a rollback to a binary without it, admin refuses the snapshotting commands (`bin/concerts help` lacks `CONCERTS_SNAPSHOT_DIR`: « bin/concerts predates in-binary snapshots: redeploy », exit 2) (O1/F1). Proven by: `TestAdmin` rows (the stub logs the variable, for `delete-member` and `list-groups`; a stub help without it refuses `delete-group` without calling it), `TestAdminScript`'s `adminCommands` without `delete-group`/`merge-members`, `TestDeployNightlyBackup`'s count of `bin/concerts backup ` updated (O2).
8. **Errors.** `run` returns a usage error type that `main` maps to exit 2: wrong arguments to a known command print `usage: concerts <name> <args>` and its help on stderr; unknown or no command, the full usage. Any other error, a non-numeric group id included: `concerts: <err>` on stderr, exit 1 (no slog line; units' failures still reach the journal and `admin logs`) (F7, O5). The `server and development:` heading stays (`deploy/admin:13` cuts there). Proven by: `TestCommands` (usage error naming only that command, replacing its `"invalid arguments"` comparisons) and a child run checking exit 2 with the one-command usage, exit 1 with `concerts: ` for a non-numeric id and for a store error.
9. **Outputs.** Every changing command prints one line on stdout: `follow-venue` (`group 1 follows mc2: imported from the next sync`), `unfollow-venue`'s count to stdout. `rotate-secret` keeps its notes on stderr (the link alone on stdout, for copying). Proven by: `TestVenueCommands` checks both lines.
10. ~~verify-ui by id.~~ Dropped with 1: `set-operator` keeps its arguments.
11. **Docs**: `docs/operations.md` the snapshot sentence (four commands, in the binary), `find-member` in the Lost phone and member procedures, the rollback refusal; `docs/later.md` « Accounts in the operator's CLI » removed (`list-accounts` done, account ids as arguments dropped: `find-member`); `docs/design.md` slice 49; README `CONCERTS_SNAPSHOT_DIR`. Proven by: `grep -n 'delete-group and merge-members\|merge-members, it first' docs deploy` finds nothing stale; the docs name `find-member` and `list-accounts`.
12. **`find-member "<text>"`** (U3): every member whose name contains the text, case-insensitively (`name_key`, `%` and `_` escaped), across groups: group id, group name, member name, « compte »/« libre ». Accents are not folded (no new dependency). Proven by: a store or CLI test: a match in two groups, a case-only difference, `%` matching literally, no match printing only the header.

## Dropped

- Members and accounts by id (items 1-4, after review): every command acting on a person then needs the name too, as confirmation (U1: a mistyped id would sign out someone else or hand a code to another account), so `<member-id> "<name>"` saves nothing over `<group-id> "<name>"`, adds a lookup step, and has the old form's shape: after a rollback the old binary would read a member id as a group id (O1, F1). `find-member` covers not knowing the group.
- Noun-verb commands (`member rename`): taste, and a break of every doc example for little gain.
- `--json`: no consumer; scripts query SQL through `scripts/prod-query`.
- A flags library: a dependency, the table is enough.
- `help <command>`: the usage error already shows it.
- Accent folding in `find-member`: needs `golang.org/x/text` (approval); the name is usually typed as members write it.

## Open questions

- None.
