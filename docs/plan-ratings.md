# Plan: rate past concerts

Branch: `ratings` (slice 14, merged with `--no-ff`). This plan is committed there and deleted before the merge.

## Problem

- Members who went to a concert cannot say how it was.
- Wanted (user): three options, kept verbatim, the third a deliberate joke: « J'ai aimé », « J'ai pas aimé », « C'était ultra méga ou yé trop naze ».
- Decided with the user: only members whose status is « J'y vais » (`going`) rate; ratings show by name, on past cards (« Passés ») and the concert page, with rating buttons in both places.

## Items

1. **Storage**: migration `0015_status_rating.sql` adds nullable `statuses.rating`, `CHECK (rating IS NULL OR (status = 'going' AND rating IN ('liked', 'disliked', 'extreme')))`. `store.Status` gains `Rating string` ("" = none); `Statuses` (`internal/store/statuses.go:20`) selects `coalesce(s.rating, '')`. `SetStatus`'s upsert (`statuses.go:52`) clears the rating when the status changes (`rating = CASE WHEN status = excluded.status THEN rating END`), keeps it on a repeated `going`. New `SetRating(ctx, groupID, concertID, memberID, rating, today)`: one `UPDATE … SET rating = nullif(?, '')` limited to a `going` row of a live concert of the group dated before `today`; no row → new `ErrNotRateable`; "" clears.
   Proven by: `TestRatings` in `internal/store/statuses_test.go`: rate when going and past; `ErrNotRateable` when interested, no status, concert today or upcoming, deleted, of another group, member of another group; "" clears; going→interested clears; going→going keeps; `Statuses` returns ratings; a raw insert of an unknown value fails the CHECK.
2. **Route** `POST …/concerts/{id}/rating` (`internal/web/web.go:143`, `requireMe`): `s.concert`, `parseForm`, field `rating` (empty clears), `back` = `list`, `mine` or `concert` as `setStatus` (`internal/web/statuses.go:93`). Unknown value → 400; `ErrNotRateable` → 422 « Seuls ceux qui y sont allés peuvent noter un concert passé. »; htmx → the status block fragment; no JS → 303 to `…?past=all#c<id>`, `…?mine=1&past=all#c<id>` or the concert page.
   Proven by: `internal/web/ratings_test.go` (`newTestServer`, fake clock moved past the concert): no-JS POST → 303 with that Location, then the page shows « A aimé : Léa » and `c1-liked` pressed; htmx POST → fragment starting `<div class="statuses">`; the pressed button clears; table of rejections: unknown value 400, upcoming 422, today 422, interested 422, anonymous 303 to the picker, other group 404, deleted 404, cross-site 403.
3. **Status block** (`newStatusBlock`, `statuses.go:49`): upcoming concerts unchanged; a past concert gives a `going` me rating buttons in the same `.mine` form, parameterised (action `rating`, field `rating`, group label « Mon avis sur <Artiste> », ids `c<id>-liked`, `c<id>-disliked`, `c<id>-extreme`, `aria-pressed`, the pressed one posts ""). Lines on a past concert: rated members leave « Y va / Y vont » for their rating's line, in order « A aimé / Ont aimé », « N'a pas aimé / N'ont pas aimé », « Ultra méga ou yé trop naze », then « Y va / Y vont » for unrated, then « Intérêt ». Public card unchanged (no names there).
   Proven by: `ratings_test.go`: past card and concert page of a going member show the three buttons; an interested member and an anonymous visitor see none; an upcoming card shows status buttons only; a rated member is in the rating line and not in « Y va ».
4. **Templates, icons, CSS**: `partials.html`'s `statuses` form takes action, field and label from the block; three sprite symbols `i-liked` (thumb up), `i-disliked` (thumb down), `i-extreme` (lightning); on desktop past cards the rating group may wrap (long third label).
   Proven by: `make verify-ui` (axe, vnu, no overflow at phone and 768 px widths) and screenshots of a rated past card at both widths.
5. **Demo and verify-ui**: Sam rates Air `extreme`; Léa (verify-ui's identity) stays going and unrated, so her buttons show; verify-ui presses « J'ai aimé » on Air's card and waits for the swapped block.
   Proven by: `make verify-ui` passing with that step.
6. **Docs**: `docs/design.md` main-screen and concert-page mockups and bullets (« Past cards show names only, no buttons » becomes rating buttons for going members), data model (`rating`), routes table, edge cases (a status change clears the rating), slice 14.
   Proven by: read-through against the code; `make check` at the end (lint + vuln + test).

## Dropped

- A separate `ratings` table: a rating only exists beside a `going` row; the column drops with the status for free (clear, member deleted, concert purged).
- Rating on the concert's evening (`date <= today`): upcoming cards would carry both status and rating buttons; « past » already means the day after.
- Letting any member rate (rating implying « j'y suis allé »): the user chose « J'y vais » only.

## Open questions

- 422 or 404 for an existing concert that can't be rated (not going, not past)?
- No-JS return to a past card: `?past=all` opens the section and renders every past card, so the anchor lands; is that acceptable for a long history, or should the redirect open only the section?
- Is moving rated members out of « Y va » the clearest reading?
