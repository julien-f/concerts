# Lighter cards, ticket link, one list page

Branch: `card-strip` (merged with `--no-ff`).

## Problem

- A list card is getting heavy: on phones each answer is a full-width framed button (two rows of them on a past card I went to: « J'y étais » then four ratings two by two), and each status line takes a line of its own.
- Reaching the ticketing site takes two taps: open the concert, then its ticket link.
- « Tous » and « À l'affiche » are two branches of `group.html` with the same month loop; « À l'affiche » is a filter, special only by its explanation and its venue/« nouveaux » sub-filters.

Chosen (mockup « B · Bande détachable », 2026-12-04, https://claude.ai/artifact/LcQhgyfy8HxkVYPPVMDDAe):

- On a card, the answers become a strip at the bottom of the ticket, under a dashed perforation, at every width (desktop included: one layout, the desktop grid rules go): unpressed answers are unframed text buttons (icon + label); the pressed one keeps today's filled ink pill (a cue that is not colour alone, design.md « never color alone »: U1, F1); « Billets ↗ » at the strip's right for an upcoming concert with a ticket link, sold out included (resale).
- Past card: « J'y étais » then the four ratings as icon-only buttons on the same line (label kept for screen readers, `title` for mouse users; the pressed one filled: U2).
- Status lines flow on one wrapping line (icon + « Label : names »), at every width.
- One page skeleton for every filter: À l'affiche keeps its explanation; « N nouveaux cette semaine » becomes a toggle chip before the « Annoncé par » venue chips; the venue filter stays À l'affiche's only (a hand-added concert's venue is free text, not a followed venue).
- The concert page keeps its framed, labelled buttons: only `.card` styles change.

## Items

1. « Billets ↗ » on upcoming cards, inside the status block so an htmx swap keeps it (F2, T7): `statusBlock` gains `Tickets string`, set by `newStatusBlock` to `c.TicketURL` when upcoming and `back != "concert"` (`internal/web/statuses.go:107`); the `statuses` template wraps forms and link in `{{if or .Forms .Tickets}}<div class="strip">…</div>{{end}}` (no bare perforation: F3), order: who-list, strip (forms, then `<a class="tickets" href rel="noopener noreferrer">Billets<span class="visually-hidden"> pour <artiste></span> + icon</a>`), note. New `i-external` symbol in the sprite. « Billets » on the card vs « Billetterie » on the concert page is on purpose (short in a strip), said in design.md (U5). Proven by: HTTP table test on « Tous », « Mes concerts » and « À l'affiche »: upcoming with a link (match `Billets<span class="visually-hidden"> pour A</span>` and the `rel`), dated today (`c.Date >= today` boundary, `home.go:130`), sold out with a link (shown), without a link (none), past (none), concert page (no `class="tickets"`); and the status POST's htmx fragment keeps the link (T7).

2. Strip layout (CSS, `.card` scope, all widths): `.card .strip` a flex-wrap row under a dashed perforation with a faint tint (U3), spanning the body's width, above the card-wide artist link (`position: relative; z-index: 1`, gaps included, so a tap between buttons never opens the concert: U3); `.tickets` an accent underlined link, `margin-left: auto`, at least 0.75 rem from the last button, `min-height: 2.75rem` (U4, F5). Card buttons: unpressed without border or background, muted ink; `aria-pressed="true"`: ink background, paper text, as today (U1, F1). The mouse-only `min-height: 2.25rem` rule (`style.css:276`) still applies: touch 2.75 rem, mouse 2.25 rem (T8). Delete the desktop card grid rules (`style.css:286-306`) the strip makes dead; `.who-list` and `.note` full width. Proven by: `make verify-ui`, extended: at 390 px on « Tous » the strip's forms and the link do not overlap and the forms share a line (F2); after `rate-htmx` at 390 px the past card's forms don't overlap; `rate-refused` also at 390 px (note below the strip, F3, T7); `.tickets` checked like `.mine` under the add-bar (`verify-ui.mjs:37`, F5); no overflow at 320 px; plus screenshots at 360, 390 and 1100 px of « Tous » with each answer pressed, past section open with a rating pressed, « À l'affiche », in light and dark (U1, U4, U8), checked by eye. If « Ça m'intéresse » pressed does not fit on one line at 360 px, « Billets » wraps to the next line at the right (no copy change).

3. Ratings icon-only on cards: only rating buttons wrap their label in `<span class="label">` (`{{if eq $form.Class "rating"}}`, T1) and, when `$.Back` is not `"concert"`, get `title` = label, written after `aria-pressed` (T2, F9); `.card .rating .label` visually hidden; icon-only buttons `min-width: 2.75rem` touch, 2.25 rem mouse (F4). Proven by: existing ratings tests unchanged; a test that the card's rating has `title="J&#39;ai adoré"` and the concert page's has no `title=`; verify-ui reads a pressed rating's background (not colour alone, F1); the 360 px screenshot compares loved vs hated icons (F4).

4. Status lines on one wrapping line: `.card .who-list` flex-wrap, `gap: 0 1rem`, every width. Proven by: verify-ui: at 390 px « Yuksek »'s first two `.who` share a `top` (F8); screenshot of a long names list wrapping (U7).

5. One list skeleton in `group.html`: one `{{range .Months}}` / empty-message block for every filter (message chosen by filter as today); À l'affiche's explanation and sub-filters before it under `{{if .Affiche}}`; past section unchanged (empty under À l'affiche). Sub-filters: a row rendered when `or .Venues .NewCount .Nouveau`, holding first the « N nouveau(x) cette semaine » chip, styled like the « Nouveau » tag, a toggle (`aria-current="true"` when on, href then without `nouveau=1`; shown under `nouveau=1` even at 0, so one can leave it: U6, F6, T4), then, only `{{with .Venues}}`, the « Annoncé par » nav (T3). Update verify-ui's `affiche-nouveau` step (`.new-count a`, F6). Proven by: tests: every empty message across Tous, Mes concerts (with and without past), À l'affiche, `nouveau=1`, `salle=x` (T9, F7); `?affiche=1` lacks « Passés » (F7); chip toggles off; chip under `nouveau=1` at 0; no venue left with an upcoming new import: chip, no « Annoncé par » (T3, `affiche_test.go:219,235`); `nouveau=1` with a venue: chip `aria-current="true"`, venue `aria-current="page"` (T4).

6. Docs: `docs/design.md` list and À l'affiche wireframes and bullets (strip at every width, pressed pill, « Billets ↗ » vs « Billetterie », icon-only ratings, « nouveaux » chip), « Visual direction » (`design.md:277-280`) and slice 8's desktop note (`design.md:410`). Proven by: review.

## Dropped

- A · icon-only answer buttons everywhere: most compact, but the star/check meanings must be learnt.
- C · one « Répondre » button opening a menu: lightest, but one more tap and a menu to make accessible without JS.
- Pressed answer as bold text and accent icon only (the mockup): too weak a cue, colour alone on icon-only ratings (U1, U2, F1).
- Keeping the desktop right-hand answer column: a second layout to maintain; the strip costs about one line of height per card.
- Shorter labels (« Intéressé·e »): copy churn across tests and docs; only if item 2's fallback looks wrong.
- Venue filter on « Tous »: hand-added concerts have no followed-venue key.
- Merging `?affiche=1` with `?mine=1`: no need voiced.

## Open questions

- None: sold-out cards show « Billets » (resale); `title` only on card ratings; mouse height kept; « nouveaux » chip without « Annoncé par » when no venue is followed.
