# Accounts: plan

Two slices, one branch each, merged in order with `--no-ff`: `accounts` (43) then `group-urls` (44). This file is committed on `accounts`; each merge drops its slice's section, the last merge deletes it. What lasts goes into ADR 0017, `docs/design.md`, `docs/operations.md`. Source: `docs/later.md`, « Accounts, the group link as an invitation » (direction and new-device sign-in agreed 2026-12-12), which this plan replaces once merged.

## Need

- The picker lets anyone tap any name: impersonation, on purpose or by mistake. Aim: one account per person, holding their groups; a claimed name is locked.
- The group link is membership: rotating it cuts every member off. Aim: the link is an invitation; members reach their groups through their account, so rotation cuts no one off.
- Unlocks later: several groups per person, per-person settings, groups created by members (`docs/later.md`). Out of scope here.

## Production (2026-12-12, `scripts/prod-query`)

- 3 groups: one of 14 members (9 seen in 30 days), two of 1 member (the operator). Operator: 3 members, one per group, possibly in one browser. 3 members have push, 1 a feed.
- No record shows a wrong pick or impersonation: the data cannot tell (a pick leaves no trace). 2 members never acted (0 answers, 0 concerts).

## Decisions

- **Account = person, device = browser.** An account has devices; each device has a random 128-bit token, stored as SHA-256 only, sent in one cookie `account` (`Path=/`, `HttpOnly`, `Secure` as today, `SameSite=Lax`, `Max-Age` 400 days, refreshed by GETs at most daily per device). Revoking a device = deleting its row.
- **Members stay per group** (names, answers, feed, push unchanged); `members.account_id` links a member to the account that claimed it; `UNIQUE (group_id, account_id)`: one member per account per group. Claimed = locked.
- **Account created on joining or migrating, never on a visit** (no orphan per browser).
- **Invitation page** (`/g/{secret}` without a member of this group in the account): « Rejoindre <groupe> » with two choices, « Nouveau dans le groupe ? » (name field; buttons for names never claimed, « C'est moi ») and « Déjà membre sur un autre appareil ? » (code field). A name already claimed: « Ce nom est pris : si c'est toi, utilise un code depuis ton autre appareil » plus the initial suggestion of today.
- **Device code**: « Ajouter un appareil » (signed-in device, on « Quoi de neuf » next to the other device settings) shows a 6-digit code, single use, valid 10 minutes, at most 1 live per account (a new one replaces it); stored as SHA-256 with its expiry. The new device types it (invitation page or `/device`). Guessing is bounded server-wide, since no IP is kept: after 20 wrong codes in 10 minutes, code entry answers « Trop d'essais, réessaie dans 10 minutes » for 10 minutes (in memory; a flood only delays sign-ins). With ≤ 14 live codes, a 10-minute window gives a guesser ≤ 20 × 14 / 10⁶ ≈ 3·10⁻⁴.
- **Operator**: `device-code <group-id> "<name>"` prints a code for that member's account (creating the account if the member has none), after checking who asks outside the app; `sign-out <group-id> "<name>"` deletes all devices of that account (lost or stolen phone).
- **« Ce n'est pas moi » goes**; « Se déconnecter de cet appareil » on « Quoi de neuf » deletes this device (and this browser's push rows, as logout's push handling today). Accepted: a shared tablet needs a code at each switch; one account per browser.
- **Migration, lazy, at request time**: a browser with no `account` cookie sending old cookies (`g<id>` = `<secret>.<member id>`, the path-scoped `member`) gets, on its first request, an account holding every valid, unclaimed member they name; if one of them is already claimed, this device joins that account instead and the unclaimed ones join it too; members of a second, different account are ignored (operator merges by hand: `merge-members` exists per group, accounts would need `merge-accounts`, not built until asked). Then the `member` cookie is expired. Removal condition: the old-cookie path is deleted 400 days after deploy (their `Max-Age`). Members never seen again stay unclaimed and claimable from the invitation page.
- **Slice 43 keeps `/g/{secret}` URLs** and the `g<id>` cookie, now only carrying the secret for `/c` and `/n` links (the server stores only its hash). Slice 44 moves group pages to `/groups/{id}/…` and drops it.
- **Not moved to the account yet**: calendar feed and push stay per member (the member is now stable); they move when several groups per person is built.
- **Threat model**: the `account` cookie opens every group of its holder; a stolen device acts until `sign-out`; the invitation link lets a stranger join under a new name (as today) but no longer act as an existing member; unclaimed names stay open to anyone holding the link until claimed.
- Rejected (with why, in ADR 0017): passkeys, email links, QR codes, single-use links (`docs/later.md`); a member vouching for a lost device; several accounts per browser; eager migration at deploy (the server cannot tell which browser holds which member).

## Items

### Slice 43: accounts (branch `accounts`)

1. **Migration 0030**: `accounts (id PK, created_at)`; `devices (id PK, account_id → accounts ON DELETE CASCADE, token_hash BLOB UNIQUE, created_at, seen_on)`; `device_codes (account_id PK → accounts ON DELETE CASCADE, code_hash BLOB UNIQUE, expires_at)`; `members.account_id NULL → accounts ON DELETE SET NULL` with `UNIQUE (group_id, account_id)`. Proven by: store tests; applied to `prod.db` (`scripts/prod-copy`, `list-groups`), no row rewritten.
2. **Store**: `CreateAccount`, `AddDevice(accountID) (token)`, `DeviceAccount(token)`, `DeleteDevice`, `DeleteDevices(accountID)`, `ClaimMember(groupID, memberID, accountID)` (refuses a claimed member: `ErrTaken`), `AccountMember(groupID, accountID)`, `AccountGroups(accountID)`, `NewDeviceCode(accountID, now)`, `UseDeviceCode(code, now) (accountID)` (deletes it; expired = not found). Proven by: table tests incl. claim race (two claims, one wins), expiry with the fake clock, single use, cascade on account and member delete.
3. **Identity**: `inGroup` resolves `account` → device → account → member of this group (`AccountMember`); `fromCookie` (`/c`, `/n`) does the same once the `g<id>` cookie gave the group; `knownGroups` and the site root list `AccountGroups` (with the secret from `g<id>` cookies until slice 44: a group without its cookie is listed without link). Proven by: `newTestServer` tests: no cookie → invitation; account of another group → invitation; deleted device → invitation; `/c` card vs member page; root lists the account's groups.
4. **Invitation page** replacing the picker (`picker.html` → `join.html`), `POST …/join` (new name or unclaimed member), `POST …/me` kept as an alias (ADR 0016: published form field), `next` kept. Claimed names absent from the buttons; a typed claimed name gets the « code » message. Proven by: tests for new name, unclaimed claim, claimed name refused, duplicate unclaimed name, group full, `next`; `verify-ui` screens.
5. **Device code**: `POST …/devices` (shows the code page, with expiry time, no JS), `GET/POST /device` (entry, also linked from the invitation page and the 404 page « Déjà membre ? »), limiter (`internal/web/codes.go`, fake clock). Proven by: tests for success (device added, cookie set, redirect to the account's group), wrong code, expired, reused, lockout after 20 failures and reset after 10 minutes.
6. **Sign-out**: « Se déconnecter de cet appareil » (`POST …/logout`, kept path) deletes the device and expires the cookie; push handling as today's logout. Proven by: test.
7. **Migration of old cookies**: in one middleware before routing. Proven by: `newTestServer` tests for each case: one group cookie, three groups' cookies, one already claimed by another device's account, conflicting accounts, rotated secret (ignored), malformed.
8. **CLI**: `device-code`, `sign-out` in the command table (usage text); `list-members` shows « compte » / « libre ». Proven by: `cmd/concerts/main_test.go` cases.
9. **Demo**: demo members claimed by demo accounts except one free name. Proven by: `make verify-ui` covering invitation, code entry, code display, lockout message.
10. **Docs**: ADR 0017 « Accounts bound to the browser, the group link as an invitation » (supersedes 0002; 0002 marked superseded); `design.md` (no-account lines, threat model: identity cookie, other groups, shared phone, accepted risks; data model; routes; picker → invitation screen; edge cases: duplicate name, lost cookie, secret rotation; slice 43); `operations.md` (`device-code`, `sign-out`, checking who asks); `later.md` entry reduced to what is left (slice 44 points, then removed). Proven by: `make check` (doc links), a read of the threat model against items 3–7 in the implementation review.

### Slice 44: group pages by id (branch `group-urls`)

11. Every group page moves from `/g/{secret}/…` to `/groups/{id}/…`, behind account membership (non-member: the 404 page, as an unknown secret); `groupRequest.Base` becomes `/groups/<id>`. Proven by: every existing handler test passing on the new base; a test that `/groups/{id}` of another group and without account → 404 page.
12. `/g/{secret}/…` becomes the invitation only: a member is redirected (303, path and query kept) to the same page under `/groups/{id}`; the rest get the invitation. ADR 0016 updated (published URLs keep working). Proven by: table test over every former `/g/{secret}/…` route and old query (`?mine=1`, `?affiche=1`): member → 303 to the same page and query, non-member → invitation.
13. `/c` and `/n` resolve the group from the account alone; the `g<id>` cookie is no longer set, expired on sight (removal: 400 days after deploy), `knownGroups`' cookie scan deleted. Proven by: tests that `/c` shows the member page and `/n/{group}` redirects with only the `account` cookie, and that a `g<id>` cookie is expired.
14. Manifest: `start_url` `/groups/<id>` (`id` unchanged, so installs stay the same app). Home-screen apps that keep the old `start_url` (iOS does not refresh manifests) go through the redirect while the invitation link is unchanged. Proven by: `push_test.go` manifest test updated; an installed iPhone app opened after deploy (manual).
15. Rotation: `rotate-secret` prints the new invitation, cuts no member off; `operations.md` says so; feeds are no longer cleared on rotation (the link no longer grants a member's feed). Proven by: CLI test that after `rotate-secret` a member's `/groups/{id}` still answers and the old link 404s; feed kept.
16. **Checks before merge**: `verify-ui` on every screen, `make measure` in the merge body. Proven by: their output.

## Risks

- **Lockout**: a member with one device who clears cookies needs the operator. Mitigated by `device-code`; 14 members, one operator.
- **iOS home-screen app**: its cookies are separate; « reportedly copied once at install », unverified on iOS 18. If not copied, an installed app is signed out after slice 43 unless the migration catches its own old cookies (it does: it has its own `g<id>`, so it joins the same account if Safari claimed first). Verify on a real iPhone before deploying.
- **Old cookies as credentials**: a cookie obtained by picking someone's name before the deploy claims that name. Same trust as today; the window closes as members claim their names.
- **Migration merges wrongly**: a browser shared before (tablet) holds `g` cookies of two people in different groups → one account for both. Rare (only the operator is in several groups); `sign-out` plus `device-code` fix it, members reassigned by the operator.
- **Code brute force**: bounded above; a deliberate flood delays sign-ins by 10 minutes, accepted.

## Dropped

- Eager migration at deploy: the server cannot tell which browser holds which member.
- Moving feed and push to the account now: nothing breaks if they stay per member; they move with several groups per person.
- Group pages under `/g/{id}` (same prefix as secrets, told apart by shape): surprising routing; `/groups/{id}` instead (ADR 0016: English paths).
- Per-IP limit on code entry: no IP is kept anywhere (threat model); a server-wide limit is enough for this size.

## Open questions

- Slice 44 in the same deploy as 43, or later?
- iOS home-screen app cookies: test on a real iPhone before deploy (needs the user).
