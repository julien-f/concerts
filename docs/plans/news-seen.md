# Plan: « Quoi de neuf » seen per member, with a dot on what's new

Branch `news-seen`. Deleted in a commit just before the merge; its decisions move to the merge commit's body.

## Problem

- The bell's dot is per phone (`localStorage["seen:<group>:<member>"]`, `internal/web/static/push.js:171-181`): opening « Quoi de neuf » on one device leaves the dot on the others.
- « Cette semaine » (`internal/web/news.go`) doesn't show which blocks are new since the member's last look, useful with one device too.

Decided by the owner (2026-12-17): the marker is mockup variant A, a dot before the artist, the bell's dot's sign and meaning (« pas encore vu »).

## Items

1. Migration `internal/store/migrations/0037_news_seen.sql` (F1: 0036 is taken): `ALTER TABLE members ADD COLUMN news_seen_at TEXT` (RFC 3339 UTC, whole seconds; NULL: never looked, so everything new), then `UPDATE members SET news_seen_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now')` (P1: existing members start « all seen »; SQLite's clock, not the injected one, said in the migration's comment: test and demo databases migrate before any member exists, else the first visit after the deploy dots the whole week, including what their phone's storage knew; cost: news from before the deploy loses its dot). `store.Member.NewsSeenAt string` ("" for NULL), read through `memberSelect`/`scanMember` (`internal/store/members.go:36-43`, F6), so `AccountMember` (`internal/web/identity.go:117`) sets it. `Store.SetNewsSeen(ctx, memberID, at string)`: `UPDATE members SET news_seen_at = ?2 WHERE id = ?1 AND (news_seen_at IS NULL OR news_seen_at < ?2)`, so two devices racing never move it back; values are compared as strings, all in one format (F4).
   Proven by: store test `TestSetNewsSeen`: a new member NULL; set; a later value moves it; an earlier or equal one doesn't; an unknown member id: no error, no row changed (F6); `AccountMember` reads it. Migration test with `migrateBefore(t, "0037_news_seen.sql")` (`internal/store/account_push_test.go:135`, as `TestMigrateNotifyTodoInfo`): a member created before it gets a value in the RFC 3339 format, one created after is NULL (P1). Real data: `scripts/prod-copy`, `CONCERTS_DB=prod.db bin/concerts list-groups`, `sqlite3 prod.db` shows the column set on every row.

2. `GET …/news` (`internal/web/news.go`): right after `s.week(...)`, before the early return on an empty week (F2), read `prev := gr.Me.NewsSeenAt`, then when `r.Method == GET` (F5: the mux also routes HEAD), `?agenda` is absent (P5: « Nouvelle adresse » reloads the page while the member is reading) and `Latest > prev`, `SetNewsSeen(Latest)`; a failure is logged and the page still renders (F3: the worst is a stale dot). Each « Cette semaine » block gets `New` when `b.At.UTC().Format(time.RFC3339) > prev` (F4: string comparison, as `push.js` does), every block when `prev` is "". The « N nouvelles sorties à l'affiche » line gets the same dot when its newest import's `CreatedAt.UTC().Format(time.RFC3339)` is after `prev` (P2: else the bell can be lit with nothing marked). Intended: the no-JS answer's 303 back to the page (`internal/web/statuses.go:429`) reloads it without dots, the member having just seen them (F5); the htmx answers don't reload.
   Proven by: web test `TestNewsSeen` (`newTestServer`): first look of a member created after the migration: every block dotted; second look: none; Tom answers: only that block; an event at exactly the stored time, its `At` from the store: not new (F4); a concert both added and changed: one block, one dot (P6); imports only: the line dotted and `data-seen` on the main screen equals `Latest` (F2, P2); an empty week: nothing stored, no error; a HEAD request and `?agenda`: nothing stored; seen in group A leaves group B's dots (P6).

3. The bell follows the member: the main screen adds `data-seen="{{.Me.NewsSeenAt}}"` to the bell (`internal/web/templates/group.html:4`; not `news.html`, where `aria-current` hides the dot: U6, F7); `push.js` takes the larger of it and its `localStorage` value. `localStorage` stays: back from « Quoi de neuf », the cached main screen has the old `data-seen` and `pageshow` re-reads storage. Storage blocked: still no dot (U4: the cached page's `data-seen` would show a stale one).
   Proven by: `TestNewsSeen` asserts `data-seen` on the main screen equals the last `Latest` shown, and is the member's own (P3); `make verify-ui`'s dot cases (first load, back, another member, next member on this phone, storage off) still pass, plus a new case: a fresh context with Léa's cookies and empty storage shows the dot (U7), then after « Quoi de neuf » in another context, none.

4. Marker: in `weekBlock`'s `h3` (`internal/web/templates/partials.html:189`), before the link (U5: the link keeps the artist alone as its name), `{{if .New}}<span class="new-dot" aria-hidden="true"></span><span class="visually-hidden">Nouveau : </span>{{end}}` (U+202F before the colon); the same before the affiche line's link. CSS `/* Component: .new-dot */` in `style.css` with `:root` names: `--accent` fill, a `2px solid var(--paper)` border so it stays in forced colors (U2, as `.bell .dot`), `vertical-align` and an inline margin so it stays on the first line of a wrapping name (U5); the size a commented literal. A `New` sample in `/catalog` (`internal/web/catalogue.go:135`). Its contrast is `--accent` on `--paper`, already in verify-ui's colour pairs (`scripts/verify-ui.mjs:1777-1779`, U3).
   Proven by: `TestNewsSeen` asserts the markup; `TestStyleLiterals`; `make verify-ui`: the news case matches the Yuksek block by its link's text (`scripts/verify-ui.mjs:437`, U1), counts one `.new-dot` per block on the first visit and none on a reload (U1); axe and vnu on `/news` and `/catalog`; under `forcedColors: "active"` the dot's border is visible on `/catalog` (U2).

5. Docs: `docs/design.md`: the dot paragraph (server state now; new means not yet shown on « Quoi de neuf », whatever the notifications, P4; storage off, no dot), « Cette semaine » (the dots, the affiche line), the members columns of the data model and slice 27's « no time » (P3: `news_seen_at` is close to when the member last opened « Quoi de neuf »; operator only, never shown to other members, not in `list-members`). The deploy clears every dot of news from before it, on every device: said in the merge commit and the reply to the owner. A comment by `week`: a change made before I answered shows up once I answer, possibly older than my stored value, so without a dot (P7).
   Proven by: review of the diff against items 1-4.

## Dropped

- Mockup B, a « Déjà vu » divider: no mark per block, one more line. C, an accent left border: reads as the app's warnings. The « Nouvelle » tag: it already means a new import.
- Marking which events match the member's notification kinds: meaningless without push, a second copy of the kinds' logic.
- Clearing notifications on the member's other devices through silent pushes: iOS requires every push to show a notification.
- Dropping `localStorage`: the back button's cached page would show a stale dot.
- Skipping the store on the no-JS answer's redirect (P5): it needs a marker on the redirect, for a reload where the member has just seen the dots (F5).

## Open questions

- None.
