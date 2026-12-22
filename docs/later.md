# Later

Ideas not scheduled, grouped by what starts them, most worth doing first within each group. Each opens with its status: **Under way** (planned, its plan linked), **Ready** (worth doing as is), **Asked** (by the owner, to design) or **When** (the sign that brings it on). Production figures are dated; `scripts/later-figures` prints today's. Current design: [design.md](design.md).

## Risks

### Off-server backups and failure alerts

**When:** the owner brings it up; put off by choice (2026-12-05), don't propose it again before. A risk to close, not a feature awaiting a request. Only by hand so far: `scripts/backup-pull` and `scripts/backup-restore` ([operations](operations.md#a-copy-off-the-server)). Leads:
- First check whether the server is already backed up (host snapshots, a whole-server backup) and covers `/home/<name>/backups`, not the live database.
- Best fit: another machine pulls nightly with `rsync` and a key limited to `rrsync -ro /home/<name>/backups`; the server holds no credential, so a compromise cannot delete the copies. Its key needs a `command=` line, which `make key-add` (plain `restrict` only) can't write: add it by hand; key-add and key-remove keep other lines. Retention on the puller: about 14 daily, 8 weekly, 12 monthly.
- Without an always-on machine: restic to BorgBase or a storage box in append-only mode, pruned from a trusted machine.
- A periodic restore test (`PRAGMA integrity_check`, `list-groups`). The nightly backup on the server alerts the operator since slice 48 (failed, or none good for 36 h: [ADR 0018](decisions/0018-source-alerts-by-push.md)); a copy off the server would need its own alert, from the puller (its cron mail).

### VAPID key rotation

**When:** a leaked database or off-server copy, or before handing copies to another machine. Such a copy holds the VAPID private key: its holder can push to members' phones until the key changes. No command rotates it (a new key makes every subscription re-subscribe).

## Under way

### Accounts, the group link as an invitation

