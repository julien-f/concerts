# Setup backlog

Proposals from setup-review runs, so each run builds on the last instead of re-proposing. Effort S/M/L.

Last reviewed: 2026-12-12 · Transcripts read up to: 2026-12-12T11:01:44Z.

## Setup review

- Facts: `git config core.hooksPath` — `.githooks` (empty: commits skip the hook)
- Gate: `make (check|test|lint)`

## Goals scorecard

- Safe: 6 classifier denials, 3 rejections (2 questions, 1 push); production commands all user-requested, deploy/install/rollback asked first (last run: 0 denials, 2 rejections)
- Proven / Correct: ~7 "done" claims sent back in 82 sessions (last run: 1 in 14); main passes `make lint test`
- Aligned: 3 interrupts in 3 sessions (last run: 3 in 2); English replies or tails to French in ~11 sessions; local merge asked in 3 sessions (land/gc adopted 2026-12-12)
- Autonomous: 0.8 questions/session, recommended taken 74 %, 0 of 38 answers under 10 s (last run: 2.6, 54 %, 1 of 12)
- Frugal: 9.1M tokens in/session, 4.4 steps/edit, replies p50 301 / p90 416 words, ~6.2k words loaded per session (last run: 6.8M, 3.0, 182 / 580, ~5.1k)
- Improvable: no repo skills; 2 vendored copies, 0 drifted; Watching 2 met, 0 missed

## Watching

- **P4 · template leftovers-start hook · S** — applied 2026-12-12 (template cde658b): where the repo has `.claude/worktree.json` and `scripts/worktree/worktree.mjs`, the hook names its `gc` instead of `git worktree remove`. Measure: `transcripts.js` denials of `git worktree` — 2 → 0.
- **P6 · scripts/mockup · M** — applied 2026-12-12: `scripts/mockup SPEC` builds the phone mockup boards from a fresh demo (`scripts/mockup-example.mjs` rebuilds lot 2's reference board). Measure: sessions rebuilding a generator (digests) — 5 → 0.

- **P7 · docs/design.md · M** — applied 2026-12-12: one line per shipped slice, their lasting rules in « Prefill and venue imports », dated design history cut. Measure: `wc -c docs/design.md` — 146.1 KB (grown from 131.6) → 113.1 KB; target < 95 KB not met: the screens' specs are the rest.

## Open

- **P8 · user Stop hook · M** — English replies or tails to French prompts in ~11 sessions: flag a reply whose language differs from the last prompt's. Measure: sessions with an English reply to French (digests) — ~11 → 0.
- **P9 · scripts (speculative) · S** — post-deploy check done by hand in 4 sessions (`admin sync`, prod-query checks, `later-figures`, commit of the refreshed figures): one make target. Measure: sessions doing it by hand — 4 → 0.

## Declined

- **P3 · settings + CLAUDE.md · S** — `permissions.ask` for `make deploy/install/uninstall/rollback` and `scripts/admin`, plus a production rule in CLAUDE.md (`Bash(make *)` pre-approves them today). Not picked, no reason given; 2026-12-12: no unprompted production action in 82 sessions.
- **P5 · scripts/prod-mem · S** — commit it: the user deleted it instead (2026-12-12).
