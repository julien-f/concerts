# Imported events carry better data: venue addresses, cleaner descriptions, a data check after each sync

Branch: `venue-data` (worktree `.claude/worktrees/venue-data`, from `main` 64ab0c1).

## Problem

A production review on 2026-12-07 (`scripts/prod-query`, 169 live upcoming rows) found:

- **Addresses.** 140 of 157 upcoming imports have none: belle-electrique 69 of 70, mc2 37/37, la-source 18/18, amperage 14/14, austra-rocks 2/2. L'ilyade's 13 rows at its own hall read only « Seyssinet-Pariset ». The compiled venue list holds no address (`internal/agenda/venues.go:10-23`); `fill` (`sync.go:302-315`) ignores an event page's address for the venue's own events on purpose.
- **Genres.** 12 of 52 MC2 and L'ilyade imports have none (mc2 7, lilyade 5): « Autres ».
- **Glued descriptions.** La Belle Électrique's billetterie JSON-LD glues a heading to its paragraph: « Independent Music LiveUne soirée » (row 7, added by hand through prefill), « Aloïse SauvageAloïse Sauvage est » (row 86, imported). Row 78 still holds « LémanLéman », « BoukiBouki », saved before the existing rule.
- **No check after the sync**: anomalies are found only by a manual review.

A probe on 2026-12-07 found the billetterie page's `<meta name="description">` (and `og:description`) carries the same text spaced where the JSON-LD glued it, cut at about 300 characters (« …Independent Music Live Une soirée… », « Aloïse Sauvage Aloïse Sauvage est… »; « OurHome », a real album name, stays glued). So the description can be fixed from the page's own data, without guessing, over the part where headings sit.

Constraints: injected clock; fixtures in `testdata`; table tests; never edit a committed migration (a data migration is tried on `prod.db`); logs carry no URL and no concert text; `make fmt`, `make test`, `make lint`; each commit passes alone.

Parallel branch `ratings-notifications` takes slice 39 and adds one migration: this branch takes **slice 40**. Migration numbers must have no gap (`store.go:96-99` requires version `i+1`): whichever branch merges first takes 0028, the other renumbers to the next free number and reruns the prod-copy check. The plan says 0028, assuming this branch merges first.

## Items

Commits: the plan file, then 1, 2, 3, 6, 4, 5 (6 builds on 3).

1. **Line breaks in a description, taken from the page's meta description (prefill; the form and the sync both use it)**

- New `breaksFrom(desc, summary string) string` in `internal/prefill/parse.go`, next to `unglue` (`:265-305`), walking both rune by rune:
  - whitespace runs on both sides (`unicode.IsSpace`, U+00A0 included) are skipped together;
  - equal runes advance both;
  - when `summary` has whitespace and `desc` doesn't, insert one `\n`, only if the previous runes matched, `desc`'s previous rune is a letter, digit or one of `.!?»)`, `desc`'s current rune is uppercase or a digit, and the rune after `summary`'s whitespace equals it [P2: a NBSP the JSON-LD dropped before « : ! » » must never become a line break];
  - any other difference (including `desc` having whitespace where `summary` has none), or the end of either, copies the rest of `desc` unchanged. The output keeps `desc`'s whitespace, never the summary's [P5].
