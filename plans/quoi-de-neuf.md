# « Quoi de neuf » behind a bell

Branch: `quoi-de-neuf` (merged with `--no-ff`).

## Problem

- Notification settings sit unseen in the main screen's footer: 1 member of 13 had turned them on (production, 2026-12-04). A notification swiped away is gone, and the app shows nothing of what happened since one's last visit.
- The aims (the user): discover concerts, think of getting tickets in time.
- Chosen (mockups, 2026-12-04, the user's pick « A+B »): a bell in the header with an unread dot (mockup A), opening a screen of its own (mockup B): « Quoi de neuf » then « Notifications sur ce téléphone » (P7).
- ADR 0013 dropped in-app indicators as a channel since they reach only who opens the app; this screen complements push, it doesn't replace it.

## Items

1. Store: `PushEvent` gains `At time.Time` (`created_at` for an added concert, `answered_at` for an answer, `coalesce(s.answered_at, c.created_at)` in `Answered` (`Answers` filters on an `answered_at` window, which NULL never matches): rows from before migration 0021 have NULL, and `timestampScanner` fails on it, `revisions.go:32-35`: F1), and the concert's `ID`, `Date`, `SoldOut`, `TicketURL` (P5, P6; `ID` breaks ties: F10). `Answered(ctx, group, member, from, to, status)` takes a Paris date range `[from, to]`, ordered `c.date, c.time IS NOT NULL, c.time, c.id` (F9); notify passes `tomorrow, tomorrow` and `ahead, ahead`. Proven by: notify tests green; a store test of `Answered` over a range: both bounds included, order across dates, other member, other status, deleted concert excluded, a NULL `answered_at` row (F1).

2. One phrasing: `push.Describe(e PushEvent) string` (« Tom a ajouté Pomme », « Tom va à Pomme », « Pomme intéresse Tom »), used by the notification for single answers and by the screen. Proven by: a unit test of its three forms (F11); notify tests green.

3. Screen `GET /g/{secret}/news` (`inGroup`, `requireMe`; `nextPage` accepts `news`, `identity.go:208`, so a member picked from `?next=/news` lands back there: F3), template `news.html` with the group's `meta` block (manifest link, so the iPhone hint works from there: U1), `<h1>` « Quoi de neuf », sections as `<h2>`, day headings `<h3>`, each followed by a `<ul>` (U8):
   - « Bientôt » (only when not empty): concerts dated tomorrow to today + 7 (Paris) that I answered « Ça m'intéresse », by date: « Pomme · sam. 12 déc. · 20 h, La Cigale : tu y vas ? » linking to the concert (`/c/<token>`), « Billetterie ↗ » when it has a ticket link, « Complet » when sold out (P6).
   - « Cette semaine »: first, where the group follows a venue and some import is « Nouveau », « 1 nouveau à l'affiche cette semaine » / « N nouveaux … » to `?affiche=1&nouveau=1` (P4; same `store.NewImports` as home's chip); then others' added concerts and answers of the last 7 days (`Added`, `Answers` with `from` = now − 7 days, `to` = now: upcoming, live, own excluded, as notifications), newest first (`At` desc, then `ID` desc: F10), under Paris day headings (« Aujourd'hui », « Hier », else « lun. 30 nov. »), each line `Describe(e)` linking to `/c/<token>`, with the concert's date and venue below in small text and « Complet » when sold out (P5). Empty: « Rien de neuf cette semaine. »
   - « Notifications sur ce téléphone »: the `push` block moved here from the main screen's footer, restyled as a section (the footer's `.push` rules, `style.css:47-48`: U8); the page computes `AfficheLink` as home does (`home.go:98-116`), so « Nouveaux à l'affiche » stays among the kinds (F2, U2). When this phone isn't subscribed (off, blocked, iPhone hint), `push.js` moves the section first (P1). The footer loses it; tests pinning it to the main screen move (`home_test.go:38`, `push_test.go:166`: F4).
   Proven by: HTTP table test on the fake clock: exact texts (« Tom a ajouté Pomme », « Pomme intéresse Tom », the « Bientôt » line); own event absent; past concert absent; event exactly 7 days old absent and 1 s younger present (F5); « Bientôt » tomorrow and today + 7 present, today and today + 8 absent, going absent (F5, P6); day headings across Paris midnight (clock at 22:30 UTC: an event at 21:30 UTC under « Hier », 22:15 UTC under « Aujourd'hui »: F6); newest first; affiche line singular and plural with a followed venue, absent without; empty state; « Nouveaux à l'affiche » checkbox present with a followed venue and absent without (F2); manifest link present (U1); no identity → 303 to `<base>?next=/news`, then join lands on `/news` (F3); unknown secret → 404; push section on `/news`, not on `/g/<secret>`.

4. Bell: in `layout.html`'s header, inside `.me` before the name (U6), on pages with `.Me`: a plain `<a href="…/news">` (U11), `aria-label` « Quoi de neuf », `aria-current="page"` on `/news` (U7), inline stroke SVG from the `icons` sprite, a 44 px target; the dot `aria-hidden`, `--accent`, with a border so it shows in `forced-colors` (U7). The main screen and `/news` set `data-latest` (RFC 3339 UTC of the newest listed event, new imports' `created_at` included: P3, F7; empty when none) and `data-group`. Logic in `push.js` (already on every `.Me` page: U10): on the main screen, shows the dot and appends « , du nouveau » to `aria-label` (P9) when `data-latest` is after `localStorage["seen:<group id>"]` (none counts as unseen); on `/news`, stores the larger of `data-latest` and the stored value, server time against server time (P2, F8, U4); re-checks on `pageshow`, so the back button's cached page drops the dot (P2); storage throwing → no dot, no error (U5). Proven by: HTTP test: bell link on main, concert and news pages for a member, absent on the public card for a visitor and for a cookie without a member (F12), and on the picker; `data-latest` equals the newest event's time, a newer new import's time when that is newest (P3), empty on an empty group (F7); verify-ui: dot on first load, gone after `/news` and the back button (P2), back after another member answers in a second browser context (U3); a `localStorage` getter that throws: no `pageerror`, bell still a link, push block shown (U5).

