# Visual refinement of the ticket direction (direction A)

Branch: `visual-refinement`

## Problem

An audit of the demo and `/catalogue` (390 px, light and dark, 2026-12-07) found, by impact: a card's lines after the title all weigh the same (meta, « Billets », genre, « annoncée par », statuses), « Complet » boxed, « Billets » bold and the grey meta competing on one line; the kind tone `fam-k1` (`#8a3b3b`) is a brick near the accent, against « no hue near the accent's » (`docs/design.md`, Visual direction); in dark mode the accent reads salmon and the family fills are muddy; « À l'affiche » opens on two filled or outlined reds (« Ajouter », the « nouvelles sorties » chip) where « Notre liste » has none on top; the perforation vanishes on filled stubs (muted dashes on a dark fill); a pill (`.filter`) sits beside the rectangular picker; month headings sit tight on the card above; disc letters are 9.6 px.

Chosen on the mockups (2026-12-07, canvas « Concerts · directions visuelles », board « A · Raffinement ») over « B · Billet affirmé » (larger day, kraft stub for « Autres », filled pressed answer) and « C · Billet sobre » (no filled stubs, the day in the family's colour).

Constraints (user): hand-written CSS, no new font or library; every value through `:root` names or a `literal:` comment; one class per role; AA contrast in both schemes, 44 px targets, visible focus; no regression of page weight or scrolling; French typography.

## Items

Base values first (`:root`), then components.

1. **Text scale**: `--text-lg` 1.125 → 1.25 rem (artist, `h2`, brand, panel titles); `.artist` line-height 1.25 so two-line names stay tight. Proven by: `verify-ui`'s 200 % check (no word broken mid-word, band stub) and `make shots-diff` looked at, including the header (brand, « Autres groupes », bell) at 390 px on `group`, a two-line artist with « Nouvelle » (`affiche`), `news` panels [U5].
2. **Kind tone k1 leaves the red**: `--fam-k1-bg` `#2a6a8c`, `--fam-k1-tint` `#d6eaf2`; dark `#1a5a73`, `#182d36` (petrol blue), picked by OKLab distance: its closest neighbour (k0, ΔE 0.067 light; classique, 0.057 dark) is farther than the palette's closest existing pairs (rap / k0 0.048 light, pop / jazz 0.036 dark) [U2, F6]. Proven by: `verify-ui`'s fill contrast check (white date on fill, ink on tint, both schemes) and a new pairwise OKLab ΔE floor in the same check (`verify-ui.mjs:1100`), over every family and kind fill and every tint, both schemes, floors at today's closest pairs (fills 0.045 light, 0.035 dark; tints 0.009), so no colour added later can sit closer than those [U2].
3. **Dark scheme**: `--accent` `#ef7a4c` (less salmon; `--on-accent` stays `#17140f`); family fills more saturated: rock `#6a2a5c`, pop `#6e4c0c`, électro `#234a85`, rap `#22573f`, jazz `#6a421d`, classique `#3c4a5e`, scène `#4c3a85`. `--pressed-bg` and `--pressed-fg` kept (retuned only if a check fails) [U6]. Proven by: axe (accent text, links, filled buttons), the fill contrast check in dark, `verify-ui`'s pressed-frame check (≥ 3:1 on the strip), and new pairs `accent`/`bg` and `accent`/`paper` at 4.5:1 in its colour pairs (`verify-ui.mjs:1130-1136`), since axe ignores the focus outline [F5].
4. **Card hierarchy** (`.card`, shared by « Notre liste » and « À l'affiche »): genre and « annoncée par » on one line (`.card .genre`, `.card .announced` inline); the « · » only between the two, on the genre's side so a wrap never starts a line with it: `.card .genre:has(+ .announced)::after { content: "\a0·"; content: "\a0·" / ""; }` (the plain line a fallback where alt text is unsupported; the template's newline gives the break after it) [U1, F3]; an import with no genre shows « annoncée par … » alone. « Billets » weight 600 → 500. No template change. `/catalogue` gains a card with a genre and a source and gives the no-genre card a source (`catalogue.go:79-91`), so `TestCatalogue` (`catalogue_test.go:61-65`) finds `.announced` and the no-genre case is on screen [F4]. Proven by: `TestCatalogue`; `shots-diff` on `group`, `affiche` (Bagarre's long genre and source), `mine`, `past-open`, catalogue at 390 px and 200 %; vnu unchanged.
5. **Tag**: « Complet » (`.tag`) filled `--muted` with paper text and a `--muted` border (forced colors keep the border): a fact, quieter than an ink block, which in dark mode (`--ink` `#f1ebe1`) would be a cream block louder than the title and than « Billets », the resale link on a sold-out card [U3]; `.tag.accent` (« Nouvelle », « Ajoutée ») gets `background: none` and stays outlined in accent [F2]. Applies on the cards, the concert page (`partials.html:144`) and « Quoi de neuf » (`:178`, `:183`). Proven by: axe contrast of paper on muted, both schemes; `shots-diff` on `group`, `concert-soldout`, `news`; `catalogue-forced.png` looked at.
6. ~~**One radius for controls**~~: dropped [U4]: with « Ajouter » secondary (item 7), a rectangular red « nouvelles sorties » chip would look like the screen's main button; the pill keeps it a toggle.
7. **« Ajouter » secondary on « À l'affiche »**: `group.html` adds `secondary` to the link when `.Affiche` (answering is that screen's main action); « Notre liste » keeps the filled button (fixed bar, or beside the filters from 48 rem). Its size is unchanged: in the toolbar it shrinks to its label, as today [F8]. Proven by: `affiche_test.go:127` updated to expect `class="button add secondary"`, `:130` unchanged; `shots-diff` on `affiche`.
8. **Perforation on filled stubs**: upcoming `.stub[class*="fam-"]` (not inside `.past`, whose tints keep the muted dashes) draws its dashes in `--fam-fg` at 75 % (`.stub[class*="fam-"]:not(.past .stub) { border-color: color-mix(in oklch, var(--fam-fg) 75%, transparent) }`: 5.2 to 6.4:1 on the dark fills, where paper would be 1.5:1 [F1]), on the right edge and on the band's bottom edge (specificity beats the band's `border-bottom`, `style.css:365`). Proven by: `shots-diff` on `group` light and dark (stub at 100 %) and the catalogue's narrow sample (band, scène fill) light and dark; `past-open` unchanged [F9].
9. **Rhythm and legibility**: `.month` margin `--space-6` above, `--space-3` below (was 5 / 2); `.disc` letters 0.6 → 0.6875 rem (literal, two letters still fit). Proven by: `shots-diff`; `verify-ui`'s overflow check at 320 px and 200 % (`verify-ui.mjs:397-410`), since two larger letters push past the disc's minimum width [F7].
10. **Docs**: `docs/design.md` Visual direction (palette dark accent, family fills, kind tones and the ΔE floor, tag, « Ajouter » on « À l'affiche », card lines, perforation, mockup choice); ADR 0014 unchanged (scale names and ranges hold). Proven by: read in the implementation review.

Checks for the whole: `make fmt`, `make test` (TestStyleLiterals, TestCatalogue), `make lint`, `make verify-ui` (axe, vnu, contrasts, page weight ≤ 40 000 B), `make shots-diff` looked at. Scrolling: no costly paint added (no shadow, filter, mask or blur; borders and colours only), so `make measure-scroll` is not run; said in the merge commit.

## Dropped

- B's filled pressed answer: red repeated on every card, against « red marks actions ».
- B's kraft stub for « Autres » and C's unfilled stubs: a change of motif, not chosen.
- Moving genre and « annoncée par » into one `<p>` in `partials.html`: the same look with test churn; CSS-only keeps markup and tests.
- A new `--perforation-on-fill` name: one use, `color-mix` on `--fam-fg` says it.
- « Complet » filled in ink: a cream block in dark mode, louder than the title [U3].
- A taupe or indigo k1: indigo sits on scène and électro (ΔE 0.046, 0.048); taupe reads as the greys the stubs avoid.

## Open questions

None.
