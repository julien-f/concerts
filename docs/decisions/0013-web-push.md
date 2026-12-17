# 0013: Web Push notifications

## Context

Members miss what happens in the group unless they open the app: a concert another member added, a friend answering « J'y vais » or « Intéressé », new venue imports, a concert they go to coming up. The channel must reach members who don't open the app, keep the secret-link identity ([ADR 0002](0002-secret-link-identity.md): no personal data), be small to build and run on the shared server, and stay quiet in a friend group (opt-in, choosable, batched, silent at night).

## Decision

- Browser Web Push, opt-in per device from the group page's footer, the event kinds chosen per member (« Concerts ajoutés » and « La veille d'un concert où je vais » by default, « Réponses des amis » and « Nouveaux à l'affiche » opt-in).
  - Amended 2026-12-07 (slice 39): the kinds are `push.Kinds`; two more opt-in ones, `joins` (answers on outings I added or go to) and `after` (the day after an unrated « J'y vais », to rate it), the latter with its own date, `members.after_on`, apart from `reminded_on`, else it would stop a reminder for a « J'y vais » given later that day. In the app: a line asking for the rating atop the list, and an offer to turn notifications on after « J'y vais », besides « Quoi de neuf ».
  - Amended 2026-12-17 (slice 52): opt-in per device for every group of the account at once (one « Activer », one « Désactiver »), the kinds chosen per account, each group following them unless it has its own or « Rien ».
  - Amended 2026-12-17 (slice 53, [ADR 0019](0019-notifications-act-or-inform.md)): the kinds become « À faire », always sent (reminders, spare places, changes to my outings, the day after), and « Pour info », 3 checkboxes (additions, activities on my outings, the venues' news) sent at once or in one « Résumé » at 10:00; `members.after_on` and `reminded_on` give way to one daily run per device.
- `concerts notify` runs every 15 min (systemd timer, as `sync` and `backup`): one message per subscription and run, events merged, nothing from 22:00 to 08:00 (Paris), reminders after 10:00.
  - Amended 2026-12-05 (slice 26): a member who ticks « Aussi la nuit » gets messages at night too, reminders still after 10:00.
  - Amended 2026-12-17 (slice 53, [ADR 0019](0019-notifications-act-or-inform.md)): no quiet hours; the reminders and the digest go in the run from 10:00.
- Encryption (RFC 8291, `aes128gcm`) and VAPID (RFC 8292) on the standard library (`crypto/ecdh`, `crypto/hkdf`, `crypto/ecdsa`), tested on RFC 8291's vector.
- The app is installable (a manifest per group, scope `/`): on iPhone, Web Push works only from a home-screen app (iOS 16.4+).

Dropped:

- In-app indicators (« Nouveau depuis ta dernière visite ») and an `.ics` alarm: they reach only who opens the app.
- A weekly summary to post on WhatsApp: needs a member to post it each week.
- Email summaries: an address per member (against ADR 0002), a mail relay, unsubscribe handling.
- A WhatsApp bot ([ADR 0003](0003-no-whatsapp-bot.md)), SMS (numbers, cost), Telegram or Signal bots (the group isn't there).
- `github.com/SherClockHolmes/webpush-go`: a dependency needing approval and more govulncheck surface, for code the standard library covers.
- Sending from `serve` on each write: background work in the web process, harder to test, no batching. An outbox table: `statuses.answered_at` and `concerts.created_at` give the same events, and a cleared answer cancels itself.

## Threat model

- The endpoint is a URL the browser gives and the server calls: https only, no port or credentials, ≤ 1 KiB, host among the push services compiled in (Google, Mozilla, Apple, Microsoft), through prefill's dial checks (public addresses, ports 80 and 443), no redirects, 10 s; at most 10 subscriptions per member.
- Endpoints are capabilities: logs name their host only.
- The push service sees when and how big, never the content (RFC 8291). The payload carries the group name, first names, artists and a path (`/c/<token>`, or `/n/<group id>` which the browser's group cookie turns into the group link): never the secret, addresses, prices or ticket links. Names show on a locked screen unless the phone hides notification content.
- The VAPID private key lives in the database, so in snapshots: a stolen one lets its holder push to the subscriptions in the same snapshot, which its endpoints and keys already allow.
- A shared phone: « Ce n'est pas moi » first deletes the group's row, so nothing more reaches the previous member here; the next name picked gets it back without a tap (2026-12: deleting the browser's subscription too turned notifications off at each wrong pick).

## Consequences

- Reaches members who added the app or allowed notifications, nobody else; iPhone users pick their name once more in the home-screen app, whose storage is Safari's no longer.
- After `rotate-secret`, iPhone users remove and re-add the home-screen app from the new link (its start URL is the old one); subscriptions stay.
- Restoring a snapshot may re-send the events of the last quarter hour before it; a subscription made since is lost: its group page then shows « Activer » again.
- One more timer and unit to install, deploy and stop around a restore.
