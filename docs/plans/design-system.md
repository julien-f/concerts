# Design system: plan

Branch `design-system`, merged with `--no-ff`; this file is deleted in the commit before the merge, its decisions and Dropped section moving to the merge commit's body. Follows the list redesign (merge 27c34bc). Afterwards, the rest of the app is redone as mockups built from these components (not in this branch).

## Problem

`internal/web/static/style.css` (490 lines) names its colours but writes everything else by hand: 11 font sizes, ~20 spacing values (0.15, 0.35, 0.6, 0.8 rem…), 9 radii plus their `calc(… - 1px)` variants, and a role styled in several places under unrelated names (primary button: `.big` and `.button`; tag: `.sold`, `.new`; tab: `.toolbar > .filters a`; answer: `.mine button`). Mockups need a small vocabulary the code shares, and a check that keeps it.

Decisions (user, 2026-12-05):

- **Short scales, snapped**: every existing value moves to the nearest step; the small visual shifts are shown by `make shots-diff` and approved by the user before the branch goes on.
- **One class per role**, templates, tests, JS and `verify-ui` selectors updated.
- **Strict guard** in `make check`: outside the named-value definitions, no colour and no length but `0` and 1–3 px strokes; a literal passes with `/* literal: why */` on its line; `@media`/`@container` conditions are exempt (CSS takes no custom property there).
- No framework, no new dependency, no Node or front-end build (CLAUDE.md Stack; ADR 0004 rejects Pico, Open Props, Simple.css, Tailwind).

## Items

1. **Named values** in `:root`, light and dark, replacing every literal outside it:
   - Space: `--space-1` 0.25rem, `--space-2` 0.5rem, `--space-3` 0.75rem, `--space-4` 1rem, `--space-5` 1.5rem, `--space-6` 2rem. Snap: 0.15, 0.35 → 1; 0.4, 0.6 → 2; 0.8 → 3; 0.9 → 4; 1.25 → 5; 2.5 → 6. Negative margins: `calc(-1 * var(--space-n))`.
   - Text: `--text-xs` 0.75rem (tags, stub label, month 0.8), `--text-sm` 0.875rem (0.875, 0.9), `--text-md` 1rem, `--text-lg` 1.125rem (artist and h2 1.1, brand and × 1.25), `--text-xl` 1.5rem (h1, stub day 1.6), `--text-2xl` 2rem (head day 1.9). Disc letters (0.6rem in a 1.35rem disc) stay a `literal:`.
   - Radius: `--radius-sm` 0.25rem (tags, swatch, stub label 0.375), `--radius-md` 0.5rem (buttons, fields, answers, menus), `--radius-lg` 0.75rem (block button, banner, ticket, card 0.625, whose inner corners become `calc(var(--radius-lg) - 1px)`), `--radius-pill` 999px; `50%` stays (percentages pass).
   - Repeated decisions: `--target` 2.75rem (~20 uses), `--target-fine` 2.25rem, `--page` 40rem, `--page-wide` 56rem, `--stub` 4rem, `--notch` 1rem, `--font-mono`, `--focus` (3px solid accent), `--tracking` 0.05em, `--tracking-wide` 0.15em. A value used once and tied to one component becomes a `literal:` instead.
   Proven by: `make shots-diff`, `shots/diff/overview.png` shown to the user, who approves before item 3 starts; `make verify-ui` green (contrast, overflow at 320 px and 200 %).

2. **Guard** `TestStyleLiterals` in `internal/web/style_test.go` (beside `TestStyleClasses`): strips comments (keeping which lines carry `literal:`), skips `:root` blocks (also inside `@media (prefers-color-scheme: dark)`) and at-rule conditions, and reports each declaration holding a length (`-?[\d.]+(px|rem|em|ch|vh|vw|svh|dvh|lh)`, except `0` and 1–3px) or a colour (`#hex`, `rgb(`/`hsl(`/`oklch(`/`oklab(`/`lab(`/`lch(`/`color(`, `white`, `black`) as `style.css:LINE: literal "0.6rem" in padding`. `transparent`, `currentColor`, `inherit`, system colours (`Canvas`, `Highlight`) and `color-mix()` of names pass. Also: every `var(--x)` is defined and every defined `--x` is used. Runs in `make test`, hence `make check` and the pre-commit hook.
   Proven by: a table test of the checker on CSS snippets (each kind caught, each exemption passing, a `literal:` on another line not exempting), seen failing before the checker exists; `go test -race -run TestStyle ./internal/web` green on the real stylesheet.

