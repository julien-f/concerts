# Operations

A system user `<name>` (default `concerts`; the examples below use it) holds everything under `/home/<name>` (`bin/`, `data/`, `backups/`); the reverse proxy reaches the app through `/run/<name>.sock`. Only install and uninstall need root; deploys and admin commands log in as `<name>`. Nothing in `deploy/` is specific to one server: the name and the proxy's user are install parameters. Design and rejected options: [ADR 0008](decisions/0008-deployment-under-a-home-user.md).

The commands below read their settings from a git-ignored `local.mk` at the root of the main checkout (git worktrees read it too; the environment and the command line still override it). Comments go on their own line: make keeps the spaces before a trailing one in the value, which breaks `make install`.

```make
# The service user, and its units' and socket's name (default: DEPLOY_HOST's user, else concerts).
#NAME ?= concerts
# <name>@<server>: deploys and admin commands.
DEPLOY_HOST ?= concerts@server
# An account with sudo: install and uninstall.
ADMIN_HOST ?= admin@server
# The user the proxy runs as, sole owner of the socket (0600).
PROXY_USER ?= caddy
BASE_URL ?= https://concerts.example.com
# Optional: another way to reach you (mailto: or https://), on « Une idée, un bug ? » and the 500 page, compiled in by make build;
# changing it takes a make deploy.
#CONTACT_URL ?= https://wa.me/33600000000
# Public key allowed to log in as <name>.
DEPLOY_KEY ?= ~/.ssh/id_ed25519.pub
```

## Install (root, once and after any change to `deploy/`)

Requires on the server: systemd (257+ for every directive; older ones skip `PrivatePIDs=`), sudo, curl, and a reverse proxy (Caddy shown) running as its own user.

```sh
make install
```

