# 0006: Scripted UI verification in the repository

## Context

ADR 0004 kept axe-core and the Nu HTML Checker as ad hoc checks outside the repo. v1 requires them on every screen, in light and dark mode, before each merge, plus a page-weight budget.

## Decision

- `scripts/verify-ui.sh` (`make verify-ui`) starts `make demo` on a free port and drives headless Chromium (the full browser since slice 22: the headless shell denies notifications) through `playwright-core` (`scripts/verify-ui.mjs`): axe-core injected with `page.evaluate`, 390 and 768 px viewports (phone, narrowest desktop layout), light and dark, plus a horizontal-overflow check, also at 390 px with text at 200 %; server HTML saved for `vnu.jar`; group page weight summed as gzip -9.
- Tools are dev-only, pinned (playwright-core, axe-core, vnu-jar through npm) and installed once into the main checkout's `bin/tools/` (git-ignored), browsers included.
- Not part of `make check`: it needs Node, Java and about 10 s; it runs before each merge.
- `scripts/measure-scroll.sh` (`make measure-scroll`) measures scroll smoothness on a real phone, since desktop Chromium, even throttled, did not show the paint costs that made a Galaxy S10 drop to 36 fps: a snapshot of the group page served on the LAN, `style.css` at a git ref vs the working tree, frame intervals sent back. Node only; manual, with a phone on the same network; not run before merges.

## Consequences

- Repeatable checks without driving the interactive Playwright browser; that one stays for visual review.
- Node and Java are needed on the development machine, never at runtime.
