# Plan: « Quoi de neuf » seen per member, with a dot on what's new

Branch `news-seen`. Deleted in a commit just before the merge; its decisions move to the merge commit's body.

## Goal

- The bell's dot is per phone today (`localStorage["seen:<group>:<member>"]`, `push.js`): opening « Quoi de neuf » on one device leaves the dot on the others. Make « seen » follow the member.
- On « Quoi de neuf », mark the « Cette semaine » blocks new since the member's last look, so they see at a glance what they haven't seen (useful with one device too).

## Decisions (owner, 2026-12-17)

- Marker: variant A of the mockups, a dot before the artist, the bell's dot's sign and meaning (« pas encore vu »), with « Nouveau : » for screen readers. Rejected: B, a « Déjà vu » divider (no mark per block, one more line); C, an accent left border (reads as the app's warnings). Not the « Nouvelle » tag: it already means a new import.
- Rejected earlier: marking which events match the member's notification kinds (meaningless without push; a second copy of the kinds' logic). Clearing notifications on other devices through silent pushes (iOS requires every push to show a notification).

## Design

- Migration `0036_news_seen.sql`: `ALTER TABLE members ADD COLUMN news_seen_at TEXT` (RFC 3339 UTC; NULL: never looked).
- It holds the time of the newest event the member was shown (`week.Latest`), never the time of the visit: no new record of when someone uses the app (`seen_on` keeps a date only, on purpose).
- `store.Member.NewsSeenAt string` ("" for NULL), set by `Member` like `SeenOn`. `Store.SetNewsSeen(ctx, memberID, at string)`: `UPDATE … SET news_seen_at = ?2 WHERE id = ?1 AND (news_seen_at IS NULL OR news_seen_at < ?2)`, so two devices racing never move it back.
- `GET …/news`: each « Cette semaine » block gets `New` when its newest event's `At` is after the stored value (all new when NULL, as the dot shows today with no storage); then, when `Latest` is after it, `SetNewsSeen(Latest)`. Rendered with the value read before the update.
- The bell: the main screen and « Quoi de neuf » add `data-seen="{{.Me.NewsSeenAt}}"`; `push.js` takes the larger of it and its `localStorage` value. `localStorage` stays: on the back button the cached main screen has the old `data-seen`, and `pageshow` re-reads storage (verify-ui's « back » case).
- The « N nouvelles sorties à l'affiche » line gets no dot: the « À l'affiche » view marks them with « Nouvelle ». A new import still lights the bell, as today.
- Template: in `weekBlock`'s `h3` link, `{{if .New}}<span class="new-dot" aria-hidden="true"></span><span class="visually-hidden">Nouveau : </span>{{end}}` (U+202F before the colon). CSS `/* Component: .new-dot */` with `:root` names, the size a commented literal; a `New` sample in `/catalog`.
- Docs: `docs/design.md`: the dot paragraph (no longer « Per phone, no server state »), « Cette semaine », the members columns of the data model.

## Checks (each proves an item)

- Store test `TestSetNewsSeen`: set, a later value moves it, an earlier one doesn't, `Member` reads it.
- Web test `TestNewsSeen` (`newTestServer`): first look: every block has the dot; second look: none; Tom answers: only that block; `data-seen` on the main screen equals the last `Latest` shown (what another device of the member gets).
- `make verify-ui`: the dot's states (« news » cases: first load, back, another member, next member on this phone) unchanged, axe/vnu on `/news` and `/catalog` with the dot, contrast of the dot against the panel (added to the colour pairs if axe can't see it).
- Migration on real data: `scripts/prod-copy`, `CONCERTS_DB=prod.db bin/concerts list-groups`, `sqlite3 prod.db` shows the column NULL everywhere.
- `make check`.
