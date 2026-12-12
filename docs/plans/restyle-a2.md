# Restyle « A2 · Serré »: plan

Branch `restyle-a2`, one CSS-only slice (no markup, Go or migration change unless a check forces one), merged with `--no-ff`; this file is deleted just before the merge, its decisions moving to the merge commit's body and `docs/design.md`.

## Need

The user wants a more modern, elegant interface. Mockups (2026-12-12, `shots/mockup/lot3.mjs`, boards « Lot 3 »): directions A · Lumière, B · Scène, C · Programme; the user picked A, then asked it less rounded and more contrasted (A2 · Net), then more compact: **A2-S · Serré** is the choice. The mockup's CSS (`serre` in `lot3.mjs`, layered `lumiere` + `net` + `serre`) is the reference; this plan folds it into `style.css` as named values and components (ADR 0014), not as overrides.

## Items

1. **Palette (`:root`, both schemes)**: light `--bg #e9e7e3`, `--paper #fff`, `--ink #18181b`, `--muted #5c5c63`, `--line #cfccc6`, `--accent #d23f1c`, `--accent-hover #b8340f`, `--hover #e4e2de`, `--press #d8d6d1`, `--pressed-fg #b8340f`, `--strip` = paper; dark `--bg #09090b`, `--paper #19191c`, `--ink #f4f4f5`, `--muted #b4b4bc`, `--line #3a3a40`, `--accent #ff7a52`, `--on-accent #140c09`, `--accent-hover #ff9472`, `--hover #2a2a2f`, `--press #34343a`, `--pressed-fg #ff9472`; `--pressed-bg` paper (light) / `#33241f` (dark). Family fills, tints and member tones unchanged. Proven by: `make verify-ui` colour pairs and axe pass in both schemes; any pair it fails is adjusted (darker accent, muted) and the adjusted hex reported.
2. **Scales**: radii `--radius-sm .25rem`, `--radius-md .375rem`, `--radius-lg .625rem`; spaces `--space-3 .5rem`, `--space-4 .75rem`, `--space-5 1rem`, `--space-6 1.25rem`; `--stub 3.75rem`. `--target` stays 44 px (answers, tabs' 36 px is the only lower one, see 5). Proven by: `TestStyleLiterals`, `TestCatalogue`; `verify-ui`'s 320 px / 200 % text checks (no overflow, stub band) pass.
3. **Card**: 1 px `--line` border all round, no shadow (a card shadow cut scroll from 59 to 52 fps on a Galaxy S10, comment in `.card`), no notches; the stub an inset tile (4 px margin, `--radius-md`, solid family fill, no gradient: axe must read the date's contrast), no perforation; strip: paper, a solid `--line` top border; tighter body padding, artist `1.125rem`, stub day `1.5rem`. Same for the concert page's head (no notches, border). Proven by: `verify-ui` (axe on stubs, strip one line at 390 px, card band under 18 em), `make shots-diff`.
4. **Answers as a segmented control**: the group a `--hover` track with a `--line` inset frame and 2 px padding, segments borderless with inner radius; pressed: paper fill, accent text, bold, a 1 px accent border plus outline (not a shadow: forced colors keep it). Rating grids (concert page, ask) keep their 1/2/4 columns inside the track. Proven by: `verify-ui`'s pressed checks, forced-colors frame check, ratings layout check, sending ring check.
5. **Tabs as a segmented control**: track `--hover` with `--line` frame, current tab paper with a `--line` ring and bold ink (not colour alone), 36 px min height (`--target-fine`) as a mouse would get. Proven by: axe target size, `verify-ui` passes; reported if a touch-target check refuses 36 px, then kept at 44.
6. **Other components**: buttons `--radius-md`; filters, pickers, pills outlined in `--muted` (pills and the « nouvelles » filter keep the pill radius, as docs/design.md asks); tags `--radius-sm`; panels and the ticket bordered like cards; month headings and the shared caps in `system-ui` (no more monospace), ink, tracking 0.08 em; discs ringed in paper. Proven by: `/catalog` samples (`TestCatalogue`), `verify-ui` hover and contrast checks.
7. **Docs**: `docs/design.md` « Visual direction » rewritten for the motif change (stub as a tile, no notches or perforation, segmented controls, palette hexes, no monospace caps), with the mockup choice and date; `CLAUDE.md` untouched. Proven by: no stale mention of notches, perforation, monospace or old hexes (`grep`).
8. **Checks at the end**: `make fmt` (no Go change expected), `make check`, `make verify-ui`, `make shots-diff` looked at screen by screen. Proven by: those commands passing, outputs reported; no merge until the user has tested the branch (asked 2026-12-12).

## Dropped

- The mockup's card shadows (scroll cost, above) and stub gradients (axe cannot check contrast on a gradient).
- A3's red-filled pressed answer and ink tab: the user picked A2's level of contrast.
- B (colours rejected), C (the user preferred A).

## Open questions

- `make measure-scroll` needs a phone on the network: not run here; the change removes the notches' pseudo-elements and adds no shadow, so no regression is expected (unverified).
