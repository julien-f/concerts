# 0021: What a venue says of a concert it announced

Status: accepted (2027-01-02). Supersedes « a cancelled concert stays until a member deletes it » of [ADR 0011](0011-venue-imports.md).

## Context

- An import cancelled, postponed or gone from its venue's site stayed shown as if it took place (2027-01-02: 6 upcoming ones missing from their listing, 3 of them still announced on their own page).

## Decision

- An import carries at most one notice, shown as a tag: « Annulé », « Reporté », « Plus annoncé par la salle ». It stays where it is, with its answers; only a member deletes it.
- **Set by the listing**: « ANNULÉ » or « REPORTÉ » before or after the title, which leaves it. One first listed as cancelled is not imported. An import a member edited gets it while it keeps the venue's date.
- **Gone**: missing from a listing read whole, and its page answers 404 or 410, or gives dates without the one the venue last gave (`event_pages`). Any other answer tells nothing. 5 pages per venue and run, the least recently checked first.
- **Cleared** by the next listing that has the event without the word. Postponed with a new date keeps its tag, without « vérifie la date ».
- **Same concert, other id**: one missing row and one new event matching each other alone (same bill and day; for RPO the same show) are one: the row takes the id, so its answers stay.
- **Asked**: nothing of a cancelled concert (reminders, « Tu y vas ? », ratings), nor how one was that was postponed without a new date.
- **Told**, to those who answered, in the 10:00 run ([ADR 0019](0019-notifications-act-or-inform.md)): cancelled and postponed, and a cancellation withdrawn to those told of it. « Plus annoncé » is not.
- **A listing under half of its last good size**, from 10 events, is an alert ([ADR 0018](0018-source-alerts-by-push.md), `shrunk`) and has no page checked: a broken parser must not call concerts gone. The new size is accepted 7 days after the first such listing: an outage before it does not count.

## Rejected

- Hiding or deleting the concert: people going would see it vanish without a word.
- Missing from the listing as proof enough: wrong for half of those seen.
- Notifying « Plus annoncé »: a guess from a page, where the other two are the venue's words.

## Consequences

- A concert added by hand is the members': its venue's cancellation is not seen on it.
- A venue removing a cancelled event gives « Plus annoncé », never « Annulé ».
- An event whose page has no readable date, or is off the venue's site, is never called gone.
