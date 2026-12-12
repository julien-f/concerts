# Colour rules

How a palette is built, so a new theme or colour fits the others. Values and history: [design.md, Visual direction](design.md#visual-direction).

## Work in OKLCH

- Pick and compare colours as OKLCH (lightness L 0–1, chroma C, hue h): unlike HSL, equal L looks equally light whatever the hue, so the rules below can be numbers. `style.css` keeps hex (verify-ui reads it); derive at design time.
- Numbers here are starting points measured on palettes that worked, not limits.
- L carries hierarchy (surfaces, text levels), C intensity, h identity. Change one at a time.

## Neutrals

- Background, paper, lines, muted and ink share one hue, at low chroma (C ≤ ~0.04, the more tinted the theme; 0 for pure grey): the same hue as the accent (warm, analogous) or its opposite (contrasting, e.g. navy with coral). A neutral hue halfway between reads muddy.
- Surfaces step evenly in L: dark mode bg ≈ 0.16–0.20, paper +0.03–0.05, hover +0.03, press +0.06, line ≈ 0.08–0.10 above paper; light mode mirrored. Higher surfaces are lighter in dark mode, never shadowed.
- No pure black under paper (except a deliberate OLED theme) and no pure white ink: ink L ≈ 0.93–0.96 dark, ≤ 0.25 light; muted about 0.2 L from ink, still 4.5:1 on paper.

## Accent

- One accent hue, the only saturated colour among the neutrals, on ≤ ~10 % of a screen (60-30-10: background, paper, accent): main buttons, pressed answers, links, focus. A second accent dilutes « this is an action ».
- Dark mode: same hue, higher L (≈ 0.72–0.82) and somewhat lower C than light mode, so it doesn't glow; text on it is near-black (`--on-accent`).
- Hovers, pressed fills, header band and tints come from the accent and neutrals by mixing in OKLCH (`color-mix(in oklch, …)`), not picked by hand.
- A pure grey mixed in OKLCH must have hue `none` (`oklch(0.2 0 none)`): a hex grey counts as hue 0, so the mix turns towards red (a lime pressed fill came out brown).

## Categorical colours (genre families, kind and member tones)

- Same L and C within ±0.03 per scheme, hues spread as evenly as possible: then no category looks more important, and they read as a set.
- No hue within ~30° of the accent's or of red (h ≈ 20–40): a red fill reads as an action or as sold out.
- Tints for card fills: the category's own hue at one low L and C for all (`oklch(from <fill> 0.24 0.035 h)` in dark mode), never hand-picked. Not a mix into a tinted paper: in OKLCH the hue is interpolated too, so a 22 % mix keeps mostly the paper's hue and the card no longer matches its date.

## Both schemes

- Light and dark share every hue; L mirrors, C drops a little in dark mode. Choose a theme in dark mode first (errors show more there), then derive the light one.
- Contrast: text 4.5:1, large text and UI parts 3:1 (WCAG 2.2 AA), checked by axe and `verify-ui`'s colour pairs.

## Sources

- WCAG 2.2 (1.4.3, 1.4.11); Material Design's dark theme (raised surfaces lighter, desaturated colours, no pure black); OKLCH in CSS (CSS Color 4, `color-mix()`); the 60-30-10 proportion from interior design.
