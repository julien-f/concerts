# 0012: Shotgun events through the venues' own pages

Status: accepted (2026-12-04).

## Context

- Shotgun answers every non-browser client with a JS challenge, and slice 5 keeps it so: no browser User-Agent, no challenge solving, no proxy. A pasted Shotgun link prefills nothing.
- Production on 2026-12-04 (`scripts/prod-query`): 211 live concerts, 18 added by hand. One hand-added concert has a Shotgun link (Austra Rocks, Neyrpic); the 22 imports from L'Ampérage are the larger gap: its event pages sell through Shotgun, but the import keeps the venue page as the link and has no price (22 of 22) and no on-sale date.
- Sample: five real Shotgun events of the group's area, fields a member gets today among artist, date, time, venue, price and Shotgun link (on-sale date apart: no legitimate source below gives it):

| Event | Venue | Path today | Fields today |
|---|---|---|---|
| Joris Delacroix & Guests, 5 Dec. | Austra Rocks | Shotgun link pasted | 0/6 |
| MADAM + Send Me Love Letters + Faith in Agony, 9 Dec. | Austra Rocks | Shotgun link pasted | 0/6 |
| Avaland + Lionsoul + Scale Of Alkan, 5 Dec. | L'Ampérage | import | 4/6 |
| Les Nuits Parallèles #8 (Nuit 2), 11 Dec. | L'Ampérage | import | 4/6 |
| Basement #8, 18 Dec. | L'Ampérage | import | 4/6 |

  Prefill rate: 12/30 (40 %).

## Options

| Option | Fields | Sample | Phone gestures | Maintenance | New dependency | Terms |
|---|---|---|---|---|---|---|
| **Venue agendas**: L'Ampérage's event pages read; Austra Rocks added as a venue | Ampérage: + price (visible text), + Shotgun link (the page's button). Austra Rocks: artist, date (no year: the next such day; past items marked by the page), venue, Shotgun link; a time on some pages, never a price | 22/30 (73 %): Ampérage 6/6 each; MADAM 4/6; Joris Delacroix not on Austra Rocks' agenda | none (import) | one more parser, one rule; breaks like the others (sync fails loudly) | none | plain WordPress pages, `robots.txt` blocks `/wp-admin/` only, no challenge |
| OpenAgenda API | whatever an agenda publishes | 0/5: no agenda found for either venue | none | an API key, a mapping per agenda | none (HTTP + JSON) | public key for published events |
| Infoconcert | artist, date, venue, price | not measured | none | scraping a See Tickets site | none | no API; database rights claimed, terms not found |
| Songkick / Bandsintown | artist, date, venue, sometimes time | Songkick lists both Austra Rocks events | none | — | — | rejected in [ADR 0011](0011-venue-imports.md): Songkick refuses hobby projects, Bandsintown is queried by artist |
| Web Share Target | page title and URL only; the server still cannot read Shotgun | ≤ artist, 0–1/6 | share → app (installed PWA) | manifest + service worker | none | Android only: Safari on iOS has no share target |
| Pasted page text | artist, date, time, venue, price, maybe on-sale, read from what the member copied | not measured: the page cannot be read here without passing the challenge | select all + copy in the browser (no copy in Shotgun's app) + paste; awkward on a phone | a free-text parser for a page we cannot fetch to keep fixtures | none | the member's own reading |
| `.ics` import | date, time, venue, title | not measured: no public `.ics` found on Shotgun | download + upload a file | small | none | — |
| Shotgun organiser API | everything, on-sale included | per organiser only | none | a token per organiser | none | organiser-only (Smartboard → Integrations); needs each venue to hand over a token: documented, not contacted |
| Forwarded confirmation e-mail | after purchase only | 0/5 before buying | forward a mail | inbound mail (MX, parsing, spam) | mail stack | — |

## Decision

- Venue agendas: read L'Ampérage's event pages (price, Shotgun link as the ticket link, never fetched), and add Austra Rocks as a venue (Shotgun link kept as is).
- A Shotgun link is never fetched: the import stores it, « Billetterie » opens it in the member's browser.

## Consequences

- 12/30 → 22/30 on the sample, measured by a real sync on 2026-12-04; L'Ampérage's upcoming imports the sync still owns gain a price and their Shotgun link at the next syncs (13 of 14 priced, 10 with a Shotgun link that day), edited ones keep theirs.
- Austra Rocks' agenda misses some club nights (Joris Delacroix): those stay manual.
- « Relire la billetterie » on a concert whose link is Shotgun reads nothing and says so: the venue page is not the ticket link any more.
- No on-sale date for Shotgun events.

## Rejected

- OpenAgenda: neither venue publishes there.
- Infoconcert, Songkick, Bandsintown: no API open to a hobby project, or terms against it.
- Web Share Target: Android only, and it brings a title, not the fields.
- Pasted page text, `.ics`: many gestures on a phone for an unmeasured gain, and a parser without fixtures.
- Shotgun organiser API: needs each venue's token; proposed as a later contact, not made.
- Forwarded e-mail: after purchase, too late for « on y va ? », and a mail stack to run.
