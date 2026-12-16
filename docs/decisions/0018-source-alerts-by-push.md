# 0018: Source alerts by push to the operator

Status: accepted (2026-12-16).

## Context

- A source that breaks (a venue's site down for days, its parser broken, event pages no longer read) or a sync that stops running was seen only in the logs; the owner wants a signal reaching him, to react ([later.md](../later.md#notifications)).
- The app sends no mail; Web Push already reaches members' phones ([ADR 0013](0013-web-push.md)), the owner's among them.
- Production (2026-12-16): one sync a day, 8 venues compiled in; 2 of 16 members have push.

## Decision

- **Push to the operator**, no new dependency. The operator is an account (`set-operator <group-id> "<name>"` takes that member's account, refusing a free one), not a member: a member can be released or deleted, accounts are not. Alerts go to every browser of that account's members, one message per endpoint, titled « Concerts : alerte », never merged with group news, opening the account's oldest group; at night only to a browser whose members ticked « Aussi la nuit ».
- **What alerts**, per source (a venue key, and `sync` for the run itself), by kind: `down` (a fetch failed, 429 and 503 included) after 2 runs in a row; `parser` (the listing no longer parses or lists no dated item) and `event_pages` (no event page read had a date) at once; `stale` (`sync`: no completed run for 36 h, checked by `notify`). One read giving several: `parser`, then `event_pages`, then `down`. A database error while applying imports is not the source's.
- **State, not events**: each source keeps its state (`ok`/`failing`), kind, since when, failures in a row, last good read, and the state and kind the operator was last told (`concerts sources`). One alert when a failure passes its threshold, one when a told failure turns into another kind but `down` (it now needs a fix), one when a told failure recovers; a failure that recovers before it was told sends nothing. Told once any of the operator's browsers got it; a failed send is retried next run. Sources the sync no longer reads (venue unfollowed or dropped) are deleted, `sync` kept.

## Consequences

- The operator learns of a broken venue within about 2 days (`down`) or 1 (`parser`, `event_pages`), and of a stopped sync within 36 h and the next notify run.
- A source failing every other run never reaches 2 in a row, so never alerts: its log lines remain.
- Not covered: a server down altogether, or `notify` itself not running; `/healthz` by hand stays the check for that.
- No operator, or none with a browser subscribed: alerts wait, logged at each notify run.

## Rejected

- Mail or an outside check service: no mail on the server, an outside account.
- One alert per failed run: noise, one failure is usually transient.
- Alert events in their own table: a state per source says the same without pruning.
- Recovery only after 2 good runs, or a weekly cap: with 2 failures in a row needed, a flapping source does not alert anyway.
- The operator as a member: silently lost when that member is released or deleted.
- A generic settings table for the operator and the sync's last run: two values of different types, no foreign key.
