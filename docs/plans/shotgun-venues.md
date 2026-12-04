# Shotgun events through the venues' pages: plan

Branch `shotgun-prefill`; this file is deleted before the merge, what lasts goes into `docs/design.md` (slice 20, slice 12's venue list and out-of-scope line, the « Relire » lines) and ADR 0012 (accepted).

ADR 0012 (chosen 2026-12-04): Shotgun is never read (slice 5). L'Ampérage sells through Shotgun: its imports have no price and the venue page as the link. Austra Rocks (Neyrpic) sells through Shotgun and is not a venue. Sample prefill rate 12/30; target 22/30.

Reviewed once (prefill F, sync S, members U); amendments tagged.

## Items

1. **Never read, kept as a link**: `prefill.Unreadable(url) bool`, true for https/http `shotgun.live` and its subdomains (case and trailing dot aside): the one list of hosts that block plain clients and whose link is still kept.
   Proven by: table test in `internal/prefill/fetch_test.go`: host, `www.shotgun.live`, `SHOTGUN.LIVE.`, look-alike `shotgun.live.example`, other host (U6, F8).
2. **`prefill.Fetch` on an unreadable link**: a pasted one is not requested, `err` wraps `prefill.ErrUnreadable`; a venue page naming one: no hop, `res` returned with that `TicketURL` and no `hopErr`, so the form replaces the pasted link by it, as for a hop. Doc comments of `Fetch` and `Result.TicketURL` say a ticket link may be kept unread (F8).
   Proven by: `fetch_test.go` with a test server counting requests: pasted Shotgun link → `ErrUnreadable`, zero requests; venue page naming a Shotgun link → its result with `TicketURL`, one request.
3. **Form messages**: `Unreadable` checked in `s.prefill` before the limiter (`internal/web/prefill.go:65`), so it costs no slot (U4, F8). « Pré-remplir »: « Shotgun ne laisse pas lire ses pages : essaie la page du concert sur le site de la salle, ou remplis à la main. »; « Relire la billetterie »: « Shotgun ne laisse pas lire ses pages : complète à la main. » (U1), U+202F before « : »; the pasted link kept.
   Proven by: `newTestServer` cases: exact strings with ` ` for both routes; a Shotgun paste with the limiter full still gets the Shotgun message; Relire keeps focus on the button and the ticket field unchanged; an Ampérage page pasted (test server) gives « Lien de billetterie trouvé… », the Shotgun link and the price (U6).
4. **Site rules get `now`**: `page` carries the Paris `now` that `Parse` has; `listingDate`'s year inference moves to `prefill.FrenchDateNear(s, today)` (no-year dates only); the « Du … au … » range cut stays in `agenda.listingDate` with its tests (F3). With a weekday, only a year whose weekday matches is accepted, else "" (S3).
   Proven by: year cases moved to `parse_test.go` and passing; new cases: weekday mismatch → "", stale « Samedi 21 novembre » with today 2027-09-20 → "" (S3); agenda range cases unchanged.
5. **Abbreviated months**: `FrenchDate` reads « janv. févr. fév. mars avr. mai juin juil. juill. août sept. oct. nov. déc. », dot optional (F10).
   Proven by: `parse_test.go` cases « 18 déc 2026 », « 3 sept. 2027 », « 1 juill. 2027 », and « dé 2026 » refused.
6. **Shotgun event link on a page**: `shotgunLink(p)`: from links `https://[www.]shotgun.live/[lang/]events/<slug>` (slug `[a-z0-9-]{1,200}`), rebuilt as `https://shotgun.live/events/<slug>`, query dropped; `…/venues/…` and relative hrefs ignored; two distinct slugs: none (U5, F4, A3).
   Proven by: `parse_test.go`: same slug with and without `/fr/` → one link; query dropped; two slugs → ""; none → ""; Ampérage fixture (venue link in the header + event button).
7. **L'Ampérage rule** (`amperage.fr`): date from `p.date-heure` (« 18 déc 2026 »), time `HH:MM` read in the rule (F2); price: `p.tarif` split on « / », parts starting « Pass » dropped, amounts directly followed by « € », as a range (F1); venue « L'Ampérage »; ticket link `shotgunLink`. The form's artist: the rule reads the `h1` (the title is « L'Ampérage — BASEMENT #8 », venue first), and `Parse` takes JSON-LD's artist, then the site rule's, then the title's: a site artist never replaces a JSON-LD one (F7, A1).
   Proven by: trimmed real fixtures: Basement 2026-12-18 23:00 « 5–10 € » `https://shotgun.live/events/basement-8`; Nuits « 12,30–15 € »; Avaland « 17–20 € »; empty `p.tarif` → no price; a page without a Shotgun button → no ticket link (U6); artist « NOVA TEST #8 » as the `h1` writes it (the form only; imports keep the listing's title); a page with both an Event and an `h1` keeps the Event's artist (A1); existing rules' cases unchanged.
8. **Austra Rocks rule** (`austrarocks.com`): date from the page's `.event-booking` text (« Mercredi 9 decembre », `FrenchDateNear`, weekday checked); the year of the first paragraph is deliberately not read: `.event-booking` is on every page (A2); time `FrenchTime` on the parts after « | » of the first text after « Partager sur facebook » only (F6); `shotgunLink`; venue « Austra Rocks ».
   Proven by: trimmed real fixtures: MAMACITA 2026-12-11 22:00 + link; MADAM 2026-12-09, no time, `/fr/events/` link rebuilt; a page without `.event-booking` → `Result{}` (no venue); a non-date `.event-booking` → `Result{}` (F6); a `.event-booking` whose weekday matches no near year → `Result{}` (A2).
9. **Sync keeps an unreadable link without hop**: in `details` (`internal/agenda/sync.go:226`), `prefill.Unreadable(res.TicketURL)` skips `hop` and `dead`; the link kept, then `ticketLink` keeps it when the venue lists `shotgun.live` in `Ticketing` (S1, F9).
   Proven by: `sync_test.go`, seen failing first: an Ampérage listing and event page give an import whose ticket link is the Shotgun one and whose price is filled, and `event_details.ticket_url` holds it; an event page dated otherwise than the listing → no Shotgun link kept (S1).
10. **L'Ampérage reads event pages**: `Details: true`, `Ticketing: shotgun.live`. Upcoming owned imports (12 on 2026-12-04) are updated in place (same `data-event-id`), edited ones untouched (S5).
    Proven by: `TestVenues`: `amperage` and `austra-rocks` in `eventPages`, its assertion `!v.site(u) && !(prefill.Unreadable(s) && v.ticketing(u))` (S2); a sync test where an edited Ampérage import keeps its venue link (U6).
11. **Austra Rocks venue** (`austra-rocks`, « Austra Rocks »): listing `https://www.austrarocks.com/villes/grenoble/` (robots.txt `/wp-admin/` only, checked 2026-12-04), items `li.splide__slide` with an `/evenements/<slug>/` link (image slides skipped), `h3` title, `.event-booking` date (`FrenchDateNear`); id the slug; titles with « comedy », « humour », « stand-up », « stand up » skipped; club nights kept (slice 12: « club nights included »). `Details: true`, `Ticketing: shotgun.live`, `timeout: 1 * time.Minute`.
    Proven by: `parsers_test.go` on the real listing: 6 events, 5 image slides skipped, Brako Comedy Club skipped, « 9 decembre » read, past ones dated 2026 (S7, F5); `TestVenues`.
12. **Measure**: the sample's fields from the parsed events (listing + pages through the sync's code on the live sites, not `prod.db` rows: MADAM is a duplicate there, S6).
    Proven by: a test-only or `concerts`-free script output for the five sample events: before 12/30, target 22/30; numbers in the merge body.
