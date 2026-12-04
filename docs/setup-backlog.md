# Setup backlog

Proposals from setup-review runs, so each run builds on the last instead of re-proposing. Effort S/M/L.

Last reviewed: 2026-12-04 · Transcripts read up to: 2026-11-27T17:17:00Z.

## Setup review

- Facts: `git config core.hooksPath` — `.githooks` (empty: commits skip the hook)
- Gate: `make (check|test|lint)`

## Goals scorecard

- Safe: 0 classifier denials, 2 question dialogs rejected; production commands asked first: 0 of 5
- Proven: 1 "done" sent back, 1 hook-ran claim while the hook was off, in 14 sessions
- Correct: main passes `make lint test`
- Aligned: 3 interrupts in 2 sessions; English replies to French in 4 sessions, all before the 2026-11-24 language rule
- Autonomous: 2.6 questions/session, recommended taken 54 %, 1 of 12 answers under 10 s; local merge asked in 9 sessions, 1 after the 2026-11-24 no-ask rule
- Frugal: 6.8M tokens in/session, 3.0 steps/edit, replies p50 182 / p90 580 words, ~5.1k words loaded per session
- Improvable: no repo skills; no Watching items yet

## Watching

- **P1 · Makefile · S** — any `make` target enables the pre-commit hook when `core.hooksPath` is unset. Measure: `git config core.hooksPath` — empty → `.githooks`.
- **P2 · branch listen-links · S** — media plan committed instead of left untracked. Measure: `git log --oneline main..listen-links` — 0 → 1 (met; drop once the slices merge).

## Open

## Declined

- **P3 · settings + CLAUDE.md · S** — `permissions.ask` for `make deploy/install/uninstall/rollback` and `scripts/admin`, plus a production rule in CLAUDE.md (`Bash(make *)` pre-approves them today). Not picked, no reason given.
