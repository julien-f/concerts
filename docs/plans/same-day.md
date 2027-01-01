# Same-day outings

Branch: `same-day`. Slice 59. Multi-commit: merged with `--no-ff`.

**Problem.** The owner answered two outings on one day, in two of their groups (production, 2027-02-13: 20:00 « Ça m'intéresse », 23:00 « J'y vais »), and nothing showed it. It is the only such pair in production; 2 of 11 accounts are in several groups.

**Result.** Above the answer buttons of an upcoming outing, a framed line only I see: « **Même jour :** <u>Karaoké</u>, 21 h (Les collègues), ça t'intéresse ». Look picked by the owner on mockups (variant 2 « Encadrée »: grey fill, accent rule on the left, as `.warning`).

Rules, approved by the owner:
- Shown when I answered both outings, or when I haven't answered this one and answer « J'y vais » to the other.
- Every group of my account, this one included; the group is named only when it is another.
- Upcoming outings only. The same event in two groups is not a conflict.
- Worded « Même jour », not « conflit »: 20:00 then 23:00 may work, and no end time is known.

## Items

1. Store: `AccountAnswers(ctx, accountID, today)`, one query over members → live concerts dated today or later → answers, by date, time (none first), id; each row: group id and name, concert id, token, artist, date, time, status. Driven from `members`, so `concerts_group_date` and the primary key of `statuses` serve it; no migration. Proven by: a store test (another account's answer, a deleted concert and a past one left out; two groups returned), since a leak of another member's answers is the costly failure; `EXPLAIN QUERY PLAN` on `prod.db` without a scan of `statuses`.
2. Web: `resolve` (`internal/web/identity.go`) loads them into `groupRequest` beside `HasAffiche`, so each view, `/c/<token>` and every htmx fragment have them with no change to `newStatusBlock`'s callers; `newStatusBlock` (`internal/web/statuses.go`) fills `statusBlock.SameDay` for a member on an upcoming outing, from the rules above. My answer to the outing itself comes from `statuses`, never from this list, which `setStatus` read before writing. The same event is recognised by `sameBill` (`internal/store/imports.go`), exported: name equal, or followed by a separator; only between two groups, as two sessions of one show in one group are a real pair (F2). The listed outings are collapsed the same way, « tu y vas » kept first, then this group's (F1, U4). « Quoi de neuf » passes a concert without its date (`internal/web/news.go:64`): add it. Proven by: an HTTP test over two groups of one account (shown on both sides; unanswered with « J'y vais » elsewhere shown, with « Ça m'intéresse » elsewhere not; same bill in two groups not, nor listed twice; two sessions in one group shown; no time, no stray comma; `/news`; the htmx answer shows it, clearing removes it) (F3, F4, U6).
3. Template and style: a `sameDay` block in the `statuses` partial, between the names and the buttons, each outing linked to `/c/<token>`; several are separated by « ; ». Class `.same-day`, above the card-wide link as `.note` is, 24 px lines for the link's target. Look: `--hover` fill, accent rule on the left only, `--text-sm`, ink underlined links (U3). After an answer, not a clearing, the status region says it too (`statusBlock.Said`): answer, note, same day, then push.js's offer (U1, U7). `verify-ui.mjs:1572` exempts the link, in text, from 44 px (U2). Sample on `/catalog`. Proven by: `make verify-ui` and a look at the catalogue's sample, light and dark.
4. Demo: Léa's colleagues get an outing the day of « Fontaines D.C. », answered « J'y vais » by their Léa; ids of the first group unchanged. Proven by: `make verify-ui` still green , its `status-htmx` check (line 724) expecting the line in the status region, and its `group` screen that the link takes its tap (U1, U7).
5. Docs: `docs/design.md` (slice 59; the card's and page's description; threat model, « Other groups »: a page of group A now shows my answers in B, in my browser only, and a screenshot carries them; without B's group cookie the link opens the public card, accepted since it exposes no secret (F5, U5)), `docs/later.md` (« Several groups per person »: what this covers, and that its « never a fuzzy match » is about writing an answer, not display). Proven by: reading the diff.

## Dropped

- « Tous mes concerts » page: one has to think of opening it; stays in `docs/later.md`.
- A notification: it would come after the answer, the line shows at once.
- Comparing hours: no end time is known.
- Matching the same event by `(source, source_id)`: needs the id on every `Concert`, and misses hand-typed duplicates.
- Refreshing the other cards of the page after an answer: they catch up at the next load.
- Looks 1 (muted line, easily missed) and 3 (accent tag, reads as « Nouvelle »).

## Open questions

None.

## Pace

One group: every item touches the same few files.
