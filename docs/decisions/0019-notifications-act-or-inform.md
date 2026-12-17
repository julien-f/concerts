# 0019: Notifications split into what to do and what to know

Status: proposed (2026-12-17), high-level spec to rework before a slice; open questions at the end. Would amend [ADR 0013](0013-web-push.md) and replace the kinds of [design.md](../design.md) (« Notifications sur cet appareil »).

## Context

- Aims: notifications that are practical and never a bother (nothing the member doesn't care about), configured simply (few options); breaking compatibility is fine.
- Today: 8 checkboxes (`added`, `answers`, `joins`, `affiche`, `reminders`, `after`, `tickets`, `night`). They mix what asks the member to act (a reminder, spare places) with plain news (an answer), so turning noise down can cut what mattered; `joins` is a subset of `answers`; `after` serves the app (ratings), not the member.
- Production (2026-12-17): 3 members of 16 subscribed; 2 kept the defaults (`added reminders tickets`), 1 has `added answers reminders tickets night`; nobody turned on `joins`, `after` or `affiche`. Group 1 follows 7 venues: 229 imports in 30 days, about 7 a day.

## Decision

### À faire: always sent, no setting

What asks the member to act, sent whenever notifications are on (who wants none of it wants no notifications):

- The day before a concert I go to: the reminder, at 10:00.
- 7 days before a concert I'm interested in: « Tu y vas ? », so tickets are bought in time, at 10:00.
- Spare places on a concert I'm interested in: at once (the most urgent).
- New: a concert I go to whose date or venue changed, or that was deleted: at once.

### Pour info: a rhythm per kind

Each kind of news gets « Non », « Résumé » or « Tout de suite »:

| Line | Covers | Choices | New member's default |
|---|---|---|---|
| Sorties ajoutées à notre liste | added by hand, an import's first answer | Non, Résumé, Tout de suite | Tout de suite (discovery, tickets in time) |
| Quelqu'un me rejoint | others' answers on a concert I go to or added | Non, Résumé, Tout de suite | Résumé |
| Les autres réponses du groupe | every other answer | Non, Résumé, Tout de suite | Résumé |
| Nouveautés des salles suivies | new imports; shown only when the group follows a venue | Non, Résumé | Résumé |

- Ordered from most useful to chattiest; one pattern understood once. The likely wish, « additions now, chatter in the digest », can be said, which one rhythm for all could not.
- Venues get no « Tout de suite »: about 7 a day, never urgent; the only setting that would make the phone a feed.
- **Résumé**: one notification a day at 10:00, merged with the 10:00 « À faire » reminders, so an ordinary day brings one notification; it is « Cette semaine » of « Quoi de neuf » cut to the day, and a tap opens « Quoi de neuf ». Venues fit one line there (« 5 nouvelles sorties à l'affiche »). Cost: news of 11:00 waits for the next day.

### Removed

- « Aussi la nuit »: quiet hours 22:00–08:00 for everyone; the operator's alerts still go at night ([ADR 0018](0018-source-alerts-by-push.md)).
- « Le lendemain, pour donner mon avis » (« Alors, Pomme hier ? »): an action for the app, not the member; asked in the app instead (see open questions).
- The 8 kinds and their labels; « Me prévenir pour » becomes « À faire » (a sentence, no control) and « Pour info » (the 4 lines).

### Kept

- One notification per run merging its events, tap destinations, the test « M'envoyer un essai », « Désactiver », the offer after « J'y vais » (its text follows the new names).

### Migration

- Each kind checked today gives « Tout de suite » on its line (`added` → additions; `answers` → both answer lines; `joins` → « Quelqu'un me rejoint »), `affiche` gives « Résumé »; unchecked lines give « Non ». `reminders`, `tickets`, `after` and `night` are dropped. The 3 subscribed members lose nothing but `night`.

## Open questions

- « Alors, Pomme hier ? »: out of push, or kept in « À faire »? Out lowers the rating rate `scripts/later-figures` measures; check first whether the app already asks for yesterday's rating.
- Venues in « Résumé » by default reverses the decision of 2026-12-05 (« Nouveautés à l'affiche » not on by default, [later.md](../later.md#notifications)); « Non » keeps it.
- Digest at 10:00 (one notification a day) or 18:00 (fresher, two a day)?
- « Quelqu'un me rejoint »: « J'y vais » only (« Léa te rejoint à Pomme »), or « Ça m'intéresse » too, as `joins` does today?
- « À faire » with no setting at all, or a way to turn one of its kinds off?

## Consequences

- Fewer controls (one sentence and 4 lines instead of 8 checkboxes); what asks to act can no longer be cut by mistake.
- Code: `joins`, `after` (with `members.after_on`) and `night` go; a digest path is added, scheduled like the reminders; a concert's date, venue or deletion becomes an event (today none is).
- A new migration turns `members.push_kinds` into the 4 lines' rhythms; applied to `prod.db` before merging.
