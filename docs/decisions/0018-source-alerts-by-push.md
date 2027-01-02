# 0018: Source alerts by push to the operator

Status: accepted (2026-12-16); amended the same day (slice 48: the backup as a source, the status page; alerts at night too, whatever « Aussi la nuit » says; slice 50: the test alert, attempts recorded).

## Context

- A source that breaks (a venue's site down for days, its parser broken, event pages no longer read) or a sync that stops running was seen only in the logs; the owner wants a signal reaching him, to react ([later.md](../later.md#notifications)).
- The app sends no mail; Web Push already reaches members' phones ([ADR 0013](0013-web-push.md)), the owner's among them.
- Production (2026-12-16): one sync a day, 8 venues compiled in; 2 of 16 members have push.

## Decision

- **Push to the operator**, no new dependency. The operator is an account (`set-operator <group-id> "<name>"` takes that member's account, refusing a free one), not a member: a member can be released or deleted, accounts are not. Alerts go to every browser of that account's members, one message per endpoint, titled « Concerts : alerte », never merged with group news, opening `/status`; night and day, at the next `notify` run: a group's « Aussi la nuit » is about its news, and the operator wants to know at once.
- **What alerts**, per source (a venue key, `sync` for the run itself, `backup` for the nightly snapshot), by kind: `down` (a fetch failed, 429 and 503 included) after 2 runs in a row; `parser` (the listing no longer parses or lists no dated item) and `event_pages` (no event page read had a date) at once; `stale` (`sync` or `backup`: no good run for 36 h, checked by `notify`; never one with no good run yet, nor one already failing); `failed` (`backup`: the nightly snapshot failed) at once; `shrunk` (since [ADR 0021](0021-venue-notices.md): the listing lost over half its events) at once. Only `nightly-backup`, the timer's, records the backup: a manual or pre-deploy `backup` would hide a failing nightly one. One read giving several: `parser`, then `event_pages`, `shrunk`, `down`. A database error while applying imports is not the source's.
- **State, not events**: each source keeps its state (`ok`/`failing`), kind, since when, failures in a row, last good read, and the state and kind the operator was last told (`concerts sources`). One alert when a failure passes its threshold, one when a told failure turns into another kind but `down` (it now needs a fix), one when a told failure recovers (not when a `shrunk` size is accepted); a failure that recovers before it was told sends nothing. Told once any of the operator's browsers got it; a failed send is retried next run. Sources the sync no longer reads (venue unfollowed or dropped) are deleted, `sync` and `backup` kept.
- **Status page** `/status`, which alerts open: to the operator's browsers only (the account cookie, read without refresh or migration); any other gets exactly an unknown path's response. Failing sources first in the alerts' words, since when, runs failed and a next step; the ok ones on one line; where alerts go now or why they wait; the database's free space. No key: the account cookie already identifies the operator. `/n/{group}` stays for alerts already shown.
- **Proving the chain** (slice 50): « M'envoyer une alerte d'essai » on `/status` (`POST /status/test`; any other browser gets an unknown path's POST, 405) records an ask that the next `notify` sends first in the alert message, cleared once a browser got it: it proves the timer and the alert path, which « M'envoyer un essai », sent by `serve` to one device, does not. Each `notify` attempt reaching a push service is recorded on the operator (when, browsers that took it, that refused it, whether the test was in it), never for an operator set during the run; an all-`Gone` run records nothing. `/status` shows the last attempt, « Les alertes ne partent pas » while it was taken by none and something waits, and « L'essai n'est pas parti » for a test over 20 min old with a device subscribed and no send tried since (a stopped `notify`). Another operator starts with neither.

## Consequences

- The operator learns of a broken venue within about 2 days (`down`) or 1 (`parser`, `event_pages`, `shrunk`), of a stopped sync or backup within 36 h and the next notify run, and of a failed backup by the next notify run.
- An alert is understood from the phone (`/status`); an error's text, or a server down, still needs ssh.
- A restored snapshot carries the previous night's backup state: restored late in the day, it may give a false « Pas de sauvegarde » until the next nightly one ([operations](../operations.md#restore-a-backup)).
- A source failing every other run never reaches 2 in a row, so never alerts: its log lines remain.
- Not covered: a server down altogether, or `notify` itself not running; `/healthz` by hand stays the check for that, and a test alert that never leaves shows a stopped `notify` (slice 50).
- No operator, or none with a browser subscribed: alerts wait, logged at each notify run.

## Rejected

- Mail or an outside check service: no mail on the server, an outside account.
- Every `backup` recording its outcome, or a `--nightly` flag on it: a deploy's snapshot would hide a failing nightly one; the command table matches by argument count.
- A systemd `OnFailure=` unit for the backup: a second path for the same signal.
- A secret or `/n/`-prefixed URL for the status page: the account cookie already identifies the operator.
- One alert per failed run: noise, one failure is usually transient.
- Alert events in their own table: a state per source says the same without pruning.
- Recovery only after 2 good runs, or a weekly cap: with 2 failures in a row needed, a flapping source does not alert anyway.
- The operator as a member: silently lost when that member is released or deleted.
- A generic settings table for the operator and the sync's last run: two values of different types, no foreign key.
