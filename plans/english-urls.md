# Short, explicit URLs in English; every old URL redirected

Branch: `english-urls` (worktree `.claude/worktrees/english-urls`, from `main` e211724). Slice **41** (39: `ratings-notifications`, 40: `venue-data`, both unmerged).

## Problem

Asked 2026-12-07 (`docs/later.md`, « Nicer URLs, in English »): URLs short and explicit, in English so they stay stable once the interface is translated. Today two of the group page's three views are query flags with French names (`?mine=1`, `?affiche=1`, `&salle=`, `&nouveau=1`), and the demo's catalogue is `/catalogue`, `/catalogue/erreur`.

Criteria: short; explicit (a view is a path, a filter a query parameter); English; every URL already out keeps working (group links in WhatsApp, home-screen apps, notifications already shown, tabs left open, calendar subscriptions); least churn.

Chosen with the user (2026-12-07): views as paths, `listings` for « À l'affiche ».

| Before | After |
|---|---|
| `/g/S` | `/g/S` (« Notre liste », unchanged) |
| `/g/S?mine=1` | `/g/S/mine` |
| `/g/S?affiche=1` | `/g/S/listings` |
| `…?affiche=1&salle=X` | `…/listings?venue=X` |
| `…?affiche=1&nouveau=1` | `…/listings?new=1` |
| `/n/G?affiche=1&nouveau=1`, `/n/G?news` (notifications) | `/n/G/listings?new=1`, `/n/G/news` |
| `/catalogue`, `/catalogue/erreur` (demo) | `/catalog`, `/catalog/error` |
| form fields `back=affiche`, `salle` | `back=listings`, `venue` |

Unchanged: `/g/S/concerts/{id}[/edit|/history]`, `/news`, `/push…`, `?genre=`, `?past=all`, the banners (`?added=`, `?deleted=`, `?restored=`, `?saved=`, `?reverted=`, `?agenda=new`), `/c/{token}`, `/agenda/{token}/concerts.ics`, the manifest (`start_url` stays `/g/S`), the secret ([later.md](../docs/later.md): it leaves the URL only with real accounts). Internal identifiers (Go names such as `Affiche`, `push.KindAffiche` stored in the database and posted as `value="affiche"` by the push settings, file names `catalogue.*`, `verify-ui` screen names such as `affiche-venue` [U7: `shots-diff` matches screens by name]) are not URLs: they stay.

Constraints: `inGroup` for every `/g/{secret}` handler; `newTestServer(t)`, table tests; `make fmt`, `make test`, `make lint`, `make verify-ui` before merging; each commit passes alone.

## Items

1. **ADR 0016 « URL conventions »**: paths and query names in English, whatever the interface language; a view is a path segment under its parent, a filter or a banner a query parameter; access keys (`/g/{secret}`, `/c/{token}`, feed tokens) never change shape; a published URL or form field is never removed, only redirected (a URL) or still accepted (a field), every other query parameter kept (the fragment is kept by the browser); a redirect of a page under `/g/` is a 301 carrying `inGroup`'s `Cache-Control: private, no-cache`, so a browser revalidates it and a rollback strands nobody [U1, F2]; short one-letter prefixes (`/g`, `/c`, `/n`) stay, shared links being typed and read rarely. Linked from `CLAUDE.md`'s Conventions in one line.
   Proven by: review of the ADR; `CLAUDE.md` link resolves.

