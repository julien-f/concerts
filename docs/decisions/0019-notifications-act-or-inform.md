# 0019: Notifications split into what to do and what to know

Status: accepted (2026-12-17, slice 53). Amends [ADR 0013](0013-web-push.md): the kinds and quiet hours. [ADR 0021](0021-venue-notices.md) adds the venue's cancellations and postponements to the changes told. Amended 2027-01-02 (slice 60: the operator's answers).

## Context

- Aims: never a bother, few options; breaking compatibility is fine.
- Before: 8 checkboxes (`added`, `answers`, `joins`, `affiche`, `reminders`, `after`, `tickets`, `night`) mixing what asks the member to act with plain news, so turning noise down could cut what mattered; `joins` ⊂ `answers`; `night` and `after` were settings few understood.
- Production (2026-12-17): 3 members of 16 subscribed; 2 kept `added reminders tickets`, 1 had `added answers reminders tickets night`; nobody chose `joins`, `after` or `affiche`. Group 1 follows 7 venues: about 7 imports a day.

## Decision

### « À faire »: always sent, no setting

Who wants none of it turns notifications off, or picks « Rien pour ce groupe ».

- The eve of a concert I go to; « Tu y vas ? » 7 days before one I'm interested in; « Alors, Pomme hier ? » the day after: in the daily 10:00 run.
- Spare places on a concert I'm interested in: at once.
- New: a concert I go to whose date, time or venue changed, or that a member deleted: at once when a member did it, in the 10:00 run when the sync did (it runs 06:00–07:00; imports never delete). A restore is told, at once, only to a device that was told the deletion.
- The operator's answer to my message ([ADR 0022](0022-reports-in-the-app.md)), slice 60: at once, whatever « Pour info » says, in the group it was sent from. Whoever wrote waits for it, and it comes once.

### « Pour info »: one rhythm, 3 checkboxes

- « Sorties ajoutées à notre liste »: added by hand, or an import's first answer.
- « Activités sur mes sorties »: others' answers on a concert I answered « J'y vais » or « Ça m'intéresse » (not one I only added), and a change or deletion of one I'm only interested in (I may be about to buy tickets).
- « Nouveautés des salles suivies »: shown only when the group follows a venue, off by default, always in the 10:00 run.
- « Recevoir ces infos en un seul résumé, à 10 h » (« Résumé »): one notification a day at 10:00, merged with the 10:00 « À faire »; unticked, « Tout de suite ». A digest's tap opens « Quoi de neuf ».
- A new account: « Tout de suite », additions and activities on, venues off.

### No quiet hours

- « Aussi la nuit » (`night`) goes and nothing waits for the morning: who wants calm takes « Résumé » or the phone's do-not-disturb. The operator's alerts ([ADR 0018](0018-source-alerts-by-push.md)) are unchanged.

### Stored

- As kind words, per account and per group as before: `todo` (« À faire », in every list but `''`, « Rien pour ce groupe »), `added`, `activity`, `affiche`, `digest`. `todo` has no checkbox: the server adds it unless the scope is « Rien ». Old pages' words are still accepted: `answers`, `joins` → `activity`; `reminders`, `tickets`, `after`, `night` ignored.
- The daily run covers a fixed window, (yesterday 10:00, today 10:00] Paris, done once per device (`push_subscriptions.daily_on`, replacing `members.reminded_on` and `after_on`).

### Migration

- Every list becomes « Tout de suite »: `added` → additions, `answers` or `joins` → activities, `affiche` → venues; `reminders`, `tickets`, `after`, `night` dropped (now « À faire »); `''` stays `''`. The 3 subscribers newly get « Alors, Pomme hier ? » and news at night.

## Rejected

- A rhythm per line (« Non », « Résumé », « Tout de suite »): finer, but 4 choices to understand.
- « Quelqu'un me rejoint » plus « Les autres réponses du groupe »: two lines for a nuance few set.
- « Alors, Pomme hier ? » out of push, or in the digest only: fewer ratings; digest-only never reaches « Tout de suite ».
- A digest at 18:00: two notifications a day.
- A setting in « À faire »; the sync's changes at once (a 06:00 notification); quiet hours 22:00–08:00 for all.

## Consequences

- One sentence and 4 checkboxes instead of 8; what asks to act can no longer be cut by mistake, but under « Rien ».
- Moves, deletions and restores become events (`concerts.moved_*`, `deleted_by`, `restored_*`); a deletion's notification opens the group page's banner with « Annuler la suppression ».
- Switching rhythm may repeat or skip up to a day of news once, which « Quoi de neuf » still shows; a sync delayed past 10:00 leaves its changes to the next day.
- A day whose 10:00 run never gets through before midnight (a device failing all day, the server down) loses that window, as at-once events older than 24 h are dropped; « Quoi de neuf » still shows the news.
