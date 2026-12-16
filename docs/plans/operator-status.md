# Backup alerts and the operator's status page: plan

Branch: `operator-status` (slice 48), merged with `--no-ff`; this file is deleted just before the merge, its decisions going to the merge commit's body. What lasts goes into ADR 0018 (amended), `docs/design.md`, `docs/operations.md`. Source: `docs/later.md` (« The operator's problem notifications, improved », asked by the owner on 2026-12-16; « Off-server backups and failure alerts »: « a backup alert could reuse them »). Reviewed 2026-12-16 (ids S store and operations, W web, U the operator).

## Problem

- The nightly backup (`deploy/concerts-backup.service`, 04:00) can fail (full disk, a locked database) and nobody sees it until a copy is needed. A server down, by contrast, is reported by members quickly.
- An alert today opens the operator's oldest group (`/n/<id>`): to see what broke, which sources are failing since when, or why alerts wait, the operator needs ssh (`scripts/admin sources`, `logs`).
- Production (2026-12-16): no ERROR line in a week of logs (3 509 lines; 7 « data check » and 1 « ticketing page unread » warnings), so app errors are not this slice's target.

Criteria: a failed or missing backup reaches the operator within a day; an alert is understood from the phone without ssh; no false alarm from manual or pre-deploy snapshots; no new dependency nor outside account; little new code, reusing ADR 0018's state per source.

Chosen (owner, 2026-12-16): backup alerts through the source mechanism, plus an operator-only status page that alerts open.

## Decisions