13. **Docs**: design.md slice 20, slice 12 venue list and out-of-scope line, line 47 and slice 5 « Relire » lines (an import whose link is Shotgun: no reading) (U2); operations.md `TimeoutStartSec=17min` and the one `make install` (R3); ADR 0012 accepted, its consequence corrected to « upcoming owned imports » (S5) and its year rule « from the weekday » matched with item 4 (U7); operations.md's per-venue minutes; this file deleted.
    Proven by: `grep` of design.md and the ADR for « Shotgun », « Austra Rocks »; `make check` green.
14. **Listing health** (S, F, U agreed in round 2; R1): a venue fails when its parser returned no item with a date, past ones included, not when none is upcoming: a listing of past events is no breakage, while a date parser gone wrong still fails. Items a parser drops (comedy, talks, image slides) are not counted: a listing of skipped events only still fails (accepted limit, stated in design.md). A typo in a listing's weekday drops that event (design.md slice 12).
    Proven by: `sync_test.go`: only past items → no failure, zero imports; empty listing → failure; items whose dates don't parse → failure; one past item only → no failure.
15. **Time budget** (S4): MC2 kept at 2 min (no measured duration; a page may take 20 s); `TimeoutStartSec` 15 → 17 min in `deploy/concerts-sync.service`, so the sum (14.5 min) keeps `TestVenues`' 9/10 margin; `make install` needed once (operations.md).
    Proven by: `TestVenues` green with the new sum.

## Dropped

- A per-venue « don't read the ticket link » flag: the same host for every venue and the form; one host list instead.
- Reading Austra Rocks' prices: its pages give none.
- MC2 halved to 1 min (S4): no measured duration.
- Looking up a pasted Shotgun link among the group's imports (U3): not in the ADR's decision; asked to the user with the open choices at the end.

## Open questions

- None blocking.
