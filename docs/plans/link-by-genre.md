# A link for every outing, worded by its genre: plan

Branch: `link-by-genre` (slice 51), merged with `--no-ff`; this file is deleted just before the merge, its decisions going to the merge commit's body. What lasts goes into `docs/design.md` and `docs/later.md`. Decided with the owner on 2026-12-16 (brainstorm, decisions mode). Reviewed 2026-12-16 (ids W web code, S links and privacy, U members and UI); round 1 left one item contested (a member's kind's label), settled by the owner.

## Problem

- Every outing shows « Écouter », which searches its title on YouTube when no link was saved (`internal/web/listen.go:18-32`): a play or a film gets a music button whose search is often off.
- The owner wants a link on every outing (listening, trailer, excerpt), worded by what the outing is; the group will add films, plays and shows beyond concerts in the coming months (other kinds of outings: later).
- Films have no family: « Cinéma » falls in « Autres » (`internal/web/genre.go:40-57`).
- Production, 2026-12-16: 37 of 250 live outings have no genre (9 of 22 hand-added), so a rule keyed on a musical genre would strip concerts; no hand-added outing has a member's kind (all 13 genres are musical).

Criteria: no concert loses or changes its button; a film or a play gets a relevant label and search; no migration, decided at display from the genre already stored; small.

## Decisions

- **Label by family** (`genreFamilies(c.Genre, c.Source == "")`):
  - Any musical family (rock, pop, électro, rap, jazz, classique), or « Autres » alone (no genre or an unknown one): « Écouter », search of each artist, as today.
  - Else « Cinéma » among them: « Bande-annonce », search « <title> bande-annonce ».
  - Else « Théâtre & spectacles »: « Voir un extrait », search « <title> extrait ».
  - A member's kind alone (« Randonnée », « Bal folk »): « Écouter » and artist search, as today, until other kinds of outings come back (owner, 2026-12-16, after W1: a « Bal folk » is a concert; « Voir un extrait » and U2's link-only pill dropped).
  - A music family wins over the others (« Jazz, Théâtre » is « Écouter »): a concert is never downgraded; cinema wins over a show.
  - A member's own link is always used, under the family's label. The line-up split (`validate.Lineup`, `internal/validate/listen.go:35`) applies to every kind: « Roméo + Juliette » gives two pills, accepted (rare; recorded in `docs/later.md`) (U5).
- **« Cinéma » family**: keywords cinéma, ciné, film(s), projection, documentaire, avant-première, court(-)métrage, ciné-club. A family gets an `exclude` list of word sequences (`matches`, `genre.go:247-255`, finds « cine » inside « cine concert »): cinema excludes « cine concert » (stays scene) and « musique de film », which joins classique's keywords (a film-score concert keeps « Écouter ») (W2, W7). After « Théâtre & spectacles » in the table; « Cinéma » joins the form's genre suggestions.
- **Its colour** (U1): the kind tones count when choosing the hue (k2 olive 115, k0 teal 195, k1 petrol 235: `style.css:18,55`), so not the 73–161 or 161–256 gaps; h≈138: light `#3d682d` (L 0.47, C 0.10), dark `#325525` (L 0.41, C 0.085), white text 6.5:1 and 8.5:1; adjusted to the families' L and C (±0.03) if they differ.
- **Member links** (S1, W3): Vimeo (`player.vimeo.com` included) and Dailymotion (`dai.ly` too, its share link) are accepted for a member's link only: `prefill`'s harvest (`addLink`, `internal/prefill/parse.go:118,149`, used by `AssignListen` `internal/validate/listen.go:126-132` and the sync `internal/agenda/sync.go:274`) keeps the music sites only, so no venue reel replaces a concert's link. `validate.ListenError` (`internal/validate/listen.go:15`) names the new sites (S2, W4). The venue sync never collects a trailer (S open question: no, for now).
- **Form** (U4, W6): the legend reads « Liens d'écoute ou vidéo (facultatif) »; the site list moves to the hint (`form.html:23`): « Spotify, YouTube, SoundCloud, Bandcamp, Deezer, Apple Music, Vimeo, Dailymotion. Sans lien : une recherche YouTube. ». The history label (`internal/web/history.go:86`) follows the legend; the prefill summary (`internal/web/concerts.go:663`) keeps « Liens d'écoute », since the harvest finds only those.
- Unchanged: the « Genre » filter's name (fits films and plays), the prefill block, one card per date of a run, the SSRF rules (these links are never fetched, S6).

## Items

1. « Cinéma » family in `internal/web/genre.go`, with its keywords, the `exclude` list, « musique de film » in classique, its place after `scene`, and « Cinéma » in `genreSuggestions`.
   Proven by: a table test in `internal/web/genre_test.go`: « Cinéma », « Ciné », « Film », « Documentaire », « Avant-première », « Projection », « Court-métrage » → cinema; « Ciné-concert » → scene only; « Musique de film » → classique only; « Rock » and « Théâtre » unchanged; a member's « Cinéma » makes no dynamic kind.