- **The backup is a source** (`store.BackupSource = "backup"`), like `sync`: kept by `DropSources` (`internal/store/sources.go:95`). Kinds: `failed` (the nightly snapshot failed: alert at once) and `stale` (no good nightly snapshot for 36 h, checked by `notify` as `sync`'s, `sources.go:69`; never on a database with no good one yet; a source already failing never turns stale, so `failed` and `stale` never both fire). Kinds documented on the Go constants (`sources.go:17-23`): migration 0032's comment cannot change (S6).
- **Only the nightly snapshot counts** (S1): a new command `nightly-backup <file>` (the command table matches by argument count, `cmd/concerts/main.go:218`, so no `--nightly` flag) runs the same snapshot and records ok or `failed`; plain `backup` (manual, pre-command, pre-deploy in `deploy/admin:106,181`, `scripts/backup-pull:37`) records nothing, so it cannot hide a failing nightly run.
- **Errors** (S5): snapshot fails → record `failed`, exit non-zero; snapshot ok but recording fails (busy, full disk) → `errors.Join`, non-zero; both fail → both logged; `store.Open` fails → nothing recorded. Whatever cannot be recorded is caught by `stale` 36 h after the last good one.
- **Rollout** (S2, U1): `make install` (the unit calls `nightly-backup`) then `make deploy` at once, as for a new unit (`operations.md:86`): a run between them (old binary) fails and `deploy` clears it (`$N-backup.service` added to its `reset-failed`, `deploy/admin:111`). `deploy` refuses while the installed backup unit does not call `nightly-backup` (« rerun make install »), as it does for missing timers: otherwise no backup row ever exists and nothing alerts. Then check `scripts/admin sources` shows `backup ok` the next morning.
- **Restore and rollback** (S3, U5): a snapshot carries the previous night's `last_ok`, so restoring one late in the day may give a false « Pas de sauvegarde » until the next nightly one; documented next to the sync's note (`operations.md:247`), with `scripts/admin nightly-backup …` to clear it at once. Not automated: restores are rare.
- **Alert wording** (U2), dated like the others: « La sauvegarde a échoué le 16/12 », « Pas de sauvegarde depuis le 14/12 », « La sauvegarde fonctionne de nouveau ». `describeAlert` checks `BackupSource` before `agenda.Name` (`internal/push/alerts.go:105`).
- **Status page** `GET /status` (bare path, ADR 0016; the account cookie is `Path=/`, the service worker's scope the whole site): only for a browser whose account cookie is the operator's. Any other gets a response identical to an unknown path's (W2): the handler reads the account cookie and calls `store.DeviceAccount` only, no refresh, no migration, no write; `Cache-Control: no-store` only once the operator is known.
- **What it shows** (U3, U4, W5): failing sources first, each by name (`agenda.Name`, never a key), in the alerts' words (one shared phrasing, W4), since when, how many runs, and a next step from `operations.md` (`down`: « réessayé à chaque synchro », a `down` with 1 failure: « 1 échec, alerte si encore demain »; `parser`/`event_pages`: « à corriger »; backup `failed`: « disque plein ? scripts/admin logs »); then the ok ones on one line (« 7 salles, synchro, sauvegarde : OK »). Staleness of `sync` and `backup` computed from `LastOK` at render, so it shows before `notify` marks it. « Aucune sauvegarde de nuit enregistrée » with no backup row. The last alert told, in words. Where alerts go: « Alertes envoyées à N appareils », or why they wait (no operator browser; held for the night: same rule as `notify`, `push/notify.go:73`, shared, W4). Free space of the database's filesystem (`statfs`). No endpoint, no key. Read-only, no form.
- **Layout** (W3): page data embeds `&groupRequest{}` as `errorPage` does, overrides `brand` as the root page; links back to the operator's groups from `knownGroups(r, d, 0)` (`identity.go:314`), names without links for groups with no cookie.
- **Alerts open `/status`** instead of `/n/<oldest group>`; `OperatorSubscriptions` drops its group return (W6). `/n/{group}` stays for alerts already shown.
- **Reaching it otherwise**: an « État du service » link on the device page (`/g/{secret}/device`) for the operator only; nothing on the group page.

## Items

1. **Backup source in the store**: `BackupSource`, kind `failed`; `PendingAlerts` marks it `stale` like `sync` (one statement for both keys); `DropSources` keeps it; `OperatorSubscriptions` loses its group return. Proven by: store tests (S4): first nightly ever failing alerts at once; `failed` twice told once; `failed` then ok tells the recovery; stale just before and just after 36 h; a `failing failed` row never turns `stale`; never stale with no row or no `last_ok`; `sync` stale unchanged with no backup row; `DropSources` keeps `backup` and `sync`.
2. **`nightly-backup <file>`**: shares `backup`'s snapshot, records the outcome, errors as decided; usage text; `deploy/concerts-backup.service` calls it; `deploy/admin` refuses `deploy` while the installed unit does not, passes `nightly-backup` through, and resets the backup unit's failed state. Proven by: `cmd/concerts` tests: success → ok; missing directory and existing target → `failed`, non-zero exit; plain `backup` leaves `sources` untouched; `backup a b` and `nightly-backup` without file refused; `TestAdmin`'s list (`main_test.go:546`); a test beside `TestDeployNotifyLikeSync` (`main_test.go:651`) asserting the unit calls `nightly-backup`, `deploy/admin`'s own snapshots call plain `backup`, and the install check is present.
3. **Shared phrasing and alert wording**: one function phrasing a source's state, used by `describeAlert` and the page; the backup's three sentences. Proven by: `alerts_test.go` table cases for the backup's failed, stale and recovery, and the existing cases unchanged.
4. **`GET /status`**: handler and template as decided. Proven by: handler tests with `newTestServer`: the operator sees failing sources first with name, phrase, date and next step, the ok ones on one line, the backup line, free space, « Aucune sauvegarde de nuit enregistrée » with no row, sync stale shown from `LastOK` past 36 h before any `notify`; edge cases no source, one source, operator with no group cookie; « alertes envoyées à N appareils », no browser, held for the night with and without « Aussi la nuit »; `no-store` set. A table test comparing status, body and the `Set-Cookie`, `Cache-Control`, `Vary`, `HX-Refresh` headers with `GET /nope` for: no cookie, unknown token, another account, no operator, an old `g<id>` cookie only, an htmx request; and no store write for them. Request log shows the route pattern.
5. **Alerts open `/status`**. Proven by: `alerts_test.go` checks the URL, including an operator holding no member.
6. **Device page link** for the operator only. Proven by: handler test: shown to the operator, absent for another member and after `unset-operator`.
7. **Demo and UI checks** (W1): `scripts/verify-ui.sh` passes the demo database to `verify-ui.mjs`, which runs `bin/concerts set-operator <group> Léa` right after Léa's join, then screens the device page and `/status`, and checks `/status` gives the 404 page to another context; the demo holds a few sources (one failing, the backup ok). A `/catalog` sample for each new CSS class (`TestStyleLiterals`). Proven by: `make verify-ui`, `make shots-diff`.
8. **Docs**: ADR 0018 amended (backup source, the status page, the URL); `design.md` slice 48, the page, `/status` in the paths outside `/g/{secret}` (`design.md:510`) and the route table, ADR 0016's note that `/n/{group}` stays for alerts shown; `operations.md`: what alerts, `nightly-backup`, rollout order, `/status` and its 404 when the browser is not the operator's account (`device-code`), the restore note, the « Not covered » list keeping `/healthz` and `systemctl --failed` (a stopped `notify` tells nothing) and dropping the `ls -t backups` line, and what still needs ssh (an error's text, a server down); `later.md` items updated. Proven by: review of the diff; each new link target exists.

## Dropped

- An outside uptime check (server down, `notify` stopped): an outside account, rejected by ADR 0018; owner chose not to now (2026-12-16).
- App errors (5xx, panics) as a source: none in a week of production logs.
- Alerting a source failing every other run: no case seen.
- Every `backup` recording its outcome: a deploy's or manual snapshot would hide a failing nightly one.
- A `--nightly` flag on `backup` (S1): the command table matches by argument count.
- A systemd `OnFailure=` unit for the backup: a second path for the same signal; the store state already says it.
- `restore`/`rollback` recording the backup ok (U5): restores are rare; documented instead (S3).
- A secret or `/n/`-prefixed URL for the status page (W): the account cookie already identifies the operator.
- An alert on low free disk space: not asked; the page shows it. Worth proposing if a backup ever fails for it.

## Open questions

- None. Round 1 left nothing contested; U5 against S3 (restore false alarm) settled on documenting, both accepting it.