5. Docs: `docs/design.md`: the « Notifications sur ce téléphone (main screen's footer) » section becomes « Quoi de neuf (`/g/<secret>/news`) » with the bell; route row; slice 23; header in the main screen's sketch. `docs/later.md`: drop the bell item, and « Offer notifications where they pay off » notes the bell. Proven by: review.

6. UI checks: the demo seeds other members' events under 7 days old and a « Bientôt » concert (`cmd/concerts/demo.go`), so the `news` screen is checked full, not empty (U3); verify-ui screen `news` (axe, vnu, heading order: U8); push steps (off, on, denied, iOS) go to `/news` by URL, not `reload()` (U9), and « Activer » is within the first 844 px at 390 px wide with a full week (P1); the service worker and CSP block stays on the main screen (U9); a 320 px check that bell, name and « Ce n'est pas moi » share one line without horizontal scroll (U6); page weight within budget, before and after in the merge commit (U10). Proven by: `make verify-ui` green; `make check` green; `make measure` numbers in the merge commit.

7. Notification clicks: a notification merging several events opens `/news` (through `/n/<group id>?news`, which `openGroup` maps to `…/news`) instead of the main screen, so swiped events are found again (P8); new imports only still open « À l'affiche ». Proven by: notify tests' URLs; `TestOpenGroup` case for `?news`.

## Dropped

- A dropdown under the bell (mockup A alone): overlay, focus handling and no-JS fallback for little gain over a screen.
- A banner at the top of the list (mockup C): pushes the list down on every visit.
- Server-side « seen » state per member: a column and writes on every visit; per-device localStorage is enough for a dot.
- The dot on every member page: the newest event's queries on each page; the main screen is where members land.
- Reminders of concerts I go to in « Bientôt »: already under « Mes concerts »; the screen serves the « tickets in time » aim.
- Storing the phone's clock on `/news`: a phone running fast would hide news (P2, F8, U4).
- A separate `bell.js`: one more request on the weighed page (U10).
- Grouping one member's several added concerts into one line (P10): one line each links to its concert; fine at this group's size.
- « Réponses des amis » on by default (P, open question): the screen shows every answer already; stays opt-in.

## Open questions

- None.
