# Navigation and help: plan

Branch: `settings` next (slice `tab-bar` merged 2026-12-22), then `help`.

Three slices, one branch each, merged in order with `--no-ff`: `tab-bar`, `settings`, `help` (take the next free slice numbers, 55–57 when written). Each merge drops its slice's section; the last merge deletes this file. What lasts goes into `docs/design.md` (Screens, Routes, Slices) and, for the URL, ADR 0016's list. Reviewed by front-end (F), server (T) and members' (U) reviewers, round 1 (2026-12-22).

## Need

The owner wants a « real app »: thought-out navigation and a page explaining the features (asked 2026-12-22, [later.md](../later.md#navigation-and-a--comment-ça-marche--page)). Today:
- the three views read as filters (a segmented control in `group.html`); every other page is left only by a « ← » link, and the iPhone home-screen app has no back button;
- notifications and « Mon agenda » sit at the bottom of « Quoi de neuf » behind an unlabelled bell; devices only by tapping one's own name; no members list; « + Ajouter une sortie » fixed on two views, inline on « À l'affiche »;
- nothing explains the features; 5 of 20 members have notifications, 1 calendar feed, about a third of past outings rated (2026-12-22).

Criteria: a member finds each feature unprompted; few taps for the frequent jobs (see what's coming, answer, add); server-rendered HTML and CSS, no new JS beyond what exists; works in the installed app on iPhone and Android.

Chosen (mockup board « A · Onglets en bas », `shots/mockup/Nav-A-onglets.dc.html.png`, owner 2026-12-22): a fixed bottom tab bar on member pages (Notre liste, À l'affiche, Mes sorties, Quoi de neuf), a header with the group name, « + » and a gear « Réglages »; a Réglages page gathering settings; a « Comment ça marche » page that doubles as a checklist. The mockup's labels « Liste » and « Nouveautés » are replaced by the names members know (U1, F3: « Nouveautés des salles suivies » is already a notification kind). After `tab-bar` is deployed, the owner tells the group once on WhatsApp that their name moved into the gear (U).

## Items

### Slice `settings`: « Réglages »

9. **Path**: the page becomes « Réglages » at `/g/{secret}/settings`; `GET /device` answers 301 to it before `requireMe`, query kept (a visitor then lands on the invitation, T5); `/device/code`, `/device/sign-out` and their POSTs keep their paths; `POST /logout` (web.go:205, rendering `s.device`) answers 303 to `/settings`. The gear links there. Proven by: HTTP tests of the 301 for a member and a visitor, query kept; the logout POST's 303; the page's title.
10. **Sections, in order**: « tu es <nom> » first (U2); « Notifications » (the `#push` section moved whole from `news.html`, push.js unchanged since it finds it by id); « Mon agenda » (moved whole, `#agenda` kept); « Appareils » (today's device content); « Membres du groupe » (every member, disc and name, mine marked « (toi) »; the query the join screen uses); « Alertes du service » for the operator only; « Se déconnecter ». Proven by: HTTP test of the headings in order for a member and for the operator (alerts only there); members listed with an unclaimed member (`account_id` 0, members.go:58) and in a one-member group (T7).
11. **Links that pointed at `/news#agenda`** (`feed.go:96,98`, `concerts.go:408`) go to `/settings#agenda` and `/settings?agenda=new#agenda`; the push offer's wording (partials.html:67) checked against the section's new place. Proven by: the feed and concert tests' expected targets updated.
12. **« Quoi de neuf »** keeps only « Bientôt » and « Cette semaine ». `/news?agenda=…` (an old tab after creating a feed) answers 303 to `/settings` with the same query and `#agenda` (U6; a bare `#agenda` never reaches the server, accepted). Proven by: HTTP test that `/news` has no `#push` or `#agenda`, and of the redirect.
13. **Docs**: design.md Screens (« Cet appareil » box becomes « Réglages »), Routes, slice line; ADR 0016's list gains `/settings`. Proven by: `grep -n '/device\b' docs/design.md docs/decisions/0016-url-conventions.md` shows it only as the redirect.

### Slice `help`: « Comment ça marche »

14. **Page** `/g/{secret}/help` (`help.html`), linked from Réglages (« Aide »), the footer (« Comment ça marche »), the welcome banner (« Installer l'appli », U) and the empty « Mes sorties ». One short section per feature, each ending with a link to where it is done and the member's own state:
    - Installer l'appli: iPhone (Safari, Partager, « Sur l'écran d'accueil ») and Android (« menu du navigateur », « Installer » or « Ajouter à l'écran d'accueil »), no menu glyphs (U7); « Tu lis ceci dans le navigateur » shown only under `@media (display-mode: browser)`, since a browser window can't tell whether the app is installed elsewhere (U7); on iPhone, notifications need the installed app, so this section comes first.
    - Répondre (my answers count), with who sees what: answers are seen by the group, the agenda address is mine only (U7).
    - Être prévenu: « activées sur N appareils » or « pas encore », by a new store query counting the member's account's subscriptions for this group (`push_subscriptions` by `device_id`; the server can't tell which device is the one reading, T6).
    - Mon agenda (a feed or not), Places en trop, Donner son avis (my unrated past « J'y vais »), Ajouter une sortie (pasting a ticketing link, a labelled button), Partager, Autres appareils (my device count, stated, not ticked: one device is normal, U7).
    Proven by: HTTP test per state: subscribed on another device only, none; a feed or none; zero and two unrated outings; one and two devices.
15. **Kept true**: the page links to the real controls rather than copying them; `TestHelpLinks` follows every `href` on the page through the test server (200, or a redirect within the group) and checks every « … » quoted label also appears in another template. Proven by: the test, seen failing on a renamed button.
16. **verify-ui** gets the page. Docs: design.md Screens and slice line; later.md's entry trimmed to what's left (the WhatsApp message, the figures to compare a month after deploy with `scripts/later-figures`). Proven by: `make verify-ui` lists the help screen with no violation.

## Dropped

- Board B (raised central « + »): easiest to reach, but 5 tight slots (12 px labels) and the circle covers content.
- Board C (labelled buttons in the header, top tabs kept): the header wraps to two lines with the group's name, the list starts lower, and detail pages still have no navigation.
- A help page alone: settings would stay hidden in « Quoi de neuf ».
- A first-run tour: client JS, and every member is already onboarded.
- Forms embedded in the help page: a second copy of each control to keep in step; links to the real ones instead.
- Waiting for slice 44: templates build links from `.Base`, so the new URLs don't touch this work.
- The mockup's « Liste » and « Nouveautés » labels: new names for things members know, and « Nouveautés » clashes with a notification kind (U1, F3).
- The tab bar on forms: the Android keyboard lifts it over the field (U3); they keep « ← Annuler ».
- The new-dot on every page: needs `Latest` on every request, one more query per page for a cue the three views already give (U4).
- The bottom bar on wide screens too: a phone idiom on a desktop, costs height (owner's pick, 2026-12-22).
- A main-screen « Ajouter à l'écran d'accueil » hint: needs a dismissal (localStorage, new JS); the help page and the welcome banner's link cover it (all reviewers agreed).

## Open questions

None left.
