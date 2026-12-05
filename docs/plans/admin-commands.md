# Admin commands: plan

Branch `admin-commands`, merged with `--no-ff`; this file is deleted just before the merge, its decisions moving to the merge commit's body. Chosen with the user (2026-12-05): add `rename-group`, `delete-group` (exact name required, backup taken by admin), `merge-members` (refused on conflict); one source for the help text.

## Problem

- A group cannot be renamed or deleted (production group 2: 1 member, 0 concerts, a leftover test).
- A member who signed up under two names can only be deleted, losing that name's answers.
- `deploy/admin` copies `concerts`' usage by hand and has drifted: `list-members` is missing from it, and `TestUsage`'s list misses it too.
- `scripts/admin demo` (or `serve`, `serve-demo`) passes through to production: `demo` adds a demo group there.

## Items

1. **Command table** (`cmd/concerts/main.go`): one `[]command{name, args, help, section, nargs, needsURL, run}` drives both dispatch and usage; sections: groups, members, venues, timers, database, development (heading « development (refused by admin) »), then the environment text as today. `concerts help` (`-h`, `--help`) prints it on stdout, exit 0; bad arguments print it on stderr as now.
   Proven by: a table test: every command's wrong arity returns « invalid arguments », every command appears in `help`'s output; `TestUsage`'s hand list deleted.
2. **`deploy/admin`**: its usage keeps only what it handles itself (sync, notify, logs, deploy, rollback, restore, delete-group's backup), followed by `bin/concerts help` verbatim (its development heading says admin refuses them); `serve`, `serve-demo`, `demo` are refused with exit 2.
   Proven by: a Go test reading `deploy/admin`: each of its own `case` labels appears in its usage; the three dev commands sit in a refusing `case`.
3. **`rename-group <group-id> "<new-name>"`**: `web.CleanGroupName`, `store.RenameGroup` (`ErrNotFound`); names need not be unique.
   Proven by: store test (renamed, unknown id); cmd test (invalid name refused, nothing written).
4. **`delete-group <group-id> "<name>"`**: `store.DeleteGroup` deletes only if the stored name equals `<name>` exactly (else an error naming the actual name, or not found); foreign keys cascade to members, concerts, statuses, revisions, push subscriptions, followed venues; prints counts of members and concerts deleted. `admin delete-group` first writes `backups/concerts-pre-delete-group-<id>-<time>.db` (pruned with the dailies after 14 days, restorable with `admin restore`) and prints its path.
   Proven by: store test (every table empty for the deleted group, another group untouched, wrong name deletes nothing); the admin backup step by the item 2 test reading the script.
5. **`merge-members <group-id> "<kept>" "<absorbed>"`**: one transaction in `store.MergeMembers`; refuses when both names answered the same concert, listing those concerts (artist, date), changing nothing; else moves statuses, `concerts.created_by`, `concert_revisions.edited_by`, push subscriptions; `seen_on` and `reminded_on` take the later of the two; `push_kinds` stays the kept member's; deletes the absorbed member. Unknown name or same member: error. Prints counts moved.
   Proven by: store tests per moved kind, the conflict refusal (database unchanged), unknown and identical names; cmd test for the conflict message.
6. **Docs**: `docs/operations.md` (rename a group, delete a group with its backup, merge two names; `scripts/admin help`), `docs/design.md` slice 1 command list.
   Proven by: `grep` of each new command in both docs; `make check`; the three commands run on a `scripts/prod-copy` copy (`CONCERTS_DB=prod.db`), never production.

## Dropped

- merge-members keeping the kept name's answer, or the most engaged one, on conflict: the user chose refusal.
- delete-group by id only: a typo on the id would delete another group.

## Open questions

None.
