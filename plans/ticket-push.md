# Spare places and sought tickets in the notifications

Branch: `ticket-push` (merged with `--no-ff`).

## Problem

- Slice 17's ticket lines notify no one: a member offering spare places, or seeking a ticket, waits for someone to open the concert page ([later.md](../docs/later.md#notifications), review of 2026-12-04).
- Decided (the user, 2026-12-05): a kind of its own, **on by default** (rare and targeted); listed in « Quoi de neuf » too. « Nouveautés à l'affiche » and « Quelqu'un te rejoint » stay in later.md, opt-in, not on by default.

## Items

1. Migration `0022_ticket_push.sql`: `statuses.ticket_at TEXT` (when the ticket last became news; NULL for tickets set before, which never notify, as `answered_at`); `UPDATE members SET push_kinds = push_kinds || ' tickets' WHERE push_kinds <> ''` (on for every member, except one who unticked every kind: they chose silence [S5, U7, P9]). Column `push_kinds`'s default can't change without a rebuild, so `NewMember`'s INSERT (internal/store/members.go:54) sets `'added reminders tickets'` and the migration comment says the column default is no longer used; fixtures inserting members by hand (members_test.go:86,89) keep the old default, harmless [S6]. Proven by: store test that a new member has `tickets`; migration applied on `prod.db` (`scripts/prod-copy`, then `CONCERTS_DB=prod.db bin/concerts list-groups`, then `sqlite3 -init /dev/null -batch` counting members with `' ' || push_kinds || ' ' LIKE '% tickets %'`, members with an empty `push_kinds` unchanged).

2. Store writes: `SetTicket` (statuses.go:122) moves `ticket_at` to `s.timestamp()` only when the new ticket is news for others: a non-empty value where there was none, `seek` where there were spare places, spare places where there was `seek`, or more spare places than before [U1]. A lower count, the same value or a clear leave it alone (spare2 → spare1 is a place given away). In SQL, NULL-safe, the old value read in SET [S1]: `ticket_at = CASE WHEN nullif(?5, '') IS NOT NULL AND (ticket IS NULL OR ticket IS NOT ?5 AND (ticket = 'seek' OR ?5 = 'seek' OR ?5 > ticket)) THEN ?6 ELSE ticket_at END` (`spare1` < … < `spare4` compare as text). `SetStatus` leaves it alone; spare places it drops leave a stale `ticket_at`, ignored since `Tickets` reads only non-NULL tickets [S3]. Proven by: store test on a fake clock: first ticket on a row with ticket NULL; same value re-posted; spare1 → spare3 (moves); spare3 → spare1 (stays); seek ↔ spare (moves); clear (stays); clear then re-post (moves); spare refused for a non-going member (stays) [S8].

3. Store read `Tickets(ctx, groupID, memberID, from, to, today, concerned bool)`: others' non-NULL tickets with `ticket_at` in (from, to] on live concerts dated today or later, oldest first. `PushEvent` gains `Ticket` (`seek`, `spare1`…`spare4`, "" for other events); `pushEventFields` scans it, `Added`, `answers` and `Answered` select `''` for it, and `Tickets` selects `s.status` and `s.ticket`; the `PushEvent` doc says a non-empty `Ticket` makes it a ticket event [S2]. With `concerned`, only those memberID is concerned by, judged on today's rows through a correlated `EXISTS` on the primary key `statuses (concert_id, member_id)` [S7]: spare places → memberID answered « Ça m'intéresse » or seeks a ticket on that concert; a ticket sought → memberID has spare places there. Proven by: store table test: interested, seeking, going without spare (nothing), spare holder, own ticket, past concert, concert dated today (included), deleted concert, ticket cleared, spare places dropped by going → interested, member removed, `ticket_at` NULL, `ticket_at` = from (excluded) and = to (included), `concerned=false` returning unconcerned members' tickets [S8, P4].

