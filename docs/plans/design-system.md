# Design system: plan

Branch `design-system`, merged with `--no-ff`; this file is deleted in the commit before the merge, its decisions and Dropped section moving to the merge commit's body. Follows the list redesign (merge 27c34bc). Afterwards, the rest of the app is redone as mockups built from these components (not in this branch).

Order of work: items 1, 2, 4, 5, then 3, then 6 (V1: the catalogue exists before the renames, so item 3's no-change proof covers every role in every state). One commit per item, `Plan-item: <n>` trailer.

## Problem

`internal/web/static/style.css` (490 lines) names its colours but writes everything else by hand: 11 font sizes, ~20 spacing values (0.15, 0.35, 0.6, 0.8 rem…), 9 radii plus their `calc(… - 1px)` variants, and a role styled in several places under unrelated names (primary button: `.big` and `.button`; tag: `.sold`, `.new`; tab: `.toolbar > .filters a`; answer: `.mine button`). Mockups need a small vocabulary the code shares, and a check that keeps it.

Decisions (user, 2026-12-05):

- **Short scales, snapped**: every existing value moves to the nearest step; the small visual shifts are shown by `make shots-diff` and approved by the user before the branch goes on.
- **One class per role**, templates, tests, JS and `verify-ui` selectors updated.
- **Strict guard** in `make check`: outside the named-value definitions, no colour and no length but `0` and strokes of at most 3 px; a literal passes with `/* literal: why */` on its line; `@media`/`@container`/`@supports` conditions are exempt (CSS takes no custom property there).
- No framework, no new dependency, no Node or front-end build (CLAUDE.md Stack; ADR 0004 rejects Pico, Open Props, Simple.css, Tailwind).

## Items

1. **Named values** in `:root`, light and dark, replacing every literal outside it:
   - Space: `--space-1` 0.25rem, `--space-2` 0.5rem, `--space-3` 0.75rem, `--space-4` 1rem, `--space-5` 1.5rem, `--space-6` 2rem. Snap: 0.15, 0.2 (`.head .hour`, style.css:261), 0.35 → 1; 0.4, 0.6 → 2; 0.8 → 3; 0.9 (listen padding, 432) → 4; 1.25 → 5; `.submit .big`'s 2.5 (478) → 6. Negative margins: `calc(-1 * var(--space-n))`.
   - Text: `--text-xs` 0.75rem (tags, stub label; month and `.listen .platform` 0.8, 434), `--text-sm` 0.875rem (0.875, 0.9), `--text-md` 1rem, `--text-lg` 1.125rem (artist and h2 1.1, brand 1.25), `--text-xl` 1.5rem (h1, stub day 1.6, and the genre × 1.25 at 410, its only visible label: U5), `--text-2xl` 2rem (head day 1.9).
   - Radius: `--radius-sm` 0.25rem (tags, swatch, stub label 0.375 at 229), `--radius-md` 0.5rem (buttons, fields, answers, menus), `--radius-lg` 0.75rem (block button, banner, ticket, card 0.625, whose inner corners become `calc(var(--radius-lg) - 1px)`), `--radius-pill` 999px; `50%` stays (percentages pass).
   - Sizes, not snapped (U1, U4, F4, F5): `--target` 2.75rem (~20 uses), `--target-fine` 2.25rem (455–456), `--target-min` 1.5rem (the 24 px link targets at 77, 81, 89), `--band` 2.5rem (moved from `@container` at 373 into `:root`: the band row needs 34 px), `--add-bar` 6rem (442–443, equal by design), `--page` 40rem, `--page-wide` 56rem (the add bar's 38rem at 450 becomes `calc(var(--page) - 2 * var(--space-4))`), `--stub` 4rem, `--notch` 1rem, `--block` 3rem; `--font-mono`, `--focus` (3px solid accent), `--tracking` 0.05em, `--tracking-wide` 0.15em, the warning's 4px left border (128) as `--rule`.
   - Derived values say so (F6): notches `calc(var(--stub) - var(--notch) / 2)` and `calc(var(--notch) / -2)` (215–217, 252–255, 374–375); the strip's negative margins (325) mirror `.body`'s padding (264) through the same name; `.tickets`' margins mirror its padding (364).
   - Stay `literal:` with their reason: em values (1.1em, -0.15em, 0.8em, 0.15em, 0.2em, 0.02em, the band's `gap: 0.5em` at 380), never turned into rem names; one-off sizes tied to one component (disc 1.35rem and its 0.6rem letters, 283–286; checkbox 1.375rem, 123; bell icon 1.4rem, 60; dot 0.75rem, 65; 8rem, 12rem columns; 70ch).
   - Taste left to the user on the shots: « COMPLET »'s tag padding 0.35 → `--space-1` or `--space-2` (U5).
   Proven by: `make shots-diff REF=9681ddb` (the merge base), its baseline taken the same day (else `rm -rf <main checkout>/shots/<sha>`: the demo is dated from the real clock, V2); `shots/diff/overview.png` shown to the user, who approves before item 2; the edge states it covers named in the reply (band at 200 %, past card, pressed rating, forced colours at verify-ui.mjs:348; not the fine-pointer sizes, verify-ui runs with `hasTouch`: U6); `make verify-ui` green (contrast, overflow at 390 and 768 px and at 200 % text).

2. **Guard** `TestStyleLiterals` in `internal/web/style_test.go` (beside `TestStyleClasses`), on `static/style.css` and `static/catalogue.css` (item 4). The checker is a pure `func(name, css string) []string` (T3, T4):
   - Comments replaced by as many newlines (line numbers stay right); a `literal:` comment exempts the line where it ends.
   - Brace depth tracked: `:root` blocks skipped, including the dark one inside `@media` (25); rules nested in `@media`/`@container` still scanned; at-rule conditions skipped.
   - Declaration values only, never selectors or property names (`white-space`, `#added`); `url(…)` and quoted strings blanked first.
   - Whole numeric tokens: any dimension but time, angle, `fr` and resolution units is a length (catches `cqi`, `vmin`, `ex`, `pt`); `0` (in any spelling: `0.0rem`) passes; px with |n| ≤ 3, decimals included, passes (`-1px` at 301, 343…; `outline-offset: -2px` at 310; `1.5px` at 285).
   - Colours: `#hex`, `rgb(`/`hsl(`/`oklch(`/`oklab(`/`lab(`/`lch(`/`color(`, `white`, `black`. `transparent`, `currentColor`, `inherit`, system colours (`Canvas`, `Highlight`) and `color-mix()` of names pass. Colour names stay hex in `:root`: verify-ui's `lum` reads hex only.
   - Report: `style.css:LINE: literal "0.6rem" in padding`.
   - Names: every `var(--x)` (fallbacks included: `var(--fam-bg, var(--paper))` at 407 uses both) is defined somewhere, `:root` or local (`--fam-bg` 235, `--tone` 290); every defined `--x` is used in `style.css`.
   Runs in `make test`, hence `make check` and the pre-commit hook.
   Proven by: a table test of the checker, seen failing before it exists: each length and colour kind caught; `11px` caught, `1px`, `-2px`, `1.5px` pass, `4px` caught; `0.0rem` passes; `white-space`, an `#id` selector, `url(#x)`, `content: "2px"` pass; a literal in a rule nested in `@media` caught; a dark `:root` in `@media` skipped; a multi-line comment before a literal gives the right line; `literal:` on another line doesn't exempt; an unused local `--x` and an undefined `var()` used only as a fallback reported. Then `go test -race -run TestStyle ./internal/web` green on the real files.

3. **Components**, one class per role, each a `/* Component: .name */` section of `style.css` in this order, built only from item 1's names; states use attributes (`aria-current`, `aria-pressed`, `aria-invalid`, `:disabled`), not extra classes:

   | Role | Class | Replaces | States, variants |
   | --- | --- | --- | --- |
   | Primary button | `.button` | `.button`, `.big` | `.block`: flex, 100 % width, `--block` height, `--radius-lg`, `--space-2 --space-4` padding (F2); `.submit .big` → `.submit .block` (478) |
   | Secondary button | `.button.secondary` | `.button.secondary`, `.names .big` (103) | `.block`; fill: see Open questions |
   | Tag | `.tag` | `.sold`, `.new` | `.tag.accent` (« Nouveau », « Ajouté »), keeping `vertical-align: 0.15em` (417) |
   | Tab | `.tab` in `nav.tabs` | `.toolbar > .filters a` (185–189), with the base it took from `.filters a` (179–181) | `aria-current="page"` |
   | Filter | `.filter`, also outside `.filters` (`.new-count` sits in `.sub-filters`) | `.venues a`, `.new-count` | `aria-current`; `.filter.accent` (« nouveaux »); the class `on` goes, `aria-current="true"` already marks it (group.html:35) |
   | Answer in two halves | `.answer`, the `role="group"` div | `.mine [role=group]` and its buttons | `aria-pressed`; `.rating` and `.spare` stay on the `<form class="mine">` (partials.html:47) with `container-type` (341), the variants written `.rating .answer`, `.spare .answer` (F1, U3); `.htmx-request .answer button` (313); `.mine .legend` (315, 465) |
   | Card | `.card` with `.stub`, `.body`, `.strip` | names kept, contextual rules folded in | past (inside `details.past`), narrow band (container query on `.concerts > li`), `.added` |
   | Field | `.field` (label, control, `.hint`, `.error`): layout only | `.field` | `aria-invalid`; the bare `input`/`textarea` rules (111–116) and `.check` stay global in this section, since inputs outside `.field` use them (picker.html:25, form.html:65, concert.html:24; `.check` at news.html:35) (F3, U2) |

   - `.filters a, .listen a` (179) is split so the listen pills keep their rule (F9).
   - The forced-colours block (488–489) follows the renames; `.filter[aria-current]` gains a forced-colours border (`Highlight`), since it differs from the others only by its fill, which forced colours remove (U7): the one intended visual change, forced colours only.
   - The wrapper `.mine` keeps its name; only its styling moves to `.answer`.
   - Renamed selectors in `scripts/verify-ui.mjs` (V3, F7): 73, 75 `.toolbar > .filters a` → `nav.tabs .tab`, and 75's `some()` also requires at least 3 tabs (it passes on none); 472 `.card .artist .new` and 492 `.new` → `.tag.accent`; 489 `.new-count` → `.filter.accent`, 491 `.new-count.on` → `.filter.accent[aria-current]`; 116, 177, 462 `.mine button` → `.answer button`; 351, 389 `.mine:not(.rating)` → `.mine:not(.rating) .answer`; 390 `.mine.rating`, 410 `.rating [role=group]` → `.rating .answer`.
   - Exact-markup tests updated, never weakened: affiche_test.go:171–214, home_test.go:170, cards_test.go:116, concerts_test.go:209–229.
   - Outside the eight roles, rules keep their classes and only take item 1's names: text buttons (`.link`, `.inline`), listen links, genre picker and ×, banner, warning, disc, head, add bar.
   Proven by: `make check` green; `make shots-diff REF=<item 5's commit>`, baseline the same day: no screen differs except `history` (its minute, ADR 0006) and the catalogue's forced-colours filter, the catalogue covering each role in each state; `grep -rnE 'class="[^"]*\b(big|sold|new-count)\b|class="[^"]*\b(new|on)[ "]|\.(big|sold|new-count)\b|\.toolbar > \.filters' internal/web scripts/verify-ui.mjs` empty (V4, F8).

4. **Catalogue** at `GET /catalogue`, registered only when `web.Config.Catalogue` is true. `serve` takes `demo bool`, setting both `Fetch: demoFetch(…)` and `Catalogue` (main.go:91, 321), so they can't come apart (T8); production answers the catch-all's 404.
   - `templates/catalogue.html` on `layout.html`, its own layout rules (swatches, scale bars, the narrow box) in `static/catalogue.css`, linked through the layout's `meta` block (layout.html:8): the CSP forbids `style=""` (web.go:338) and members don't download them (T1).
   - Data from `internal/web/catalogue.go`, no store: a page struct embedding `*groupRequest{Base: "/catalogue", Me: …, Group: …}`; answers through `newStatusBlock` (statuses.go:114) on fake `[]store.Status` rather than hand-built blocks; each sample its own concert ID (ids `c{ID}`, `c{ID}-{status}` unique for vnu); `Said` empty (no stray `#answer-status`); fixed month and day, the year from `s.now` (T6, T7). Forms are inert: their actions (`/catalogue/concerts/N/…`) answer 405.
   - Content, in the stylesheet's order: every `:root` name shown with its name (colours, families and tints, tones, space, text, radius, sizes); each Component section in each state of item 3's table, today's classes until item 3 renames them; cards inside `<ul class="concerts">` (the container is `.concerts > li`), one such list in a 16em box for the band, a past card inside `<details class="past" open>`, a long-name card, a pressed rating (T2, U8); a field with its error; a « Patterns » section, untested, with what mockups will reuse as is: status line with discs, month heading, banner, text button, genre picker (U8).
   - One `nav.tabs` and one `.filters` holding every state, each nav with a unique `aria-label`; one `aria-current="page"` on the page (axe `landmark-unique`, screen readers: V5, U8).
   Proven by: `internal/web/catalogue_test.go` (`newTestServer`, `newTestServerWith(t, Config{…, Catalogue: true})`): without the flag, 404 with the not-found page's body; with it, 200; exactly 8 `Component:` sections found; every class and attribute selector inside each section (`.block`, `.accent`, `.secondary`, `.rating`, `[aria-pressed="true"]`, `[aria-invalid="true"]`, `:disabled`…) present on the page, classes matched as whole tokens of `class="…"` (`.tab` not satisfied by `tabs`); every `:root` name's text present (T1, T5). Item 4 adds the 8 `/* Component: … */` markers above today's rules, naming today's classes (`.big`, `.sold`…); item 3 renames them with the rest.

5. **verify-ui screen** `{ name: "catalogue", go: (p) => p.goto(new URL("/catalogue", groupURL).href), check }` beside `not-found-page`, before `public` (V5). Its check: status 200 (the loop fails only from 500, verify-ui.mjs:813); no horizontal overflow at 320 px; the 16em box's `.stub` drawn as a band (wider than tall) and the others not; every visible `button`, `a`, `summary` at least 44 px tall (U6); a forced-colours capture like line 350's (U7). Axe, vnu, 390/768 px, light and dark come from the loop.
   Proven by: `make verify-ui` green; each check seen failing once by breaking its condition (a 404 path, a too-wide sample, the box removed); `make shots-diff` lists `catalogue (new screen)`.

6. **Docs**: ADR 0014 « Named values and components in plain CSS » (scales, one class per role, guard and its `literal:` escape, demo catalogue and its stylesheet; Dropped below); `docs/design.md` « Visual direction » gains a bullet pointing to the `style.css` sections and `/catalogue` (it cites none of the old class names: F10); `CLAUDE.md` Conventions: « Styles use the names in `:root`; a literal needs `/* literal: why */` (`TestStyleLiterals`). A new component gets a `/* Component: .x */` section and a sample on `/catalogue` (`make demo`). »
   - Merge body (V6): `make measure`; `style.css` lines and `gzip -9c | wc -c`, before from `git show 9681ddb:internal/web/static/style.css`; the three page weights `verify-ui` prints, before from 27c34bc's body (34 518 / 34 544 / 33 206 B).
   Proven by: after the commit deleting this plan, `grep -rnE '\.(big|sold|new-count)\b' docs CLAUDE.md` empty (V7); the merge body carries the numbers.

## Dropped

- Keeping every existing value as its own name: ~20 near-duplicates, no real choice left for mockups (user).
- Keeping the classes and only grouping the rules: contextual selectors stay, the catalogue would have to mimic their contexts (user).
- A guard on colours, text, spacing and radii only: widths and touch targets could still drift (user).
- Tailwind, Open Props, a preprocessor or stylelint: rejected by ADR 0004, or need Node or a build step.
- A static HTML catalogue: drifts from the templates. Served in production: no reader there, more surface. Its rules in `style.css`: every member downloads them (T1).
- `.rating` moved onto the group with the container: a container query styles descendants only, the 4 / 2×2 / 1 layout would collapse (F1, U3).
- Input rules scoped to `.field`: three inputs outside it would lose their look (F3, U2).
- Snapping `--band` and the 24 px targets: sizes, not spacing; the band would overflow at large text (U1, U4).
- A template partial per component: only where markup already repeats (card, statuses); buttons and tags are one element.

## Open questions

- Secondary button fill (F2), asked with item 1's shots: today the picker's name buttons are filled with paper (103) and the other secondary buttons are transparent. One role means one fill: paper everywhere (the secondary buttons on the concert page and form change) or transparent everywhere (the picker's names change). Item 3's no-change proof then excepts that change.
