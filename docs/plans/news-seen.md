# Plan: « Quoi de neuf » seen per member, with a dot on what's new

Branch `news-seen`. Deleted in a commit just before the merge; its decisions move to the merge commit's body.

## Problem

- The bell's dot is per phone (`localStorage["seen:<group>:<member>"]`, `internal/web/static/push.js:171-181`): opening « Quoi de neuf » on one device leaves the dot on the others.
- « Cette semaine » (`internal/web/news.go`) doesn't show which blocks are new since the member's last look, useful with one device too.

Decided by the owner (2026-12-17): the marker is mockup variant A, a dot before the artist, the bell's dot's sign and meaning (« pas encore vu »).

## Items

1. Migration `internal/store/migrations/0036_news_seen.sql`: `ALTER TABLE members ADD COLUMN news_seen_at TEXT` (RFC 3339 UTC; NULL: never looked). It holds the time of the newest event the member was shown (`week.Latest`), never the visit's time: no new record of when someone uses the app (`members.seen_on` keeps a date only, on purpose). `store.Member.NewsSeenAt string` ("" for NULL), set by `Member` like `SeenOn` (`internal/store/members.go:15-23`). `Store.SetNewsSeen(ctx, memberID, at string)`: `UPDATE members SET news_seen_at = ?2 WHERE id = ?1 AND (news_seen_at IS NULL OR news_seen_at < ?2)`, so two devices racing never move it back.
   Proven by: store test `TestSetNewsSeen`: NULL first; set; a later value moves it; an earlier or equal one doesn't; `Member` reads it. And the migration on real data: `scripts/prod-copy`, `CONCERTS_DB=prod.db bin/concerts list-groups`, `sqlite3 prod.db` shows the column, NULL on every row.

2. `GET …/news` (`internal/web/news.go`): each « Cette semaine » block gets `New` when its newest event's `At` is after the stored value (every block when NULL, as the dot shows today without storage); then, when `Latest` is after it, `SetNewsSeen(Latest)`. The page renders with the value read before the update. The « N nouvelles sorties à l'affiche » line gets no dot (« À l'affiche » marks them « Nouvelle »); a new import still lights the bell.
   Proven by: web test `TestNewsSeen` (`newTestServer`): first look: every block dotted; second look: none; Tom answers: only that block; an event at exactly the stored time: not new; a member with an empty week: nothing stored, no error.

3. The bell follows the member: the main screen and « Quoi de neuf » add `data-seen="{{.Me.NewsSeenAt}}"` to the bell (`internal/web/templates/group.html:4`, `news.html:5`); `push.js` takes the larger of it and its `localStorage` value. `localStorage` stays: back from « Quoi de neuf », the cached main screen has the old `data-seen` and `pageshow` re-reads storage.
   Proven by: `TestNewsSeen` asserts `data-seen` on the main screen equals the last `Latest` shown (what the member's other devices get); `make verify-ui`'s dot cases (first load, back, another member, next member on this phone) still pass, plus a new case: storage cleared after visiting « Quoi de neuf » (a second device), no dot.

4. Marker: in `weekBlock`'s `h3` link (`internal/web/templates/partials.html:189`), `{{if .New}}<span class="new-dot" aria-hidden="true"></span><span class="visually-hidden">Nouveau : </span>{{end}}` (U+202F before the colon). CSS `/* Component: .new-dot */` in `style.css` with `:root` names, the size a commented literal; a `New` sample in `/catalog` (`internal/web/catalogue.go`).
   Proven by: `TestNewsSeen` asserts the markup; `TestStyleLiterals`; `make verify-ui`: axe and vnu on `/news` and `/catalog`, the dot's contrast against the panel in light and dark (added to the colour pairs if axe can't see it).

5. Docs: `docs/design.md`: the dot paragraph (no longer « Per phone, no server state »), « Cette semaine », the members columns of the data model.
   Proven by: review of the diff against items 1-4.

## Dropped

- Mockup B, a « Déjà vu » divider: no mark per block, one more line. C, an accent left border: reads as the app's warnings. The « Nouvelle » tag: it already means a new import.
- Marking which events match the member's notification kinds: meaningless without push, a second copy of the kinds' logic.
- Clearing notifications on the member's other devices through silent pushes: iOS requires every push to show a notification.
- Dropping `localStorage`: the back button's cached page would show a stale dot.

## Open questions

- None.