- Wiring: `fromEvent` (`parse.go:241`) gains `summaries ...string` and applies `breaksFrom` with each in turn, then `unglue`: `res.Description = unglue(breaksFrom(breaksFrom(prose(str(ev["description"])), d), og))`; `Parse` (`:166`) passes `clean(p.meta["description"])` and `clean(p.meta["og:description"])` (keys lowercased in `scan`, `:121-133`; `clean`, `:544`, so leading whitespace, soft hyphens and ZWSP match `desc`'s treatment) [P1, P7: a generic tagline in one must not lose the fix the other gives; `breaksFrom` is a no-op on a mismatch]. `unglue` still handles text past the summary's cut.
- Fixture: anonymised like the other prefill fixtures (« Nova Test », `billetterie.example`) [P4]: add a meta description and `og:description` to the existing `internal/prefill/testdata/belle-electrique.html`, its JSON-LD description glued as the Chinese Man Records page is (`https://billetterie.la-belle-electrique.com/agenda/858-Chinese-Man-Records-Independent-Music-Live?session=858`, looked at, not saved), longer than the meta's cut.
- Behaviour change: a sentence-end glue covered by the summary (« de show.Avec ») becomes a line break where `unglue` gave a space (a block boundary in the source); check it on the page's body when saving the fixture.
- Proven by: new `TestBreaksFrom` table with prod strings (« Independent Music LiveUne soirée » → « …Live\nUne soirée »; « Aloïse SauvageAloïse Sauvage est » → « Aloïse Sauvage\nAloïse Sauvage est »); unchanged: « OurHome » (glued in the summary too), a diverging summary (« foo-bar » vs « foo bar »), a summary cut mid-word, an empty summary, U+00A0 in the summary against a space, a summary starting with " \n" (cleaned, still applies), a summary with U+00AD, « Live:Une » vs « Live : Une » (no break), « show.Avec » vs « show. Avec » (break), `desc` shorter than the summary, `desc` with whitespace where the summary has none (stops), a site-wide tagline (differs at rune 0, unchanged), an empty `desc`, a generic `description` with the real `og:description` (fixed) [P1, P2, P5, P7]. `TestParseFixtures` (`parse_test.go:33`) for `belle-electrique.html` updated. `TestUnglue` (`:164`) unchanged.

2. **Re-read the Belle Électrique event pages whose stored description is glued (migration `0028_event_details_reread_glued.sql`)**

- `UPDATE event_details SET read_at = NULL WHERE source = 'belle-electrique' AND description GLOB '*[a-z][A-Z]*';` (ASCII-only GLOB: the 3 prod rows are ASCII at the glue), its comment saying why: stored before item 1 and before the repeated-heading rule; `jeanjass` (an artist name) is re-read too, harmless.
- Prod count (2026-12-07): 3 rows (`leman`, `aloise-sauvage`, `jeanjass`), 6 budget units, about 60 s of Belle's crawl delay. On re-read the new description wins (`sync.go:241`) and `ApplyImports` rewrites owned rows' description.
- Proven by: a migration test in `members_test.go` beside 0027's (`:90-102`): a glued Belle row gets `read_at` NULL, an unglued Belle row and a glued row of another source keep theirs [P8]. On real data: `scripts/prod-copy`, then `sqlite3 -init /dev/null -batch -noheader -list prod.db "select source, source_id from event_details where read_at is null"` before and after `CONCERTS_DB=prod.db bin/concerts list-groups`: the difference is exactly `leman`, `aloise-sauvage`, `jeanjass` (rows already unread, from cut-short hops or `event_pages_left`, are in both) [D1].

3. **Each hall's address in the compiled venue list**

- `Venue` (`venues.go:10-23`) gains `Address string`, commented: the hall's street address as the form stores it (« street, postcode Town »), copied into the rows the import owns on every run; "" for a promoter. Each venue gets `// Address: <page>, checked 2026-12-xx.`, like the robots.txt notes. The `Venues` comment (`:35-36`) gains « An address reaches the rows the import owns on the next sync. »; the key contract line stays.
- Verify each on the venue's own site (legal notice, contact or practical info) and write the date. Candidates seen 2026-12-07:

  | Key | Candidate | Seen on |
  |---|---|---|
  | `mc2` | « 4 rue Paul Claudel, 38100 Grenoble » | its venue API's « sur le parvis de la MC2 » entry; the footer's « CS 92448, 38034 Grenoble Cedex 2 » is postal, not for a map |
  | `belle-electrique` | « 12 esplanade Andry Farcy, 38000 Grenoble » | billetterie JSON-LD « 12, esplanade Andry Farcy, 38000 GRENOBLE » |
  | `lilyade` | « 32 rue de la Fauconnière, 38170 Seyssinet-Pariset » | event page footer |
  | `amperage` | « 163 cours Berriat, 38000 Grenoble » | `/infos-pratiques/` |
  | `la-source` | « 38 avenue Lénine, 38600 Fontaine » | `/contact/` |
  | `austra-rocks` | « Pôle de loisirs Neyrpic – Belledonne, 38400 Saint-Martin-d'Hères » | its Grenoble page, no street number: look in its legal notice |

  `retour-de-scene` and `rpo` are promoters: none.
- Rule in `Venue.event` (`parse.go:188-210`): the address is `v.Address` when `v.Address != ""`, `!l.elsewhere`, and `l.venue == ""` or `validate.KnownVenue(l.venue, []string{v.Name}) == v.Name` (the form's comparison: case, accents, spaces, punctuation); otherwise the listing's. So L'ilyade's bare town becomes the full address at its own hall; its other halls (« Centre de Loisirs Jean-Moulin », « Église Saint-Martin ») keep their town; the invalid-hall branch (`:205-207`) keeps "". `fill`'s comment (`sync.go:302-304`) points at `Venue.Address`, logic unchanged.
- MC2 halls outside the house: the REST API lists outside halls too (« L'Odyssée, Eybens », « L'Hexagone, Meylan », museums, « Tournée en Isère » with `"venue": []`). `mc2` (`parsers.go:29-81`) reads `venue` as `json.RawMessage`, decoding the object only when it starts with `{` (`[]` can't decode into a struct). A venue key absent, `[]`, or an object that fails to decode sets a new `listed.elsewhere bool` (« off the venue's premises, or nowhere: no compiled address ») and never fails the page: one odd event must not drop MC2's listing [P3]. A slug in `mc2Halls` is the house. `mc2Halls` is finalised from `/wp-json/tribe/events/v1/venues` before coding (`auditorium`, `salle-georges-lavaudant`, `salle-rene-rizzardo`, `petit-theatre`, the studios: each slug checked, the date noted), since a missing house slug silently strips the address [P3]. Another slug is an outside hall: see item 6.
- Existing rows: no backfill. `ApplyImports` rewrites `address` of every owned row each run (`imports.go:140-142`, `setOthers`/`othersDiffer`, `concerts.go:60-66`): the first run logs `updated` ≈ 150 once; rows a member edited or deleted are left alone; the calendar feed's LOCATION follows (`ics.go:83`).
- Proven by: `TestVenues` (`parsers_test.go:395`): a hall has an `Address` accepted by `validate.Text(a, validate.MaxTextRunes)`, a promoter "". `TestParsers` (`:83`): expected rows gain the addresses (mc2, belle, lilyade at its hall, amperage, la-source, austra-rocks; promoters unchanged); `mc2.json` gets events edited to `"venue": []`, with the key absent, and with a venue object of a wrong field type (said in the test comment, as with Eloïz's date): all three kept, « MC2 » without address [P3]. `TestEvent` (`:293`): a venue with an `Address`, cases own event, listing naming itself in another case with a town, another hall, `elsewhere`, invalid hall, promoter. New `TestSyncVenueAddress` (`sync_test.go`): a run with `Address: ""` imports a row without; a second run with one fills it (`updated=1`); a third run gives `updated=0` (the stored address equals what `Lenient` makes of it) [P6]; a row a member edited (`UpdateConcert`) keeps its own; a genre-only-edited row gets the address [P6].

4. **Data check after each sync, logged**

- New `internal/agenda/check.go`; `Sync` calls `checkData(ctx, st, today, log)` after `PruneEventDetails`, before `sync done` (`sync.go:79-82`): `st.Groups` (`store.go:211`), `st.Concerts` (`concerts.go:84`) per group, live rows dated `>= today`; skips if `ctx` is done; a read error logs `data check failed` without changing `Sync`'s result. A pure `check(cs []store.Concert) findings` per group holds the logic.
- Kinds:
  - `same_ticket`: two rows with the same date, the same time and the same non-empty `TicketURL` (a matinee and an evening show may share a link) [D4].
  - `venue_spellings`: two `Venue` strings `validate.KnownVenue` folds together (`validate.go:267-278`), the form's rule: catches « La Belle Electrique » vs « La Belle Électrique », not « Ilyade » vs « L'ilyade ».
  - `tracking`: `validate.StripTracking(u) != u` (`validate.go:185-209`) for `TicketURL` and each link of `validate.ParseListen(c.Listen)` (`listen.go:31`).
  - `glued`: in the description only, a letter run with lowercase, uppercase, lowercase (`IsLower(w[k-1]) && IsUpper(w[k]) && IsLower(w[k+1])`), except right after a « Mc » or « Mac » prefix and a word found, ignoring case, in the row's `Artist` (« JeanJass »). Artist names like « InstruMental », « NoT », « DOPPLeR » are real, so other fields are not checked.
- Log: one `data check` line per run with a count per kind and `<kind>_ids` (concert ids, comma-separated, at most 10 per kind; the count stays the full one). Warn only when a kind that needs no guess (`same_ticket`, `venue_spellings`, `tracking`) or `glued` on an imported row (`source != ''`) is non-zero; otherwise Info, hand-added `glued` rows counted apart (`glued_by_hand`) with their ids, so a known, unfixable row doesn't warn every morning [D2]. Ids are opaque, as group ids are: no artist, venue or URL.
- Measured on prod (2026-12-07, upcoming live rows): same_ticket 0, venue_spellings 0, tracking 0 (Belle's `session` is the only query parameter); glued 4: 86 « SauvageAloïse » and 78 « LémanLéman » (true, fixed by items 1–2 after a run), 7 « LiveUne » (true, hand-added: stays until edited or « Relire la billetterie »), 6 « OurHome » (false, an album). The naive rule flagged 16 words in 221 rows, 9 false; this one leaves 1.
- Acceptable after the first deployed sync: imported `glued` ≤ 1 row (« OurHome », a false positive), every other warning kind 0. A new false-positive class tightens the rule with a test row, never an allowlist of data words.
- Proven by: `TestGlued` table with the prod words (flagged « LiveUne », « LémanLéman », « SauvageAloïse », « OurHome »; not « McCoy », « McAnuff », « NeS », « LeR », « DOPPLeR », « JeanJass » with artist JeanJass). `TestCheck` table per kind, including a pair on different days and a same-day pair at different times, not flagged [D4]. `TestSyncDataCheck`: rows seeded with `CreateConcert` give `data check` at WARN with counts and ids; a hand-added glued row alone gives INFO with `glued_by_hand` [D2]; a clean group, and no group at all, log INFO with zeros; 11 rows of a kind give 10 ids and a count of 11; a cancelled `ctx` skips the check; a read error is tested on `checkData` itself with a closed store (logs `data check failed`, no panic), since `PruneEventDetails` would fail first through `Sync`; « result unchanged » is proven in `TestSync`: a venue that failed still runs the check and `Sync` still returns its venue error [D5, round 2]; logs hold no artist, venue or URL (as `TestSync`'s leak loop).
- Cost: `st.Concerts` per group loads past rows too (up to 800, a few groups): negligible today; a dedicated `date >= ?` query only if it shows in a measure [D6].

6. **MC2 concerts at an outside hall name that hall and its address** 

- For a venue object whose slug is not in `mc2Halls`, `mc2` sets `l.venue` to the object's `venue` and `l.address` to « address, zip city » from its `address`, `zip`, `city` fields (live tribe API, checked when finalising `mc2Halls`), each through `html.UnescapeString` (MC2 escapes `title` and categories, `parsers.go:24`, `:73`), joined from the non-empty parts only (never « , 38000 »), the same case as L'ilyade's other halls, which `Venue.event` already handles; an empty name falls back to `elsewhere`. `hasBill` ignores the venue, so the dedup is unaffected; `venue_spellings` may then see « L'Hexagone » spelled by MC2 and by a member: what it is for.
- Proven by: `mc2.json` gains outside-hall venue objects (comment as above): one full, with `&#8217;` in its name (L'Odyssée); one with an empty `address`; one with a name but no address fields (name kept, address empty); one with an empty name (`elsewhere`). `TestParsers` expects each; `TestEvent`'s « another hall » case covers the rest [P, D round 2].

5. **Docs**

- `docs/design.md`: slice 40 « Venue data » (compiled hall addresses, MC2's house halls, meta-description line breaks, migration 0028, the data check). Slice 12 (`:577-590`): « Logs: … never a URL or a concert » → « … never a URL or a concert's text; the data check names concert ids »; the event-page address sentence (`:583`) says the venue's own events take the compiled address. The same log rule is reworded in `Sync`'s doc comment (`sync.go:34-35`) and `docs/operations.md:134` [D3].
- `docs/operations.md`, Venue agendas (`:130-136`): a bullet on the `data check` line: what each kind means, how to look (`scripts/prod-query "select id, group_id, source, venue, ticket_url from concerts where id in (…)"`), the fix (a parser or prefill fix with a fixture; a hand-added row is the group's to edit), `updated` jumping once after a deploy that changes a compiled address or MC2's outside-hall venues; `venue_spellings` with a hand-added row is the group's edit to fix.
- `docs/later.md`: remove the Belle descriptions, data check and venue address bullets (`:34-36`); the genres bullet (`:37`) becomes « Genres for MC2 and L'ilyade: no source (2026-12-07): MC2's categories, tags and « Genre » field and L'ilyade's classes and event pages say « Musique » only »; « Cities and distance » (`:55-56`): the compiled list now holds each hall's address. Its figure (imports without address) is refreshed with `scripts/later-figures`, which reads production, in a follow-up commit on `main` after the deploy's first sync [D].
- `scripts/later-figures`: drop the MC2 + L'ilyade genre line (`:20-21`); keep the address line.
- ADR 0011 unchanged: the key contract holds; `Address` is data, and correcting it is meant to rewrite owned rows.
- Proven by: read in the implementation review.

## Checks for the whole

- `make fmt`, `make test`, `make lint` on each commit.
- Before merging, on real data: `scripts/prod-copy`, `make build`, the migration check of item 2. No local sync against the venues: a full extra crawl proves nothing the deployed run can't [D7].
- After the owner deploys (not part of this branch): the next nightly sync, or `scripts/admin sync`, then with `scripts/prod-query`: upcoming imports without address are only MC2 events with no venue (`[]`) and edited rows; L'ilyade's own rows carry the full address; MC2's outside halls carry their hall and address (item 6); `leman` and `aloise-sauvage` descriptions are split (once Belle's re-reads are done: `event_pages_left`); the run's `data check` line (`scripts/admin logs`) is within item 4's counts. Results go in the follow-up commit with the refreshed figures.
- No UI change: `verify-ui` not needed (the concert page already shows an address and « Voir sur la carte »).

## Dropped

- **Genres for MC2 and L'ilyade: no source.** MC2's REST API (`testdata/mc2.json`, live 2026-12-07): categories `musique` (rare `jazz`, `musique-du-monde`, `cine-concert`, already read at `parsers.go:54-60`), tags are formats (`concert-du-dimanche`, `en-famille`…), `custom_fields` « Genre » repeats the categories, the event page says « Musique ». L'ilyade: listing classes `genre-musique` only (`testdata/lilyade.html`), event pages « Musique ». « Musique » maps to « Autres » anyway (`internal/web/genre.go:113-117`). Guessing from description words is not a genre source.
- **Promoter halls matched to a compiled hall**: Retour de Scène writes « Ilyade » and « La Belle Electrique » (`parsers_test.go:170-173`); `KnownVenue` would catch Belle only. The one group following a promoter follows every hall, which syncs first and wins the dedup; the one upcoming promoter row (L'Aquarium) has an address. Revisit if a group follows a promoter without its halls.
- **A backfill migration for addresses**: the next sync rewrites owned rows.
- **Heuristics for glue past the summary's cut** (French opening words, multi-word repeated headings): both prod cases sit inside the meta description; the data check reports new ones.
- **Glued words in artist, venue or address**: real names.
- **Past rows in the check**: logged daily for good; the rules apply going forward.
- **A `check-data` subcommand**: the sync's line plus a local run on `prod.db` suffice.

## Open questions

None. Item 6 was settled in round 2: both reviewers agree (`hasBill` ignores the venue, `imports.go:166-180`).
