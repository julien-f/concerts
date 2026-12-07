# Short, explicit URLs in English; every old URL redirected

Branch: `english-urls` (worktree `.claude/worktrees/english-urls`, from `main` e211724). Slice **41** (39: `ratings-notifications`, 40: `venue-data`, both unmerged).

## Problem

Asked 2026-12-07 (`docs/later.md`, « Nicer URLs, in English »): URLs short and explicit, in English so they stay stable once the interface is translated. Today two of the group page's three views are query flags with French names (`?mine=1`, `?affiche=1`, `&salle=`, `&nouveau=1`), and the demo's catalogue is `/catalogue`, `/catalogue/erreur`.

Criteria: short; explicit (a view is a path, a filter a query parameter); English; every URL already out keeps working (group links in WhatsApp, home-screen apps, notifications already shown, calendar subscriptions); least churn.

Chosen with the user (2026-12-07): views as paths, `listings` for « À l'affiche ».

| Before | After |
|---|---|
| `/g/S` | `/g/S` (« Notre liste », unchanged) |
| `/g/S?mine=1` | `/g/S/mine` |
| `/g/S?affiche=1` | `/g/S/listings` |
| `…?affiche=1&salle=X` | `…/listings?venue=X` |
| `…?affiche=1&nouveau=1` | `…/listings?new=1` |
| `/catalogue`, `/catalogue/erreur` (demo) | `/catalog`, `/catalog/error` |
| form field `back=affiche`, `salle` | `back=listings`, `venue` |

Unchanged: `/g/S/concerts/{id}[/edit|/history]`, `/news`, `/push…`, `?genre=`, `?past=all`, the banners (`?added=`, `?deleted=`, `?restored=`, `?saved=`, `?reverted=`, `?agenda=new`), `/c/{token}`, `/agenda/{token}/concerts.ics`, the manifest (`start_url` stays `/g/S`), the secret ([later.md](../docs/later.md): it leaves the URL only with real accounts). Internal identifiers (Go names such as `Affiche`, `push.KindAffiche` stored in the database, file names `catalogue.*`) are not URLs: they stay.

Constraints: `inGroup` for every `/g/{secret}` handler; `newTestServer(t)`, table tests; `make fmt`, `make test`, `make lint`, `make verify-ui` before merging; each commit passes alone.

## Items

1. **ADR 0016 « URL conventions »**: paths and query names in English, whatever the interface language; a view is a path segment under its parent, a filter or a banner a query parameter; access keys (`/g/{secret}`, `/c/{token}`, feed tokens) never change shape; a published URL is never removed, only redirected with a 301 keeping every other query parameter (the fragment is kept by the browser); short one-letter prefixes (`/g`, `/c`, `/n`) stay, shared links being typed and read rarely. Linked from `CLAUDE.md`'s Conventions in one line.
   Proven by: review of the ADR; `CLAUDE.md` link resolves.

2. **Views as paths**: `GET /g/{secret}/mine` and `GET /g/{secret}/listings`, through `inGroup`, served by `home` with the view taken from the route (not the query); under `listings`, `venue=<key>` and `new=1` replace `salle` and `nouveau`. Every link built by the app uses them: `viewURL` (`internal/web/home.go:83-95`), the tabs and filters of `templates/group.html` (`:24-25`, `:35`, `:71`), `news.html:17`, `concert.html:6`, the status targets of `statuses.go` (`:300-303`, `:380-440`), the restore target `concerts.go:747`, the hidden `salle` of `partials.html:43`. Without identity, the new paths show the picker as `/g/S` does.
   Proven by: existing view tests (`affiche_test.go`, `genre_filter_test.go`, `cards_test.go`, `home_test.go`, `news_test.go`, `statuses_test.go`, `concerts_test.go`) moved to the new URLs, unchanged otherwise; a new test renders every view (list, mine, listings with venue, new and genre; past=all; news; a concert page) and fails if any `href`, `action`, `data-hx-*` or `Location` contains `affiche=`, `mine=`, `salle=` or `nouveau=` (stops a French name from coming back).

3. **Old view URLs redirect**: `GET /g/{secret}` with `mine=1` or `affiche=1` answers 301 to the new path, `salle` → `venue`, `nouveau` → `new`, every other parameter kept (`genre`, `past`, `added`, `restored`, `deleted`); `affiche=1` wins over `mine=1` as today (`home.go:189`). The form field `back=affiche` is still accepted as `listings` (pages open across the deploy), removal: a commit after one week in production.
   Proven by: table test, old URL → status and `Location`: `?mine=1`, `?mine=1&past=all&genre=rock`, `?affiche=1`, `?affiche=1&salle=mc2&genre=jazz`, `?affiche=1&nouveau=1`, `?affiche=1&mine=1`, `?mine=0` (no redirect, the list), without identity (still redirects); a status POST with `back=affiche` lands on `/listings`.

4. **Notifications**: new notifications open `/n/{group}/listings?new=1` and `/n/{group}/news` (`internal/push/notify.go:45-47`, `:336`; `push.News`); `openGroup` (`internal/web/push.go:217-238`) serves them, keeping only those, and still maps the old `?affiche=1&nouveau=1` and `?news` (notifications already shown).
   Proven by: `notify_test.go` expects the new URLs; a table test of `/n/…`: new and old forms → their `Location`; unknown suffix → the group page; no cookie → 404 page.

5. **Demo catalogue**: `/catalog`, `/catalog/error`; `catalogue.go:58` `Base`, `web.go:209-211`, the catalogue's anchors and tests, `scripts/verify-ui.mjs`, `docs/decisions/0006` and `0014` where they give the current path, `CLAUDE.md`'s Conventions line. No redirect: demo only, never published.
   Proven by: `catalogue_test.go` on the new paths; `make verify-ui` passes.

6. **Scripts and docs**: `scripts/verify-ui.mjs` and `verify-ui.sh` comment, `scripts/measure-scroll.sh` (`PAGE=listings`); `docs/design.md`: Routes table, screen headings (`:153`), slice 41 entry; `docs/later.md`: « Nicer URLs, in English » shrinks to what is left (readable concert URLs).
   Proven by: `make verify-ui` passes on every demo screen; `grep -rnE 'affiche=|mine=1|salle=|nouveau=|/catalogue' --include='*.go' --include='*.html' --include='*.mjs' --include='*.sh' --include='*.md' .` lists only the redirect code, its tests and the history in ADRs/design slices.

## Dropped

- Translating only the names (`?view=listings`): smallest change, but views stay flags; rejected by the user.
- Readable concert URLs (`/concerts/42-artist-2026-12-12`): longer, and a slice of its own; kept in `docs/later.md`.
- Spelled-out prefixes (`/group/`, `/card/`): longer links in WhatsApp for no reader; rejected by the user.
- `whats-on`, `upcoming`, `announced` for « À l'affiche »: idiom with a hyphen, ambiguous with « Notre liste », unnatural.
- Removing the secret from the URL: only with real accounts (user, 2026-12-07).

## Open questions

- Merge order with `ratings-notifications` and `venue-data`, which touch `notify.go`, `statuses.go` and tests using `?affiche=1`: whichever merges after this branch moves its new links to the new URLs (item 2's test catches any it misses).
