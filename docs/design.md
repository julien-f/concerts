# Design

Living document: each slice updates it. Each section stays under 40 lines; what doesn't guide the code doesn't go here.

## Need

A WhatsApp group of friends (5–30 people) shares concerts and sees who goes to what.

## Solution

- A web app opened through one secret link per group: `/g/<secret>`.
- No sign-up: joining from the link (a free name or a new one) creates an account bound to the browser, which then locks that name; another device signs in with a code ([ADR 0017](decisions/0017-accounts-bound-to-the-browser.md), slice 43).
- A daily job imports the agendas of the venues a group follows, shown « À l'affiche » while upcoming, beside the group's own concerts; once someone answers, also in the group's list, « Notre liste » (slices 12, 14, 21).
- The link is an invitation: anyone holding it can join under a new name or a free one, never a claimed one; if it leaks, the secret is rotated.
- Members see a footer: « Comment ça marche » (slice 57), « Une idée, un bug ? » (slice 60) and « Code source » (the repository). The public concert page has no footer.
- One can belong to several groups: an account holds one member per group, listed under the group name (slices 13, 43).
- Go, single binary under systemd on a shared personal server, run by a dedicated user from its home, behind Caddy over a Unix socket ([ADR 0008](decisions/0008-deployment-under-a-home-user.md)).
- Public repository on GitHub. The pre-commit hook is the safeguard (what it runs: [CLAUDE.md](../CLAUDE.md#commands)); a GitHub workflow reruns `make check` on pushes to `main` and on pull requests, a backstop for contributors who skip the hook, never the only place a check runs. `make deploy` runs govulncheck first, so a vulnerability published since, or newly reached by a code change, still blocks a deploy. CI uses the latest Go 1.26 patch, so `go.mod`'s `go` line is a minimum, not bumped for each Go security release; Dependabot opens one grouped pull request a week for Go modules.
- UI in French (`lang="fr"`); code, docs and commits in English.

## Out of scope

- WhatsApp bot ([ADR 0003](decisions/0003-no-whatsapp-bot.md)); passwords, email sign-in and passkeys ([ADR 0017](decisions/0017-accounts-bound-to-the-browser.md)).
- Avatars, comments, analytics. Concert visuals are planned ([plan](plans/concert-media.md)).

## Secret link threat model

- **Secret**: 16 bytes from `crypto/rand` (128 bits), base64url without padding; guessing is infeasible.
- **Storage**: only the SHA-256 of the secret, under a unique index; lookup by hash. A database leak does not reveal working links.
- **Leaks through the browser**: `Referrer-Policy: no-referrer`; `X-Robots-Tag: noindex`; group pages send `Cache-Control: private, no-cache`.
- **Leaks through the server**: request logs record the matched route pattern (`GET /g/{secret}/concerts/{id}`, `GET /c/{token}`), never the raw path, so no spelling (`//g/…`, `/./g/…`) can leak the secret; no IP addresses. The reverse proxy writes no access log for the site. Its error log does record the path when the app cannot answer: not on a deploy (requests wait in the socket), but during a rollback, a restore, a crash loop or an install; it goes to the journal, readable by root and, depending on the distro, the `adm`, `wheel` or `systemd-journal` groups.
- **Leaks through features**: the `.ics`, the calendar feed and Google Agenda's « add event » form get the event's artist, date, venue, address, public concert page (`/c/<token>`) and ticket link only (the feed has a token of its own, below); preview images are static files, outside `/g/`; the prefill fetcher sends no cookie or `Referer`; the « Voir sur la carte » link sends only venue and address to OpenStreetMap; the link pill (« Écouter », « Bande-annonce », « Voir un extrait ») sends only each title (or artist) of the line-up to YouTube, followed by « bande-annonce » or « extrait » for a film or a show, unless it opens an artist's own link (a member's, on a listening site or Vimeo or Dailymotion, or a venue page's, on a listening site only), which the page never loads: a tap opens it; absolute URLs come from `CONCERTS_BASE_URL` (`http(s)://host` only, checked by every command that prints a link), never from `Host`.
- **Account cookie** `account` (slice 43, [ADR 0017](decisions/0017-accounts-bound-to-the-browser.md)): `HttpOnly`, `SameSite=Lax`, `Path=/`, `Secure` when the base URL is https (`serve` logs a warning for a plain-http one outside localhost), `Max-Age` 400 days, refreshed by a GET at most daily per device. It holds the device's random token (128 bits; only its SHA-256 is stored); the device's account gives the member in each group. It opens every group of its holder: a stolen device acts until the operator's `sign-out`.
- **Device codes**: 6 digits, single use, 10 minutes (the operator's: 1 hour), one live per account, stored as SHA-256; shown with `Cache-Control: no-store`, typed only on a group's invitation (POST body, never a URL) and accepted only for an account with a member there. 20 failures within 10 minutes close code entry for that group for 10 minutes (in memory; no IP is kept): a guesser gets at most 2·10⁻⁵ per 10-minute code; a member can only delay their own group.
- **Old cookies** (before slice 43): a group cookie `<secret>.<member id>` is forgeable by anyone holding the link, so the migration claims only members still free, never joins a claimed one, then rewrites it to `<secret>.`; the former `member` cookie is expired on sight. Removed 400 days after deploy.
- **Public concert link** ([ADR 0009](decisions/0009-public-concert-link.md)): a concert page's address is `/c/<token>`, so what members copy or share (address bar, share sheet, « Partager ») never holds the secret.
  - Token: 12 random bytes in hex (96 bits), per concert, stored in clear (it must be rendered into links); a database leak exposes only public cards. It never rotates: deleting the concert is the only revocation.
  - Without a valid group cookie, the page is the public card: concert facts and a count of members going, no group name, member names or link into the group. Unknown and deleted tokens give the same 404 page (« Sortie introuvable », no group header, then on its own line « Pour revoir notre liste, ouvre le lien du groupe dans WhatsApp. »), cookie or not, but a deleted concert opened with its group's cookie (a member's old notification or link), which gets the group's 404 with « Revenir à notre liste »: it tells a member nothing the group page doesn't; the response varies on `Cookie`.
  - Group cookie `g<group id>`: `<secret>.` (a member id followed the dot before slice 43; slice 44 drops the cookie), `Path=/` (slice 13; `/c` before), other attributes as the account cookie; refreshed by every GET under `/g/<secret>`. It is a bearer credential like the link, sent with every request to the host (static files, `/healthz` included); neither the app nor the proxy logs cookies. On `/c` it is parsed strictly, resolved like the link and must name the concert's group, else the card; the account cookie then gives the member. The member page they unlock holds the secret in its links and forms, never in its address.
- **Calendar feed** (slice 37, [ADR 0015](decisions/0015-calendar-feed.md)): `/agenda/<token>/concerts.ics`, one per member, a token of its own (96 bits, stored in clear so the address can be shown again) that opens nothing but the feed; the provider then holds it, the group name and the member's answers. A lost database copy holds working feed URLs: rotating the group secret clears the group's feeds, since the group link lets its holder read or create any member's feed.
- **Other groups** (slice 13, 43): the main page of group A lists the account's other groups, each linked through its group cookie's secret (named without link when the browser lacks it); the site's root lists them all (slice 42).
  - Only displayed, never an identity or an authorization in A. At most 10 cookies looked at per request (client-controlled), each a lookup by secret hash that must name the cookie's group.
  - Nothing leaves the browser that holds both: the CSP (`default-src 'self'`, `frame-ancestors 'none'`), `Referrer-Policy: no-referrer` and `SameSite=Lax` ensure it; relaxing any of them must weigh this list. A hostile group page gets the visitor's other groups rendered in the visitor's browser only. A screenshot shows the names; a long-press « copy link » copies another group's secret.
  - Shared phone: « Se déconnecter de cet appareil » forgets the account, its groups and this device's notifications; the next person joins with their own name or a code. A tablet shared by two members needs a code at each switch: one account per browser, accepted.
  - « Même jour » (slice 59) shows, in A's pages, my answers in B: outing, time and group name, from the account alone, so also without B's group cookie. Only I see it; a screenshot carries it. Its link is `/c/<token>`, no secret: without B's cookie it opens the public card.
  - No `__Host-` prefix (it would stop a sibling subdomain from planting cookies): it needs `Secure`, so development would use other names; the operator picks a host without untrusted siblings.
- **CSRF**: every state change is a POST behind `http.CrossOriginProtection` (lets GET through; trusts `Sec-Fetch-Site`, else compares `Origin` with `Host`, so the proxy must keep `Host`). The prefill GET triggers an outbound fetch but needs the secret and is rate-limited.
- **Abuse with a leaked link**: per-group caps (see Data model) bound what it can store. At the row cap a create purges old concerts, so a leaked link can flush the undo history and the past, as deleting everything then creating and deleting already could; likewise 20 edits flush a concert's edit history. Backups are the remedy. Server read, write and idle timeouts; request bodies capped at 64 kB.
- **Messages to the operator** (slice 60, [ADR 0022](decisions/0022-reports-in-the-app.md)):
  - A leaked link lets its holder, once joined, store 10 unanswered messages of 2,000 characters per account and 50 per group, each told to the operator's phone by its first words; `delete-member` removes them with the name.
  - Kept about a browser while the message is open: its `User-Agent`, window size and last 500 (time and route pattern). Never the secret: a group link pasted in a message or an answer loses it before storing.
  - A database leak, lost copies included, exposes every message and answer with its author's name.
- **SSRF** (prefill): the resolved IP of every connection, redirects included, must be public unicast (IPv6 within `2000::/3`, special-purpose ranges excluded) on port 80 or 443; no proxy, no keep-alive, 3 redirects, 8 s per page and 10 s per read (a slow first page leaves less to the hop), 1 MB of `text/html` or XHTML; one hop at most, only to a link a site rule built on a pinned host (`hopHosts`: the billetteries of La Belle Électrique and La Source; never one AgendaTrad names, as anyone publishes there), so one limiter slot covers two pages, plus one request to that billetterie's API, its page's token sent to no other host ([ADR 0020](decisions/0020-billetterie-sold-out-api.md)); a Shotgun or HelloAsso link is never requested (`prefill.Unreadable`): pasted, it takes no limiter slot, and a site rule's is kept unread; so is a Reelax link (`prefill.Resale`, the resale a sold-out Belle Électrique page links), saved or pasted, as nothing about the concert is there; visible text is kept only for a host with a site rule (exact match on the final host, after redirects), at most 5,000 nodes; fetch errors are logged with the host only (a pasted group link must not reach the logs); one fetch in flight and 10 a minute per group, 2 in flight overall. « Relire la billetterie » reads the ticket link's page (an import's included, but never a Shotgun or Reelax link) the same way, from the web process under this limiter, not the sync's crawl delay.
- **Venue agenda import** (slice 12): once a day, 1 to 8 listing pages per followed venue plus at most 40 event and ticketing pages a run (the billetterie an event page names counts as one more; time, price, ticket link, address, description, on-sale date), only to hosts compiled into the binary (the venue's site and, for La Belle Électrique and La Source, its `billetterie.` host), carrying no group data. Same dial checks as prefill; https only, redirects (3), pagination links and the hop to a billetterie only to the venue's site hosts; 30 s, 2 MB refused rather than cut, the venue's media type; no cookie or `Referer`; at least 3 s between requests to one host (more where robots.txt asks), counted from that host's last answer, a 429 or 503 stops the venue for the run.
  - A hostile or compromised venue site can plant plausible concerts « À l'affiche »: validated as the form, at most 200 per venue and run and 400 upcoming per group; a ticket link only to the venue's site or a ticketing site listed for it, else the event page. Members see « annoncée par <Source> » and must answer before it reaches the list.
  - A group's followed venues say a little about it: only the operator sets them, from the CLI; members see them in « À l'affiche », nothing outside the group does.
- **Web Push** (slice 22, [ADR 0013](decisions/0013-web-push.md)): the server calls browser-given endpoints, only on known push service hosts, https, no port or credentials, through prefill's dial checks, no redirects; logs name their host only (an endpoint is a capability). Payloads are encrypted for the browser and carry names, artists and a path, never the secret (the server has only its hash: a group-level click goes to `/n/<group id>`, which the group cookie resolves). The VAPID key is in the database and its snapshots. One browser's endpoint is stored once per group it subscribed in, so a database leak links its members across groups (no group sees it).
- **Accepted risks**: anyone with the link can join under a new name, or take a name never claimed (its owner then asks the operator: `release`); a claimed name needs its owner's device or the operator's code. A member's only device lost or signed out needs the operator, who checks who is asking outside the app. Link previews in other messengers hand the link to the messaging provider (Telegram, Discord, Slack fetch it from their servers): for the group link, the picker and its names, fixed by rotating the secret; for a concert link, only the public card. Anyone given a concert link sees the card for as long as the concert exists.

## User journeys

1. **Join**: tap the link in WhatsApp → invitation → tap one's free name, or type a new name → main screen, with a welcome banner, once. Later visits skip the invitation (account cookie). Already a member on another device: « Ajouter un appareil » there, then type the code on the invitation. Opening a concert link after the group link but without identity, the concert page shows « Choisis ton nom pour répondre », and the invitation returns to that concert (`next`); the add and edit forms send there too, with `next`.
2. **Add**: tap the header's « + » (« Ajouter une sortie »; a labelled button on an empty « Notre liste » or « Mes sorties ») → paste a ticket URL, tap « Pré-remplir » → check or type the fields → « Enregistrer » → main screen at the new card (outlined, tagged « Ajoutée »: not colour alone), with a banner « Sortie ajoutée » and « Partager » (the share sheet, else WhatsApp, with artist, date and the concert link; [ADR 0010](decisions/0010-share-sheet.md)).
3. **Respond**: on a card, tap « Ça m'intéresse » or « J'y vais »; tapping the active one clears it. The status block updates in place (htmx) or after a full reload (no JS).
4. **Plan**: filter « Mes sorties »; open a concert → « Écouter » opens the artist's own link (Spotify, YouTube, SoundCloud, Bandcamp, Deezer, Apple Music, Vimeo, Dailymotion) or else searches the artist on YouTube; a film says « Bande-annonce » and searches « <titre> bande-annonce », a show (« Théâtre & spectacles ») « Voir un extrait » and « <titre> extrait »: the genre's families decide at display, a music family or a genre naming music winning (« Jazz, Théâtre », imports' « Musique, Théâtre » and « Ciné Concert » are « Écouter »), then cinema, then a show; no genre, « Autres » or a member's kind alone keep « Écouter » (slice 51). One pill per artist (or title) of a line-up written with a spaced « + » or « / », the separator prefill joins the performers with (« Roméo + Juliette » gives two, accepted); an event's name before « : » is skipped when two artists or more follow, as in « Les P'tites Nuits - Vendredi : Saraï / Naragonia ». « Ajouter à Google Agenda » opens Google's « add event » form, « Agenda de l'iPhone, Outlook… » downloads its `.ics`; « Billetterie » opens the ticket link. Or once and for all: « Réglages » → « Mon agenda » → « Mettre mes sorties dans mon agenda », then subscribe (Google Agenda, iPhone and Mac, or the address pasted into any calendar): every concert I go to or that interests me (« Peut-être ») stays in my calendar, kept up to date.
5. **Fix**: open a concert → « Modifier » (« Une info fausse ? Tout le monde peut la corriger. »; banner with « Annuler ») or « Supprimer la sortie » (banner « Sortie supprimée pour tout le groupe : <Quoi>. » with « Annuler la suppression »). A bad edit noticed later: « Voir l'historique » → « Revenir avant cette modification ».
6. **Another device, a shared phone**: the header's gear → « Réglages », which opens with « tu es <Nom> »: « Ajouter un appareil » (a code for the other device), « Se déconnecter de cet appareil » (→ invitation). A lost only device: the operator ([operations.md](operations.md#lost-phone)).
7. **Invite a friend to one concert**: copy the concert page's address (or share it; under « Partager », « Le lien montre la sortie, pas les noms du groupe. ») → the friend sees the public card, under « Un ami t'a envoyé cette sortie. »: the concert, « Billetterie », its « Agenda » links and how many members go, nothing of the group. A member whose browser never opened the group link sees the same card, with a hint to open it once.
8. **Spot**: filter « À l'affiche » (every upcoming concert, the group's and those announced by the venues it follows) → « Ça m'intéresse » or « J'y vais » on an announced one → it joins « Notre liste » for everyone. Or, a name in mind: the header's magnifier → type it → the outing's card, in whichever view it is.
9. **Operator**: [operations.md](operations.md).

## Screens

Mobile first (390 px), one column, max 40 rem wide. From 48 rem (computers, and tablets: a portrait iPad is exactly 48 rem) the column is 56 rem and the main screen, concert page and form use the width (below). Landmarks `<header>`, `<main>`, `<nav aria-label="Filtre">`. Header on every group page: group name, then on member pages the magnifier, « + » and the gear to « Réglages » (tab bar, below). `<title>` starts with the banner or « Erreur » when there is one, so no-JS screen-reader users hear it after a redirect. The account banner (`?account=new`, set by the join that created the account, or a migrating page load itself; any member page, from the layout): « Bienvenue, Léa ! Touche « J'y vais » ou « Ça m'intéresse » sur une sortie : le groupe voit ta réponse. », or « Ajoute la première sortie : le groupe pourra y répondre. » (« prochaine » after past ones) when « Notre liste » has none to come (on « À l'affiche », when it has none either); then the hint « Ton nom est réservé à cet appareil. Ailleurs : Réglages, « Ajouter un appareil ». »; with « Comment ça marche » and « Installer l'appli » (its `#install`); not after a code sign-in, nor on the next visit.

### Invitation (`/g/<secret>`, `/mine` or `/listings` without identity)

```
┌──────────────────────────────┐
│ Rejoindre Les copains        │  h1
│ Vois qui va à quelle sortie, │  what the app is for; not on
│ réponds, propose les tiennes.│  « Tu es bien Léa ? »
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

- Each name follows its member's disc (initials and tone, as on the status lines; 24 px), `aria-hidden`, so a button's name is the first name alone (slice 35). A typed free name offers « C'est moi », which claims it. A tapped name claims nothing yet: « Tu es bien Léa ? » (her disc), « Ce nom sera réservé à cet appareil… », « Oui, je suis Léa » (claims it) and « Non, revenir à la liste »; a claimed name is locked, so a wrong tap would need the operator's `release` (slice 45).
- Code field `inputmode="numeric" autocomplete="one-time-code"`, spaces accepted, its hint « Sur ton téléphone, touche Réglages (la roue en haut), puis « Ajouter un appareil ». », its error (« Ce code ne marche pas : … », « Trop d'essais, réessaie dans 10 minutes. ») tied with `aria-describedby`.

### Réglages (`/g/<secret>/settings`)

The header's gear leads here (slice 56), current there; the former `…/device` answers 301 to it, query kept. In order:

- « Sur ce téléphone ou cet ordinateur, tu es <Nom>. »
- « Notifications sur cet appareil » (below), revealed by `push.js`.
- « Mon agenda » (slice 37, [ADR 0015](decisions/0015-calendar-feed.md)), a block; its heading is `#agenda` (`tabindex=-1`, so the browser focuses it when the address names it). Off: « Les sorties où tu vas, et celles qui t'intéressent marquées « Peut-être », dans ton agenda, mis à jour tout seuls. » and « Mettre mes sorties dans mon agenda ». On: « Ajouter à Google Agenda » (https base URL only) with how to turn its sync on in the phone's app; « iPhone, Mac » (`webcal://`); the address in a read-only field, « Copier l'adresse » revealed by `share.js` (« Adresse copiée. » in a status region), « Autres agendas (Outlook.com : Ajouter un calendrier › S'abonner à partir du web) : colle cette adresse. Garde-la pour toi : elle montre tes sorties. »; « Nouvelle adresse » after « L'ancienne adresse ne marchera plus : supprime l'ancien agenda et abonne-toi de nouveau. », then « Nouvelle adresse créée. » (not after the first address, which replaces none). The demo seeds no feed, so `verify-ui` sees both states.
- « Appareils »: « Ajouter un appareil » (POST) shows the code « 482 913 », « Valable jusqu'à 14 h 32 » and the steps, saying it serves this phone's home-screen app too, with « ← Réglages »; reloading makes another (`no-store`).
- « Membres du groupe »: every member, claimed or not, alphabetical, disc then name (the invitation's discs), mine « (toi) ».
- « Aide »: « Comment ça marche » (slice 57), « Une idée, un bug ? » (slice 60).
- For the operator's account only, « Alertes du service » with a link « État du service » to `/status` (slice 48); nothing on the group page.
- « Se déconnecter de cet appareil » → a confirmation (no JS needed); on the account's last device: « C'est ton seul appareil : pour revenir, il faudra demander à l'organisateur du groupe. » `push.js` drops the browser's subscription first.

### Comment ça marche (`/g/<secret>/help`)

Slices 57 and 62; links the group's manifest, as its install steps add the app from here. Linked from « Réglages » (« Aide »), the footer, the account banner (the page, and its `#install`) and the empty « Mes sorties », and to `#screens` from the hint atop « À l'affiche » and the empty « Notre liste ». A table of contents (`nav` « Sommaire », a link per section), the screens, then one panel per feature, each saying in two sentences at most what it does (the install steps alone are longer), then the member's own state in bold, then links to where it is done: never a copy of its controls (a second copy to keep in step). Each heading links to its own section (`#install`, `#notifications`…), styled as a heading, so a long press copies the section's link to send. In order:

- « Les écrans » (`#screens`): one line per tab, linked; « À l'affiche », only when the group has it, is our list plus every announcement of the followed venues, an answer adding one to our list.
- « Installer l'appli » first of the features, since on iPhone notifications need the installed app: iPhone (Safari, Partager, « Sur l'écran d'accueil ») and Android (the browser's menu, « Installer » or « Ajouter à l'écran d'accueil »), no menu glyphs; then a code from « Ajouter un appareil » if the app asks the name. Its only state, « Tu lis ceci dans le navigateur », shows under `@media (display-mode: browser)` alone: a browser tab can't tell whether the app is installed elsewhere.
- « Répondre »: my answers to upcoming outings counted; answers are seen by the group.
- « Chercher une sortie »: the magnifier (slice 58).
- « Être prévenu »: « Activées sur N appareils » or « Pas encore activées », from my push subscriptions in this group counted by device (one from before accounts alone; the server can't tell which device is reading).
- « Mon agenda » (an address or not; mine only), « Places en trop », « Donner son avis » (my unrated past « J'y vais »), « Ajouter une sortie » (pasting the ticketing link, « Pré-remplir »), « Partager », « Autres appareils » (my account's devices, stated, not ticked: one is normal), « Une idée, un bug ? » (slice 60).
- Kept true by `TestHelpLinks`: every link of the content leads within the group to an existing target (fragment included), and every quoted label is an element's whole text in another template or a whole Go string, but the phones' menus.

### Une idée, un bug ? (`/g/<secret>/feedback`)

Slice 60, [ADR 0022](decisions/0022-reports-in-the-app.md). Linked from the footer, « Réglages », « Comment ça marche » and the 500 page. No tab bar, as the other forms.

- « Un problème » (checked first) or « Une idée », then « Ton message », required, whose hint follows the choice without JS (`:has`).
- « Ce qui est joint », folded, lists the context as stored: the page one came from (`from`, a compiled list of names), its outing (`concert`, dropped unless in this group), the last 500 this browser met within the hour (`lastErrs`, in memory), the `User-Agent`, the app or the browser with the window's size (`feedback.js`, this page only), the running version. The form posts it back and it is checked again, but the `User-Agent` and the version, read from the request and the server.
- At a cap: 422, text and context kept, with `CONTACT_URL` when set; else that link closes the form as « Autre moyen ».
- « Tes messages »: mine from this group, newest first, with state (« Reçu », « Fait », « Pas retenu ») and answer, « Supprimer » while unanswered. A GET marks the answers it shows as seen.
- An unseen answer puts a banner atop the views, « Quoi de neuf » and the concert page, in the group it was sent from: « Réponse à ton message : Fait. », or « 2 réponses à tes messages. », and « Voir ». `replies.js`, loaded with it, reloads a page the browser kept when one comes back after opening this page (a `sessionStorage` mark `feedback.js` sets), not back from another: a reload makes `back.js` forget the view one came from.
- The 500 page of a `/g/{secret}` route: « Signaler ce problème » and `CONTACT_URL`, from the request alone, as the database may be down; when the form itself failed, `CONTACT_URL` only; for a browser without an account, neither: the form would send it to the invitation, and `CONTACT_URL` is shown to members only.

### Chercher une sortie (`/g/<secret>/search`)

Slice 58, from the header's magnifier (current there; no tab is). The tab bar stays: the field is at the top, away from it.

- One field, « Nom ou lieu », focused while empty only (coming back to results must not open a phone's keyboard). Where it looks: every upcoming outing, announced ones included, then the list's past ones; a past announcement nobody answered stays in no view.
- Match (`matches`, `search.go`): accents, case and punctuation ignored (`validate.Unaccent`), each word of the search starting at a word of the name or venue, or all of them joined: « chatt » finds « Feu! Chatterton », « acdc » and « ac dc » « AC/DC », « pomme mc2 » Pomme at the MC2; no typo tolerance, no description. Filtered in Go from what the lists load; no minimum length (« M » is an artist), the text cut at 100 characters.
- Results: the lists' cards under their months, then « Passées (N) », newest first, not folded, the 30 newest then « Précise ta recherche pour voir les plus anciennes. ». Answers say what those of « À l'affiche » say; without JS they return to the results (`back=search`, `q`).
- Above them, a `role=status` line kept across searches: « N sorties trouvées pour « <texte> ». » or « Aucune sortie trouvée pour « <texte> ». », then « + Ajouter une sortie », « Quoi » filled with the text. It names the text, so results left by a slow or failed request don't pass for the new text's.
- While typing (htmx, 300 ms after the last key, a new search aborting the last; one that crossed an answer is asked again, `search.js`), the page's results and status are swapped and its URL replaced, so going back from an outing brings the results back; Enter, or no JS, loads the page.

### État du service (`/status`, the operator's)

- Where the operator's alerts lead (slice 48, [ADR 0018](decisions/0018-source-alerts-by-push.md)); its forms are the test alert (slice 50) and the answers to messages (slice 60). The header says « Sorties », as the site's root.
- « En échec »: each failing source as a panel, in the alerts' words (« Le programme de La Source a changé de forme : à corriger »; the venue's name, never its key), then the runs failed and a next step (« 1 échec, alerte si encore demain », « réessayé à chaque synchro », « à corriger dans internal/agenda », « disque plein ? scripts/admin logs »), then what the operator was last told of it (« Alerte en attente d'envoi » when due and untold, « Pas encore d'alerte » under its threshold, else the alert sent). Before the sources, when alerts do not leave (slice 50): « Les alertes ne partent pas » when the last attempt was taken by no browser and something still waits (an alert or the test), and « L'essai n'est pas parti » when a test asked over 20 min ago, with a device subscribed, saw no send tried since (`notify` stopped?). The sync and the backup show stale from their last good run as soon as it is over 36 h old, before `notify` marks them.
- Then the ok ones on one line (« 7 salles, synchro, sauvegarde : OK »), and below, when the sync or the backup is ok, its last good run (slice 54): « Dernier passage : synchro le 17/12 à 6 h 02, sauvegarde le 17/12 à 4 h 05. »; « Aucune sauvegarde de nuit enregistrée » with no backup row.
- « Messages » (slice 60, `#messages`, where their notification leads, as `/status?message=<newest id>#messages`, and an alert to `/status?alert=<time>`: the service worker would show a page already open at the same URL without reloading it): those in state « Reçu », newest first, with author, group, context and the author's previous message, each with its answer form: « Reçu » (a text required: a question, « c'est prévu »), « Fait » or « Pas retenu » (text optional, 500 characters). « Reçu » once answered stays, marked « Répondu », « Ta réponse » above an empty field, so closing it does not send the question again. The 20 last closed are folded, their answer in the field to correct it.
- « Alertes »: « N appareils abonnés aux alertes », or « Aucun appareil ne reçoit les alertes » (they wait); night and day. Then `notify`'s last attempt: « Dernier envoi le 16/12 à 14 h 15 (essai) : transmis à 2 appareils, refusé par 1 », « refusé par 2 appareils » when none took it (« transmis »: the push service took it, not that the phone showed it; « (essai) » when the test was in it). Then « M'envoyer une alerte d'essai » (POST `/status/test`), or once asked « Essai demandé le 16/12 à 14 h 02 : il part au prochain passage des notifications (15 min au plus) » (« en attente d'un appareil abonné » with none): `notify` sends « Essai : les alertes arrivent sur cet appareil » first in the alert message, so the test proves the timer and the alert path.
- « Notifications des membres » (slice 54): `notify`'s last run that tried a member's browser (`push_runs`, the operator's alerts apart), « Dernier envoi le 17/12 à 10 h 00 : transmis à 9 appareils, refusé par 2, 1 abonnement expiré retiré. » (each part only when non-zero); when it had none taken, « Dernier envoi réussi le … » (« Aucun envoi réussi enregistré » before any); « Aucun envoi enregistré. » before any run. Never a failing panel: one broken phone, retried each run, would raise it for hours.
- « Serveur »: the server's own errors since it started (slice 54), « Aucune erreur depuis le démarrage du 16/12 à 21 h 04. » or « 3 erreurs depuis le démarrage du 16/12 à 21 h 04, la dernière le 17/12 à 9 h 12 (GET /g/{secret}) : scripts/admin logs », counted in memory by `fail` (our 500s; a client gone, other 5xx such as a push service's refusal, and panics are not counted), reset by a restart, the route pattern only; the free space of the database's filesystem; « Version : cacda66 (commit du 17/12 à 10 h 52) » from the binary's build info (the commit's time, « , modifié » for a build with uncommitted changes; none without VCS info). « Tes groupes »: the operator's groups, as on the site's root.
- Any other browser gets the same response as an unknown path (« Page introuvable », same headers), and nothing is written: the account cookie is read, never refreshed, and no old cookie migrated. Its POST to `/status/test` or `/status/feedback/{id}` gets what any unknown path's POST gets (405, `Allow: GET, HEAD`).

### Main (`/g/<secret>`, « Mes sorties » `/g/<secret>/mine`)

```
┌──────────────────────────────┐
│ Les copains       ⌕  (+)  ⚙  │  ⌕ Chercher une sortie; « + »
│ du concert                   │  Ajouter, filled; ⚙ Réglages
│ Autres groupes : Collègues   │  other groups opened here, if any
│ ✓ Sortie ajoutée [Partager]  │  banner after add / delete
│ or [Annuler la suppression]  │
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
│ Une idée, un bug ? Code sour…│  footer
├──────────────────────────────┤
│  ☰       ▦       ✓       ▲•  │  tab bar, fixed below 48 rem; • the
│ Notre   À l'af… Mes      Quoi│  dot: unseen news; the current tab
│ liste          sorties  de n…│  in the accent, ruled on top
└──────────────────────────────┘
```

- « Aller aux sorties », first keyboard stop of every list (shown only once focused), skips the header and filters (about a dozen stops) to the cards (`#concerts`).
- The ask (slice 39), first in `#concerts` on « Notre liste » and « Mes sorties » (not « À l'affiche »), the most opened screen (the app's start URL, where `/n/<group>` lands): a `.panel.ask` under a hidden `h2` « Ton avis », asking « Alors, Pomme hier ? » (« samedi » at 2 or 3 days) for my newest « J'y vais » dated 1 to 3 days back and not rated, cancelled and postponed without a new date left out; one at a time, older ones keep their past card's buttons; no dismiss, no per-member state; the genre filter doesn't hide it (it is about me, not the view). Only the rating buttons, worded as on the concert page (one row, 2 × 2 or one column), the question labelling the group; ids `a<id>-…` apart from the past card's `c<id>-…`. Rated (htmx, `ask=1`): the ask stays, pressed, with « Noté : ton avis est visible du groupe. » (it shows no names), « Avis retiré. » when the tap cleared it, both in `#answer-status`; gone on the next load. Without JS, the 303 goes to the past card (`?past=all#c<id>`). « Je n'y étais pas » was declined (2026-12-07).
- A tip (slice 61) atop « Notre liste » and « Mes sorties », outside `#concerts`, in the `.banner` style: one feature at a time, one sentence, a button to it and « Fermer » (`internal/web/tips.go`). Only with nothing else there: a banner or the ask wins, and the offer after « J'y vais » hides it (`:has`).
  - The first that applies (`store.TipFacts`), `answer` and `add` from what the account did in all its groups, so nobody active elsewhere gets a beginner's tip, `listings` and `agenda`, which lead to the group viewed, from what it did there: `answer` (no answer ever, from the account's second day, an outing to come, « Notre liste » only), `listings` (the group has « À l'affiche », where I answered outings but no announced one), `agenda` (two « J'y vais » to come, no calendar feed), `add` (three answers, no outing added).
  - It ends once followed, closed, its feature used (for `listings` and `agenda`, seen from the group it was first shown in; another group where it is used just doesn't show it), or shown on 5 different days, all groups together (a GET counts, a HEAD doesn't); no other shows that day. Stored per account (`tips`), so the same on every device; no other usage is recorded.
  - « Fermer » (« Fermer l'astuce » for screen readers) removes it by htmx, `tip.js` (loaded with a tip only) moving the focus to `#concerts`; without JS, back to the view, genre kept. No live region.
- « Autres groupes : » under the group name (a `nav`, links by group name ignoring case, then oldest first, as on the site's root): the account's other groups, linked through their group cookies (threat model). Main page only, every filter; not the invitation.
- « Billets ↗ » (`.tickets`) closes the meta line of an upcoming concert with a ticket link, sold out included (resale), in every filter; « Billets » here, « Billetterie » on the concert page on purpose: short in a line. Its accessible name adds « pour <artiste> »; above the card-wide link, its target widened by padding to 24 px, growing its own line rather than spilling onto the genre's (a 44 px one with negative margins opened the ticketing site on a tap on the genre; `verify-ui` taps the genre to check). Not in the answers' strip: it needed 304 px of a 276 px strip at 390 px.
- The answers sit in a strip at the foot of the card, under a solid line, at every width: each group of buttons a segmented control (a bordered `--hover` track, its buttons as segments), « Ça m'intéresse » and « J'y vais » as equal halves (a zero flex basis: a bold pressed label never shifts them; they wrap only when a word no longer fits, at large text), the pressed segment as « Visual direction » says; the strip covers its gaps above the card-wide link, so a tap between buttons does not open the concert. A past card's ratings show their icon only (label kept in the button for screen readers, `title` for a mouse; the concert page keeps labelled ratings, in one row when the four fit, else 2 × 2, else one column, never 3 + 1), but the pressed one, which shows its word beside its icon (« J'ai adoré »), on « J'y étais »'s line while they fit (below it at 390 px once one is pressed; two by two once the four no longer fit on one line, as on a 320 px phone: never 3 + 1), with no visible prompt before them. Answer and rating buttons end with a visually hidden « pour <Quoi> », after the visible label (WCAG 2.5.3), so screen readers and voice control tell the cards' buttons apart.
- Answer outcomes: « Notre liste », « Mes sorties », « À l'affiche », the concert page and « Quoi de neuf » hold, from load, a visually hidden `role=status` region (`#answer-status`); an answer's htmx swap fills it out of band with « <Quoi> : J'y vais. » (« Ça m'intéresse », or « réponse retirée. ») then the block's note, if any. The note itself (« Places en trop retirées. », « Retiré de la liste du groupe, toujours à l'affiche. », a refused rating) is shown on the card without a live region: one inserted already filled is not reliably announced. Without JS nothing changes.
- After « J'y vais » on an upcoming outing (not today's: no eve left), for a member whose kinds hold « À faire » (any but « Rien pour ce groupe »), on any view (« Quoi de neuf » too since slice 56), the htmx block carries an offer, revealed by `push.js` only while this phone gets none of this group's notifications (Web Push there, not blocked, no row for this group) and on at most 3 visits of this browser (a `localStorage` count, one per visit showing it; no storage, no offer): « Te rappeler la veille ? Activer » (« Activer les notifications » for screen readers), « Te rappeler la veille ? « Activer » est sous tes réponses. » added to the status region. In iPhone Safari outside the installed app (slice 61), under the same limit: « Te rappeler la veille ? Sur iPhone, les rappels passent par l'appli installée. Comment faire » (to `…/help#install`; true too for who has the app but opened a link in Safari), with its own text in the status region. The tap on « Activer » subscribes as « Réglages »'s « Activer » does (permission asked first, within the tap; the first notification), then the offer says what comes, « À faire » then the member's « Pour info »: « Notifications activées : rappels, places en trop et changements de tes sorties. Pour info : sorties ajoutées et activités sur tes sorties. Choisir quoi recevoir » (the « Pour info » chosen, if any, « , en un résumé à 10 h » in « Résumé ») (to `…/settings#push`), focused and in the status region; blocked: the blocked message. Never on load, never without JS (push needs it). The VAPID key and icon sit on the `push.js` script tag, so every member page can subscribe.
- Status lines: « Y va : » / « Y vont : » (« Y était : » / « Y étaient : » once past), « Intéresse : » (no gender, the same for one or many: « Intéresse : Marc, Sam », the concert interests them). Within a line names keep their order, mine written « toi », last, on every line kind (« Y va : toi », « Places en trop : Tom, toi (2) »); the status region still says « <Quoi> : J'y vais. ». The going and interested lines (« Y vont », « Y étaient », « Intéresse ») lead with the members' discs instead of an icon, on the same line (names wrap below the discs only when both no longer fit): filled for going, dashed rings for interested, at most 5 then « +N » (mine always among the 5, the member before me folded instead), `aria-hidden` (the names carry them); the going line is bold; rating and spare places lines keep their icons. A disc holds the member's initial (`unicode.ToUpper` of the first letter); members sharing it (accents folded: É = E) get a second letter, the first letter (never a digit, which could repeat a rank: « J2x ») where their name differs from the others' at that place and not taken (Marc / Martin: « MC », « MT »), else their rank by id (« J1 »); its tone is `tone-<rank % 8>`, the member's rank by id in the group (survives a rename, not a deletion before it; distinct for the first 8 members, which global ids, with gaps, would not guarantee), mine also classed `disc-me`. `newStatusBlock` takes the roster (`store.Members`, read once per request by each caller; nil on « Quoi de neuf », which shows no lines).
- Spare places line (slice 17), upcoming only, after the status lines: « Place en trop : » when one place in all, else « Places en trop : Marc (2), Zoé » (the count from 2). Buttons on the concert page only.
- « Même jour » (slice 59), upcoming only, framed between the status lines and the answers, on every view with answer buttons: my other outings that day in any of my account's groups (`store.AccountAnswers`, one query per member request; none cancelled), « Karaoké, 21 h (Les collègues), ça t'intéresse », the group named only when another, those I go to first. Shown once I answered this outing too, or when I go to the other. The same bill (`store.SameBill`) in two groups is one outing, unless at two times; two sessions in one group are two. An answer's htmx swap updates its own block only (the day's other cards at the next load) and adds the line to the status region. « Même jour », not « conflit »: no end time is known.
- An import's card says « annoncée par <Source> », on every list (the concert page says « ajoutée par » for the others).
- An import (from a venue's agenda) is in the list (« Notre liste », « Mes sorties », « Passées ») only while someone answered it, computed in Go from the statuses already loaded; the « À l'affiche » tab shows only for a group following a venue or holding upcoming imports (edited ones outlive an unfollow): `store.HasAffiche`, one query per member request, so every page's tab bar agrees.
- « Mes sorties » = concerts where I have a status, computed in Go from the statuses already loaded; « Passées » is filtered too; clearing a status under the filter keeps the card until reload.
- Past cards show the names and one button, « J'y étais » (status `going`: who went is worth recording, a past interest is not; an earlier « Intéresse » still shows), then the rating buttons for a member who went (slice 14), newest first, under an `h2` « Passées (N) » followed by a `<details>` (« Afficher les sorties passées »). Only the 30 newest are rendered (cards are built for those only), then « Afficher les N sorties passées » (`?past=all`, on `/mine` too) lands on the first card not shown so far. N is the total. All are rendered, `open`, with `?past=all` or when an added or restored concert is past.
- Empty filter with only past answers: « Aucune sortie à venir parmi les tiennes. »
- Empty list: « Aucune sortie pour l'instant. Ajoute la première ! », then « À quoi sert chaque écran » to `help#screens`; empty filter: « Touche « J'y vais » ou « Ça m'intéresse » sur une sortie : elle apparaîtra ici. » Both, with no genre filter, end with a labelled « + Ajouter une sortie » button, for whoever wouldn't guess the header's « + ».
- Tab bar (slice 55), on member pages but the add and edit forms, the device code and the sign-out confirmation (they keep « ← Annuler », as a phone's keyboard would lift a fixed bar over the field): a `nav` « Sections » after the footer, four links, icon above label: « Notre liste », « À l'affiche » (when it has something), « Mes sorties », « Quoi de neuf »; the current one `aria-current="page"` (`groupRequest.Tab`), none on other pages. Below 48 rem fixed at the bottom while the screen is at least 32 rem tall (else at the end of the page), padded by `env(safe-area-inset-bottom)`, the body and `scroll-padding-bottom` keeping its height free; from 48 rem in the header's row, centred, the group's name kept clear of it (owner, 2026-12-22). The header holds the group's name (two lines beside the icons when long), the magnifier (`aria-label` « Chercher une sortie », slice 58), « + » (to the add form, `aria-label` « Ajouter une sortie ») and the gear (`aria-label` « Réglages », to « Réglages », current there); the member's name left it.
- « Genre », on every list (« Notre liste », « Mes sorties », « À l'affiche »), one selector: a `nav` « Genre » holding a button (≥ 44 px, `popovertarget`) reading « Genre : tous » or the selected family's label, kept when no card is left under it; its list opens over the page in a popover, no JS: on a phone a sheet at the bottom over a dim veil; from 48 rem a dropdown under its button (CSS anchors; centred where unsupported) over a clear veil; the veil fills the screen and is a button « Fermer », so a tap beside the list closes it and never reaches a card (the browser light dismiss would pass that tap through); Esc closes it too. It lists « Tous », then the view's families (compiled ones in table order, then the group's kinds by label, lowered and unaccented, then « Autres »), each a link with its stubs' swatch (their legend), the current one `aria-current="true"` (« Tous » with no or an unknown key). With a family selected, a « × » link beside the button (« retirer ce filtre » for screen readers) clears it in one tap. No counts. `?genre=<key>` keeps the cards of one family, upcoming and past (« Passées (N) » counts them). Families are matched at display from the free-text genre by keywords (`internal/web/genre.go`): « Rock & métal », « Pop & chanson », « Électro », « Rap & RnB », « Jazz & monde », « Classique », « Théâtre & spectacles », « Cinéma » (slice 51), then « Autres » for a genre unknown or matching no family, so every card is under some family; a card may be under two. A family may exclude word sequences before matching: « Ciné-concert » stays a show and « Musique de film » classique, never cinema; « Ciné-club » is not électro's « club ». A member's concert (not an import) none of whose tokens matches a family gets a family of its own per token, a kind (slice 38): « Randonnée », « Bal folk »; key the token's words joined with « - », what is not `[a-z0-9]` once unaccented dropped (`bal-folk`); label the token as spelled on the group's oldest live concert with that key; stub and swatch in one of four kind tones (`fam-k0`…`fam-k3`, teal, petrol, olive, rose; petrol replaced a brick that read as the accent, 2026-12-07) picked by a hash of the key, so a new kind needs no release. Mixed genres (« Rock, Randonnée ») stay in their family; an import's odd token (« Musique ») stays « Autres ». The selector lists the families of the view's cards, the other filters applied but not the genre; shown from two families, or with one selected. An unknown key is ignored, a kind still in the group stays selected once the view has none; the main filters' links drop it. Empty: « Aucune sortie à venir dans « <Famille> ». ». Answers and ratings post the view's genre, kept by their no-JS redirect (any well-formed key, `[a-z0-9-]{1,120}`), and by the htmx block; restore and delete drop it.
- Banners come from the URL but show only while true: `?added=<id>` (its card outlined and tagged « Ajoutée ») and `?restored=<id>` if that concert's card is in the current view, `?deleted=<id>` (« Annuler la suppression ») if it is still deleted. An edit returns to the concert page with `?saved=<rev>`, going back to a revision with `?reverted=<rev>` (no `=<rev>` when nothing changed); their « Annuler » shows only while `<rev>` is the concert's newest revision.

### À l'affiche (`/g/<secret>/listings`)

```
┌──────────────────────────────┐
│ Les copains          (+)  ⚙  │  as on « Notre liste », its tab
│ du concert                   │  current; a hidden h2 follows
│ (2 nouvelles sorties cette s…│  toggle chip for ?new=1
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
- « Nouvelle » (a tag in the accent colour; « Complet » and the venue's notices, « Annulé », « Reporté », « Plus annoncé par la salle » (slice 63, [ADR 0021](decisions/0021-venue-notices.md)), are the tag filled in muted ink, after the price; a cancelled one has neither « Complet » nor « Billets ») right after the artist: an import created in the last 7 days (UTC `created_at` against the injected clock), except one created within 24 h of the group's earliest live import from the same venue, since a venue's first sync is not news. Computed in Go from the concerts already loaded; no per-member « seen » state.
- Under the main filters, the chip « N nouvelle(s) sortie(s) cette semaine », then the genre selector (the more useful filter), then the venue selector, then the explanation (« Notre liste et les annonces des salles suivies. Réponds à une annonce pour l'ajouter à notre liste. », then « À quoi sert chaque écran » to `help#screens`). The chip toggles `?new=1` (with `venue` and `genre` if set), which lists only those (« Rien de nouveau cette semaine. » once they age out): on, it is `aria-current="true"` and links back without `new`; hidden when N = 0 unless on, so one can leave it. N counts within the venue and the genre; the selector's families follow `new`. « Annoncé par » shows only with a followed venue: the genre's selector (`nav` « Annoncé par », button « Annoncé par : toutes » or the selected venue's name, wrapping when long), listing « Toutes » then each followed venue, the current one `aria-current="true"` (« Toutes » with none or an unknown key); with a venue selected, the « × » link beside it goes to the view without `venue`. Under `new=1` the venue links keep it; venue and genre links keep each other. A no-JS answer returns to the view without it. Empty under a genre: « Rien à l'affiche dans « <Famille> ». », « Rien à l'affiche pour <Source> dans « <Famille> ». », « Rien de nouveau cette semaine dans « <Famille> ». ».
- The answers post `back=listings` and the view's `venue` (`back=affiche` and `salle`, their former names, still accepted: [ADR 0016](decisions/0016-url-conventions.md)); htmx swaps the status block, as on the list (stable ids `c<id>-interested`, `c<id>-going`, so focus stays). Whether the answer moved the import is shown on the card, under the strip (no live region of its own): « Ajoutée à la liste du groupe. » (not when someone had already answered, the statuses read before the write), « Retirée de la liste du groupe. », or « Toujours dans la liste du groupe. » when clearing one another member answered or a member added; the status region (Main screen) gets the answer then that text, e.g. « <Quoi> : J'y vais. Ajoutée à la liste du groupe. ». The card stays. Without JS: back to `…/listings` (with the posted `venue`, ignored there unless followed) at that card.
- Venue names come from `web.Config.VenueName` (the compiled-in list); a key no longer listed shows as is.

### Quoi de neuf (`/g/<secret>/news`)

The « Quoi de neuf » tab of the tab bar (`aria-current="page"` here). It complements push, which reaches only who turned it on; this screen reaches only who opens the app (ADR 0013). The crossed-out bell for notifications off went with the header's bell (slice 55).

- The dot: the main screen and this page carry `data-latest`, the server's RFC 3339 UTC time of the newest event or new import listed under « Cette semaine » (empty if none), `data-group` and `data-member`. `push.js` shows the « Quoi de neuf » tab's dot on the views, and with it its visually hidden « , du nouveau » (the tab is named by its label, no `aria-label`), while `data-latest` is after both the main screen's `data-seen` (`members.news_seen_at`, what the member was shown on any device) and `localStorage["seen:<group id>:<member id>"]` (none: unseen; per member, since `data-latest` leaves out their own events); this page stores what it shows as seen, `data-latest` up to the last elapsed second (`data-up-to`: times are whole seconds, so an event later in the current one would pass for seen), in the browser and on the server (on a GET, once the page is built, never moving it back). Server time against server time: a phone's clock running fast would hide news. Re-checked on `pageshow`, so the back button drops it (the cached page's `data-seen` is stale, its storage isn't); no storage, no dot. New means not yet shown on « Quoi de neuf », whatever the notifications: a tapped notification leaves its block dotted there.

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
└──────────────────────────────┘
```

- « Bientôt » (only when not empty): concerts from tomorrow to today + 7 (Paris) I answered « Ça m'intéresse », by date, each a block (`.panel`): the artist (`h3`) to the concert (not underlined, as on a card, until hovered), date and venue, « Billetterie ↗ » with a ticket link unless sold out, then « Complet » instead, a cancelled concert left out; below, my answer buttons, the cards' (« Ça m'intéresse » pressed, « J'y vais », each ending « pour <Quoi> » for screen readers), labelled « Tu y vas ? » (the group's name, `aria-labelledby`), without the status lines: an answer swaps them (htmx) and fills the page's status region; without JS, back to « Quoi de neuf » (`back=news`, `#soon-title`). A concert I then go to leaves « Bientôt » at the next load. Concerts I go to are under « Mes sorties » already.
- « Cette semaine »: with a followed venue and some « Nouvelle » import, « N nouvelle(s) sortie(s) à l'affiche cette semaine » to `…/listings?new=1`; then one block per concert among others' added concerts, answers and spare places of the last 7 days (upcoming, live; every member's spare places, not only those the push kind would tell me: this page is looked at, not pushed), and the changes of those 7 days to concerts I answered, as notifications tell them but whatever my kinds (others' and the sync's moves, deletions still standing, restores of a deletion older than the week), ordered by each concert's newest event (slice 33; changes 2026-12-17, so a swiped change is found again). A block newer than `news_seen_at` (every block when NULL), and the « N nouvelles sorties » line when its newest import is, start with the bell's dot (`.new-dot`, « Nouveau : » for screen readers) before the link, which keeps its own name; the page renders with the value read before storing the new one, so a reload has no dot (a no-JS answer's redirect too). A block: the artist (`h3`) to the concert, or for a deleted one to the group page's banner with its undo (`?deleted=<id>`), date and venue (« Complet » when sold out), then why it is there, ending with its newest event's day (« aujourd'hui », « hier », « lun. 30 nov. »): its changes first, « supprimée par Tom », « remise par Tom », « modifiée par Tom » (« modifiée » alone for the sync or a member since deleted; the new date and venue are on the line above), « annulée », « reportée » or « maintenue » for its venue's notice, then « ajoutée par Tom », « Nina, Inès ont répondu », « Tom a des places en trop », an answer going unsaid from a member already named for adding it or for spare places, then the concert's current status lines, exactly its card's (« Y vont », « Intéresse », « Places en trop », « toi » last), without the answer strip. A concert of « Bientôt » can also have a block here: an answer there updates its own block only, this one at the next load. The events' own wording (« Tom va à Pomme ») stays in the notifications. A concert added by a member since deleted leaves the week, unless someone else's answer brings it back (`Added` joins the members). Empty: « Rien de neuf cette semaine. »
- The notifications and « Mon agenda » moved to « Réglages » (slice 56); `…/news?agenda=…`, from a tab opened before, answers 303 to `…/settings` with the same query and `#agenda`.

### Notifications sur cet appareil (on « Réglages »)

Web Push ([ADR 0013](decisions/0013-web-push.md)), revealed by `push.js` where the browser has it (no JS, no control):

- A block (`.panel`) like the concerts'; « Activer les notifications » is a secondary button, the other controls text buttons.
- Off: one line on what they bring, the kinds a new member starts with (« Reçois une notification la veille de tes sorties, quand quelqu'un a des places en trop pour une sortie qui t'intéresse, et quand une sortie rejoint la liste. Tu choisis ensuite quoi recevoir. »), describing (`aria-describedby`) the button « Activer les notifications »; the tap asks the permission, registers `/sw.js` and subscribes, then shows a first notification at once (« Notifications activées sur cet appareil. »), proof the phone displays them. It subscribes this browser in every group of the account whose group cookie this browser holds (a rotated secret skipped; at most `maxOldCookies` cookies looked at), all or nothing: past 10 devices of the member in any of them, the tap is refused, naming that group (« Trop d'appareils abonnés dans « Les collègues » : désactive les notifications sur un autre. »). Then « Activées pour Les copains du concert et Les collègues. », and one line per group of the account without its link here: « La chorale : ouvre son lien sur cet appareil. » (a notification of a group without its cookie would open « Page introuvable »); in the iPhone home-screen app, « Une seule appli sur l'écran d'accueil suffit pour tous tes groupes. » too. Permission granted but no subscription: « Activer les notifications » again.
- On (slice 53, [ADR 0019](decisions/0019-notifications-act-or-inform.md)): the « À faire » sentence, then « Pour info », saved on change (htmx), then « Enregistré. » (« Non enregistré : réessaie. » on a failure); « M'envoyer un essai »; « Désactiver sur cet appareil ». Labels and hints say « je », sentences to the member « tu ».
  - « À faire », no control: « On te prévient toujours : la veille de tes sorties, 7 jours avant celles qui t'intéressent, quand quelqu'un a des places en trop pour l'une d'elles, si une sortie où tu vas change ou est supprimée, quand on répond à un de tes messages, et le lendemain pour ton avis. », once, before the scopes, describing (`aria-describedby`) each « Pour info »; rendered `hidden` under a saved « Rien pour <groupe> », hidden or shown by `push.js` as the scope changes. Sent in every list but « Rien » (`todo`, which the server adds; no checkbox).
  - « Pour info », a `fieldset` (one per scope, below): « Sorties ajoutées à notre liste » (concerts added by hand and imports another member answered first); « Activités sur mes sorties », hinted « Les réponses des autres et les changements, pour les sorties où je vais ou qui m'intéressent » (others' answers on a concert I answered « J'y vais » or « Ça m'intéresse », not one I only added, and a change or deletion of one I'm only interested in); « Nouveautés des salles suivies (à 10 h) » where the group follows a venue (elsewhere kept as chosen, hidden), off by default; then « Recevoir ces infos en un seul résumé, à 10 h » (`digest`, « Résumé »; unticked, « Tout de suite »). A new account: additions and activities, « Tout de suite ».
- The kinds are one setting per account (`accounts.push_kinds`), which each group follows unless it has its own (`members.own_push_kinds`; « Rien » is `''`, distinct from NULL, following). An account in one group following its kinds sees « Pour info » alone, editing the account's. In several groups, or with kinds of its own here, « Pour <groupe> » offers three radio buttons, the kinds' checkboxes under the checked one only (the owner's layout, 2026-12-17; rejected: the checkboxes below all three, unclear which setting they edit, and a segmented control, labels too short): « Comme mes autres groupes » (the account's, with « S'applique aussi à Les collègues », the other groups following it, or « S'applique aussi aux groupes que tu rejoindras »), « Réglages à part pour <groupe> » (starting from the account's while it has none) and « Rien pour <groupe> ». The form posts `scope` (`account`, `group`, `none`) with the checked scope's kinds: the others' are rendered `disabled` and `push.js` disables them on change. The bell is crossed out under « Rien pour <groupe> » (`''`), as when off; every box unticked still gets « À faire ». Kinds never affect the operator's alerts.
- « M'envoyer un essai » posts the endpoint to `push/test`, which sends the group's stored row a real notification (« Essai réussi : les notifications arrivent sur cet appareil. », opening the group) through its push service, the path the first notification skips: « Essai envoyé : la notification arrive d'ici quelques secondes. Sinon, vérifie les réglages de notifications de l'appareil. »; a row gone, or one the service says is gone (then deleted): « Cet appareil n'est plus abonné : touche « Activer les notifications ». » and back to Off; any other refusal: « Le service de notifications n'a pas pris l'essai : réessaie plus tard. ». No rate limit: it reaches only this group's stored rows, and the button waits for the answer.
- Blocked: « Notifications bloquées : réactive-les dans les réglages de l'appareil ou du navigateur (iPhone : Réglages → Notifications → Sorties). »
- iPhone Safari outside the home-screen app: « Sur iPhone, les notifications passent par l'appli de l'écran d'accueil : touche le bouton Partager (ou « ⋯ » puis Partager), puis « Sur l'écran d'accueil ». Ouvre ensuite l'appli depuis sa nouvelle icône et touche ton nom. Une seule appli sur l'écran d'accueil suffit pour tous tes groupes. » Both the share button and « ⋯ » are named: where Partager sits depends on the iOS version, and no exact path was checked on a device.
- Each load re-posts an existing subscription, which adds this group only where this endpoint already has a row from this device, or one from before slice 43 (no device) of this account's members, which then get this device: a group joined later follows a subscribed device, while a browser turned off, or only another account's or device's, stays off. Each row belongs to the device that posted it (slice 43): signing out deletes this device's rows of every group, and `push.js` drops the browser's subscription first, so whoever signs in here next starts with notifications off. « Désactiver sur cet appareil » is per device: it deletes this endpoint's rows of this device and of the account's members (no device included), in every group, never another account's, and the browser drops its subscription: « Notifications désactivées sur cet appareil pour tous tes groupes. » (the operator's account: « … pour tous tes groupes et les alertes du service. »).
- A notification: the group name as title, one line merging the run's events (« Léa va à Pomme », « Demain : Pomme (20 h, La Cigale). 2 nouveautés : Tom a ajouté Zaz, Léa va à Pomme »; an import enters « Notre liste » with its first answer, so another member's first answer comes with added concerts, worded as an answer, and once only for a member who also has « Activités sur mes sorties »; past 3 added concerts or answers, a count: « 4 sorties ajoutées »; up to 3 new imports named, one line per venue: « La Source a annoncé Pomme et Zaz », more counted: « 4 nouvelles sorties à l'affiche », the « N nouveautés » count counting imports, not lines; spare places first among the news and each named: « Tom a une place en trop pour Pomme », « Tom a 2 places en trop pour Pomme », told when they are news (offered where there were none, or more of them; not fewer, the same again or a clear), and their member's « J'y vais » then goes untold; 7 days before a concert I answered « Ça m'intéresse », in the daily run: « Dans 7 jours : Pomme (20 h, La Cigale). Tu y vas ? », so one thinks of tickets while there are some; the day after a « J'y vais » not rated yet, in the daily run: « Alors, Pomme hier ? », after the reminders and before the news, opening the concert, or the main screen for several); a tap opens the concert, « À l'affiche » limited to « Nouvelle » when only new imports are told, or « Quoi de neuf » when it merges several events with changes, added concerts, answers, spare places or new imports (`/n/<group id>/news`), where a swiped one's events are found again; several reminders only open the main screen, since « Quoi de neuf » lists none of my « J'y vais ».
- When (slice 53): at once, from the subscription's cursor (`notified_until`), spare places, members' changes, deletions and restores, and in « Tout de suite » additions and activities; in the daily run, the first run from 10:00 (Paris), once per device (`push_subscriptions.daily_on`, set whether sent, refused or empty, so one failing device alone retries), over the fixed window (yesterday 10:00, today 10:00] shifted back by `lag`: the eve's, 7-day and day-after reminders, the sync's changes, the venues' news, and in « Résumé » additions and activities, in one notification. No quiet hours. Switching rhythm may repeat or skip up to a day of news once; a sync delayed past 10:00 leaves its changes to the next day. A day whose daily run never gets through between 10:00 and midnight (a device failing all day, the server down) loses its window, as the cursor drops events older than `maxAge`.
- The operator's answer to my message (slice 60): at once, in every list but « Rien », in the group the message was sent from, until seen; after the reminders, « Réponse à ton message : <text> », after its state once closed (« Fait. C'est corrigé. », « Fait » without a text), about 100 characters in all, « 2 réponses à tes messages » for several. Alone, it opens `/n/<group id>/feedback`; merged, it changes nothing to the address.
- Changes, first in the body, never counted in « N nouveautés »; the first 3 named, then « Et N autres changements », so a burst (the sync moving many imports) leaves room for the reminders: « Tom a modifié Pomme : jeu. 8 janv. (20 h, La Cigale) » (date, time or venue really changed, the concert still to come), the sync's « Changement pour Pomme : … », « Tom a supprimé Pomme » (told only while still deleted), and « Tom a remis Pomme : … » only to a device told the deletion; the venue's, in the 10:00 run, « Pomme est annulé (jeu. 8 janv., 20 h, La Cigale) », « Pomme est reporté : vérifie la date » or « Pomme est reporté au jeu. 8 janv. (20 h, La Cigale) », and « Pomme est finalement maintenu : … » to those told of the cancellation; with the author gone, « Changement pour Pomme : … » and « Sortie supprimée : Pomme ». To members going (« À faire ») and interested (« Activités sur mes sorties », their rhythm), never the author. A move or restore alone opens the concert, a deletion alone the group page's banner (`/n/<group id>?deleted=<id>`), several concerts « Quoi de neuf ».

### Concert (`/c/<token>`, with the group cookie)

```
┌──────────────────────────────┐
│ ← Notre liste                │
│┌─────┬──────────────────────┐│  head: a card like the list's;
││ SAM │ Fontaines D.C.       ││  date column (year if not this
││ 14  │                      ││  one, time if set) in the
││MARS │                      ││  family's fill, h1 on paper;
││20 h │                      ││  the rest of the page on the
│└─────┴──────────────────────┘│  background, unframed
│ (▶ Écouter Spotify)          │  pills: one per artist, named
│                              │  when several, platform muted;
│                              │  own link, else YouTube search;
│                              │  « Bande-annonce » for a film,
│                              │  « Voir un extrait » for a show
│ statuses + my 2 buttons      │  same block as the card (past:
│                              │  « J'y étais », then ratings),
│                              │  first after the pills in the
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

An import shows « annoncée par <Source> » where « ajoutée par » goes; while upcoming and unanswered, its back link is « ← À l'affiche » (`…/listings#c<id>`); past and unanswered, it is in no view, so « ← Notre liste » without anchor. A past concert in the list goes back with `?past=all#c<id>`: the collapsed section shows only the 30 newest. With JS, every back link (`a.back`) is `history.back()` when the previous page of the tab opened this one by a link (`back.js`, through `sessionStorage`), so « Mes sorties », « Quoi de neuf », filters and scroll come back; opened from a notification, a shared link or a form's result, it follows its href.

Facts: a `<dl class="facts-list">` in `concertFacts`, shared with the public card: « Où » (the venue; the address under it in muted ink, then « Voir sur la carte »), « Prix » (« Complet » tag after the price, alone without one), « Genre », « Mise en vente », « Agenda »; a row only for a value, in that order. « Agenda » (slice 37), one link per line, under its label (the row spans both columns), the first two pills, the third a text link, all ink: « Ajouter à Google Agenda » (`calendar.google.com/calendar/render?action=TEMPLATE`, built from the `.ics`'s times, location and description, so the two agree; external icon), « Agenda de l'iPhone, Outlook… » (the `.ics`), and on a member's page « Toutes mes sorties dans mon agenda » to `…/settings#agenda`, then, once I have a feed, the hint « Tes sorties « J'y vais » et « Ça m'intéresse » sont déjà dans ton agenda abonné. », so Google's form does not add one twice; a static hint, as an answer swaps only the statuses. Labels in the shared caps beside their values; above them once the facts column is narrower than 15 em (large text; a 320 px phone at 100 % keeps them beside: a container query, as the cards' band; `verify-ui` checks both).

Sold out with a ticket link (slice 31), here and on the public card: « Billetterie » turns secondary (resale may still offer places, but it is no longer the page's main action), under a hint « Complet : des places reviennent parfois en revente sur la billetterie. », while upcoming (past, the button stays secondary, without the line: no resale once over). Sold out without a link: neither.

Venue's notice (slice 63, [ADR 0021](decisions/0021-venue-notices.md)), here and on the public card: its tag under the head, then while upcoming « Reporté : vérifie la date auprès de la salle. » (until it has a new date) or « La salle ne l'annonce plus à cette date : vérifie auprès d'elle. » (tag included, until a member changes the date). Cancelled: no « Billetterie », « Complet », nor count of who goes on the public card.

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
│ Liens d'écoute ou vidéo (fa… │  one url input per artist of
│ Fontaines D.C. [___________] │  the line-up; htmx swaps them
│ Kneecap        [___________] │  on a change of Artiste
│ Spotify, YouTube… Vimeo,     │  hint: the sites, then the
│ Dailymotion. Sans lien : une…│  YouTube search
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
- On the add form, blank or after a prefill that read the page, the optional fields still empty fold into a closed `<details>`, « Plus de détails (facultatif : adresse, prix, mise en vente, description) » naming them, just before « Enregistrer », which comes closer (1,589 → 1,191 px down at 390 px for the demo's Bagarre). A value prefilled or typed, and a field with an error, stay out of it, so autofocus and the error's link reach them without opening anything; so do « Heure », beside « Date » from 48 rem, and « Lien de billetterie », the link the duplicate and prefill messages point to (slice 32). The form posts `fold=1`, so its re-render (errors, the duplicate warning, which stays at the top) folds the same way. Nothing folds after a failed read or on the edit form (every field shown, the conservative choice), and « Liens d'écoute ou vidéo » stay under « Quoi ». A shorter summary (« adresse, prix, genre… ») was rejected: naming every folded field is why it exists.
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

- How colours are chosen: [colour rules](colours.md).
- Named values and components ([ADR 0014](decisions/0014-named-values-and-components.md)): `style.css`'s `:root` holds the scales (space, text, radii) and sizes, its `/* Component: */` sections the roles (button, secondary button, tag, tab, filter, answer, card, field, picker, facts list, panel, diff); `make demo` serves them in every state on `/catalog`.
- **Motif: the ticket stub** as the date's tile (`internal/web/static/style.css`), on pure greys with one coral accent and OLED black in dark mode, the genre's colour on the stub alone: cards on paper, segmented controls, month headings with an accent rule, a plain header ruled off by a line (« Gris 1 », picked on mockups 2026-12-12; plan and review: the `theme-gris` merge commit; it replaced « A2 · Serré », whose warm tinted neutrals, pale genre tints on cards and tinted header band the user found confusing: a faint tint leaves one unsure whether a surface is coloured. Rejected then: tinted neutrals (navy, aubergine, slate), pale card tints by genre, genre colours re-spread evenly (rock and scène merged), « Gris 2 »'s pressed answer filled coral (it looked like the main button)).
- Card = a 1 px border all round, no shadow (one cut scrolling from 59 to 52 fps on a Galaxy S10), radius `--radius-lg` (10 px); upcoming or past, on paper with a `--line` border whatever its genre, the stub flush with its edge (also as the narrow card's band), the strip on paper under the answers. The stub holds weekday, day and month in the shared caps, then the body. Body lines: the artist (1.125 rem), the meta line (time, venue, price, « Complet », « Billets » at weight 500), then genre and « annoncée par » sharing one line (a « · » between them only when both are there, kept with the genre, hidden from screen readers; « annoncée par … » wraps as a whole), then the status lines. A card narrower than 18em (large text: from about 125 % on a 390 px phone; a 320 px one at 100 % keeps its stub) turns its stub into a one-line band above the body (« MAR. 8 DÉC. »), so the body gets the full width and no word breaks mid-word (a container query on the card's `<li>`; `verify-ui` checks both at 100 % and 200 %).
- The artist's link covers the whole card (`.artist a::after`), a large thumb target; answers, « Billets » and the strip sit above it. Accepted cost: it also covers the meta, genre and status lines, so a screen reader's touch exploration announces the link instead of the names, and a long press on them can't select or copy text. Kept on review (2026-12-05) for the target size.
- Stub colour = genre family: `familyClass` (`genre.go`) gives `fam-<key>`, under a genre filter the selected family when the genre has it (a stub never contradicts the filter), else the family of the genre's first token, in the genre's own order, that has one (« Musiques du monde, Chanson festive » is jazz, not pop). One solid fill and date colour per family and scheme (`--fam-<key>-bg`, `--fam-fg`): rock `#6d2b5e`, pop `#8a5a00`, électro `#1f4e8c`, rap `#2f6b4f`, jazz `#7a4a1f`, classique `#44546a`, scène `#55409a`, cinéma `#356a20` (green, h ≈ 138, 23° from rap and the olive kind tone), white date; deeper fills in dark mode; no hue near the accent's (a red stub reads as sold out); no pattern, no paper date label. « Autres »: the neutral stub (the background with ink date; a `--line` rule on its right, flush; `verify-ui` checks that no tile, upcoming or past, has its card's fill and no visible border), no grey (a third of the concerts, a grey wall reads as sold out or past). The concert page (member and public) has no frame of its own, only a 1 px `--line` rule closing it, apart from the credits or the public hint that follow (asked by the user once they saw the frameless page on a wide screen): its head is a card like the list's, larger (« 3 · Carte seule » on the 2026-12-12 mockups; rejected: the head card inside the page's frame, a box in a box, and a head band all in the genre's colour, less like the list): a 1 px `--line` border, `--radius-lg`, the date column (`--stub-head`, 5 rem) flush left in the family's fill with the date in `--fam-fg` (« Autres »: the background with ink date and a `--line` rule, as the neutral stub; in dark mode the page's black, held by the card's border), the title on paper; below 18em (text at 200 %) the column turns into a one-line band above the title, as the card's stub. `verify-ui` checks, on a genre concert and on « Autres », light and dark, the date and hour at 4.5:1 on the column, the column set apart from the head's paper, its border in forced colors, and the band at 200 % with no word of the title broken. The head always takes the genre's first matching family, so a card whose stub took the filtered family (« Musiques du monde, Chanson festive » pop under the pop filter) opens on a head in another (jazz), an accepted difference (the page has no filter). Classes, since the CSP forbids `style=""`. `verify-ui` checks every fill's contrast from the served custom properties, and asserts one card per family on « À l'affiche ».
- Palette, pure greys derived in OKLCH: background `#f3f3f3` / paper `#ffffff` (cards, panels, the strip, the header) / ink `#161616` / muted `#636363` / line `#d7d7d7` / coral accent `#b63613` (L 0.52: the mockup's 0.56 gave 4.38:1 on hover), hover `#efefef` and press `#e2e2e2`; dark: `#000000` / `#161616` / `#e8e8e8` / `#ababab` / `#333333` / `#fa8467`, hover `#202020`, press `#282828`. Genre fills and member tones kept from « A2 ». `verify-ui` checks ink, muted and accent on every upcoming card's fill as the browser computes it. AA contrast checked by axe; `verify-ui` also checks the accent at 4.5:1 on background and paper (link text, focus ring, which axe ignores) and that no two stub fills are closer in OKLab than the palette's closest pairs when the check was added (0.045 light, 0.035 dark): a fill is a genre's only cue.
- A filled accent button marks a screen's main action (« Billetterie » unless sold out, the header's « + », form submits); banner buttons (« Partager », « Annuler ») are secondary, outlined on paper.
- Shared caps: one style, bold, `--text-xs`, uppercase, in `system-ui` and ink, tracking 0.08 em (`--tracking-caps`): a stub's weekday and month (its day and hour apart), month headings, the facts' and the diff's labels.
- Month headings: those caps, more space above (`--space-5`) than below (`--space-2`), so each groups its cards, then a 2 px rule fading from the accent (a pseudo-element, skipped by screen readers). The « N nouvelles sorties » filter stays a pill, so with « Ajouter » secondary it never looks like the main button. Red marks actions: filled main buttons, pressed answers, the « Nouvelle » tag and « N nouvelles sorties » chip, other pages' links, focus (the concert's map and agenda links are ink: they lead elsewhere, no action here); « Complet » is a tag filled in muted ink with paper text (cards, concert page, « Quoi de neuf »; an ink fill was a cream block in dark mode), the accent tags outlined, « Billets » ink and underlined.
- Views: the tab bar (`.tabbar`): `--header-bg` under a `--line` rule, labels muted in `--text-xs`, the current tab in the accent, bold, ruled on top (`--rule`; on the header's edge from 48 rem; `Highlight` in forced colors, the others' rule `Canvas`, checked by `verify-ui`), each tab at least 56 px tall; labels never wrap: the bar does, at 200 % text. Genre and venue: one selector component (`.picker`, slice 30).
- Header: a full-width band (`--header-bg`: paper `#ffffff` in light mode, black `#000000` in dark mode) with a `--line` bottom rule (kept in forced colors), its content padded into main's column; the group's name in the accent (4.5:1 on the band), « + » on an accent disc, the magnifier and the gear in ink, « Autres groupes » muted. `verify-ui` checks the band spans the viewport, the name starts where main's column does (390 and 768 px), the rule in forced colors and the band's colour pairs.
- Destructive button (`.button.danger`): paper fill, label and border in `--error`, a trash icon; « Supprimer la sortie », at the far end of its row from « Modifier » (alone at the right when the row wraps). Its colour and red actions differ in lightness and use: the accent fills, the error outlines.
- Pill (`.pill`): an outlined link to elsewhere, ink text, pill radius, 44 px: « Écouter », « Bande-annonce » or « Voir un extrait » (its play icon in the accent) and the concert's two agenda links (icons muted).
- Hover and press: hover only for pointers that hover (`@media (hover: hover)`: a tap leaves no fill); filled buttons and the selected red filter take `--accent-hover` (darker; lighter in dark mode), outlined buttons, pills, selectors and resting filters `--hover` (pressed: `--press`), unpressed answer segments and view tabs, already on a `--hover` track, `--press`, the destructive button `--danger-hover`; a press also sinks 1 px, but segments, which stay in their track. Hex values per scheme, checked by `verify-ui`'s colour pairs, which also hovers the catalogue's buttons, an answer, a view tab and a pill with a mouse (fill changed, axe) and taps one by touch (no fill left). iOS Safari applies `:active` only with a touch listener: no press there, accepted.
- Sending: while an answer's request runs (htmx's `htmx-request`), its buttons dim to 0.85 (the lowest keeping the pressed answer's text at 4.5:1) with a progress cursor, and in a status group each icon gives way to a ring of its size spinning in the accent, so nothing moves and no label is covered (CSS cannot tell which button was tapped); ratings and spare places only dim, their icons being their labels. The prefill buttons dim through their indicator (htmx marks `.wait`), whose « Lecture de la page… » gets the ring. Reduced motion stops the ring, still shown; forced colors paint its gap as `Canvas`. `verify-ui` holds the request at 320 px with text at 200 % and checks the ring, the dimming, that nothing moves, and reduced motion.
- Diff (`.diff`, slice 34): an edit's changes in the history, each label in the shared caps, the old value struck and muted, the new one bold, not underlined.
- Panel (`.panel`, slice 33): a block on paper bordered like a card, no stub; « Quoi de neuf »'s concerts, « Réglages »'s notifications and « Mon agenda ». It sets no `display`, and a global `[hidden] { display: none !important }` keeps the attribute stronger than a class that does (`.button`).
- Member discs: tones `#0f6e6a`, `#b45309`, `#2f5ea8`, `#7a3e9d`, `#a3335e`, `#4d7c0f`, `#5b5f97`, `#8a5a2b` (lighter in dark mode), white letters (dark in dark mode); every member in their tone (the user's choice over ink discs with mine alone coloured, one CSS change away: `tone-N`, `disc-me`); rings lettered in the tone on paper. `verify-ui` checks tone against letters and paper (≥ 4.5:1).
- Pressed answer, on cards and the concert page, ratings and spare places alike: grey fill `#dedede` (dark `#303030`), a step past the press fill so a hovered segment never looks chosen, accent-dark bold text `#96290a` (dark `#ffa189`; dark enough to keep 4.5:1 while sending, dimmed to 0.85), a 2 px accent frame (border plus inset outline, not a shadow: forced colors keep it, in `Highlight`), icon and `aria-pressed`; never colour alone. The focused segment is raised so its ring shows whole. `verify-ui` checks the frame against the strip (≥ 3:1), and under forced colors that the pressed segment is framed apart and every unpressed one keeps its border, on cards, the concert page, ratings, the ask and spare places.
- `system-ui` fonts, fields ≥ 16 px, targets ≥ 44 px on touch screens (36 px answer buttons on cards and the concert page without any touch input), `:focus-visible` outline, `prefers-reduced-motion` respected.
- « Ajouter une sortie »: the header's « + », a 44 px accent disc, on every member page. The fixed « Ajouter » bar it replaces (slice 55) covered the answer strips on « À l'affiche » and took a fifth of a short screen. Hiding the tab bar on scroll was rejected: it surprises magnifier and keyboard users.
- From 48 rem: tickets laid out as on phones (info, status lines on shared wrapping lines, the answers' strip at the foot), the column wider; concert page in two columns (facts | actions and statuses); concert form in pairs (Date | Heure, Salle | Adresse, Prix | Genre, Complet | Mise en vente; Artiste, Lien and Description full width), « Enregistrer » right-aligned. One column, not a grid of cards: dates keep reading top to bottom.
- Icons: inline Lucide SVG (`search`, `star`, `check`, `play`, `share`, `calendar`, `heart`, `thumbs-up`, `thumbs-down`, `heart-crack`, `ticket` for spare places, `external-link` for « Billets »; none on the spare digits), `aria-hidden`; never emoji.
- App icon and preview images: the `ticket` stub filled brick, perforation in paper colour (`icon.svg`; PNGs rendered from `scripts/*.svg` by `scripts/og-image.mjs`).

## Data model

Timestamps (`created_at`…) are UTC RFC 3339. Concert date and time are Europe/Paris wall-clock strings ([ADR 0005](decisions/0005-concert-wall-clock-time.md)). All tables `STRICT`, foreign keys on.

```sql
groups   (id PK, name, secret_hash BLOB UNIQUE, created_at)
members  (id PK, group_id → groups ON DELETE CASCADE, name, name_key,
          created_at, account_id NULL → accounts ON DELETE SET NULL,  -- NULL: free
          UNIQUE (group_id, name_key), UNIQUE INDEX (group_id, account_id))
accounts (id PK, created_at, join_hash BLOB NULL UNIQUE,  -- a person; never deleted; join_hash: the joining render's one-time value
          push_kinds DEFAULT 'added reminders tickets')  -- the notification kinds its members follow (slice 52); the default is unused since slice 53: both inserts set 'todo added activity'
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
          listen NULL, description NULL, on_sale_date NULL, venue NULL (the hall, when the listing gives the town only), read_at NULL,
          PRIMARY KEY (source, source_id)) WITHOUT ROWID
event_pages (source, source_id, date, page, checked_at NULL,  -- as last listed; when its page was last read once missing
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
sources  (key PK,  -- a venue key, 'sync' for the run itself, 'backup' for the nightly snapshot (ADR 0018)
          state CHECK IN ('ok','failing'), kind NULL,  -- down, parser, event_pages, shrunk, stale, failed
          since NULL, failures DEFAULT 0, last_ok NULL,  -- failures: runs in a row
          told DEFAULT 'ok', told_kind NULL,  -- the state and kind the operator was last told
          upcoming NULL, shrunk_on NULL)  -- upcoming events of the last listing that had not shrunk; Paris date of the first shrunken one since
operator (id PK CHECK (id = 1), account_id → accounts,  -- who gets the source alerts
          test_asked NULL, tried NULL, tried_sent, tried_failed, tried_test)  -- the test asked; notify's last attempt (slice 50)
feedback (id PK AUTOINCREMENT, account_id → accounts ON DELETE CASCADE, group_id → groups ON DELETE CASCADE,
          kind CHECK IN ('bug','idea'), body,  -- a member's message to the operator (slice 60)
          route NULL, concert_id NULL → concerts ON DELETE SET NULL, error NULL, user_agent NULL, display NULL, version NULL,
          created_at, told_at NULL,  -- told_at: the operator was notified
          state CHECK IN ('new','done','declined'), answer NULL, answered_at NULL,
          seen_at NULL)  -- seen_at: the author was shown the answer
tips     (account_id → accounts ON DELETE CASCADE, tip, group_id NULL → groups ON DELETE SET NULL,  -- a tip shown atop the list (slice 61), where first
          days, last_on,  -- on how many Paris dates, the last one
          ended_on NULL, outcome NULL CHECK IN ('followed','closed','used','expired'),  -- NULL while it may show again
          PRIMARY KEY (account_id, tip))
-- members also: own_push_kinds NULL (NULL: the account's kinds, as an unclaimed member gets the default; '' « Rien pour ce groupe »; slice 52), seen_on NULL (Paris date of the last visit),
--   feed_token NULL UNIQUE (the calendar feed's, in clear; cleared by rotate-secret),
--   news_seen_at NULL (UTC RFC 3339: the newest event shown on « Quoi de neuf », only moving forward; NULL: never;
--   members from before migration 0037 start at its time)
-- concerts also (slice 53): moved_at NULL, moved_by NULL → members ON DELETE SET NULL, moved_by_sync 0|1 DEFAULT 0 (the last real change of
--   date, time or venue, by a member or the sync), deleted_by NULL → members ON DELETE SET NULL, restored_at NULL,
--   restored_by NULL → members ON DELETE SET NULL, restored_from NULL (the deleted_at a restore cleared)
-- concerts also (slice 63): notice NULL CHECK IN ('cancelled','postponed','gone'), notice_at NULL, notice_date NULL (the concert's date then),
--   withdrawn_at NULL, withdrawn_from NULL (the last cancellation withdrawn: when, and the notice_at it ended)
-- push_subscriptions also: daily_on NULL (Paris date of its last daily run, slice 53)
-- statuses also: answered_at NULL (when the answer last changed; NULL before slice 22, never notified),
--   ticket_at NULL (when the ticket last became news; NULL before slice 24, never notified)
```

- `name` is stored with spaces trimmed and collapsed; `name_key` = `strings.ToLower(name)`, the one rule for "same name" and for sorting (byte order: « Élodie » sorts after « Zoé », accepted). No accent folding or Unicode normalisation (would need `x/text`): « Elodie » and « Élodie » are two names.
- Main page = 3 queries per group (live concerts with creator name and source; their statuses with member names; the followed venues), assembled in Go: no N+1; choosing a tip takes two more, and a write the first time one shows that day.
- `inGroup` (web) resolves the secret, sets `Cache-Control`, then the account cookie → device → account → its member in this group (`AccountMember`); none (no cookie, a deleted device, an account without member here) is no identity. `fromCookie` (`/c`, `/n`) does the same once the group cookie gave the group.
- An account left without member (its members deleted) is harmless at this size and kept.
- One accessor `Concert(groupID, id)` filters `group_id` and returns a deleted concert flagged `Deleted`: every route answers 404 for it but restore, which updates only a deleted row of the group, and the deleted banner. Status writes also check the member belongs to the group.
- Required: artist, date, venue. Optional: time, address, ticket link, on-sale date (a link is often not known yet), price, description, « Complet » (sold out, unticked by default), genre, a listening link per artist. At most 100 members and 500 upcoming concerts per group (422 beyond; edits and restores included; past ones never lock a group) and 1000 rows with past and deleted ones, so the disk cannot fill: at 1000 rows, a create purges, oldest first and with its statuses (ratings and tickets included) and revisions: a past row that is deleted or an unanswered import; another deleted row, except an upcoming import's; a past row; last, an upcoming import's tombstone (only abuse gets there; that import may then come back). Never a live upcoming row. At most 20 revisions per concert, older ones pruned on each edit: worst case ≈ 1000 × 20 × 11 kB (a 2000-rune description is up to 8 kB) ≈ 220 MB per group, bounded since only the operator creates groups. « Today » (Paris) is passed to the store by web.
- An edit that changes something first copies the current values into a revision, in one transaction (`INSERT … SELECT` with NULL-safe `IS NOT`, so a no-op records nothing). Revision lookups join the concert, checking group and liveness in the same statement.
- Validation (`internal/validate`, also applied to prefilled values; `CleanName` for member names; `parseForm` only caps the body): text trimmed, 1–100 runes (name 1–30), valid UTF-8, no invisible characters (control, format, variation selectors, default-ignorable, braille blank), member names starting with a letter or digit; dates `YYYY-MM-DD`, time `HH:MM`; ticket URL absolute `http`/`https` with an ASCII host and no user part (`fnac.com@evil.example`), ≤ 2000 bytes, tracking parameters (`utm_*`, `fbclid`, `gclid`, `igshid`, `mc_cid`, `mc_eid`) dropped; venue saved as the group already spells it (`validate.KnownVenue`: case, accents, spaces and punctuation ignored; the most used spelling); price free text ≤ 30 runes, a bare amount (« 12 », « 12,50 ») followed by « € »; genre free text ≤ 60 runes; a listening link is a ticket URL on a listening site (YouTube, youtu.be, SoundCloud, Bandcamp, open.spotify.com, Deezer, Apple Music) or, typed by a member only, a video site (Vimeo, Dailymotion, dai.ly), or their subdomains, `http` upgraded to `https`, kept per artist of the line-up, matched ignoring case, in its order and spelling, dropped once its artist leaves the line-up; description ≤ 2000 runes, line feeds kept (blank-line runs folded into one).
- A message to the operator and its answer go through the same rules as a description (`validate.Paragraphs`), but the characters those refuse are dropped: an emoji may hold some, and a report is not to be lost over it.
- Prefill of price and description: schema.org `offers` give a euro range (« 29–32 € », currency inherited, absent = euros, 0 and ≥ 10,000 skipped); every JSON-LD text gets HTML entities decoded (WordPress encodes them); the event's `description` gets other blanks (tabs, braille blank) turned into spaces and invisible characters stripped (the form would reject the whole text; a site rule's description too) and words glued by stripped markup separated (« SNIPERGroupe », « énergie.KENZ », a heading repeated by its paragraph « LémanLéman »; « LiveUne » stays, as « OurHome » or « McCartney » would); one longer than 2000 runes is cut at a line or sentence end, else between words, in its second half (else at the limit) with « … ». JSON-LD `genre`, a string or an array, is joined with « , » (blank and repeated items dropped). Open Graph descriptions are never used (Retour de Scène serves its menu there); Retour de Scène's rule reads the price and artist blocks between « Billetterie » and « Lieu ». La Belle Électrique's venue page gives its artist blocks between « Billetterie » (after the date) and « Où ? », without photo credits or social links (none without « Où ? »), which its billetterie's description replaces after the hop; once sold out (« COMPLET • » title: « Complet »), it links Reelax instead of its billetterie, kept as the ticket link (the venue's `Ticketing` allows it for the sync).
- Writes use `_txlock=immediate` and `busy_timeout`; status writes are upserts (idempotent). `synchronous(NORMAL)` may lose the last commits on power loss: accepted.

## Routes

All under `/g/{secret}` (written `…`) but `/healthz`, `/static`, `/c`, push's `/sw.js` and `/n`, and the operator's `/status`; unknown secret → 404. Every POST: `CrossOriginProtection`, then 303 (Post/Redirect/Get) — htmx requests get a fragment instead where noted.

| Method | Path | Role | Response |
|---|---|---|---|
| GET | `/healthz` | DB ping | text |
| GET | `/catalog`, `/catalog/error` | demo only (`serve-demo`): the named values and components; the 500 page, for `verify-ui` | page |
| GET | `/static/{name}` | hashed static file | file |
| GET | `/` | « Tes groupes »: the account's groups (slice 42, 43) | page (`private, no-cache`, varies on `Cookie`); 303 to the only one; the 404 page without any |
| GET | `/status` | « État du service », for the operator's account only; where alerts lead (slice 48) | page (`no-store`, varies on `Cookie`); for any other browser, exactly the unknown path's 404 |
| POST | `/status/test` | ask `notify` for a test alert, the operator's account only (slice 50) | 303 to `/status`; for any other browser, exactly an unknown path's POST (405) |
| POST | `/status/feedback/{id}` | answer a member's message: `state`, `answer`; the operator's account only (slice 60) | 303 to `/status#messages`; 422 page; 404 if its author deleted it; for any other browser, as `/status/test` |
| GET | `…` | invitation (no identity, optional `next`; the group link's preview) or « Notre liste »; `?genre=<key>` on any view, `?past=all` every past concert, `?added=<id>` / `?restored=<id>` / `?deleted=<id>` banner on any view, `?account=new` the account banner on any member page; the former `?mine=1` and `?affiche=1` (`&salle=`, `&nouveau=`) redirect to their paths, every other parameter kept ([ADR 0016](decisions/0016-url-conventions.md)) | page; 301 (`private, no-cache`) for a former query |
| GET | `…/mine` | invitation (`next` `/mine`) or « Mes sorties »: concerts I answered; same parameters | page |
| GET | `…/listings` | invitation (`next` `/listings`) or « À l'affiche »: upcoming imports and the list; `?venue=<key>`, `?new=1`, `?genre=<key>`, banners | page |
| POST | `…/join` | `pick` (a tapped name) renders its confirmation (200; a claimed one 422), which sends `member_id`; claim a free `member_id` or create `name`, for the browser's account (a new one, with this device, without); `…/me`, the picker's, still accepted | 303 `next` (a concert, edit or add-form path, `/news`, `/mine`, `/listings` or `/search`) or `…`, with `?account=new` when the account is new; 422 invitation (claimed name, invalid, group full) |
| POST | `…/join/code` | a device `code` from another device of an account in this group: this browser becomes its device (leaving its own account) | 303 `next` or `…`; 422 invitation; 429 while code entry is closed |
| GET | `…/settings` | « Réglages »; `?agenda=new` its « Mon agenda » banner | page |
| GET | `…/search` | « Chercher une sortie »: `?q=` in names and venues (slice 58) | page; htmx swaps its results and status (`hx-select`) |
| GET | `…/help` | « Comment ça marche »: each feature with my state (slice 57) | page |
| GET | `…/feedback` | « Une idée, un bug ? »: the form and my messages; `?from=` and `?concert=` say where one comes from (slice 60) | page |
| POST | `…/feedback` | send a message: `kind`, `body`, the context | 303 `…/feedback?sent=1`; 422 form |
| POST | `…/feedback/{id}/delete` | delete my unanswered message | 303 `…/feedback?deleted=1`, `…/feedback` if it was answered or is not mine |
| POST | `…/tips/{tip}` | end a tip (slice 61): followed, or closed with `close` (`back`, `genre`: the view) | 303 to its feature, or the view; htmx `close`: empty 200; 404 for an unknown tip |
| GET | `…/device` | the former « Cet appareil », before slice 56 | 301 `…/settings`, query kept (before `requireMe`) |
| POST | `…/device/code` | a new code for adding a device, replacing the live one | page, `no-store` |
| GET | `…/device/sign-out` | the sign-out's confirmation, with the last-device warning | page |
| POST | `…/device/sign-out` | delete this device (its push rows go with it), expire `account` | 303 `…` (the invitation) |
| GET | `…/news` | « Quoi de neuf »: « Bientôt », « Cette semaine » | page; `?agenda=…` (before slice 56): 303 `…/settings?agenda=…#agenda` |
| POST | `…/agenda` | create my calendar feed, or replace its address | 303 `…/settings#agenda`, `…/settings?agenda=new#agenda` once replaced |
| POST | `…/logout` | « Ce n'est pas moi », before slice 43 (stale tabs): deletes nothing | 303 `…/settings` |
| GET | `…/concerts/new` | add form; `?url=` pre-fills from the ticket page, else `?artist=` fills « Quoi » | page; htmx swaps the form (`hx-select`) |
| POST | `…/concerts` | create; `anyway=1` skips the duplicate check | 303 `…?added=<id>#c<id>`; 422 form (invalid or duplicate); 422 if the group is full |
| GET | `…/concerts/{id}` | old and internal concert URL; sets the group cookie | 303 `/c/<token>`, query kept |
| GET | `…/concerts/{id}/edit` | edit form | page |
| POST | `…/concerts/{id}/refresh` | « Relire la billetterie »: fills the posted form's empty fields and offers the differing ones from the ticket link's page (the hop included), for every concert; `use=<field>` takes the offered value posted back as `source_<field>`, reading nothing; saves nothing | form page (200, as htmx swaps no 4xx) |
| POST | `…/concerts/{id}/genre` | add the missing `genre` alone (validated alone), recording a revision | 303 `…/concerts/{id}?saved=<rev>`; 303 `…/concerts/{id}` (no banner) if it already has one; 422 page if empty or too long |
| POST | `…/concerts/{id}` | update, recording a revision | 303 `…/concerts/{id}?saved=<rev>`; 422 form; 422 if the group is full |
| POST | `…/concerts/{id}/rating` | set my `rating` of a past concert I answered « J'y vais » (empty clears); `back` = `list`, `mine`, `concert` or `search` (with `q`) | htmx: status block fragment, also when refused (the reason in its note, focused: htmx swaps no 4xx); else 303 to `…?past=all#c<id>`, `…/mine?past=all#c<id>`, `…/search?q=<text>#c<id>` or the concert page; 422 a page if not rateable |
| GET | `…/concerts/{id}/history` | edits, newest first, with the fields each changed, then how the concert came | page |
| POST | `…/concerts/{id}/revisions/{rev}/revert` | go back to before that edit (an edit itself); before a genre-only one with no newer full edit, its genre alone | 303 `…/concerts/{id}?reverted=<rev>`; 422 if a value is no longer valid or the group is full |
| POST | `…/concerts/{id}/delete` | soft delete | 303 `…?deleted=<id>` |
| POST | `…/concerts/{id}/restore` | undo delete | 303 `…?restored=<id>#c<id>` (`…/listings?restored=<id>#c<id>` for an upcoming import nobody answered, plain `…` for a past one); 422 if the group is full |
| POST | `…/concerts/{id}/ticket` | set my `ticket` (`spare1`…`spare4`; empty clears) on an upcoming concert I answered « J'y vais » | htmx: status block fragment, always the concert page's (`back=concert`), also when refused (the reason in its note, focused); else 303 to the concert page; 422 a page if refused |
| POST | `…/concerts/{id}/status` | set `status` (empty clears); `back` = `list`, `mine`, `concert`, `listings` (`affiche`, its former name, still accepted), `search` or `news`; `venue` (or `salle`) under `listings`, `q` under `search` | htmx: status block fragment, with the status region out of band (« Retiré de la liste du groupe, toujours à l'affiche. » in the block and the region when clearing the last answer of an upcoming import from the list); else 303 to `…#c<id>`, `…/mine#c<id>`, `…/listings[?venue=<key>]#c<id>` for `listings`, `…/news#soon-title` for `news`, `…/search?q=<text>#c<id>` for `search`, `…/listings#c<id>` (on clearing the last answer of an upcoming import from the list; `…` or `…/mine` for a past one) or the concert page |
| GET | `/c/{token}` | concert page with the group cookie (`?saved`, `?reverted` banners), else public card | page; 404 page |
| GET | `/c/{token}/agenda.ics` | one-event calendar, public | `text/calendar` |
| GET | `/agenda/{token}/concerts.ics` | a member's calendar feed, for their calendar provider; unknown or replaced token: the 404 page | `text/calendar`, `inline`, `no-store` |
| GET | `…/manifest.webmanifest` | the group's web app manifest (`id` `/g/<group id>`, `start_url` the group link, `scope` `/`) | `application/manifest+json`, `no-store` |
| POST | `…/push` | subscribe this browser (`endpoint`, `p256dh`, `auth`) for my members here and in every group of my account whose cookie it holds, all or nothing; moves it from another member; `refresh=1` (each load): this group only, where this device already subscribed | JSON `{"message": …}` (the groups subscribed, those without a link here); refresh: 204, 404 not subscribed; 400 invalid; 422 past 10 per member, naming the group |
| POST | `…/push/delete` | delete `endpoint`'s rows of this device and of the account, in every group | JSON `{"message": …}`, what to say |
| POST | `…/push/kinds` | my notification kinds (`kind`, repeated: `added`, `activity`, `affiche`, `digest`; `todo` added but under `none`; before slice 53's `answers`, `joins` read as `activity`, `reminders`, `tickets`, `after`, `night` ignored) at `scope`: `account` (followed here), `group` (this group's own) or `none`; without `scope`, where my kinds come from | htmx: 204; else 303 `…/settings#push`; 400 unknown kind or scope |
| GET | `/sw.js` | service worker (not hashed: its URL must stay) | JS, `no-cache` |
| GET | `/n/{group}`, `/n/{group}/listings`, `/n/{group}/news`, `/n/{group}/feedback` | a notification's group link: the group cookie gives the secret (operator alerts shown before slice 48 too) | 303 to the same view under `/g/<secret>`, `/listings` keeping only `?new=1` (a notification of new imports only; `/news`: several events); `/n/{group}?deleted=<id>` keeping it (a deletion's notification, to the banner); the former `/n/{group}?affiche=1&nouveau=1` and `?news` straight to `…/listings?new=1` and `…/news`; 404 page |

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
- **Delete and undo**: delete sets `deleted_at`; the main page banner offers « Annuler la suppression » (POST restore), naming who deleted it when not me (« Tom a supprimé Pomme. », from a deletion's notification). Deleted concerts are hidden everywhere; their pages, edits and status writes 404 (stale tab); statuses kept for undo, until the row cap purges them (Data model).
- **Deleted member**: their statuses, ratings and tickets go (cascade); their concerts stay, shown without « ajoutée par ».
- **Ticket URL**: only `http`/`https`; rendered with `rel="noopener noreferrer"`.
- **Edit history**: going back to a revision is an ordinary edit with its values, so it is recorded and can be undone; they go through today's validation first (a value accepted then but refused now → 422, nothing written). Concurrent edits: last write wins, each recorded. A deleted member's edits stay, as « Ancien membre ». The history page is readable without identity (like the concert page), its buttons are not.
- **Ratings**: changing or clearing one's status drops one's rating (`SetStatus`); « J'y vais » posted again keeps it. A rated concert whose date moves to the future (an edit, or the sync updating an import) keeps the rating stored but hidden, shown again if the date returns to the past. A refused rating without JS is a 422 page with « ← Notre liste ».
- **Tickets**: a change of answer other than « J'y vais » drops one's spare places (under htmx, with the note « Places en trop retirées. »); so does clearing the answer. A concert moved to the past keeps its tickets stored but hidden, shown again if the date returns to the future. Clearing an absent ticket is not an error. A refused ticket without JS is a 422 page.
- **Double submit**: status, rating and ticket writes are idempotent (the form sends the target state, not a toggle); a second create asks first, as for any duplicate concert.
- **Duplicate concert** (add only): a live concert of the group with the same date and artist (case ignored, as member names) re-renders the form with 422, fields kept, and a warning (framed, not the error style: nothing typed is wrong): « <artist>, <date>, est déjà dans la liste (<venue>, ajoutée par X). Voir cette sortie », focus on that link; « Ajouter quand même » (`anyway=1`) comes after « Enregistrer », which stays the button Enter submits. Against an upcoming import nobody answered: « <artist>, <date>, est à l'affiche (annoncée par <Source>) : réponds-y et cette sortie rejoindra notre liste, pas besoin de l'ajouter. Voir cette sortie », without « Ajouter quand même » or « Enregistrer » (it would only warn again); a past one is in no view, so it gets the plain warning. A warning, not a constraint: an artist may play twice a day, and two concurrent adds both pass. An edit is not checked.
- **Venue imports**: a deleted import stays a tombstone and never comes back; a member's edit (even reverted) makes the row the members', no longer updated by the sync but for the venue's notice, whose own updates leave no revision (the history may show only « Annoncé par <salle> » while the venue moved the date). An edit changing the genre alone on a row never otherwise edited (« genre only », slice 28) does not: the sync still updates the other fields and keeps the member's genre over the venue's (the venue's again once emptied); unfollowing deletes such a row if unanswered, and following again re-imports it without that genre. An event cancelled, postponed or gone stays until a member deletes it, tagged so ([ADR 0021](decisions/0021-venue-notices.md)); one added by hand gets no tag. Answering adds an import to « Notre liste », where it stays while answered, past included; it stays « À l'affiche » while upcoming; clearing its last answer takes it out of the list (htmx: « Retiré de la liste du groupe, toujours à l'affiche. » in its status block); editing does not. A past unanswered import shows nowhere. One concert spelled differently by two sources gives two rows, deleted by hand.

## Prefill and venue imports

- **Prefill** (`internal/prefill`), manual entry on failure, the common path: most French ticketing sites block plain clients (401/403/429 or a challenge).
  - Sources, in order: the page's JSON-LD event, wherever nested; meta tags and `<title>` for the artist, never a date; for venue pages without an event (L'ilyade, La Source, Retour de Scène, La Belle Électrique, L'Ampérage, Austra Rocks, RPO when its show has one date) and AgendaTrad's event pages, a rule per host on the visible text, run only when JSON-LD gave no date and filling only empty fields; a site rule's artist comes after JSON-LD's, before the title's. Per field: comments in `parse.go` and `sites.go`, fixtures in `testdata/`.
  - Never requested, kept as links (`prefill.Unreadable`: Shotgun, HelloAsso; a JS challenge on every host, and no browser User-Agent, challenge solving or proxy, whatever `robots.txt` allows, [ADR 0012](decisions/0012-shotgun-events.md)). Pasted: « Cette billetterie ne laisse pas lire ses pages : essaie la page de la sortie sur le site de la salle, ou remplis à la main. », checked before the limiter; named by a page (a venue's, AgendaTrad's), the pasted page stays the ticket link, so « Relire la billetterie » can read it again (the sync still keeps it, unread).
  - One hop: a venue page naming its billetterie (La Belle Électrique, La Source) has it read too (`prefill.Hop`: the billetterie wins field by field, but for the artist, hall and address of a concert at La Face B; the page fills its gaps), its link replacing the pasted one with « Lien de billetterie trouvé sur cette page »; AgendaTrad's « Billetterie: » link replaces it the same way, unread, unless never read (HelloAsso, Shotgun, Reelax). A merged result dated otherwise than the page falls back to the page's alone; a failed hop leaves the page as the link.
  - Fetched values lose invisible characters (other blanks become spaces), then go through `validate.Lenient`, the sync's rule too: an artist, venue, address or genre too long is cut with « … », the description cut at a sentence, any other invalid value and an on-sale date after the concert dropped. « Complet » from schema.org `offers.availability`, unknown when the page does not tell, nor when La Belle Électrique's or La Source's billetterie says `InStock`: it does so even once sold out; its API is asked instead, one more request ([ADR 0020](decisions/0020-billetterie-sold-out-api.md)). Dates without year: `prefill.FrenchDateNear`, weekday never checked (venues get it wrong). The member sees one generic message, never the error.
  - `GET …/concerts/new?url=`: a GET form of its own above the main one (Enter in the main form saves); htmx swaps `<main>` and pushes the URL; the outcome is tied to the focused field, « Lecture de la page… » in a live region present before the request.
  - « Relire la billetterie » (edit form, every concert, imports included): reads the ticket link's page the same way, fills the empty fields as typed (`formaction`, `formnovalidate`), and offers each differing one (« La billetterie indique : <value> », « Utiliser » posting `use=<field>` with the offered values as `source_<field>`: nothing read again); never the description or an empty value; nothing saved before « Enregistrer ».
  - Listening links: `<a href>` and players (`<iframe>`, YouTube `/embed/` turned into its video's page, tarteaucitron's `youtube_player`) on a listening site, never a video site (a venue's reel would replace a concert's link at the next sync), the venue's site only for the sync. A link goes to the artist a path segment (or Bandcamp subdomain) names, folded: equal, containing the name (4 characters or more), or within it (5 or more, site words such as `watch` excepted); a single artist left without one takes the first player, never a plain link, which may be the site's own channel.
- **Venue imports** (`internal/agenda`, [ADR 0011](decisions/0011-venue-imports.md)): compiled-in venues (MC2, La Belle Électrique, L'ilyade, L'Ampérage, La Source, Austra Rocks, Retour de Scène, RPO), one parser each (fixtures in `testdata/`, rules in comments of `parse.go` and `parsers.go`), music events only, each with the venue's stable id (`source_id`). RPO, a promoter: its agenda's « Concerts » filter, towns of Grenoble-Alpes Métropole only; the town stands for the hall until the show's page is read, which gives each date of the tour its hall, time and price (`Venue.TownOnly`, `prefill.ParseDate`).
  - Each listing is cleaned (mentions and title parts that are no artist leave the title, « Complet » sets `sold_out`, « Annulé » and « Reporté » the notice), then goes through `validate.Lenient`: a refused value is dropped, never the event, unless the artist, date or id is missing.
  - Sync: followed venues only, halls before promoters (the hall's copy wins), each read within its own deadline then applied at once, so a slow or failing venue costs the others nothing; one transaction per group and venue (`created_by` NULL), nothing applied if the group stopped following the venue since the run began. Limits and deadlines: constants in `sync.go` and `venues.go`.
  - Per event: inserted unless the group has the same bill or ticket link that day from elsewhere, live (but one its venue cancelled or no longer announces) or deleted; a row the import owns (live, never edited; a genre-only edit is none) updated in place, told as a move when its date, time or hall changed, not when an empty time is filled nor a town replaced by its hall; imports stop at 400 upcoming concerts, 100 kept for members.
  - Event pages (La Belle Électrique, L'ilyade, La Source, Retour de Scène, L'Ampérage, Austra Rocks, RPO): each read once through `prefill`, the hop included, kept in `event_details`, filling what the listing lacks (the listing wins, its price too); a few per run, the rest waits (`event_pages_left`). A hop cut short (budget, the venue's deadline, 429/503) leaves the page unread for the next run; any other failure keeps it read. One read before its ticketing opened is not read again by the sync: « Relire la billetterie » covers the member who cares.
  - Addresses: an event at the venue's own hall takes its compiled address (`Venue.Address`), another hall the listing's or event page's; MC2's own halls are a list of slugs (`mc2Halls`); La Belle Électrique's second hall, La Face B, is a venue of its own (`prefill.FaceB`), for a pasted link too, whatever the billetterie says.
  - Fails (non-zero exit) when a venue failed, or its listing had no dated item (past ones count) or no valid upcoming one: its parser's breakage sign. Logs: venue key, host, group id, counts, never a URL or a concert's text; the data check after each run names concert ids ([operations](operations.md#venue-agendas)). Each venue read and the run itself update their source's state, which `notify` turns into the operator's alerts ([ADR 0018](decisions/0018-source-alerts-by-push.md)).
  - Genre-only edit (`concert_revisions.genre_only`): a member's genre on an import never otherwise edited does not freeze it (Edge cases); once a full revision exists every later one is full, so pruning never unfreezes a row.
- **One concert's `.ics`**: no METHOD (Outlook would see an invitation); UID `concert-<group>-<id>` (no host, RFC 7986); timed concerts in UTC with a 3 h end, date-only ones `VALUE=DATE` with an exclusive next-day end; LOCATION « venue, address »; TEXT escaping, folding at 75 octets on rune boundaries, CRLF; golden files; `attachment`, `private, no-store`. A venue's notice starts the title (« Annulé · Pomme »), in the feed, Google's form, « Partager » and link previews too; cancelled, it is free time without a ticket link. The feed: [ADR 0015](decisions/0015-calendar-feed.md).
- **Link previews** (WhatsApp, Signal, iMessage, Telegram…): the previewer never has the account cookie, so it gets the invitation for a group link and the public card for a concert link. `og:title`, `og:description` (never a member name), `og:url` from `CONCERTS_BASE_URL`, `og:site_name`, `twitter:card`, in partial `ogCommon`; one static `og:image` (1200×630, the stub in the central square WhatsApp's thumbnail keeps) and a 180×180 `apple-touch-icon`. Never a disallow-all `robots.txt`; a preview travels with the message, so a change never reaches links already sent.
- **Answers**: every POST states the target state (the pressed button posts an empty one), so a double tap is harmless; a tap while the previous answer is still sending waits for it, then goes with its own value (`push.js`): the last tap wins on screen and on the server. Buttons keep stable ids and stay enabled, so focus survives the swap.

## Slices

One slice per branch, fast-forwarded when it is one commit, else merged with `--no-ff`. 0–11 shipped as v1. Why each was built as it is (mockups picked, options dropped, out of scope): its commits, and its full entry in this file up to `git show a1790a5:docs/design.md`.

0. Skeleton: groups, `new-group`, `/g/<secret>`, `/healthz`.
1. **Members and identity**, and the operator's CLI (one command table, also the usage text).
2. **Concerts**: add, edit, soft delete with undo, « ajouté par ».
3. **Statuses**: « Ça m'intéresse », « J'y vais » (« J'ai mon billet » merged into it, migration 0007).
4. **Single main screen**: upcoming by month, « Mes sorties », « Passées ».
5. **Prefill from a ticketing URL**.
6. **One concert's `.ics`**.
7. **Link previews**.
8. **Desktop layout** from 48 rem.
9. **Edit history**, reversible.
10. **Public concert link** ([ADR 0009](decisions/0009-public-concert-link.md)).
11. **Lighter concert page**; « Partager » ([ADR 0010](decisions/0010-share-sheet.md)).
12. **Venue agenda import** ([ADR 0011](decisions/0011-venue-imports.md)).
13. **Other groups** listed on a group's page.
14. **Ratings** of past concerts (four since slice 16).
15. **À l'affiche kept, past answers**: « J'y étais ».
16. **Four ratings**, love to hate (migration 0016).
17. **Tickets**: spare places.
18. **Listening links** per artist.
19. **Lighter cards**: answers in a strip.
20. **Shotgun events through the venues' pages** ([ADR 0012](decisions/0012-shotgun-events.md)).
21. **À l'affiche, every concert**; « Tous » becomes « Notre liste ».
22. **Web Push** ([ADR 0013](decisions/0013-web-push.md)).
23. **Quoi de neuf**.
24. **Spare places notified**.
25. **No more « Je cherche un billet »** (unused; migration 0023).
26. **Notifications at night, by choice**.
27. **Members listed for the operator**: `list-members`, `members.seen_on` (no time, count or device; never shown to members). `members.news_seen_at` is an event's time, not a visit's, yet in an active group close to when the member last opened « Quoi de neuf »: operator only (the database), never shown to other members, not in `list-members`.
28. **Members add a missing genre**, without freezing an import.
29. **List redesign**: genre-coloured stub, member discs, two-half answers.
30. **« Annoncé par » as a selector** (`.picker`).
31. **Concert facts and sold out** (`.facts-list`).
32. **The add form folds its optional fields**.
33. **« Quoi de neuf » per concert** (`.panel`).
34. **History as blocks with a diff** (`.diff`).
35. **The picker shows each member's colour**.
36. **Error pages**.
37. **Calendar feed** ([ADR 0015](decisions/0015-calendar-feed.md)).
38. **Other kinds of outings**: members' own genres as kinds; members read « sortie », never « concert » (`checkWording`); the app is « Sorties ».
39. **Ratings and notifications**: the ask « Alors, Pomme hier ? », kinds `joins` and `after`, the offer after « J'y vais » (`scripts/later-figures` measures the rating rate).
40. **Venue data**: compiled addresses, MC2's halls, unglued descriptions, the data check.
41. **Short English URLs** ([ADR 0016](decisions/0016-url-conventions.md)).
42. **Groups on the site's root**.
43. **Accounts** ([ADR 0017](decisions/0017-accounts-bound-to-the-browser.md)).
44. **Group pages by id**, planned: [plan](plans/accounts.md).
45. **A tapped name is confirmed**.
46. **Source alerts** by push to the operator ([ADR 0018](decisions/0018-source-alerts-by-push.md)).
48. **Backup alerts and the operator's status page**: the nightly backup as a source (`nightly-backup`), alerts opening `/status` ([ADR 0018](decisions/0018-source-alerts-by-push.md)).
49. **The operator's CLI**: snapshots before every command losing data, taken by the binary (`CONCERTS_SNAPSHOT_DIR`); one command's usage and exit 2 on a wrong call, `concerts: <why>` and exit 1 on a refusal; `find-member`, `list-accounts`.
50. **A test alert and refused alerts on `/status`**: the test through `notify`, its last attempt recorded ([ADR 0018](decisions/0018-source-alerts-by-push.md)).
51. **A link for every outing, worded by its genre**: « Écouter », « Bande-annonce » or « Voir un extrait » by family, a « Cinéma » family and fill, Vimeo and Dailymotion for members' links.
52. **Notifications per device and per account**: one « Activer » per device for every group of the account, « Désactiver » per device, the kinds set once per account and overridable per group (migration 0034).
53. **Notifications « À faire » and « Pour info »**: what asks to act always sent, the news as 3 checkboxes at once or in a 10:00 « Résumé », changes and deletions of my outings told, no quiet hours ([ADR 0019](decisions/0019-notifications-act-or-inform.md), migration 0035).
54. **What `/status` misses**: the sync's and backup's last good run, members' notifications (migration 0036), the server's errors since it started and the running version.
55. **Tab bar**: the views as tabs at the bottom (in the header from 48 rem), « + » and the gear in the header, the member's name moved to « Cet appareil ».
56. **Réglages**: « Cet appareil » becomes « Réglages » (`/settings`), gathering the notifications and « Mon agenda » (from « Quoi de neuf »), the devices and the group's members; `/device`, `/logout` and `/news?agenda` lead there.
57. **Comment ça marche** (`/help`): one panel per feature with the member's own state and links to where it is done, linked from « Réglages », the footer, the account banner and the empty « Mes sorties »; `TestHelpLinks` keeps its links and labels true.
58. **Chercher une sortie** (`/search`): by name or venue across the views, from the header's magnifier; nothing found leads to the add form, filled.
59. **Même jour**: an outing's card and page name my other outings that day, across my groups.
60. **Une idée, un bug ?** (`/feedback`): a member's message in one sentence, its context attached, told to the operator, who answers on `/status`; the author sees the answer ([ADR 0022](decisions/0022-reports-in-the-app.md), migration 0038).
61. **Welcome and tips**: the invitation says what the app is for, the account banner leads with answering an outing, the offer after « J'y vais » tells an iPhone outside the installed app how to get reminders, and a tip at a time atop the lists leads to a feature not used yet (`/tips`, migration 0041).
62. **Shorter help**: « Comment ça marche » opens with a table of contents and « Les écrans », which tells « Notre liste » from « À l'affiche »; each panel cut to two sentences.
63. **Venue's notices**: an import cancelled, postponed or no longer announced says so, and the first two are told to those who answered.

Also in v1: `make install`, `make deploy`, `make rollback` ([operations.md](operations.md)).

Planned: concert visuals ([plan](plans/concert-media.md)). Ideas not scheduled: [later.md](later.md).
