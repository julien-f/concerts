# Other kinds of outings: neutral wording and genres that make their own filter

Branch: `event-kinds`

## Problem

The group wants to share bals folk, plays, film screenings, a hike, not only concerts ([docs/later.md, « Other kinds of events »](../docs/later.md#other-kinds-of-events)). Today a hike can be saved (genre is free text, `internal/validate/validate.go`), but:
- every screen says « concert » (≈60 template occurrences, ≈100 Go strings: banners, push, `.ics`, errors) and the form asks « Artiste » and « Salle »;
- its genre falls under « Autres »: the « Genre » filter only offers the families compiled in `internal/web/genre.go`, so a new kind needs a release;
- « Bal folk » lands in « Pop & chanson » (keyword `folk`);
- « Écouter » offers a YouTube search for « Randonnée au Vercors ».

Criterion (asked 2026-12-06): a new kind needs no release and no admin step. Production check (2026-12-06, `scripts/prod-query`): every upcoming concert with a genre, imported or added, matches at least one family; 15 added by members have none.

## Items

1. **Genres that match no family make their own filter** (`genre.go`, `home.go`, `statuses.go`, `concerts.go`). A genre token (split on « , » as today) belongs to the families its words match; a concert none of whose tokens matches any family no longer goes to « Autres » when it has a genre: each of its tokens is a family of its own, key = the token's `genreWords` joined with « - » (« Randonnée » → `randonnee`, « Bal folk » → `bal-folk`), label = the token as first met in the view (trimmed). « Autres » keeps concerts without a genre. The « Genre » picker lists the compiled families present, then these, sorted by label (French collation not needed: `strings.ToLower` + unaccent), then « Autres ». A `?genre=` key that is neither compiled nor present in the view is ignored as today. The selected key round-trips through the answer forms (`statuses.go:454` takes any well-formed key: `[a-z0-9-]{1,60}`, not only `familyOf`). Collisions: `scene` gains the keyword « scène » so a token « Scène » is the family; a token « Autres » gives key `autres`, i.e. « Autres ». Stub colour: these families have none (as « Autres », `familyClass` returns ""). Mixed genres (« Rock, Randonnée ») stay in their compiled family only: imports mix a family with odd tokens (« Musique », « Arts visuels », « Animation » in production), which must not become chips. Proven by: `genre_test.go` table (« Randonnée », « randonnee », « Bal folk », « Rando, Pique-nique » → two keys, « Rock, Randonnée » → rock only, « Scène », « Autres », « » → autres); `genre_filter_test.go` through `newTestServer`: the chip appears with one concert, limits the list, keeps its key after an answer (htmx and plain POST), disappears once the concert is deleted, an unknown key shows everything.
2. **« Bal folk » is not pop**: `folk` leaves the « Pop & chanson » keywords. Production's two « Folk, … » imports keep a family (rock, jazz). Proven by: the item 1 table case and a case « Folk, Rock » → rock.
3. **Suggestions come from the group too**: the add and edit form's « Genre » field gains a `<datalist>` (as « Où » has its venues, `form.html:37`), and « Genre » on the concert page (`concerts.go:425`) its list: `genreSuggestions` then the item 1 labels of the group's live concerts, deduplicated by key, so a second hike reuses « Randonnée ». Proven by: a form test: after a concert with genre « Randonnée », the add form's datalist offers « Randonnée » once, the concert page's too.
4. **Neutral wording**: every user-facing « concert » becomes « sortie », with agreement (« Ajouter une sortie », « Sortie ajoutée », « ajoutée par », « Mes sorties », « Sortie introuvable », « elle rejoindra notre liste », « N sorties ajoutées », « Rappels avant mes sorties »), in templates, `internal/web/*.go`, `internal/push`, `internal/validate` messages, `.ics` text, the share text, page titles and `/catalogue`. Form and facts labels: « Artiste » → « Quoi » (placeholder « Artiste, pièce, film, rando… »), « Salle » → « Où »; errors « Indique ce que c'est (… caractères au plus). », « Indique où c'est (…). ». Unchanged: identifiers, routes, table and column names, the `.ics` file name and UID, the app's name and manifest (a product name; renaming it is proposed separately), genre keywords (« Ciné concert »), the operator's CLI output, logs. Proven by: the existing tests updated to the new strings (none removed or weakened); a new `TestNoConcertWording` reading every template's text outside `{{…}}` and tags plus the string literals of the user-facing Go files listed above (via `go/parser`), failing on the word « concert(s) » outside an allow list (genre keywords); `make verify-ui` (axe, vnu) green.
5. **« Écouter » only for music**: without the artist's own link, the YouTube search pill is left out when the genre is non-empty and every family it gives is an item 1 family (or « Autres » from a genre such as « Autres »). Without a genre, or in a compiled family (« Théâtre & spectacles » included: ciné-concerts, cabaret), it stays. Proven by: `listen_test.go` cases: « Randonnée » no pill, « Randonnée » with a link pill, « » pill, « Théâtre » pill.
6. **Demo and docs**: the demo gains a hike (« Randonnée ») and a « Bal folk » in « Notre liste », so `verify-ui` and `/catalogue` show a chip and a stub without colour; `docs/design.md`: slice 38, the screens' and journeys' wording (« concert » → « sortie » where it names the UI), the Genre filter paragraph; `docs/later.md` « Other kinds of events »: done parts removed, left: a private outing's address on the public card and `.ics`, a per-group table of kinds (rejected unless chips get noisy), typo duplicates (« Randonée »). Proven by: `make verify-ui`, `make shots-diff` looked at, docs read in the conformance review.

## Dropped

- A `kind` column or a per-group table of kinds managed by members: a migration and a screen for a need not yet seen; free-text genres already carry the kind.
- New compiled families (« Bal & trad », « Cinéma »): each would need a release, which is the problem; item 1 makes them unnecessary.
- Chips from every unmatched token, mixed genres included: 3 noise chips from imports in production today.
- Renaming tables and identifiers: no user sees them; a huge diff.

## Open questions

- None blocking. Taste, defaulted and easy to change: « sortie », « Quoi », « Où ».
