# Remaining screens: plan

Seven slices, one branch each, merged in order with `--no-ff`: `venue-picker` (30), `concert-facts` (31), `form-fold` (32), `news-by-concert` (33), `history-diff` (34), `picker-discs` (35), `error-pages` (36); 34 needs 33's `.panel`, 35 and 36 depend on no other and may merge earlier. This file is committed on `venue-picker`; each slice's merge drops its section (its decisions and Dropped lines move to the merge commit's body and `docs/design.md`), the last merge deletes the file.

## Need

The screens not redone since the list redesign (slice 29), rebuilt from the named values and components of [ADR 0014](../decisions/0014-named-values-and-components.md), and the items left in `docs/later.md` « Left from the list redesign »: the add form's 7 blank optional fields, « Billetterie » red on a sold-out concert, « Quoi de neuf » not grouped per concert, the concert page's facts as loose paragraphs, « Annoncé par » as chips.

Mockups picked by the user (2026-12-05, canvas « Concerts — écrans restants (design system) », built from the real `style.css` plus a file of proposed rules): concert page A « Fiche », sold out 1 « bouton secondaire », form A « un seul repli », « Quoi de neuf » A « un bloc par concert », picker B « pastilles », history A « un bloc par modification », errors B « sobre », « Annoncé par » as the genre's selector. The mockups' wording is not the spec: this plan's is (U1).

## Common to every slice

- A new component gets its `/* Component: .x */` section in `style.css` above `/* Components end */` (only `:root` names; `TestStyleLiterals`), the section count in `catalogue_test.go:50` raised, a sample on `/catalogue` under « Composants » in each state (`catalogue.go`, `catalogue.html`; `TestCatalogue`), and its line in `docs/design.md` « Visual direction » (F2). A class a slice leaves unused is deleted with its rules and samples.
- Each slice's screen section of `docs/design.md` (its ASCII sketch and bullets) and its slice entry (« Slices », numbered as above, with « Picked on mockups (2026-12-05) ») are updated; its `docs/later.md` line is deleted.
- Before merging: `make fmt`, `make check`, `make verify-ui` (axe, vnu, contrast, page weight under 40 000 B gzip, overflow at 200 % text) with its screen steps updated, `make shots-diff` reviewed (light and dark, 390 and 768 px).

## Items

Numbered across slices; each slice's items under its heading.

### Slice 34: history as blocks with a diff (`history-diff`)

15. **One block per edit.** `store.Revision` gains `EditedByID` (`r.edited_by` in `revisionSelect`, `store/revisions.go:24`; 0 once the member is deleted, G4). Each revision is a `.panel` (slice 33): heading « <disc> <member> · <date> » (disc from the roster by id; « Ancien membre » without a disc), then a `ul.diff`: each change's label in monospace caps, the old value in `<del>` (muted), « → » `aria-hidden` with a visually hidden « devient », the new one in `<ins>` (bold, no underline); an empty side shows « (vide) » plain, outside `<del>`/`<ins>` (U11, F6). « Revenir avant cette modification » is a `.link` button, member only, with `aria-describedby` on its block's heading (F6). New component `.diff`. Proven by: `TestEditHistory` (one change and several; `del`/`ins` content; « (vide) » before and after, unstruck; a deleted editor; no revert button without identity; each revert described by its heading, « <member> · <date> » without initials); `TestHistoryDates`; store test for `EditedByID`; `verify-ui` `history`, axe on `del`/`ins` contrast.
16. **The creation at the bottom.** A last block, chosen on `Source` first: « annoncé par <venue> » for an import (the `venue` template func, as `concert.html:41`), else « <member> a ajouté le concert », else « Ancien membre a ajouté le concert » (`AddedBy` is "" for both a deleted member and an import, `store/concerts.go:35`, G5), with `CreatedAt` in Paris time; « Aucune modification. » goes. Proven by: `TestEditHistory` cases (added by a member, renamed since; an import; a deleted member; 20 revisions, `maxRevisions`, the creation still shown).
17. **Docs.** design.md: a « History (`/g/<secret>/concerts/<id>/history`) » screen section with a sketch (none today), « Visual direction » (`.diff`). Proven by: diff review.

### Slice 35: the picker shows each member's colour (`picker-discs`)

18. **A disc per name.** Each name button of « Qui es-tu ? » (`picker.html`) starts with the member's disc (initials and tone from `newRoster` on the members the page already reads: « MC » and « MT » for Marc and Martin), left-aligned, the name after; the disc `aria-hidden`, so the button's name is the first name alone (the « C'est moi : » lesson). The disc is 24 px (`--target-min`) (U12). « Pas dans la liste ? » stays open below. The catalogue's `.names` sample gains discs. Proven by: `identity_test` (each button: the disc's initials and tone class, the disc `aria-hidden="true"`, the button's other text the name alone; the duplicate case unchanged); `verify-ui` `picker` and `picker-duplicate` check each button by `getByRole('button', { name, exact: true })` (F9); axe on the real discs.
19. **Docs.** design.md « Picker » sketch. Proven by: diff review.

### Slice 36: error pages (`error-pages`)

20. **Concert introuvable.** In a group, the « ← Notre liste » link becomes the page's action: a `.button.block` « Revenir à notre liste » after the text (`notfound.html`). From a shared link without the group (`concerts.go:314`), a second paragraph says « Pour revoir notre liste, ouvre le lien du groupe dans WhatsApp. » (U4; its own line, not read as a second cause). Page introuvable (no group): unchanged. Proven by: `TestConcertNotFoundPage`, `TestPublicLinkNotFound` (`public_test.go:131`), `TestPageNotFound`, `TestRotatedSecretNotFound`.
21. **Internal error as a page.** `fail` (`web.go:296`) executes the error page template into a buffer itself, never through `render` (which calls `fail` on a template error, `web.go:287-288`: a loop, G3), status 500, without group (« Concerts »): « Ça n'a pas marché », « Une erreur de notre côté : réessaie dans un moment. », on a GET a `.button.block` « Réessayer » to `r.URL.RequestURI()` (G7), on a POST « Reviens à la page précédente pour réessayer. » (U5). Only for a navigation (`Sec-Fetch-Mode: navigate`, or no `Sec-Fetch-Mode` and no `HX-Request`: Safari before 16.4 sends none, F round 2): htmx and `fetch` requests (`push.js:78,101` shows the body as a message) keep the plain text; so does a failed template execution. Nothing about the error reaches the page; it stays in the log. A route `/catalogue/erreur`, registered inside `if s.Catalogue` beside `/catalogue` (`web.go:204`), calls `fail` with a fake error, so `verify-ui` gets an `error` screen (axe, vnu, dark, 200 %) (round 2: all for it). Proven by: tests forcing a store error (closed database; mind the cleanup closing it again, G7) on a navigating GET (page, 500, « Réessayer » with the query kept), a navigating POST (page, no « Réessayer », the POST sentence), a `fetch`-like POST to `/push/kinds` and an htmx request (plain text), a navigation without `Sec-Fetch-Mode` (page); the log holding the error and the body not; `TestCatalogueOffByDefault` gains `/catalogue/erreur` (404 off the demo); `verify-ui` `error`.
22. **Docs.** design.md « Edge cases » and routes (the 500 page, `/catalogue/erreur`). Proven by: diff review.

## Dropped

- Picker A, « Pas dans la liste ? » folded: hides the path a new member needs; the duplicate warning already exists.
- History B, a dated timeline with icon buttons: heavier, the revert competes with the content.
- Errors A, an empty ticket with « 404 »: jargon for the members.
- « Rien n'a été enregistré » on the 500 page: not guaranteed after a partial write.
- A disc found by name in the history: `r.edited_by` gives the id (G4).
- `.soldout-note`: it is `.hint` (all reviewers).
- No `verify-ui` screen for the 500 page: its markup differs from the 404's (« Réessayer », the POST sentence, no group header) and only a live screen gets axe, vnu, dark and 200 % (round 2, all three).

## Open questions

None left after two review rounds.
