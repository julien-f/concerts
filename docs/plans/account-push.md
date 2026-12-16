# Notifications per device and per account: plan

Branch: `account-push` (slice 51), merged with `--no-ff`; this file is deleted just before the merge, its decisions moving to the merge commit and `docs/design.md`.

## Problem

- Setting notifications up costs groups × devices actions: « Activer » subscribes one group on one device (`Store.Subscribe`, `internal/store/push.go:51`), and the kinds are chosen per member, so again per group (`members.push_kinds`, `SetPushKinds`).
- Production (2026-12-16, `scripts/prod-query`): 5 accounts, 7 devices, 6 push rows on 4 devices. One account has 3 groups and 3 devices: 4 rows of its 9 possible. Every account will pay it as groups grow.

## Decisions

- **One « Activer » per device** (proposed 2026-12-16): it subscribes this browser in every group of the account whose group cookie the request carries (a notification opens `/n/<group id>`, which needs that cookie). A group joined later on a subscribed device gets its row at the page load's refresh, since the device already has rows of this endpoint. So the actions fall to one per device; the browser's permission is per device anyway.
- **« Désactiver » is per device**: it deletes every row of this endpoint for this device, and the browser drops its subscription. No per-group on/off state: to silence one group, its own kinds are emptied (below).
- **Kinds: one account-wide setting, overridable per group** (owner, 2026-12-16): `accounts.push_kinds` is the default; `members.push_kinds` becomes nullable, NULL following the account. The notifier reads `coalesce(members.push_kinds, accounts.push_kinds)`.
  - Migration: an account takes its lowest-id member's kinds; its members with the same kinds become NULL, the others keep theirs as an override. Lossless. Members without account keep theirs (no device, so no rows).
  - New member: NULL. New account: today's new-member default (`added reminders tickets`).
- **UI on « Quoi de neuf »**: an account with one group sees the checkboxes as today (they edit the account's setting). With several: « Me prévenir pour » offers « Comme dans tous mes groupes » or « Rien que pour <groupe> », the checkboxes editing the chosen one; going back to the first drops the override. « Nouvelles sorties à l'affiche » keeps its current rule (offered where the group follows a venue). Wording checked on a mockup by the owner before the templates.

## Items

1. **Migration and store**: `0034_account_push.sql`; `Subscribe` takes the list of groups; `Unsubscribe` per device; kinds read and written at both levels. Proven by: store tests (subscribe in 2 groups at once; refresh adds a group joined later only for a device already subscribed; unsubscribe removes all of the device's rows, not another device's; effective kinds with and without override), and the migration applied to `prod.db` with the rewritten rows checked (CLAUDE.md).
2. **Handlers**: `…/push` reads the request's group cookies, keeps those of the account's groups; `…/push/delete` per device, its `elsewhere` answer dropped if no longer needed; `…/push/kinds` takes the scope. Proven by: `newTestServer` table tests (cookies of 2 groups, one of a group the account isn't in, none), the no-JS POST still 303.
3. **`push.js` and templates**: one « Activer » subscribes all; the scope choice; the « J'y vais » offer unchanged (it already tests this group's row). Proven by: `make verify-ui` and `make shots-diff`.
4. **Notifier**: effective kinds. Proven by: `internal/push` tests with an override and without.
5. **Docs**: `docs/design.md` (Notifications sur cet appareil, schema, routes, slice 51), ADR 0013's « opt-in per device » line, `docs/later.md` if an item is done. Proven by: `make check` (doc links) and a read of each changed section against the code.

## Dropped

- A per-group on/off kept as a refusal: more state, and the load's refresh must know not to re-add the group; emptying the group's own kinds does the same.
- Subscribing every group of the account, cookie or not: a notification of a group this browser has no cookie for opens « Page introuvable ».

## Open questions

- The operator's alerts (ADR 0018) use which rows: make sure a per-device « Désactiver » doesn't silently stop them without saying so on `/status`.
- `MaxSubscriptions` (10 per member) still makes sense when one tap fills several groups.
