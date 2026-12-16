# A link for every outing, worded by its genre: plan

Branch: `link-by-genre` (slice 51), merged with `--no-ff`; this file is deleted just before the merge, its decisions going to the merge commit's body. What lasts goes into `docs/design.md` and `docs/later.md`. Decided with the owner on 2026-12-16 (brainstorm, decisions mode).

## Problem

- Every outing shows « Écouter », which searches its title on YouTube when no link was saved (`internal/web/listen.go:18-32`): a play or a film gets a music button whose search is often off.
- The owner wants a link on every outing (listening, trailer, excerpt), worded by what the outing is; the group will add films, plays and shows beyond concerts in the coming months (other kinds of outings: later).
- Films have no family: « Cinéma » falls in « Autres » (`internal/web/genre.go:40-57`).
- Production, 2026-12-16: 37 of 250 live outings have no genre (9 of 22 hand-added), so a rule keyed on a musical genre would strip concerts.

Criteria: no concert loses or changes its button; a film or a play gets a relevant label and search; no migration, decided at display from the genre already stored; small.

## Decisions

- **Label by family** (`genreFamilies(c.Genre, c.Source == "")`):
  - Any musical family (rock, pop, électro, rap, jazz, classique), or « Autres » alone (no genre or an unknown one): « Écouter », search of each artist, as today.
  - Else « Cinéma » among them: « Bande-annonce », search « <title> bande-annonce ».
  - Else (« Théâtre & spectacles », a member's kind): « Voir un extrait », search « <title> extrait ».
  - A music family wins over the others (« Jazz, Théâtre » is « Écouter »): a concert is never downgraded; cinema wins over a show.
  - A member's own link is always used, under the family's label; the line-up split (`validate.Lineup`) applies to every kind.
- **« Cinéma » family**: keywords cinéma, ciné, film(s), projection, documentaire, avant-première, court(-)métrage, ciné-club; « Ciné-concert » stays « Théâtre & spectacles » only. After « Théâtre & spectacles » in the table; « Cinéma » joins the form's genre suggestions.
- **Member links**: Vimeo and Dailymotion join the accepted sites (YouTube already carries most trailers).
- **Form**: « Liens d'écoute » becomes « Liens d'écoute ou vidéo », its hint listing the sites.
- Unchanged: the « Genre » filter's name (fits films and plays), the prefill block, one card per date of a run.

## Items

1. « Cinéma » family in `internal/web/genre.go`, with its keywords, its place after `scene`, and « Cinéma » in `genreSuggestions`; « Ciné-concert » matches `scene` only.
   Proven by: a table test in `internal/web/genre_test.go`: « Cinéma », « Ciné », « Film », « Documentaire », « Avant-première » → cinema; « Ciné-concert » → scene only; « Rock » and « Théâtre » unchanged; a member's « Cinéma » makes no dynamic kind.
2. Its colour, `--fam-cinema-bg` in both schemes and `.fam-cinema` in `internal/web/static/style.css`, chosen per `docs/colours.md` (same L and C ±0.03, a hue in the widest gap, away from the accent and red).
   Proven by: `make verify-ui` (it reads every `--fam-*-bg` from the stylesheet and checks its contrast), `TestStyleLiterals`, and the OKLCH values of the new fill beside the others in the commit body.
3. A film outing in the demo data, so the family, its stub and « Bande-annonce » show on the demo screens and in `make shots-diff`.
   Proven by: `make verify-ui` passing with it, and the cinema card visible in `shots/diff/`.
4. `listenLinks` picks label and search by family (Decisions); the pill in `internal/web/templates/partials.html:27` reads the label (visible, and « <label> » before the name for screen readers when several titles).
   Proven by: `TestListenLinks` extended as a table: no genre, « Rock », import « Musique » → « Écouter » and artist search; « Cinéma » → « Bande-annonce » and « <title> bande-annonce »; « Théâtre », member « Randonnée » → « Voir un extrait »; « Jazz, Théâtre » → « Écouter »; « Cinéma, Théâtre » → « Bande-annonce »; a saved Vimeo link on a film kept, labelled « Bande-annonce »; two titles on a play → two pills.
5. Vimeo and Dailymotion in `platforms` (`internal/prefill/listen.go:12`).
   Proven by: a validation test accepting `https://vimeo.com/…` and `https://www.dailymotion.com/video/…` as a member's link and refusing a look-alike host (`vimeo.com.evil.example`); `go test ./internal/prefill ./internal/agenda` unchanged (no fixture holds either host, checked 2026-12-16).
6. The form's legend « Liens d'écoute ou vidéo » and its hint with the new sites (`internal/web/templates/form.html:14`).
   Proven by: an assertion on the legend in an existing form test (`TestListenFieldsSwap`, `internal/web/listen_test.go:71`).
7. Docs: `docs/design.md` (journey 4, the « Leaks through features » line on what YouTube receives, the form sketch, the pill line, the genre families, slice 51 in the list); `docs/later.md`'s « Other kinds of events »: outdoor, bar and at-home outings deferred by the owner on 2026-12-16, with the at-home address privacy issue.
   Proven by: `grep -n "Liens d'écoute\|Écouter" docs/design.md` shows no stale wording; the later entry read back.

## Dropped

- A « Type » field chosen in the form: cleanest, but a migration, one more field to fill, and imports' type to guess.
- The search only for a musical genre: the 37 outings without genre, mostly concerts, would lose the button.
- One neutral label « Écouter ou voir »: films' searches stay off, and concerts read less clearly.
- Labels by genre but no search outside music: most films and plays would get no button.
- Outdoor, bar and at-home outings now: not in the group's next months (owner, 2026-12-16).

## Open questions

- None yet.
