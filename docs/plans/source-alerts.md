# Source alerts and « Bientôt complet »: plan

Branches: `source-alerts` (slice 46, items 1–6) then `almost-full` (slice 47, items 7–12), branched from `main` once 46 is merged; each merged with `--no-ff`. This file is committed on `source-alerts`; each merge drops its slice's items, the last merge deletes it. What lasts goes into `docs/design.md`, `docs/operations.md`, ADR 0018 and 0019. Source: `docs/later.md` (« A followed concert sold out… », « Off-server backups and failure alerts », which the owner brought up on 2026-12-16).

## Problem

- La Belle Électrique's billetterie shows « Bientôt complet ! » on some events (Zélie + Marie Jay, session 724, seen 2026-12-16). Members who are interested should know before it sells out; the app only knows « Complet ».
- A source that breaks (site down for days, parser broken, an API that changes or refuses) is noticed only by reading the logs. The owner wants a signal reaching him, so he can react.

### Production (2026-12-16, `scripts/prod-query`)

- 71 upcoming La Belle Électrique imports, 8 answered (7 « Ça m'intéresse »), 8 « Complet ».
- The sync reads La Belle Électrique within 3 min (`internal/agenda/venues.go:51-61`): 8 listing pages at its 10 s crawl delay (80 s), then about 10 event pages. Its billetterie asks the same delay (robots.txt, checked 2026-12-04).

### Where « Bientôt complet » is (checked 2026-12-16)

- Not on the venue's pages (listing, `/fr/agenda/zelie`) nor in the billetterie's HTML: its schema.org offers say `InStock`.
- The billetterie's page (Supersoniks « sonic tickets ») loads it in the browser from `GET /api/v2/sessions/{id}?features[]=status`, with `Authorization: Bearer <token>`; the token is an anonymous customer token (`sub` 0, expiring in 2124) written in the page's HTML. Answer: `data.infos_status.additionnals[]` with `key: "almost_full"`, `libelle: "Bientôt complet !"`; also `data.infos_status.publication` (`on_sale`), `available`, `closed`.
- The session id is the `session` query (or the number before the slug) of the billetterie links the imports already keep (`/agenda/724-Zelie-Marie-Jay?session=724`, `/share/event/724-Zelie`).
- Not checked: whether a list endpoint gives every session's status in one request (item 7).

## Decisions

- **Undocumented API, accepted** (owner, 2026-12-16): the sync reads the token from a billetterie page each run (never stored or logged), then the session endpoint with that token, at the billetterie's crawl delay, under the venue's `Site` hosts. If it changes, the alert of slice 46 tells; nothing else breaks.
- **Alerts go by push to the operator** (owner, 2026-12-16): no new dependency or account. A setting names the operator's member; their subscriptions get alerts whatever their kinds, under the same quiet hours (« Aussi la nuit » applies). Not covered: a server down altogether (no push leaves it); `/healthz` by hand stays the check for that.
- **What alerts**, per source (a venue, or a venue's API), from the sync's own outcomes (`internal/agenda/sync.go:58-61`, `:135-137`): failing on 2 runs in a row (one failure is usually transient: `docs/operations.md:163`); « no dated item » or « no date on any event page » at once (a parser broke, retrying won't help); the billetterie API answering 401/403 or without `data.infos_status` at once. Plus « la synchro n'a pas tourné depuis 36 h », checked by `notify` (every 15 min). One alert when a problem starts, one « rétabli » when the source works again; nothing in between (`concerts sources` shows the state).
- **« Bientôt complet » notifications go to « Ça m'intéresse » only** (owner, 2026-12-16): « J'y vais » means having one's ticket. A new kind `full` (« Bientôt complet ou complet »), off by default like the others (`internal/push/notify.go:21-34`); one event per concert and flag, when it turns on.
- **Coverage**: each run checks first the upcoming answered Belle Électrique concerts not « Complet » (8 today: 80 s), then the others oldest-checked first while the API's own 2 min deadline lasts; an answered concert is checked daily, the rest every few days. Replaced by one list request if item 7 finds one.
- **Badge**: « Bientôt complet » is the « Complet » tag's sibling, wherever « Complet » shows; sold out wins. Not member-editable (not in the form, no revision); a row a member edited keeps being checked (only the flag is written).

## Items

### Slice 46: source alerts (branch `source-alerts`)

1. **Migration 0032**: `sources (key PK, failing_since NULL, failures INTEGER, last_ok NULL, last_error TEXT NULL, alerted INTEGER)`; `settings (key PK, value)` holding `operator_member` and `last_sync`. Proven by: store tests; applied to `prod.db` (`scripts/prod-copy`, `list-groups`), no row rewritten.
2. **Store**: `SourceResult(key, ok, kind, now)` updates a source's row and returns whether to alert (start or recovery, per Decisions); `PendingAlerts`, `MarkAlerted`; `SetOperator`/`Operator`; `SetLastSync`/`LastSync`. Proven by: table tests over run sequences with the fake clock (fail once then ok: nothing; fail twice: one alert; parser error: alert at once; fail three times: still one; then ok: one recovery).
3. **Sync**: each venue's outcome (fetch error, parser error, undated event pages) goes through `SourceResult` with a fixed kind (`down`, `parser`, `event_pages`, `api`), never a URL or text; `last_sync` set at the end. Proven by: `sync_test.go` cases with a fake site failing on two runs then recovering, and a broken listing.
4. **Notify**: before members' events, the operator's subscriptions get pending alerts (« La Belle Électrique ne répond plus depuis hier », « Le programme de MC2 a changé de forme : à corriger », « … rétabli », « La synchro n'a pas tourné depuis 36 h »), URL the operator's group page; marked sent only once delivered (as `markDone`, `notify.go:193`). Proven by: `notify_test.go` cases: delivered once, retried after a failed send, held at night without « Aussi la nuit », no operator set (logged, nothing sent), stale `last_sync`.
5. **CLI and admin**: `set-operator <group-id> "<name>"`, `unset-operator`, `sources` (each source's state, failures, since, last ok) in `cmd/concerts` and `deploy/admin`. Proven by: `cmd/concerts/main_test.go` cases.
6. **Docs**: ADR 0018 « Source alerts by push to the operator »; `operations.md` (Monitoring: what alerts, `sources`, what is not covered); `design.md` (data model, slice 46); `later.md` « failure alerts » lead narrowed to backups. Proven by: review of the diff; links resolve (`grep` of each new link target).

### Slice 47: « Bientôt complet » (branch `almost-full`)

7. **Probe** (owner's go-ahead first): a list endpoint for sessions with status (`/api/v2/sessions?…`, `/api/v2/shows?…`), one request, saved trimmed as a fixture. Proven by: the fixture holds `almost_full` for some session, or the plan keeps per-session requests (noted here).
8. **Migration 0033**: `concerts.almost_full INTEGER NOT NULL DEFAULT 0`, `concerts.availability_checked_at NULL`; `availability_events (concert_id → concerts ON DELETE CASCADE, kind, at)` written when `almost_full` or `sold_out` turns on (sync, or a member's edit for `sold_out`). Proven by: store tests; applied to `prod.db`.
9. **Fetcher**: `internal/agenda` reads the token from a billetterie page (fixture `testdata/belle-electrique-billetterie.html`), then each session (fixture `testdata/belle-electrique-session.json`, from session 724) in the Coverage order, at the crawl delay, within its own 2 min deadline after the venue's. A session not « almost_full » clears the flag; one gone (404) or a link without session id leaves it. A 401/403 or an answer without `data.infos_status` reports source `belle-electrique-billetterie` as `api` (item 3). Proven by: parser tests on the fixtures (with, without, malformed, no token); sync tests: order, deadline, flag set then cleared, event written once, failure reported.
10. **Badge**: a `.tag` variant for « Bientôt complet » on cards (« Notre liste », « À l'affiche »: one template), « Quoi de neuf », the concert page and the public card; « Complet » wins. Proven by: handler tests (almost full, sold out wins, neither); a demo concert almost full; `make verify-ui`, `make shots-diff`.
11. **Notification kind `full`**: settings checkbox « Bientôt complet ou complet » (« sur les sorties qui t'intéressent »); events from `availability_events` for concerts the member answered « Ça m'intéresse », merged like the others: « Zélie : bientôt complet », « Zélie : complet » (plus « des places reviennent parfois en revente » with a ticket link). Proven by: `notify_test.go` cases (interested gets it, going does not, kind off, merged with other events, both flags on the same run).
12. **Docs**: ADR 0019 « Reading La Belle Électrique's billetterie API »; `design.md` (badge, kind, data model, edge cases, slice 47); `operations.md` (the API's source in `sources`, log counts); `later.md` « A followed concert sold out… » removed. Proven by: review of the diff; links resolve.

## Dropped

- Reading the rendered page with a headless browser on the server: a browser for one flag.
- Mail or an outside check service for alerts: no mail on the server, an outside account (owner chose push).
- One alert per failed run: noise, one failure is usually transient.
- Notifying « J'y vais » members: they have their ticket (owner).

## Open questions

- Should the interface say that « J'y vais » means having one's ticket (owner, 2026-12-16)? Not in this plan until decided.
