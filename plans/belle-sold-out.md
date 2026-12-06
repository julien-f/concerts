# A sold-out Belle Électrique page: Reelax link and description

Branch: `belle-sold-out`

## Problem

Once a La Belle Électrique concert is sold out, its venue page (`www.la-belle-electrique.com/fr/agenda/<slug>`) no longer links its billetterie: its « Billetterie » button leads to Reelax, the resale and waiting-list site (checked 2026-12-06 on `/fr/agenda/ben-plg`: the only ticketing link is `https://reelax-tickets.com/e/n/ben-plg-la-belle-electrique`). `ticketLink` (`internal/prefill/sites.go:173`) finds no billetterie link, so « Relire la billetterie » neither replaces the link nor fills the description: the venue page's own description (artist headings and paragraphs between the button and « Où ? ») is never read (`belleElectrique`, `sites.go:198`). On 2026-12-06, 8 upcoming sold-out concerts in production keep a venue-page link; 19 of 80 Belle Électrique rows in `event_details` have no ticket link, and rows already read are never read again (`internal/agenda/sync.go:180`).

Criteria: a sold-out concert's link leads where places can still be bought; its description is filled; one rule for prefill and the sync; no request to a site the app does not need to read.

Chosen (asked 2026-12-06): read the description on La Belle Électrique's venue page, and use its Reelax link as the ticket link when the page links no billetterie, without reading Reelax.

## Items

1. `belleElectrique` reads a description from the venue page: the texts from the first heading after the « Billetterie » button up to the « Où ? » heading (the artist blocks: heading, paragraphs; not the « Concert organisé par … » line before them), skipping photo credits (a text starting « © ») and `social-link` texts; a page without « Où ? » (the existing `belle-electrique-range.html`) gives none, rather than reading related events. The paragraph joining (heading → blank line, block → line, else space, `plain`) is shared with `retourDeSceneAbout` (`sites.go:328`) rather than copied. The hop (`Hop`, `fetch.go:161`) already lets the billetterie's description win and the page's fill in. Proven by: `parse_test.go` site table, a new hand-made fixture `testdata/belle-electrique-sold-out.html` (two artist blocks, credits, social links, organiser line, « Où ? » then « Nos autres concerts »); the existing Belle Électrique fixtures' expectations updated to the description they now give (`TestFetchHop`'s `venueOnly`, `fetch_test.go:157`); Retour de Scène's cases unchanged.
2. `belleElectrique`'s `TicketURL`: the billetterie link as today, else the page's one Reelax event link (`https://reelax-tickets.com/e/…`, a single distinct one, as `shotgunLink` does), rebuilt from its path. Proven by: the item 1 fixture gives the Reelax link; a page with both a billetterie and a Reelax link keeps the billetterie; two Reelax links give none.
3. A Reelax link is kept unread like a Shotgun one: a new `prefill.KeptUnread(url)` (Unreadable, or a `reelax-tickets.com` host) replaces `Unreadable` in the hop decision of `Fetch` (`fetch.go:141`) and of the sync (`sync.go:220`); `Unreadable` stays for a pasted link (its Shotgun message), so a pasted Reelax link is read as any page. Proven by: `TestFetchHop`-style case, a venue page naming Reelax, served by a test server that fails any other request: one request, `TicketURL` the Reelax link, no hop error; sync test beside `TestSyncShotgunLink` (`sync_test.go:408`): the detail keeps the Reelax link, one budget unit spent.
4. « Relire la billetterie » on a concert whose link is a sold-out venue page: the link becomes the Reelax one and the empty description is filled, « Complété depuis la billetterie : Lien de billetterie, Description ». Proven by: a case in `TestRefreshConcert` (`internal/web/prefill_test.go:190`) with the item 1 fixture served by `belleSites` (`testserver_test.go:95`).
5. Migration `0027_event_details_reread_belle.sql`: `read_at = NULL` for La Belle Électrique rows without a ticket link or a description, so the next syncs read them again with items 1–3 (budget-limited, as after migration 0019). Applied to `prod.db` before merging (CLAUDE.md), then `CONCERTS_DB=prod.db bin/concerts sync` there: the row `ben-plg` and concert 71 get the Reelax link and a description. Proven by: `make test` (migrations applied by every store test), the `prod.db` counts before/after and concert 71's row.
6. Docs: `docs/design.md` SSRF paragraph (line 47: Reelax kept unread like Shotgun) and prefill paragraph (line 475: La Belle Électrique's rule reads the artist blocks between « Billetterie » and « Où ? »). Proven by: read in the conformance review.

## Dropped

- Finding the billetterie's event id once sold out: its agenda lists events through an undocumented JavaScript API, fragile and more requests; its page then only says « Complet », where Reelax still sells places.
- Description only, link left on the venue page: the link would stay one step away from the resale.
- Reading Reelax pages: no schema.org data (checked 2026-12-06), and nothing the venue page lacks.
- Doing nothing (paste the billetterie link by hand): to redo for every sold-out concert, 8 already.

## Open questions

- Should the description also be read on other venues' pages without a billetterie (L'Ampérage's PERFORMA links Experimenta)? Proposal: not here; L'Ampérage's rule is separate and its pages were not checked for a description block.
