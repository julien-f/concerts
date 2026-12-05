# Spare places and sought tickets in the notifications

Branch: `ticket-push` (merged with `--no-ff`).

## Problem

- Slice 17's ticket lines notify no one: a member offering spare places, or seeking a ticket, waits for someone to open the concert page ([later.md](../docs/later.md#notifications), review of 2026-12-04).
- Decided (the user, 2026-12-05): a kind of its own, **on by default** (rare and targeted); listed in « Quoi de neuf » too. Pistes « Nouveautés à l'affiche » and « Quelqu'un te rejoint » stay in later.md, opt-in, not on by default.

## Items

1. Migration `0022_ticket_push.sql`: `statuses.ticket_at TEXT` (when the ticket last changed to a non-empty value; NULL for tickets set before, which never notify, as `answered_at`); `UPDATE members SET push_kinds = push_kinds || ' tickets'` (on for every member: the kind is new, so no one declined it); column `push_kinds` default can't change without a rebuild, so `NewMember`'s INSERT sets `'added reminders tickets'` explicitly and the migration comment says the column default is no longer used. Proven by: store test that a new member has `tickets`; migration applied on `prod.db` (`scripts/prod-copy`, then `CONCERTS_DB=prod.db bin/concerts list-groups`, `sqlite3` check that every member got ` tickets` once).

2. Store writes: `SetTicket` sets `ticket_at` to `s.timestamp()` when the ticket changes to a different non-empty value (spare2 → spare3 is news; the same value re-posted is not); `SetStatus` leaves it alone. Proven by: store test on a fake clock: set, re-set same, change, clear.

3. Store read `Tickets(ctx, groupID, memberID, from, to, today, concerned bool)`: others' tickets with `ticket_at` in (from, to] on live concerts dated today or later, oldest first, as `PushEvent`s with a new `Ticket` field (`seek`, `spare1`…`spare4`) and `At = ticket_at`. With `concerned`, only those memberID is concerned by, judged on today's rows: spare places → memberID answered « Ça m'intéresse » or seeks a ticket on that concert; a ticket sought → memberID has spare places there. Proven by: store table test (interested, seeking, going without spare, spare holder, own ticket, past concert, deleted concert, ticket cleared).

4. Kind `push.KindTickets = "tickets"`, label « Places en trop et billets cherchés » (settings hint in design: only for concerts I answered), last in `push.Kinds`. `collect` fills `m.tickets` with `Tickets(…, concerned=true)`. Wording via `Describe`: « Léa a une place en trop pour Pomme », « Léa a 2 places en trop pour Pomme », « Léa cherche un billet pour Pomme ». Counted with the other news (« 2 nouveautés : … »); past `maxNamed`, « N annonces de billets ». URL: tickets count as concert tokens and as news (one concert → its card, else `?news`). Proven by: notify tests: spare to an interested member, seek to a spare holder, nothing to an uninterested one or with the kind off, merged body with an answer, count past 3, URL cases.

5. « Quoi de neuf »: `week` adds `Tickets(…, concerned=false)` (the page is pulled, not pushed: every member's tickets, as every answer is listed), worded by `Describe`; they move the bell's `data-latest`. Proven by: news HTTP test: a ticket line listed with its day heading, own ticket absent; `data-latest` follows a newer ticket.

6. Docs: `docs/design.md` (slice 24, settings kinds and hint, notification wording, « Cette semaine », data model `ticket_at`, `push_kinds` default); `docs/later.md`: drop the spare-places item, mark « Nouveautés à l'affiche » and « Quelqu'un te rejoint » as opt-in, not on by default (decided 2026-12-05); ADR 0013's list of default kinds if it reads as current. Proven by: read-through.

7. UI: `make verify-ui` (the settings get a fifth checkbox; demo tickets show in « Quoi de neuf »). Proven by: its run, page weight within budget.

## Dropped

- Part of « Toutes les réponses »: every ticket of the group to anyone with every answer, none to the rest; untargeted.
- Tied to « Rappels avant mes concerts »: the label wouldn't say it.
- Concern judged when the ticket was set: needs a snapshot; today's rows tell who still cares.
- Quoi de neuf filtered by concern: hides a spare place from a member who hadn't answered yet and may want it.
- Telling a cleared ticket (« plus de place »): noise; the card shows it.

## Open questions

- None.
