# List redesign: plan

Slice 29, branch `list-redesign`, merged with `--no-ff`; this file is deleted in the commit before the merge, its decisions and Dropped section moving to the merge commit's body and `docs/design.md`.

## Problem

Design review of 2026-12-05 (`make verify-ui` captures, 390 px light), after the lot 2 UX review (merge 6d33716):

- The stub is the loudest part of a card, but its hue and pattern come from a hash of the artist (`internal/web/stubstyle.go`): they say nothing. My own answers (filled ink pills) come next; who goes, the list's point, comes last, at the size of the venue line.
- One pill shape and one filled ink serve three roles: views, genre filters, answers. Answers are pills on a card and rectangles on the concert page.
- The accent red is on nearly everything (months, « Billets », « Complet », links, two main buttons), so the main action no longer stands out.
- The genre chips wrap to two or three rows (« Autres » alone on one) before the first card.

Mockups picked by the user (2026-12-05, canvas « Concerts — 3 directions visuelles », board « D · Mélange »): genre-coloured stub (direction B), people as initials and a genre selector in one button (C), answers as a two-half control with mine tinted (A).

## Items

1. **Stub colour = genre family.** `familyClass(genre) string` in `internal/web/genre.go`: the first of `genreFamilies(genre)` as `fam-<key>`, "" for « Autres » (no genre, or none matched). One solid tone per family (rock, pop, électro, rap, jazz, classique, scène), light and dark, the date in paper colour on it, no pattern, no paper date label. « Autres »: neutral stub (paper, ink date, perforation), so colour appears only when it informs. Past concerts keep the desaturating filter. Used by the `card` template (`internal/web/templates/partials.html:82`). Proven by: table test of `familyClass` (one family; two → first in table order; accents and case; none → ""); a `cards_test` case asserting a card's stub class; `make verify-ui` axe (date text on a solid fill, light and dark, 390 and 768 px, 100 % and 200 %).
2. **Concert page head** (`ticketHead`, `partials.html:21`): the same family, as a pale tint of the family's hue under the title; neutral for « Autres ». `stubStyle`, `stubstyle.go`, its test and the `hue-*`/`pat-*` CSS rules are deleted. Proven by: a concert-page test asserting the head's class; `verify-ui` axe on `concert` and `import-concert`; `go build` with `stubStyle` gone.
3. **Genre selector.** `genreFilter` (`partials.html:74`) becomes one `<details class="genre-picker">`: `<summary>` « Genre : tous » or the selected family's label; its panel lists « Tous » then the view's families, each a link from `GenreURL` (works without JS, as today), with the family's swatch (the stubs' legend), `aria-current` on the selected one; rows ≥ 44 px. No counts. On « À l'affiche » it sits beside « Annoncé par », whose chips stay. Proven by: `genre_filter_test` updated (summary per selection, one link per family plus « Tous », `aria-current`, unchanged URLs, no selector with a single family as `ShowGenres` says); a `verify-ui` step opening it and picking a family; axe and vnu on that screen.
4. **Views as tabs**: « Notre liste », « Mes concerts », « À l'affiche » (`group.html:23-25`, already links with `aria-current="page"`) styled as text tabs, ink underline on the current one. CSS only. Proven by: `verify-ui` axe; `make shots-diff`.
5. **Who goes as people.** `statusBlock` (`internal/web/statuses.go`) gains `People []person{Initial, Tone string; Going bool}` and `More int`: filled discs for members going, dashed rings for interested ones, at most 5 then « +N », `aria-hidden` (the lines carry the names). Lines keep every name; the « going » line is bold; my name is written « toi », last (« Y vont : Marc, Sam, toi »). Initial: first letter upper-cased, two letters when another member shares it. Tone: one of 8 from a hash of `name_key`. `inGroup` does not load members (`identity.go`), so each list page and each htmx answer swap reads `store.Members` once per request, never per card. Proven by: unit tests of initials (unique, shared first letter, accented, one-letter name) and tone stability; `statuses_test`: « toi » last, cap 5 + « +N », no row without answers; `cards_test`: « Notre liste » and « À l'affiche » render the same row (they share the card template); a query-count or code check that members are read once per request.
6. **Answers as one two-half control**, cards and concert page alike: the `.strip` groups (`role="group"` already) as one bordered group of equal halves; pressed half: accent tint, accent-dark bold text, 2 px accent inset border (state not by colour alone) and `aria-pressed`, icons unchanged. Ratings and spare places use the same look. Labels unchanged. CSS only. Proven by: `verify-ui` axe light/dark (text and pressed-border contrast), its `status-htmx`, `rate-htmx`, `ticket-htmx` steps; `shots-diff`.
7. **Red back to actions** on lists: month headings muted ink, « Complet » bold ink without red outline, « Billets » ink underlined. The accent stays on filled main buttons, other pages' links and focus. CSS only. Proven by: `verify-ui` axe; `shots-diff`.
8. **Scroll and weight.** Proven by: `make measure-scroll PAGE=affiche` against `main` (numbers in the merge body; no regression beyond noise); `verify-ui` page weight under 40 000 B gzip (33 042 today).
9. **Docs.** `docs/design.md`: « Visual direction » (stub, palette use, pressed state superseding « filled ink button », selector, people row, tabs), slice 29, the list screens' filter description; `docs/later.md`: the items left out (see Dropped). Proven by: review of the diff; `grep -n stubStyle docs/` empty.

## Dropped

- Hashed pattern kept under the genre tint: two signals, one meaningless.
- « Autres » coloured grey: 55 of 174 upcoming concerts sat there on 2026-12-05; a grey wall reads as sold out or past.
- Solid band for the concert page head: dominates the page.
- Horizontal scrolling chips: rejected by lot 2 (hidden chips). A `<select>`: needs JS or a submit button to navigate.
- « + 2 intéressés » without names: hides who is interested, shown today. « Tom et toi y allez »: agreement per person and gender. « Intéressée » as a label: gendered.
- Counts in the selector: not asked, none today.
- Out of scope, to `docs/later.md`: the add form's 7 blank optional fields (fold as after a prefill; one red button); « Billetterie » still main on a sold-out concert page and public page; « Quoi de neuf » grouped per concert; the concert page's facts as loose paragraphs; « Annoncé par » as a selector.

## Open questions

- Two colour systems (family on the stub, member tone on discs) may be noise on a long list. Default: build as mocked; if the `shots-diff` review says so, discs go ink with only mine in colour (one CSS change).
- `genre-by-members` (unmerged) also edits `genre.go`: merge it first, or rebase this branch on it before merging.
