# CLAUDE.md

Design and threat model: [docs/design.md](docs/design.md). Later work: [docs/later.md](docs/later.md). Operations: [docs/operations.md](docs/operations.md). Decisions: [docs/decisions/](docs/decisions/).

## Stack

- Go standard library first: `net/http` (method + path-parameter routing), `html/template`, `embed`, `log/slog`.
- SQLite via `modernc.org/sqlite`, `CGO_ENABLED=0`; pragmas in the DSN (`internal/store/store.go`).
- htmx 2.0.11, vendored in `internal/web/static/`; hand-written, mobile-first CSS; no Node, no front-end build.
- Approved, deferred and rejected libraries and tools, with the slice that brings each: [ADR 0004](docs/decisions/0004-libraries-and-tools.md). Anything else needs approval.
- golangci-lint v2 and govulncheck, pinned in the `Makefile`; golangci-lint is installed into `bin/` (`.golangci.yml`).

## Structure

- `cmd/concerts/`: subcommands (`serve`, `new-group`, `backup`, `sync`, `demo`…).
- `internal/store/`: SQLite, migrations (`migrations/NNNN_*.sql`, applied at startup), hand-written SQL.
- `internal/web/`: handlers, templates (parsed at startup), static files.
- `internal/prefill/`: ticketing-page parser (fixtures in `testdata/`) and SSRF-safe client.
- `internal/agenda/`: compiled-in venue list, one parser per venue (fixtures in `testdata/`), polite fetcher and `Sync` (`concerts sync`).
- `internal/validate/`: concert validation shared by the form and the sync; Paris `Today`.
- `internal/push/`: Web Push encryption and VAPID (standard library), sending, and `Notify` (`concerts notify`).
- `deploy/`: templates of the systemd units (app, backup, sync and notify) and Caddy site (`@NAME@`, `@PROXY_USER@`, `@HOST@`: nothing server-specific), `install.sh`/`uninstall.sh`/`keys.sh` (root) with `lib.sh`, and `admin` (run on the server as the service user).
- `docs/`: design, later ideas, operations and ADRs.
- `scripts/`: dev and ops tooling (`mockup`: phone mockup boards from the demo; `admin`: runs `bin/admin` on `DEPLOY_HOST`; `prod-query`: read-only SQL on the production database; `later-figures`: the production figures `docs/later.md` cites; `prod-copy`: fresh snapshot to `prod.db`; `backup-pull`/`backup-restore`: an off-server copy, compressed, into or from `backups/` by default; all sourcing `prod-lib.sh`; `demo-phone`: the demo on a phone of the same network; `verify-ui` and `measure-scroll`, sharing `ui-lib.sh`; `measure`, `og-image` for the preview PNGs).
- No interface without a second implementation, no speculative layers.

## Conventions

