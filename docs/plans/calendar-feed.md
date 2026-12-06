# Calendar feed: plan

One slice (37), branch `calendar-feed`, merged with `--no-ff`. This file is committed on the branch and deleted in the commit before the merge; its decisions and Dropped section move to the merge commit's body, ADR 0015 and `docs/design.md`.

## Need

A member wants every concert they go to or are interested in in their usual calendar (Google, Apple, Outlook, Thunderbird, Proton…), kept up to date without doing anything. Today « Ajouter à mon agenda » downloads one concert's `.ics`: a copy that never updates, and on Android or Google Agenda on a computer it needs a manual import.

User decisions (2026-12-06):

- Build the feed now, keyed by member (one feed per member of a group). The persons model discussed in another session (one person across groups, not decided) would later move the token to the person: a migration then, and a re-subscription if the URL changes.
- « Intéressé » concerts are in the feed, prefixed « Peut-être · » and free (`TRANSP:TRANSPARENT`).

## Decisions

- D1. **A per-member, read-only feed token**, distinct from the group secret: the calendar provider fetches the feed from its servers, so the URL must not open the group. `members.feed_token TEXT UNIQUE`, NULL until the member creates the feed; 96 random bits (`newToken`, as concert tokens).
- D2. **Stored in clear**, unlike the group secret: the feed reveals only rows the database already holds, so hashing protects nothing more, and storing it lets « Quoi de neuf » show the address again on any device.
- D3. **Route `GET /agenda/{token}/concerts.ics`**: Go's mux cannot match a suffix inside a segment; the `.ics` ending helps clients that sniff the extension. Logged by route pattern, as every request (never the token).
- D4. **Content**: the member's live concerts (not deleted) answered « J'y vais » or « Intéressé », dated from 31 days before today (Paris) on, sorted by date and time. Same VEVENT as the one-concert `.ics` (same UID, so a concert imported before and later in the feed is one event), « Intéressé » adding the prefix and `TRANSP:TRANSPARENT`. Calendar header: `X-WR-CALNAME:Concerts · <group name>` (the name Google, Apple and Outlook show; several groups → several calendars told apart), `REFRESH-INTERVAL;VALUE=DURATION:PT6H` and `X-PUBLISHED-TTL:PT6H` (Apple and Outlook honour them; Google ignores them and polls on its own, up to about a day).
- D5. **Rotation is the only control**: one POST creates the token or replaces it (« Nouvelle adresse »); the old URL then answers 404. No « turn off »: unsubscribing happens in the calendar, and rotating revokes a leaked URL.
- D6. **« Mon agenda » on « Quoi de neuf »**, beside « Notifications sur cet appareil » (both per-member settings, behind the bell). Off: one sentence and « Créer mon agenda ». On: « Ajouter à Google Agenda » (`https://www.google.com/calendar/render?cid=webcal://<host>/agenda/<token>/concerts.ics`, the form Simon Willison's TIL « Providing a subscribe in Google Calendar link for an ics feed » found by experiment: undocumented, https feeds only; Google's apps cannot subscribe, so its hint says to do it once from a browser, the calendar then showing in the app), « Apple, Outlook et autres » (`webcal://` link: Apple Calendar and Outlook desktop open their subscribe dialog), the `https` address in a read-only field to copy, and « Nouvelle adresse » with its consequence.
- D7. **Per-concert « Ajouter à Google Agenda »** beside the `.ics` link, on the concert page and public card (shared `facts` partial): `https://calendar.google.com/calendar/render?action=TEMPLATE&text=…&dates=<start>/<end>&location=…&details=…`, dates computed by the code the `.ics` uses (UTC, or all-day with an exclusive end), so the two agree. The `.ics` link becomes « Autres agendas (.ics) ». Google receives artist, date, venue, address and ticket link, never a group link: accepted as for OpenStreetMap.

## Items

1. **Migration 0026** `members.feed_token TEXT` plus `CREATE UNIQUE INDEX members_feed_token`. Proven by: store tests; applied to `prod.db` (`scripts/prod-copy`, `CONCERTS_DB=prod.db bin/concerts list-groups`), every row NULL.
2. **Store**: `Member.FeedToken`; `SetFeedToken(ctx, groupID, memberID) (string, error)` (new token, replacing any); `FeedByToken(ctx, token) (groupID, memberID int64, err)` (`ErrNotFound` for unknown or NULL); `FeedConcerts(ctx, groupID, memberID int64, since string) ([]FeedConcert, error)` (concert plus status). Proven by: table tests: deleted concert, another member's answer, a concert before `since`, `since` itself included, both statuses, ordering; rotation makes the old token unknown; a deleted member's token unknown.
3. **`.ics` refactor**: the VEVENT and its times (`eventTimes`) out of `ics()`, shared by the one-concert file, the feed and the Google link. Proven by: the existing golden files unchanged.
4. **Feed handler** `GET /agenda/{token}/concerts.ics`: `text/calendar; charset=utf-8`, no `Content-Disposition`, `Cache-Control: private, no-store`, `X-Robots-Tag: noindex`; unknown token → the 404 page. Proven by: a golden feed (header, a timed « J'y vais », an all-day « Intéressé » with prefix and `TRANSP`, a long escaped name folded); 404 for an unknown and a rotated token; the request log holding the pattern and not the token.
5. **Rotation** `POST /g/{secret}/agenda` (`inGroup`, `requireMe`) → 303 `…/news#agenda`. Proven by: a test creating then rotating (new token differs, old URL 404, new one 200).
6. **« Mon agenda » section** in `news.html` (`.panel`, id `agenda`), both states as in D6, absolute URLs from `CONCERTS_BASE_URL`. Proven by: tests on both states (buttons, Google `cid` URL escaped, `webcal://` link, field value); `verify-ui` `news` screen with the demo's member owning a feed (demo seeds one), axe and vnu.
7. **Per-concert Google link** (D7), a template function from the concert. Proven by: table test (timed, all-day, a `&` and an accent in the artist, no ticket link); the concert page and public card showing both links.
8. **Docs**: ADR 0015 (context, decision, Dropped, threat model); `docs/design.md`: « Out of scope » line removed, « Leaks through features » and the threat model gain the feed, the Quoi de neuf screen sketch, Concert/Public card « Agenda » rows, routes, data model, slice 37, user journey 4; `docs/later.md`: the feed moves to the person if persons land, « A public API » no longer names a calendar feed. Proven by: diff review.
9. **Before merging**: `make fmt`, `make check`, `make verify-ui`, `make shots-diff` reviewed (news and concert screens). Proven by: their output, 0 failures.

## Dropped

- Writing into Google Calendar through its API: OAuth and a Google account, against « no accounts »; instant but not needed.
- One feed per group: it would hand every member's answers to each subscriber's provider.
- A hashed token: protects nothing the database doesn't already expose (D2), and the address could not be shown again.
- An Outlook.com « addfromweb » button: no documented URL found; the `webcal://` link and the copied address cover Outlook.
- Alarms (`VALARM`) in the feed: Google ignores them in subscribed calendars; Web Push reminds already.
- A per-member choice to leave out « Intéressé »: a setting for a need nobody stated (the user picked « Peut-être »).

## Open questions

None.
