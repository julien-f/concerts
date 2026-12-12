# Plan: theme « Gris 1 » and the concert page's card head

Branch: `theme-gris`.

## Problem

The user dislikes the current colours (warm tinted neutrals, pale genre tints on cards, a tinted header band) and finds faint tints confusing: hard to tell whether a surface is coloured, and they skew neighbouring colours. On mockups (2026-12-12, `shots/mockup/gris.mjs` board « Gris 1 », `entete.mjs` board « 3 · Carte seule », after rounds `sombre.mjs`, `oled.mjs`, `oled2.mjs`, `clair.mjs`) they picked: pure greys, one coral accent, OLED black in dark mode, genre colour on the stub only, and a concert page whose head looks like the list's card. Rules: [docs/colours.md](../colours.md).

Decisions:

- Genre fills and member tones unchanged (user: keep current genre colours).
- Pressed answer: grey fill, coral text, the existing accent frame.
- Concert page (member and public, shared `ticketHead` in `internal/web/templates/partials.html`): `.ticket` loses its frame (no border, background or padding); its `.head` becomes a card like the list's: 1 px `--line` border, `--radius-lg`, date column flush left in the genre fill (« Autres »: `--bg` with a `--line` rule, as the neutral stub), title on paper.

## Items

1. Palette in `internal/web/static/style.css` `:root` and its dark block, hex (verify-ui reads hex), from OKLCH, contrasts precomputed with verify-ui's formula. Light: bg `#f3f3f3`, paper `#ffffff`, line `#d7d7d7`, muted `#636363`, ink `#161616`, accent `#b63613` (L 0.52; the mockup's 0.56 gave 4.38:1 on hover), on-accent `#fff`, error `#b02a2d`, accent-hover `#96290a`, pressed-bg `#e8e8e8`, pressed-fg `#96290a`, hover `#efefef`, press `#e2e2e2`, danger-hover `#eeeeee`, header-bg `#ffffff`. Dark: bg `#000000`, paper `#161616`, line `#333333`, muted `#ababab`, ink `#e8e8e8`, accent `#fa8467`, on-accent `#250f09`, error `#f98f87`, accent-hover `#ffa189`, pressed-bg `#292929`, pressed-fg `#ffa189`, hover `#202020`, press `#282828`, danger-hover `#242424`, header-bg `#000000`.
   Proven by: `make verify-ui` colour pairs pass in light and dark, and axe passes on every screen.
2. Delete what the change makes dead: `--fam-*-tint` (11 per scheme), `--fam-tint`, `--card-tint`, `--header-line`, `--header-fg` (use `--line`, `--accent`), the cards' tint and mixed-border rules (`.card:has(> [class*="fam-"])` and its dark `color-mix`), `.head[class*="fam-"]`.
   Proven by: `TestStyleLiterals` (every `var()` defined, every custom property used) and `grep -n tint internal/web/static/style.css` empty.
3. Concert head as a card (`.ticket` and `.head` sections of `style.css`); the date column's width a new `:root` size `--stub-head: 5rem`; the wide layout (≥ 48 rem, two columns) keeps working.
   Proven by: `make verify-ui` (no horizontal scroll at 390 px with text at 200 %, axe on the concert and public pages, light and dark) and `make shots-diff` reviewed for the concert, public and catalogue screens at 390 and 768 px.
4. `scripts/verify-ui.mjs`: drop the tint pairs (`fam-*-tint` on ink) and the tint OKLab floor (keep the fills' floor), drop `header-fg` from the read names; keep the per-card fill probe (now paper).
   Proven by: verify-ui passes, and fails when dark `--accent` is set to `#555555` temporarily (seen failing, then reverted).
5. Docs: `docs/design.md` « Visual direction » (palette, card, header, head; the choice and rejected options), the `ticketHead` template comment.
   Proven by: `grep -rn -i tint docs/design.md internal/web/templates` shows no stale description.

## Dropped

- Tinted neutrals (navy, aubergine, slate…): faint tints, against the user's preference.
- Pale card tints by genre: mixed in OKLCH they drift to the paper's hue; tints of different genres look alike; a plum stub's tint reads pink.
- Genre colours re-spread evenly (11 hues 27° apart): rock and scène merge.
- « Gris 2 », the pressed answer filled coral: looks like the main button; a list full of answers turns orange.
- Head « 1 » (card head inside the page frame: a box in a box), « 2 » (head band in the genre colour: less like the list).

## Open questions

None.
