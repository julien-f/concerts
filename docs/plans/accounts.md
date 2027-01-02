# Accounts: plan

Two slices, one branch each, merged in order with `--no-ff`: `accounts` (43, merged) then `group-urls` (44), deployed about two weeks after 43. The last merge deletes this file. What lasts goes into ADR 0017, `docs/design.md`, `docs/operations.md`. Source: `docs/later.md`, « Accounts, the group link as an invitation » (direction and new-device sign-in agreed 2026-12-12), which this plan replaces once merged. Review ids: S security, D data, U users (round 1).

## Need

- The picker lets anyone tap any name: impersonation, on purpose or by mistake. Aim: one account per person, holding their groups; a claimed name is locked.
- The group link is membership: rotating it cuts every member off. Aim: the link is an invitation; members reach their groups through their account, so rotation cuts no one off.
- Unlocks later: several groups per person, per-person settings, groups created by members (`docs/later.md`). Out of scope here.

## Production (2026-12-12, `scripts/prod-query`)

- 3 groups: one of 14 members (9 seen in 30 days), two of 1 member (the operator). Operator: 3 members, one per group, possibly in one browser. 3 members have push, 1 a feed.
- No record shows a wrong pick or impersonation: the data cannot tell (a pick leaves no trace). 2 members never acted (0 answers, 0 concerts).

## Decisions

