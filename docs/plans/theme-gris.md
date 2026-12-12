# Plan: theme « Gris 1 » and the concert page's card head

Branch: `theme-gris`.

## Problem

The user dislikes the current colours (warm tinted neutrals, pale genre tints on cards, a tinted header band) and finds faint tints confusing: hard to tell whether a surface is coloured, and they skew neighbouring colours. On mockups (2026-12-12, `shots/mockup/gris.mjs` board « Gris 1 », `entete.mjs` board « 3 · Carte seule », after rounds `sombre.mjs`, `oled.mjs`, `oled2.mjs`, `clair.mjs`) they picked: pure greys, one coral accent, OLED black in dark mode, genre colour on the stub only, and a concert page whose head looks like the list's card. Rules: [docs/colours.md](../colours.md).

Decisions:

- Genre fills and member tones unchanged (user: keep current genre colours).
- Pressed answer: grey fill, coral text, the existing accent frame; its fill darker than hover and press so a hovered segment never looks chosen (U5).
- Cards' borders plain `--line`: the board « Gris 1 » still had genre-mixed borders (the mockup didn't override them, F6); dropped by the franc-or-grey rule.
- Concert page (member and public, shared `ticketHead` in `internal/web/templates/partials.html`): `.ticket` loses its frame (no border, background or padding); its `.head` becomes a card like the list's: 1 px `--line` border, `--radius-lg`, date column flush left in the genre fill (« Autres »: `--bg` with a `--line` rule, as the neutral stub; in dark mode it is the page's black, held by the card's border, U6), title on paper.

## Items

1. Palette in `internal/web/static/style.css` `:root` and its dark block, hex (verify-ui reads hex), from OKLCH, contrasts precomputed with verify-ui's formula. Light: bg `#f3f3f3`, paper `#ffffff`, line `#d7d7d7`, muted `#636363`, ink `#161616`, accent `#b63613` (L 0.52; the mockup's 0.56 gave 4.38:1 on hover), on-accent `#fff`, error `#b02a2d`, accent-hover `#96290a`, pressed-bg `#dedede` (U5: below press `#e2e2e2`), pressed-fg `#96290a`, hover `#efefef`, press `#e2e2e2`, danger-hover `#eeeeee`, header-bg `#ffffff`. Dark: bg `#000000`, paper `#161616`, line `#333333`, muted `#ababab`, ink `#e8e8e8`, accent `#fa8467`, on-accent `#250f09`, error `#f98f87`, accent-hover `#ffa189`, pressed-bg `#303030` (U5: above press `#282828`), pressed-fg `#ffa189`, hover `#202020`, press `#282828`, danger-hover `#242424`, header-bg `#000000`.
   Proven by: `make verify-ui` colour pairs pass in light and dark (sending state's 0.85 dimming included), and axe passes on every screen.
2. Delete what the change makes dead: `--fam-*-tint` (11 per scheme), `--fam-tint`, `--card-tint` (`.card` background → `var(--paper)`, F2), `--header-line`, `--header-fg` (use `--line`, `--accent`), the `.card:has(> .fam-*)` halves of the family rules (style.css:325-335, only the mixed border used them, F2), the cards' tint and mixed-border rules (:340 and its dark `color-mix`), `.head[class*="fam-"]`; the same names in `internal/web/catalogue.go:20-23` and their `.v-*` samples in `internal/web/static/catalogue.css:17-34` (F1, T2).
   Proven by: `make test` (`TestStyleLiterals`: every `var()` defined, every custom property used; `TestCatalogue`) and `grep -n tint internal/web/static/*.css internal/web/catalogue.go` empty.
3. Concert head as a card (`.ticket` and `.head` sections of `style.css`), ported from `entete.mjs` « carte »/« libre »: `.ticket` without border, background, padding; `.head` `margin: var(--space-2) 0 var(--space-3)`, `padding: 0`, `gap: 0`, `align-items: stretch`, `overflow: hidden`, 1 px `--line` border, `--radius-lg` (F4); `h1` padded `--space-4`; `.head .date` on `--fam-bg`/`--fam-fg` in a genre, `--bg`/`--ink` without, with an inline-end border (`--fam-bg` in a genre, `--line` without) that forced colors keep (F7, U4); `.head .stub-label { background: none; padding: 0; min-width: 0; color: inherit }`; `.head .hour { color: inherit; border-top-color: currentColor }` (F3, U1, T5). The date column's width a new `:root` size `--stub-head: 5rem`, listed in catalogue.go « Tailles » with `.v-stub-head` in catalogue.css (F1). Below 18em the head's date turns into a one-line band above the title, as the card's stub does (style.css:382-389, F8, U2, T3). The wide layout (≥ 48 rem) keeps working.
   Proven by: `make verify-ui` with new checks in `scripts/verify-ui.mjs`: on concert/1 (genre) and an « Autres » concert (concert/2), light and dark, the computed colour of `.head .date` and `.hour` against its computed background at 4.5:1 (F3); the « Autres » date column has a fill or a solid border differing from the head's (extending :1280-1298 to `.head .date`, T4); at 390 px and 200 % the head is a band and no word of `.head h1` spans two lines (reusing :277-295, T3); in forced colors the date column keeps its border (U4). Each new check seen failing once on a mutation (ink `.hour`, « Autres » column painted paper without border, no band at 200 %, no border in forced colors), then reverted (T5). Then `make shots-diff` reviewed: concert, concert-past, concert-soldout, ticket-htmx, public, group, past-open, catalogue, at 390 and 768 px, light and dark (T7, U3, U6), with the answers' track still visible on `--bg` (F9).
4. `scripts/verify-ui.mjs`: drop `card-tint` and `header-fg` from the names read (:1571), the tint pairs (`fam-*-tint` on ink), the tint OKLab floor (keep the fills' floor); replace `["header-fg","header-bg",4.5]` and `["accent","header-bg",3]` with `["accent","header-bg",4.5]`, the group's name now being accent text (F5, T1); keep the per-card fill probe (now paper); rewrite the comments at :1557-1560, :1593, :1642-1644, :1673 (T6).
   Proven by: verify-ui runs to the end and passes; the item 3 mutations show the run still reports failures.
5. Docs: `docs/design.md` « Visual direction » (palette, card, header with its `--line` rule, head, « no grey stub » reasoning; the choice and rejected options), the `ticketHead` comment, style.css comments at :12-13, :25-30, :303, :311, :338, :526, :642 and catalogue.go's (F10, U7).
   Proven by: `grep -rn -i 'tint\|header-line\|header-fg' docs/design.md internal/web` shows no stale description.

## Dropped

- Tinted neutrals (navy, aubergine, slate…): faint tints, against the user's preference.
- Pale card tints by genre: mixed in OKLCH they drift to the paper's hue; tints of different genres look alike; a plum stub's tint reads pink.
- Genre colours re-spread evenly (11 hues 27° apart): rock and scène merge.
- « Gris 2 », the pressed answer filled coral: looks like the main button; a list full of answers turns orange.
- Head « 1 » (card head inside the page frame: a box in a box), « 2 » (head band in the genre colour: less like the list).
- Item 4's former proof (dark `--accent` set to `#555555`): it re-proved an existing pair, replaced by mutations of the new checks (T5).

## Open questions

- U3: without its frame, where the concert ends is less clear on a wide screen and on the public page (credits, « Modifier », « Supprimer », « Tu fais partie du groupe ? » follow it). Proposed: a 1 px `--line` rule closing the concert, `--space-5` above what follows. Not in the approved mockup: asked to the user with the shots-diff screenshots, after implementation; nothing else depends on it.