**Under way:** slice 43 shipped ([ADR 0017](decisions/0017-accounts-bound-to-the-browser.md)). Left for slice 44 ([plan](plans/accounts.md) while it lasts), deployed about two weeks after 43:
- Group pages move to `/g/{id}-{slug}` ([ADR 0016](decisions/0016-url-conventions.md)), behind the account; `/g/{secret}` becomes the invitation only, a member's GET redirected (303), POST served in place, htmx GET answered `HX-Redirect`; ADR 0016 amended.
- `/c` and `/n` resolve the group from the account alone; the `g<id>` cookie is dropped.
- The manifest's `start_url` becomes `/g/<id>-<slug>`: a rotation no longer strands a home-screen app.
- `rotate-secret` then cuts no member off, the leaker's own member included: `delete-member` removes it.
- The calendar feed moves to the account with [Several groups per person](#several-groups-per-person).
- Worth doing in the same slice: [readable concert URLs](#readable-concert-urls), under the same ADR 0016 amendment.

### Navigation and a « Comment ça marche » page

**Under way** ([plan](plans/navigation.md); the tab bar merged 2026-12-22, then « Réglages » and the help page). Asked 2026-12-22: make it feel like a real app, with thought-out navigation and a page explaining the features so members get the most from it. Brainstorm that day (navigation, feature discovery, product angles); the owner picked board A (bottom tabs) from the mockups. Found:
- No navigation that stays: the three views read as filters; other pages are left only by « ← » links, and the iPhone home-screen app has no back button.
- Settings misplaced: notifications and « Mon agenda » sit at the bottom of « Quoi de neuf », behind an unlabelled bell; other devices only by tapping one's own name.
- « + Ajouter une sortie » fixed on two views, inline on « À l'affiche ».
- Nothing explains the features, installing the app included; secondary features are little used (5 of 20 members with notifications, 1 calendar feed on 2026-12-12, about a third of past outings rated).

Recommended, in order:
- A bottom tab bar on every page (Liste, À l'affiche, Mes sorties, Nouveautés with its dot), one « + » the same everywhere; HTML and CSS only.
- The name in the header becomes « Réglages »: Notifications and Mon agenda (moved from « Quoi de neuf »), Appareils, [the group's members](#the-groups-members), Aide; a slot for a group switcher ([several groups](#several-groups-per-person)).
- A « Comment ça marche » page: one short section per feature ending in its action and the member's state (« activées ✓ », « 3 sorties à noter »), so it doubles as a checklist; linked from the footer, the welcome banner, « Réglages » and empty lists; an « Ajouter à l'écran d'accueil » hint outside the installed app. Kept true by reusing the pages' own buttons and a test that every link and quoted label exists. Then a WhatsApp message with its link, and the figures compared a month later.
- Rejected: a help page alone (settings stay hidden); a first-run tour (client JS, every member already onboarded).
- Independent of slice 44: templates build links from the group's base URL.

## Ready

### Notifications

**Ready:** left from the review of [Web Push](decisions/0013-web-push.md) (2026-12-04), most worth doing first. The aims: discover concerts, and think of getting tickets in time. Then, 1 member of 13 had turned notifications on, kinds `added reminders`; 2 of 16 on 2026-12-07; 5 of 20 on 2026-12-22.
- « Nouveautés des salles suivies », the discovery kind, stays off by default and comes only in the 10:00 run (decided 2026-12-05, kept by [ADR 0019](decisions/0019-notifications-act-or-inform.md)). If a member finds it too much: let each member pick the venues it tells (the group follows them all; La Belle Électrique was half the imports).
- A one-off message in the WhatsApp group about notifications, nothing to build. Brought on if subscriptions stay rare after slice 39's offer. Since slice 53 the 3 subscribers also get « Alors, Pomme hier ? » and news at night: a word on « Résumé » may go with it (owner's call).
- An on-sale reminder would help little: 1 concert of 170 had an on-sale date.
- A followed concert sold out: 12 upcoming concerts of 170 were « Complet ». Moved or deleted ones are told since slice 53 ([ADR 0019](decisions/0019-notifications-act-or-inform.md)).
- The operator's problem notifications: the backup alerts and the status page `/status` came in slice 48 ([ADR 0018](decisions/0018-source-alerts-by-push.md)). A test alert and refused alerts on `/status` in slice 50. Left: the sync alerting when `notify` has not run for an hour (a stopped `notify` is caught today only by a test alert that never leaves; proposed, not chosen, owner 2026-12-16); an outside uptime check for a server down or a stopped `notify` (an outside account; not now, owner 2026-12-16); an alert on low disk space, worth proposing if a backup ever fails for it (`/status` shows the free space).

### Left from the production data review (2026-12-04)

**Ready:** the review found duplicates, venue spellings, tracking links and bare prices (now prevented at the form and the import). Left, most worth doing first:
- Genres for MC2 and L'ilyade: no source (2026-12-07): MC2's categories, tags and « Genre » field and L'ilyade's classes and event pages say « Musique » only.
- Product questions, not bugs: MC2 imports humour, dance and theatre too, one card per date of a run; L'Ampérage's club nights read « ven. 04 déc. 00h00 – 06h00 », shown on the day after the evening one goes out.
- Rows saved before these rules keep their spelling, links and prices until edited (or re-imported, for rows the import owns).

## Asked, to design

### Concert visuals

**Asked:** the venue's poster on the concert page and in the card's stub, through a cached proxy (the CSP forbids third-party images); to build later as planned: [plan](plans/concert-media.md).

### Groups created by members

**Asked** 2026-12-12, after [accounts](#accounts-the-group-link-as-an-invitation), which it needs (a group belongs to someone). Today only the operator creates a group (`new-group`) and sets its venues. Leads:
- First step: any account already in a group creates one (« Créer un groupe » on the site's root), a few groups per account at most; the app spreads friend to friend and each group traces back to a known member. Open to anyone only if demand outgrows that circle (1 group of 3 active on 2026-12-07).
- Members pick the venues their group follows; every compiled venue is in Grenoble, so elsewhere « À l'affiche » stays empty until [cities](#cities-and-distance) or more venues.
- Per-group caps (prefill, rows) stop bounding abuse once groups are free: add per-account caps; the global prefill limit protects the server, not members.
- The public `/c/{token}` card would show anyone's text and ticket link under the operator's domain: a way to spread dubious links.
- A lost device in a group of strangers: the operator cannot vouch for them; the group's creator would, which reopens the « a member vouches » option ADR 0017 rejected.
- Legal notice, privacy policy and deleting one's group or account, once strangers' data is held on a shared personal server.

### Lists: public, per group, per person, dynamic

**Asked** 2026-12-12, to brainstorm (owner, visibility, where answers live). Lists that are public, per group or per person; dynamic ones (filters, aggregates); and the venues' concerts as lists too. Leads:
- Today's views are already lists: « Notre liste » a fixed one per group, « À l'affiche » and « Mes sorties » dynamic ones. A dynamic list is close to named [filters](#filters-on-the-lists) of the query string; « Tous mes concerts » ([several groups](#several-groups-per-person)) an aggregate.
- Unifying with the venues needs one shared events table that lists point to, instead of one imported row per group: rejected for now, see [several groups](#several-groups-per-person).
- Answers stay per group, never per list, else the cross-group leak of [several groups](#several-groups-per-person).
- Per-person and public lists need [accounts](#accounts-the-group-link-as-an-invitation); public ones raise the issues of [groups created by members](#groups-created-by-members) (dubious links under the operator's domain, legal notice).
- Suggested order: accounts; per-person lists, fixed or saved filters; public lists only when asked (1 active group). The shared events table (« À l'affiche » as a public list per venue) only if [several groups](#several-groups-per-person) ever accepts it.

### Cities and distance

**Asked** 2026-12-07, not designed yet. Today an event's place is a free-text `address`, NULL when unknown (16 of 161 upcoming imports on 2026-12-07, after the compiled venue addresses: 140 of 157 before), and the group's events are around Grenoble: distance pays off once the events or the members spread farther. Leads:
- Every event gets a city: from the address (the compiled venue list now holds each hall's address), else asked in the form.
- Each member picks their city, kept like their other settings.
- Filter or sort a list by distance from the member's city, in the query string like the [other filters](#filters-on-the-lists). Needs each city's coordinates: a geocoding service or a compiled table of cities is a new dependency, to approve.

### Readable concert URLs

**Asked** 2026-12-04; the views became English paths in slice 41 ([ADR 0016](decisions/0016-url-conventions.md)). Left: a concert is its numeric id (`/g/{secret}/concerts/{id}`), its card anchored `#c<id>`. Leads:
- Artist and date after the id (`/concerts/42-artist-2026-12-12`), the id still the key, the rest ignored; the bare id keeps working (ADR 0016).
- The `/c/{token}` share token stays as it is: it is an access key. Group pages leave the secret for `/g/{id}-{slug}` with slice 44 ([ADR 0016](decisions/0016-url-conventions.md)).

### An event's links: a source page and typed links

**Asked** 2026-12-22, in two slices, the first more useful. Recommended then, to confirm when planning:
- **A source page apart from the ticket link.** Since 2026-12-17 a pasted page (AgendaTrad, L'Ampérage, a sold-out La Belle Électrique) naming a link never read (HelloAsso, Shotgun, Reelax) stays the ticket link, so « Relire la billetterie » can read it again, and buying takes one click more; a HelloAsso or Shotgun ticket link cannot be read again at all. Production that day: 5 of 24 hand-added events are in one of these cases (3 HelloAsso, 1 Shotgun, 1 AgendaTrad). An optional field « Page de la sortie » (a column), filled by the prefill; « Relire » reads it, else the ticket link. Updates stay offered, never applied alone, so a member's corrections are kept; imports already have the daily sync.
- **Several links per event, each with a type.** Today `listen` holds one link per artist, worded by the event's genre. Each link would have a URL, a type from a short closed list (Écouter, Vidéo, Bande-annonce, Extrait, Site), guessed and editable, and optionally its artist. Cards keep one pill per artist; the event's page shows them all. No hand-added event was a film that day, so several trailers had not come up yet.
- Rejected: free-text tags (near-duplicates, as with genres); one list holding the ticket link and the source page too (each has its own role in the app and stays single).

### Comments on a concert

**Asked:** comments on a concert, private to the group (never on the public `/c/{token}` card). Out of scope so far ([design.md](design.md)): the group already talks in WhatsApp, so first check what a comment would add there (a note that stays with the concert: meeting place, who has the tickets). Needs moderation (delete one's own; a deleted member takes theirs) and, once [notifications](#notifications) are on, whether a comment notifies.

### The group's members

**Asked** 2026-12-16: a member wants to see who else is in the group. Today the full list shows only on the join screen (« Ton nom est dans la liste ? »), before one says who one is; a card names only those who answered. To settle: where it is reached once signed in (the device page, a link in the header), and whether it shows more than names and discs. Reveals nothing new: the join screen already lists every member to anyone with the link.

### A deploy kit shared with another project

**Asked** 2026-12-22: `deploy/` and the Makefile's install and deploy targets have a near-identical twin in another Go service of the owner; improvements made in one get lost to the other. Agreed so far: a dedicated repository holds the shared part (`lib.sh`, `keys.sh`, `site.caddy`, the core of `install.sh`, `uninstall.sh` and `admin`, a Makefile fragment, their tests), copied into each project by an `adopt.sh` with a header naming source and commit, as the template's `scripts/worktree/` are; each project keeps its own units, settings and admin commands beside it. Then concerts adopts it, the other project after. To settle: who owns the repository (it serves a personal and a work project) and its licence; teaching the template's drift check (`vendored.js`, template only today) a second source.

## Waiting for a sign

### Uses of the ratings

**When:** ~30–50 ratings from ~6 members; recheck around 2027-01-15 with `scripts/later-figures` against the baseline below (8 ratings for 26 past « J'y vais », about 31 %; 2 of 16 members subscribed). If the rate stays near a third after slice 39 (its ask and « Après mes sorties »), stop building on ratings. Debated 2026-12-04 by four reviewers (product, privacy, engineering, data), two rounds. Ratings were then only shown on cards. Data then: 7 ratings by 3 of 13 members for 21 past « J'y vais »; 197 distinct artists among 211 concerts (one real return); venue names spelled inconsistently; genre empty on 31 %. On 2026-12-07: 8 ratings by 3 of 16 members for 26 past « J'y vais ». The bottleneck is how few people rate, so:
- Cheap memory: when a member adds a concert, « déjà vu le <date>, un membre a adoré » for the same artist in the past, beside the duplicate warning; positive only, no names. The duplicate check matches artist + date, so this is a second lookup, artist only (exact apart from case).
- A one-off message in the WhatsApp group inviting members to rate the concerts they went to, and add the recent ones nobody added (a past date is accepted), nothing to build.
- At ~30–50 ratings from ~6 members (≈ autumn 2027): artist memory on cards; « Avis partagés » only name-free and from 3 raters; filter of my past by rating (mine only); a December group recap, positive only, never per-person ranks, possibly attendance only (no ratings needed).
- Dropped: taste affinity between members (ranks friends), recommendations and genre profile (no data, free-text genre), a count on the public card (identifies raters, crosses the public boundary), recent ratings feed (near comments, shows a « détesté » next to a name), watching an artist (artists almost never return), sharing a rating to WhatsApp (the group already talks there), ratings visible to me only (removes the social reward), back-filling ratings of concerts before the app.
- Already done: clearing my rating (tap the pressed one); deleting a member or concert takes its ratings.

### Prefill: an hour off on MC2 pages?

**When:** seen again; keep the page's URL and its `startDate`. Seen once (2026-12-04): prefill gave 19:00 for a 20:00 concert on an MC2 event page. Not reproduced the same day on three live pages (winter and summer offsets, a recurring date: `startDate` carries the right offset, read as 20:00; fixture `internal/prefill/testdata/mc2.html`). MC2's pages aren't read by the sync.

### Sync: retry a ticketing page that failed

**When:** imports are seen missing a description or on-sale date because their billetterie failed during the sync (5xx, reset, timeout): today such a hop is stored as read and never retried, « Relire la billetterie » covering the member who cares. A retry would need a cap (a count of failures per row, say) so a page broken for good isn't fetched every run.

### Sold-out concerts that keep their billetterie link

**When:** a member finds the billetterie's « Complet » page where Reelax still sold places; then read the venue page again when an import turns sold out. A La Belle Électrique concert saved with its billetterie link before selling out keeps it: the billetterie's page then says « Complet » and names no Reelax link, and an event page read once is never read again, so a Reelax link also stays after the billetterie reopens (accepted 2026-12-06).

### Prefill: L'Ampérage pages without a ticketing link

**When:** a member asks for those descriptions. L'Ampérage's PERFORMA pages link Experimenta's festival ticketing, which the app does not follow, and their pages were not checked for a description block (2026-12-06).

### Prefill: a pasted Shotgun link found among the imports

**When:** members keep pasting Shotgun links of concerts a followed venue already imported (slice 20): today they get the Shotgun message and no field, then the duplicate warning at save. The pasted link matched exactly against the group's upcoming imports' `ticket_url` (one query, nothing fetched) could open the existing concert instead, with « Voir ce concert ». Only helps for venues the group follows.

### Filters on the lists

**When:** a list gets long to scan. Beyond « Mes sorties », the genre filter of every list (kinds of outings included) and the venue filter of « À l'affiche », criteria to settle, e.g. the hall on « Notre liste » (hand-added concerts have no announcing venue), who goes or is interested. Filters live in the query string, like `genre`, `past` and `venue`. Another answer to the long list than [a window on « À l'affiche »](#a-window-on--à-laffiche-).

- Already done: genre by family (`internal/web/genre.go`), on every list, one selector since slice 29; the selected venue toggling off.

### Several groups per person

**When:** a second group is active: 1 of 3 on 2026-12-07 (the others had one member and no event), 2 of 3 with events on 2026-12-22, so the sign may have come; re-weigh after slice 44. Wanted: answering once for a concert present in several groups, the answer shared with all of them. Friends, colleagues: each link gives an independent member, possibly under another name, and no group sees anything of another. Beyond switching between them ([design.md, slice 13](design.md#slices)):
- Shared answers: venue imports give one row per group, so this needs the account linking members ([ADR 0017](decisions/0017-accounts-bound-to-the-browser.md)) and a cross-group match of concerts (the import's same-bill rule works within one group); a wrong propagation would show colleagues a concert one goes to with friends.
- A « Tous mes concerts » view across one's groups, as a personal agenda: read-only, since answering needs a group. Its length meets the same limit as « À l'affiche ».
- The calendar feed ([ADR 0015](decisions/0015-calendar-feed.md)) is per member of one group: with the account linking members, its token moves to the account (one feed across groups), a migration, and a re-subscription if the URL changes.
- Concerts shared between groups: one row seen by every group instead of one per group, so an import or an edit is done once. Each group keeps its own answers; the shared fields (date, links, price) then change for all groups at once, so who may edit them needs deciding.
- « Quoi de neuf » across one's groups (asked 2026-12-17; 2 of 10 accounts in several groups then). Smallest step first: the « du nouveau » dot beside each group in « Autres groupes » and on the site's root, from each group's own `data-latest` and seen time, nothing merged. A merged page costs more: « seen » is per member (a move to the account, or opening it marks every group seen), it would rest on the account cookie alone and mix groups on one screen (the leak below), and its answers, « Bientôt » and notification settings each need their group's links.
- My other groups see which concerts I go to: the same person link as shared answers, plus a per-member choice of which groups may see it, off by default (it breaks « no group sees anything of another »).

Brainstorm of 2026-12-05 (privacy, UX and data-model angles); then 1 active group in production, so no demand yet:
- « No other leak » cannot be fully kept against someone in both groups: two answers at the same instant (`answered_at`, « Quoi de neuf », pushes) and « N y vont » moving on both public cards show the two members are one person. The UI must say so.
- Recommended smallest version, nothing stored: on an imported concert's page, « Répondre aussi dans <groupe> » when the account is a member of that group (the per-group cookie goes with slice 44) and that group has a live row with the same `(source, source_id)`; one tap answers there as that group's own member. Never a fuzzy match (`sameBill` stays within one group), never a row created in the other group (it would expose this group's agenda), status and rating copied but never `ticket` (spare tickets are offered to one group). No new link between members.
- Rejected for now: a stored person link with automatic fan-out (`persons`, `members.person_id`, one more write in `SetStatus`): a new ADR, a person graph in a database leak, and a wrong match leaks. A shared `events` table with per-group links is worse: nearly every store query and a data migration, hard to undo; if ever wanted, do it before [event groups](#event-groups-festivals-series).
- UX view: only members of several groups gain, one tap per concert; a read-only « Tous mes concerts » built from the account's groups may be worth more.

### A window on « À l'affiche »

**When:** its cards prove too long a list. The next 3 months, then « Afficher la suite », as `?past=all`: at 180 cards over 12 months, desktop Chromium throttled 4× scrolled it at 58 fps (59.6 with the former compact rows); a phone may differ (`make measure-scroll PAGE=listings`). The length to scroll may matter more than the frame rate; [filters](#filters-on-the-lists) are the other answer.

### Calendar subscriptions: more feeds, other formats

**When:** members ask for it, or subscriptions stay rare. On 2026-12-12, 6 days after launch, 1 member of 16 had a feed ([ADR 0015](decisions/0015-calendar-feed.md)). Ideas reviewed then, none recommended yet:
- « Dernière lecture par ton agenda : il y a 3 h » under « Mon agenda »: a `members.feed_read_at` written on each fetch. It tells a member their subscription works (Google on a phone needs sync turned on), and tells us how many feeds are live; the logs show fetches, not whose.
- A feed of « Notre liste »: 180 upcoming concerts then, too many for a calendar; and ADR 0015 dropped giving every member's answers to each subscriber's provider. Without answers, only the clutter remains.
- A feed of « À l'affiche »: longer still, and venues often publish their own; worth it filtered (a venue, a genre), as [filters](#filters-on-the-lists).
- Other formats: `.ics` is the one every calendar reads; CalDAV is heavy for a read-only feed. RSS or Atom would fit « Quoi de neuf », which Web Push covers already.

### Carpooling

**When:** the group asks for it. Once « J'y vais » is set, an optional « Je propose / Je cherche un covoiturage » on the concert page only (`statuses.carpool CHECK IN ('offer','seek') NULL`), shown as a mark by the name; no seats or departure city, the arranging stays on WhatsApp. Same shape as tickets (slice 17): reuse their mechanism.

### « Je viens avec … »: guests

**When:** the group asks for it. Once « J'y vais » is set, an optional small count of guests, shown by the name and added to « N y vont », the public card's included. Unlikely to be kept up to date (nothing prompts it), and ambiguous next to spare tickets (three tickets: two guests, or two spare?): settle that first.

Asked 2026-12-04: name the guests who aren't in the group, « Je viens avec Amara et Kenji », rather than a bare count. Free-text names shown by mine, counted in « N y vont »; whether the public `/c/{token}` card shows the names or only the count is to settle (names of people who never joined the group).

### Other kinds of events

**When:** a private outing is added (its address goes public), or members trip on the kinds below. Done in slice 38 ([design](design.md#slices)): a member's genre makes its own filter, the wording says « sortie », the app is « Sorties »; in slice 51, films, plays and shows get a link worded for them (« Bande-annonce », « Voir un extrait »). Left:
- Outdoor outings (hikes), bars and outings at someone's home: deferred by the owner on 2026-12-16, not in the group's next months. A member's kind keeps « Écouter » and an artist search until then (a « Bal folk » is a concert).
- Privacy: a private outing (a dinner at someone's home) puts its address on the public card, the `.ics` and the map link: no public card, or no address on it.
- A film or play title with a spaced « + » or « / » (« Roméo + Juliette ») splits into two pills, as a line-up does: accepted while rare.
- A per-group table of kinds members manage: rejected unless the kinds' chips get noisy.
- Typo duplicates (« Randonée » beside « Randonnée ») make two chips; the form's suggestions only reduce them.
- Imports' odd tokens (« Musique », « Arts visuels ») stay « Autres »; a venue announcing other kinds would need keywords or its own rule.
- The picker's label « Genre » over kinds (« Randonnée » is no genre): to test with members.

### Event groups (festivals, series)

**When:** a real festival floods « Notre liste » (10–40 cards at once). Brainstorm of 2026-12-05:
- Smallest version: a festival is one card spanning several days, line-up in its text, a case of [other kinds](#other-kinds-of-events); answers per day only if asked.
- Asked on 2026-12-16 (Les P'tites Nuits, two evenings): members go to one evening or both, and look for or offer tickets per evening. One card per evening covers it today (the AgendaTrad page prefills both, the second redated); a festival card would have to keep answers and tickets per evening.
- One card per day from one link, sketched the same day: when the prefilled page gives a range (AgendaTrad's « du … au … », of which `agendaTrad` keeps the first date; other sources' end dates not checked), the add form offers « Une carte par jour » with the days to tick; each card gets the name plus the weekday (« Les P'tites Nuits · vendredi »), that day's date, the same ticket link and price, and only the description lines starting with that day (« Vendredi : … »), else all of it. Open: later days' time (often only the first is given: copied, to check), stage-and-bal weekends (days of workshops: hence ticking), naming. Production that day: no hand-added card shares its ticket link with one on another date (20 live hand-added; one shared link, from an import): build it when a second multi-evening event is added.
- Event name and artists as separate fields (form: a name, then one input per artist; display joins them), instead of `validate.Lineup` reading « Event : A / B » out of one title. Raised 2026-12-16; waits because imports still get one string per listing, so parsing stays, only moved to import time, and a migration would have to split all 252 titles (60 multi-artist, 23 hand-added) by the same rules. Build it with festival cards or once members trip on the title rules (« : » with one name after it stays whole).
- A theme or series tag overlaps the genre and venue filters. If wanted anyway: `series (id, group_id → groups, name)` and `concerts.series_id NULL ON DELETE SET NULL`, per group; the public card never lists a series' other events (one shared link would reveal the group's agenda).

### A public API

**When:** another service is to be built on this one (a bot, another front end): a documented, stable and versioned API (JSON, error format, pagination) rather than scraping the HTML. Settle first what it exposes and how it authenticates: the group secret ([ADR 0002](decisions/0002-secret-link-identity.md)) would give full access to the group, so a read-only token per group may be the start.

### Time zones

**When:** a concert abroad or a member living in another time zone shows up. Today every date and time is Paris wall clock (`validate.Paris`), the same for everyone. Limits:
- A concert outside Paris's zone gets a wrong `.ics` export: its time is read as Paris time before the conversion to UTC. Fix: a time zone per venue or per concert.
- A concert turns past at midnight in Paris, not the member's midnight (about 18:00 the day before in New York).
- Revision history timestamps are Paris time, with no zone shown.
