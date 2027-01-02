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

1. La Belle Électrique: the hall line « La Face B » gives the venue « La Face B », 42 boulevard Clemenceau, 38100 Grenoble, instead of `elsewhere` at La Belle Électrique; a pasted link gives the same, read from the page's « Où ? » block or a constant kept in `prefill` (`agenda` imports it), and the billetterie's venue must not win in `Hop` (P7). In a title split at « • », the parts « La Face B », « Apéromix » and « Release Party » are dropped, whatever their case, and the last one left is the artist; a last part like « Jour 1 » keeps the whole title (P5). Proven by: cases in the existing title table and listing test, a pasted-link case with a hop, then the venue and title of the La Face B rows on a production copy.
2. A title ending in « / Complet » (La Source) is sold out and loses the suffix. Proven by: a case in `cleanTitle`'s table.
3. L'Ampérage's event pages, « 11:00 pm – 05:00 », « 12:00 am – 06:00 », « 7:30 pm – 23:30 »: the start, in 24 h (23:00, 00:00, 19:30); the former 24 h form still read. Proven by: cases in the existing prefill test.
4. Austra Rocks' event pages: the time is the first one of the « Horaires : » line, the old rule as a fallback (P4); the price from « Prix : » to the paragraph's end, over several `<br>` lines, ticket tiers only (no « + Soft », no pass), those marked « (complet) » left out (P8). Proven by: fixtures of Nasty Night (16,01 €) and Cardio Rave (19:00, 11–15 €), then the 6 rows on a production copy.

Filled from what is there:

5. Descriptions: MC2's from its JSON listing, paragraphs kept with `prefill`'s `prose`, exported (P10); L'Ampérage's and Austra Rocks' from the event pages already read, without the practical lines (access, price, newsletter). Proven by: the fixtures' expected values, then the count of rows without a description, per source, before and after on a production copy.
6. L'ilyade gets `Details`: price and description from its event pages, its ticket link still the listing's. Its pages give dates without a year: `FrenchDateNear` (P3). Its timeout fits 4 listing pages and 14 event pages at 3 s. Proven by: the Pop Corn page as fixture, a real sync on a production copy, 14 rows with a price.
7. Migration 0038: `event_details.venue` for item 14, and `read_at` set to NULL for `amperage`, `austra-rocks` and the La Belle Électrique rows whose artist was wrong, as only `listen` depends on it there (F9, P6). Proven by: the migration applied to `prod.db`, then a sync.
16. Filling an empty time, or a town replaced by its hall at the same date and time, is not a move: `setMoved` (`internal/store/concerts.go`) leaves `moved_at` alone, for the sync only; a hall replaced by another (La Face B) still is one (U7, F7). Proven by: a store test, as items 4 and 14 would otherwise notify everyone who answered.

RPO:

14. RPO gets `Details`: a show page lists every date of a tour, « Vendredi 29 Janvier 2027 à 20:00 », « Grenoble – Le Summum », « Réservez à partir de 39 € ». The wanted date is passed to the rule; its own line gives time, hall and price, the description is shared. The hall replaces the town through `event_details.venue` (P2, F7). The show page stays the ticket link: the booking site is off `Site`, and L'ilyade's links to RPO's show pages are what the dedup matches (P1). A page shared by several dates is read once per run. Timeout 75 s, about 20 pages a run, within `TestVenues`' margin (F8, P9). Proven by: a fixture with two Grenoble dates, a dedup case by link, then real syncs on a production copy until `event_pages_left` is 0: hall and time on each row, the 7 concerts already there not duplicated.
15. Group 1 follows `rpo` in production, after the deploy, and the sync is run until no page is left. Proven by: `scripts/admin sync` there. Waits for the owner's approval of the push and deploy.

Cancelled, postponed, vanished (`internal/store`, `internal/agenda/sync.go`, `internal/push`, `internal/web`):

