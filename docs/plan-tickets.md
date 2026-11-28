# Plan: seek a ticket, offer spare ones

Branch: `tickets` (slice 16, merged with `--no-ff`). This plan is committed there and deleted before the merge.

## Problem

- A member who lacks a ticket (sold-out concert, late decision) or holds spare ones has no way to say so but WhatsApp, where it scrolls away; either half alone matches nobody ([later.md](later.md)).
- Decided with the user: « Je cherche un billet » with any answer (« Ça m'intéresse » or « J'y vais »: « J'y vais » no longer implies holding one); « J'ai N places en trop », N from 1 to 4, with « J'y vais » only; on every concert, sold out or not; lines on cards and the concert page, buttons on the concert page only.

## Items

1. **Storage**: migration `0017_status_ticket.sql`: `ALTER TABLE statuses ADD COLUMN ticket TEXT CHECK (ticket IS NULL OR ticket = 'seek' OR (status = 'going' AND ticket IN ('spare1', 'spare2', 'spare3', 'spare4')))` (one column: seeking and spare places exclude each other; tied to the row, so clearing the answer, deleting the member or purging the concert takes it along, as the rating). `store.Status` gains `Ticket string`; constants `Seek`, `Spare1`…`Spare4`. `SetStatus`'s upsert keeps the ticket unless it is a spare one and the new status is not `going` (`ticket = CASE WHEN excluded.status = 'going' OR ticket = 'seek' THEN ticket END`). New `SetTicket(ctx, groupID, concertID, memberID, ticket, today)`: `UPDATE statuses SET ticket = nullif(?, '')` where the row exists, the concert is live, of the group, dated today or later, the member of the group, and (`ticket` is `seek` or "" or `status = 'going'`); no row → new `ErrNoTicket`; the CHECK refuses an unknown value, which web validates first.
   - A concert moved to the past keeps its tickets stored; past blocks ignore them (as an upcoming one ignores a rating).
   Proven by: `TestTickets` in `internal/store/statuses_test.go`: seek with interested and with going; spare1–4 with going; spare with interested, no status, past concert (yesterday; today accepted), deleted concert, other group's concert or member → `ErrNoTicket`; "" clears, twice is nil; going→interested drops a spare, keeps a seek; interested→going keeps a seek; status cleared → row and ticket gone; rating unaffected by a ticket write and vice versa. `TestMigrateTicket`: migrate to 0016, insert rows (one rated), apply 0017, `Ticket == ""`, rating kept.
2. **Route** `POST …/concerts/{id}/ticket` (`internal/web/web.go`, `requireMe`): field `ticket` (empty clears), unknown → 400; `ErrNoTicket` → 422 plain text « Pour chercher un billet, il faut avoir répondu ; pour des places en trop, “J'y vais”. » without JS; under htmx, 200 with the fresh block and the message as a focused note, as a refused rating. Success: htmx → the status block; no JS → 303 to the concert page (the buttons are only there). `setRating` and the new handler share one function parameterised by field, valid values, store call, refusal error and message, and no-JS target (they differ in nothing else).
   Proven by: `internal/web/tickets_test.go` (`newTestServer`): no-JS POST → 303 to `/g/…/concerts/<id>`, then the page shows the line and the pressed button; htmx → fragment with `name="ticket" value="" aria-pressed="true"` and `data-hx-post` ending `/ticket`; refusal table: unknown 400, spare while interested 422, no answer 422, past 422, anonymous → picker, other group 404, deleted 404, cross-site 403; htmx refusal: 200, note with `autofocus`. Existing `ratings_test.go` passes unchanged.
3. **Status block** (`newStatusBlock`): upcoming only. Lines, after the status lines: « Cherche un billet : Léa » / « Cherchent un billet : Léa, Sam », then « Place en trop : Marc » when the total is 1, else « Places en trop : Marc (2), Zoé » (« (N) » from 2); on cards, « À l'affiche » and the concert page alike (the block is shared). Buttons, with `back == "concert"` and me having answered: a form « Billet pour <Artiste> » with « Je cherche un billet »; if I go, a second form « Places en trop pour <Artiste> » with buttons « 1 »…« 4 », each named « 1 place en trop »… (`aria-label`, containing the visible text); both post `ticket`, so pressing one replaces the other; the pressed one posts "". `statusButton` and `statusLine` gain `Icon` (spare1–4 share `i-spare`; others keep their value) and `statusButton` an optional `Name` for the `aria-label`; ids stay `c<id>-<value>`.
   Proven by: `tickets_test.go` table on blocks: lines one and several names, singular and plural spare label, counts; no ticket line nor button on a past concert; no buttons on the card or for an unanswered member or anonymous visitor; spare buttons only when going.
4. **Templates, icons, CSS**: `partials.html`'s button and line use `Icon` and the optional `aria-label`; two sprite symbols, `i-seek` and `i-spare` (Lucide `search` and `ticket`, the style of the existing ones); the spare form lays its four buttons on one row beside its label on the concert page.
   Proven by: `make verify-ui` (axe, vnu, no overflow at 320 px and 768 px); screenshots at 320 px of the concert page with both forms and of a card with both lines; page weight before/after.
5. **Demo and verify-ui**: demo: Sam seeks a ticket on an upcoming concert, Marc has 2 spare on one he goes to; Léa (verify-ui's identity) goes to an upcoming concert, so her spare buttons show. `verify-ui.mjs`: a `ticket-htmx` screen on that concert page clicks `#c<id>-spare2`, waits for `aria-pressed="true"`, checks focus stayed and a `.who` reads « Places en trop ».
   Proven by: `make verify-ui` passing with that screen; existing screens unchanged.
6. **Docs**: `design.md`: concert-page and main-card mockups, data model (`ticket`), routes table (`/ticket`), edge cases (status change drops a spare ticket, keeps a seek; a concert moved to the past hides them), icon list, slice 16; `later.md` loses the ticket section.
   Proven by: read-through against the code; `make check`.

## Dropped

- Two columns (`seek` flag, `spare` count): allows both at once, which means nothing.
- A count field (`<select>` or number input): a fifth control type on the page; four buttons follow the existing pattern and need no JS.
- Buttons on cards: the user chose the concert page; lines alone make the match visible in the list.
- Restricting « Je cherche » to sold-out concerts: « Complet » is rarely ticked on concerts added by hand.
- Ticket lines on the public card: it shows no names.

## Open questions

- None.
