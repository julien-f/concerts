# Shotgun events through the venues' pages: plan

On `shotgun-prefill`, deleted before the merge; what lasts goes into `docs/design.md` (slice 20, slice 12's venue list and out-of-scope line), `docs/operations.md` if a step changes, and ADR 0012 (accepted).

## Need

ADR 0012 (chosen 2026-12-04): Shotgun is never read (slice 5). L'Ampérage sells through Shotgun: its 22 imports have no price and the venue page as the link. Austra Rocks (Neyrpic) sells through Shotgun and is not a venue. Sample prefill rate 12/30; target 22/30.

## Decisions

- **Never read, kept as a link**: `prefill.Unreadable(url) bool`, true for `shotgun.live` and its subdomains, the one list of hosts that block plain clients and whose link is still kept. Rejected: a per-venue flag (the same host for every venue and the form).
- **`prefill.Fetch`**: a pasted unreadable link is not requested: `err` « unreadable host », so the form says « Shotgun ne laisse pas lire ses pages : colle le lien de la page de la salle, ou remplis à la main. » (also « Relire la billetterie » on such a concert). A venue page naming an unreadable ticket link: no hop, `res` returned with that `TicketURL` and no `hopErr`, so the form replaces the pasted link by it, as for a hop.
- **Sync `details`**: no hop to an unreadable link; the page's result kept with its `TicketURL`, which `ticketLink` keeps when the venue lists `shotgun.live` in `Ticketing`.
- **Site rules get `now`**: `page` carries the Paris `now` Parse already has; `agenda.listingDate`'s year inference moves to `prefill` (exported, `FrenchDateNear(s, today)`), used by both, stated once.
- **Shotgun event link on a page**: `shotgunLink(p)`: the one distinct `https://shotgun.live/[lang/]events/<slug>` link (venue links `…/venues/…` ignored); two distinct ones: none.
- **L'Ampérage** (`amperage.fr` rule): date and time from `p.date-heure` (« 18 déc 2026 », « 23:00 – 04:00 »: `FrenchDate` learns « janv., févr., mars, avr., mai, juin, juil., août, sept., oct., nov., déc. » with or without the dot), price from `p.tarif` through `textPrice`, ticket link `shotgunLink`. Venue: `Details: true`, `Ticketing: shotgun.live`.
- **Austra Rocks** (`austra-rocks`, « Austra Rocks »): listing `https://www.austrarocks.com/villes/grenoble/` (robots.txt: `/wp-admin/` only, no challenge, checked 2026-12-04), items `li.splide__slide`: link, `h3` title, `.event-booking` date without year (`FrenchDateNear`); id the `/evenements/<slug>/` slug. Comedy and stand-up skipped (title words « comedy », « humour », « stand-up », « stand up »). Event page rule (`austrarocks.com`): first text after « Partager sur facebook »: date (« Mercredi 9 décembre », year optional, cut at « – » or « | »), time if any (`FrenchTime`), `shotgunLink`; venue « Austra Rocks ». `Details: true`, `Ticketing: shotgun.live`, `timeout: 1 * time.Minute`; MC2 to `1 * time.Minute` too (3 JSON pages, no event pages), so the venues' sum stays at 13.5 min (`TestVenues`).
- **Existing Ampérage imports**: pages never read, so read at the next runs within the 40-page budget; the usual rule updates owned imports (price, Shotgun link); edited ones keep theirs.

## Risks

- Austra Rocks lists few events: a month with no upcoming music would fail the sync (« no upcoming concert »), as for any venue; accepted, noted in operations if it happens.
- An Ampérage import's « Relire la billetterie » now meets the Shotgun link: the new message, not a fetch.

## Steps (one commit each, `make check` green)

1. Prefill: `Unreadable`, `Fetch` without request or hop for it (tests: pasted Shotgun link never requested; venue page naming one returns it, no hop request), `now` in `page`, `FrenchDateNear` (moved tests), abbreviated months, `shotgunLink`, Ampérage and Austra Rocks rules with real fixtures (`amperage.html`, `austrarocks.html`, `austrarocks-noyear.html`), cases seen failing first. Web: the form's message for an unreadable link (`newTestServer` case).
2. Agenda: `details` keeps an unreadable link without hop; Ampérage `Details`/`Ticketing`; Austra Rocks venue, parser and listing fixture; MC2 timeout; `TestVenues` event-page fixtures for both. Sync test: an Ampérage listing and page give price and the Shotgun link, no request to Shotgun.
3. Measure: `scripts/prod-copy`, a local sync of `prod.db` with the group following `austra-rocks`, the sample's fields counted (before 12/30); numbers into the merge body.
4. Docs (design.md slice 20 and slice 12 lines, ADR 0012 accepted); delete this file.