8. Migration 0039: `concerts.notice` (`cancelled`, `postponed`, `gone`, NULL) and `notice_at`. `cleanTitle` returns the status it strips instead of dropping it, `listed` and `store.Event` carry it, and `ApplyImports` writes it on every live row of the source, a member's edited row included (their fields stay theirs), except an edited row dated otherwise than the venue says (F5). Only the venue listing the event again clears it, without the word; `gone` is never written over another notice (F1). An event first seen cancelled is not inserted (U6). Proven by: a store test (edited row noticed and its fields kept, edited date left alone, `cancelled` then delisted stays `cancelled`, cleared on return), as a wrong notice sends people away from a real concert.
9. An upcoming import missing from a listing read whole, without error nor `over_cap`: its page on the venue's site is read, before the event pages (F4), at most 5 per venue and run, the least recently checked first (after them since the review: one answering 503 stopped them every day). « Missing » is judged on every id the parser gave, before the past, cap and validity filters. A 404 or 410, or a page that reads well and gives dates, none of them the one the venue last gave (never the row's, which a member may have corrected; every date of the page counts: U3, F2), gives `gone`; anything else, nothing. A table `event_pages(source, source_id, date, page, checked_at)`, written at each listing read, holds the address; a row older than it uses its ticket link when it is on the venue's site (F12); neither: no check. Proven by: a sync test with the fake site (404, page of two dates, another date, same date, member's corrected date, listing in error), then a production copy: « Moodfino » and the two « Un pays supplémentaire » marked if their link allows it, the two humour shows and « Nasty Night #8 » not.
17. An event back under another id is the same concert: before inserting, when exactly one missing row of the source, tombstones included, has the same bill and day (for RPO, the same show path, whatever the day), it takes the new id and is updated, so its answers stay and a new date is told as a move (F3, U3). Proven by: a store test (renamed slug, moved RPO date, two candidates left alone), as answers would be lost.
10. Shown with the same `.tag` as « Complet », which is left out beside « Annulé », as are « Billets » and « Billetterie »: cards of both lists, concert page, public card, « Quoi de neuf » (« annulée », « reportée » in « Cette semaine »: U5). Hints on the concert page: « Reporté : vérifie la date auprès de la salle. », « La salle ne l'annonce plus à cette date : vérifie auprès d'elle. » (U2, U3). The link preview, « Partager », the Google Agenda link and the calendar files prefix the title; a cancelled one drops its ticket line there and is `TRANSPARENT`; « Même jour » skips it (U4). Proven by: the existing ics and share tests extended, `make verify-ui` with a demo concert of each kind, and `make shots-diff`.
18. A cancelled concert asks nothing: no « J'y étais », rating form, « Bientôt », « Tu y vas ? » nor reminder (U1); a postponed one still at its old date gets no « Alors, … hier ? » (F6). Proven by: one table test over these views, notify's included.
11. Told in the 10:00 run, as a move by the sync is (`Changes` with `bySync`), for `cancelled` and `postponed` only: « J'y vais » under « À faire », « Ça m'intéresse » under « Activités sur mes sorties ». « X est annulé (…) », « X est reporté : vérifie la date », or « X est reporté au … » when the date moved in that run, told once (F11). Those told of a cancellation are told when the venue withdraws it, as for a restore (ADR 0019). Reminders of a postponed or vanished concert say so (U2, F6). Proven by: cases in the existing notify tests.
12. Written down: ADR 0021 (what sets and clears a notice, why nothing is hidden; limit: a hand-added concert is the members', the venue's cancellation is not seen on it), `docs/design.md`, ADR 0011's « a cancelled concert stays until a member deletes it » marked superseded. Proven by: read once against the code.

Partial failures:

13. `sources` keeps the number of upcoming events of the last good listing and its date (F10). A listing read without error giving under half of it, when it was at least 10, fails at once with the new kind `shrunk`: « Le programme de X a perdu plus de la moitié de ses sorties : à vérifier » on `/status` and in the alert (U8). The reference is kept while it lasts, at most 7 days, then the new level is accepted silently. No page is checked for item 9 that day. Proven by: a sync test (81 to 20 alerts, 81 to 60 does not, 8 to 3 does not, accepted after 7 days without « rétabli »), and `/status` seen once.

## Pace

- Two agents, a worktree each, side by side, both merged into `sources-pass`: `sources-parsers` (1 to 7, 14, 16; migration 0038), then `sources-notices` (8 to 13, 17, 18; migration 0039). Shared files: `sync.go`, `cleanTitle`, `concerts.go`, in different functions.
- Another branch series (`feedback`, `welcome-tips`, `short-help`) also adds migrations from 0038 and takes ADR 0022 and slices 60 to 62: just before landing, renumber the migrations to the next free numbers on `main` (no gap allowed) and fix their mentions; a slice here starts at 63.

## Dropped

- Syncing more than once a day: new events come 2 days ahead at the least, 20 to 122 on average.
- Reading event pages again periodically: nothing but 3 descriptions changed.
- Merging or dropping followed sources: each has events of its own, one to four requests a day.
- Hiding a cancelled or vanished import, or notifying a vanished one: owner's choice; a venue's slip would pass unseen, or send a false alert.
- Calling an event vanished from its absence alone: 3 of the 6 found missing were still announced on their own page.

## Open questions

None.