3. **Components**, one class per role, each a `/* Component: .name */` section of `style.css` in this order, built only from item 1's names; states use attributes (`aria-current`, `aria-pressed`, `aria-invalid`, `:disabled`), not extra classes:

   | Role | Class | Replaces | States, variants |
   | --- | --- | --- | --- |
   | Primary button | `.button` | `.button`, `.big` | `.block` (full width, 3rem: `.big`) |
   | Secondary button | `.button.secondary` | `.button.secondary`, `.names .big` | `.block` |
   | Tag | `.tag` | `.sold`, `.new` | `.accent` (« Nouveau », « Ajouté ») |
   | Tab | `.tab` in `nav.tabs` | `.toolbar > .filters a` | `aria-current="page"` |
   | Filter | `.filter` in `.filters` | `.venues a`, `.new-count` | `aria-current`; `.accent` (« nouveaux ») |
   | Answer in two halves | `.answer` (the `role="group"`) | `.mine [role=group]` and its buttons | `aria-pressed`; `.rating` (four), `.spare` |
   | Card | `.card` with `.stub`, `.body`, `.strip` | names kept, contextual rules folded in | past (inside `details.past`), narrow band (container query), `.added` |
   | Field | `.field` (label, control, `.hint`, `.error`) | `.field`, base `input`/`textarea` rules, `.check` | `aria-invalid`; `.check` (checkbox) |

   - The wrapper `.mine` keeps its name where `verify-ui.mjs` (lines 116, 177, 351, 389, 462), the static JS or htmx targets use it; only its styling moves to `.answer`.
   - Outside the eight roles, rules keep their classes and only take item 1's names: text buttons (`.link`, `.inline`), listen links, genre picker and ×, banner, warning, disc, head, add bar. The mockup phase decides which become components.
   - Tests matching renamed classes updated, never weakened.
   Proven by: `make check` green; `make shots-diff REF=<item 1's commit>` shows no screen changed (a rename is no restyle); `grep -nE 'class="[^"]*\b(big|sold|new-count)\b' internal/web/templates` empty.

4. **Catalogue** at `GET /catalogue`, registered only when `web.Config.Catalogue` is true, which `serve-demo` alone sets (`cmd/concerts/main.go:88`; production: 404 through the catch-all). Uses `layout.html` with `noindex`. `templates/catalogue.html` renders through the real partials (`card`, `statuses`, `stubLabel`…) with sample data from `internal/web/catalogue.go` (fixed date, no store); not interactive (forms point at `/catalogue`). Content, in the stylesheet's order: colours (base, families with tints, tones), space, text and radius scales as samples; each component in each state of item 3's table, a card in a 16em box for the band, a field with its error.
   Proven by: `internal/web/catalogue_test.go` with `newTestServer`: 404 without the flag, 200 with it, and every `/* Component: .x */` class of `style.css` present on the page (the stylesheet is the list; a component without a sample fails).

5. **verify-ui screen** `catalogue` in `scripts/verify-ui.mjs` (axe, vnu, overflow at 320 px and 200 %, light and dark), so `shots-diff` shows a component's change in one place.
   Proven by: `make verify-ui` green; `make shots-diff` lists `catalogue (new screen)`.

6. **Docs**: ADR 0014 « Named values and components in plain CSS » (scales, one class per role, guard and its `literal:` escape, demo catalogue; Dropped below); `docs/design.md` « Visual direction » points to the `style.css` sections and `/catalogue`, and its old class names are replaced; `CLAUDE.md` Conventions: « Styles use the names in `:root`; a literal needs `/* literal: why */` (`TestStyleLiterals`). A new component gets a `/* Component: .x */` section and a sample on `/catalogue` (`make demo`). »; merge body: `make measure`, `style.css` lines and gzip size before/after, the group page weight `verify-ui` prints.
   Proven by: `grep -rnE '\.(big|sold|new-count)\b' docs CLAUDE.md` empty; the merge body carries the numbers.

## Dropped

- Keeping every existing value as its own name: ~20 near-duplicates, no real choice left for mockups (user).
- Keeping the classes and only grouping the rules: contextual selectors stay, the catalogue would have to mimic their contexts (user).
- A guard on colours, text, spacing and radii only: widths and touch targets could still drift (user).
- Tailwind, Open Props, a preprocessor or stylelint: rejected by ADR 0004, or need Node or a build step.
- A static HTML catalogue: drifts from the templates. Served in production: no reader there, more surface.
- A template partial per component: only where markup already repeats (card, statuses); buttons and tags are one element.

## Open questions

- None.
