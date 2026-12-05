# Remaining screens: plan

Seven slices, one branch each, merged in order with `--no-ff`: `venue-picker` (30), `concert-facts` (31), `form-fold` (32), `news-by-concert` (33), `history-diff` (34), `picker-discs` (35), `error-pages` (36). This file is committed on `venue-picker`; each slice's merge drops its section (its decisions and Dropped lines move to the merge commit's body and `docs/design.md`), the last merge deletes the file.

## Need

The screens not redone since the list redesign (slice 29), rebuilt from the named values and components of [ADR 0014](../decisions/0014-named-values-and-components.md), and the items left in `docs/later.md` « Left from the list redesign »: the add form's 7 blank optional fields, « Billetterie » red on a sold-out concert, « Quoi de neuf » not grouped per concert, the concert page's facts as loose paragraphs, « Annoncé par » as chips.

Mockups picked by the user (2026-12-05, canvas « Concerts — écrans restants (design system) », built from the real `style.css` plus a file of proposed rules): concert page A « Fiche », sold out 1 « bouton secondaire », form A « un seul repli », « Quoi de neuf » A « un bloc par concert », picker B « pastilles », history A « un bloc par modification », errors B « sobre », « Annoncé par » as the genre's selector.

## Common to every slice

- A new component gets its `/* Component: .x */` section in `style.css` (only `:root` names; `TestStyleLiterals`), a sample on `/catalogue` in each state (`catalogue.go`, `catalogue.html`; `TestCatalogue`), and its line in `docs/design.md` « Visual direction ». A class a slice leaves unused is deleted with its rules and samples.
- Each slice's screen section of `docs/design.md` (its ASCII sketch and bullets) and its slice entry (« Slices », numbered as above, with « Picked on mockups (2026-12-05) ») are updated; its `docs/later.md` line is deleted.
- Before merging: `make fmt`, `make check`, `make verify-ui` (axe, vnu, contrast, page weight under 40 000 B gzip) with its screen steps updated, `make shots-diff` reviewed (light and dark, 390 and 768 px).

## Items

Numbered across slices; each slice's items under its heading.

### Slice 30: « Annoncé par » as a selector (`venue-picker`)

1. **One selector component.** `.genre-filter`, `.genre-picker`, `.genre-clear` become `.picker-filter`, `.picker`, `.picker-clear` (`style.css`, `partials.html`, `catalogue.html`, `verify-ui.mjs`, `genre_filter_test.go`); `.swatch` stays, genre only. Proven by: `grep -rn 'genre-picker\|genre-filter\|genre-clear' internal scripts` empty; `TestCatalogue`.
2. **Venues in it.** On « À l'affiche » with a followed venue, the chips (`group.html`, `nav.filters` « Annoncé par ») become a second `picker-filter` (`aria-label` « Annoncé par »): `<summary>` « Annoncé par : toutes » or the selected venue's name; « Toutes » then each followed venue, `aria-current="true"` on the selected one; links unchanged (`salle` with `genre` and `nouveau` kept as today); beside it while a venue is selected, `.picker-clear` to the view without `salle` (« retirer ce filtre »). Order in `.sub-filters`: « nouveaux » chip, genre, venue. Works without JS (`<details>`). Proven by: `genre_filter_test.go` table cases moved from the chip markup to the selector (summary per selection, one link per venue plus « Toutes », `aria-current`, unchanged URLs, the clear link only when selected, absent without a followed venue as `TestGenreFilterWithoutVenue` says); `verify-ui`'s `affiche-venue` step opens the venue selector and picks the second venue, then checks the summary names it.
3. **Dead code.** `.filters` and its `> span` rule and the catalogue's « Annoncé par » chips go if nothing else uses them; `.filter` stays (the « nouveaux » chip). Proven by: `grep` of each class; `TestCatalogue`.
4. **Docs.** design.md « À l'affiche » (sketch line « Annoncé par », the bullet « still chips »), « Visual direction » (« venue chips keep the pill » → one selector component for genre and venue). Proven by: diff review.

### Slice 31: concert facts and sold out (`concert-facts`)