- **Account = person, device = browser.** An account has devices; each device has a random 128-bit token, stored as SHA-256 only, sent in one cookie `account` (`Path=/`, `HttpOnly`, `Secure` as today, `SameSite=Lax`, `Max-Age` 400 days, refreshed by GETs at most daily per device, compared before writing as `SetSeen` does, `identity.go:51`). Revoking a device = deleting its row. Accounts are never deleted (an account left with no member is harmless at this size; design.md says so) (D7).
- **Members stay per group** (names, answers, feed unchanged); `members.account_id` links a member to the account that claimed it; one member per account per group. Claimed = locked.
- **Account created on joining or migrating, never on a visit** (no orphan per browser).
- **Invitation page** (`/g/{secret}` without a member of this group in the account), « Rejoindre <groupe> » (U6): « Ton nom est dans la liste ? Touche-le » (names never claimed; the heading and list absent when none), « Pas dans la liste ? » (name field), « Tu utilises déjà l'appli sur un autre téléphone ou ordinateur ? » (code field, with where the code comes from: « Sur ton téléphone, touche ton nom en haut, puis « Ajouter un appareil » »). A typed claimed name: « Ce nom est pris : si c'est toi, utilise un code depuis ton autre appareil », plus today's initial suggestion. The picker's « Pas de compte ni de mot de passe : ce lien suffit » and its `og:description` (`picker.html:4,10`) are rewritten.
- **« Cet appareil » page** (U5, U3): the header's name (today « Nom ⇄ », `layout.html:22-25`) links to it; it holds « Ajouter un appareil » and « Se déconnecter de cet appareil » (a confirmation, no JS needed; on the last device: « C'est ton seul appareil : pour revenir, il faudra demander à l'organisateur du groupe » (`contact` is a URL, U3 round 2)).
- **Device code**: « Ajouter un appareil » shows a 6-digit code as « 482 913 », « valable jusqu'à 14 h 32 », and the steps, saying it serves on this phone too (its home-screen app; U1, round 2), `Cache-Control: no-store` (S7); single use, valid 10 minutes (operator's: 1 hour, U7), at most 1 live per account (a new one replaces it; reloading the page replaces it too, U8); stored as SHA-256 with its expiry, expired rows deleted when a code is made, a collision retried (D5, S7). Typed only on the invitation page, so the code goes with a group (S3, U2): sent in the POST body only, never a URL (S7); accepted only if its account has a member of that group; on a browser already signed in, its current device is deleted first (push rows with it; S, D14); field `inputmode="numeric" autocomplete="one-time-code"`, spaces accepted, error tied with `aria-describedby` (U6). Guessing bound, no IP kept: failures (wrong, expired, reused) are counted per group; 20 in 10 minutes close code entry for that group for 10 minutes (« Trop d'essais, réessaie dans 10 minutes »; in memory). A member can only delay their own group; a guesser gets at most 20 tries per 10 minutes against the codes live in that group: ≤ 2·10⁻⁵ per 10-minute code, ≤ 1.2·10⁻⁴ per operator code (S3).
- **Operator**: `device-code <group-id> "<name>"` prints a code for that member's account (creating the account and claiming the member in one transaction if unclaimed, D6) and the members that account holds, so the operator sees whose account they open (S5); `sign-out <group-id> "<name>"` deletes all devices and the live code of that account (S4), the push rows still without device of every member it holds (rows from before the deploy) and renews all their feed tokens (S4, D12, U10); `release <group-id> "<name>"` unclaims a member taken by the wrong person (S5), deleting that member's push rows of the old account's devices and without device, and renewing its feed token, in one transaction (D10).
- **« Ce n'est pas moi » goes**: sign-out deletes this device; its push rows go with it (below). The former `POST …/logout` shows the « Cet appareil » page and deletes nothing (stale tabs, U3). Accepted: a shared tablet needs a code at each switch; one account per browser.
- **Push rows tied to the device** (D8, S4, U7): `push_subscriptions.device_id NULL → devices ON DELETE CASCADE`, set by every subscribe, the upsert's `ON CONFLICT … DO UPDATE` (`push.go:77`) included, with `member_id` (each page load re-posts the subscription, so existing rows get it). A deleted device stops getting notifications from every group.
- **Migration, lazy, at top-level navigations only** (`/`, `/g/…`, `/c/…`, `/n/…` GETs; D2, S2): a browser with no valid `account` cookie (an invalid one: no migration) sending old `g<id>` cookies (`<secret>.<member id>`; at most 10 looked at, as `maxKnownGroups`) claims the members they name that are still unclaimed, in one immediate transaction (claimed ones skipped, the rest claimed: D11), for a new account with this device; the `member` cookie is ignored (both are set together today; one rule: the `g` value) and expired. A member already claimed is never joined: such a browser gets the invitation and needs a code, since anyone holding the link can forge `<secret>.<member id>` (S1, U1). No unclaimed member named: no account, no cookie; the invitation then puts the code section first: « Tu as déjà ouvert l'appli sur un autre appareil depuis la mise à jour : demande-lui un code » (U9). Then every `g<id>` is rewritten to `<secret>.` (D1), as sign-out does. Removal condition: the old-cookie path is deleted 400 days after deploy (their `Max-Age`). Members never seen again stay unclaimed and claimable from the invitation page.
- **Deploys**: slice 44 about two weeks after 43, once item 12's POST and htmx tests pass: 43 changes credentials, 44 routes; each gets its own rollback point (all three reviewers, round 2).
- **Slice 43 keeps `/g/{secret}` URLs** and the `g<id>` cookie, now `<secret>.` only, carrying the secret for `/c`, `/n` and root links (the server stores only its hash). Slice 44 moves group pages to `/g/{id}-{slug}/…` ([ADR 0016](../decisions/0016-url-conventions.md): id, slug, shared prefix) and drops it.
- **Not moved to the account yet**: the calendar feed stays per member; it moves when several groups per person is built.
- **Threat model**: the `account` cookie opens every group of its holder; a stolen device acts until `sign-out`; the invitation link lets a stranger join under a new name (as today) but no longer act as a claimed member; an unclaimed name stays open to anyone holding the link (forged old cookie or invitation) until its owner claims it, and the operator's `device-code` then shows who holds it (S5).
- Rejected (with why, in ADR 0017): passkeys, email links, QR codes, single-use links (`docs/later.md`); a member vouching for a lost device; several accounts per browser; eager migration at deploy (the server cannot tell which browser holds which member).

## Items

Slice 43 (items 1–10, 17–19) merged: see its merge commit.

### Slice 44: group pages by id (branch `group-urls`)

11. Every group page moves from `/g/{secret}/…` to `/g/{id}-{slug}/…`, behind account membership (non-member: the 404 page, as an unknown secret, the name never shown); `groupRequest.Base` becomes `/g/<id>-<slug>`. A migration adds `groups.public_id` (8 random characters, `UNIQUE`, drawn again on a clash), filled for existing groups. The segment resolves as an id first, else as a secret. A member's GET with a missing, wrong or stale slug is redirected (303, as it depends on the cookie) to the exact URL. Proven by: every existing handler test passing on the new base; a test that `/g/{id}-{slug}` of another group and without account → 404 page; table test of slugs (accents, punctuation, long and empty names) and of the slug redirect (missing, wrong, after a rename); a secret whose first 8 characters are some group's id still opens its own group.
12. `/g/{secret}/…` becomes the invitation only: a member's GET is redirected (303, as it depends on the cookie; path and query kept) to the same page under `/g/{id}-{slug}`, a member's POST, htmx or not, is served in place (a 303 would turn it into a GET and lose the write, U4), an htmx GET gets `HX-Redirect`; the rest get the invitation. ADR 0016 amended (a cookie-dependent 303 next to its 301 rule). Proven by: table test over every former `/g/{secret}/…` route (`/feedback` and its POSTs, and the `/tips/{tip}` POST, included) and old query (`?mine=1`, `?affiche=1`): member GET → 303 to the same page and query, member POST (status, rating, push/kinds) → written, htmx POST → written, htmx GET → `HX-Redirect`, non-member → invitation.
13. `/c` and `/n` resolve the group from the account alone; the `g<id>` cookie is no longer set, expired on sight (removal: 400 days after deploy), `knownGroups`' cookie scan deleted. Proven by: tests that `/c` shows the member page and `/n/{group}` redirects with only the `account` cookie, and that a `g<id>` cookie is expired.
14. Manifest: `start_url` `/g/<id>-<slug>` (`id` unchanged, so installs stay the same app). Home-screen apps that keep the old `start_url` (iOS does not refresh manifests) go through the redirect while the invitation link is unchanged. Proven by: `push_test.go` manifest test updated; an installed iPhone app opened after deploy (manual).
15. Rotation: `rotate-secret` prints the new invitation, cuts no member off; `operations.md` says so; it still clears the group's feeds, the remedy for a lost database copy (design.md, Calendar feed; S6). Proven by: CLI test that after `rotate-secret` a member's `/g/{id}-{slug}` still answers, the old link 404s and feeds are cleared.
16. **Checks before merge**: `verify-ui` on every screen, `make measure` in the merge body. Proven by: their output.
20. **Docs**: design.md's « Secret link threat model » renamed for what it now covers (the invitation, the account), and every screen heading and route moved from `/g/<secret>` to `/g/<id>-<slug>`; `operations.md`'s base URL change and leaked link sections. Proven by: `grep -n '/g/<secret>' docs/design.md` listing only the invitation.

## Risks

- **Lockout**: a member with one device who clears cookies or signs out needs the operator. Mitigated by `device-code` and the last-device warning; 14 members, one operator.
- **Second browsers after deploy**: migration claims only once; a member's other browsers (computer, home-screen app, second phone) then need a code from the first. Accepted: a forged cookie would otherwise take over an account (S1).
- **iOS home-screen app**: its cookies are separate; whether iOS 18 copies Safari's at install is unverified. If not, it needs a code from Safari on the same phone: the code page says « même sur ce téléphone ». Test on a real iPhone before deploying slice 43.
- **Unclaimed names**: anyone holding the link can claim a name whose owner has not come back (as with today's picker). `device-code` shows the operator who holds the account; `release` and `merge-members` repair it.
- **Code entry delayed**: a member flooding wrong codes closes code entry for their own group 10 minutes at a time; accepted between friends, visible in logs.

## Dropped

- Eager migration at deploy: the server cannot tell which browser holds which member.
- Migration joining an account already holding a named member: old cookies are forgeable by any link holder (S1, U1).
- Code entry outside a group (`/device`, 404 page): no secret to link to in slice 43, and a server-wide limiter lets one person block everyone (S3, U2).
- Moving the feed to the account now: nothing breaks if it stays per member; it moves with several groups per person.
- Group pages under `/groups/{id}`, chosen in round 1 over a `/g/` shared with secrets (« surprising routing »): the owner prefers the shortest URLs and keeps `/g/`, routing told apart by shape (2026-12-12).
- Numeric ids in URLs: they reveal how many groups exist and their order.
- Per-IP limit on code entry: no IP is kept anywhere (threat model).

## Open questions

- iOS home-screen app: test the Safari → app path on a real iPhone before deploying 43 (needs the user).
