# Genre filter on « À l'affiche »

Branch: `genre-filter` (merged with `--no-ff`).

## Problem

- « À l'affiche » lists 174 upcoming concerts in production (2026-12-05), 161 of them imports; « Notre liste » ~20. The venue and « Nouveau » filters exist; nothing lets a member keep only the music they like ([later.md](../docs/later.md#filters-on-the-lists)).
- Genre is free text, from each venue's own vocabulary (~85 distinct comma-separated tokens in prod: « Pop », « Soirées Electro », « Tekno », « Chanson française »…); 44 upcoming imports have none (MC2 23, Lilyade 16).
- Criteria: finds the concerts a member likes in a few taps; no card becomes unreachable through the filter; no migration, raw genre text untouched; consistent with the « Annoncé par » and « Nouveau » sub-filters (query string, no JS needed).
- Chosen (the user, 2026-12-05): **families of genres**, computed at display from the free text by keywords, as a third sub-filter of « À l'affiche ».

## Items

1. `internal/web/genre.go`: an ordered table of families, key → label → keywords: `rock` « Rock & métal » (rock, punk, metal, hardcore, alternative, psychedelique, grunge), `pop` « Pop & chanson » (pop, chanson, folk, variete), `electro` « Électro » (electro, electronique(s), techno, tekno, house, trance, psytrance, psytechno, club, dj, drum, bass, breakbeat, downtempo, ambiant, ambient, hitech, darkpsy, full on, eurodance), `rap` « Rap & R'n'B » (rap, hip hop, trap, r&b, rnb), `jazz` « Jazz, soul & monde » (jazz, soul, funk, blues, reggae, dub, dancehall, shatta, du monde, latin, cumbia, afro, afrobeat, maghreb, rai, reggaeton, fanfare), `scene` « Scène » (theatre, danse, humour, cabaret, cine concert, recit, conte, spectacle, seule en scene, seul en scene), then `autres` « Autres ». `genreFamilies(genre string) []string` normalizes (lower case, accents stripped, `-` → space), splits on commas and matches keywords as whole words or word sequences; a concert may get several families; no genre, or no keyword matched, gives exactly `autres`. Proven by: table test over every token seen in prod (list in the commit body), plus « Post-punk, Rap » → rock+rap, « Musique electroacoustique » → autres (no prefix match), empty → autres, case and accents.

2. `home.go`: under `affiche=1`, `?genre=<key>` keeps the cards whose families contain it; an unknown key is ignored, like an unfollowed `salle`. The order of filters: venue, then genre, then « Nouveau » (so `NewCount` counts within venue and genre). `homePage.Genre` (key) and `homePage.Genres []genreLink{Key, Label}`: the families having at least one card in the view filtered by venue and « Nouveau » but not by genre, in table order, plus the selected one even at zero (so one can leave it, as « Nouveau »). Proven by: table test in `affiche_test.go` with `newTestServer`: genre alone; genre + salle; genre + nouveau (and `NewCount` under a genre); unknown key ignored; a family with no card hidden, the selected one shown at zero; a card with two families under both; the union of all families' cards equals the unfiltered view.

3. `group.html`: after « Annoncé par », a `nav.filters.venues` labelled « Genre » (own `id` for `aria-labelledby`), shown when `Genres` has two or more entries or one is selected. Each link keeps `salle` and `nouveau`; the selected one is `aria-current="true"` and links to the view without `genre`, with « , retirer ce filtre » visually hidden and `×` (as the « Nouveau » chip). Venue and « Nouveau » links keep `genre`. Empty view under a genre: « Rien à l'affiche en <Famille>. », « Rien à l'affiche pour <Source> en <Famille>. » with a venue; « Rien de nouveau cette semaine. » still wins under `nouveau=1`. No new CSS unless the row needs it. Proven by: HTTP test on hrefs, `aria-current` and the empty messages; `make verify-ui` with a new screen `?affiche=1&genre=electro` (axe, vnu, page weight).

4. No-JS answers keep the genre: `statusBlock.Genre` beside `Salle` (statuses.go:76), a hidden `genre` input next to `salle` (partials.html:45), `afficheURL(gr, salle, genre, id)` (statuses.go:364), ignored there unless a known key. Proven by: extending `TestAfficheAnswerNoJS` with a `genre`, the 303 `Location` carrying it.

5. Docs: `docs/design.md`'s « À l'affiche » section (the genre row, its order and toggling, empty messages, the routes table line `?affiche=1` with `&genre=<key>`), the slice's out-of-scope line no longer listing « a genre filter »; `docs/later.md` « Filters on the lists » (genre done; venue and who-goes left) and its genre-mapping line (mapping at display now; reading MC2's and Lilyade's genres is the follow-up). Proven by: read in the branch's diff; `make check` green.

## Dropped

- « Sans genre » as its own chip: « Autres » also takes genres matching no family, so every card stays reachable through some chip.
- Mapping genres at import into a column: a migration, loses the venue's wording, and each keyword change needs a re-sync; display-time costs nothing at 174 cards.
- A `<select>` instead of chips: breaks consistency with « Annoncé par », needs a submit button or JS.
- Counts on the chips: clutter on a phone; empty families are hidden instead.
- The genre filter on « Notre liste »: ~20 cards, nothing to filter; the venue filter isn't there either.
- Reading genres from MC2 and Lilyade: a parser change of its own, recorded in later.md.

## Open questions

- None left for the user; family labels and keywords are cheap to change after use.