5. **Facts as labelled rows.** `concertFacts` (`partials.html`, shared by the concert page and the public card) becomes a `<dl class="facts-list">`: « Salle » (venue; address in `.meta` below and « Voir sur la carte »), « Prix » (with the « Complet » tag; « Complet » alone as the value when there is no price), « Genre », « En vente » (on-sale date), « Agenda » (the `.ics` link); a row only when it has a value, in that order. New component `.facts-list` (the mockup's rules: two columns `max-content 1fr`, labels as the month headings' monospace caps in muted ink). From 48 rem it stays in the ticket's left column (`.facts`). The « Genre » form for a member (slice 28) stays after the list, where it is. Proven by: a `concerts_test` table on the rendered `<dl>` (every row; each optional one missing; sold out with and without a price); `TestPublicCard` (same rows, no member names); `verify-ui` axe and vnu on `concert`, `concert-past`, `import-concert`, `public`, `genre-new`.
6. **Sold out: no red « Billetterie ».** With a ticket link and `SoldOut`, on the concert page and the public card, « Billetterie » is `.button.secondary` (still a 44 px target) and a line before the buttons says « Complet : la billetterie propose parfois une revente. » (new `.soldout-note`, muted small text; it is the `.hint` style: reuse `.hint` if nothing differs). Not sold out: unchanged, the only filled accent button. Proven by: table test (sold out: no `class="button" ` on « Billetterie », the note present; not sold out: the reverse), concert page and public card; a demo concert sold out with a ticket link exists or is added to `concerts demo`, captured by `verify-ui`.
7. **Docs.** design.md « Concert » and « Public card » sketches and bullets, « Visual direction » (« A filled accent button marks a screen's main action »: not on a sold-out « Billetterie »). Proven by: diff review.

### Slice 32: the add form folds its optional fields (`form-fold`)

8. **Fold from the start.** The add form (`/concerts/new`, no prefill yet) folds its empty optional fields under « Plus de détails (facultatif : …) », as after a prefill (`concertForm.fold`, `concerts.go`), and posts `fold=1` so a re-render keeps it. « Heure » and « Lien de billetterie » never fold (Heure pairs with Date from 48 rem; the link is the one the duplicate and prefill messages point to): one rule in `fold`, which now also applies after a prefill. A failed read and the edit form fold nothing, as today. Proven by: `concerts_test` table (blank add form: the folded set and the summary's names; after a prefill: unchanged but Heure; with an error in a folded field: out of the fold, autofocus on it; edit form: no `<details>`); `verify-ui` `add`, `add-errors`, `prefilled` (its check that prefilled fields are not folded stays), `listen-swap`.
9. **One red button.** « Pré-remplir » becomes `.button.secondary`; « Enregistrer » stays the form's only filled accent button (`form.html`). Proven by: a test asserting one `class="button block"`/`class="button"` filled button in the add form's markup; `shots-diff`.
10. **Docs.** design.md « Concert form » (sketch: the fold on the blank form; the bullet « Nothing folds after a failed read or on the edit form » kept, « after a prefill » widened). Proven by: diff review.

### Slice 33: « Quoi de neuf » per concert (`news-by-concert`)

11. **One block per concert.** « Cette semaine » groups `week.Events` by concert, ordered by each concert's newest event (`news.go`); day headings go. A block (new component `.panel`: paper, `--radius-lg`, bottom `--line` border like a card's) holds the artist as an `h3` link to the concert, its date and venue (`.meta`, « Complet » tag when sold out), « ajouté par <member> » (`.meta`) for an added event, then the lines in the cards' words and discs: « Y vont / Y va », « Intéresse(nt) », « Places en trop : Tom (2) ». The lines come from the `statuses` template's `who-list`, extracted as its own template (`whoList`) and reused without the answer strip; each event becomes a `store.Status` for `newStatusBlock`, with the roster read once per request. `store.PushEvent` gains `MemberID` (selected by `Added`, `Answers`, `Tickets`), so discs use the same roster as the lists. Proven by: `news_test` (two events on one concert make one block with both lines; blocks ordered by newest event; an added concert's « ajouté par »; ticket counts; `Describe` still words push notifications, `push` tests unchanged); store tests for `MemberID`; `verify-ui` `news`.
12. **« Bientôt » as blocks.** Each upcoming concert I'm interested in is a `.panel`: artist link, date and venue, « Complet » or « Billetterie ↗ » as today, « Tu y vas ? », my answer strip (`back=news`, htmx swap unchanged). Proven by: `news_test` (« Bientôt » markup), `verify-ui` news answer step.
13. **Notifications block.** The `#push` section is a `.panel`; « Activer les notifications » becomes `.button.secondary` (the block's action), the other controls stay `.link`. `push.js` untouched beyond selectors if any. Proven by: `verify-ui` `push-off`, `push-on`, `push-denied`, `push-ios`.
14. **Docs.** design.md « Quoi de neuf » (blocks, no day headings, the line wording), « Visual direction » (`.panel`). Proven by: diff review.

### Slice 34: history as blocks with a diff (`history-diff`)

15. **One block per edit.** Each revision is a `.panel` (slice 33): heading « <disc> <member> · <date> » (disc from the roster, matched by name: names are unique per group, case-insensitive; « Ancien membre » without a disc), then a `ul.diff`: each change's label in monospace caps, the old value in `<del>` (muted), « → », the new one in `<ins>` (bold, no underline); « Revenir avant cette modification » as a `.link` button, member only. New component `.diff`. Proven by: `TestEditHistory` (markup of one change and of several; `del`/`ins` content; no revert button without identity); `TestHistoryDates`; `verify-ui` `history`, axe on `del`/`ins` contrast.
16. **The creation at the bottom.** A last block: « <member> a ajouté le concert » or « annoncé par <Source> » for an import, with `CreatedAt` in Paris time; « Aucune modification. » goes (the creation is always there). Proven by: `TestEditHistory` cases (added by a member, an import, a deleted member).
17. **Docs.** design.md history (routes/screens: the screen has no section yet: add « History (`/g/<secret>/concerts/<id>/history`) » with a sketch), « Visual direction » (`.diff`). Proven by: diff review.

### Slice 35: the picker shows each member's colour (`picker-discs`)

18. **A disc per name.** Each name button of « Qui es-tu ? » (`picker.html`) starts with the member's disc (initials and tone from `newRoster` on the members the page already reads), left-aligned, the name after; `aria-hidden` on the disc, so the button's name stays the first name alone (the « C'est moi : » lesson). « Pas dans la liste ? » stays open below. CSS: `.names .button` aligned start, its `.disc` at `--target-min`. Proven by: `identity_test` (each button: the disc's initials and tone class, accessible text the name alone; the duplicate case unchanged); `verify-ui` `picker`, `picker-duplicate`, tone contrast check extended to these discs.
19. **Docs.** design.md « Picker » sketch. Proven by: diff review.

### Slice 36: error pages (`error-pages`)

20. **Concert introuvable.** The « ← Notre liste » link becomes the page's action: a `.button.block` « Revenir à notre liste » after the text (`notfound.html`). Page introuvable (no group): unchanged. Proven by: `TestConcertNotFoundPage`, `TestPageNotFound`, `TestRotatedSecretNotFound`.
21. **Internal error as a page.** `fail` (`web.go`) renders the error page, status 500, without group (« Concerts »): « Ça n'a pas marché », « Une erreur de notre côté : réessaie dans un moment. », and on a GET a `.button.block` « Réessayer » linking to the same path; htmx requests keep the plain text (htmx swaps no 5xx). If rendering fails, the plain text as today. Nothing about the error reaches the page. Proven by: a test forcing a store error (closed database) on a GET and on a POST (page, status 500, no « Réessayer » on the POST, no error text), an htmx request (plain text); `verify-ui` gains an `error` screen if the demo can trigger one, else the test's HTML goes through vnu.
22. **Docs.** design.md « Edge cases » and routes (the 500 page). Proven by: diff review.

## Dropped

- Concert page B « Billet » (cells): heavy, cramped at 390 px, long venue names break badly. C « Ligne »: unlabelled values read as a run of fragments.
- Sold out 2, an ink link: a 24 px target for the page's main action.
- Form B, three sections: a new component and more height on the edit form for little gain.
- « Quoi de neuf » B (the list cards): as long as a list, duplicates « Notre liste »; C (one sentence per concert): long sentences once several things happen.
- Picker A, « Pas dans la liste ? » folded: hides the path a new member needs; the duplicate warning already exists.
- History B, a dated timeline with icon buttons: heavier, the revert competes with the content.
- Errors A, an empty ticket with « 404 »: jargon for the members.
- « Rien n'a été enregistré » on the 500 page: not guaranteed after a partial write.
- A day label per « Quoi de neuf » block: the order says it; add it if members miss it.

## Open questions

- Slice 31's `.soldout-note` may be `.hint` as is: decided while implementing, no new class if so.
- Slice 36's `verify-ui` screen needs a way to make the demo fail; if none is cheap, vnu on the test's HTML instead.
