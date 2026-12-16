# Backup alerts and the operator's status page: plan

Branch: `operator-status` (slice 48), merged with `--no-ff`; this file is deleted just before the merge, its decisions going to the merge commit's body. What lasts goes into ADR 0018 (amended), `docs/design.md`, `docs/operations.md`. Source: `docs/later.md` (« The operator's problem notifications, improved », asked by the owner on 2026-12-16; « Off-server backups and failure alerts »: « a backup alert could reuse them »).

## Problem

- The nightly backup (`deploy/concerts-backup.service`, 04:00) can fail (full disk, a locked database) and nobody sees it until a copy is needed. A server down, by contrast, is reported by members quickly.
- An alert today opens the operator's oldest group (`/n/<id>`): to see what broke, which sources are failing since when, or why alerts wait, the operator needs ssh (`scripts/admin sources`, `logs`).
- Production (2026-12-16): no ERROR line in a week of logs (3 509 lines; 7 « data check » and 1 « ticketing page unread » warnings), so app errors are not this slice's target.

Criteria: a failed or missing backup reaches the operator within a day; an alert is understood from the phone without ssh; no false alarm from manual or pre-deploy snapshots; no new dependency nor outside account; little new code, reusing ADR 0018's state per source.

Chosen (owner, 2026-12-16): backup alerts through the source mechanism, plus an operator-only status page that alerts open.

## Decisions

- **The backup is a source** (`store.BackupSource = "backup"`), like `sync`: kept by `DropSources` (`internal/store/sources.go:95`). Kinds: `failed` (the nightly snapshot failed: alert at once) and `stale` (no good nightly snapshot for 36 h, checked by `notify` as `sync`'s, `sources.go:69`; never on a database with no good one yet). Recovery told as for the others.
- **Only the nightly snapshot counts**: `concerts backup --nightly <file>` records the outcome; plain `backup` (manual, pre-command, pre-deploy via `deploy/admin`) records nothing, so it cannot hide a failing nightly run. The unit passes `--nightly`.
- **A failure that cannot be written** (full disk: recording `failed` fails too) is caught by `stale` 36 h later; `backup --nightly` still exits non-zero and logs.
- **Status page** `GET /status` (English path, ADR 0016): served only to a browser whose account cookie is the operator's account; any other gets the plain 404 page (nothing tells it exists). Shows: each source (name, state in words as the alerts phrase it, since, last good read, last told), the last completed sync and last good nightly backup, and whether alerts wait (no operator browser, or held for the night). Read-only, no form; `Cache-Control: no-store`. Links back to the operator's groups.
- **Alerts open `/status`** instead of `/n/<oldest group>`.
- **Reaching it otherwise**: a « État du service » link on the device page (`/g/{secret}/device`) for the operator only.

## Items

1. **Backup source in the store**: `BackupSource`, kind `failed`; `PendingAlerts` marks it `stale` like `sync` (one statement for both keys); `DropSources` keeps it. Proven by: store tests: failed alerts at once; stale after 36 h with a past good one, never without one; recovery told; dropped sources keep `backup` and `sync`.
2. **`backup --nightly`**: records ok or `failed` after `VACUUM INTO`; plain `backup` records nothing; `deploy/concerts-backup.service` passes it; usage text updated. Proven by: `cmd/concerts` tests: nightly success → ok, nightly failure (target directory missing) → failing `failed` and non-zero exit, plain backup leaves `sources` untouched; `deploy` unit grep in an existing deploy test if any, else review.
3. **Alert wording**: « La sauvegarde de la nuit a échoué », « Pas de sauvegarde depuis le 14/12 », « Sauvegarde : rétablie » (`describeAlert`, `internal/push/alerts.go:107`). Proven by: `alerts_test.go` table cases for the three.
4. **`GET /status`**: handler resolving the account cookie (`identify`, `internal/web/identity.go:77`) against `store.Operator`; 404 otherwise (no cookie, unknown device, another account, no operator); template in the existing card and list styles; `no-store`. Proven by: handler tests with `newTestServer` (operator sees sources and backup; other account, no cookie, no operator: 404 identical to an unknown path; failing source shows its phrase and date; no-store header); request log shows the route pattern only.
5. **Alerts open `/status`**: payload URL. Proven by: `alerts_test.go` checks the URL.
6. **Device page link** for the operator only. Proven by: handler test: shown to the operator, absent for another member.
7. **Demo and UI checks**: the demo sets an operator and a few sources (one failing, the backup ok) so `make verify-ui` covers `/status`; a `/catalog` sample if a new component is added. Proven by: `make verify-ui`, `make shots-diff`.
8. **Docs**: ADR 0018 amended (backup source, status page, the URL); `design.md` slice 48 and the page; `operations.md` (Backup and alerts sections: what alerts, `--nightly`, `/status`; the manual check list shortened); `later.md` items updated. Proven by: review of the diff; each new link target exists.

## Dropped

- An outside uptime check (server down, `notify` stopped): an outside account, rejected by ADR 0018; owner chose not to now (2026-12-16).
- App errors (5xx, panics) as a source: none in a week of production logs.
- Alerting a source failing every other run: no case seen.
- Every `backup` recording its outcome: a deploy's or manual snapshot would hide a failing nightly one.
- A systemd `OnFailure=` unit for the backup: a second path for the same signal; the store state already says it.

## Open questions

- None yet.
