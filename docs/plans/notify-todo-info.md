# Notifications split into « À faire » and « Pour info »: plan

Branch: `notify-todo-info` (slice 53, [ADR 0019](../decisions/0019-notifications-act-or-inform.md)), merged with `--no-ff`; this file is deleted just before the merge, its decisions moving to the merge commit and `docs/design.md`.

## Problem

- 8 checkboxes (`internal/push/notify.go:21-34`, labels `internal/web/push.go:25-34`) mix what asks the member to act with plain news, so turning noise down can cut what mattered; `joins` ⊂ `answers`; `night` and `after` are settings few understand. Aims: never a bother, few options, compatibility may break.
- Production (2026-12-17): 3 members of 16 subscribed; 2 kept `added reminders tickets`, 1 has `added answers reminders tickets night`; nobody chose `joins`, `after` or `affiche`.

## Decisions (owner, 2026-12-17, one by one)

- **« À faire », always sent, no setting** (who wants none turns notifications off, or picks « Rien pour ce groupe »): the eve's reminder of a concert I go to, « Tu y vas ? » 7 days before one I'm interested in, « Alors, Pomme hier ? » the day after (all three in the 10:00 run, as today); spare places on a concert I'm interested in (at once); new: a concert I go to whose date, time or venue changed, or that was deleted, by another member (at once) or by an import (the sync runs 06:00–07:00: in the 10:00 run).
- **« Pour info »**: one rhythm for all, « Tout de suite » or « Résumé » (one notification a day at 10:00, merged with the 10:00 « À faire »), and 3 checkboxes:
  - « Sorties ajoutées à notre liste »: added by hand, an import's first answer (as `added` today);
  - « Activités sur mes sorties »: others' answers on a concert I answered « J'y vais » or « Ça m'intéresse » (not one I only added: if I created it and don't answer, I don't want news of it);
  - « Nouveautés des salles suivies »: shown only when the group follows a venue (as today), off by default, always in the 10:00 run, whatever the rhythm (~7 a day).
- **Defaults**: a new account gets « Tout de suite », additions and activities on, venues off.
- **No quiet hours**: `night` goes; who wants calm takes « Résumé » or the phone's do-not-disturb. The operator's alerts are unchanged.
- **Migration**: every existing list becomes « Tout de suite »; `added` → additions, `answers` or `joins` → activities, `affiche` → venues; `reminders`, `tickets`, `after`, `night` dropped (now « À faire »); `''` stays `''`. The 2 default members thus get no activities (their current choice kept); the `answers` member keeps answers on their own outings only.
- **Rejected**: a rhythm per line (ADR draft: finer, but 4 choices to understand); « Quelqu'un me rejoint » plus « Les autres réponses » (two lines for a nuance few set); « Alors, Pomme hier ? » out of push or digest-only (fewer ratings; digest-only never reaches « Tout de suite »); digest at 18:00 (two notifications a day); a setting in « À faire »; import changes at once (a 06:00 notification); quiet hours 22:00–08:00 for all.

## Design

- **Stored as today's kind words** (`accounts.push_kinds`, `members.own_push_kinds`, `coalesce` in `effectiveKinds`, `internal/store/members.go:25-29`), so per-account and per-group settings work unchanged: `todo` (« À faire »; absent only in `''`), `added`, `activity`, `affiche`, `digest` (« Résumé »; absent: « Tout de suite »). `''` (« Rien pour ce groupe ») sends nothing, « À faire » included. `DefaultPushKinds` = `todo added activity`.
  - `todo` is never a checkbox: `setPushKinds` (`internal/web/push.go:336`) adds it unless the scope is `none`, so a list with every box unticked still gets « À faire ». Old pages' words are still accepted (ADR 0016): `answers`, `joins` → `activity`; `reminders`, `tickets`, `after`, `night` ignored.
  - `accounts.push_kinds`'s column default (`added reminders tickets`, migration 0034) can't change without a rebuild that cascades: both `INSERT INTO accounts` (`internal/store/accounts.go:65,237`) set `DefaultPushKinds` explicitly, and 0035 says the column default is unused.
- **The rhythm in the notifier** (`push.Notify`, `internal/push/notify.go:75`), per subscription:
  - At once, from the cursor `notified_until`: spare places; members' changes; and, in « Tout de suite », additions and activities.
  - The daily run (after 10:00, once per member: `reminded_on`, `markDone` as today) also collects, over the fixed window (yesterday 10:00, today 10:00]: in « Résumé » the additions and activities; venues always; imports' changes. A fixed window needs no second cursor; switching rhythm may repeat or skip up to a day of news once, which « Quoi de neuf » still shows.
  - A digest's tap opens « Quoi de neuf » (`News`), as any merged message today.
