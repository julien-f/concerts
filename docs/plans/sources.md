# Plan: a pass over the sources

Branch `sources-pass`. Measured 2027-01-02, decisions taken the same day.

## Problem

Imports show wrong halls, titles and times, and concerts that are cancelled or no longer announced as if they took place. Requests and freshness are fine.

## Method

- One real sync on a production copy, a group per venue (no cross-source dedup), 26 event pages read again and compared with what was stored 1 to 4 weeks earlier, responses kept and read against the imported values. To repeat it: wrap `agenda.NewClient()`'s transport, reset `event_details.read_at` on a sample.
- `robots.txt` of every host read again: crawl delays as compiled in, `/api/` still disallowed on both billetteries (ADR 0020).

## Found

- Daily cost: 12 to 14 requests, 40 to 53 s, no failure in 7 days.
- Stored details do not go stale: of 26 pages, 0 changed date, price or ticket link, 3 a description.
- Six upcoming imports are no longer listed: 4 from MC2 (two « Un pays supplémentaire » replaced by event 61506, two humour shows imported before that filter), « Moodfino » (page 404), « Nasty Night #8 » (page still up, off the Grenoble listing). Nothing tells members.
- `cleanTitle` strips « ANNULÉ • » and « REPORTÉ • » and drops the information: such an event is imported as if it took place.
- La Belle Électrique: events at La Face B (42 boulevard Clemenceau) are shown at La Belle Électrique; three are titled « La Face B » instead of the artist (the title's last « • » part), two « Jour 1 » and « Jour 2 ».
- La Source: « Le TRUC / Complet » keeps its suffix and is not sold out (`statusSuffix` knows no « / Complet »).
- Austra Rocks: no time nor price; its pages have both, the time now after a `<br>` where `austraRocks` expects « | ».
- L'Ampérage: event pages write « 11:00 pm – 05:00 »; prefill reads 11:00, and 23:30 (the end) for « 7:30 pm – 23:30 ». Imports are right (the listing wins), a pasted link is not.
- Descriptions: MC2's are in the JSON already fetched (31 of 31), L'ilyade's and its prices on its event pages (4 of 4 read), L'Ampérage's and Austra Rocks' on pages already read.
- A listing that shrinks without emptying raises no alert.
- RPO: 46 concerts, 7 already in the group; its show pages give hall, time and often a price.
- No better feed: L'ilyade's, L'Ampérage's and La Source's WordPress APIs give no event date; the billetteries' agendas are built by script.
- No import has an on-sale date.

## Decided by the owner (2027-01-02)

- RPO is followed by group 1, its show pages read.
- A cancelled, postponed or vanished import stays, with a mention on its card and page: « Annulé », « Reporté », « Plus annoncé par la salle »; answers kept, nothing hidden or deleted.
- Who answered is notified of « Annulé » and « Reporté » only, as of a move.

## Items

Real pages saved 2027-01-02 for the fixtures, trimmed to what the parser reads: La Belle Électrique's listing and two event pages, L'Ampérage, Austra Rocks, L'ilyade, RPO, MC2's JSON.

Wrong data (`internal/agenda/parsers.go`, `internal/prefill/sites.go`):

1. La Belle Électrique: the hall line « La Face B » gives the venue « La Face B », 42 boulevard Clemenceau, 38100 Grenoble (compiled beside `Venue.Address`), not `elsewhere` at La Belle Électrique; the same from a pasted link. In a title split at « • », the parts « La Face B », « Apéromix » and « Release Party » are dropped and the last one left is the artist; « Inauguration salle de concert La Face B • Jour 1 » keeps both parts. Proven by: cases added to the existing title table and listing test, then the venue and title of the 20 La Face B rows on a production copy.
2. A title ending in « / Complet » (La Source) is sold out and loses the suffix. Proven by: a case in `cleanTitle`'s table.
3. L'Ampérage's event pages, « 11:00 pm – 05:00 », « 12:00 am – 06:00 », « 7:30 pm – 23:30 »: the start, in 24 h (23:00, 00:00, 19:30); the former 24 h form still read. Proven by: cases in the existing prefill test.
4. Austra Rocks' event pages: the time after a `<br>` as after « | », and the price of the « Prix : » line, ticket tiers only (no « + Soft », no pass). Proven by: the fixture refreshed from a real page; times and prices of the 6 rows on a production copy.

Filled from what is there:

5. Descriptions: MC2's from its JSON listing; L'Ampérage's and Austra Rocks' from the event pages already read, without the practical lines (access, price, newsletter). Proven by: the fixtures' expected values, then the count of rows without a description, per source, before and after on a production copy.
6. L'ilyade gets `Details`: price and description from its event pages, its ticket link still the listing's. Its timeout fits 4 listing pages and 14 event pages at 3 s. Proven by: a real sync on a production copy, 14 rows with a price.
7. A migration sets `event_details.read_at` to NULL for `amperage`, `austra-rocks` and `belle-electrique`'s La Face B rows, so that items 1, 4 and 5 reach rows already imported. Proven by: the migration applied to `prod.db`, then a sync.

Cancelled, postponed, vanished (`internal/store`, `internal/agenda/sync.go`, `internal/push`, `internal/web`):

8. `concerts.notice` (`cancelled`, `postponed`, `gone`, NULL) and `notice_at`, by a migration. `cleanTitle` returns the status it strips instead of dropping it, `listed` and `store.Event` carry it, and `ApplyImports` writes it on every live row of the source, a member's edited row included (their fields stay theirs), and clears it once the venue lists the event without it. Proven by: a store test (edited row noticed, its fields kept, notice cleared), as a wrong notice sends people away from a real concert.
9. An upcoming import missing from a listing read whole and without error: its page on the venue's site is read, once a day, at most 5 per venue and run, within the details budget. A 404 or 410, or a page dated another day, gives `gone`; a page still dated that day gives nothing; a page unread, nothing. The page's address is kept in a new `event_details.page`, else the row's ticket link when it is on the venue's site; neither: no check. Events our own filters skip (`humour`) stay unmarked, as their page still has the date. Proven by: a sync test with the fake site (404, another date, same date, listing in error), then a production copy: « Moodfino » and the two « Un pays supplémentaire » marked, the two humour shows and « Nasty Night #8 » not.
10. Shown as « Complet » is, with the same `.tag`: on the cards of both lists, the concert page, the public card and « Quoi de neuf »; « Complet » is left out beside « Annulé », and so are « Billets » and « Billetterie ». « Plus annoncé par la salle » has a line of hint on the concert page saying to check with the venue. The calendar exports prefix the title (« Annulé : … »). Proven by: `make verify-ui` with a demo concert of each kind, and `make shots-diff`.
11. Told as a move by the sync is (10:00 run, `Changes` with `bySync`), for `cancelled` and `postponed` only: « J'y vais » under « À faire », « Ça m'intéresse » under « Activités sur mes sorties ». An event whose date moves in the same run is told once. A cancelled concert gets no reminder the day before, no « Tu y vas ? » and no « Alors, … hier ? ». Proven by: cases in the existing notify tests.
12. Written down: ADR 0021 (notices: what sets and clears them, why nothing is hidden), `docs/design.md`, ADR 0011's « a cancelled concert stays until a member deletes it » marked superseded. Proven by: read once against the code.

Partial failures:

13. `sources` keeps the number of upcoming events of the last good listing. A listing read without error giving under half of it, when it was at least 10, fails at once with the new kind `shrunk`, worded on `/status` and in the alert; the reference is kept while it lasts, at most 7 days, after which the new level is accepted. No page is checked for item 9 that day. Proven by: a sync test (81 to 20 alerts, 81 to 60 does not, 8 to 3 does not), and `/status` seen once.

RPO:

14. RPO gets `Details`: a show page lists every date of a tour, « Vendredi 29 Janvier 2027 à 20:00 », « Grenoble – Le Summum », « Réservez à partir de 39 € »; the line of the event's own date gives time, hall, price and ticket link, the description is shared. The town still stands for the hall until the page is read. Timeout and budget fit 46 pages over 2 or 3 runs without starving the other venues, as promoters sync last. Proven by: a fixture with two Grenoble dates, then a real sync on a production copy: hall and time on each row read, and the 7 concerts already there not duplicated.
15. Group 1 follows `rpo` in production, after the deploy. Proven by: `scripts/admin sync` there. Waits for the owner's approval of the push and deploy.

## Pace

- Items 1 to 7 and 14 share the parsers; 8 to 13 share the store, the sync and the web. Two agents, a worktree each, side by side; the first lands first.

## Dropped

- Syncing more than once a day: new events come 2 days ahead at the least, 20 to 122 on average.
- Reading event pages again periodically: nothing but 3 descriptions changed.
- Merging or dropping followed sources: each has events of its own, one to four requests a day.
- Hiding a cancelled or vanished import, or notifying a vanished one: owner's choice; a venue's slip would pass unseen, or send a false alert.
- Calling an event vanished from its absence alone: 3 of the 6 found missing were still announced on their own page.

## Open questions

None.
