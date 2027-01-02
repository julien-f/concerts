# Plan: a pass over the sources

Branch `sources-pass`. Measured 2027-01-02, awaiting the owner's decisions; no code yet.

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

## Recommended, in order

1. Fix what is wrong: La Face B's titles and hall, « / Complet », L'Ampérage's 12-hour times, Austra Rocks' times and prices.
2. Cancelled, postponed or vanished: for an event gone from a listing read whole, read its page once; mark it on the card, never delete a row a member answered.
3. Fill from what is already downloaded (MC2, L'ilyade with its pages read once, L'Ampérage, Austra Rocks).
4. Alert when a listing loses most of its events at once.
5. RPO: followed, with its show pages read, or removed (owner).

## Rejected

- Syncing more than once a day: new events come 2 days ahead at the least, 20 to 122 on average.
- Reading event pages again periodically: nothing but 3 descriptions changed.
- Merging or dropping followed sources: each has events of its own, one to four requests a day.
