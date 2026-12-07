# Plan: states and actions (design system, lot 2)

Branch `states-and-actions`, merged with `--no-ff`. Picked on mockups (2026-12-07, canvas « Concerts · directions visuelles », boards « Lot 2 »): direction « A · Net », with B's pills for the agenda links.

## Problem

From the 2026-12-07 audit: the concert page's « Supprimer la sortie » weighs as much as « Modifier »; its agenda links are red, though red marks actions; hover and press states are almost absent; an htmx request only lowers opacity to 0.7; three monospace caps styles; « Quoi de neuf » titles underlined unlike the cards'.

## Items

1. **Destructive button** `.button.danger` (new `/* Component: */` section in `internal/web/static/style.css`, catalogue sample « Bouton destructif » in `internal/web/templates/catalogue.html`): paper fill, `--error` border and text, new sprite icon `i-trash` (`internal/web/templates/partials.html`, sprite) before the label. Concert page (`internal/web/templates/concert.html:47`): « Supprimer la sortie » takes it and is pushed to the row's other end (`margin-inline-start: auto` on its form), away from « Modifier ». No confirmation added: deleting already offers « Annuler la suppression ». Proven by: verify-ui colour pairs `error` on `paper` and on `bg` ≥ 4.5:1 in both schemes; axe and vnu on the concert page and catalogue (existing); shots-diff of the concert page.
2. **Pill** `.pill` (new component, from today's `.listen a`, `style.css` « Écouter » rules; the listen links in `partials.html:25` take the class): outlined in muted ink, pill radius, ink text, `--text-sm`, 44 px. The agenda's two links (« Ajouter à Google Agenda », « Agenda de l'iPhone, Outlook… », `concertFacts` in `partials.html`) become pills, icons muted; the agenda `dd` spans the facts list's two columns, under its label, so a pill keeps its words on one line at 390 px (in the value column they wrapped on the mockup). « Voir sur la carte » and « Toutes mes sorties dans mon agenda » stay text links, in ink. Same on the public card (shared `concertFacts`). Proven by: verify-ui (axe target size and contrast, no page widening at 320 px, existing); shots-diff of the concert page and the public card.
3. **Hover and press**: in `:root`, `--hover` (ink 7 % into paper), `--press` (14 %), `--accent-hover` (accent 16 % toward black; dark: 20 % toward white, so the dark label keeps its contrast). Hover inside `@media (hover: hover)` only (no sticky hover after a tap): `.button` → `--accent-hover` fill; `.button.secondary`, `.answer button:not([aria-pressed="true"])`, `.pill`, `.filter:not(.accent)`, `.picker` → `--hover` fill; `.button.danger` → error 9 % into paper; text links → 2 px underline. Press (`:active`, any input): the same targets' `--press` fill and `translateY(1px)` (no layout, no neighbour repaint). Proven by: verify-ui runs axe on the concert page with « Billetterie » then « Modifier » hovered, light and dark (axe never sees a hover otherwise); TestStyleLiterals (the 1 px carries a `literal:` comment).
4. **Sending** (htmx adds `htmx-request` to the sending form or button; today `style.css` `.htmx-request .answer button { opacity: 0.7 }`): the group's buttons at opacity 0.4 with `cursor: progress`, plus a 22 px ring spinner (border with one side transparent, `rotate` keyframes) at the right end of the form (`.mine.htmx-request::after`), over « J'y vais »'s free space, not a label. `.button.htmx-request` (« Relire la billetterie », « Remplir », `form.html:44`, `:102`) dimmed the same; its `.wait` text gets the ring before it. Reduced motion: the global rule stops the spin, the ring stays. CSS can't tell which button was tapped (Safari doesn't focus it): the whole group shows it. Proven by: verify-ui adds `htmx-request` to a card's and the concert page's `.mine` and checks the spinner is shown (`::after` content, non-zero size) and inside the form's box; catalogue sample « Envoi en cours » (a `.mine.htmx-request`), axe-checked; shots-diff.
5. **One caps style**: weekday and month of `.stub-label`, `.month`, `.facts-list dt`, `.diff .label` share one rule: 700, `--text-xs`, `--font-mono`, `--tracking`, uppercase, muted (a filled stub keeps its date colour). `--tracking-wide` goes (`style.css`, `catalogue.css:45`). Proven by: TestStyleLiterals (no unused custom property); verify-ui's narrow card band check at 200 % (bold caps are wider); shots-diff of the lists.
6. **« Quoi de neuf » titles**: `.panel h3 a` not underlined, underlined on hover, as `.artist a`. Proven by: shots-diff of « Quoi de neuf »; axe link-in-text-block (the title is a block heading, not text).
7. **Docs and figures**: `docs/design.md` « Visual direction » (destructive button, pill, states, sending, caps); page weight before/after (verify-ui, limit 40 000 B gzip) in the merge commit; scrolling unaffected (no shadow, filter or mask; animation only during a request), so no `measure-scroll`. Proven by: `make check`; weight figures from verify-ui's output.

## Dropped

- B's text-only delete under a rule: an extra line at the page's end; A's outline reads destructive in place.
- B's bar under the group and muted labels while sending: less noticeable than the dimmed group and spinner.
- B's regular-weight caps; B's ink border on hover.
- A spinner centred on the group: it covered « Ça m'intéresse »'s label.

## Open questions

None.
