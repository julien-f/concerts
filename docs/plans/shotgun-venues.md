# Shotgun events through the venues' pages: plan

Branch `shotgun-prefill`; this file is deleted before the merge, what lasts goes into `docs/design.md` (slice 20, slice 12's venue list and out-of-scope line) and ADR 0012 (accepted).

ADR 0012 (chosen 2026-12-04): Shotgun is never read (slice 5). L'Ampérage sells through Shotgun: its 22 imports have no price and the venue page as the link. Austra Rocks (Neyrpic) sells through Shotgun and is not a venue. Sample prefill rate 12/30; target 22/30.

## Items

1. **Never read, kept as a link**: `prefill.Unreadable(url) bool`, true for `shotgun.live` and its subdomains: the one list of hosts that block plain clients and whose link is still kept.
   Proven by: table test in `internal/prefill/fetch_test.go` (host, subdomain, look-alike `shotgun.live.example`, http, other host).
2. **`prefill.Fetch` on an unreadable link**: a pasted one is not requested, `err` wraps `prefill.ErrUnreadable`; a venue page naming one: no hop, `res` returned with that `TicketURL` and no `hopErr`, so the form replaces the pasted link by it, as for a hop.
   Proven by: `fetch_test.go` cases with a test server counting requests: pasted Shotgun link → `ErrUnreadable`, zero requests; venue page naming a Shotgun link → its result with `TicketURL`, one request.
3. **Form message**: on `ErrUnreadable`, « Shotgun ne laisse pas lire ses pages : colle le lien de la page de la salle, ou remplis à la main. », in « Pré-remplir » and « Relire la billetterie »; the pasted link kept in the field.
   Proven by: `newTestServer` table case in `internal/web` for both routes.
4. **Site rules get `now`**: `page` carries the Paris `now` that `Parse` already has; `agenda.listingDate`'s year inference moves to `prefill.FrenchDateNear(s, today)`, used by both (stated once).
   Proven by: `listingDate`'s existing tests moved to prefill and passing unchanged; `go test ./internal/agenda` green.
5. **Abbreviated months**: `FrenchDate` reads « janv. févr. mars avr. mai juin juil. août sept. oct. nov. déc. », dot optional.
   Proven by: table cases in `parse_test.go` (« 18 déc 2026 », « 3 sept. 2027 », « 1 juil 2027 »), and a non-month « dé 2026 » refused.
6. **Shotgun event link on a page**: `shotgunLink(p)`: the one distinct `https://shotgun.live/[lang/]events/<slug>` link; `…/venues/…` ignored; two distinct event links: none.
   Proven by: cases in `parse_test.go`: Ampérage fixture (venue link in the header + event button), two-event page → "", none → "".
7. **L'Ampérage rule** (`amperage.fr`): date and time from `p.date-heure`, price from `p.tarif` through `textPrice`, ticket link `shotgunLink`.
   Proven by: real fixture `internal/prefill/testdata/amperage.html` (Basement #8): 2026-12-18, 23:00, « 5–10 € », `https://shotgun.live/events/basement-8`; seen failing first.
8. **Austra Rocks rule** (`austrarocks.com`): first text after « Partager sur facebook »: date (« Mercredi 9 décembre », year optional via `FrenchDateNear`, cut at « – » or « | »), time if any, `shotgunLink`; venue « Austra Rocks ».
   Proven by: real fixtures `austrarocks.html` (MAMACITA: 2026-12-11, 22:00, Shotgun link) and `austrarocks-noyear.html` (MADAM: 2026-12-09, no time).
9. **Sync keeps an unreadable link without hop**: in `details` (`internal/agenda/sync.go`), the page's result kept with its `TicketURL`, which `ticketLink` keeps when the venue lists `shotgun.live` in `Ticketing`.
   Proven by: `sync_test.go`: an Ampérage listing and event page served by a test server give price and the Shotgun link, no request to the Shotgun host.
10. **L'Ampérage reads event pages**: `Details: true`, `Ticketing: shotgun.live`; existing owned imports updated by the usual rule, edited ones untouched.
    Proven by: `TestVenues` with `amperage.html` as its event-page fixture (ticket link allowed by `Ticketing`); the sync test of item 9.
11. **Austra Rocks venue** (`austra-rocks`, « Austra Rocks »): listing `https://www.austrarocks.com/villes/grenoble/` (robots.txt `/wp-admin/` only, checked 2026-12-04), items `li.splide__slide`: link, `h3` title, `.event-booking` date (`FrenchDateNear`); id the `/evenements/<slug>/` slug; titles with « comedy », « humour », « stand-up », « stand up » skipped. `Details: true`, `Ticketing: shotgun.live`, `timeout: 1 * time.Minute`; MC2 to `1 * time.Minute` too (3 JSON pages, no event pages) so the venues' sum stays at 13.5 min.
    Proven by: `parsers_test.go` on real listing fixture `testdata/austrarocks.html` (6 items, Brako Comedy Club skipped, past ones dated in 2026); `TestVenues` (sum, event-page fixture).
12. **Measure**: `scripts/prod-copy`, a local `concerts sync` of `prod.db` with the group following `austra-rocks`, the sample's fields counted.
    Proven by: query output on `prod.db` for the five sample events, before 12/30, target 22/30; numbers in the merge body.
13. **Docs**: design.md slice 20 and slice 12 lines, ADR 0012 accepted; this file deleted.
    Proven by: `grep` of design.md for « Austra Rocks » and « Shotgun »; `make check` green.

## Dropped

- A per-venue « don't read the ticket link » flag: the same host for every venue and the form; one host list instead.
- Reading Austra Rocks' prices: its pages give none.
- Looking up a pasted Shotgun link among imports: not in the ADR's decision; later if pasted Shotgun links keep coming.

## Open questions

- Austra Rocks lists few events: a month with no upcoming music would fail the sync (« no upcoming concert »), as for any venue. Accepted unless a reviewer proposes better.
