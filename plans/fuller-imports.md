# Fuller imports

Branch: `fuller-imports` (merged with `--no-ff`).

## Problem

An imported concert should differ as little as possible from one added by hand from the same link. Today, for venues whose event pages the sync reads (La Belle Électrique, La Source, Retour de Scène):

- the sync reads the venue's event page with `prefill.Parse` but never follows it to the ticketing page it names, where the description (JSON-LD `Event`) is: `prefill.Fetch` does that hop for a hand-added concert (`internal/prefill/fetch.go:108`), the sync's `details` does not (`internal/agenda/sync.go:197`);
- of what the page gives, `event_details` keeps only time, price, ticket link and address (migration 0014): description and on-sale date are dropped;
- « Relire la billetterie » on an import compares with `venue_events` (`store.SourceEvent`, `internal/store/venues.go:158`) and reads nothing: a ticket link, description or on-sale date the page gained later never shows up (e.g. production concert 71 « BEN plg », page read once on 2026-11-19, no ticket link).

Criteria: same fields as a hand-added concert from the same link; politeness to venue sites (robots.txt `Crawl-delay: 10` on both ticketing hosts, `/agenda/` allowed, checked 2026-12-04); one code path for « what a page gives » where possible; no extra request on a page load, only in the daily sync and on a member's click.

Chosen approach (brainstorm 2026-12-04): the sync follows the ticketing hop and keeps everything the pages give; existing imports get their pages read once more; « Relire la billetterie » on an import reads the page like for a hand-added concert, the venue's agenda still winning where it says something.

## Items

1. Migration `0018_event_details_more.sql`: `event_details` gains `description` and `on_sale_date` (NULL if none); `venue_events` gains the same two columns; `UPDATE event_details SET read_at = NULL` so every kept page is read once more (the `unread[2]` queue of `details`, `internal/agenda/sync.go:146`). `store.EventDetail` and `PutEventDetail`/`EventDetail` carry the two fields; `SourceEvent` returns them. Proven by: store tests round-tripping both fields through `PutEventDetail`/`EventDetail` and `ApplyImports`/`SourceEvent`, and a migration test that an existing row's `read_at` is NULL afterwards.

2. Sync follows the hop: `details` reads the event page, and when `prefill` names a ticketing link on a host of the venue's `Ticketing` list, reads that page too (same politeness: per-host delay, robots-checked hosts listed in `Site`), keeping the ticketing page's result only if it has the same date, as `prefill.Fetch` does; the hop costs one unit of the run's budget. Share the hop rule with `prefill.Fetch` rather than copying it (e.g. a `prefill` function taking a getter). La Belle Électrique and La Source list their `billetterie.` host in `Site`, with the robots.txt note. Proven by: sync test with a fake venue serving an event page naming a ticketing page with a description: the event's description, on-sale date and ticket link are imported; cases: hop page 404, hop with another date (ignored), hop to a host off the list (not requested), budget exhausted between page and hop.

3. Sync keeps and imports description and on-sale date: `details` stores them in `event_details`, `fill` copies them to the listing (listing wins, it has neither today), `Venue.event` passes them through `validate.Concert` (description via the same `fitParagraphs` as the web prefill, moved where both can use it), and `venue_events` keeps them. A row the import owns is updated in place, so existing never-edited imports gain them at their next read. Proven by: sync test asserting the concert row's description (including one over 2000 runes, cut) and on-sale date; an invalid on-sale date is dropped, never the event.

4. « Relire la billetterie » on an import reads the concert's ticket link through `s.prefill` like a hand-added one, then lays the venue's `venue_events` values over it (non-empty agenda values win, `sold_out` from the agenda only); if the page cannot be read, it falls back to the agenda alone, without the error message. Proven by: `TestRefreshFromVenue` cases: page gives a description and an on-sale date the agenda lacks → filled; page and agenda disagree on the price → agenda's offered; page unreadable → same result as today.

5. Docs: `docs/design.md` slice 12 (event pages paragraph, « Relire la billetterie » source, out-of-scope list: remove « descriptions from event pages »), and the comments of `details`/`fill`/`refreshConcert`. Proven by: `grep -n "descriptions from event pages" docs/design.md` returns nothing; review.

6. Production check after deploy: concert 71 and 96 (token links from the brainstorm) gain a description after the next sync runs, and the sync's `event_pages_left` drains within a few days. Proven by: read-only `sqlite3` query on the deploy host and the sync logs.

## Dropped

- Daily or weekly automatic re-reading of event pages (sold out, on-sale date, new ticket link): many more requests to sites asking 10 s between pages, and more code; « Relire la billetterie » covers the member who cares.
- Keep « Relire » comparing with the database only: a ticket link or on-sale date published later would stay invisible.
- Do nothing: imports stay poorer than hand-added concerts.
- Event pages for MC2, L'Ampérage, L'ilyade: no prefill rule or link on the page (out of scope in slice 12); unchanged.

## Open questions

- Does La Source's venue page name its ticketing link the way La Belle Électrique's does (the prefill site rule rebuilds `/agenda/<id>`)? Check with its fixture before item 2; if not, the hop simply never happens there.
