# Colour rules

How a palette is built, so a new theme or colour fits the others. Values and history: [design.md, Visual direction](design.md#visual-direction).

## Work in OKLCH

- Pick and compare colours as OKLCH (lightness L 0–1, chroma C, hue h): unlike HSL, equal L looks equally light whatever the hue, so the rules below can be numbers. `style.css` keeps hex (verify-ui reads it); derive at design time.
- Numbers here are starting points measured on palettes that worked, not limits.
- L carries hierarchy (surfaces, text levels), C intensity, h identity. Change one at a time.

## Franc or grey

- Every colour is either clearly saturated or a pure grey (C 0), never a faint tint (user's choice, 2026-12-12): a faint tint leaves you unsure whether there is colour at all, and it skews how the colours next to it look.

## Neutrals

- Background, paper, lines, muted and ink are pure greys.
- Surfaces step evenly in L: dark mode bg ≈ 0.16–0.20, paper +0.03–0.05, hover +0.03, press +0.06, line ≈ 0.08–0.10 above paper; light mode mirrored. Higher surfaces are lighter in dark mode, never shadowed.
- No pure black under paper (except a deliberate OLED theme) and no pure white ink: ink L ≈ 0.93–0.96 dark, ≤ 0.25 light; muted about 0.2 L from ink, still 4.5:1 on paper.

## Accent

- One accent hue, the only saturated colour among the neutrals, on ≤ ~10 % of a screen (60-30-10: background, paper, accent): main buttons, pressed answers, links, focus. A second accent dilutes « this is an action ».
- Dark mode: same hue, higher L (≈ 0.72–0.82) and somewhat lower C than light mode, so it doesn't glow; text on it is near-black (`--on-accent`).
- Hovers and pressed fills come from the accent and neutrals by mixing in OKLCH (`color-mix(in oklch, …)`), not picked by hand.
- A pure grey mixed in OKLCH must have hue `none` (`oklch(0.2 0 none)`): a hex grey counts as hue 0, so the mix turns towards red (a lime pressed fill came out brown).

## Categorical colours (genre families, kind and member tones)

- Same L and C within ±0.03 per scheme, hues spread as evenly as possible: then no category looks more important, and they read as a set.
- No hue within ~30° of the accent's or of red (h ≈ 20–40): a red fill reads as an action or as sold out.
- A category shows on its own solid fill (the stub), never as a pale tint of a card: pale tints of different hues look alike (électro and classique were 0.009 apart in OKLab) and don't visibly match their fill (a plum stub's tint reads pink).

## Both schemes

- Light and dark share every hue; L mirrors, C drops a little in dark mode. Choose a theme in dark mode first (errors show more there), then derive the light one.
- Contrast: text 4.5:1, large text and UI parts 3:1 (WCAG 2.2 AA), checked by axe and `verify-ui`'s colour pairs.

## Sources

- WCAG 2.2 (1.4.3, 1.4.11); Material Design's dark theme (raised surfaces lighter, desaturated colours, no pure black); OKLCH in CSS (CSS Color 4, `color-mix()`); the 60-30-10 proportion from interior design.
