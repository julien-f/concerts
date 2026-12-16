# A test alert and refused alerts shown on /status: plan

Branch: `operator-checks` (slice 49), merged with `--no-ff`; this file is deleted just before the merge, its decisions going to the merge commit's body. What lasts goes into ADR 0018 (amended), `docs/design.md`, `docs/operations.md`. Asked by the owner on 2026-12-16, after slice 48 (ADR 0018).

## Problem

- Nothing proves the alert chain works before a real failure: « Alertes envoyées à 2 appareils » (`internal/web/operator.go:168`) counts the operator's subscriptions, not ones that receive. The per-group « M'envoyer un essai » (`internal/web/push.go:172`) is sent by `serve`, so it proves neither that `notify` runs nor the alert path (operator account → every device).
- A refused alert (`Rejected`/`Retry`, e.g. a broken VAPID token: `internal/push/alerts.go:83`) stays pending forever, seen only in the logs; `/status` then says « Pas encore d'alerte », as for a failure still under its threshold.

Criteria: the operator can prove, from the phone, that an alert reaches every device through `notify`; a refused alert is visible on `/status`; no new dependency; small, reusing ADR 0018's state.

## Decisions

- **The test goes through `notify`** (not sent by `serve`): it proves the timer runs and the same code path. « Envoyer une alerte de test » on `/status` records the ask; the next `notify` run (15 min at most, night too) sends « Essai : les alertes arrivent sur cet appareil » under `AlertTitle`, opening `/status`, merged in front of any pending alerts in the same message. Plain form, `POST /status/test` → 303 `/status` (no htmx needed); for a non-operator browser, exactly the unknown path's 404, no write (as `GET /status`). The ask stays until a browser got it (`Sent`), like an alert; asking again while pending keeps the first time.
- **Notify records each attempt**: whenever `alertOperator` sends (alerts or a test) to at least one subscription, it stores when, how many browsers got it, how many refused or failed (`Rejected` + `Retry`; `Gone` counts in neither: that subscription is deleted). Nothing stored when nothing was to be sent, nor without an operator or subscription (the page already says that).
- **Storage**: migration 0033 adds to `operator` `test_asked TEXT` (NULL when none), `tried TEXT`, `tried_sent INTEGER NOT NULL DEFAULT 0`, `tried_failed INTEGER NOT NULL DEFAULT 0`. `SetOperator` to another account clears them (another person's devices). Clearing the ask compares the value read (`WHERE test_asked = ?`), so an ask made during a run is not lost.
- **What `/status` shows**:
  - Last attempt sent to none (`tried_sent = 0`, `tried_failed > 0`): a first panel in « En échec »: « Les alertes ne partent pas » with « Dernier essai le 16/12 à 14 h 15 : refusé par 2 appareils, réessayé à chaque passage. scripts/admin logs ».
  - « Alertes »: after the device count, « Dernier envoi le 16/12 à 14 h 15 : reçu par 2 appareils » (« , refusé par 1 » when mixed); then the test: the button, or while pending « Essai demandé à 14 h 02 : il part au prochain passage des notifications (15 min au plus) ». Button shown even without a device (the ask waits like an alert; the line above already says none receives).
  - Per failing source, what was told: « Alerte en attente d'envoi » when it is due and not told (instead of « Pas encore d'alerte », kept for one still under its threshold). Due = the same predicate as `PendingAlerts`' SELECT, split into a read-only store function both use (one SQL); a source the page shows stale before `notify` marked it is due unless already told `failing stale`.

## Items

1. **Store**: migration 0033; `AskTestAlert`, `OperatorDelivery` (ask, last attempt), `RecordAttempt(sent, failed, asked)`; `DueAlerts` (read-only, shared SELECT with `PendingAlerts`); `SetOperator` reset on account change. Proven by: store tests: ask twice keeps the first time; `RecordAttempt` clears a matching ask only, and only when `sent > 0`; another operator clears ask and attempt, the same one keeps them; `DueAlerts` returns what `PendingAlerts` returns on the same rows, and writes nothing (a stale `sync` stays `ok` after it). Migration applied to `prod.db` (`scripts/prod-copy`, then `CONCERTS_DB=prod.db bin/concerts list-groups`; `sqlite3` shows the new columns on the operator row).
2. **Notify**: `alertOperator` sends the ask with or without alerts, records the attempt. Proven by: `alerts_test.go`: ask, no alert → one push, `AlertTitle`, `/status`, the test text; ask cleared, attempt `1/0`; ask + alert → both in one body, both cleared; all refused → ask and alert kept, attempt `0/1`; no subscription → nothing recorded, ask kept; no ask, no alert → nothing sent, nothing recorded; a long alert list still leaves the test text first and whole.
3. **Status page**: refused panel, last attempt line, test button and pending line, `POST /status/test`, « en attente d'envoi ». Proven by: handler tests (`newTestServer`): operator POST → 303 `/status`, ask stored; non-operator POST (no cookie, another account, no operator) → same status, body and headers as `POST /nope`, no write; page shows the pending line and no button once asked; last-attempt wording for all received, mixed, all refused (with the panel first); a due untold source says « Alerte en attente d'envoi », one under threshold « Pas encore d'alerte ». `make verify-ui` (the form on `/status`, axe and vnu) and `make shots-diff`.
4. **Docs**: ADR 0018 amended (test, attempts recorded); `design.md` slice 49, the `/status` screen (no longer « read-only, no form »), the route table, the data model; `operations.md` Monitoring (test alert, refused alerts); `later.md`: the notify watchdog below recorded. Proven by: diff review, link targets exist.

Commits: 1+2 (« record alert attempts and test asks »), 3, 4 may ride with their code.

## Dropped

- A test sent by `serve` at once: proves neither `notify` nor its path; « M'envoyer un essai » already covers one device.
- `scripts/admin test-alert`: needs ssh, the point is the phone.
- A history of attempts: the last one says whether alerts go out now.
- The sync watching `notify` (alerting when it has not run for 1 h): proposed, not chosen now (2026-12-16); recorded in `later.md`.

## Open questions

- None.
