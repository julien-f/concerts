# Search an outing by name: plan

Branch: `search` (slice 58), from `main`, merged with `--no-ff`. This file is deleted in a commit just before the merge; what lasts goes into `docs/design.md`.

## Problem

- No view finds an outing by its name: one scrolls « À l'affiche » (177 upcoming outings in the main group on 2026-12-22, up to December 2027), « Notre liste » (21) or « Passées » (9), without knowing which view holds it. The genre and venue filters don't help when only a name is known.
- Approved by the owner on 2026-12-22: a magnifier in the header leading to a page of its own; one field; upcoming outings (the list's and the venues' announcements), then the list's past ones; matched on name and venue, ignoring accents and case, from the start of a word; the lists' cards, answerable there; results while typing, or with Enter without JS; nothing found → « Ajouter une sortie » with the name filled in.

## Decisions

- **Route**: `GET /g/{secret}/search?q=` through `inGroup(requireMe(…))`; `/search` joins `nextPage` (`internal/web/identity.go:409`), so an invitation returns to it (without `q`, as other views lose their query). Read-only, no migration, no new store query: `Concerts`, `Statuses` and the roster, as `view` (`internal/web/home.go`), filtered in Go.
- **Scope**: every upcoming outing, and the past ones `visible` in the list. Past announcements nobody answered stay in no view.
- **Match**: `q` and the fields folded into words by `genreWords` (`internal/web/genre.go`; it drops accents and combining marks, splits on anything but letters and digits). Every word of `q` must start at a word of the name or of the venue, the field's words from there read without spaces: « chatt » finds « Feu! Chatterton », « acdc » and « ac/dc » find « AC/DC », « dc » finds « Fontaines D.C. », « pomme mc2 » crosses name and venue. Never across the two fields. Or the whole of `q` read without spaces does, so « ac dc » finds « ACDC » and « mc 2 » « MC2 » (F). `q` is cut at `validate.MaxTextRunes`, on GET and POST (F3).
- **Accents**: search folds with `validate.Unaccent`, whose table has the ñ, ó, å, ø… of artists' names; genres keep their narrower one, as folding more would change published `?genre=` keys (`genre_test.go:93-100`; F1). `genreWords`'s splitting becomes a function taking the table.
- **Order**: upcoming by date under month headings, then « Passées (N) », newest first, not folded, the 30 newest (`pastShown`), then « Précise ta recherche pour voir les plus anciennes. » if more.
- **States** under the field: no `q` (or one without letter or digit): a hint, « Cherche dans notre liste, à l'affiche et dans les sorties passées. » (without « à l'affiche » when the group has no such tab: U5); matches: « N sortie(s) trouvée(s) pour « q ». », naming the query so that results left by a slow or failed request don't pass for the new text's (U2, F5); none: « Aucune sortie trouvée pour « q ». » and the button « + Ajouter une sortie » to `/concerts/new?artist=q`. The count and « Aucune sortie trouvée… » are the same visible `role="status"`, outside `#results`, empty without `q` (U1).
- **Structure** (U4): `h1` « Chercher une sortie », that title too, the skip link to `#results` in every state, `answerStatus` outside `#results` (U1).
- **While typing**: `data-hx-get` on the field, `input changed delay:300ms`, `data-hx-sync="this:replace"`, selecting and replacing `#results` from the full page (the route answers the same page to htmx and to a navigation, so the browser cache can't mix them), `data-hx-replace-url="true"` so that going back from an outing's page (`back.js`) reopens the results. The count is a `role="status"` present from load, filled by `data-hx-select-oob="#search-status:innerHTML"`, which keeps the live region's node; `data-hx-history="false"`, as a snapshot restored would lose the typed text (F4). The field stays outside what is swapped: focus and text are kept. Enter is a plain GET.
- **Answers**: cards post `back=search` and `q`. htmx: the block with « À l'affiche »'s notes (« Ajoutée à la liste du groupe. »), the answers before read as for `listings` (`statuses.go:438`; F2). `choice.targets` receives the posted form's `q` (F6). Without JS: 303 to `/search?q=…#c<id>`.
- **Header**: a magnifier before « + », 44 px, `aria-label` « Chercher une sortie », `aria-current="page"` on its page. The tab bar stays, no tab current: the field is at the top, the fixed bar can't cover it.
- **Field**: `type="search"`, `enterkeyhint="search"`, label « Nom ou lieu », autofocus only when empty (coming back to results must not reopen the keyboard).

## Items

1. `genreWords`'s splitting takes its accent table. Proven by: `TestSearchMatch` (« Mañana », « Sigur Rós ») and the genre tests unchanged.
2. `matches(c, words)` in `internal/web/search.go`. Proven by: `TestSearchMatch`, a table with the examples above, an NFD accent, a match across the two fields refused, a mid-word refused, a `q` of symbols giving no word, « ac dc » and « mc 2 ».
3. The page and its route: scope, order, states, cap on past, `q` escaped, invalid UTF-8; cards built by code shared with `view` (extracted, not copied). Proven by: `TestSearchPage` (upcoming import, list, past answered, past unanswered import absent, a deleted one absent, another group's absent; 0, 1 and 2 results; no `q`; a group without « À l'affiche »; `q` of 100 and 101 multi-byte runes; 30 and 31 past matches; `h1`, title, skip link) and `TestSearchWithoutIdentity` (invitation with `next` `/search`).
4. Answers from a result: `back=search` with `q`, status and rating. Proven by: `TestSearchAnswer` (htmx: the block keeps `back` and `q`, the note when an import joins and leaves the list, none when an answer changes, when another member had answered or on a member's outing; a past import cleared; without JS: the redirect, `q` escaped; rating likewise).
5. `/concerts/new?artist=` fills « Quoi » (trimmed, cut at `validate.MaxTextRunes`; ignored with `?url=`; its listening fields for a line-up; invalid UTF-8). Proven by: `TestNewConcertArtist`.
6. The magnifier in the header, and the field's page styles. Proven by: `TestHeader` extended; `make verify-ui` (the three icons on one line at 320 px and at 200 %, clear of the tab bar at 768 px: U3).
7. « Chercher une sortie » in « Comment ça marche », naming « la loupe en haut de l'écran ». Proven by: `TestHelpLinks`, and the section and its link asserted in `TestHelpPage`.
8. `verify-ui` screens: search empty, typed (results by htmx, focus and text kept, URL replaced, the status the same node, filled then emptied when the field is cleared; an answer on a swapped card filling `#answer-status`; a failed request leaving a count that names the old query), nothing found with a long unbroken `q` at 320 px, back from an outing to typed and scrolled results with the field not focused; `/search?q=<letter>` in the weight loop (U6). Proven by: `make verify-ui`, 0 axe and vnu errors, weight under its limit.
9. `docs/design.md`: the screen, the route, the « + » and header lines, slice 58. Proven by: read against the code by the conformance review.

## Dropped

- A field in each list: takes the top of a phone's screen and looks in the open view only.
- Matching descriptions or genres: noise; the genre filter exists.
- Typo tolerance (edit distance), SQLite FTS: a few hundred rows, and starts of words suffice; to weigh again if members miss outings.
- Past announcements nobody answered (76): in no view today.
- A message on a failed request (F5): the count names its query, and no other screen has one.
- A two-letter minimum: « M » is an artist.
- A fifth tab: the bar is full at 320 px, and search is an action rather than a view.

## Open questions

None.
