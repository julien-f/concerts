# Visual refinement of the ticket direction (direction A)

Branch: `visual-refinement`

## Problem

An audit of the demo and `/catalogue` (390 px, light and dark, 2026-12-07) found, by impact: a card's lines after the title all weigh the same (meta, « Billets », genre, « annoncée par », statuses), « Complet » boxed, « Billets » bold and the grey meta competing on one line; the kind tone `fam-k1` (`#8a3b3b`) is a brick near the accent, against « no hue near the accent's » (`docs/design.md`, Visual direction); in dark mode the accent reads salmon and the family fills are muddy; « À l'affiche » opens on two filled or outlined reds (« Ajouter », the « nouvelles sorties » chip) where « Notre liste » has none on top; the perforation vanishes on filled stubs (muted dashes on a dark fill); a pill (`.filter`) sits beside the rectangular picker; month headings sit tight on the card above; disc letters are 9.6 px.

Chosen on the mockups (2026-12-07, canvas « Concerts · directions visuelles », board « A · Raffinement ») over « B · Billet affirmé » (larger day, kraft stub for « Autres », filled pressed answer) and « C · Billet sobre » (no filled stubs, the day in the family's colour).

Constraints (user): hand-written CSS, no new font or library; every value through `:root` names or a `literal:` comment; one class per role; AA contrast in both schemes, 44 px targets, visible focus; no regression of page weight or scrolling; French typography.

## Items

Base values first (`:root`), then components.

1. **Text scale**: `--text-lg` 1.125 → 1.25 rem (artist, `h2`, brand, panel titles); `.artist` line-height 1.25 so two-line names stay tight. Proven by: `verify-ui`'s 200 % check (no word broken mid-word, band stub) and `make shots-diff` looked at.
2. **Kind tone k1 leaves the red**: `--fam-k1-bg` `#2a6a8c`, `--fam-k1-tint` `#ddebf3`; dark `#1f4f69`, `#1b2a33` (petrol blue: lighter and greener than électro `#1f4e8c`). Proven by: `verify-ui`'s fill contrast check (white date on fill, ink on tint, both schemes).
3. **Dark scheme**: `--accent` `#ef7a4c` (less salmon; `--on-accent` stays `#17140f`); family fills more saturated: rock `#6a2a5c`, pop `#6e4c0c`, électro `#234a85`, rap `#22573f`, jazz `#6a421d`, classique `#3c4a5e`, scène `#4c3a85`. Proven by: axe (accent text, links, focus, filled buttons) and the fill contrast check in dark.
4. **Card hierarchy** (`.card`, shared by « Notre liste » and « À l'affiche »): genre and « annoncée par » on one line (`.card .genre`, `.card .announced` inline, the second preceded by « · » as CSS content with empty alt text, `content: "· " / ""`, so screen readers don't read it); « Billets » weight 600 → 500. No markup change. Proven by: `shots-diff` on `group`, `affiche`, `mine`, `past-open`; vnu unchanged.
5. **Tag**: « Complet » (`.tag`) filled ink with paper text, the border kept (forced colors keep it); `.tag.accent` (« Nouvelle », « Ajoutée ») stays outlined in accent. Proven by: axe contrast of paper on ink; `catalogue-forced.png` looked at.
6. **One radius for controls**: `.filter` takes `--radius-md` like `.picker`, `.button` and `.answer`; pills stay for « Écouter » and the discs. Proven by: `shots-diff` on `affiche`, `affiche-nouveau`, catalogue.
7. **« Ajouter » secondary on « À l'affiche »**: `group.html` adds `secondary` to the link when `.Affiche` (answering is that screen's main action); « Notre liste » keeps the filled button (fixed bar, or beside the filters from 48 rem). Proven by: `affiche_test.go:127` updated to expect `class="button add secondary"`, `:130` unchanged.
8. **Perforation on filled stubs**: upcoming `.stub[class*="fam-"]` (not inside `.past`, whose tints keep the muted dashes) draws its dashes in paper at 75 %, on the right edge and on the band's bottom edge (`border-color`). Proven by: `shots-diff` (stub at 100 %, band at 200 %), past cards unchanged.
9. **Rhythm and legibility**: `.month` margin `--space-6` above, `--space-3` below (was 5 / 2); `.disc` letters 0.6 → 0.6875 rem (literal, two letters still fit). Proven by: `shots-diff`; `verify-ui`'s disc contrast check.
10. **Docs**: `docs/design.md` Visual direction (palette dark accent, family fills, kind tones, tag, filter shape, « Ajouter » on « À l'affiche », card lines, perforation, mockup choice); ADR 0014 unchanged (scale names and ranges hold). Proven by: read in the implementation review.

Checks for the whole: `make fmt`, `make test` (TestStyleLiterals, TestCatalogue), `make lint`, `make verify-ui` (axe, vnu, contrasts, page weight ≤ 40 000 B), `make shots-diff` looked at. Scrolling: no costly paint added (no shadow, filter, mask or blur; borders and colours only), so `make measure-scroll` is not run; said in the merge commit.

## Dropped

- B's filled pressed answer: red repeated on every card, against « red marks actions ».
- B's kraft stub for « Autres » and C's unfilled stubs: a change of motif, not chosen.
- Moving genre and « annoncée par » into one `<p>` in `partials.html`: the same look with test churn; CSS-only keeps markup and tests.
- A new `--perforation-on-fill` name: one use, `color-mix` on `--paper` says it.

## Open questions

None.