4. Kind `push.KindTickets = "tickets"`, label « Places en trop et billets cherchés », last in `push.Kinds`. `collect` fills `m.tickets` with `Tickets(…, concerned=true)`. `empty()` (notify.go:235) and the « N nouveautés » total (notify.go:281) count `len(m.tickets)` [P1]. `Describe` (notify.go:327) checks `Ticket` before `Status` [P2]: « Léa a une place en trop pour Pomme », « Léa a 2 places en trop pour Pomme » (up to 4, as the card), « Léa cherche un billet pour Pomme ». In the body, ticket lines come first among the news, right after the reminders (the rarest and most actionable, kept on a lock screen's first lines) [U4], each named, without `maxNamed`'s count (rare and targeted; the body's byte cap still holds) [U5]. URL: ticket tokens join the token loop (notify.go:307) and `len(m.tickets) > 0` joins the `?news` case (notify.go:320) [P3]. Proven by: notify tests: spare to an interested member, seek to a spare holder; nothing to an uninterested member, with the kind off (every other kind on), for an own ticket or a ticket cleared before the run; tickets only (one concert → `/c/<token>`, two → `/n/1?news`); tickets plus affiche → `?news`; a ticket and a reminder on one concert → the card; merged body with an answer, ticket first, total counting it, `nnbsp` before « : »; quiet hours hold it; an event within `lag` waits for the next run; a Retry resends it; `Describe` for seek, spare1, spare2, spare4 [P2, P4].

5. « Quoi de neuf »: `week` (news.go:96) adds `Tickets(…, concerned=false)` (the page is pulled, not pushed: every member's tickets, as every answer is listed), concatenated `added, answers, tickets` so that after the reverse a ticket comes before an answer of the same second on one concert [P6]; worded by `Describe`; they move the bell's `data-latest`. `week` also runs on each main-screen load (home.go:205): one more query there, as `Answers`. Proven by: news HTTP test: a ticket line listed under its day heading; own ticket absent; only my own ticket → « Rien de neuf cette semaine. »; `data-latest` follows a newer ticket [P6].

6. Docs: `docs/design.md`: slice 24; the kinds list (line 183) with the fifth kind and its rule (« places en trop si ça m'intéresse ou si je cherche un billet ; billets cherchés si j'ai des places en trop ») [U3, P8]; notification wording and URL (line 189); « Cette semaine » (line 175); data model `ticket_at` and `push_kinds` default (lines 348–349) [S6]. `docs/later.md`: drop the spare-places item; « Nouveautés à l'affiche » and « Quelqu'un te rejoint » opt-in, not on by default (decided 2026-12-05). ADR 0013 left as history [P8]. Proven by: read-through.

7. UI: `make verify-ui`, with two new assertions in `news.check` (scripts/verify-ui.mjs:73): the demo's « Tom a 2 places en trop pour Yuksek » listed (demo.go:81-87), and `#push input[value="tickets"]` checked by default [P7]. Proven by: its run, page weight within budget.

## Dropped

- Part of « Toutes les réponses »: every ticket of the group to anyone with every answer, none to the rest; untargeted.
- Tied to « Rappels avant mes concerts »: the label wouldn't say it.
- Concern judged when the ticket was set: needs a snapshot; today's rows tell who still cares.
- « Quoi de neuf » filtered by concern: hides a spare place from a member who hadn't answered yet and may want it.
- Telling a cleared ticket or fewer spare places: noise; the card shows it [U1].
- Not re-telling a ticket cleared then set again [S4, U2, P5]: needs the last told value stored; a member who re-offers a place means it, and a double tap lands within one 15-minute run most of the time.
- A sought ticket told to members going without spare places [U open question]: they said nothing about extra places; noise.
- Settings hint text on the page: the other kinds have none; the rule lives in design.md.
- « N annonces de billets » count [U5]: unclear; ticket lines are rare enough to name each.

## Open questions

- None. Proposed separately to the user: a line in the Off state of the settings giving a reason to turn notifications on (« Active-les pour savoir quand quelqu'un a une place en trop. ») [U6].
