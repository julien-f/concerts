# Genre filter on « À l'affiche »

Branch: `genre-filter` (merged with `--no-ff`).

## Problem

- « À l'affiche » lists 174 upcoming concerts in production (2026-12-05), 161 of them imports; « Notre liste » ~20. The venue and « Nouveau » filters exist; nothing lets a member keep only the music they like ([later.md](../docs/later.md#filters-on-the-lists)).
- Genre is free text, from each venue's own vocabulary (~85 distinct comma-separated tokens in prod: « Pop », « Soirées Electro », « Tekno », « Chanson française »…); 44 upcoming imports have none (MC2 23, Lilyade 16).
- Criteria: finds the concerts a member likes in a few taps; no card becomes unreachable through the filter; no migration, raw genre text untouched; consistent with the « Annoncé par » and « Nouveau » sub-filters (query string, no JS needed).
- Chosen (the user, 2026-12-05): **families of genres**, computed at display from the free text by keywords, as a third sub-filter of « À l'affiche ».

## Items

1. `internal/web/genre.go`: an ordered table of families, key → label → keywords: `rock` « Rock & métal », `pop` « Pop & chanson », `electro` « Électro », `rap` « Rap & RnB », `jazz` « Jazz & monde » (soul, funk, blues, reggae, musiques du monde…), `scene` « Théâtre & spectacles », then `autres` « Autres » [U4]. One function `genreWords` lowers, strips French accents and splits on every non-letter, non-digit character, applied to both genres and keywords, so « R&B », « Rap/Hip-hop », « Rock'n'roll » match [F3]; `genreFamilies(genre string) []string` matches per comma-separated token, keywords as whole words or word sequences, plurals listed (« Afrobeats », « Dubstep », « Electropop », « Dance » → electro, « Danse » → théâtre) [F3]; a concert may get several families; no genre, or no keyword matched, gives exactly `autres`. Proven by: table test over every token seen in prod, plus « Post-punk, Rap » → rock+rap, `/`, `'`, `&` and plural rows, « Chant, Opéra » → autres (no prefix match), empty and blank → autres, case and accents.

2. `home.go`: under `affiche=1`, `?genre=<key>` keeps the cards whose families contain it; an unknown key is ignored, like an unfollowed `salle`. The loop (home.go:121-131), after the venue check [F2]: `fams := genreFamilies(c.Genre)`; if `!p.Nouveau || isNew(c)`, mark `fams` present (for the chips); if `p.Genre != ""` and `fams` lacks it, `continue`; then the existing NewCount/Nouveau step (so `NewCount` counts within venue and genre). `fams` kept by concert id for the cards, not computed twice [F10]. `homePage.Genre` (key) and `homePage.Genres []genreLink{Key, Label}`: the present families in table order, plus the selected one even at zero (so one can leave it, as « Nouveau »). Proven by: table test in `affiche_test.go` with `newTestServer` and a fixture of its own with genres, `afficheGroup` untouched [F9]: genre alone; genre + salle; genre + nouveau (and `NewCount` under a genre); under `nouveau=1` a family whose cards are all old is hidden [F2]; unknown key ignored; a valid key with zero cards plus `salle` shows the row with the selected chip [U7]; a card with an empty genre under `autres`; a card with two families under both; the union of all families' cards equals the unfiltered view.

3. `group.html`: the sub-filter row shows when `.Genres` or `.Genre` too (group.html:32), so a group following no venue still gets it [F1]. Order: « N nouveaux » chip, then the Genre nav, then « Annoncé par » (genre is the more useful filter, and comes before seven venues on a phone) [U5]. The Genre nav: `nav.filters.venues`, visible label « Genre » (`id="genres-label"`, `aria-labelledby`), shown when `Genres` has two or more entries or one is selected [U7]. Each link keeps `salle` and `nouveau`; the selected one is `aria-current="true"` and links to the view without `genre`, with « , retirer ce filtre » visually hidden and `×`; venue and « Nouveau » links keep `genre`. CSS: `.filters a[aria-current="true"]` joins the selected rule (style.css:155) [U1]. The « Nouveau » chip gets the `aria-current="true"` design.md already says it has (group.html:33 lacks it) [F7]. Empty messages: « Rien à l'affiche dans « <Famille> ». », « Rien à l'affiche pour <Source> dans « <Famille> ». », and under `nouveau=1` « Rien de nouveau cette semaine dans « <Famille> ». » [U2, U3, F6]. Proven by: HTTP test on hrefs (keeping `salle`, `nouveau`, `genre`), `aria-current`, the row's condition (no venue followed; a single family hides it), and the empty messages reached as users do (genre=electro then a venue with no electro card; jazz + nouveau) [F6]; `make verify-ui` with a new screen reached by clicking a genre chip (`submit(p, …)`, as `affiche-venue`), checking `#genres-label`'s nav has an `[aria-current]`, at 390 px without horizontal scroll [F8, U5].

4. No-JS answers keep the genre, as the venue: `statusBlock.Genre` beside `Salle` (statuses.go:76), set in the no-JS and the htmx branches (statuses.go:355) [F4]; a hidden `genre` input next to `salle` (partials.html:45); `afficheURL(gr, salle, genre, id)` (statuses.go:364). `nouveau` stays dropped by a no-JS answer, as today (design.md); restore and delete redirects drop `genre`, like `salle` [U7]. Proven by: extending `TestAfficheAnswerNoJS` with `genre` alone, with `salle`, empty, and an unknown key (passed through, ignored by the page, as an unfollowed `salle`) [F5]; the htmx fragment carries the hidden `genre` [F4].

5. Docs: `docs/design.md`'s « À l'affiche » section (the genre row, its order and toggling, `aria-current="true"` on the selected genre and « Nouveau », empty messages, « Autres » = genre unknown or matching no family [U9], the routes table line `?affiche=1` with `&genre=<key>`), the slice's out-of-scope line no longer listing « a genre filter »; `docs/later.md` « Filters on the lists » (genre done; who-goes left; the venue chip toggling off like the genre one [U6]) and its genre-mapping line (mapping at display now; reading MC2's and Lilyade's genres is the follow-up). Proven by: read in the branch's diff; `make check` green.

## Dropped

- « Sans genre » as its own chip: « Autres » also takes genres matching no family, so every card stays reachable through some chip.
- Mapping genres at import into a column: a migration, loses the venue's wording, and each keyword change needs a re-sync; display-time costs nothing at 174 cards.
- A `<select>` instead of chips: breaks consistency with « Annoncé par », needs a submit button or JS.
- Counts on the chips: clutter on a phone; empty families are hidden instead.
- The genre filter on « Notre liste »: ~20 cards, nothing to filter; the venue filter isn't there either.
- Reading genres from MC2 and Lilyade: a parser change of its own, recorded in later.md.
- Carrying `nouveau` through a no-JS answer [F5]: an existing, documented choice, out of this change.
- Naming the nav « Filtrer par genre » [U8]: its name is its visible label, like « Annoncé par ».
- Making the selected venue toggle off now [U6]: a change to an existing filter; recorded in later.md.

## Open questions

- None left for the user; family labels and keywords are cheap to change after use.