- The script runs from a fresh `mktemp -d` and is idempotent: rerun it to apply changed units or a new base URL.
- It refuses a name already used by a user or unit it did not install, or a `/home/<name>` it did not create, so it never takes over an existing account, home or system unit; uninstall refuses the same way.
- It creates the user and its home, installs the deploy key on the first run only (then [deploy keys](#deploy-keys) manage them), the units rendered from `deploy/` (`<name>.socket`, the backup, sync and notify timers enabled; the base URL drop-in for the service and notify) and `/etc/sudoers.d/<name>` (only the `systemctl` and `journalctl` lines `bin/admin` runs).
- It never touches the proxy: it prints the site block (`deploy/site.caddy`) to add by hand before the first deploy. No access log for that site: paths hold group secrets. With Caddy, check that no other `log` covers this host: `caddy adapt --config <Caddyfile> | jq '.apps.http.servers[].logs'`. Keep the original `Host` header (Caddy does by default): cross-origin protection compares it with `Origin`.
- If sshd has `AllowUsers`/`AllowGroups`, add the user (install warns).
- SELinux: install labels `bin/` `bin_t` (systemd refuses to run home content). Not tested with a confined proxy: if `/healthz` fails, look for denials with `sudo ausearch -m avc -ts recent`.

Then `make deploy` (below), create a group and send its link with the [member message](#member-message):

```sh
scripts/admin new-group "Gig buddies"   # prints the group link
```

`new-group` and `rotate-secret` print a working link in your terminal: paste it into the group chat only.

## Member message

To send with the link (in a code block here so the narrow no-break spaces paste intact):

```
Notre appli concerts : <lien>
Touche ton nom ou tape-le : il sera réservé à ce téléphone, sans compte ni mot de passe.
Ce lien est une invitation : ne le transfère pas hors du groupe, même dans une autre messagerie (elle lit le lien pour en faire un aperçu). Avec lui, n'importe qui peut rejoindre le groupe.
Tout le monde peut ajouter, modifier ou supprimer un concert. Des notifs ? « Notifications » en bas de la page du groupe (iPhone : d'abord ⋯ → Partager → Sur l'écran d'accueil, puis ouvre l'appli).
Autre téléphone, ordinateur ou appli de l'écran d'accueil : sur ton téléphone, touche Réglages (la roue en haut), puis « Ajouter un appareil », et tape le code sur l'autre.
Téléphone perdu, lien partagé par erreur, nom pris ou à corriger : écris à <opérateur>.
```

After `rotate-secret`, replace the first line with: `Nouveau lien, l'ancien ne marche plus : <lien>. iPhone avec l'appli sur l'écran d'accueil : supprime-la et rajoute-la depuis ce lien. Sorties dans ton agenda : supprime l'ancien agenda, puis « Réglages » (la roue en haut) → « Mon agenda » → « Mettre mes sorties dans mon agenda ».` (the rotation clears every member's calendar feed, [ADR 0015](decisions/0015-calendar-feed.md)).

On the day slice 43 (accounts) is deployed, to the group:

```
Mise à jour de l'appli concerts : ton nom est maintenant réservé à ton appareil, personne d'autre ne peut répondre à ta place.
Ouvre l'appli d'abord là où tu t'en sers le plus (téléphone, ou appli de l'écran d'accueil) : rien à faire, tu restes connecté.
Ailleurs (ordinateur, autre téléphone, appli de l'écran d'accueil) : sur le premier, touche Réglages (la roue en haut), puis « Ajouter un appareil », et tape le code sur l'autre (valable 10 minutes).
L'appli te demande un code alors que tu n'as pas d'autre appareil, ou ton nom est pris : écris-moi.
```

To members who joined before notifications (slice 22):

```
Nouveau : des notifs. Android : « Notifications » en bas de la page du groupe. iPhone : ouvre le lien du groupe dans Safari, ⋯ → Partager → Sur l'écran d'accueil, ouvre l'appli et tape le code que Safari donne (« Ajouter un appareil », sous ton nom en haut).
```

## Update and roll back

```sh
make deploy     # build, upload, back up with the old binary, swap, restart, check /healthz
make rollback   # previous binary and pre-deploy database back
```

- `deploy` keeps the previous binary (`bin/concerts.prev`) and a pre-deploy snapshot (`backups/pre-deploy.db`), taken by the old binary so the new one cannot migrate the live database first. Deploying again after a failed deploy (`/healthz` never passed, and still failing) keeps that pair, so `rollback` still reaches the last good version.
- Requests arriving during a deploy's restart wait in the socket. `/healthz` is checked through the proxy on loopback (port 443, or the base URL's); on failure, the service status and journal tail are printed.
- A release changing a systemd unit (as the sync and notify ones did, and the backup's calling `nightly-backup`): `make install`, then `make deploy` at once. The backup unit's change: every `admin` command (`deploy`, `rollback`, `restore`…) refuses until it is installed (« concerts-backup.service does not call nightly-backup: rerun make install »); the next morning, `scripts/admin sources` shows `backup ok`.
- A release adding a systemd unit: `make install` before its deploy. Until then `bin/admin` refuses (« concerts-<unit>.timer missing: rerun make install »), as its sudoers grants name the units. A timer run between install and deploy (old binary) fails; `deploy` clears it.
- `rollback` stops everything that could open the database (socket, service, backup, sync, notify), moves the current database and its `-wal`/`-shm` aside (`data/concerts.db.pre-rollback-<time>`: writes made since the deploy are there), restores both, restarts and checks `/healthz`. Interrupted from the client (Ctrl-C, dropped connection), it still runs to the restart on the server (as does `restore`): check with `curl …/healthz`.

## Deploy keys

```sh
make keys                                  # allowed keys, with their fingerprints
make key-add KEY='ssh-ed25519 AAAA… alice' # the public key, pasted as is
make key-add KEY=alice.pub                 # or its file
make key-remove FP=SHA256:…                # a fingerprint make keys prints
```

- `key-add` and `key-remove` run as root through `ADMIN_HOST`; `keys` logs in as the service user.
- Each key is limited by `restrict` (no forwarding, agent or terminal); `key-remove` refuses to remove the last one.
- Someone else deploying needs a key here and a `local.mk` with `DEPLOY_HOST` only.

## Admin commands

```sh
scripts/admin               # every command (admin help)
scripts/admin list-groups   # any concerts subcommand, with the service's configuration
scripts/admin logs          # last 200 lines, backup, sync and notify runs included; logs -f follows, logs week: the last 7 days
```

- `scripts/admin` runs `bin/admin` on `DEPLOY_HOST` (as `make deploy` reads it) with its arguments as typed. It, `make deploy`/`rollback` and the raw ssh commands below never request a PTY (`ssh -T`): the deploy key forbids them, and a client's `RequestTTY yes` makes that refusal fatal (« PTY allocation request failed on channel 0 »).
- `scripts/prod-query '<sql>'` (or SQL on stdin) reads the production database while developing: `sqlite3 -readonly -safe` over the same ssh, so nothing can be written. Member names are personal data: keep them out of commits and issues.
- `scripts/prod-copy` replaces the git-ignored `prod.db` with a fresh snapshot (through `scripts/backup-pull`): run the app, a migration or a page on real data. Its push subscriptions are deleted, so a local `notify` reaches no phone. On it, `CONCERTS_DB=prod.db bin/concerts rotate-secret <id>` gives a local group link without touching production; then `CONCERTS_DB=prod.db CONCERTS_BASE_URL=http://localhost:8080 bin/concerts serve`. Delete it once done.
- `logs week` asks sudo for a password (« il est nécessaire de saisir un mot de passe »): its grant comes from `make install`, rerun it.
- `serve`, `serve-demo` and `demo` are refused: the units run `serve` themselves, and `demo` would add a sample group to the live database.
- A member asks to change their name: `scripts/admin rename-member <id> "<name>" "<new-name>"` (`list-groups` gives the id). Answers and « ajouté par » follow; the invitation's rules apply and an existing name is refused.
- A member signed up under two names: `scripts/admin list-members <id>` to see each one's answers and concerts, then `scripts/admin merge-members <id> "<name>" "<into-name>"`: `<name>`'s answers, concerts, edits and devices go to `<into-name>`, then `<name>` is deleted; its browsers become `<into-name>` if that name was free, else get the invitation; refused if both names hold different accounts. Refused, changing nothing, while both names answered a concert differently: it lists those concerts; have the member clear one of the two answers in the app (on a past concert, « J'y étais » clears when tapped while pressed), then rerun.
- `scripts/admin list-members <id>` says « compte » for a claimed name, « libre » for one anyone holding the link can still take.
- Which group is that member in: `scripts/admin find-member "elo"` lists every member whose name holds the text, case and accents ignored, as the commands take them (group id, then the quoted name). `scripts/admin list-accounts` shows each account's members across groups, its signed-in devices and last visit.
- A wrong call prints that command's usage and exits 2; a refused one prints `concerts: <why>` and exits 1.
- Before acting on a member's account, check who is asking outside the app: a call, in person, or their usual WhatsApp number, never a message from an unknown number. `device-code` and `sign-out` print the members the account holds: check they are that person's.
- A member whose name was taken by someone else: `scripts/admin release <id> "<name>"` frees it (that account's push rows for it go, its calendar feed is renewed), then `device-code` for the member, or they tap it on the invitation.
- A member who cleared their browser or has no other device: `scripts/admin device-code <id> "<name>"` prints a code valid 1 h (claiming the name for a new account if it was free); send it as in [Lost phone](#lost-phone), without the sign-out.
- Rename a group: `scripts/admin rename-group <id> "<new-name>"` (the header members see).
- Delete a group: `scripts/admin list-groups` (its members and concerts), then `scripts/admin delete-group <id> "<name>"`, the name as listed: everything it holds goes.
- `delete-group`, `delete-member`, `merge-members` and `unfollow-venue` first write `backups/concerts-pre-<command>-<id>-<time>.db` (`bin/concerts` does, once the group, names or venue check out; `bin/admin` sets `CONCERTS_SNAPSHOT_DIR`) and print its path: `scripts/admin restore` on it undoes the command, losing what was written since. These snapshots are pruned with the nightly ones after 14 days. After a `rollback` to a binary from before this, admin refuses these four (« bin/concerts predates in-binary snapshots: redeploy »).

## Lost phone

A member's phone is lost or stolen: cut it off, then give them a way back in.

```sh
scripts/admin find-member "<name>"             # the group id and the name as written
scripts/admin sign-out <id> "<name>"           # every device of that account, its live code; feeds renewed
scripts/admin device-code <id> "<name>"        # a code valid 1 h; prints the members it opens
```

- Check who is asking first (Admin commands), then that the members printed are theirs.
- Send them, with the printed code and time:

```
Ouvre le lien du groupe sur ton nouveau téléphone, puis sous « Tu utilises déjà l'appli sur un autre téléphone ou ordinateur ? », tape le code 482 913 (valable jusqu'à 15 h 00). Pour tes autres groupes, ouvre leur lien une fois. Si tes sorties étaient dans ton agenda, l'adresse a changé : « Réglages » (la roue en haut) → « Mon agenda ».
```

- `sign-out` also cuts their other devices: each needs a code from the new phone (« Ajouter un appareil »).

## Monitoring

Sources alert the operator by push ([ADR 0018](decisions/0018-source-alerts-by-push.md)), once when a failure starts (again if it turns into any other kind than `down`: it needs a look) and once when it recovers, through `notify` (every 15 min, night included):

- a venue `down` (fetch failed, 429/503 included) 2 syncs in a row, so about 2 days late; `parser` (listing changed), `event_pages` (event pages without date) or `shrunk` (the listing lost over half its events) at the sync that sees it; the sync `stale`, no completed run for 36 h.
- the `backup`: `failed`, the nightly snapshot failed (at once); `stale`, no good nightly snapshot for 36 h. Only `nightly-backup`, the timer's command, records it: a `backup` by hand or before a deploy records nothing.
- What to do for each: [Venue agendas](#venue-agendas), [Backup](#backup). A failing source no longer followed loses its alert.
- An alert opens `/status`, « État du service » (also linked from « Réglages » for the operator): failing sources first, since when, runs failed and the next step, then the ok ones on one line with the sync's and backup's last good run, where alerts go now (or that they wait: no device), members' notifications, and under « Serveur » the errors since the last start, the database's free space and the running version (check it after `make deploy`). Only the operator's browsers see it; any other, including the operator's on a browser not signed in to their account, gets « Page introuvable »: sign it in with `scripts/admin device-code <group-id> "<name>"`.
- Members' messages (« Une idée, un bug ? », [ADR 0022](decisions/0022-reports-in-the-app.md)) reach the same browsers in a notification of their own, « Sorties : un message », and are read and answered on `/status`. « Reçu » with a text asks or promises and keeps the browser's details; « Fait » and « Pas retenu » erase them. Answering again, closed ones too, tells the author again. Without an operator or a browser of theirs, `notify` logs `members' messages pending` and they wait.
- After setting the operator or changing phone, prove the chain: « M'envoyer une alerte d'essai » on `/status`; the next `notify` run (15 min at most) sends « Essai : les alertes arrivent sur cet appareil » to every device of the account. The page then says « Dernier envoi … (essai) : transmis à N appareils, refusé par M »: a refusing device needs its notifications turned off and on again in a group (« Réglages »). « L'essai n'est pas parti » after 20 min with no send tried since: `notify` is not running ([Notifications](#notifications), `systemctl --failed`).
- « Les alertes ne partent pas » on `/status`: the last send was refused by every device while an alert waits; `scripts/admin logs` gives the push service's answer (a 403 for every device points at the VAPID key or the server's clock).
- « Notifications des membres » on `/status`: « refusé par N » is that many devices whose push service refused the last run's message; a refused message is lost unless the service asked a retry (then retried each run for a day). One device alone: its owner turns notifications off and on again; every device, with « Dernier envoi réussi » getting old: `scripts/admin logs` (VAPID key, server clock). A « Dernier envoi » hours old on a day with news is the sign `notify` stopped; a run cut short (time limit, database error) is not recorded either: `systemctl --failed`.
- « N erreurs depuis le démarrage » on `/status`: our own 500s, the last one's route; `scripts/admin logs` has each error's text. The count restarts with the service.
- Still needs ssh: an error's text (`scripts/admin logs`), and a server down.

```sh
scripts/admin set-operator <group-id> "<name>"   # alerts go to that member's account, every device of it
scripts/admin unset-operator                     # to nobody: they wait, logged by each notify run
scripts/admin sources                            # the operator, each source's state, failures in a row, last good read
```

- Without an operator, or with one whose account has no push subscription, `notify` logs `source alerts pending` and sends nothing.
- Not covered: the server down altogether, or `notify` not running (a stopped `notify` tells nothing): nothing alerts on those. Check by hand now and then:

```sh
curl -fsS https://concerts.example.com/healthz
ssh -T concerts@server 'ls backups'                # a pull-* or offsite-* left by an interrupted script: delete it
scripts/admin logs                                 # errors, failed backups
ssh -T concerts@server systemctl --failed          # a failed concerts-sync or -notify.service: see Venue agendas, Notifications
```

Usage has no metrics: it is read from the database and the week of logs the journal keeps.

```sh
scripts/prod-query "SELECT (SELECT count(*) FROM members) members, (SELECT count(*) FROM members WHERE seen_on >= date('now','-30 day')) seen_30d, (SELECT count(DISTINCT member_id) FROM push_subscriptions) push_members, (SELECT count(*) FROM push_subscriptions) push_devices"
scripts/admin logs week | grep -o 'route="[^"]*"' | sort | uniq -c | sort -rn  # requests per route
```

- `POST /g/{secret}/push` counts page loads of subscribed phones (each re-posts its subscription), not new subscriptions; `GET (unmatched)` is mostly bots (404).

## Venue agendas

`concerts-sync.timer` runs `concerts sync` daily around 06:00 (up to 1 h random delay, caught up after downtime): it imports the upcoming concerts of each followed venue into the groups following it ([design.md](design.md#prefill-and-venue-imports), [ADR 0011](decisions/0011-venue-imports.md)). Venues are compiled in; groups follow them only through these commands:

```sh
scripts/admin list-venues                     # keys, names, ids of the groups following each
scripts/admin follow-venue <group-id> mc2     # imported from the next sync
scripts/admin unfollow-venue <group-id> mc2   # snapshot, then deletes its imports nobody answered or edited
scripts/admin sync                            # run the unit now, then show its log
```

- `admin sync` starts `concerts-sync.service`: same sandbox as the timer's runs, it waits for a run in progress instead of starting a second one, and `rollback`/`restore` stop it. A run takes minutes (crawl delays); each venue gets 2 min (La Belle Électrique 3, Austra Rocks 1, RPO 1.25), the unit 17.
- Failed unit, logged as `venue failed` with the venue key and host: the site was down or too slow (`context deadline exceeded`), answered 429/503, or its page changed. Each venue is applied as soon as read, so the others were still imported. One failure is usually transient: the next run retries (alert `down` only after 2 in a row).
- `no date on any event page` (with `event page without date` warnings; alert `event_pages`): `prefill` no longer reads that venue's event pages; their times, prices and ticket links wait, retried each run. `event_pages_left` above 0 is normal for a few runs after a venue is followed (40 pages a run, about 10 for La Belle Électrique), and after the deploy of a migration that has every page read once more. Fix `internal/prefill` with a fixture of the page.
- `no dated item, or no valid upcoming one`, or a listing that no longer parses (alert `parser`), means the venue's parser broke: a listing with only past items is fine, but none dated or none valid is not. Fix: save the current listing (trimmed to a few items) over `internal/agenda/testdata/<key>.*`, adjust the venue's parser in `internal/agenda/parsers.go` until `go test ./internal/agenda` passes, then deploy. Until then that venue's imports just stop; nothing is deleted.
- `N upcoming events, M before` (alert `shrunk`): compare with the venue's site. Listed there but not read: fix the parser as above. Really gone (a season's end): nothing to do, the new size is accepted after 7 days, without « rétabli ».
- `missing=… checked=… gone=…` on `venue read`: upcoming imports no longer listed, their pages read, those marked « Plus annoncé par la salle » ([ADR 0021](decisions/0021-venue-notices.md)). One marked wrongly: its page no longer shows its date to `prefill.EventDates`; the tag goes when the listing has it again.
- Logs never hold URLs or a concert's text: per venue and group, counts (`inserted`, `updated`, `duplicate`, `kept`, `full`…). `full` above 0: the group has 400 upcoming concerts, imports wait.
- `data check` (one line per run, after the imports): per kind, a count and up to 10 concert ids (`<kind>_ids`) over every group's upcoming live rows. `same_ticket`: two rows the same day and time with one ticket link; `venue_spellings`: one venue spelled two ways the form reads as one; `tracking`: a ticket or listening link with `utm_*`, `fbclid`…; `glued`: an imported description with a capital inside a word (« LiveUne »), `glued_by_hand` the same on a hand-added row. WARN when any but `glued_by_hand` is above 0. Look: `scripts/prod-query "select id, group_id, source, venue, ticket_url from concerts where id in (…)"`. Fix an imported row in its parser or `internal/prefill`, with a fixture; a hand-added row (`source` empty, `venue_spellings` with one included) is the group's to edit. A false `glued` (an album like « OurHome ») tightens the rule with a test row, never an allowlist. `updated` jumps once after a deploy that changes a compiled address or MC2's outside halls: the import rewrites its rows.
- Cost of a run, to judge a change to the sync: `venue read` per venue and `sync done` for the run give `requests` (failed ones included), `bytes` (bodies read, decompressed), `compressed` (answers the site gzipped), `wait` (crawl delays) and `took`. Last week's: `scripts/admin logs week | grep 'sync done'`.

## Notifications

`concerts-notify.timer` runs `concerts notify` every 15 min (caught up after downtime): each push subscription gets one message merging what happened in its group since its last one; the first run from 10:00 (Paris) adds the day's reminders, the sync's changes, the venues' news and, in « Résumé », the day's other news, once per device (`push_subscriptions.daily_on`); no quiet hours ([ADR 0013](decisions/0013-web-push.md), [ADR 0019](decisions/0019-notifications-act-or-inform.md)).

```sh
scripts/admin notify    # run the unit now, then show its log
```

- A log line `notify` with `sent`, `gone` (subscriptions the push service dropped, now deleted) and `failed` appears only when a run sent something or failed; warnings name the push service's host, never the endpoint.
- Failed unit: a database error, or every send of the run failed (push services down or refusing, network). A busy push service (429, 5xx) is retried at the next runs; events older than a day are dropped.
- Who gets what: `scripts/prod-query "SELECT p.group_id, m.name, coalesce(m.own_push_kinds, a.push_kinds, 'todo added activity') AS kinds, p.notified_until, p.daily_on FROM push_subscriptions p JOIN members m ON m.id = p.member_id LEFT JOIN accounts a ON a.id = m.account_id"` (`own_push_kinds` NULL: the account's kinds; `''`: none for that group).

## Backup

`concerts-backup.timer` writes a consistent snapshot (`VACUUM INTO`) to `backups/concerts-<time>.db` every night (`nightly-backup`) and keeps 14 days; one that fails (e.g. full disk) removes its partial file and alerts the operator ([Monitoring](#monitoring)): look at `/status` for the free space, `scripts/admin logs` for the error, then `scripts/admin nightly-backup backups/concerts-<time>.db` clears the alert once it works. Copying them off the server is not set up yet: see [later.md](later.md#off-server-backups-and-failure-alerts).

Before a risky step, take one by hand (the file must not exist):

```sh
scripts/admin backup backups/manual-2026-11-17.db
```

Only `concerts-*.db` files are pruned: delete manual ones once done, they hold names and answers.

### A copy off the server

```sh
scripts/backup-pull                  # backups/concerts-<UTC time>.db.gz in the main checkout, even from a worktree
scripts/backup-pull /media/usb/gigs  # another folder
(umask 077; gzip -dc -- backups/concerts-….db.gz > copy.db)   # to open one; delete copy.db once done
```

- It takes a snapshot on the server, checks it there (`integrity_check`, a concerts database), downloads it gzip-compressed and proves it identical by its SHA-256, so the raw database never lands on the laptop; then it deletes the server's copy, even when interrupted, and names a `backups/pull-*` it could not delete.
- The default `backups/` (git-ignored) is created mode 700, and refused if group or others can read it. `git clean -fdx` and `git stash -a` in the main checkout delete or move it.
- The copy holds names, answers, the VAPID private key and the push subscriptions: whoever has it can read the groups and send notifications to members' phones (the key cannot be rotated yet: [later.md](later.md#vapid-key-rotation)). It holds no working group link (only their hashes), but it does hold working calendar feed addresses, which keep showing each member's future answers until `rotate-secret` clears them ([ADR 0015](decisions/0015-calendar-feed.md)). Keep it on an encrypted disk, out of synced or cloud folders and of the laptop's own backups, and delete it once no longer needed. The default folder thus needs the main checkout on an encrypted disk, kept out of synced folders and laptop backup tools; editors, indexers and agents read it too.
- Linux only as is (`sha256sum`, GNU `stat`).

## Leaked link

```sh
scripts/admin list-groups         # find the group id
scripts/admin rotate-secret <id>  # prints the new link; the old one returns 404 at once, data is kept
```

- Share the new link only where the leaker cannot see it; members open it and are still recognized (their account). A home-screen app keeps the old link: remove it and add it again from the new one (the message above). What the leaker already saw stays disclosed.
- Review every concert, ticket links included: the intruder may have added or edited them under any name, an existing one too, and nothing tells such a change from the real person's. Fix or delete them in the app.
- Then remove a name nobody in the group claims (`scripts/admin list-members <id>` shows each name's join date, last visit and activity): `scripts/admin delete-member <id> "<name>"`. Its answers and its messages to you go with it, whoever used it is sent back to the invitation, and its concerts lose « ajouté par », so review those first. Claimed names were out of the leaker's reach; free ones were not.
- Restoring a backup or `make rollback` brings the old secret back: run `rotate-secret` again afterwards.
- A lost database copy (see [A copy off the server](#a-copy-off-the-server)) holds no working group link, but its names and answers are disclosed, its VAPID key lets its holder notify members' phones, with no rotation yet, and its calendar feed addresses keep showing members' future answers: run `rotate-secret` on every group, which clears the feeds.
- `rotate-secret` clears the group's calendar feeds, which the old link let its holder read or create: members recreate theirs (the message above).
- Concert links (`/c/…`) survive the rotation and keep showing their public card; deleting a concert is the only way to cut its link.

## Restore a backup

```sh
ssh -T concerts@server 'ls backups'
scripts/admin restore backups/concerts-2026-11-16T040012.db
scripts/backup-restore backups/concerts-20261205T134159Z.db.gz   # a copy pulled by scripts/backup-pull
```

- Same steps as `rollback`, without touching the binary; the current database is kept as `data/concerts.db.pre-restore-<time>`. If a step fails, the service stays stopped and the message gives the command that starts it again.
- Never copy over `concerts.db` by hand while the service runs or next to a leftover `-wal`: SQLite writes the old WAL into the snapshot, corrupting it without any error.
- An older snapshot is migrated at startup; one from a newer binary is refused (`/healthz` fails, the reason is in `scripts/admin logs`).
- A copy from off the server: only one you pulled yourself (a tampered database can hold a secret someone knows). `scripts/backup-restore` takes a `.db.gz` (for a plain database: close what has it open, then `gzip -9k -- <file>`), refuses one decompressing to over 1 GB, uploads it decompressed as `backups/offsite-*` (never pruned), and checks it on the server: the SHA-256 against the local one, a concerts database, not from a newer version than the server's; it warns when the copy has no push subscriptions (`prod.db`, a dev database), then asks for confirmation on the terminal and runs `restore`. The upload is deleted on any refusal and once restored, kept and named if the restore fails or is interrupted.
- Snapshots hold the VAPID key and the push subscriptions: a restore may re-send the events of the last quarter hour before the snapshot; a member who turned notifications on since sees « Activer » again on the group page.
- Snapshots hold the source alert state too: one whose last sync is over 36 h old sends a false « La synchro n'a pas tourné » alert, then its recovery after the next sync. Likewise for the backup: a snapshot carries the previous night's, so one restored late in the day may give a false « Pas de sauvegarde » until the next nightly one; `scripts/admin nightly-backup backups/concerts-<time>.db` clears it at once. A rollback to a binary before source alerts starts their state afresh once deployed again.
- A snapshot older than a `rotate-secret` brings the old link back: rotate again (see [Leaked link](#leaked-link)).

## Change the base URL

- Change `BASE_URL` (https only) in `local.mk` and rerun `make install`; it stops and restarts the app.
- Add the site block it prints to the proxy, and remove the old host's.
- Group paths keep their secret: send each group its link on the new host. The account cookie belongs to the host: on the new one every browser is unknown and every claimed name locked, so each member needs a `device-code` ([Admin commands](#admin-commands)).
- If the old domain is dropped and could be registered by someone else, run `rotate-secret` for every group instead: old links would send their secret there.

## Uninstall

```sh
make uninstall
```

Remove the site from the proxy first (its socket goes away), and copy `backups/` off the server: the whole home goes.
