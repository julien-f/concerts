# 0015: Calendar feed per member

## Context

A member wants every concert they go to or are interested in in their usual calendar (Google, Apple, Outlook, Thunderbird, Proton…), kept up to date without doing anything. « Ajouter à mon agenda » downloaded one concert's `.ics`: a copy that never updates, and on Android or Google Agenda on a computer it needs a manual import. A subscription feed was out of scope until now because a feed URL under `/g/<secret>` would hand the secret to a calendar provider.

## Decision

- One feed per member of a group, `GET /agenda/{token}/concerts.ics`, keyed by a token of its own (`members.feed_token`, unique, NULL until the member creates the feed; 96 random bits as concert tokens): the provider fetches it from its servers, so the URL must not open the group. The `.ics` ending is a path segment of its own, since Go's mux matches no suffix inside one; logs record the route pattern, never the token.
- Stored in clear, unlike the group secret, so « Quoi de neuf » can show the address again on any device.
- Content: the member's live concerts answered « J'y vais » or « Ça m'intéresse », all dates, by date and time; the one-concert `.ics`'s VEVENT, « Ça m'intéresse » ones titled « Peut-être · » and free (`TRANSP:TRANSPARENT`). A deleted concert or a cleared answer leaves the feed, so the calendars. Header: `METHOD:PUBLISH`, `NAME` and `X-WR-CALNAME` « Sorties · <groupe> », `REFRESH-INTERVAL` and `X-PUBLISHED-TTL` of 6 hours (Apple and Outlook desktop honour them; Google and outlook.com poll on their own, up to about a day), and always a Europe/Paris `VTIMEZONE`, so an empty feed is still valid (RFC 5545 §3.6 needs one component).
- No `SEQUENCE`, `LAST-MODIFIED` or ETag: answers have no timestamp, and a stale value could freeze a changed answer. `DTSTAMP` is the fetch time.
- « Mon agenda » on « Quoi de neuf » creates the feed, then offers Google Agenda (`https://www.google.com/calendar/render?cid=<webcal URL>`, the form Simon Willison's TIL « Providing a subscribe in Google Calendar link for an ics feed » found by experiment: undocumented, https feeds only, so shown only for an https base URL), a `webcal://` link for iPhone and Mac, and the address to copy for the others. One POST creates the token or replaces it (« Nouvelle adresse »), the only control: the old URL then answers 404, and calendars on it freeze silently, so the page says first that the old agenda must be removed and the new address subscribed. No « turn off »: unsubscribing happens in the calendar, and rotating revokes a leaked URL.
- A concert's « Agenda » row adds Google Agenda's « add event » form, filled from the `.ics`'s own times, location and description; on a member's page, « Tous mes concerts dans mon agenda » leads to the feed, and once the member has a feed, a hint says their « J'y vais » and « Ça m'intéresse » concerts are already in it.
- Rotating the group secret (`concerts rotate-secret`) clears the group's feed tokens; merging members gives the merged one's token to the kept member when they have none.

## Threat model

- The token, the group name and the member's answers, « Peut-être » ones included, reach the member's calendar provider, which polls them for as long as the subscription lasts. Nothing in the feed opens the group: each event links only its public concert page (`URL` and `DESCRIPTION`, added 2026-12-12 so a calendar leads back to the answers; [0009](0009-public-concert-link.md)), no member name. Those links outlive the feed's token, as any shared concert link does.
- A lost database copy holds working feed URLs that keep revealing the members' future answers, where it held no working group link before. Remedy: rotating the group secret clears every feed of the group, as it cuts everything else a leak opened.
- Whoever holds the group link can read or create any member's feed, or rotate a member's feed address (an accepted impersonation, as answering in their name already is). Rotating the secret cuts this too.
- The Google Agenda links are opened from `/g/<secret>/news` and concert pages: `Referrer-Policy: no-referrer` (`securityHeaders`) keeps the page's address from Google. Google's « add event » form receives artist, date, venue, address, the public concert page and ticket link, never a group link, as OpenStreetMap does.

## Consequences

- A concert imported once through the `.ics` and also in the feed shows twice: calendars never merge across calendars. The hint on a subscribed member's concert page warns against it for the Google form.
- Past concerts stay in the feed, bounded by the group's row cap (`purgeIfFull`): a time window would erase them from members' calendars.
- If persons spanning groups land ([later.md](../later.md#several-groups-per-person)), the token moves to the person: a migration, and a re-subscription if the URL changes.

## Dropped

- Writing into Google Calendar through its API: OAuth and a Google account, against « no accounts »; instant but not needed.
- One feed per group: it would hand every member's answers to each subscriber's provider.
- A hashed token: the address could not be shown again; rotation with the group secret answers a lost copy instead.
- A 31-day window: it erased past concerts from calendars.
- An Outlook.com « addfromweb » button: no documented URL; the copied address and its hint cover Outlook.com, new Outlook and Android.
- Alarms (`VALARM`): Google ignores them in subscribed calendars; Web Push reminds already.
- A per-member choice to leave out « Ça m'intéresse »: a setting for a need nobody stated.
- Seeding a feed in the demo: `verify-ui` would never see the off state.
