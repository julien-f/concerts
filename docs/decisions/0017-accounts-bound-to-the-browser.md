# 0017: Accounts bound to the browser, the group link as an invitation

Status: accepted (2026-12-12). Supersedes [0002](0002-secret-link-identity.md).

## Context

- ADR 0002's picker let anyone holding the link tap any name: impersonation, on purpose or by mistake, and no record of a pick.
- Holding the link was membership: rotating a leaked link cut every member off, each re-picking their name.
- Members still join from WhatsApp on their phones: no sign-up form, no password, no email.
- Production (2026-12-12): 3 groups, one of 14 members (9 seen in 30 days); one operator.

## Decision

- **Account = person, device = browser.** A browser gets an account on joining a group (new name, or a free one) or on its first page load after the update, never on a mere visit. Each device has a random 128-bit token, stored as SHA-256 only, in one cookie `account` (`Path=/`, `HttpOnly`, `SameSite=Lax`, `Secure` with an https base URL, 400 days, refreshed at most daily). Revoking a device deletes its row; accounts are never deleted.
- **Members stay per group** (names, answers, feeds unchanged); `members.account_id` links a member to the account that claimed it, one per account and group. A claimed name is locked.
- **The group link is an invitation**: « Rejoindre <groupe> » lists the names never claimed, a name field and a code field. A typed claimed name gets « Ce nom est pris : si c'est toi, utilise un code depuis ton autre appareil ».
- **Another device signs in with a code**: « Cet appareil » (the header's name) → « Ajouter un appareil » shows 6 digits, single use, valid 10 minutes, one live per account; typed on the invitation only (POST body, never a URL), accepted only for an account with a member in that group. Guessing is bounded per group: 20 failures in 10 minutes close code entry for that group for 10 minutes.
- **Sign-out** (« Se déconnecter de cet appareil ») deletes this device and its push subscriptions; the last device is warned it will need the operator.
- **The operator** is the way back: `device-code` (1 h, prints the members the account holds), `sign-out` (every device, feeds renewed), `release` (a name taken by the wrong person).
- **Migration, lazy**: on a top-level page load without account, the old group cookies (`<secret>.<member id>`, at most 10) claim the members they name that are still free, for one new account; a claimed one is never joined (anyone holding the link can forge such a cookie). The cookies are then rewritten to `<secret>.`. Removed 400 days after deploy.
- Slice 43 keeps `/g/{secret}` URLs; slice 44 moves group pages to `/g/{id}-{slug}`, behind the account ([ADR 0016](0016-url-conventions.md)).

## Consequences

- No acting as a claimed member, by mistake or with a leaked link; a free name stays open to anyone holding the link until its owner claims it.
- A second browser (computer, home-screen app, second phone) needs a code from the first; a member who loses their only device needs the operator, who checks who is asking outside the app.
- A shared tablet needs a code at each switch of person; one account per browser.
- The `account` cookie opens every group of its holder; a stolen device acts until `sign-out`.
- Unlocks several groups per person, per-person settings and groups created by members ([later.md](../later.md)).

## Rejected

- Passkeys: a dependency, an unfamiliar word, tied to the domain.
- Email links: sending mail, storing addresses.
- A QR code: a computer cannot scan, nor a phone its own screen.
- A single-use sign-in link: WhatsApp's preview fetch would spend it.
- A member vouching for a lost device: the operator already knows everyone; vouching reopens impersonation.
- Several accounts per browser: a switcher for a shared tablet, rare among phones.
- Eager migration at deploy: the server cannot tell which browser holds which member.
- Migration joining an account that already holds a named member: old cookies are forgeable by any link holder.
- Code entry outside a group: no secret to link to before slice 44, and a server-wide limiter lets one person block everyone.
- A per-IP limit on code entry: no IP is kept anywhere.
- Moving the calendar feed to the account now: nothing breaks if it stays per member; it moves with several groups per person.
