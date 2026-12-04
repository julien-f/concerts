# Lighter cards, ticket link, one list page

Branch: `card-strip` (merged with `--no-ff`).

## Problem

- A list card is getting heavy: on phones each answer is a full-width framed button (two rows of them on a past card I went to: « J'y étais » then four ratings two by two), and each status line takes a line of its own.
- Reaching the ticketing site takes two taps: open the concert, then its ticket link.
- « Tous » and « À l'affiche » are two branches of `group.html` with the same month loop; « À l'affiche » is a filter, special only by its explanation and its venue/« nouveaux » sub-filters.

Chosen (mockup « B · Bande détachable », 2026-12-04, https://claude.ai/artifact/LcQhgyfy8HxkVYPPVMDDAe):

- On a card, the answers become a strip at the bottom of the ticket, under a dashed perforation: unframed text buttons (icon + label), the pressed one bold with its icon in the accent colour; « Billets ↗ » at the strip's right for an upcoming concert with a ticket link.
- Past card: « J'y étais » then the four ratings as icon-only buttons on the same line (their label kept for screen readers and as a `title`).
- Status lines flow on one wrapping line (icon + « Label : names »), on phones as on desktop.
- One page skeleton for every filter: À l'affiche keeps its explanation; « N nouveaux cette semaine » joins the « Annoncé par » venue chips as a chip; the venue filter stays À l'affiche's only (a hand-added concert's venue is free text, not a followed venue).
- The concert page keeps its framed, labelled buttons: only `.card` styles change.

## Items

1. « Billets ↗ » on upcoming cards: `card` gains `Tickets string` (the concert's `TicketURL`, set for upcoming cards only, every filter); the `card` template renders `<a class="tickets" href rel="noopener noreferrer">Billets<span class="visually-hidden"> pour <artiste></span> + external icon</a>`, above the card-wide artist link (z-index like `.mine`). New `i-external` symbol in the sprite. Proven by: an HTTP table test on « Tous » and « À l'affiche »: an upcoming concert with a ticket link has the link (href, accessible text), one without has none, a past one has none.

2. Strip layout (CSS only, `.card` scope): on phones `.card .body` becomes a grid (`1fr auto`), `.statuses` `display: contents`, the info and status lines span both columns, the status form(s) in column 1 of the last row and `.tickets` in column 2; the strip row gets the perforation border and loses the card body's bottom padding. Buttons: no border, transparent, `min-height: 2.75rem` (touch), muted ink; `aria-pressed="true"`: ink, bold, accent icon. Desktop (≥ 48 rem) keeps the info left and answers right, restyled the same way, « Billets ↗ » under the answers. Remove the grid rules the new layout makes dead. Proven by: `make verify-ui` (axe, vnu, no overflow, desktop buttons beside the info), plus screenshots at 360, 390 and 1100 px of « Tous », past section open and « À l'affiche », checked by eye. If the strip does not fit on one line at 390 px with « Ça m'intéresse », the label stays and « Billets » wraps to the strip's next line at the right (no copy change).

3. Ratings icon-only on cards: the status button template wraps its label in `<span class="label">`; `.card .rating .label` is visually hidden; each button gets `title` = its label (mouse tooltip). The concert page's ratings keep their visible labels. Proven by: existing ratings tests (accessible names unchanged: they match on button text); a template test that the card's rating button has `title="J'ai adoré"`.

4. Status lines on one wrapping line on phones: `.card .who-list` flex-wrap with a column gap at every width (today: desktop only). Proven by: screenshot of « Yuksek » (four lines today) at 390 px.

5. One list skeleton in `group.html`: a single `{{range .Months}}` / empty-message block for every filter (the empty message chosen by filter as today), À l'affiche's explanation and sub-filter nav before it under `{{if .Affiche}}`, the past section unchanged (empty under À l'affiche). « N nouveaux cette semaine » becomes the first chip of the « Annoncé par » nav (`aria-current` under `nouveau=1`), shown even with no followed venue left. Proven by: existing `affiche_test.go` and home tests pass unchanged except the « nouveaux » link's markup; `make verify-ui`.

6. Docs: `docs/design.md` list and À l'affiche wireframes and bullets (strip, « Billets ↗ », icon-only ratings, « nouveaux » chip), « Visual direction » if it names the buttons' frames. Proven by: review.

## Dropped

- A · icon-only answer buttons everywhere: most compact, but the star/check meanings must be learnt.
- C · one « Répondre » button opening a menu: lightest, but one more tap and a menu to make accessible without JS.
- Shorter labels (« Intéressé·e »): copy churn across tests and docs; only if item 2's fallback looks wrong.
- Venue filter on « Tous »: hand-added concerts have no followed-venue key.
- Merging `?affiche=1` with `?mine=1`: no need voiced.

## Open questions

- None.
