# What `/status` misses: plan

Branch: `status-metrics` (slice 54), merged with `--no-ff`; this file is deleted just before the merge, its decisions moving to the merge commit and `docs/design.md`.

## Problem

`/status` (`internal/web/operator.go`, `templates/operator.html`) says what fails among the sources and whether the operator's alerts leave, but not: when the sync and backup last ran (only « OK »), whether members hit server errors, whether members' notifications leave (only the operator's alerts are recorded, `operator.tried_*`), nor which build runs after a deploy. Owner asked 2026-12-17 to apply these four.

## Items

1. **Last good run, page only**: under the OK line, « Dernière synchro le 17/12 à 6 h 02, dernière sauvegarde le 17/12 à 3 h 10. » from `sources.last_ok` (`store.Source.LastOK`) of the sync and the backup, each only when ok and not stale (failing or stale ones already say since when in their panel); `dayTime` formats it. Venues' own `last_ok` not shown: the sync reads them all in one run. Proven by: `TestOperatorStatus` asserts the line; `TestOperatorStatusBackupAndStale` asserts no sync time once stale.
2. **Server errors, in memory**: `logRequests` (`internal/web/web.go:417`) counts responses with status ≥ 500: count, time (`s.now()`) and route pattern of the last, under a mutex in `server`; the server's start time is `cfg.Now()` in `New`. Under « Serveur »: « Aucune erreur depuis le démarrage le 16/12 à 21 h 04. » or « 3 erreurs depuis le démarrage le 16/12 à 21 h 04, la dernière le 17/12 à 9 h 12 (GET /g/{secret}). » The route pattern only, never the path: no secret. Not a failing panel (an old error would stay red until a restart). Proven by: a web test drops `statuses`, gets a 500 on the group page, then `/status` says « 1 erreur … (GET /g/{secret}) » and lacks the secret; `TestOperatorStatus` asserts « Aucune erreur depuis le démarrage ».
3. **Members' notifications recorded**: migration `0036_push_runs.sql`, a one-row table `push_runs (id INTEGER PRIMARY KEY CHECK (id = 1), at TEXT NOT NULL, sent, gone, failed INTEGER NOT NULL) STRICT`; `store.RecordPushRun(ctx, sent, gone, failed)` (upsert, `at` = the store's clock) and `store.LastPushRun(ctx)` (`ErrNotFound` when none). `push.Notify` (`internal/push/notify.go:66`) writes it after its member loop when it tried any member subscription, counting members only (its `sent, gone, failed` today start from `alertOperator`'s counts: split them). Proven by: store test (record, read back, overwrite, none → `ErrNotFound`); push test: a run with a member send records its counts, a run with only an operator alert or nothing to send records nothing; migration applied to `prod.db` (`scripts/prod-copy`, `CONCERTS_DB=prod.db bin/concerts list-groups`).
4. **Members' notifications shown**: section « Notifications des membres » on `/status`, after « Alertes »: « Dernier envoi le 17/12 à 10 h 00 : transmis à 9 appareils, refusé par 2, 1 abonnement expiré retiré. » (parts present only when non-zero), or « Aucun envoi enregistré. »; a failing panel « Les notifications des membres ne partent pas » first in « En échec » when the last run was refused by all (`sent = 0 AND failed > 0`, the case where `Notify` returns « every push failed »), detail « Dernier envoi … Réessayé à chaque passage des notifications : scripts/admin logs ». Proven by: web tests for the line, the plural/zero parts, « Aucun envoi enregistré » and the panel (present when all refused, absent when one sent).
5. **Version**: computed once in `New` from `debug.ReadBuildInfo` by a pure `buildVersion(*debug.BuildInfo) string`: `vcs.revision` (7 chars), `vcs.time` in Paris (« du 17/12 à 10 h 52 »), « , modifiée » when `vcs.modified=true`; "" without VCS info (tests, `go run`), and the line is then omitted. « Version : cacda66 du 17/12 à 10 h 52 » first under « Serveur ». `make build` embeds it today (checked: `go version -m bin/concerts`). Proven by: unit test on hand-built `BuildInfo`s (clean, modified, none).
6. **Page and docs**: « Serveur » always shows (version, free space, errors), not only with the free space. Demo seeds a push run (`cmd/concerts/demo.go:198`); `docs/design.md` (`/status` section, slice 54 in the list) and `docs/operations.md` (Monitoring, line 141) updated. Proven by: `make verify-ui` passes (axe, vnu on `/status`); `make check`.

## Dropped

- Errors stored in the database: a write per failure, when the database may be what fails. Parsing the journal: the service user's `journalctl` rights, slow.
- Members' runs as columns of `operator`: they don't depend on an operator existing.
- A `sources` row for notify, which would bring alerts: wider scope, and a broken push path can't alert by push anyway.
- Usage figures (groups, members, ratings) on `/status`: `scripts/later-figures` has them; they'd drown what needs action. Database and backup size: free space suffices for now.

## Open questions

- None.
