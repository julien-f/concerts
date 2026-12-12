# Design

Living document: each slice updates it. Each section stays under 40 lines; what doesn't guide the code doesn't go here.

## Need

A WhatsApp group of friends (5–30 people) shares concerts and sees who goes to what.

## Solution

- A web app opened through one secret link per group: `/g/<secret>`.
- No sign-up: joining from the link (a free name or a new one) creates an account bound to the browser, which then locks that name; another device signs in with a code ([ADR 0017](decisions/0017-accounts-bound-to-the-browser.md), slice 43).
- A daily job imports the agendas of the venues a group follows, shown « À l'affiche » while upcoming, beside the group's own concerts; once someone answers, also in the group's list, « Notre liste » (slices 12, 14, 21).
- The link is an invitation: anyone holding it can join under a new name or a free one, never a claimed one; if it leaks, the secret is rotated.
- Members see a footer: « Code source » (the repository) and, when `local.mk` sets `CONTACT_URL` (compiled in: no root, nothing in the repository), « Une idée, un bug ? » (`mailto:` or `https://`, e.g. `wa.me`); members rarely have a GitHub account. The public concert page has no footer.
- One can belong to several groups: an account holds one member per group, listed under the group name (slices 13, 43).
- Go, single binary under systemd on a shared personal server, run by a dedicated user from its home, behind Caddy over a Unix socket ([ADR 0008](decisions/0008-deployment-under-a-home-user.md)).
- Public repository on GitHub. The pre-commit hook is the safeguard (what it runs: [CLAUDE.md](../CLAUDE.md#commands)); a GitHub workflow reruns `make check` on pushes to `main` and on pull requests, a backstop for contributors who skip the hook, never the only place a check runs. `make deploy` runs govulncheck first, so a vulnerability published since, or newly reached by a code change, still blocks a deploy. CI uses the latest Go 1.26 patch, so `go.mod`'s `go` line is a minimum, not bumped for each Go security release; Dependabot opens one grouped pull request a week for Go modules.
- UI in French (`lang="fr"`); code, docs and commits in English.

## Out of scope

- WhatsApp bot ([ADR 0003](decisions/0003-no-whatsapp-bot.md)); passwords, email sign-in and passkeys ([ADR 0017](decisions/0017-accounts-bound-to-the-browser.md)).
- Images (posters, avatars), comments, analytics.

## Secret link threat model

- **Secret**: 16 bytes from `crypto/rand` (128 bits), base64url without padding; guessing is infeasible.
- **Storage**: only the SHA-256 of the secret, under a unique index; lookup by hash. A database leak does not reveal working links.
- **Leaks through the browser**: `Referrer-Policy: no-referrer`; `X-Robots-Tag: noindex`; group pages send `Cache-Control: private, no-cache`.
- **Leaks through the server**: request logs record the matched route pattern (`GET /g/{secret}/concerts/{id}`, `GET /c/{token}`), never the raw path, so no spelling (`//g/…`, `/./g/…`) can leak the secret; no IP addresses. The reverse proxy writes no access log for the site. Its error log does record the path when the app cannot answer: not on a deploy (requests wait in the socket), but during a rollback, a restore, a crash loop or an install; it goes to the journal, readable by root and, depending on the distro, the `adm`, `wheel` or `systemd-journal` groups.
- **Leaks through features**: the `.ics`, the calendar feed and Google Agenda's « add event » form get the event's artist, date, venue, address, public concert page (`/c/<token>`) and ticket link only (the feed has a token of its own, below); preview images are static files, outside `/g/`; the prefill fetcher sends no cookie or `Referer`; the « Voir sur la carte » link sends only venue and address to OpenStreetMap; « Écouter » sends only the artist to YouTube, unless it opens an artist's own link (a member's or a venue page's, on a listening site only), which the page never loads: a tap opens it; absolute URLs come from `CONCERTS_BASE_URL` (`http(s)://host` only, checked by every command that prints a link), never from `Host`.
- **Account cookie** `account` (slice 43, [ADR 0017](decisions/0017-accounts-bound-to-the-browser.md)): `HttpOnly`, `SameSite=Lax`, `Path=/`, `Secure` when the base URL is https (`serve` logs a warning for a plain-http one outside localhost), `Max-Age` 400 days, refreshed by a GET at most daily per device. It holds the device's random token (128 bits; only its SHA-256 is stored); the device's account gives the member in each group. It opens every group of its holder: a stolen device acts until the operator's `sign-out`.
- **Device codes**: 6 digits, single use, 10 minutes (the operator's: 1 hour), one live per account, stored as SHA-256; shown with `Cache-Control: no-store`, typed only on a group's invitation (POST body, never a URL) and accepted only for an account with a member there. 20 failures within 10 minutes close code entry for that group for 10 minutes (in memory; no IP is kept): a guesser gets at most 2·10⁻⁵ per 10-minute code; a member can only delay their own group.
- **Old cookies** (before slice 43): a group cookie `<secret>.<member id>` is forgeable by anyone holding the link, so the migration claims only members still free, never joins a claimed one, then rewrites it to `<secret>.`; the former `member` cookie is expired on sight. Removed 400 days after deploy.
- **Public concert link** ([ADR 0009](decisions/0009-public-concert-link.md)): a concert page's address is `/c/<token>`, so what members copy or share (address bar, share sheet, « Partager ») never holds the secret.
  - Token: 12 random bytes in hex (96 bits), per concert, stored in clear (it must be rendered into links); a database leak exposes only public cards. It never rotates: deleting the concert is the only revocation.
  - Without a valid group cookie, the page is the public card: concert facts and a count of members going, no group name, member names or link into the group. Unknown and deleted tokens give the same 404 page (« Sortie introuvable », no group header, then on its own line « Pour revoir notre liste, ouvre le lien du groupe dans WhatsApp. »), cookie or not; the response varies on `Cookie`.
  - Group cookie `g<group id>`: `<secret>.` (a member id followed the dot before slice 43; slice 44 drops the cookie), `Path=/` (slice 13; `/c` before), other attributes as the account cookie; refreshed by every GET under `/g/<secret>`. It is a bearer credential like the link, sent with every request to the host (static files, `/healthz` included); neither the app nor the proxy logs cookies. On `/c` it is parsed strictly, resolved like the link and must name the concert's group, else the card; the account cookie then gives the member. The member page they unlock holds the secret in its links and forms, never in its address.
  - Links sent before this slice carry the secret: rotate once after deploying it.
- **Calendar feed** (slice 37, [ADR 0015](decisions/0015-calendar-feed.md)): `/agenda/<token>/concerts.ics`, one per member, a token of its own (96 bits, stored in clear so the address can be shown again) that opens nothing but the feed; the provider then holds it, the group name and the member's answers. A lost database copy holds working feed URLs: rotating the group secret clears the group's feeds, since the group link lets its holder read or create any member's feed.
- **Other groups** (slice 13, 43): the main page of group A lists the account's other groups, each linked through its group cookie's secret (named without link when the browser lacks it); the site's root lists them all (slice 42).
  - Only displayed, never an identity or an authorization in A. At most 10 cookies looked at per request (client-controlled), each a lookup by secret hash that must name the cookie's group.
  - Nothing leaves the browser that holds both: the CSP (`default-src 'self'`, `frame-ancestors 'none'`), `Referrer-Policy: no-referrer` and `SameSite=Lax` ensure it; relaxing any of them must weigh this list. A hostile group page gets the visitor's other groups rendered in the visitor's browser only. A screenshot shows the names; a long-press « copy link » copies another group's secret.
  - Shared phone: « Se déconnecter de cet appareil » forgets the account, its groups and this device's notifications; the next person joins with their own name or a code. A tablet shared by two members needs a code at each switch: one account per browser, accepted.
  - No `__Host-` prefix (it would stop a sibling subdomain from planting cookies): it needs `Secure`, so development would use other names; the operator picks a host without untrusted siblings.
- **CSRF**: every state change is a POST behind `http.CrossOriginProtection` (lets GET through; trusts `Sec-Fetch-Site`, else compares `Origin` with `Host`, so the proxy must keep `Host`). The prefill GET triggers an outbound fetch but needs the secret and is rate-limited.
- **Abuse with a leaked link**: per-group caps (see Data model) bound what it can store. At the row cap a create purges old concerts, so a leaked link can flush the undo history and the past, as deleting everything then creating and deleting already could; likewise 20 edits flush a concert's edit history. Backups are the remedy. Server read, write and idle timeouts; request bodies capped at 64 kB.
- **SSRF** (prefill): the resolved IP of every connection, redirects included, must be public unicast (IPv6 within `2000::/3`, special-purpose ranges excluded) on port 80 or 443; no proxy, no keep-alive, 3 redirects, 8 s per page and 10 s per read (a slow first page leaves less to the hop), 1 MB of `text/html` or XHTML; one hop at most, only to a link a site rule built on a pinned host (`hopHosts`: the billetteries of La Belle Électrique and La Source; never one AgendaTrad names, as anyone publishes there), so one limiter slot covers two pages; a Shotgun or HelloAsso link is never requested (`prefill.Unreadable`): pasted, it takes no limiter slot, and a site rule's is kept unread; so is a Reelax link (`prefill.Resale`, the resale a sold-out Belle Électrique page links), saved or pasted, as nothing about the concert is there; visible text is kept only for a host with a site rule (exact match on the final host, after redirects), at most 5,000 nodes; fetch errors are logged with the host only (a pasted group link must not reach the logs); one fetch in flight and 10 a minute per group, 2 in flight overall. « Relire la billetterie » reads the ticket link's page (an import's included, but never a Shotgun or Reelax link) the same way, from the web process under this limiter, not the sync's crawl delay.
- **Venue agenda import** (slice 12): once a day, 1 to 8 listing pages per followed venue plus at most 40 event and ticketing pages a run (the billetterie an event page names counts as one more; time, price, ticket link, address, description, on-sale date), only to hosts compiled into the binary (the venue's site and, for La Belle Électrique and La Source, its `billetterie.` host), carrying no group data. Same dial checks as prefill; https only, redirects (3), pagination links and the hop to a billetterie only to the venue's site hosts; 30 s, 2 MB refused rather than cut, the venue's media type; no cookie or `Referer`; at least 3 s between requests to one host (more where robots.txt asks), counted from that host's last answer, a 429 or 503 stops the venue for the run.
  - A hostile or compromised venue site can plant plausible concerts « À l'affiche »: validated as the form, at most 200 per venue and run and 400 upcoming per group; a ticket link only to the venue's site or a ticketing site listed for it, else the event page. Members see « annoncée par <Source> » and must answer before it reaches the list.
  - A group's followed venues say a little about it: only the operator sets them, from the CLI; members see them in « À l'affiche », nothing outside the group does.
- **Web Push** (slice 22, [ADR 0013](decisions/0013-web-push.md)): the server calls browser-given endpoints, only on known push service hosts, https, no port or credentials, through prefill's dial checks, no redirects; logs name their host only (an endpoint is a capability). Payloads are encrypted for the browser and carry names, artists and a path, never the secret (the server has only its hash: a group-level click goes to `/n/<group id>`, which the group cookie resolves). The VAPID key is in the database and its snapshots. One browser's endpoint is stored once per group it subscribed in, so a database leak links its members across groups (no group sees it).
- **Accepted risks**: anyone with the link can join under a new name, or take a name never claimed (its owner then asks the operator: `release`); a claimed name needs its owner's device or the operator's code. A member's only device lost or signed out needs the operator, who checks who is asking outside the app. Link previews in other messengers hand the link to the messaging provider (Telegram, Discord, Slack fetch it from their servers): for the group link, the picker and its names, fixed by rotating the secret; for a concert link, only the public card. Anyone given a concert link sees the card for as long as the concert exists.

## User journeys

1. **Join**: tap the link in WhatsApp → invitation → tap one's free name, or type a new name → main screen, with a banner saying the name is now this device's, once. Later visits skip the invitation (account cookie). Already a member on another device: « Ajouter un appareil » there, then type the code on the invitation. Opening a concert link after the group link but without identity, the concert page shows « Choisis ton nom pour répondre », and the invitation returns to that concert (`next`); the add and edit forms send there too, with `next`.
2. **Add**: tap « Ajouter une sortie » (fixed at the bottom on a phone but on « À l'affiche » or a short screen, beside the filters on a computer) → paste a ticket URL, tap « Pré-remplir » → check or type the fields → « Enregistrer » → main screen at the new card (outlined, tagged « Ajoutée »: not colour alone), with a banner « Sortie ajoutée » and « Partager » (the share sheet, else WhatsApp, with artist, date and the concert link; [ADR 0010](decisions/0010-share-sheet.md)).
3. **Respond**: on a card, tap « Ça m'intéresse » or « J'y vais »; tapping the active one clears it. The status block updates in place (htmx) or after a full reload (no JS).
4. **Plan**: filter « Mes sorties »; open a concert → « Écouter » opens the artist's own link (Spotify, YouTube, SoundCloud, Bandcamp, Deezer, Apple Music) or else searches the artist on YouTube (one « Écouter <artiste> » per artist of a line-up written with a spaced « + » or « / », the separator prefill joins the performers with); « Ajouter à Google Agenda » opens Google's « add event » form, « Agenda de l'iPhone, Outlook… » downloads its `.ics`; « Billetterie » opens the ticket link. Or once and for all: « Quoi de neuf » → « Mon agenda » → « Mettre mes sorties dans mon agenda », then subscribe (Google Agenda, iPhone and Mac, or the address pasted into any calendar): every concert I go to or that interests me (« Peut-être ») stays in my calendar, kept up to date.
5. **Fix**: open a concert → « Modifier » (banner with « Annuler ») or « Supprimer la sortie » (banner « Sortie supprimée pour tout le groupe : <Quoi>. » with « Annuler la suppression »). A bad edit noticed later: « Voir l'historique » → « Revenir avant cette modification ».
6. **Another device, a shared phone**: the header's name → « Cet appareil »: « Ajouter un appareil » (a code for the other device), « Se déconnecter de cet appareil » (→ invitation). A lost only device: the operator ([operations.md](operations.md#lost-phone)).
7. **Invite a friend to one concert**: copy the concert page's address (or share it; under « Partager », « Le lien montre la sortie, pas les noms du groupe. ») → the friend sees the public card, under « Un ami t'a envoyé cette sortie. »: the concert, « Billetterie », its « Agenda » links and how many members go, nothing of the group. A member whose browser never opened the group link sees the same card, with a hint to open it once.
8. **Spot**: filter « À l'affiche » (every upcoming concert, the group's and those announced by the venues it follows) → « Ça m'intéresse » or « J'y vais » on an announced one → it joins « Notre liste » for everyone.
9. **Operator**: [operations.md](operations.md).

## Screens

Mobile first (390 px), one column, max 40 rem wide. From 48 rem (computers, and tablets: a portrait iPad is exactly 48 rem) the column is 56 rem and the main screen, concert page and form use the width (below). Landmarks `<header>`, `<main>`, `<nav aria-label="Filtre">`. Header on every group page: group name, the « Quoi de neuf » bell (member pages, below) and « <Nom> ⇄ », a link to « Cet appareil » named « <Nom>, cet appareil » (44 px target). `<title>` starts with the banner or « Erreur » when there is one, so no-JS screen-reader users hear it after a redirect. The account banner (`?account=new`, set by the join that created the account, or a migrating page load itself; any member page, from the layout): « Ton nom est maintenant réservé à cet appareil : personne d'autre ne peut répondre à ta place. Pour ouvrir l'appli ailleurs (ordinateur, app sur l'écran d'accueil), touche ton nom en haut puis « Ajouter un appareil ». » with « Cet appareil »; not after a code sign-in, nor on the next visit.

### Invitation (`/g/<secret>`, `/mine` or `/listings` without identity)

```
┌──────────────────────────────┐
│ Rejoindre Les copains        │  h1
│ Ce lien est une invitation : │  hint
│ garde-le entre vous.         │
│ Ton nom est dans la liste ?  │  names never claimed only;
│ Touche-le                    │  heading and list absent
│ ┌───────────┐  ┌───────────┐ │  when none; disc first,
│ │ (L) Léa   │  │ (N) Nina  │ │  hidden, left-aligned
│ └───────────┘  └───────────┘ │
│ ── Pas dans la liste ? ───── │
│ Ton nom [_________________]  │  a claimed name typed:
│ Ce nom est pris : si c'est   │  « Ce nom est pris : … code
│ toi, utilise un code…        │  … » + initial suggestion
│ [        Rejoindre         ] │
│ ── Tu utilises déjà l'appli  │  code section; first when an
│ sur un autre téléphone… ? ── │  old cookie named a claimed
│ Code à 6 chiffres [______]   │  member (« depuis la mise à
│ [     Valider le code      ] │  jour : demande-lui un code »)
└──────────────────────────────┘
```

- Each name follows its member's disc (initials and tone, as on the status lines; 24 px), `aria-hidden`, so a button's name is the first name alone (slice 35). A typed free name offers « C'est moi », which claims it.
- Code field `inputmode="numeric" autocomplete="one-time-code"`, spaces accepted, its hint « Sur ton téléphone, touche ton nom en haut, puis « Ajouter un appareil » », its error (« Ce code ne marche pas : … », « Trop d'essais, réessaie dans 10 minutes. ») tied with `aria-describedby`.

### Cet appareil (`/g/<secret>/device`)

- « Sur ce téléphone ou cet ordinateur, tu es <Nom>. »; « Ajouter un appareil » (POST) shows the code « 482 913 », « Valable jusqu'à 14 h 32 » and the steps, saying it serves this phone's home-screen app too; reloading makes another (`no-store`).
- « Se déconnecter de cet appareil » → a confirmation (no JS needed); on the account's last device: « C'est ton seul appareil : pour revenir, il faudra demander à l'organisateur du groupe. » `push.js` drops the browser's subscription first.

### Main (`/g/<secret>`, « Mes sorties » `/g/<secret>/mine`)

```
┌──────────────────────────────┐
│ Les copains       ▲•  Léa ⇄  │  ▲ bell: « Quoi de neuf »; • dot
│ du concert                   │  if unseen news on this phone
│ Autres groupes : Collègues   │  other groups opened here, if any
│ ✓ Concert ajouté [Partager]  │  banner after add / delete
│ or [Annuler la suppression]  │
│ Notre liste  Mes concerts  À…│  view tabs, aria-current=page,
│ ‾‾‾‾‾‾‾‾‾‾‾                  │  a segmented control, the current on paper; one row at 390 px
│ [Genre : tous ▾]             │  genre selector (popover)
│ Alors, Pomme hier ?          │  the ask: my newest unrated
│ [J'ai adoré][J'ai aimé] …    │  « J'y vais », 1–3 days back
│ MARS 2027                    │  h2 per month (h1 = group)
│ ┌────┬─────────────────────┐ │
│ │sam.│ Fontaines D.C.      │ │  h3 linking to the concert; stub
│ │    │                     │ │  in its genre family's fill;
│ │ 14 │ 20 h · Zénith Paris │ │  stub aria-hidden, so <time>
│ │mars│ · 29–32 € Billets ↗ │ │  keeps the date visually hidden;
│ │    │                     │ │  price if set, nowrap with « · »;
│ │    │                     │ │  « Complet » tag if sold out;
│ │    │                     │ │  « Billets ↗ » if upcoming+link
│ │    │ Post-punk, Rap      │ │  genre if set, its own line
│ │    │ ●● Y vont : Léa, toi│ │  discs (aria-hidden) + names,
│ │    │ ◌ Intéresse : Sam   │ │  on shared wrapping lines, names
│ │    │ ▭ Places en trop : …│ │  alphabetical, mine « toi » last;
│ │    │                     │ │  spare places upcoming only
│ │    ├─────────────────────│ │  strip under a line:
│ │    │ [★ Ça m'int…|✓ J'y…]│ │  one two-half segmented control,
│ │    │                     │ │  role=group "Ma réponse",
│ │    │                     │ │  aria-pressed, stable ids
│ └────┴─────────────────────┘ │
│ PASSÉS (3)                   │  h2, then a <details>: summary
│ ▸ Afficher les concerts…     │  « Afficher les sorties passées »; names, [✓ J'y étais],
│                              │  rating buttons if I went
│ [   + Ajouter un concert   ] │  fixed bar, main screen only
│                              │  (not « À l'affiche »)
└──────────────────────────────┘
```

- « Aller aux sorties », first keyboard stop of every list (shown only once focused), skips the header, filters and « Ajouter » (about a dozen stops) to the cards (`#concerts`).
- The ask (slice 39), first in `#concerts` on « Notre liste » and « Mes sorties » (not « À l'affiche »), the most opened screen (the app's start URL, where `/n/<group>` lands): a `.panel.ask` under a hidden `h2` « Ton avis », asking « Alors, Pomme hier ? » (« samedi » at 2 or 3 days) for my newest « J'y vais » dated 1 to 3 days back and not rated; one at a time, older ones keep their past card's buttons; no dismiss, no per-member state; the genre filter doesn't hide it (it is about me, not the view). Only the rating buttons, worded as on the concert page (one row, 2 × 2 or one column), the question labelling the group; ids `a<id>-…` apart from the past card's `c<id>-…`. Rated (htmx, `ask=1`): the ask stays, pressed, with « Noté : ton avis est visible du groupe. » (it shows no names), « Avis retiré. » when the tap cleared it, both in `#answer-status`; gone on the next load. Without JS, the 303 goes to the past card (`?past=all#c<id>`). « Je n'y étais pas » was declined (2026-12-07).
- « Autres groupes : » under the group name (a `nav`, links in group id order): the account's other groups, linked through their group cookies (threat model). Main page only, every filter; not the invitation.
- « Billets ↗ » (`.tickets`) closes the meta line of an upcoming concert with a ticket link, sold out included (resale), in every filter; « Billets » here, « Billetterie » on the concert page on purpose: short in a line. Its accessible name adds « pour <artiste> »; above the card-wide link, its target widened by padding to 24 px, growing its own line rather than spilling onto the genre's (a 44 px one with negative margins opened the ticketing site on a tap on the genre; `verify-ui` taps the genre to check). Not in the answers' strip: it needed 304 px of a 276 px strip at 390 px.
- The answers sit in a strip at the foot of the card, under a solid line (a dashed perforation until 2026-12-12), at every width: each group of buttons a segmented control (a bordered `--hover` track, its buttons as segments), « Ça m'intéresse » and « J'y vais » as equal halves (a zero flex basis: a bold pressed label never shifts them; they wrap only when a word no longer fits, at large text), the pressed segment as « Visual direction » says; the strip covers its gaps above the card-wide link, so a tap between buttons does not open the concert. Picked on mockups (2026-12-05, board « D · Mélange »): A's two-half control, mine tinted (slice 29), over slice 19's outlined pills. A past card's ratings show their icon only (label kept in the button for screen readers, `title` for a mouse; the concert page keeps labelled ratings, in one row when the four fit, else 2 × 2, else one column, never 3 + 1), but the pressed one, which shows its word beside its icon (« J'ai adoré »), on « J'y étais »'s line while they fit (below it at 390 px once one is pressed; two by two once the four no longer fit on one line, as on a 320 px phone: never 3 + 1, 2026-12-12). Picked on mockups (2026-12-05): no visible prompt before them, the pressed rating's word. Answer and rating buttons end with a visually hidden « pour <Quoi> », after the visible label (WCAG 2.5.3), so screen readers and voice control tell the cards' buttons apart.
- Answer outcomes: « Notre liste », « Mes sorties », « À l'affiche », the concert page and « Quoi de neuf » hold, from load, a visually hidden `role=status` region (`#answer-status`); an answer's htmx swap fills it out of band with « <Quoi> : J'y vais. » (« Ça m'intéresse », or « réponse retirée. ») then the block's note, if any. The note itself (« Places en trop retirées. », « Retiré de la liste du groupe, toujours à l'affiche. », a refused rating) is shown on the card without a live region: one inserted already filled is not reliably announced. Without JS nothing changes.
- After « J'y vais » on an upcoming outing (not today's: no eve left), for a member with « Rappels » ticked, outside « Quoi de neuf » (it has its own « Activer »), the htmx block carries an offer, revealed by `push.js` only while this phone gets none of this group's notifications (Web Push there, not iPhone Safari outside the app, not blocked, no row for this group) and on at most 3 visits of this browser (a `localStorage` count, one per visit showing it; no storage, no offer): « Te rappeler la veille ? Activer » (« Activer les notifications » for screen readers), « Te rappeler la veille ? « Activer » est sous tes réponses. » added to the status region. The tap subscribes as « Quoi de neuf »'s « Activer » does (permission asked first, within the tap; the first notification), then the offer says what the member's own kinds bring, not only the eve's reminder: « Notifications activées : sorties ajoutées, rappels et places en trop. Choisir quoi recevoir » (to `…/news#push`), focused and in the status region; blocked: the blocked message. Never on load, never without JS (push needs it). The VAPID key and icon sit on the `push.js` script tag, so every member page can subscribe.
- Status lines: « Y va : » / « Y vont : » (« Y était : » / « Y étaient : » once past), « Intéresse : » (no gender, the same for one or many: « Intéresse : Marc, Sam », the concert interests them). Within a line names keep their order, mine written « toi », last, on every line kind (« Y va : toi », « Places en trop : Tom, toi (2) »); the status region still says « <Quoi> : J'y vais. ». The going and interested lines (« Y vont », « Y étaient », « Intéresse ») lead with the members' discs instead of an icon, on the same line (names wrap below the discs only when both no longer fit): filled for going, dashed rings for interested, at most 5 then « +N » (mine always among the 5, the member before me folded instead), `aria-hidden` (the names carry them); the going line is bold; rating and spare places lines keep their icons. A disc holds the member's initial (`unicode.ToUpper` of the first letter); members sharing it (accents folded: É = E) get a second letter, the first letter (never a digit, which could repeat a rank: « J2x ») where their name differs from the others' at that place and not taken (Marc / Martin: « MC », « MT »), else their rank by id (« J1 »); its tone is `tone-<rank % 8>`, the member's rank by id in the group (survives a rename, not a deletion before it; distinct for the first 8 members, which global ids, with gaps, would not guarantee), mine also classed `disc-me`. `newStatusBlock` takes the roster (`store.Members`, read once per request by each caller; nil on « Quoi de neuf », which shows no lines).
- Spare places line (slice 17), upcoming only, after the status lines: « Place en trop : » when one place in all, else « Places en trop : Marc (2), Zoé » (the count from 2). Buttons on the concert page only.
- An import's card says « annoncée par <Source> », on every list (the concert page says « ajoutée par » for the others).
- An import (from a venue's agenda) is in the list (« Notre liste », « Mes sorties », « Passées ») only while someone answered it, computed in Go from the statuses already loaded; the « À l'affiche » filter shows only for a group following a venue or holding upcoming imports (edited ones outlive an unfollow).
- « Mes sorties » = concerts where I have a status, computed in Go from the statuses already loaded; « Passées » is filtered too; clearing a status under the filter keeps the card until reload.
- Past cards show the names and one button, « J'y étais » (status `going`: who went is worth recording, a past interest is not; an earlier « Intéresse » still shows), then the rating buttons for a member who went (slice 14), newest first, under an `h2` « Passées (N) » followed by a `<details>` (« Afficher les sorties passées »). Only the 30 newest are rendered (cards are built for those only), then « Afficher les N sorties passées » (`?past=all`, on `/mine` too) lands on the first card not shown so far. N is the total. All are rendered, `open`, with `?past=all` or when an added or restored concert is past.
- Empty filter with only past answers: « Aucune sortie à venir parmi les tiennes. »
- Empty list: « Aucune sortie pour l'instant. Ajoute la première ! »; empty filter: « Touche « J'y vais » ou « Ça m'intéresse » sur une sortie : elle apparaîtra ici. »
- « Genre », on every list (« Notre liste », « Mes sorties », « À l'affiche »), one selector (slice 29; chips before): a `nav` « Genre » holding a button (≥ 44 px, `popovertarget`) reading « Genre : tous » or the selected family's label, kept when no card is left under it; its list opens over the page in a popover, no JS (in the page flow until 2026-12-05, it pushed the filters beside it, « Annoncé par » under the list on a phone): on a phone a sheet at the bottom over a dim veil; from 48 rem a dropdown under its button (CSS anchors; centred where unsupported) over a clear veil; the veil fills the screen and is a button « Fermer », so a tap beside the list closes it and never reaches a card (the browser light dismiss would pass that tap through); Esc closes it too. It lists « Tous », then the view's families (compiled ones in table order, then the group's kinds by label, lowered and unaccented, then « Autres »), each a link with its stubs' swatch (their legend), the current one `aria-current="true"` (« Tous » with no or an unknown key). With a family selected, a « × » link beside the button (« retirer ce filtre » for screen readers) clears it in one tap. No counts. `?genre=<key>` keeps the cards of one family, upcoming and past (« Passées (N) » counts them). Families are matched at display from the free-text genre by keywords (`internal/web/genre.go`): « Rock & métal », « Pop & chanson », « Électro », « Rap & RnB », « Jazz & monde », « Classique », « Théâtre & spectacles », then « Autres » for a genre unknown or matching no family, so every card is under some family; a card may be under two. A member's concert (not an import) none of whose tokens matches a family gets a family of its own per token, a kind (slice 38): « Randonnée », « Bal folk »; key the token's words joined with « - », what is not `[a-z0-9]` once unaccented dropped (`bal-folk`); label the token as spelled on the group's oldest live concert with that key; stub and swatch in one of four kind tones (`fam-k0`…`fam-k3`, teal, petrol, olive, rose; petrol replaced a brick that read as the accent, 2026-12-07) picked by a hash of the key, so a new kind needs no release. Mixed genres (« Rock, Randonnée ») stay in their family; an import's odd token (« Musique ») stays « Autres ». The selector lists the families of the view's cards, the other filters applied but not the genre; shown from two families, or with one selected. An unknown key is ignored, a kind still in the group stays selected once the view has none; the main filters' links drop it. Empty: « Aucune sortie à venir dans « <Famille> ». ». Answers and ratings post the view's genre, kept by their no-JS redirect (any well-formed key, `[a-z0-9-]{1,120}`), and by the htmx block; restore and delete drop it.
- Banners come from the URL but show only while true: `?added=<id>` (its card outlined and tagged « Ajoutée ») and `?restored=<id>` if that concert's card is in the current view, `?deleted=<id>` (« Annuler la suppression ») if it is still deleted. An edit returns to the concert page with `?saved=<rev>`, going back to a revision with `?reverted=<rev>` (no `=<rev>` when nothing changed); their « Annuler » shows only while `<rev>` is the concert's newest revision.

### À l'affiche (`/g/<secret>/listings`)

```
┌──────────────────────────────┐
│ (Notre liste) (Mes concerts… │  « À l'affiche » aria-current
│ [+ Ajouter un concert]       │  in the page, not fixed: a
│                              │  fixed bar would cover the
│                              │  strips; a hidden h2 follows
│ (2 nouveaux concerts cette s…│  toggle chip for ?new=1
│ [Annoncé par : toutes ▾]     │  venue selector, ?venue=<key>
│ Notre liste et les annonces  │  explanation, after the filters
│ des salles suivies. Réponds… │  so they stay at the top
│ DÉCEMBRE 2026                │  h2 per month
│ ┌────┬─────────────────────┐ │  the list's ticket card;
│ │dim.┆ Pomme NOUVELLE      │ │  price, « Complet », genre as
│ │  6 ┆ 20 h · La Source    │ │  there; « Nouvelle » tag
│ │déc.┆ Chanson, Folk       │ │
│ │    ┆ annoncé par La Sour…│ │  meta line, venue's name
│ │    ┆ ★ Intéresse : Sam   │ │  status lines if answered
│ │    ┆┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄│ │  the list's strip
│ │    ┆ ★ Ça m'intéresse  ✓…│ │
│ └────┴─────────────────────┘ │
└──────────────────────────────┘
```

- Every upcoming concert: the list's (every concert members added plus the answered imports) and the imports nobody answered; a venue's filter keeps its imports only. Same page as « Notre liste », a filter with its own explanation and sub-filters (one list in `group.html`, one `card` template), plus « Nouvelle » on new imports; answers exclusive, tapping the pressed one clears it. No past section: a past unanswered import shows nowhere.
- `<title>` « À l'affiche · … »; empty: « Rien à l'affiche pour l'instant. », or « Rien à l'affiche pour <Source>. » under a followed venue; any other `salle` is ignored.
- « Nouvelle » (a tag in the accent colour; « Complet » is the tag filled in muted ink) right after the artist: an import created in the last 7 days (UTC `created_at` against the injected clock), except one created within 24 h of the group's earliest live import from the same venue, since a venue's first sync is not news. Computed in Go from the concerts already loaded; no per-member « seen » state.
- Under the main filters, the chip « N nouvelle(s) sortie(s) cette semaine », then the genre selector (the more useful filter), then the venue selector, then the explanation (« Notre liste et les annonces des salles suivies. Réponds à une annonce pour l'ajouter à notre liste. »). The chip toggles `?new=1` (with `venue` and `genre` if set), which lists only those (« Rien de nouveau cette semaine. » once they age out): on, it is `aria-current="true"` and links back without `new`; hidden when N = 0 unless on, so one can leave it. N counts within the venue and the genre; the selector's families follow `new`. « Annoncé par » shows only with a followed venue: the genre's selector (`nav` « Annoncé par », button « Annoncé par : toutes » or the selected venue's name, wrapping when long), listing « Toutes » then each followed venue, the current one `aria-current="true"` (« Toutes » with none or an unknown key); with a venue selected, the « × » link beside it goes to the view without `venue`. Picked on mockups (2026-12-05), over chips. Under `new=1` the venue links keep it; venue and genre links keep each other. A no-JS answer returns to the view without it. Empty under a genre: « Rien à l'affiche dans « <Famille> ». », « Rien à l'affiche pour <Source> dans « <Famille> ». », « Rien de nouveau cette semaine dans « <Famille> ». ».
- The answers post `back=listings` and the view's `venue` (`back=affiche` and `salle`, their former names, still accepted: [ADR 0016](decisions/0016-url-conventions.md)); htmx swaps the status block, as on the list (stable ids `c<id>-interested`, `c<id>-going`, so focus stays). Whether the answer moved the import is shown on the card, under the strip (no live region of its own): « Ajoutée à la liste du groupe. » (not when someone had already answered, the statuses read before the write), « Retirée de la liste du groupe. », or « Toujours dans la liste du groupe. » when clearing one another member answered or a member added; the status region (Main screen) gets the answer then that text, e.g. « <Quoi> : J'y vais. Ajoutée à la liste du groupe. ». The card stays. Without JS: back to `…/listings` (with the posted `venue`, ignored there unless followed) at that card.
- Venue names come from `web.Config.VenueName` (the compiled-in list); a key no longer listed shows as is.

### Quoi de neuf (`/g/<secret>/news`)

Behind a bell in every member page's header, before the name (a link, `aria-label` « Quoi de neuf », `aria-current="page"` here). It complements push, which reaches only who turned it on; this screen reaches only who opens the app (ADR 0013). While this phone gets none of the group's notifications (off, blocked, the iPhone hint), `push.js` crosses the bell out, in grey, and adds « , notifications désactivées » to its label, on every member page; unchanged where the browser has no Web Push. Picked on mockups (2026-12-05): crossed out in grey, over in ink. Picked on mockups (2026-12-04): a screen of its own, over a dropdown or a banner on the list.

- The dot: the main screen and this page carry `data-latest`, the server's RFC 3339 UTC time of the newest event or new import listed under « Cette semaine » (empty if none), `data-group` and `data-member`. `push.js` shows the dot on the main screen, and ends the bell's label with « , du nouveau », while `data-latest` is after `localStorage["seen:<group id>:<member id>"]` (none: unseen; per member, since `data-latest` leaves out their own events); this page stores the larger of the two. Server time against server time: a phone's clock running fast would hide news. Re-checked on `pageshow`, so the back button drops it; no storage, no dot. Per phone, no server state.

```
┌──────────────────────────────┐
│ Quoi de neuf                 │
│ Bientôt                      │
│┌────────────────────────────┐│
││ Pomme                      ││  h3, to the concert
││ sam. 12 déc. · 20 h, La    ││
││ Cigale · Billetterie ↗     ││  « Complet » instead once sold out
││ Tu y vas ?                 ││  my answer, as on the cards
││ [☆ M'intéresse][✓ J'y vais]││
│└────────────────────────────┘│
│ Cette semaine                │
│┌────────────────────────────┐│
││ Fontaines D.C.             ││
││ dim. 13 déc. · 20 h, …     ││
││ ajouté par Tom · Nina,     ││  who acted, then the day of
││ Inès ont répondu · hier    ││  the newest event
││ ●● Y vont : Nina, toi      ││  the card's status lines
││ ◌ Intéresse : Inès         ││
│└────────────────────────────┘│
│ Notifications sur cet app…   │  (below)
│┌────────────────────────────┐│
││ Mon agenda                 ││  #agenda; on: the feed's links
││ Les concerts où tu vas, …  ││
││ [Mettre mes concerts dans  ││
││  mon agenda]               ││
│└────────────────────────────┘│
└──────────────────────────────┘
```

- « Bientôt » (only when not empty): concerts from tomorrow to today + 7 (Paris) I answered « Ça m'intéresse », by date, each a block (`.panel`): the artist (`h3`) to the concert (not underlined, as on a card, until hovered), date and venue, « Billetterie ↗ » with a ticket link unless sold out, then « Complet » instead; below, my answer buttons, the cards' (« Ça m'intéresse » pressed, « J'y vais », each ending « pour <Quoi> » for screen readers), labelled « Tu y vas ? » (the group's name, `aria-labelledby`), without the status lines: an answer swaps them (htmx) and fills the page's status region; without JS, back to « Quoi de neuf » (`back=news`, `#soon-title`). A concert I then go to leaves « Bientôt » at the next load. Concerts I go to are under « Mes sorties » already.
- « Cette semaine »: with a followed venue and some « Nouvelle » import, « N nouvelle(s) sortie(s) à l'affiche cette semaine » to `…/listings?new=1`; then one block per concert among others' added concerts, answers and spare places of the last 7 days (upcoming, live; every member's spare places, not only those the push kind would tell me: this page is looked at, not pushed), ordered by each concert's newest event (slice 33). A block: the artist (`h3`) to the concert, date and venue (« Complet » when sold out), then why it is there, ending with its newest event's day (« aujourd'hui », « hier », « lun. 30 nov. »): « ajoutée par Tom », « Nina, Inès ont répondu », « Tom a des places en trop », an answer going unsaid from a member already named for adding it or for spare places, then the concert's current status lines, exactly its card's (« Y vont », « Intéresse », « Places en trop », « toi » last), without the answer strip. A concert of « Bientôt » can also have a block here: an answer there updates its own block only, this one at the next load. The events' own wording (« Tom va à Pomme ») stays in the notifications. A concert added by a member since deleted leaves the week, unless someone else's answer brings it back (`Added` joins the members). Empty: « Rien de neuf cette semaine. »
- « Notifications sur cet appareil », below; first while this phone isn't subscribed (off, blocked, the iPhone hint), where it is what to do here.
- « Mon agenda » (slice 37, [ADR 0015](decisions/0015-calendar-feed.md)), a block after the notifications; its heading is `#agenda` (`tabindex=-1`, so the browser focuses it when the address names it). Off: « Les sorties où tu vas, et celles qui t'intéressent marquées « Peut-être », dans ton agenda, mis à jour tout seuls. » and « Mettre mes sorties dans mon agenda ». On: « Ajouter à Google Agenda » (https base URL only) with how to turn its sync on in the phone's app; « iPhone, Mac » (`webcal://`); the address in a read-only field, « Copier l'adresse » revealed by `share.js` (« Adresse copiée. » in a status region), « Autres agendas (Outlook.com : Ajouter un calendrier › S'abonner à partir du web) : colle cette adresse. Garde-la pour toi : elle montre tes sorties. »; « Nouvelle adresse » after « L'ancienne adresse ne marchera plus : supprime l'ancien agenda et abonne-toi de nouveau. », then « Nouvelle adresse créée. » (not after the first address, which replaces none). The demo seeds no feed, so `verify-ui` sees both states.

### Notifications sur cet appareil (on « Quoi de neuf »)

Web Push ([ADR 0013](decisions/0013-web-push.md)), revealed by `push.js` where the browser has it (no JS, no control):

- A block (`.panel`) like the concerts'; « Activer les notifications » is a secondary button, the other controls text buttons.
- Off: one line on what they bring, the kinds a new member starts with (« Reçois une notification quand une sortie rejoint notre liste, avant tes sorties, et quand quelqu'un a des places en trop pour une sortie qui t'intéresse. Tu choisis ensuite quoi recevoir. »), describing (`aria-describedby`) the button « Activer les notifications »; the tap asks the permission, registers `/sw.js` and subscribes, then shows a first notification at once (« Notifications activées sur cet appareil. »), proof the phone displays them. Permission granted but no subscription: « Activer les notifications » again.
- On: « Me prévenir pour » with the member's kinds as checkboxes (« Sorties ajoutées à notre liste »: concerts added by hand and imports another member answered first; « Toutes les réponses du groupe »; « Réponses aux sorties où je vais ou que j'ai ajoutées », off by default: another member's answer, either one, on an upcoming concert I added or answered « J'y vais » (told once with « Toutes les réponses »); « Nouvelles sorties à l'affiche des salles suivies » where the group follows a venue; « Rappels avant mes sorties (la veille, ou 7 jours avant si ça m'intéresse) »: the day before if I go, 7 days before if interested; « Le lendemain de mes sorties, pour donner mon avis », off by default; « Places en trop pour une sortie qui m'intéresse »: spare places on a concert I answered « Ça m'intéresse »; then « Aussi la nuit (22 h – 8 h) », off by default: the others' messages of the night wait for 08:00, reminders always for 10:00), saved on change (htmx), then « Enregistré. » (« Non enregistré : réessaie. » on a failure); « M'envoyer un essai »; « Désactiver ».
- « M'envoyer un essai » posts the endpoint to `push/test`, which sends the group's stored row a real notification (« Essai réussi : les notifications arrivent sur cet appareil. », opening the group) through its push service, the path the first notification skips: « Essai envoyé : la notification arrive d'ici quelques secondes. Sinon, vérifie les réglages de notifications de l'appareil. »; a row gone, or one the service says is gone (then deleted): « Cet appareil n'est plus abonné : touche « Activer les notifications ». » and back to Off; any other refusal: « Le service de notifications n'a pas pris l'essai : réessaie plus tard. ». No rate limit: it reaches only this group's stored rows, and the button waits for the answer.
- Blocked: « Notifications bloquées : réactive-les dans les réglages de l'appareil ou du navigateur (iPhone : Réglages → Notifications → Sorties). »
- iPhone Safari outside the home-screen app: « Sur iPhone, les notifications passent par l'appli de l'écran d'accueil : touche le bouton Partager (ou « ⋯ » puis Partager), puis « Sur l'écran d'accueil ». Ouvre ensuite l'appli depuis sa nouvelle icône et touche ton nom. » Both the share button and « ⋯ » are named: where Partager sits depends on the iOS version, and no exact path was checked on a device.
- Each load re-posts an existing subscription, refreshing only a row this group has (it follows the member picked on this phone; a phone subscribed for another group, or turned off here, stays off here); each row belongs to the device that posted it (slice 43): signing out deletes this device's rows of every group, and `push.js` drops the browser's subscription first, so whoever signs in here next starts with notifications off. « Désactiver » deletes it, and the browser drops it once no other group uses it.
- A notification: the group name as title, one line merging the run's events (« Léa va à Pomme », « Demain : Pomme (20 h, La Cigale). 2 nouveautés : Tom a ajouté Zaz, Léa va à Pomme »; an import enters « Notre liste » with its first answer, so another member's first answer comes with added concerts, worded as an answer, and once only for a member who also has every answer; past 3 added concerts or answers, a count: « 4 sorties ajoutées »; up to 3 new imports named, one line per venue: « La Source a annoncé Pomme et Zaz », more counted: « 4 nouvelles sorties à l'affiche », the « N nouveautés » count counting imports, not lines; spare places first among the news and each named: « Tom a une place en trop pour Pomme », « Tom a 2 places en trop pour Pomme », told when they are news (offered where there were none, or more of them; not fewer, the same again or a clear), and their member's « J'y vais » then goes untold; 7 days before a concert I answered « Ça m'intéresse », after 10:00: « Dans 7 jours : Pomme (20 h, La Cigale). Tu y vas ? », so one thinks of tickets while there are some; the day after a « J'y vais » not rated yet, after 10:00 and once (`members.after_on`, marked once every device got it): « Alors, Pomme hier ? », after the reminders and before the news, opening the concert, or the main screen for several); a tap opens the concert, « À l'affiche » limited to « Nouvelle » when only new imports are told, or « Quoi de neuf » when it merges several events with added concerts, answers, spare places or new imports (`/n/<group id>?news`), where a swiped one's events are found again; several reminders only open the main screen, since « Quoi de neuf » lists none of my « J'y vais ».

### Concert (`/c/<token>`, with the group cookie)

```
┌──────────────────────────────┐
│ ← Notre liste                │
│┌─────┐                       │  head: the family's pale tint;
││ SAM │ Fontaines D.C.        │  date stub (year if not this
││ 14  │                       │  one, time if set) on a paper
││MARS │                       │  label, h1
││20 h │                       │
│└─────┘                       │
│                              │  the head a bordered block
│ (▶ Écouter Spotify)          │  pills: one per artist, named
│                              │  when several, platform muted;
│                              │  own link, else YouTube search
│ statuses + my 2 buttons      │  same block as the card (past:
│                              │  « J'y étais », then ratings),
│                              │  first after « Écouter » in the
│                              │  DOM: in a phone's first screen
│ Places en trop : [1][2][3][4]│  upcoming, if I go
│ SALLE    Zénith Paris        │  facts: <dl>, a row per fact
│          211 av. Jean Jaurès │  with a value; address muted,
│          Voir sur la carte   │  then its map link
│ PRIX     29–32 € COMPLET     │  tag if sold out (alone if no
│                              │  price)
│ GENRE    Post-punk, Rap      │
│ MISE EN… ven. 3 oct.         │
│ AGENDA                       │  label above: pills keep their
│ (📅 Ajouter à Google Agenda ↗│  words on one line; Google's
│ (📅 Agenda de l'iPhone, Out… │  form; .ics; the feed
│ Toutes mes sorties dans mon… │  (#agenda), then « déjà dans
│                              │  ton agenda » if I have it
│ Genre [_________] [Ajouter]  │  no genre, for a member (below)
│ [Billetterie ↗] [Partager]   │  the only orange button, if
│                              │  set; share sheet (ADR 0010)
│ Le lien montre la sortie, …  │  hint: sharing is safe
│ ▸ En savoir plus             │  description if set: <details>,
│                              │  folded; one <p> per line, full
│                              │  width from 48 rem
│ ajouté par Léa               │  under the ticket, beside
│ modifié par Tom · Voir l'his…│  « Modifier »; if edited
│ [Modifier]   [🗑 Supprimer …] │  delete outlined in the error
│                              │  colour, at the row's far end
└──────────────────────────────┘
```

An import shows « annoncée par <Source> » where « ajoutée par » goes; while upcoming and unanswered, its back link is « ← À l'affiche » (`…/listings#c<id>`); past and unanswered, it is in no view, so « ← Notre liste » without anchor.

Facts (slice 31; loose paragraphs before): a `<dl class="facts-list">` in `concertFacts`, shared with the public card: « Où » (the venue; the address under it in muted ink, then « Voir sur la carte »), « Prix » (« Complet » tag after the price, alone without one), « Genre », « Mise en vente », « Agenda »; a row only for a value, in that order. « Agenda » (slice 37), one link per line, under its label (the row spans both columns; lot 2 of the design system, 2026-12-07), the first two pills, the third a text link, all ink: « Ajouter à Google Agenda » (`calendar.google.com/calendar/render?action=TEMPLATE`, built from the `.ics`'s times, location and description, so the two agree; external icon), « Agenda de l'iPhone, Outlook… » (the `.ics`), and on a member's page « Toutes mes sorties dans mon agenda » to `…/news#agenda`, then, once I have a feed, the hint « Tes sorties « J'y vais » et « Ça m'intéresse » sont déjà dans ton agenda abonné. », so Google's form does not add one twice; a static hint, as an answer swaps only the statuses. Labels in the shared caps beside their values; above them once the facts column is narrower than 15 em (large text; a 320 px phone at 100 % keeps them beside: a container query, as the cards' band; `verify-ui` checks both). Picked on mockups (2026-12-05): A « Fiche », over cells (cramped at 390 px) or unlabelled lines.

Sold out with a ticket link (slice 31), here and on the public card: « Billetterie » turns secondary (resale may still offer places, but it is no longer the page's main action), under a hint « Complet : des places reviennent parfois en revente sur la billetterie. », while upcoming (past, the button stays secondary, without the line: no resale once over). Sold out without a link: neither. Picked on mockups (2026-12-05): a secondary button, over an ink link (a 24 px target).

« Genre » (slice 28): for a member, while the concert has no genre (past included), a field where the genre line would be, after the facts list (a phone's first screen, before « Billetterie »; not in `concertFacts`, which the public card shares): label « Genre », hint « Pour le filtre par genre » (`aria-describedby`), a `datalist` of suggestions that each fall in a family, then the group's kinds (slice 38; the add and edit form's « Genre » offers the same list), « Ajouter ». No htmx. Then the banner « Genre ajouté, rangé dans « <Famille> ». » (several families joined by « et »; a kind is named like a family) or « Genre ajouté. Il reste dans « Autres » : aucune famille ne le reconnaît. », with « Annuler »; « modifiée par <member> » and the history credit the member with the genre alone.

Spare places buttons (slice 17), upcoming and if I go: « Places en trop : » shown beside « 1 »…« 4 » from 48 rem, above them below (the group labelled by it, « pour <Quoi> » hidden; each digit named « N place(s) en trop »). They post `ticket`, so one replaces another; the pressed one clears. Their block always posts `back=concert`.

Without identity: statuses shown, buttons and edit/delete replaced by « Choisis ton nom pour répondre » (invitation with `next`, accepted only as `/concerts/<id>`, `/concerts/<id>/edit` or `/concerts/new`), then the page's filled accent button.

### Public card (`/c/<token>`, without the group cookie)

```
┌──────────────────────────────┐
│ Sorties                      │  no group name
│ Un ami t'a envoyé cette sor… │  why the outsider is here
│ head and pills               │  same as the member page
│ SALLE    Zénith Paris        │  the member page's facts list
│ …                            │
│ AGENDA   📅 Ajouter à Google…│  no feed link
│          📅 Agenda de l'iPh… │
│ 3 amis y vont                │  « J'y vais », if any; « y
│                              │  étaient » once past
│ [Billetterie ↗]              │  secondary, under the hint, if
│                              │  sold out
│ Tu fais partie du groupe ? … │  open the group link once
└──────────────────────────────┘
```

### Concert form (`/concerts/new`, `/concerts/<id>/edit`)

```
┌──────────────────────────────┐
│ ← Annuler                    │
│ Ajouter un concert           │
│ Pré-remplir depuis la billet…│  own GET form (new only),
│ [https://…        ][Pré-remplir]│ hx-sync drop, role=status
│ (Impossible de lire cette    │  « Lecture de la page… »;
│  page : essaie le lien de la │  failure/limit: described-by
│  salle ou de l'organisateur, │
│  ou remplis à la main.)      │
│ ─────────────────────────────│  main POST form below
│ Artiste*      [____________] │  autofocus after prefill
│ Liens d'écoute (facultatif…) │  one url input per artist of
│ Fontaines D.C. [___________] │  the line-up; htmx swaps them
│ Kneecap        [___________] │  on a change of Artiste
│ Sans lien : une recherche…   │
│ Date*  [jj/mm/aaaa] Heure [--:--]│
│ Salle*        [____________] │  datalist: the group's venues, most used first
│ Lien de billetterie [_______]│  the prefilled URL (main form)
│ ▸ Plus de détails (facultatif│  add form: the empty optional
│   : adresse, prix, genre,    │  fields, closed <details>
│   complet, mise en vente,    │
│   description)               │
│ [        Enregistrer        ]│  the form's only filled button
└──────────────────────────────┘
```

Every field shown (edit form, or the add form after a failed read):

```
│ Salle*        [____________] │
│ Adresse       [____________] │  autocomplete=off
│ Lien de billetterie [_______]│
│ Prix          [____________] │  free text (« Prix libre »)
│ Genre         [____________] │  free text, ≤ 60 runes
│ [✓] Complet (plus de billets │  checkbox inside its label
│     en vente)                │  (44 px target)
│ Mise en vente [jj/mm/aaaa]   │
│ Description   [____________] │  textarea, 6 rows
│               [____________] │
│ [        Enregistrer        ]│
│ [Relire la billetterie]      │  edit only, after Enregistrer
```

After « Relire la billetterie », a differing field (edit form):

```
│ 2 champs diffèrent : Heure,  │  summary above the form
│ Complet. Rien n'est enregis… │
│ Heure         [21:00       ] │  autofocus on the first, described
│ La billetterie indique :     │  by the summary and its line
│ 20 h 30 [Utiliser]           │  posts use=time, swaps <main>
```

- The prefill block's label, « Pré-remplir depuis la billetterie (facultatif : colle le lien de la page d'achat) », says what it does, apart from the main form's « Lien de billetterie ».
- The ticket link field of the main form carries the prefilled URL, so Enter in any field saves instead of prefilling.
- On the add form, blank or after a prefill that read the page, the optional fields still empty fold into a closed `<details>`, « Plus de détails (facultatif : adresse, prix, mise en vente, description) » naming them, just before « Enregistrer », which comes closer (1,589 → 1,191 px down at 390 px for the demo's Bagarre). A value prefilled or typed, and a field with an error, stay out of it, so autofocus and the error's link reach them without opening anything; so do « Heure », beside « Date » from 48 rem, and « Lien de billetterie », the link the duplicate and prefill messages point to (slice 32). The form posts `fold=1`, so its re-render (errors, the duplicate warning, which stays at the top) folds the same way. Nothing folds after a failed read or on the edit form (every field shown, the conservative choice), and « Liens d'écoute » stay under « Quoi ». A shorter summary (« adresse, prix, genre… ») was rejected: naming every folded field is why it exists.
- « Enregistrer » is the form's only filled accent button; « Pré-remplir » is secondary (slice 32). A sticky « Enregistrer » bar was rejected: a second fixed bar.
- Errors: listed above the form and tied to each field (`aria-describedby`, `aria-invalid`); the first invalid field gets `autofocus`; fields come back as typed, rejected characters included.
- « Utiliser » buttons come before « Enregistrer » in the form, so a visually hidden « Enregistrer » (`tabindex=-1`, `aria-hidden`) opens the form while one is shown: Enter still saves.

### History (`/g/<secret>/concerts/<id>/history`)

```
┌──────────────────────────────┐
│ ← Retour au concert          │
│ Historique : Pomme           │
│┌────────────────────────────┐│
││ (T) Tom · mar. 3 mars à    ││  h2; the editor's disc, hidden
││ 18 h 05                    ││  from screen readers
││ SALLE                      ││  shared caps
││ La Cigale → Le Trianon     ││  old struck and muted (<del>),
││ HEURE                      ││  new bold (<ins>, no underline);
││ (vide) → 20 h 30           ││  « (vide) » plain, neither
││ Revenir avant cette modif. ││  text button, members only
│└────────────────────────────┘│
│┌────────────────────────────┐│
││ Léa a ajouté le concert ·  ││  last: how the concert came
││ lun. 1 juin à 22 h         ││
│└────────────────────────────┘│
└──────────────────────────────┘
```

- One block (`.panel`) per edit, newest first, at most 20 (`maxRevisions`); the heading is « <member> · <date> » (Paris time), the member's disc before it from the roster by id; once the member is deleted, « Ancien membre », no disc (slice 34).
- Each changed field (`.diff`), labelled as in the form: the old value in `<del>`, « → » hidden from screen readers, which hear « devient », the new one in `<ins>`; an empty side is « (vide) », outside both, so it is neither struck nor bold.
- « Revenir avant cette modification » is a text button (`.link`), for a member only, described by its block's heading (`aria-describedby`): each says which edit it undoes.
- The last block says how the concert came, with its creation time: « Annoncé par <salle> » for an import, else « <member> a ajouté la sortie », else « Ancien membre a ajouté la sortie » (a deleted member). A never edited concert shows it alone.

## Visual direction

- Named values and components ([ADR 0014](decisions/0014-named-values-and-components.md)): `style.css`'s `:root` holds the scales (space, text, radii) and sizes, its `/* Component: */` sections the roles (button, secondary button, tag, tab, filter, answer, card, field, picker, facts list, panel, diff); `make demo` serves them in every state on `/catalog`.
- **Motif: the ticket stub**, chosen over a gig-poster direction (phase 0 mockup, removed once applied in slice 2): denser, warmer, the stub naturally carries the date. Implemented in `internal/web/static/style.css`. Restyled « A2 · Serré » (2026-12-12; mockups lot 3, `shots/mockup/lot3.mjs`): the user wanted a more modern, elegant interface and picked « A · Lumière » (white surfaces, segmented controls, no perforations), then asked it less rounded and more contrasted (A2), then more compact (A2-S); the stub stays as the date's tile, the ticket's notches and perforations go. Dropped from the mockup: card shadows (scroll cost), the discs' shadow ring, stub gradients (axe cannot check a date on a gradient), its accent `#d23f1c` (under 4.5:1 on three fills), a smaller space scale (two names for 0.5 rem: call sites moved down a step instead), 36 px tabs on touch.
- Card = paper in a 1 px `--line` border all round, no shadow (one cut scrolling from 59 to 52 fps on a Galaxy S10), radius `--radius-lg` (10 px); the stub an inset tile (`--space-1` margin, `--radius-md`, weekday, day and month in the shared caps) + body; the ticket's half-circle notches and dashed perforation were dropped on 2026-12-12 (« A2 · Serré »: a cleaner, more modern look). Body lines: the artist (1.125 rem), the meta line (time, venue, price, « Complet », « Billets » at weight 500), then genre and « annoncée par » sharing one line (a « · » between them only when both are there, kept with the genre, hidden from screen readers; « annoncée par … » wraps as a whole), then the status lines. A card narrower than 18em (large text: from about 125 % on a 390 px phone; a 320 px one at 100 % keeps its stub) turns its stub into a one-line band above the body (« MAR. 8 DÉC. »), so the body gets the full width and no word breaks mid-word (a container query on the card's `<li>`; `verify-ui` checks both at 100 % and 200 %).
- The artist's link covers the whole card (`.artist a::after`), a large thumb target; answers, « Billets » and the strip sit above it. Accepted cost: it also covers the meta, genre and status lines, so a screen reader's touch exploration announces the link instead of the names, and a long press on them can't select or copy text. Kept on review (2026-12-05) for the target size.
- Stub colour = genre family (slice 29; a hashed pattern per artist before, which said nothing): `familyClass` (`genre.go`) gives `fam-<key>`, under a genre filter the selected family when the genre has it (a stub never contradicts the filter), else the family of the genre's first token, in the genre's own order, that has one (« Musiques du monde, Chanson festive » is jazz, not pop). One solid fill and date colour per family and scheme (`--fam-<key>-bg`, `--fam-fg`): rock `#6d2b5e`, pop `#8a5a00`, électro `#1f4e8c`, rap `#2f6b4f`, jazz `#7a4a1f`, classique `#44546a`, scène `#55409a`, white date; deeper fills in dark mode; no hue near the accent's (a red stub reads as sold out); no pattern, no paper date label. Past stubs: the family's pale tint (`--fam-<key>-tint`) with an ink date, explicit fills rather than a filter axe cannot see through. « Autres »: the neutral stub (the background, a `--line` border, ink date: paper on the card's paper vanished, 2026-12-12; `verify-ui` checks it differs from the paper), no grey (a third of the concerts, a grey wall reads as sold out or past). The concert page's ticket opens on a bordered head in the same pale tint (paper for « Autres »), holding a larger stub on a paper label and the title (its perforation and notches dropped on 2026-12-12); it always takes the genre's first matching family, so a card whose stub took the filtered family (« Musiques du monde, Chanson festive » pop under the pop filter) opens on a head in another (jazz), an accepted difference (the page has no filter). Classes, since the CSP forbids `style=""`. `verify-ui` checks every fill's contrast from the served custom properties, and asserts one card per family on « À l'affiche ».
- Palette (« A2 · Serré », 2026-12-12; warm cream before): background `#e9e7e3` / paper `#fff` (cards, panels, the strip) / ink `#18181b` / muted `#5c5c63` / line `#cfccc6` / brick accent `#a8301a`; dark: `#09090b` / `#19191c` / `#f4f4f5` / `#b4b4bc` / `#3a3a40` / `#ff7a52` (brick rather than salmon, 2026-12-07). AA contrast checked by axe; `verify-ui` also checks the accent at 4.5:1 on background and paper (link text, focus ring, which axe ignores) and that no two stub fills, nor two tints, are closer in OKLab than the palette's closest pairs when the check was added (fills 0.045 light, 0.035 dark): a fill is a genre's only cue; tints, pale by nature, only may not come closer than électro and classique (0.009).
- A filled accent button marks a screen's main action (« Billetterie » unless sold out, « Ajouter une sortie » on « Notre liste », form submits); on « À l'affiche », where answering is the main action, « Ajouter une sortie » is secondary; banner buttons (« Partager », « Annuler ») are secondary, outlined on paper.
- Shared caps: one style (lot 2, 2026-12-07; three before), bold, `--text-xs`, uppercase, in `system-ui` and ink, tracking 0.08 em (`--tracking-caps`; monospace, muted and 0.05 em until 2026-12-12, dropped with the ticket look): a stub's weekday and month (its day and hour apart), month headings, the facts' and the diff's labels.
- Month headings: those caps, more space above (`--space-5`) than below (`--space-2`), so each groups its cards. Refined on mockups (2026-12-07, direction « A · Raffinement » over a bolder ticket and unfilled stubs): hierarchy, k1, dark accent and fills, « Complet », perforation, these margins, disc letters at 0.6875 rem; the « N nouvelles sorties » filter stays a pill, so with « Ajouter » secondary it never looks like the main button. Red marks actions (slice 29): filled main buttons, pressed answers, the « Nouvelle » tag and « N nouvelles sorties » chip, other pages' links, focus (the concert's map and agenda links are ink: they lead elsewhere, no action here); « Complet » is a tag filled in muted ink with paper text (cards, concert page, « Quoi de neuf »; an ink fill was a cream block in dark mode), the accent tags outlined, « Billets » ink and underlined.
- Views (« Notre liste », « Mes sorties », « À l'affiche »): a segmented control like the answers, a `--hover` track in a `--line` border, the current one on paper, bold and bordered (`aria-current="page"`, no `role=tab`; `Highlight` border in forced colors, checked by `verify-ui`); 44 px on touch, 36 px without any touch input. Text tabs with an ink underline until 2026-12-12: the user chose the segmented control with A2 on mockups (2026-12-12) over underlined text tabs, to be reconsidered after their test. Genre and venue: one selector component (`.picker`, slice 30).
- Destructive button (`.button.danger`, lot 2): paper fill, label and border in `--error`, a trash icon; « Supprimer la sortie », at the far end of its row from « Modifier » (alone at the right when the row wraps). Its colour and red actions differ in lightness and use: the accent fills, the error outlines.
- Pill (`.pill`, lot 2): an outlined link to elsewhere, ink text, pill radius, 44 px: « Écouter » (its play icon in the accent) and the concert's two agenda links (icons muted).
- Hover and press (lot 2): hover only for pointers that hover (`@media (hover: hover)`: a tap leaves no fill); filled buttons and the selected red filter take `--accent-hover` (darker; lighter in dark mode), outlined buttons, pills, selectors and resting filters `--hover` (pressed: `--press`), unpressed answer segments and view tabs, already on a `--hover` track, `--press`, the destructive button `--danger-hover`; a press also sinks 1 px, but segments, which stay in their track. Hex values per scheme, checked by `verify-ui`'s colour pairs, which also hovers the catalogue's buttons, an answer, a view tab and a pill with a mouse (fill changed, axe) and taps one by touch (no fill left). iOS Safari applies `:active` only with a touch listener: no press there, accepted.
- Sending (lot 2): while an answer's request runs (htmx's `htmx-request`), its buttons dim to 0.85 (the lowest keeping the pressed answer's text at 4.5:1) with a progress cursor, and in a status group each icon gives way to a ring of its size spinning in the accent, so nothing moves and no label is covered (CSS cannot tell which button was tapped); ratings and spare places only dim, their icons being their labels. The prefill buttons dim through their indicator (htmx marks `.wait`), whose « Lecture de la page… » gets the ring. Reduced motion stops the ring, still shown; forced colors paint its gap as `Canvas`. `verify-ui` holds the request at 320 px with text at 200 % and checks the ring, the dimming, that nothing moves, and reduced motion.
- Diff (`.diff`, slice 34): an edit's changes in the history, each label in the shared caps, the old value struck and muted, the new one bold, not underlined.
- Panel (`.panel`, slice 33): a block on paper bordered like a card, no stub; « Quoi de neuf »'s concerts and its notifications settings. It sets no `display`, and a global `[hidden] { display: none !important }` keeps the attribute stronger than a class that does (`.button`).
- Member discs: tones `#0f6e6a`, `#b45309`, `#2f5ea8`, `#7a3e9d`, `#a3335e`, `#4d7c0f`, `#5b5f97`, `#8a5a2b` (lighter in dark mode), white letters (dark in dark mode); every member in their tone (the user's choice, board « E · Initiales en couleur », over ink discs with mine alone coloured), one CSS change away thanks to the `tone-N` and `disc-me` classes; rings lettered in the tone on paper. `verify-ui` checks tone against letters and paper (≥ 4.5:1).
- Pressed answer (slice 29, superseding « filled ink button »), on cards and the concert page, ratings and spare places alike: accent tint `#f7e1d9` (kept on 2026-12-12 over the mockup's white segment: the user's choice), accent-dark bold text `#8f2a0c` (dark enough to keep 4.5:1 while sending, dimmed to 0.85), a 2 px accent frame (border plus inset outline, not a shadow: forced colors keep it, in `Highlight`), icon and `aria-pressed`; never colour alone. The focused segment is raised so its ring shows whole. `verify-ui` checks the frame against the strip (≥ 3:1), and under forced colors that the pressed segment is framed apart and every unpressed one keeps its border, on cards, the concert page, ratings, the ask and spare places.
- `system-ui` fonts, fields ≥ 16 px, targets ≥ 44 px on touch screens (36 px answer buttons on cards and the concert page, and view tabs, without any touch input), `:focus-visible` outline, `prefers-reduced-motion` respected.
- « Ajouter une sortie »: one link right after the filters in the DOM (so the keyboard reaches it before the cards). Below 48 rem a fixed bar on the main screen only, above the cards (each a stacking context), padded by `env(safe-area-inset-bottom)`; `scroll-padding-bottom` and list padding keep focused and last cards visible. Not fixed, a plain button after the filters, on « À l'affiche » (it covered the answer strips passing under it) and on a screen shorter than 32 rem (large text, landscape: it took a fifth of the screen). Hiding it on scroll was rejected: it surprises magnifier and keyboard users. From 48 rem a plain button on the right of the filters.
- From 48 rem: tickets laid out as on phones (info, status lines on shared wrapping lines, the answers' strip at the foot), the column wider; concert page in two columns (facts | actions and statuses); concert form in pairs (Date | Heure, Salle | Adresse, Prix | Genre, Complet | Mise en vente; Artiste, Lien and Description full width), « Enregistrer » right-aligned. One column, not a grid of cards: dates keep reading top to bottom.
- Icons: inline Lucide SVG (`star`, `check`, `play`, `share`, `calendar`, `heart`, `thumbs-up`, `thumbs-down`, `heart-crack`, `ticket` for spare places, `external-link` for « Billets »; none on the spare digits), `aria-hidden`; never emoji.
- App icon and preview images: the `ticket` stub filled brick, perforation in paper colour (`icon.svg`; PNGs rendered from `scripts/*.svg` by `scripts/og-image.mjs`).

## Data model

Timestamps (`created_at`…) are UTC RFC 3339. Concert date and time are Europe/Paris wall-clock strings ([ADR 0005](decisions/0005-concert-wall-clock-time.md)). All tables `STRICT`, foreign keys on.

```sql
groups   (id PK, name, secret_hash BLOB UNIQUE, created_at)
members  (id PK, group_id → groups ON DELETE CASCADE, name, name_key,
          created_at, account_id NULL → accounts ON DELETE SET NULL,  -- NULL: free
          UNIQUE (group_id, name_key), UNIQUE INDEX (group_id, account_id))
accounts (id PK, created_at, join_hash BLOB NULL UNIQUE)  -- a person; never deleted; join_hash: the joining render's one-time value
devices  (id PK, account_id → accounts ON DELETE CASCADE, token_hash BLOB UNIQUE, created_at,
          seen_on NULL)  -- a browser; the account cookie's SHA-256
device_codes (account_id PK → accounts ON DELETE CASCADE, code_hash BLOB UNIQUE, expires_at)
concerts (id PK, token UNIQUE, group_id → groups ON DELETE CASCADE,
          artist, date 'YYYY-MM-DD', time 'HH:MM' NULL, venue,
          address NULL, ticket_url NULL, on_sale_date 'YYYY-MM-DD' NULL,
          price NULL, description NULL, sold_out 0|1 DEFAULT 0, genre NULL,
          listen NULL,  -- lines "<artist>\t<url>", line-up order
          created_by → members ON DELETE SET NULL, created_at,
          deleted_at NULL, source NULL, source_id NULL)  -- import: venue key, its event id
          INDEX (group_id, date)
          UNIQUE (group_id, source, source_id) WHERE source IS NOT NULL
group_venues  (group_id → groups ON DELETE CASCADE, venue, PRIMARY KEY (group_id, venue)) WITHOUT ROWID
event_details (source, source_id, date, time NULL, price NULL, ticket_url NULL, address NULL,
          listen NULL, description NULL, on_sale_date NULL, read_at NULL,
          PRIMARY KEY (source, source_id)) WITHOUT ROWID
statuses (concert_id → concerts ON DELETE CASCADE,
          member_id → members ON DELETE CASCADE,
          status CHECK IN ('interested','going'),
          rating NULL CHECK IN ('loved','liked','disliked','hated'), only with 'going',
          ticket NULL CHECK IN ('seek','spare1'…'spare4'), spare only with 'going' ('seek' unused since slice 25),
          PRIMARY KEY (concert_id, member_id)) WITHOUT ROWID
concert_revisions (id PK, concert_id → concerts ON DELETE CASCADE,
          artist, date, time NULL, venue, address NULL, ticket_url NULL,
          on_sale_date NULL, price NULL, description NULL, sold_out, genre NULL, listen NULL,
          -- values before the edit
          genre_only 0|1 DEFAULT 0,  -- the genre alone changed, on an import not otherwise edited
          edited_by → members ON DELETE SET NULL, edited_at)
          INDEX (concert_id, id)
push_subscriptions (id PK, group_id → groups ON DELETE CASCADE, member_id → members ON DELETE CASCADE,
          device_id NULL → devices ON DELETE CASCADE,  -- NULL: from before slice 43, until re-posted
          endpoint, p256dh BLOB, auth BLOB, created_at, notified_until,  -- events up to then sent or dropped
          UNIQUE (group_id, endpoint))  -- one browser, one endpoint for all its groups
push_keys (id PK CHECK (id = 1), private_key BLOB)  -- VAPID
-- members also: push_kinds (CreateMember sets 'added reminders tickets'; the column DEFAULT 'added reminders' is unused), reminded_on NULL (Paris date), after_on NULL (Paris date of the last « Après mes sorties », apart from reminded_on), seen_on NULL (Paris date of the last visit),
--   feed_token NULL UNIQUE (the calendar feed's, in clear; cleared by rotate-secret)
-- statuses also: answered_at NULL (when the answer last changed; NULL before slice 22, never notified),
--   ticket_at NULL (when the ticket last became news; NULL before slice 24, never notified)
```

- `name` is stored with spaces trimmed and collapsed; `name_key` = `strings.ToLower(name)`, the one rule for "same name" and for sorting (byte order: « Élodie » sorts after « Zoé », accepted). No accent folding or Unicode normalisation (would need `x/text`): « Elodie » and « Élodie » are two names.
- Main page = 3 queries per group (live concerts with creator name and source; their statuses with member names; the followed venues), assembled in Go: no N+1.
- `inGroup` (web) resolves the secret, sets `Cache-Control`, then the account cookie → device → account → its member in this group (`AccountMember`); none (no cookie, a deleted device, an account without member here) is no identity. `fromCookie` (`/c`, `/n`) does the same once the group cookie gave the group.
- An account left without member (its members deleted) is harmless at this size and kept.
- One accessor `Concert(groupID, id)` filters `group_id` and returns a deleted concert flagged `Deleted`: every route answers 404 for it but restore, which updates only a deleted row of the group, and the deleted banner. Status writes also check the member belongs to the group.
- Required: artist, date, venue. Optional: time, address, ticket link, on-sale date (a link is often not known yet), price, description, « Complet » (sold out, unticked by default), genre, a listening link per artist. At most 100 members and 500 upcoming concerts per group (422 beyond; edits and restores included; past ones never lock a group) and 1000 rows with past and deleted ones, so the disk cannot fill: at 1000 rows, a create purges, oldest first and with its statuses (ratings and tickets included) and revisions: a past row that is deleted or an unanswered import; another deleted row, except an upcoming import's; a past row; last, an upcoming import's tombstone (only abuse gets there; that import may then come back). Never a live upcoming row. At most 20 revisions per concert, older ones pruned on each edit: worst case ≈ 1000 × 20 × 11 kB (a 2000-rune description is up to 8 kB) ≈ 220 MB per group, bounded since only the operator creates groups. « Today » (Paris) is passed to the store by web.
- An edit that changes something first copies the current values into a revision, in one transaction (`INSERT … SELECT` with NULL-safe `IS NOT`, so a no-op records nothing). Revision lookups join the concert, checking group and liveness in the same statement.
- Validation (`internal/validate`, also applied to prefilled values; `CleanName` for member names; `parseForm` only caps the body): text trimmed, 1–100 runes (name 1–30), valid UTF-8, no invisible characters (control, format, variation selectors, default-ignorable, braille blank), member names starting with a letter or digit; dates `YYYY-MM-DD`, time `HH:MM`; ticket URL absolute `http`/`https` with an ASCII host and no user part (`fnac.com@evil.example`), ≤ 2000 bytes, tracking parameters (`utm_*`, `fbclid`, `gclid`, `igshid`, `mc_cid`, `mc_eid`) dropped; venue saved as the group already spells it (`validate.KnownVenue`: case, accents, spaces and punctuation ignored; the most used spelling); price free text ≤ 30 runes, a bare amount (« 12 », « 12,50 ») followed by « € »; genre free text ≤ 60 runes; a listening link is a ticket URL on a listening site (YouTube, youtu.be, SoundCloud, Bandcamp, open.spotify.com, Deezer, Apple Music, or their subdomains), `http` upgraded to `https`), kept per artist of the line-up, matched ignoring case, in its order and spelling, dropped once its artist leaves the line-up; description ≤ 2000 runes, line feeds kept (blank-line runs folded into one).
- Prefill of price and description: schema.org `offers` give a euro range (« 29–32 € », currency inherited, absent = euros, 0 and ≥ 10,000 skipped); every JSON-LD text gets HTML entities decoded (WordPress encodes them); the event's `description` gets other blanks (tabs, braille blank) turned into spaces and invisible characters stripped (the form would reject the whole text; a site rule's description too) and words glued by stripped markup separated (« SNIPERGroupe », « énergie.KENZ », a heading repeated by its paragraph « LémanLéman »; « LiveUne » stays, as « OurHome » or « McCartney » would); one longer than 2000 runes is cut at a line or sentence end, else between words, in its second half (else at the limit) with « … ». JSON-LD `genre`, a string or an array, is joined with « , » (blank and repeated items dropped). Open Graph descriptions are never used (Retour de Scène serves its menu there); Retour de Scène's rule reads the price and artist blocks between « Billetterie » and « Lieu ». La Belle Électrique's venue page gives its artist blocks between « Billetterie » (after the date) and « Où ? », without photo credits or social links (none without « Où ? »), which its billetterie's description replaces after the hop; once sold out (« COMPLET • » title: « Complet »), it links Reelax instead of its billetterie, kept as the ticket link (the venue's `Ticketing` allows it for the sync).
- Writes use `_txlock=immediate` and `busy_timeout`; status writes are upserts (idempotent). `synchronous(NORMAL)` may lose the last commits on power loss: accepted.

## Routes

All under `/g/{secret}` (written `…`) but `/healthz`, `/static`, `/c` and push's `/sw.js` and `/n`; unknown secret → 404. Every POST: `CrossOriginProtection`, then 303 (Post/Redirect/Get) — htmx requests get a fragment instead where noted.

| Method | Path | Role | Response |
|---|---|---|---|
| GET | `/healthz` | DB ping | text |
| GET | `/catalog`, `/catalog/error` | demo only (`serve-demo`): the named values and components; the 500 page, for `verify-ui` | page |
| GET | `/static/{name}` | hashed static file | file |
| GET | `/` | « Tes groupes »: the account's groups (slice 42, 43) | page (`private, no-cache`, varies on `Cookie`); 303 to the only one; the 404 page without any |
| GET | `…` | invitation (no identity, optional `next`; the group link's preview) or « Notre liste »; `?genre=<key>` on any view, `?past=all` every past concert, `?added=<id>` / `?restored=<id>` / `?deleted=<id>` banner on any view, `?account=new` the account banner on any member page; the former `?mine=1` and `?affiche=1` (`&salle=`, `&nouveau=`) redirect to their paths, every other parameter kept ([ADR 0016](decisions/0016-url-conventions.md)) | page; 301 (`private, no-cache`) for a former query |
| GET | `…/mine` | invitation (`next` `/mine`) or « Mes sorties »: concerts I answered; same parameters | page |
| GET | `…/listings` | invitation (`next` `/listings`) or « À l'affiche »: upcoming imports and the list; `?venue=<key>`, `?new=1`, `?genre=<key>`, banners | page |
| POST | `…/join` | claim a free `member_id` or create `name`, for the browser's account (a new one, with this device, without); `…/me`, the picker's, still accepted | 303 `next` (a concert, edit or add-form path, `/news`, `/mine` or `/listings`) or `…`, with `?account=new` when the account is new; 422 invitation (claimed name, invalid, group full) |
| POST | `…/join/code` | a device `code` from another device of an account in this group: this browser becomes its device (leaving its own account) | 303 `next` or `…`; 422 invitation; 429 while code entry is closed |
| GET | `…/device` | « Cet appareil » | page |
| POST | `…/device/code` | a new code for adding a device, replacing the live one | page, `no-store` |
| GET | `…/device/sign-out` | the sign-out's confirmation, with the last-device warning | page |
| POST | `…/device/sign-out` | delete this device (its push rows go with it), expire `account` | 303 `…` (the invitation) |
| GET | `…/news` | « Quoi de neuf »: « Bientôt », « Cette semaine », the push settings, « Mon agenda »; `?agenda=new` its banner | page |
| POST | `…/agenda` | create my calendar feed, or replace its address | 303 `…/news#agenda`, `…/news?agenda=new#agenda` once replaced |
| POST | `…/logout` | « Ce n'est pas moi », before slice 43 (stale tabs): deletes nothing | « Cet appareil » page |
| GET | `…/concerts/new` | add form; `?url=` pre-fills from the ticket page | page; htmx swaps the form (`hx-select`) |
| POST | `…/concerts` | create; `anyway=1` skips the duplicate check | 303 `…?added=<id>#c<id>`; 422 form (invalid or duplicate); 422 if the group is full |
| GET | `…/concerts/{id}` | old and internal concert URL; sets the group cookie | 303 `/c/<token>`, query kept |
| GET | `…/concerts/{id}/edit` | edit form | page |
| POST | `…/concerts/{id}/refresh` | « Relire la billetterie »: fills the posted form's empty fields and offers the differing ones from the ticket link's page (the hop included), for every concert; `use=<field>` takes the offered value posted back as `source_<field>`, reading nothing; saves nothing | form page (200, as htmx swaps no 4xx) |
| POST | `…/concerts/{id}/genre` | add the missing `genre` alone (validated alone), recording a revision | 303 `…/concerts/{id}?saved=<rev>`; 303 `…/concerts/{id}` (no banner) if it already has one; 422 page if empty or too long |
| POST | `…/concerts/{id}` | update, recording a revision | 303 `…/concerts/{id}?saved=<rev>`; 422 form; 422 if the group is full |
| POST | `…/concerts/{id}/rating` | set my `rating` of a past concert I answered « J'y vais » (empty clears); `back` = `list`, `mine` or `concert` | htmx: status block fragment, also when refused (the reason in its note, focused: htmx swaps no 4xx); else 303 to `…?past=all#c<id>`, `…/mine?past=all#c<id>` or the concert page; 422 a page if not rateable |
| GET | `…/concerts/{id}/history` | edits, newest first, with the fields each changed, then how the concert came | page |
| POST | `…/concerts/{id}/revisions/{rev}/revert` | go back to before that edit (an edit itself); before a genre-only one with no newer full edit, its genre alone | 303 `…/concerts/{id}?reverted=<rev>`; 422 if a value is no longer valid or the group is full |
| POST | `…/concerts/{id}/delete` | soft delete | 303 `…?deleted=<id>` |
| POST | `…/concerts/{id}/restore` | undo delete | 303 `…?restored=<id>#c<id>` (`…/listings?restored=<id>#c<id>` for an upcoming import nobody answered, plain `…` for a past one); 422 if the group is full |
| POST | `…/concerts/{id}/ticket` | set my `ticket` (`spare1`…`spare4`; empty clears) on an upcoming concert I answered « J'y vais » | htmx: status block fragment, always the concert page's (`back=concert`), also when refused (the reason in its note, focused); else 303 to the concert page; 422 a page if refused |
| POST | `…/concerts/{id}/status` | set `status` (empty clears); `back` = `list`, `mine`, `concert`, `listings` (`affiche`, its former name, still accepted) or `news`; `venue` (or `salle`) under `listings` | htmx: status block fragment, with the status region out of band (« Retiré de la liste du groupe, toujours à l'affiche. » in the block and the region when clearing the last answer of an upcoming import from the list); else 303 to `…#c<id>`, `…/mine#c<id>`, `…/listings[?venue=<key>]#c<id>` for `listings`, `…/news#soon-title` for `news`, `…/listings#c<id>` (on clearing the last answer of an upcoming import from the list; `…` or `…/mine` for a past one) or the concert page |
| GET | `/c/{token}` | concert page with the group cookie (`?saved`, `?reverted` banners), else public card | page; 404 page |
| GET | `/c/{token}/agenda.ics` | one-event calendar, public | `text/calendar` |
| GET | `/agenda/{token}/concerts.ics` | a member's calendar feed, for their calendar provider; unknown or replaced token: the 404 page | `text/calendar`, `inline`, `no-store` |
| GET | `…/manifest.webmanifest` | the group's web app manifest (`id` `/g/<group id>`, `start_url` the group link, `scope` `/`) | `application/manifest+json`, `no-store` |
| POST | `…/push` | subscribe this browser (`endpoint`, `p256dh`, `auth`) for me; moves it from another member | 204; 400 invalid; 422 past 10 per member |
| POST | `…/push/delete` | delete this group's row for `endpoint` | JSON `{"deleted": bool, "elsewhere": bool}`: there was a row; another group still uses it |
| POST | `…/push/kinds` | my notification kinds (`kind`, repeated) | htmx: 204; else 303 `…/news` |
| GET | `/sw.js` | service worker (not hashed: its URL must stay) | JS, `no-cache` |
| GET | `/n/{group}`, `/n/{group}/listings`, `/n/{group}/news` | a notification's group link: the group cookie gives the secret | 303 to the same view under `/g/<secret>`, `/listings` keeping only `?new=1` (a notification of new imports only; `/news`: several events); the former `/n/{group}?affiche=1&nouveau=1` and `?news` straight to `…/listings?new=1` and `…/news`; 404 page |

- Every GET under `…` refreshes the group cookie (threat model, public concert link).
- Routes needing an identity (all but the invitation, `/join`, `/me`, `/join/code`, the old concert URL, the concert page and history) redirect to `…` (303) without one.
- A top-level GET (`/`, `…`, `/c`, `/n`; not htmx, static or manifest) without account cookie migrates old group cookies (threat model).
- htmx requests get `HX-Redirect` instead of a 303 (htmx would swap the target page into the fragment) and `HX-Refresh` with a 404 (htmx swaps no 4xx).
- Errors: 404 for unknown concert or a concert of another group: inside a group, a page « Sortie introuvable » with the group header and, after the text, « Revenir à notre liste » as a block button (slice 36; htmx gets `HX-Refresh`, then that page); an unknown secret (rotated, truncated or never issued), static file or any other path (the site's root too when the browser sends no valid group cookie; others through a `GET /` catch-all) gets the same page « Page introuvable », which reveals nothing, with a hint to ask whoever runs the group (not the members: a rotation cuts off the leaker). Error pages share `notfound.html` (`errorPage`): French, an h1, the group header and « Revenir à notre liste » where the group is known, « Sorties » alone otherwise; also the 422s of a no-JS form (group full, a revision no longer valid, a refused rating or ticket). 500, for a navigation (`Sec-Fetch-Mode: navigate`, or none and no `HX-Request`: Safari before 16.4 sends none), is the same page without group: « Ça n'a pas marché », « Une erreur de notre côté : réessaie dans un moment. », then on a GET a block button « Réessayer » reloading the same URL, on a POST « Reviens à la page précédente pour réessayer. » (« Rien n'a été enregistré » is not promised after a partial write); `fail` executes it itself, since `render` calls `fail` on a template error, and falls back to the plain text if that fails too. htmx and `fetch` requests (`push.js` shows the body as a message) keep a plain generic text. Details only in logs (slice 36). Pages render into a buffer first, so a template error never sends a truncated 200.

## Edge cases

- **Duplicate name** (same `name_key`): 422 invitation, field refilled with the name + space for an initial; a free name also offers « C'est moi », a claimed one says « Ce nom est pris » and points to a code. Two concurrent creates: the unique index decides, the loser sees the same message. The field says « Ton nom », not « Ton prénom »: in groups with namesakes (e.g. colleagues), the first one can type an initial too.
- **Lost cookie** (new phone, cleared browser): a code from another device of the account; with none left, the operator's `device-code`. No data is tied to a device.
- **Stale cookie** (device signed out, member deleted, account without member here): no identity → invitation.
- **Two concurrent claims** of one free name: one wins (`UPDATE … WHERE account_id IS NULL`), the other sees « Ce nom est pris ».
- **Replayed join** (a double tap on a slow network cancels the first join, whose cookie is lost while its claim committed): each invitation render carries a one-time `join` value (128 bits); the join stores its SHA-256 on the new account, and a join sending it again within 10 minutes signs this browser in to that account (a new device, one transaction) instead of « Ce nom est pris ». `join.js` also disables the buttons once a form is sent. Not covered: two tabs migrating at once on deploy day (operator's `device-code`).
- **Secret rotation**: the old link 404s; members open the new one and their account still recognizes them; data is untouched. Concert links keep working: the old group cookie no longer resolves, so they show the public card until the new link is opened.
- **Concert without time**: card and page show the date only; `.ics` becomes an all-day event; sorting puts it before timed concerts the same day.
- **Past concerts**: a concert moves to « Passées » the day after its date (Europe/Paris), newest first.
- **Delete and undo**: delete sets `deleted_at`; the main page banner offers « Annuler la suppression » (POST restore). Deleted concerts are hidden everywhere; their pages, edits and status writes 404 (stale tab); statuses kept for undo, until the row cap purges them (Data model).
- **Deleted member**: their statuses, ratings and tickets go (cascade); their concerts stay, shown without « ajoutée par ».
- **Ticket URL**: only `http`/`https`; rendered with `rel="noopener noreferrer"`.
- **Edit history**: going back to a revision is an ordinary edit with its values, so it is recorded and can be undone; they go through today's validation first (a value accepted then but refused now → 422, nothing written). Concurrent edits: last write wins, each recorded. A deleted member's edits stay, as « Ancien membre ». The history page is readable without identity (like the concert page), its buttons are not.
- **Ratings**: changing or clearing one's status drops one's rating (`SetStatus`); « J'y vais » posted again keeps it. A rated concert whose date moves to the future (an edit, or the sync updating an import) keeps the rating stored but hidden, shown again if the date returns to the past. A refused rating without JS is a 422 page with « ← Notre liste ».
- **Tickets**: a change of answer other than « J'y vais » drops one's spare places (under htmx, with the note « Places en trop retirées. »); so does clearing the answer. A concert moved to the past keeps its tickets stored but hidden, shown again if the date returns to the future. Clearing an absent ticket is not an error. A refused ticket without JS is a 422 page.
- **Double submit**: status, rating and ticket writes are idempotent (the form sends the target state, not a toggle); a second create asks first, as for any duplicate concert.
- **Duplicate concert** (add only): a live concert of the group with the same date and artist (case ignored, as member names) re-renders the form with 422, fields kept, and a warning (framed, not the error style: nothing typed is wrong): « <artist>, <date>, est déjà dans la liste (<venue>, ajoutée par X). Voir cette sortie », focus on that link; « Ajouter quand même » (`anyway=1`) comes after « Enregistrer », which stays the button Enter submits. Against an upcoming import nobody answered: « <artist>, <date>, est à l'affiche (annoncée par <Source>) : réponds-y et cette sortie rejoindra notre liste, pas besoin de l'ajouter. Voir cette sortie », without « Ajouter quand même » or « Enregistrer » (it would only warn again); a past one is in no view, so it gets the plain warning. A warning, not a constraint: an artist may play twice a day, and two concurrent adds both pass. An edit is not checked.
- **Venue imports**: a deleted import stays a tombstone and never comes back; a member's edit (even reverted) makes the row the members', no longer updated by the sync, whose own updates leave no revision (the history may show only « Annoncé par <salle> » while the venue moved the date). An edit changing the genre alone on a row never otherwise edited (« genre only », slice 28) does not: the sync still updates the other fields and keeps the member's genre over the venue's (the venue's again once emptied); unfollowing deletes such a row if unanswered, and following again re-imports it without that genre. An event gone from a later listing (cancelled) stays until a member deletes it. Answering adds an import to « Notre liste », where it stays while answered, past included; it stays « À l'affiche » while upcoming; clearing its last answer takes it out of the list (htmx: « Retiré de la liste du groupe, toujours à l'affiche. » in its status block); editing does not. A past unanswered import shows nowhere. One concert spelled differently by two sources gives two rows, deleted by hand.

## Slices

One slice per branch, fast-forwarded when it is one commit, else merged with `--no-ff`. 0–11 shipped as v1.

0. Skeleton: groups, `new-group`, `/g/<secret>`, `/healthz`.
1. **Members and identity**: names as buttons plus a « Ton nom » field; a taken name offers « C'est moi » or an initial; « Ce n'est pas moi » on every page; `list-groups`, `rotate-secret <group-id>` (prints the new link; everyone picks their name again), `delete-member <group-id> <name>`, `rename-member <group-id> <name> <new-name>`; later `merge-members <group-id> <name> <into-name>` (refused on differing answers), `rename-group`, `delete-group <group-id> <name>` (the exact name, admin backs up first), all in one command table that is also the usage text.
2. **Concerts**: artist, date, optional time, venue, optional address (concert page only, with « Voir sur la carte »: an OpenStreetMap search for « venue, address »), optional http(s) ticket link, optional on-sale date; editable; soft delete with « Annuler la suppression »; « ajouté par X » on the concert page; « Prévenir le groupe » (`wa.me`, [ADR 0007](decisions/0007-plain-whatsapp-link.md)) right after adding, since slice 11 « Partager » ([ADR 0010](decisions/0010-share-sheet.md)).
3. **Statuses**: interested / going; tapping the active one clears it. A third one, « J'ai mon billet », was merged into « J'y vais » after v1 (migration 0007): members rarely came back to set it once they had bought.
   - One status block (names per status, my buttons) shared by card and concert page; htmx swaps that block only, and buttons keep stable ids so focus survives.
   - The active button submits an empty status, so every POST states the target state: a double tap is harmless.
   - A tap while the previous answer is still sending waits for it, then goes with the value it was tapped with (`push.js`), so the last tap wins on screen and on the server, whatever order the network delivers them in; aborting the first in the browser (`hx-sync` replace) could not recall it from the server. The buttons stay enabled to keep the focus.
4. **Single main screen**: upcoming concerts grouped by month; « Mes concerts » filters the same list; « Passés » (collapsed, newest first, no buttons; « J'y étais » since slice 14) from the day after the date; « sam. 14 mars · 20 h », Europe/Paris. « Today » is the Paris date of the injected clock.
5. **Prefill from a ticketing URL** (`internal/prefill`), manual entry on failure.
   - Sources, in order: the page's JSON-LD event, wherever nested; meta tags and `<title>` for the artist, never a date; for venue pages without an event (L'ilyade, La Source, Retour de Scène, La Belle Électrique) and AgendaTrad's event pages (bals, festivals), a rule per host on the visible text, run only when JSON-LD gave no date and filling only empty fields. How each field is read: comments in `internal/prefill/parse.go` and `sites.go`, fixtures in `testdata/`.
   - Most other French ticketing sites block plain clients (401/403/429 or a challenge), so manual entry is the common path. Shotgun puts a JS challenge on every host and has an organiser-only API; `robots.txt` allowing all does not authorise passing a challenge: no browser User-Agent, challenge solving or proxy. Since slice 20 a Shotgun link is never requested, see there; HelloAsso too (a JS challenge, seen 2026-12-06).
   - AgendaTrad names the billetterie after « Billetterie: » (often HelloAsso): it replaces the pasted link the same way, never read in its place (no hop).
   - A venue page that names its billetterie (La Belle Électrique, La Source): `Fetch` reads the billetterie instead (one hop); its link replaces the pasted one, with « Lien de billetterie trouvé sur cette page », and in « Relire la billetterie » too (the one non-empty field it replaces).
   - Client and limits: see the threat model (SSRF). Fetched values lose invisible characters (other blanks become spaces), then go through `validate.Lenient`, the sync's rule too: an artist, venue, address or genre too long is cut with « … », the description cut at a sentence, any other invalid value dropped, and an on-sale date after the concert dropped. « Complet » comes from schema.org `offers.availability` (sold out when an offer is `SoldOut` and none on sale), unknown when the page does not tell. The user sees one generic message, never the error.
   - `GET …/concerts/new?url=`: a separate GET form above the main one (Enter in the main form saves); htmx swaps `<main>` and pushes the URL. The outcome is tied to the focused field (`aria-describedby`); « Lecture de la page… » sits in a live region present before the request.
   - « Relire la billetterie » (edit form): a button inside the main form, after « Enregistrer » so Enter saves; it posts the fields as typed (`formaction`, `formnovalidate`) and fills only the empty ones (and replaces a venue page's link by the billetterie it names, as above), nothing saved until « Enregistrer ». Only the link is checked then; focus goes to the first filled field, else stays on the button (« Rien de nouveau sur la billetterie. »).
     - Since slice 12 it also offers, under each filled field the source gives another value for, « La billetterie indique : <value> » and « Utiliser » (a submit button posting `use=<field>` to the same route, the form's values and the offered ones as `source_<field>` hidden fields: nothing is read again). Never the description, never an empty value (a field is never cleared), « complet / pas complet » for the checkbox only when the page tells. A summary above the form (« N champs diffèrent : … Rien n'est enregistré avant « Enregistrer ». ») takes the focus's description: autofocus on the first differing field, described by the summary and its line; after « Utiliser », on the replaced field.
     - Source: the ticket link's page, read through prefill (limiter, errors, the hop), for every concert, imported or added by hand: one path, the same form for both. So an import whose page gives nothing shows « Rien trouvé », one without a link is asked for it, and an edited import sees its page, not its venue's listing.
6. **« Ajouter à mon agenda »**: one concert's `.ics`, no feed, so the secret never reaches a calendar provider (a feed with a token of its own came with slice 37).
   - Hand-written RFC 5545: no METHOD (Outlook would see an invitation); UID `concert-<group>-<id>` (no host, RFC 7986); timed concerts in UTC with a 3 h end (no VTIMEZONE), date-only ones `VALUE=DATE` with an exclusive next-day end; SUMMARY, LOCATION (« venue, address »), DESCRIPTION « Billets : <link> » only.
   - TEXT escaping (a field cannot start a property line), folding at 75 octets on rune boundaries, CRLF; golden files. `attachment; filename="concert.ics"`, `private, no-store`. An edited concert re-imported on iOS is not updated (known limit).
7. **Link previews** (WhatsApp, Signal, iMessage, Telegram…): the previewer (the sender's phone for WhatsApp, Signal and iMessage, the provider's servers for the others) never has the identity cookie, so it gets the picker for the group link and, since slice 10, the public card for a concert link, never the list.
   - Concert page: `og:title` (artist), `og:description` (date · venue); picker: `og:title` (group name) and a generic `og:description`, no member name. Both: `og:url` (from `CONCERTS_BASE_URL`), `og:site_name`, `og:type`, `twitter:card` (Discord's large layout), shared in partial `ogCommon`.
   - One static `og:image` for every page (1200×630, no text, stub in the central square that WhatsApp's thumbnail keeps) and a 180×180 `apple-touch-icon` (iMessage and Signal fall back to it; no SVG support). A per-concert image would need a font and a new dependency to repeat `og:title`.
   - Previewers need the https base URL and must not be blocked: never add a disallow-all `robots.txt`. A preview travels with the message, so a change never reaches links already sent.
8. **Desktop layout**: the 48 rem layout of « Visual direction »; `verify-ui` also runs at 768 px (overflow, axe). Answers beside the info gave way to the card's strip (« Lighter cards »).
9. **Edit history**: every edit is traceable and reversible, without accounts or roles (ADR 0002 kept).
   - « modifié par X · Voir l'historique » on the concert page; the banner after an edit offers « Annuler ».
   - History page: one entry per edit (« Tom · mar. 3 mars à 18 h 05 », Paris time), only the fields it changed as « Salle : V → W » (reads aloud, no `<mark>`), and « Revenir avant cette modification » (also undoes newer edits; « Rétablir » names undelete); « Aucune modification. » if never edited.
   - Out of scope: detecting concurrent edits, history of statuses and deletes, history on the list's cards.
10. **Public concert link** ([ADR 0009](decisions/0009-public-concert-link.md)): members share what they see, so the concert page moved to a secret-free `/c/<token>` (see the threat model) instead of adding a share button.
   - Old concert URLs, the picker's `next` and post-edit redirects reach it through a 303. Cards, `og:url`, `<link rel="canonical">` (Chrome on Android shares it), « Prévenir le groupe » and the history page link to it directly; the `.ics` is served under it (`/c/<token>/agenda.ics`), and its old address under `/g/` is gone (404).
   - Out of scope: secret-free list and forms (their addresses still hold the secret), revoking one concert's link.
11. **Lighter concert page**: one orange button (« Billetterie »); the date and title move into the patterned head; « Écouter » becomes one pill per artist, « Ajouter à mon agenda » a link among the facts, « Prévenir le groupe », here and in the « Concert ajouté » banner, a secondary « Partager » opening the share sheet ([ADR 0010](decisions/0010-share-sheet.md)).
12. **Venue agenda import** ([ADR 0011](decisions/0011-venue-imports.md)): the daily `concerts sync` (systemd timer) copies the upcoming concerts of the venues a group follows into its concerts; screens, routes and threat model above.
   - `internal/agenda`: the compiled-in venues (MC2, La Belle Électrique, L'ilyade, L'Ampérage, La Source, Austra Rocks, Retour de Scène, RPO), one parser per venue (fixtures in `testdata/`), the polite fetcher and `Sync`. Music events only, club nights included; each needs the venue's stable id (`source_id`).
   - RPO, a promoter touring the region: read through its agenda's own « Concerts » filter, kept only in the towns of Grenoble-Alpes Métropole (its « Grenoble » location takes in Voiron); a card gives no hall, so the town stands for it, and no time; its link is the tour's page, so the id is that page and the date; a card without a page waits for a later run.
   - Each listing is cleaned (statuses and mentions that are no artist leave the title, « Complet » sets `sold_out`), then goes through `validate.Lenient`, as the form's prefill (see slice 5): a value it would refuse is dropped, never the event, unless the artist, date or id is missing. Genre (migration 0013) is an editable field like the price. Rules per venue: comments in `internal/agenda/parse.go` and `parsers.go`.
   - Sync: followed venues only, halls before promoters (the hall's copy wins), each read within its own deadline then applied at once, so a slow or failing venue costs the others nothing; one transaction per group and venue (`created_by` NULL, `source` and `source_id` set), nothing applied if the group stopped following the venue since the run began. Limits and deadlines: constants in `sync.go` and `venues.go`.
   - Per event: inserted unless the group has the same bill or ticket link that day from elsewhere, live or deleted; a row the import owns (live, never edited; a genre-only edit is none since slice 28) updated in place; imports stop at 400 upcoming concerts, 100 kept for members.
   - Event pages (La Belle Électrique, La Source, Retour de Scène): each read once through `prefill`, kept in `event_details`, filling what the listing lacks (the listing wins); a few per run, the rest waits (`event_pages_left`); the venue fails when none of the pages it read had a date.
     - A page naming its billetterie (La Belle Électrique, La Source) is read with it, as `prefill.Fetch` does for a hand-added concert (`prefill.Hop`: the billetterie wins field by field, the page fills its gaps), so an import gets the same fields: time, price, ticket link, address (another hall's only: the venue's own events take the compiled address, slice 40), description (cut as the form does) and on-sale date (dropped if after the concert). A merged result dated otherwise than the listing falls back to the page's alone; a hop that failed (404, 500, off the site, another date) leaves the event page as the link, as for a hand-added concert. The listing's price wins in the sync, while « Relire la billetterie » may offer the billetterie's: « Utiliser » makes the import edited.
     - The sync reads a page once; one read before its ticketing opened is not read again, but « Relire la billetterie » reads it for the member who cares.
     - A hop cut short (budget, the venue's deadline, 429/503) keeps the page's result unread (`read_at` NULL), so the next run reads both again; any other hop failure keeps it as read. Migration 0019 marked every row unread, so each page is read again once.
   - Fails (non-zero exit) when a venue failed, or its listing had no dated item (past ones count) or no valid upcoming one, its parser's breakage sign (slice 20: a venue between seasons that keeps past items is fine; a listing of items its parser skips only, comedy or talks, still fails). Logs: venue key, host, group id, counts; never a URL or a concert's text; the data check names concert ids (slice 40).
   - « À l'affiche » shows the list's ticket cards: compact rows first, dropped because they looked unlike the list.
   - CLI: `list-venues`, `follow-venue`, `unfollow-venue` (deletes the venue's rows nobody answered or edited beyond their genre), `sync`.
   - « Nouvelle » on « À l'affiche » and its `new=1` filter (`nouveau=1` before slice 41): see that screen.
   - Out of scope: a genre filter (vocabularies differ per venue; since added by family, see « Genre » on the main screen), a concerts/club filter, MC2's event pages (its link is on the page only), Retour de Scène's ticket link (a Weezevent widget), RPO's halls, times and ticket links (on its tour pages, one per tour, several dates: no prefill rule), per-member « seen » state, on-sale reminders, members choosing venues, following artists, aggregator APIs (ADR 0011), arenas behind bot protection (Summum, Zénith: prefill by hand), Drak-Art (Facebook only), detecting cancellations, a « mis à jour par la salle » history.
13. **Other groups**: the group cookie moves to `Path=/`, so a group's main page lists the other groups this browser opened (« Autres groupes », placement picked on a mockup); `Vary: Cookie` on group pages. Each GET also expires the former `Path=/c` copy, which `/c` would otherwise read first (code comment: when to remove it). After the deploy, a group joins the list once its link is opened again. The demo has a second group, « Les collègues », which `verify-ui` opens first.
   - Out of scope: a « Tous mes concerts » view across groups, answering once for several groups ([later.md](later.md#several-groups-per-person)).
14. **Ratings**: a member who answered « J'y vais » rates the concert once past: « J'ai aimé », « J'ai pas aimé » or « C'était ultra méga ou yé trop naze » (a joke the group asked for, verbatim); tapping the pressed one clears it. Migration 0015 adds `statuses.rating`.
   - Same status block as the answers (form parameterised by field and label, stable ids `c<id>-<rating>`); on a past concert rated members leave « Y va / Y vont » for their rating's line: « A aimé / Ont aimé », « N'a pas aimé / N'ont pas aimé », « Ultra méga ou yé trop naze », then « Y va », then « Intéresse ». Not on the public card (no names there).
   - Out of scope: rating on the concert's evening (« past » is the day after), rating without having answered « J'y vais », a count of concerts left to rate.
15. **À l'affiche kept, past answers**: an answered import stays « À l'affiche » while upcoming (it used to leave it), and past concerts take « J'y étais », so the group records who went; the list is unchanged (concerts members added, plus answered imports).
16. **Four ratings**: ratings run from love to hate, no neutral: « J'ai adoré », « J'ai aimé », « J'ai pas aimé », « J'ai détesté » (lines « A adoré / Ont adoré », …, « A détesté / Ont détesté »), in that order, replacing slice 14's three. Migration 0016 rebuilds `statuses` for the new CHECK and turns « ultra méga ou yé trop naze », which meant either end, into « détesté » (the user's choice).
17. **Tickets**: on an upcoming concert, « Je cherche un billet » for a member who answered (« J'y vais » no longer implies holding one), « J'ai N places en trop » (N from 1 to 4) for one who goes; sold out or not. Lines on cards and the concert page, buttons on the concert page only. Migration 0017 adds `statuses.ticket`, one column since both at once means nothing.
   - Out of scope: buttons on cards, a count field, restricting « Je cherche » to sold-out concerts, ticket lines on the public card (no names there).
18. **Listening links**: each artist of the line-up may have its own link (YouTube, SoundCloud, Bandcamp, Spotify, Deezer, Apple Music) behind its « Écouter » pill, which names the platform; without one, the YouTube search stays. Migration 0018 adds `listen` to concerts, revisions and `event_details`, and marks every event page unread so the sync reads each once more for its links.
   - Form: « Liens d'écoute » under « Artiste », one input per artist (posted beside a hidden `listen_artist`, so pairs survive any re-render); with htmx, a change of « Artiste » GETs `/g/<secret>/concerts/listen` and swaps them, links kept by artist. History, revert, prefill and « Relire la billetterie » (empty links only) handle them as other fields.
   - From pages (prefill, and the sync's event pages, venue's site only): `<a href>` and players (`<iframe>`, YouTube `/embed/` turned into its video's page; tarteaucitron's consent-held `youtube_player`) on a listening site. A link goes to the artist a path segment (or Bandcamp subdomain) names, folded: equal, containing the name (4 characters or more), or within it (5 or more, site words such as `watch` or `artist` excepted); a single artist left without one takes the first player, never a plain link, which may be the site's own channel.
   - Out of scope: MC2's event pages (only MC2's own channel, an hour off), playing in the page (iframes: tracking).
19. **Lighter cards**: the answers move to a strip at the foot of the card, under a perforation, unframed until pressed (filled pill), at every width; a card's ratings show their icon only, on « J'y étais »'s line; status lines share wrapping lines; « Billets ↗ » closes the meta line of an upcoming concert with a ticket link. « Notre liste » and « À l'affiche » share one list in `group.html`; « N nouveaux » becomes a toggle chip. Mockup choice (2026-12-04): a strip, over icon-only answers or one « Répondre » menu. Picked on mockups (2026-12-05): unpressed buttons outlined; the pressed rating shows its word.
20. **Shotgun events through the venues' pages** ([ADR 0012](decisions/0012-shotgun-events.md)): Shotgun is never read (slice 5), but the venues selling through it name their events' Shotgun links.
   - `prefill.Unreadable` (shotgun.live, helloasso.com and their subdomains) is the one list of hosts never requested whose links are kept. A pasted one: « Cette billetterie ne laisse pas lire ses pages : essaie la page de la sortie sur le site de la salle, ou remplis à la main. », checked before the limiter; on « Relire la billetterie », « … : complète à la main. » (the edit form has no link to paste). A venue page naming one: it becomes the ticket link, unread, as a hop's would (« Lien de billetterie trouvé… »).
   - L'Ampérage: event pages read (date, time, price without multi-night passes, the `h1` as the form's artist, the Shotgun button); a site rule's artist comes after JSON-LD's, before the title's. Austra Rocks (Neyrpic, its Grenoble page): titles, dates without year, comedy skipped; past items stay listed, marked `close`, dated before today; event pages give the time when written after « | » and the Shotgun link, never a price.
   - Dates without year: `prefill.FrenchDateNear` (agenda's rule moved there); a weekday is never checked, venues get it wrong (L'ilyade's « Samedi 18 décembre » 2026, a Friday). Abbreviated months (« 18 déc 2026 ») read.
   - Sample of five Shotgun events (2026-12-04), fields among artist, date, time, venue, price and link: 12/30 → 22/30. Out of scope: on-sale dates (no source but Shotgun), events Austra Rocks does not list (club nights booked by promoters), a pasted Shotgun link looked up among the imports.
21. **À l'affiche, every concert**: « À l'affiche » shows every upcoming concert, the members' too, not only the venues' announcements; « Tous », now ambiguous, becomes « Notre liste » (the tab and the back links « ← Notre liste »). Answering a member's concert there says nothing about the list, which it never leaves.
   - Out of scope: « liste du groupe » in the answers' messages (still clear beside « Notre liste »).
22. **Web Push** ([ADR 0013](decisions/0013-web-push.md)): « Notifications sur cet appareil » in the main screen's footer (see that screen), `concerts notify` every 15 min (`concerts-notify.timer`), an installable app (manifest, icons, `/sw.js`). Migration 0021 adds `push_subscriptions`, `push_keys`, `members.push_kinds` and `reminded_on`, `statuses.answered_at`. The phone's « Ajouter » bar no longer covers the footer.
   - Out of scope: in-app « nouveau depuis ta dernière visite » (since slice 23), an `.ics` alarm, kinds per device (the page can't tell which subscription is this browser's when it renders), offline mode.
23. **Quoi de neuf**: a bell in the header with an unread dot opens `/g/<secret>/news` (see that screen): « Bientôt », « Cette semaine », and the push settings, moved there from the footer (1 member of 13 had found them). Mockup choice (2026-12-04, « A+B »): the bell's dot and a screen of its own.
24. **Spare places and sought tickets notified**: a fifth kind, « Places en trop et billets cherchés » (« Places en trop » since slice 25), on by default (rare and targeted; decided 2026-12-05), for every member but one who had unticked every kind; listed in « Cette semaine » too (see those screens). Migration 0022 adds `statuses.ticket_at`.
   - Out of scope: telling fewer spare places or a cleared ticket (the card shows it); not re-telling a ticket cleared then set again (needs the last told value; a re-offer is meant); telling a sought ticket to members going without spare places.
25. **No more « Je cherche un billet »**: no member had used it (2026-12-05), and « Ça m'intéresse » already says it to whoever has a place. The button and its line go; « Places en trop » notifies only members interested in the concert. Migration 0023 clears any sought ticket. A member going without a ticket yet answers « Ça m'intéresse » to be told.
26. **Notifications at night, by choice**: « Aussi la nuit (22 h – 8 h) » among the kinds, off by default (decided 2026-12-05): the quiet hours delayed spare places and friends' news by up to 10 h, while a member who wants none at night can still have them held. Stored as the kind `night`, so no migration; it names no event.
27. **Members listed for the operator**: `concerts list-members <group-id>` prints, by name (as the picker sorts them), the join date, the last visit (« vu le »), answers and concerts added on live concerts, push devices and kinds. Migration 0024 adds `members.seen_on`, the Paris day of the member's last request with an identity, written once a day at most (`resolve`); no time, visit count or device, and members never see it (decided 2026-12-05).
28. **Members add a missing genre**: on 2026-12-05, 55 of 174 upcoming concerts sat under « Autres », almost all without a genre (L'ilyade and MC2 publish none; most concerts added by hand predate the field), and editing an import froze it. The concert page offers « Genre » while it is empty (see that screen; `POST …/concerts/{id}/genre`, `store.SetGenre`: one transaction setting the genre alone, only while empty, so a sync between the page's read and the post loses nothing).
   - Migration 0025 adds `concert_revisions.genre_only`: an edit whose only changed field is the genre, on an import with no full revision yet, decided inside the `INSERT … SELECT`. It does not freeze the row (« Venue imports » in Edge cases); once a full revision exists every later one is full, so pruning (20 kept) never unfreezes a row. « Modifier » changing only the genre counts the same, if the row has not changed since the form was opened: a sync in between makes it a full edit, which freezes the row, as before slice 28. Going back before a genre-only revision with no newer full one restores its genre alone (validated alone), itself genre only; the history lists « Genre » only for it, as the sync's later updates leave no revision. Rolling back to an older binary freezes rows with genre-only revisions: harmless.
   - Suggestions (`genreSuggestions`, each in a family), and keywords « choeur », « chorale », « sacre », « sacree » and their plurals (Classique), « gospel » (Jazz & monde); œ and æ fold to oe and ae.
   - Out of scope: « Genre ? » on cards (a line on about 55 cards), a separate group genre ignored by the sync (no history or undo), reading genres from venue pages (MC2 and L'ilyade give only « Musique »), guessing from titles or a music database (partial or wrong guesses, an external service; kept for later if MC2 stays a gap).
29. **List redesign**: design review of 2026-12-05 (the stub loudest yet meaningless, who goes last, one pill and one ink for views, filters and answers, red on everything, genre chips on two or three rows). Mockups picked by the user (canvas « Concerts — 3 directions visuelles », board « D · Mélange »): genre-coloured stub (B), people as initials and the genre selector in one button (C), answers as a two-half control with mine tinted (A). See « Visual direction » and the Main and À l'affiche screens. The demo gains imports in rap, classique and scène (one card per family) and Martin, Inès and Nina (two-letter initials, six going on Fontaines once `verify-ui` answers: « +1 »). `verify-ui` gains the colour check and weighs `?past=all` and `?affiche=1` too.
   - Decisions: member discs in colour, every member in their tone (user, board « E »), over ink discs with only mine coloured (two reviewers' pick: calmer, fewer tones to check). Line labels keep today's agreement, « Intéresse : Marc, Sam », never « Intéressent » (user correction).
   - Dropped: the hashed pattern kept under the genre tint (two signals, one meaningless); « Autres » in grey (55 of 174 upcoming concerts on 2026-12-05: a grey wall reads as sold out or past); a solid band for the concert head (dominates the page); horizontally scrolling chips (rejected by lot 2: hidden chips), a `<select>` (needs JS or a submit button), a panel floating over the cards (stays open without JS); the people row on its own line (adds height to every answered card); « + 2 intéressés » without names (hides who, shown before), « Tom et toi y allez » (agreement per person and gender), « Intéressée » (gendered); a tone from a hash of `name_key` (not exported; the rank by id in the group is stable and gives the first 8 members distinct tones, which `ID % 8` did not: ids are global, with gaps); a query counter proving one members read per request (the roster argument makes every caller explicit); counts in the selector (not asked). Left for later, then done by slices 30–33: « Annoncé par » as chips, the concert facts as loose paragraphs, « Billetterie » red when sold out, the add form's blank optional fields, « Quoi de neuf » not grouped per concert.
30. **« Annoncé par » as a selector**: the genre's selector becomes one component (`.picker`, a `/* Component: */` section with its samples on `/catalogue`), used for the venues of « À l'affiche » too, after the genre's. Picked on mockups (2026-12-05, canvas « Concerts — écrans restants (design system) »): the venues in the genre's selector, over chips. See the À l'affiche screen.
31. **Concert facts and sold out**: the concert page's and public card's facts become labelled rows (`.facts-list`, a `/* Component: */` section with its sample on `/catalogue`); a sold-out « Billetterie » turns secondary under a line saying resale may still offer places. Picked on mockups (2026-12-05): concert page A « Fiche », sold out 1 « bouton secondaire ». See the Concert and Public card screens.
32. **The add form folds its optional fields**: blank or prefilled, the add form folds its empty optional fields under « Plus de détails », « Heure » and « Lien de billetterie » excepted; « Pré-remplir » turns secondary, « Enregistrer » the only filled button. Picked on mockups (2026-12-05): form A « un seul repli », over three sections (a new component, and a taller edit form for little gain). See the Concert form screen.
33. **« Quoi de neuf » per concert**: « Cette semaine » shows one block per concert (new component `.panel`) saying who acted this week and its current status lines, over day headings and one line per event; « Bientôt » and the notifications settings become blocks too, « Activer les notifications » a secondary button. Picked on mockups (2026-12-05): « Quoi de neuf » A « un bloc par concert », over the list's cards (as long as a list, duplicating « Notre liste ») and one sentence per concert (long once several things happen). The blocks list the concert's status lines rather than the week's events in the cards' format (« Y va : Sam » reads as « only Sam goes » when six go). See the Quoi de neuf screen.
34. **History as blocks with a diff**: each edit is a block (`.panel`) headed by its editor's disc, name and date, its changes as old struck → new bold (new component `.diff`), « (vide) » plain; the revert button is a text button described by the heading; a last block says how the concert came (added by a member, a deleted one, or announced by a venue), replacing « Aucune modification. ». `store.Revision` gains `EditedByID` for the disc. Picked on mockups (2026-12-05): history A « un bloc par modification », over a dated timeline with icon buttons (heavier, the revert competing with the content). See the History screen.
35. **The picker shows each member's colour**: each name button of « Qui es-tu ? » starts with the member's disc, hidden from screen readers, so one finds oneself by colour and initials as on the cards. Picked on mockups (2026-12-05): picker B « pastilles », over folding « Pas dans la liste ? » (it hides the path a new member needs; the duplicate warning already exists). See the Invitation screen.
36. **Error pages**: « Concert introuvable » in a group ends with a block button « Revenir à notre liste » instead of « ← Notre liste » above; from a shared link without the group, a line says to open the group's link in WhatsApp; an internal error on a navigation is a page (« Ça n'a pas marché », « Réessayer » on a GET), htmx and `fetch` keeping the plain text; `/catalogue/erreur` serves it to `verify-ui`. Picked on mockups (2026-12-05): errors B « sobre », over an empty ticket with « 404 » (jargon for the members). See Edge cases.
37. **Calendar feed** ([ADR 0015](decisions/0015-calendar-feed.md)): each member can subscribe their calendar to `/agenda/<token>/concerts.ics`, the concerts they go to and, « Peut-être », those that interest them, all dates, from « Mon agenda » on « Quoi de neuf »; a concert's « Agenda » row adds Google Agenda's form and a link to the feed. Migration 0026 adds `members.feed_token`; `rotate-secret` clears the group's feeds, `merge-members` keeps the merged one's. User choices (2026-12-06): a feed per member, « Peut-être » concerts included.
   - Out of scope: writing into Google Calendar through its API, one feed per group, alarms, a time window, a per-member choice to leave out « Ça m'intéresse » (ADR 0015's Dropped).
38. **Other kinds of outings** (asked 2026-12-06: bals folk, plays, screenings, a hike): a new kind needs no release and no admin step. A member's genre that matches no family makes its own « Genre » filter (see the Main screen), in a kind tone; the genre forms suggest the group's kinds, so « Randonnée » is spelled once. « folk » leaves « Pop & chanson » (a bal folk is not pop), « scène » joins « Théâtre & spectacles », so every family's key matches itself. Every « concert » members read becomes « sortie », with agreement (« Sortie ajoutée », « Passées », « annoncée par »); « Artiste » and « Salle » become « Quoi » (placeholder « Artiste, pièce, film, rando… ») and « Où »; the app is named « Sorties » (titles, manifest, feed, `og:site_name`). Unchanged: identifiers, routes, tables, the CLI and logs, genre values (« Ciné concert »), « Annoncé par » (venues), the og image's alt. Tests check every HTML page they read for « concert » (`checkWording`). An installed app takes the new name when the phone refreshes its manifest; an iPhone keeps it until re-added. Picked on mockups (2026-12-06): « Quoi » / « Où », a colour per kind derived from its label, the rename. The demo gains a hike and a bal folk; `verify-ui` picks « Randonnée » on « Notre liste ».
   - Out of scope: a `kind` column or a per-group table of kinds (a migration and a screen for a need not seen; free-text genres already carry the kind), new compiled families (each a release), chips from imports' odd tokens.
39. **Ratings and notifications** (2026-12-07: 8 ratings from 3 of 16 members for 26 past « J'y vais », 2 of 16 members with notifications): « Nouveautés à l'affiche » names up to 3 artists, a line per venue; two opt-in kinds, « Réponses aux sorties où je vais ou que j'ai ajoutées » (`joins`) and « Le lendemain de mes sorties, pour donner mon avis » (`after`: « Alors, Pomme hier ? », once, after 10:00); the ask « Alors, Pomme hier ? » atop « Notre liste » and « Mes sorties »; the offer « Te rappeler la veille ? Activer » after « J'y vais ». Migration 0029 adds `members.after_on`, apart from `reminded_on`: sharing it would stop a reminder for a « J'y vais » given after 10:00 on a day an « Après » went. See the Main screen and « Notifications sur cet appareil ». Decided by the owner: `after` a kind of its own, not folded into reminders; one ask at a time, 3 days back, no dismiss; « Alors, X hier ? », which suits every kind of outing; « Je n'y étais pas » on the ask declined (revisit if many asks go unanswered). `scripts/later-figures` measures the rate since the deploy.
   - Out of scope: on-sale reminders, sold-out or moved alerts, the iPhone start URL, artist memory, the WhatsApp message ([later.md](later.md)); a dismiss on the ask (a column per member and concert), several asks or a 7-day window (a busy weekend pushed the list off a phone's first screen), the ask on « Quoi de neuf » too, swapping the past card when rating from the ask, an offer after « Ça m'intéresse » or on « Quoi de neuf », a « Non merci » (the 3-visit cap ends it), a no-JS offer (push needs JS).
40. **Venue data** (production review, 2026-12-07: 140 of 157 upcoming imports without address, glued Belle descriptions, anomalies found by hand only):
   - Each hall of the compiled venue list has its street address (`Venue.Address`, checked on its own site; none for a promoter): an event at the venue's own hall (none named, or one `validate.KnownVenue` reads as the venue) takes it, other halls keep the listing's; La Belle Électrique's listing names a hall off its house (La Face B, La Correspondance), which takes the event page's address. No backfill: the next sync rewrites the rows the import owns, member-edited ones keep theirs.
   - MC2: its house halls are a list of slugs from its venue API (`mc2Halls`); another hall is named with its « address, zip city »; a tour's `[]`, a missing or odd venue keeps « MC2 » without address, never failing the page.
   - Descriptions: where the page's meta description or `og:description` (the same text, cut at about 300 characters) has a space the JSON-LD glued before a capital, a line break (`breaksFrom`, for the form's prefill and the sync); past the cut, `unglue` as before. Migration 0028 has the glued Belle pages read again.
   - Data check after each sync (`internal/agenda/check.go`): one `data check` line over every group's upcoming live rows, a count and up to 10 concert ids per kind (`same_ticket`, `venue_spellings`, `tracking`, `glued`, `glued_by_hand`), at WARN only for a finding to fix ([operations](operations.md#venue-agendas)).
   - Out of scope: genres for MC2 and L'ilyade (no source: [later.md](later.md)), matching a promoter's hall to a compiled one, glue past the meta description's cut, past rows in the check, a `check-data` subcommand.

41. **Short English URLs** ([ADR 0016](decisions/0016-url-conventions.md)): the views are paths, in English whatever the interface language: « Mes sorties » `…/mine`, « À l'affiche » `…/listings` with `?venue=` and `?new=1`; notifications open `/n/<id>/listings?new=1` and `/n/<id>/news`; the demo's catalogue is `/catalog`. Every former URL keeps working: `?mine=1` and `?affiche=1` answer a 301 under `private, no-cache` (revalidated: a rollback leaves no old URL stuck on a new path), the former notification URLs go straight to the new ones, the answer forms' `back=affiche` and `salle` stay accepted for good. Unchanged: the secret, `/c/<token>`, concert URLs, other parameters, Go names and `verify-ui` screen names. Picked with the user (2026-12-07): views as paths, `listings` for « À l'affiche ».
42. **Groups on the site's root**: `/` lists « Tes groupes », the groups this browser opened (the cookies « Autres groupes » reads, same 10-cookie cap), as block buttons; with one it opens that group, with none it stays the « Page introuvable » of any unknown path, so a stranger learns nothing more. Asked by the owner (2026-12-12).

43. **Accounts** ([ADR 0017](decisions/0017-accounts-bound-to-the-browser.md)): an account per person, a device per browser (`account` cookie), a claimed name locked; the picker becomes the invitation (free names, a new name, a device code); « Ce n'est pas moi » becomes « Cet appareil » (« Ajouter un appareil », « Se déconnecter de cet appareil »); push rows tied to the device; old group cookies migrated lazily, claiming only free members; a banner once on the new account; CLI `device-code`, `sign-out`, `release`, `list-members` « compte » / « libre »; a replayed join signs in again. Migrations 0030, 0031.
   - Out of scope (slice 44): group pages under `/groups/{id}` behind the account, the group cookie dropped, rotation cutting no member off from the home-screen app; the calendar feed per account ([later.md](later.md#several-groups-per-person)).

Also in v1: `make install`, `make deploy`, `make rollback` ([operations.md](operations.md)).

Ideas not scheduled: [later.md](later.md).