- « Notre liste » and « À l'affiche » share one card template and should not drift apart: check a change to one (answers, banners, past handling, filters) against the other.
- Time comes from an injected clock (`now func() time.Time`), never `time.Now()` in `internal/`.
- The group secret never reaches logs or the database (only its SHA-256); request logs record the matched route pattern, never the raw path.
- URLs: English paths and query names, a view is a path, a published URL or form field is redirected or still accepted, never removed ([ADR 0016](docs/decisions/0016-url-conventions.md)).
- Every `/g/{secret}` handler goes through `inGroup` (`internal/web/identity.go`), and a `/c/{token}` handler resolves the group cookie through `fromCookie`; user input goes through `parseForm` (`internal/web/form.go`) and `internal/validate`.
- Every slice's HTTP tests reuse `newTestServer(t)` (`internal/web/testserver_test.go`): temp DB, fake clock, real router, `t.Parallel()`; table tests for several cases.
- One vertical slice per branch (slices in `docs/design.md`), with its migration, handlers, tests and an update of `docs/design.md`; a one-commit branch is rebased and fast-forwarded, a longer one merged with `--no-ff` (decided 2026-12-12).
- New schema change = new migration file; never edit a committed one. Before merging it, apply it to real data: `scripts/prod-copy`, then `CONCERTS_DB=prod.db bin/concerts list-groups` (any subcommand migrates), and check the rows it rewrites with `sqlite3 prod.db`.
- A bug or limit seen in production: look at the data (`scripts/prod-query`) and `scripts/admin logs week` before guessing; reproduce on `prod.db` ([operations](docs/operations.md#admin-commands)).
- Templates link static files with `{{static "name"}}`, which returns a content-hashed URL served with `Cache-Control: immutable`.
- Colours follow [docs/colours.md](docs/colours.md) (OKLCH, one accent, even surface steps).
- Styles use the names in `:root`; a literal needs `/* literal: why */` (`TestStyleLiterals`). A new component gets a `/* Component: .x */` section and a sample on `/catalog` (`make demo`).
- htmx attributes are written `data-hx-*` (valid HTML for vnu); every htmx form also works as a plain POST with a 303. Shared fragments live in `templates/partials.html`.

## Commands

- `make fmt` after editing Go files. `make run`, `make test` (every test with `-race`), `make lint`, `make vuln` (needs network), `make check` (lint + vuln + test; the pre-commit hook runs lint + tests, without `-race` on a branch since `land` runs `make check`, with it on `main`; + vuln when `go.mod`/`go.sum` are staged; nothing when only Markdown changed (`scripts/code-changed`, also for `land`); `make deploy` runs vuln), `make build`.
- CI (`.github/workflows/check.yml`) only reruns `make check`: the repository's quality never depends on it. A new check goes into `make check` or the pre-commit hook first, never into CI alone.
- While iterating: `go test -run TestName ./internal/web`, or `go test ./...` (10 s), without `-race`; the pre-commit hook runs them all, so no separate run before a commit. Code with goroutines or shared state: `make test` too (`-race`, 45 s), else a race shows only at `land`.
- Landing a finished branch, from any checkout: `node scripts/worktree/worktree.mjs land <branch> [-m why]` (rebases, runs `make check`, fast-forwards one commit or makes a merge commit, prints the undo; Bash timeout 300000); `node scripts/worktree/worktree.mjs gc` then removes merged worktrees and branches. Config and what may be deleted with a worktree: `.claude/worktree.json` (the scripts in `scripts/worktree/` are copies, updated by their source's `adopt.sh`, never edited here).
- `make demo`: fresh `demo.db` with sample data, then serves it (`concerts serve-demo`: the demo's ticketing pages are answered offline). `make verify-ui`: axe-core and vnu on every demo screen, the contrast of colours axe cannot see (stub fills, member tones, pressed borders), plus the weight of the group page and the longest views (`?past=all`, `/listings`); run before merging a UI change ([ADR 0006](docs/decisions/0006-scripted-ui-verification.md)). While iterating: `make verify-ui ONLY="help group"`, axe and screenshots on those screens alone (names in `scripts/verify-ui.mjs`). `make shots-diff [REF=main]`: `verify-ui`, then the screens that look different from REF, cropped before | after in `shots/diff/` (`overview.png`: all of them); look there rather than taking screenshots by hand. `make measure-scroll [REF=main] [PAGE=listings]`: scroll fps of `style.css` at `REF` vs the working tree, on « Notre liste » or « À l'affiche », on a phone on the same network; for CSS that may be costly to paint (masks, shadows, filters); it applies both stylesheets to the working tree's markup, so it compares nothing once the markup drops classes the old CSS styled. `scripts/mockup SPEC [OUT]`: phone mockup boards (design batches) from a fresh demo, one `.dc.html` and a PNG per variant in `shots/mockup/`; copy `scripts/mockup-example.mjs` for a new batch instead of writing a generator. `make measure`: Go lines, binary size and `make check` duration, for a merge commit's body.

## Pitfalls

- `verify-ui` times out waiting for a swap that never came: `page.click("text=…")` is not strict and silently clicks the first match (e.g. a hint containing the button's word). Target the element: `button:has-text("…")`, `#id`.

- `sqlite3` in a script reads an unexpected value (« SELECT … » echoed, a box table): `~/.sqliterc` applies to scripts too; pass `-init /dev/null -batch -noheader -list`, as `db_sql` in `scripts/prod-lib.sh` does.

- A heading inside `<summary>` is not announced as a heading (the summary's button role hides it), and neither axe nor vnu flags it: keep headings outside `<summary>`.

- A plain `go test -race` run takes 1 s longer than its tests: every `-race` binary sleeps 1 s at exit (`atexit_sleep_ms`) so goroutines still running can report races. `make test` and the children in `backup_fail_test.go` and `cmd/concerts/main_test.go` set `GORACE=atexit_sleep_ms=0`; the cost: a race in a goroutine that outlives every test goes unreported (one a test waits for is still caught).

- `make vuln` says « No vulnerabilities found » locally while CI lists standard-library ones: govulncheck v1.9.0 skips the standard library when the Go version has a suffix, as Fedora's `go1.26.11-X:nodwarf5` does. Check with `GOTOOLCHAIN=go1.26.N make vuln`; keep `go.mod`'s `go` line at a fixed release so a local build cannot fall below it.

- Test expects « Qui es-tu ? » but the body has it: French templates put U+202F (narrow no-break space) before `? : ;` and inside « »; write `\u202f` in test strings and Playwright selectors, or match the words only.

- `verify-ui` fails « check push-offer: focus is not on the offer » (before 2026-12-22, now and then: « bell still crossed out once on from the offer »): its wait returned before `push.js` was done, as `:has-text` matches hidden text too and the offer's « Notifications activées » half is in the page from the start. Wait for the element `push.js` reveals, with `:visible`.

- `curl` of an AgendaTrad page gets 403 (2026-12-17) while the app's fetch works: the site refuses curl's User-Agent. Pass the app's: `curl -A 'concerts (link preview)'`.

- A phone testing `make demo` over the LAN (`http://<ip>:8080`) gets 403 on every POST (« cross-origin »): on plain HTTP the browser sends no `Sec-Fetch-Site`, and `Referrer-Policy: no-referrer` makes it send `Origin: null`, which `http.CrossOriginProtection` refuses. Use `scripts/demo-phone start` (HTTPS through `caddy`, accept the certificate warning on the phone), then `scripts/demo-phone stop`.
