# 0014: Named values and components in plain CSS

## Context

`style.css` named its colours but wrote everything else by hand (11 font sizes, ~20 spacings, 9 radii), and styled a role in several places under unrelated names (primary button: `.big` and `.button`; tag: `.sold`, `.new`; tab: `.toolbar > .filters a`; answer: `.mine button`). The rest of the app is to be redone as mockups built from shared pieces: they need a small vocabulary the code shares, and a check that keeps it. No Node and no build step ([ADR 0001](0001-go-sqlite-htmx-self-hosted.md), [ADR 0004](0004-libraries-and-tools.md)).

## Decision

- **Short scales in `:root`**, every existing value snapped to the nearest step (2026-12-05): space `--space-1`…`--space-6` (0.25 to 2 rem), text `--text-xs`…`--text-2xl` (0.75 to 2 rem), radii `--radius-sm`, `-md`, `-lg`, `-pill`. Sizes keep their exact value as names (`--target` 44 px, `--target-fine`, `--target-min` 24 px, `--band`, `--page`, `--stub`…): touch targets and the narrow card's band would break if snapped.
- **One class per role**, its states on attributes (`aria-current`, `aria-pressed`, `aria-invalid`): `.button` (`.block`, `.secondary`, filled with paper everywhere), `.tag` (`.accent`), `.tab` in `nav.tabs`, `.filter` (`.accent`), `.answer` (the form around it keeps `.mine`, `.rating` and `.spare`: the concert page's ratings query that form as their container), `.card`, `.field`. Each is a `/* Component: .x */` section of `style.css`.
- **Guard** `TestStyleLiterals` in `make test`: outside `:root`, no colour and no length but `0` and strokes of at most 3 px; a line with `/* literal: why */` passes (em values, one-off sizes tied to one component); at-rule conditions are exempt, CSS takes no custom property there. Every `var()` defined, every custom property used, no block left open.
- **Catalogue** `GET /catalogue`, served by `serve-demo` only: every `:root` name with a sample, every component section in each state, built from fake answers through the real partials, then patterns mockups reuse as they are. Its sample rules sit in `catalogue.css`, linked from that page alone. `TestCatalogue` checks every class and attribute a section styles is on the page; `verify-ui` runs axe, vnu and its own checks on it.

Dropped:

- Every existing value as its own name: ~20 near-duplicates, no real choice left for mockups.
- Keeping the classes and grouping their rules: contextual selectors stay, the catalogue would have to mimic their contexts.
- A guard on colours, text, spacing and radii only: widths and touch targets could still drift.
- Tailwind, Open Props, a preprocessor or stylelint: rejected by ADR 0004, or need Node or a build step.
- A static HTML catalogue: drifts from the templates. Served in production: no reader there, more surface. Its rules in `style.css`: every member would download them.
- `.rating` moved onto the button group: a container query styles descendants only, the 4 / 2 × 2 / 1 layout would collapse.
- Input rules scoped to `.field`: three inputs outside it would lose their look.
- A template partial per component: only where markup already repeats (card, statuses); buttons and tags are one element.

## Consequences

- A new length or colour goes into `:root` or carries its reason; a new component gets its section and a sample on `/catalogue`, or `TestCatalogue` fails.
- Every screen shifted slightly when the values snapped (approved on `make shots-diff`, 2026-12-05).
- `catalogue.go` lists the `:root` names by group: a new name fails `TestCatalogue` until listed, with its `.v-<name>` sample in `catalogue.css`.
