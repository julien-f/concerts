# Navigation and help: plan

Branch: `tab-bar` (this plan), then `settings` and `help`.

Three slices, one branch each, merged in order with `--no-ff`: `tab-bar`, `settings`, `help` (take the next free slice numbers, 55–57 when written). Each merge drops its slice's section; the last merge deletes this file. What lasts goes into `docs/design.md` (Screens, Slices) and, for the URL, ADR 0016's list.

## Need

The owner wants a « real app »: thought-out navigation and a page explaining the features (asked 2026-12-22, [later.md](../later.md#navigation-and-a--comment-ça-marche--page)). Today:
- the three views read as filters (a segmented control in `group.html`); every other page is left only by a « ← » link, and the iPhone home-screen app has no back button;
- notifications and « Mon agenda » sit at the bottom of « Quoi de neuf » behind an unlabelled bell; devices only by tapping one's own name; no members list; « + Ajouter une sortie » fixed on two views, inline on « À l'affiche »;
- nothing explains the features; 5 of 20 members have notifications, 1 calendar feed, about a third of past outings rated (2026-12-22).

Criteria: a member finds each feature unprompted; few taps for the frequent jobs (see what's coming, answer, add); server-rendered HTML and CSS, no new JS beyond what exists; works in the installed app on iPhone and Android.

Chosen (mockup board « A · Onglets en bas », `shots/mockup/Nav-A-onglets.dc.html.png`, owner 2026-12-22): a fixed bottom tab bar on every member page (Liste, À l'affiche, Mes sorties, Nouveautés), a header with the group name, « + » and a gear « Réglages »; a Réglages page gathering settings; a « Comment ça marche » page that doubles as a checklist.

## Items

### Slice `tab-bar`: the bottom tab bar

1. **Tab bar in `layout.html`**, on every page with `.Me` and `.Base` (not the public `/c/{token}` card, not the join screen): `<nav class="tabbar" aria-label="Sections">` with four links, icon above label: « Liste » (`{{.Base}}`, `#i-list`, new), « À l'affiche » (`/listings`, `#i-calendar`), « Mes sorties » (`/mine`, `#i-going`), « Nouveautés » (`/news`, `#i-bell`, carrying the new-dot). The current one has `aria-current="page"`, from a `Tab` field the layout reads (`"list"`, `"listings"`, `"mine"`, `"news"`, empty on other pages). Proven by: a table test over `/`, `/listings`, `/mine`, `/news`, a concert page, `/concerts/new`, `/device`: one `.tabbar`, exactly one `aria-current` link on the four views and none elsewhere.
2. **« À l'affiche » tab shown as today's tab is** (`afficheLink`: a followed venue or upcoming imports). The layout needs it on every page: lift `Followed` into the group request when `inGroup` resolves it if that's one indexed query, else always show the tab (its page has an empty state). Proven by: the test of item 1 with a group following nothing and no imports (no tab) and one following a venue (tab).
3. **The new-dot moves** from the header bell to the « Nouveautés » tab: the `bell` block's `data-latest`/`data-seen`/`data-group`/`data-member` attributes go on that link, `push.js` (`document.querySelector(".bell")`) targets it, and the crossed-out bell for notifications off is dropped (« Réglages » shows that state from slice `settings`; until then « Quoi de neuf » does, as today). Proven by: the existing dot tests updated; `make verify-ui`'s push-offer check adjusted to the new selector.
4. **Header**: group name (and « Autres groupes ») left; right a « + » link to `/concerts/new` (`aria-label="Ajouter une sortie"`, 44 px, accent fill) and a gear link to `/device` (`aria-label="Réglages"`, `#i-settings`, new). The member's name leaves the header. The welcome banner's « touche ton nom en haut » becomes « touche Réglages (la roue en haut) ». Proven by: HTTP test of both links and their labels on the group page and a concert page; `checkWording` passes.
5. **Removed**: `group.html`'s `nav.tabs` and `.add-bar`, their CSS if nothing else uses it (`/catalog` included), the « ← Notre liste » back links of `/news` and `/device` (they are top-level now). Back links stay on the concert, form, history and sign-out pages, `back.js` unchanged. Proven by: `grep` for the removed classes; `make verify-ui` with no new violation.
6. **CSS**: a `/* Component: .tabbar */` section: `position: fixed; inset: auto 0 0`, `padding-bottom: env(safe-area-inset-bottom)`, surface and border from `:root`, no `backdrop-filter`; `main` gets bottom padding equal to the bar so the last card and the answer strips of « À l'affiche » are reachable; from 48 rem the bar stays at the bottom, its links centred in `main`'s width. A sample on `/catalog`. Proven by: `TestStyleLiterals`; `make shots-diff`; `make measure-scroll PAGE=listings` against main (a fixed bar repaints on scroll).
7. **Weight**: the group page's weight under its budget in `make verify-ui` (two new icons, one nav). Proven by: its output before and after, in the merge body.
8. **Docs**: `docs/design.md` Screens (the main-screen and « À l'affiche » boxes) and the slice line. Proven by: `grep -n 'Ajouter une sortie\]\|tabbar' docs/design.md` matches the new boxes, no box shows the old segmented control.

### Slice `settings`: « Réglages »

9. **Path**: the page becomes « Réglages » at `/g/{secret}/settings`; `GET /device` answers 301 to it (ADR 0016: a published URL is redirected); `/device/code`, `/device/sign-out` and their POSTs keep their paths. The gear links there. Proven by: HTTP tests of the 301 (query kept) and of the page's title.
10. **Sections, in order**: « Notifications » (the `#push` section moved whole from `news.html`, `push.js` unchanged since it looks it up by id), « Mon agenda » (moved whole, `#agenda` kept), « Appareils » (today's device content), « Membres du groupe » (every live member, disc and name, mine marked « (toi) »; the store already lists them for the join screen), « Alertes du service » for the operator, then « Se déconnecter ». Proven by: HTTP test of the headings in order; members test excludes deleted members.
11. **Links that pointed at `/news#agenda`** (`feed.go:96`, `concerts.go:408`) and the push offer's wording « Activer est sous tes réponses… » checked against the new place: they now go to `/settings#agenda`, `/settings#push`. Proven by: the feed and concert tests' expected targets updated.
12. **« Nouveautés »** keeps only « Bientôt » and « Cette semaine ». Proven by: HTTP test that `/news` has no `#push` or `#agenda`.
13. **Docs**: design.md Screens (« Cet appareil » box becomes « Réglages »), Routes, slice line; ADR 0016's list gains `/settings`. Proven by: `grep -n '/device\b' docs/design.md docs/decisions/0016-url-conventions.md` shows it only as the redirect.

### Slice `help`: « Comment ça marche »

14. **Page** `/g/{secret}/help` (`help.html`), linked from Réglages (« Aide »), the footer (« Comment ça marche »), the welcome banner and the empty « Mes sorties ». One short section per feature, each ending with a link to where it is done and the member's own state: Installer l'appli (iPhone and Android steps; « déjà installée » shown by `@media (display-mode: standalone)`, no JS), Répondre (my answers count), Être prévenu (this device subscribed or not, from the stored subscriptions), Mon agenda (a feed or not), Places en trop, Donner son avis (my unrated past « J'y vais »), Ajouter une sortie (pasting a ticketing link), Partager, Autres appareils (my device count). Counts come from existing store queries; no new table. Proven by: HTTP test with a member in each state (subscribed or not, feed or not, unrated outings) checking each line.
15. **Kept true**: the page links to the real controls rather than copying them; `TestHelpLinks` follows every `href` on the page through the test server (200 or a redirect within the group) and checks every « … » quoted label also appears in another template. Proven by: the test, seen failing on a renamed button.
16. **verify-ui** gets the page. Docs: design.md Screens and slice line; later.md's entry trimmed to what's left (the WhatsApp message, the figures to compare a month after deploy with `scripts/later-figures`). Proven by: `make verify-ui` lists the help screen with no violation.

## Dropped

- Board B (raised central « + »): easiest to reach, but 5 tight slots (12 px labels) and the circle covers content.
- Board C (labelled buttons in the header, top tabs kept): the header wraps to two lines with the group's name, the list starts lower, and detail pages still have no navigation.
- A help page alone: settings would stay hidden in « Quoi de neuf ».
- A first-run tour: client JS, and every member is already onboarded.
- Forms embedded in the help page: a second copy of each control to keep in step; links to the real ones instead.
- Waiting for slice 44: templates build links from `.Base`, so the new URLs don't touch this work.

## Open questions

- Desktop (≥ 48 rem): bottom bar as planned, or the tabs in the header row?
- An « Ajouter à l'écran d'accueil » hint on the main screen outside the installed app: needs a dismissal (localStorage, new JS), so left to the help page for now.