- **Change events**: `concerts.changed_at` (TEXT) and `changed_by` (member, NULL for an import, `ON DELETE SET NULL`), set when date, time or venue changes (`UpdateConcert`, `internal/store/concerts.go:206`, a revert through it too; the sync's update, `internal/store/imports.go:140`) or on delete (`DeleteConcert`, `concerts.go:333`, which gains the member). Told to the members answering « J'y vais », not to its author: « Pomme a changé : jeu. 8 janv., 20 h, La Cigale », « Tom a supprimé Pomme »; tapping opens the concert. A restore tells nothing.
- **UI** (`news.html:29-51`): « À faire » becomes one sentence, no control (« Toujours : la veille de tes sorties, 7 jours avant celles qui t'intéressent, les places en trop, une sortie où tu vas qui change, et le lendemain pour ton avis. »); « Pour info » a checkbox « Tout regrouper dans un résumé à 10 h » (a checkbox, not two radios: each scope fieldset has its own copy, and radios of one name would share a group across the form) and the 3 checkboxes. The off text, `pushDone` and the offer after « J'y vais » follow (shown when the kinds hold `todo`).

## Items

1. **ADR 0019 rewritten as accepted** with the decisions above, ADR 0013's kinds line amended. Proven by: `make check` (doc links) and a read against this plan.
2. **Migration 0035**: `changed_at`, `changed_by` on `concerts`; every non-NULL `accounts.push_kinds` and `members.own_push_kinds` rewritten as in Migration (canonical order `todo added activity affiche`). Proven by: a store test applying migrations up to 0034 with seed lists (the default, `added answers reminders tickets night`, `joins`, `affiche` alone, `reminders` alone, `''`, NULL), then 0035, checking each result; then applied to `prod.db` (`scripts/prod-copy`, `CONCERTS_DB=prod.db bin/concerts list-groups`), the 3 subscribed members' effective kinds checked with `sqlite3`.
3. **Store**: `DefaultPushKinds`; both account inserts set it; `Activity` replaces `Joins` (`push.go:290`), `Answers` kept for « Quoi de neuf » (`internal/web/news.go:197`); `changed_at`/`changed_by` written by `UpdateConcert`, the sync and `DeleteConcert(…, memberID)`; a `Changes` query (going members, author excluded, window, by member or by import). Proven by: store tests: a new account's kinds; `Activity` covers going and interested, not a concert only added; an edit of the artist sets nothing, of the time sets `changed_at`; a sync moving a date sets it with NULL `changed_by`; a delete sets both; `Changes` excludes the author and non-going members.
4. **Notifier**: the kinds and rhythm of Design; `Night`, `KindNight`, `KindAnswers`, `KindJoins`, `KindReminders`, `KindAfter`, `KindTickets` removed; « À faire » gated by `todo`; change events in the payload, first with spare places. Proven by: `internal/push` tests: `''` sends nothing, `todo` alone sends reminders, spare places and changes; « Tout de suite » sends an answer at once, « Résumé » holds it to 10:00 and sends it once with the eve's reminder in one notification; venues only in the 10:00 run in both rhythms; a member's change at once, an import's at 10:00; a run at 23:00 sends (no quiet hours); a digest retried after a failed send is not lost (`markDone`); window boundaries (an answer at 10:00:00 sharp lands in exactly one day).
5. **Web**: labels, `pushKinds` (the digest box, 3 lines, venues shown only with a followed venue), `pushQuiet` (no `todo`), `pushDone`, `setPushKinds` (adds `todo`, maps old words), the offer's condition, `DeleteConcert`'s member, templates and `push.js` (`data-quiet`). Proven by: `newTestServer` table tests: a POST with the box unticked everywhere stores `todo`; `scope=none` stores `''`; an old form with `reminders answers night` stores `todo activity`; an unknown word 400; the offer shown for `todo`, not for `''`; `make verify-ui`, `make shots-diff`.
6. **Demo, scripts**: `cmd/concerts/demo.go:175-195` seeds the new words (one account in « Résumé » with venues); `scripts/later-figures` counts `digest`, `activity`, `affiche` instead of `after`, `joins`; `scripts/verify-ui.mjs:561-598` targets the new values. Proven by: `make verify-ui`; `scripts/later-figures` run on `prod.db`.
7. **Docs**: `docs/design.md` (offer, line 159; bell, 205; « Notifications sur cet appareil », 244-256; schema, 465 and 506; route `…/push/kinds`, 567; slice 53 in the list), `docs/later.md` (« Notifications »: the ADR 0019 item and what it settles). Proven by: `make check` and a read of each changed section against the code.

## Dropped

- A second cursor per subscription for the digest: the fixed daily window does it with no state, at the cost of one repeat or gap when switching rhythm.
- A hidden `todo` field in the form: the server adds it, so no client can forget it.
- Fake future timestamps for an import's change (so the cursor sends it at 10:00): it would lie in `changed_at`.
- Rebuilding `accounts` to change its column default: the cascade (migration 0034's note).

## Open questions

- The visible wording (« À faire » sentence, « Tout regrouper dans un résumé à 10 h », change messages): checked on `make shots-diff` by the owner before merging.
