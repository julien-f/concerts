# Search an outing by name: plan

Branch: `search` (slice 58), from `main`, merged with `--no-ff`. This file is deleted in a commit just before the merge; what lasts goes into `docs/design.md`.

## Problem

- No view finds an outing by its name: one scrolls « À l'affiche » (177 upcoming outings in the main group on 2026-12-22, up to December 2027), « Notre liste » (21) or « Passées » (9), without knowing which view holds it. The genre and venue filters don't help when only a name is known.
- Approved by the owner on 2026-12-22: a magnifier in the header leading to a page of its own; one field; upcoming outings (the list's and the venues' announcements), then the list's past ones; matched on name and venue, ignoring accents and case, from the start of a word; the lists' cards, answerable there; results while typing, or with Enter without JS; nothing found → « Ajouter une sortie » with the name filled in.

## Decisions

- **Route**: `GET /g/{secret}/search?q=` through `inGroup(requireMe(…))`; `/search` joins `nextPage` (`internal/web/identity.go:409`), so an invitation returns to it (without `q`, as other views lose their query). Read-only, no migration, no new store query: `Concerts`, `Statuses` and the roster, as `view` (`internal/web/home.go`), filtered in Go.
- **Scope**: every upcoming outing, and the past ones `visible` in the list. Past announcements nobody answered stay in no view.
- **Match**: `q` and the fields folded into words by `genreWords` (`internal/web/genre.go`; it drops accents and combining marks, splits on anything but letters and digits). Every word of `q` must start at a word of the name or of the venue, the field's words from there read without spaces: « chatt » finds « Feu! Chatterton », « acdc » and « ac/dc » find « AC/DC », « dc » finds « Fontaines D.C. », « pomme mc2 » crosses name and venue. Never across the two fields.
- **One accent table**: `genre.go`'s `unaccent` is a subset of `validate.Unaccent` (no ñ, ó, å, ø…, which artists' names have): the web package uses `validate.Unaccent` and the subset goes.
- **Order**: upcoming by date under month headings, then « Passées (N) », newest first, not folded, the 30 newest (`pastShown`), then « Précise ta recherche pour voir les plus anciennes. » if more.
- **States** under the field: no `q` (or one without letter or digit): a hint naming where it looks; matches: « N sortie(s) trouvée(s) »; none: « Aucune sortie trouvée pour « q ». » and the button « Ajouter une sortie » to `/concerts/new?artist=q`.
- **While typing**: `data-hx-get` on the field, `input changed delay:300ms`, `data-hx-sync="this:replace"`, selecting and replacing `#results` from the full page (the route answers the same page to htmx and to a navigation, so the browser cache can't mix them), `data-hx-replace-url="true"` so that going back from an outing's page (`back.js`) reopens the results. The count is a `role="status"` present from load, filled out of band. The field stays outside what is swapped: focus and text are kept. Enter is a plain GET.
- **Answers**: cards post `back=search` and `q`. htmx: the block with « À l'affiche »'s notes (« Ajoutée à la liste du groupe. »). Without JS: 303 to `/search?q=…#c<id>`.
- **Header**: a magnifier before « + », 44 px, `aria-label` « Chercher une sortie », `aria-current="page"` on its page. The tab bar stays, no tab current: the field is at the top, the fixed bar can't cover it.
- **Field**: `type="search"`, `enterkeyhint="search"`, label « Nom ou lieu », autofocus only when empty (coming back to results must not reopen the keyboard).

## Items

1. The web package folds accents with `validate.Unaccent`; `genre.go`'s table goes. Production genres and names checked for a key that would change. Proven by: `TestSearchMatch` (« Mañana », « Sigur Rós ») and the existing genre and people tests.
2. `matches(c, words)` in `internal/web/search.go`. Proven by: `TestSearchMatch`, a table with the examples above, an NFD accent, a match across the two fields refused, a mid-word refused, a `q` of symbols giving no word.
3. The page and its route: scope, order, states, cap on past, `q` escaped, invalid UTF-8; cards built by code shared with `view` (extracted, not copied). Proven by: `TestSearchPage` (upcoming import, list, past answered, past unanswered import absent, a deleted one absent, another group's absent; 0, 1 and 2 results; no `q`; 30 and 31 past matches) and `TestSearchWithoutIdentity` (invitation with `next` `/search`).
4. Answers from a result: `back=search` with `q`, status and rating. Proven by: `TestSearchAnswer` (htmx: the block keeps `back` and `q`, the note when an import joins and leaves the list; without JS: the redirect, `q` escaped; rating likewise).
5. `/concerts/new?artist=` fills « Quoi » (trimmed, cut at `validate.MaxTextRunes`; ignored with `?url=`). Proven by: `TestNewConcertArtist`.
6. The magnifier in the header, and the field's page styles. Proven by: `TestHeader` extended; `make verify-ui` (header boxes at 320 px and 200 %).
7. « Chercher une sortie » in « Comment ça marche ». Proven by: `TestHelpLinks`.
8. `verify-ui` screens: search empty, typed (results by htmx, focus and text kept, URL replaced, status filled), nothing found, back from an outing to the results. Proven by: `make verify-ui`, 0 axe and vnu errors, weight under its limit.
9. `docs/design.md`: the screen, the route, the « + » and header lines, slice 58. Proven by: read against the code by the conformance review.

## Dropped

- A field in each list: takes the top of a phone's screen and looks in the open view only.
- Matching descriptions or genres: noise; the genre filter exists.
- Typo tolerance (edit distance), SQLite FTS: a few hundred rows, and starts of words suffice; to weigh again if members miss outings.
- Past announcements nobody answered (76): in no view today.
- A fifth tab: the bar is full at 320 px, and search is an action rather than a view.

## Open questions

None.