2. Its colour, `--fam-cinema-bg` in both schemes and `.fam-cinema` in `internal/web/static/style.css` (Decisions).
   Proven by: `make verify-ui` (it reads every `--fam-*-bg` and checks its contrast), `TestStyleLiterals`, and in the commit body the OKLCH values beside the families' and the hue distance to the nearest family and nearest kind tone in both schemes (≥ 20°).
3. A film in the demo's hand-added block (`cmd/concerts/demo.go:143`), genre « Cinéma », no link; `scripts/verify-ui.mjs` opens its page and checks the pill reads « Bande-annonce » and the date column has the cinema fill (W8, U6).
   Proven by: `make verify-ui` passing with that check, seen failing before item 4; the cinema card in `shots/diff/`.
4. `listenLinks` picks label and search by family (Decisions); the pill in `internal/web/templates/partials.html:27` shows the label (visible for one title; hidden before each name for several); comments at `partials.html:20` and `concert.html:15` updated.
   Proven by: `TestListenLinks` (`internal/web/listen_test.go:19`) as a table: no genre, « Rock », import « Musique » → « Écouter » and artist search; « Cinéma » → « Bande-annonce » and « <title> bande-annonce »; « Théâtre », one title → « Voir un extrait »; « Jazz, Théâtre » → « Écouter »; « Cinéma, Théâtre » → « Bande-annonce »; a saved Vimeo link on a film kept, labelled « Bande-annonce »; « Roméo + Juliette » on a film → two pills; a title with accents and « & » escaped in the query; member « Randonnée » and « Bal folk » → « Écouter ». Plus an HTTP test (`newTestServer`) on the member page and the public `/c/` page: a film shows « Bande-annonce » as text; a two-title play has « Voir un extrait » hidden before each name (U3).
5. Vimeo and Dailymotion accepted for members' links, not harvested (Decisions); `ListenError` updated.
   Proven by: `TestListenURL` (`internal/validate/listen_test.go:40`) rows: `https://vimeo.com/1`, `https://player.vimeo.com/video/1`, `https://www.dailymotion.com/video/x8abc`, `https://dai.ly/x8abc` accepted; `http://vimeo.com/1` saved as https; `https://notvimeo.com/1`, `https://evilvimeo.com/1`, `https://vimeo.com.evil.example/1`, `https://user@vimeo.com/1` refused; a 422 asserting the error names Vimeo; a `prefill` parse test where a page with a `player.vimeo.com/video/1` iframe then a YouTube iframe yields the YouTube one only (S1, S3, W5).
6. The form's legend and hint (Decisions, `internal/web/templates/form.html:14,23`) and the history label (`internal/web/history.go:86`).
   Proven by: assertions on the legend and the hint in `TestListenFieldsSwap` (`internal/web/listen_test.go:71`) and the history label (`listen_test.go:65`).
7. Docs: `docs/design.md` journey 4 (:60) and the validation line (:514) with the new sites; « Leaks through features » (:32): YouTube gets each title (or artist) of the line-up, followed by « bande-annonce » or « extrait » for a film or a show; a member's Vimeo or Dailymotion link opens only on a tap (S4); the sync collects music sites only (:601); the form sketch (:347), the pill lines (:268, :273, :438), the genre families (:168), the colour list (:430), slice 51. `docs/later.md`'s « Other kinds of events »: outdoor, bar and at-home outings deferred by the owner on 2026-12-16, with the at-home address privacy issue, and the split of a film title on « + » or « / ».
   Proven by: `grep -n "Apple Music\|Liens d'écoute\|Écouter" docs/design.md internal/validate/*.go` shows no stale list or wording; the later entry read back.

## Dropped

- A « Type » field chosen in the form: cleanest, but a migration, one more field to fill, and imports' type to guess.
- The search only for a musical genre: the 37 outings without genre, mostly concerts, would lose the button.
- One neutral label « Écouter ou voir »: films' searches stay off, and concerts read less clearly.
- Labels by genre but no search outside music: most films and plays would get no button.
- Outdoor, bar and at-home outings now: not in the group's next months (owner, 2026-12-16).
- Vimeo and Dailymotion harvested from venue pages (S1, W3): a venue's reel would replace a concert's link at the next sync.
- For a member's kind: « Voir un extrait » (a « Bal folk » concert would lose « Écouter », W1) and a pill only once a link is saved (U2: same loss); the owner kept « Écouter ».
- A bare « ciné » keyword without exclusion (W2): « Ciné-concert » would turn cinema.

## Open questions

- None.