2. **Views as paths**: literal routes `GET /g/{secret}/mine` and `GET /g/{secret}/listings` (not a `{view}` wildcard, which would catch `GET /g/S/concerts`) [F4], through `inGroup`, served by `home` with the view taken from the route (not the query); under `listings`, `venue=<key>` and `new=1` replace `salle` and `nouveau`. Every link built by the app uses them: `viewURL` (`internal/web/home.go:83-95`), the tabs and filters of `templates/group.html` (`:24-25`, `:35`, `:71`), `news.html:17`, `concert.html:6`, the status targets of `statuses.go` (`:300-303`, `:380-440`, `:422`, `afficheURL` `:478-485`) [F6], the restore target `concerts.go:747`, the hidden `salle` of `partials.html:43` (now `venue`).
   Without identity, the new paths show the picker as `/g/S` does, its `next` the view's path (`/mine`, `/listings`; the query is dropped), and `nextPage` (`identity.go:220`) accepts `mine|listings`, so joining lands on the view opened [F1, U2].
   Proven by: existing view tests (`affiche_test.go`, `genre_filter_test.go`, `cards_test.go`, `home_test.go`, `news_test.go`, `statuses_test.go`, `concerts_test.go`) moved to the new URLs, unchanged otherwise; a picker test: GET `/g/S/listings` with no member cookie has `name="next" value="/listings"`, and POST `/me` with it gives 303 to `…/listings`; a new test renders every view (list, mine, listings with venue, new and genre; past=all; news; a concert page; a status fragment with `back=listings`) and fails if any `href`, `action`, `data-hx-*` attribute, `Location`, or form field `name="salle"` / `name="back" value="affiche"` holds `affiche=`, `mine=`, `salle=` or `nouveau=` (the push settings' `value="affiche"` is a kind, not matched) [U5, F7].

3. **Old view URLs redirect**: on the bare `GET /g/{secret}` route only, inside `inGroup` (an unknown secret stays a 404), `mine=1` or `affiche=1` answers `http.Redirect` 301 (never `seeOther`, which answers htmx with `HX-Redirect`) to `gr.Base` + the new path + `url.Values.Encode()`: `salle` → `venue` (dropped when empty), `nouveau` → `new`, `affiche` and `mine` dropped, every other parameter kept (`genre`, `past`, `added`, `restored`, `deleted`); `affiche=1` wins over `mine=1` as today (`home.go:189`) [F2]. The form fields `back=affiche` and `salle` stay accepted as `listings` and `venue` (`venue` read first), with no removal: tabs and home-screen apps come back from the background weeks later, and the ADR never removes a published field [U3, F5].
   Proven by: table test, old URL → status, `Location` and `Cache-Control`: `?mine=1`, `?mine=1&past=all&genre=rock`, `?affiche=1`, `?affiche=1&salle=mc2&genre=jazz`, `?affiche=1&salle=`, `?affiche=1&nouveau=1`, `?affiche=1&mine=1`, `?affiche=0&mine=1` (→ `/mine`), `?affiche=1&past=all` (`past` kept, ignored by listings as today), `?mine=0` (200, the list), without identity (still 301), an unknown secret with `?affiche=1` (404), HEAD (301), `/g/S/listings?affiche=1&mine=1` (200, no loop) [F2, F7, U-proofs]; status POSTs with `back=affiche&salle=mc2` and with `back=listings&venue=mc2` both land on `…/listings?venue=mc2#c<id>`.

4. **Notifications**: new notifications open `/n/{group}/listings?new=1` and `/n/{group}/news` (`internal/push/notify.go:45-51`, `:336`), literal routes beside `GET /n/{group}` (`web.go:178`) served by `openGroup` (`internal/web/push.go:217-238`), which keeps only `new=1` on listings; `/n/{group}` still maps the old `?affiche=1&nouveau=1` (now its own literal, no longer `push.NewAtVenues`) and `?news` straight to the new URLs, never through a second redirect [U4, F3].
   Proven by: `notify_test.go` expects the new URLs; a table test of `/n/…`: new and old forms → their exact final `Location`; `/n/1/foo` → 404 page (the `GET /` catch-all); no cookie → 404 page [F3].

5. **Demo catalogue**: `/catalog`, `/catalog/error`; `catalogue.go:58` `Base`, `web.go:209-211`, the catalogue's anchors and tests, `scripts/verify-ui.mjs`, `docs/decisions/0006` and `0014` where they give the current path, `CLAUDE.md`'s Conventions line. No redirect: demo only, never published.
   Proven by: `catalogue_test.go` on the new paths, and `/catalogue` now the 404 page [U-proofs]; `make verify-ui` passes.

6. **Scripts and docs**: `scripts/verify-ui.mjs` (its 8 `?affiche=1`/`?mine=1` gotos, `:603-913`, screen names kept) and `verify-ui.sh:7` comment; `scripts/measure-scroll.sh:3,10-11` (`PAGE=listings`); `CLAUDE.md`'s `verify-ui` and `measure-scroll` lines; `docs/design.md`: screen headings `:70`, `:153`, prose `:178-182`, `:222`, `:285`, the Routes table (`:495`, `:511`, `:513`, `:522`, the `/n` and catalogue rows), slice 41 entry [F6, U6]; `docs/later.md`: « Nicer URLs, in English » shrinks to what is left (readable concert URLs).
   Proven by: `make verify-ui` passes on every demo screen; `grep -rnE 'affiche=|mine=1|salle=|nouveau=|PAGE=affiche|/catalogue' --include='*.go' --include='*.html' --include='*.mjs' --include='*.sh' --include='*.md' .` lists only the redirect and old-field code, their tests, and history (ADRs' context, earlier slices).

## Dropped

- Translating only the names (`?view=listings`): smallest change, but views stay flags; rejected by the user.
- Readable concert URLs (`/concerts/42-artist-2026-12-12`): longer, and a slice of its own; kept in `docs/later.md`.
- Spelled-out prefixes (`/group/`, `/card/`): longer links in WhatsApp for no reader; rejected by the user.
- `whats-on`, `upcoming`, `announced` for « À l'affiche »: idiom with a hyphen, ambiguous with « Notre liste », unnatural.
- Removing the secret from the URL: only with real accounts (user, 2026-12-07).
- 303 + `no-store` for the old view URLs [U1]: the 301 with `private, no-cache` is revalidated as well, so it is as safe for a rollback and says « moved for good » [F2].
- Accepting the old form fields for one week only (first plan): open tabs outlive a week [U3].
- `PAGE=affiche` as an alias in `measure-scroll.sh` [U6]: a dev script, renamed with its docs.

## Open questions

- None. Merge order (both reviewers): this branch merges after `ratings-notifications` and `venue-data`, rebased on them, so the URL move is one diff; the item 2 and 6 checks then catch their links.
