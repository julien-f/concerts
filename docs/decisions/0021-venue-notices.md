# 0021: What a venue says of a concert it announced

Status: accepted (2027-01-02). Supersedes « a cancelled concert stays until a member deletes it » of [ADR 0011](0011-venue-imports.md).

## Context

- An import cancelled, postponed or gone from its venue's site stayed shown as if it took place (2027-01-02: 6 upcoming ones missing from their listing, 3 of them still announced on their own page).

## Decision

- An import carries at most one notice, shown as a tag: « Annulé », « Reporté », « Plus annoncé par la salle ». It stays where it is, with its answers; only a member deletes it.
- **Set by the listing**: « ANNULÉ » or « REPORTÉ » before or after the title, which leaves it. One first listed as cancelled is not imported. An import a member edited gets it unless that member changed its date: the row's is compared with the one the venue last gave, not the new one.
- **Gone**: missing from a listing read whole, and its page answers 404 or 410, or gives dates without the one the venue last gave (`event_pages`). Any other answer tells nothing. Only for events after today (a site may drop the day's show), in groups following the venue, and while the row keeps the date it had then: one a member corrects has no more tag.
  - 5 pages per venue and run, the least recently checked first, after the event pages: one answering 429 or 503 is the run's last request to the venue, without the venue being `down`.
- **Cleared** by the next listing that has the event without the word, at the row's date if a member edited it. Postponed with a new date keeps its tag, without « vérifie la date ».
- **Same concert, other id**: one missing row and one new event matching each other alone (same bill and day; for RPO the same show) are one: the row takes the id, so its answers stay. Not one a member edited when the date differs: the sync would not move it, so it is left to be called gone and the new date is imported.
- **Transferred**: a concert cancelled or gone at its first hall is not a duplicate of the same bill at another followed hall that day; one a member deleted still is.
- **Asked**: nothing of a cancelled concert (reminders, « Tu y vas ? », ratings), nor how one was that was postponed without a new date.
- **Told**, to those who answered, in the 10:00 run ([ADR 0019](0019-notifications-act-or-inform.md)): cancelled and postponed, and a cancellation withdrawn to those told of it. « Plus annoncé » is not. The new date given by the same sync is told once, with the notice; a later one is a move.
- **A listing under half of its last good size**, from 10 events, is an alert ([ADR 0018](0018-source-alerts-by-push.md), `shrunk`) and has no page checked: a broken parser must not call concerts gone. The new size is accepted 7 days after the first such listing: an outage before it does not count.

## Rejected

- Hiding or deleting the concert: people going would see it vanish without a word.
- Missing from the listing as proof enough: wrong for half of those seen.
- Notifying « Plus annoncé »: a guess from a page, where the other two are the venue's words.

## Consequences

- A concert added by hand is the members': its venue's cancellation is not seen on it.
- A venue removing a cancelled event gives « Plus annoncé », never « Annulé ».
- An event whose page has no readable date, or is off the venue's site, is never called gone.
