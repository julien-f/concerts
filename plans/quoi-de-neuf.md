# « Quoi de neuf » behind a bell

Branch: `quoi-de-neuf` (merged with `--no-ff`).

## Problem

- Notification settings sit unseen in the main screen's footer: 1 member of 13 had turned them on (production, 2026-12-04). A notification swiped away is gone, and the app shows nothing of what happened since one's last visit.
- The aims (the user): discover concerts, think of getting tickets in time.
- Chosen (mockups, 2026-12-04, the user's pick « A+B »): a bell in the header with an unread dot (mockup A), opening a screen of its own (mockup B): « Quoi de neuf » then « Sur ce téléphone » with the push settings.
- ADR 0013 dropped in-app indicators as a channel since they reach only who opens the app; this screen complements push, it doesn't replace it.

## Items

1. Store: `PushEvent` gains `At time.Time` (`created_at` for an added concert, `answered_at` for an answer), and the concert's `ID`. `Answered(ctx, group, member, date, status)` takes a date range `[from, to]` (Paris dates) instead of one date; notify passes `tomorrow, tomorrow` and `ahead, ahead`. Proven by: notify tests unchanged and green; a store test of `Answered` over a range (bounds included, other member, other status, deleted concert excluded).

2. One phrasing: `push.Describe(e PushEvent) string` (« Tom a ajouté Pomme », « Tom va à Pomme », « Pomme intéresse Tom »), used by the notification's body and the screen. Proven by: notify tests unchanged.

3. Screen `GET /g/{secret}/news` (`inGroup`, `requireMe`; `<title>` « Quoi de neuf »), template `news.html`, header and footer from the layout:
   - « Bientôt » (only when not empty): concerts dated today to today + 7 that I answered « Ça m'intéresse », by date: « Pomme, sam. 12 déc. · 20 h, La Cigale : tu y vas ? », linking to the concert (`/c/<token>`).
   - « Quoi de neuf » : others' added concerts and answers of the last 7 days (`Added`, `Answers` with `from` = now − 7 days, `to` = now: upcoming, live, own excluded, as notifications), newest first, under Paris day headings (« Aujourd'hui », « Hier », else « lun. 30 nov. »), each line `Describe(e)` linking to `/c/<token>`; then, where the group follows a venue and some import is « Nouveau », one line « N nouveaux à l'affiche cette semaine » to `?affiche=1&nouveau=1` (the count home's chip shows: same `store.NewImports`). Empty: « Rien de neuf cette semaine. »
   - « Notifications sur ce téléphone »: the `push` block moved here from the main screen's footer, unchanged (revealed by `push.js`; no JS, no control). The footer loses it.
   Proven by: HTTP table test on a fake clock: own event absent, past concert absent, event 8 days old absent, newest first with day headings, affiche line present with a followed venue and a new import, absent otherwise, « Bientôt » shows interested-in-7-days and not going or 8 days ahead, empty state, no identity → picker, unknown secret → 404; the push section is on `/news` and not on `/g/<secret>`.

4. Bell: in `layout.html`'s header, on pages with `.Me`, before the name: a link to `…/news`, `aria-label` « Quoi de neuf », inline stroke SVG from the `icons` sprite, a 44 px target. The main screen sets `data-latest` on it (RFC 3339 UTC of the newest event the screen would list, empty if none) and `data-group` (group id); other pages show the bell without dot. `bell.js` (`{{static}}`, deferred, members only): on the main screen, shows the dot (a class, plus « , du nouveau » in the label) when `data-latest` is after `localStorage["seen:<group id>"]` (none counts as unseen); on `/news`, stores now. No JS: the bell is a plain link. Proven by: HTTP test: bell link on main, concert and news pages for a member, absent on the public card and picker; `data-latest` equals the newest event's time; verify-ui step: dot shown on first load, gone after visiting `/news` and coming back, back after a new event.

5. Docs: `docs/design.md`: the « Notifications sur ce téléphone (main screen's footer) » section becomes « Quoi de neuf (`/g/<secret>/news`) » with the bell; route row; slice 23; header in the main screen's sketch. `docs/later.md`: drop the bell item, and « Offer notifications where they pay off » notes the bell. Proven by: review.

6. UI checks: verify-ui screens `news` (axe, vnu), push steps (off, on, denied, iOS) moved from the main screen to `/news`, the bell step of item 4; page weight within budget. Proven by: `make verify-ui` green; `make check` green; `make measure` numbers in the merge commit.

## Dropped

- A dropdown under the bell (mockup A alone): overlay, focus handling and no-JS fallback for little gain over a screen.
- A banner at the top of the list (mockup C): pushes the list down on every visit.
- Server-side « seen » state per member: a column and writes on every visit; per-device localStorage is enough for a dot.
- The dot on every member page: the newest event's queries on each page; the main screen is where members land.
- Reminders of concerts I go to in « Bientôt »: already in my list under « Mes concerts »; the screen serves the « tickets in time » aim.

## Open questions

- None.
