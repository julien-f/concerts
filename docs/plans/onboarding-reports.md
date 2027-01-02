# Getting started and reporting: plan

Three slices, one branch each, merged in order with `--no-ff` (one commit: fast-forward), one run without a new go-ahead between them: `feedback` (60), `welcome-tips` (61), `short-help` (62). This plan is committed on `onboarding-reports`; `feedback` starts from that branch. The last merge deletes this file; what lasts goes into a new ADR, `docs/design.md`, `docs/operations.md` and `docs/later.md`. Take the next free slice, migration and ADR numbers if these are taken.

## Need

Make the app easier to start with, discover and use, and get members to contribute: outings, answers, and bug reports or ideas that arrive with what is needed to act on them.

Criteria: it helps without getting in the way (no blocking overlay, one message at a time); it costs the member one sentence; it stays true when screens change; it is small to keep.

What a new member sees today (demo, 2027-01-02):
- The invitation never says what the app is for. The first screen's banner speaks of a reserved name and of devices, never of answering an outing (`layout.html`, `.Welcome`).
- « Comment ça marche » (slice 57) is complete but 10 panels long, with no table of contents, and linked mostly from the foot of pages.
- « Une idée, un bug ? » is a footer link to `CONTACT_URL`, under the whole list, and carries no context.

Production (2027-01-02, `scripts/prod-query`): 20 members in 3 groups; 5 with notifications, 1 calendar feed, 4 raters; outings added by hand by 7 members in November, 4 in December.

## Decisions (owner, 2027-01-02)

- **Guidance**: a short welcome, then contextual tips, one at a time, gone once closed or followed. Current members get the tips too. Tips ship now, without waiting for the figures planned a month after slices 55–57.
- **Reports**: a form in the app, stored, told to the operator by push and read on `/status`.
- **Follow-up**: the author alone sees their message, its state (« Reçu », « Fait », « Pas retenu ») and the operator's short answer, and is notified if they have notifications on. No other member sees it.
- **No image** for now: the app accepts no file today. Sign to revisit: reports the operator cannot understand without one.

Made without asking, cheap to undo:
- `CONTACT_URL` stays, as a second way on the form page, no longer in the footer.
- The concert page says that anyone can correct it (« Modifier ») rather than offering to report a wrong fact: fixing it takes as long as reporting it.
- An author can delete their message while it is unanswered (a name or private detail sent by mistake); the browser's details are erased once it is closed (« Fait », « Pas retenu »), as they only serve the diagnosis.
- A tip ends by itself after being shown on 5 different days, not 7 days after the first: a member who comes rarely still sees it.
- Tips are chosen by the server from what the member has already done, so a tip whose feature is used never shows, and no usage tracking is added.

## Items

Review ids: U members, S security and data, F web code.

### Slice 60: « Une idée, un bug ? » (branch `feedback`)

1. Migration and store (`internal/store/feedback.go`): table `feedback`: `id` (AUTOINCREMENT), `account_id` → accounts, `group_id` → groups `ON DELETE CASCADE`, `kind` (`bug`, `idea`), `body`, `route`, `concert_id` → concerts `ON DELETE SET NULL`, `error`, `user_agent`, `display`, `version`, `created_at`, `told_at` (operator notified), `state` (`new`, `done`, `declined`), `answer`, `answered_at`, `seen_at` (answer seen by the author).
    - « Unanswered » means `answered_at IS NULL` everywhere (caps, deletion, duplicates, telling the operator); every « Répondre » sets it, with a text or not (S10).
    - Caps: 10 unanswered messages per account, 50 per group, else `ErrLimit`. A message identical to an unanswered one of the same author is not stored twice (S5).
    - The group secret never enters the table: in `body` and `answer`, the segment after `/g/` is replaced by « … » before storing (S1).
    - `DeleteMember` (`members.go:218`) deletes, in one transaction, that account's messages in that group, so an intruder's leave with them. The author's name is read by `LEFT JOIN`, else « ancien membre » (after `release`) (S3).

    Proven by: a store test of both caps (a message closed without text freeing its place), of a pasted group link stored without its secret, and of `DeleteMember` and `ReleaseMember`; the migration applied to `prod.db` (CLAUDE.md, Conventions).
2. Page `/g/{secret}/feedback` (`GET`, `POST`; `inGroup(requireMe(…))`, `parseForm`, `validate.Paragraphs`, 2,000 characters; added to `nextPage`, `identity.go`, S).
    - « Un problème » or « Une idée » (radio, problem first), then one required field labelled « Ton message », whose hint follows the choice without JS (`:has`): « Qu'est-ce que tu voulais faire, et qu'est-ce qui s'est passé ? », « Qu'est-ce qui te manque, et à quel moment ? ». `aria-describedby` names the hints' wrapper, not a hidden hint (U5).
    - `<details>` « Ce qui est joint » lists every attached value as stored. « Envoyer » → 303 to the page with « Merci ! La réponse s'affichera ici. »
    - Below, the member's messages sent from this group, newest first, with state and answer, « Supprimer » (POST) on the unanswered ones, and « Pour compléter, envoie un nouveau message. » (U6).
    - At the cap: 422, the text and the attached context kept, and the other way (`CONTACT_URL`) when set.

    Proven by: an HTTP test of send, 303, the member's list, another member neither seeing nor deleting it (access rights), and the 422 keeping text and context; `make verify-ui` with the screen added, empty and with messages.
3. Context attached, posted back as hidden fields and checked again on the POST, so what is shown is what is stored (F8): the page one came from, as a route name from a compiled list (`from=`, anything else ignored: never a raw path); the outing when on its page (`concert=<id>`, dropped unless it is in this group); the browser's `User-Agent` cut to 300 characters; « appli installée » or « navigateur » and the window's size, filled by a small script loaded on this page only (absent without JS); the running version (`s.version`); the last server error this browser met within the hour: `fail` keeps time and route pattern in memory, keyed by the account cookie's hash, 100 entries at most. On the POST, `User-Agent` and version come from the request and the server, never from the form; `error` is accepted only as a known route pattern and a time, `display` only in its fixed format (S). Proven by: a test that a forged `from` and a concert of another group are dropped, and that an error met before is attached.
4. Ways in: the footer link (`layout.html`, with `from` and the outing), « Réglages » (« Aide »), a panel in « Comment ça marche », and the 500 page.
    - 500 page (`fail`, `web.go:333`): « Signaler ce problème », its base from the request's own `/g/{secret}` route in one helper, as the database may be down; with « un peu plus tard si ça ne s'ouvre pas », and `CONTACT_URL` beside it when set, a way out that needs no database (U2). None when the feedback page itself fails, nor on `/c` and `/` (F3). The group's 404 already has the footer.
    - The public card, the invitation and pages outside a group get none, as today.
    - The concert page, beside « Modifier »: « Une info fausse ? Tout le monde peut la corriger. »

    Proven by: `footer_test.go` and `TestHelpLinks` updated; an HTTP test of a failing `/g/{secret}` route and of the failing feedback page.
5. Tell the operator: `notify` sends the unanswered, untold messages to the operator's browsers, apart from the source alerts: title « Sorties : un message », body « Léa : <start of the text> » (several: « 3 messages : Léa, Tom »), opening `/status#messages`.
    - Only the send loop of `alertOperator` (`internal/push/alerts.go:31`) is shared; messages never call `RecordAttempt`, whose `tried_*` drives « Les alertes ne partent pas » (S6). Subscriptions are read again after the alerts, which delete the gone ones (S5).
    - `told_at` is set on the ids sent, once a browser took them (S5).

    Proven by: a `notify` test: told once, retried after a refusal, one inserted during the send told at the next run.
6. Read and answer on `/status`: « Messages » (`id="messages"`), those in state « Reçu » first, each with author, group, time, text, context and the same author's previous message, then a form: the state, an answer (500 characters; required with « Reçu », optional with « Fait » and « Pas retenu »), « Répondre »; the 20 last closed are folded.
    - « Reçu » with an answer (a question, « c'est prévu ») stays in the list, marked « Répondu », out of the caps (U6).
    - « Fait » and « Pas retenu » erase `user_agent`, `display` and `error`; « Reçu » with a question keeps them, the diagnosis going on (S11, U). Another answer overwrites, clears `seen_at` and is told again; an identical one (double tap) changes nothing (S5).
    - `POST /status/feedback/{id}` is guarded by `operatorDevice`, answering anyone else as `askTest` does.

    Proven by: an HTTP test that a member gets the unknown-path answer and writes nothing (access rights), and that the author then sees state and answer, « Reçu » with an answer included, its browser details kept.
7. Tell the author: an answer given in the subscription's cursor window, as the other at-once events, and not seen yet (S9) joins their next message from `Notify`, at once, in the group it was sent from, unless « Rien pour ce groupe »: « Réponse à ton message : » and about 100 characters, or the state when it has no text (« Réponse à ton message : Fait »), so it never pushes a reminder past `maxBody`. Counted in `empty()`. Alone, it opens `/n/<group id>/feedback` (new `openGroup` route; `payload`, `notify.go:415`, would otherwise open « À l'affiche »); merged, today's URL (S2).
    - In the app, for the 3 members in 4 without notifications, in the group it was sent from: a banner atop « Notre liste », « Mes sorties », « À l'affiche », « Quoi de neuf » and the concert page: « Réponse à ton message : <state>. Voir », until the feedback page has shown that answer (`seen_at` set for the `answered_at` shown, on GET only).

    Proven by: a `notify` test, alone, merged, and « Rien pour ce groupe », only the author's subscriptions getting it, a second run sending nothing; an HTTP test of the banner shown, then gone once the page is opened.
8. Docs: an ADR (reports in the app: why, what is attached and when it is erased, who sees it, rejected options below), [ADR 0019](../decisions/0019-notifications-act-or-inform.md) amended (an answer is sent outside « Pour info »), `design.md` (screen, routes, data model, threat model: what a leaked link can store, what is kept about a browser, a database leak exposing messages), `operations.md` (`CONTACT_URL`'s new place, answering on `/status`, `delete-member`), `docs/plans/accounts.md` item 12 (`/feedback` and, with slice 61, `/tips` in its routes), the demo seeded with one answered and one new message. Proven by: `make check`; both states seen in `make demo`.

### Slice 61: welcome and tips (branch `welcome-tips`)

9. The invitation says what the app is for, under its title: « Vois qui va à quelle sortie, réponds, propose les tiennes. » Proven by: its `verify-ui` screenshot at 390 px, the names still on the first screen.
10. The welcome banner leads with the action, one text for every new account (F7): « Bienvenue, Léa ! Touche « J'y vais » ou « Ça m'intéresse » sur une sortie : le groupe voit ta réponse. », or « Ajoute la première sortie » when « Notre liste » has none to come (U3), chosen in `view` (`home.go`) alone, as the other pages showing the banner haven't loaded the list (F); then as a hint « Ton nom est réservé à cet appareil. Ailleurs : Réglages, « Ajouter un appareil ». »; buttons « Comment ça marche » and « Installer l'appli ». The page title's prefix « Ton nom est réservé » (`identity.go:68`) becomes « Bienvenue ». Proven by: `TestWelcome` and `TestHelpEntries` updated, the empty group included.
11. Tip storage: table `tips` (`account_id`, `tip`, `days` it was shown, `last_on`, `ended_on`, `outcome`: `followed`, `closed`, `used`, `expired`; primary key both first columns) (S4, F1).
    - A tip is one POST form to `/g/{secret}/tips/{tip}` (known keys only) with two buttons: its action (303 to the tip's compiled target) and « Fermer », named « Fermer l'astuce » for screen readers. « Fermer » removes it by htmx and moves the focus to `#concerts` (`tabindex="-1"`, U5), or without JS returns to the view, genre kept. No live region.
    - `days` and `last_on` are written on a GET that shows it, not on HEAD, once a day; `expired` after 5 days. A tip whose feature is found used ends as `used`, for `listings` and `agenda` only from the group it was first shown in (`group_id`). Once one has ended, none shows before the next day (F6).

    Proven by: a table test with the fake clock: followed, closed, used, expired, the next one a day later; an unknown key refused.
12. Tip choice, one function (`internal/web/tips.go`), at most one, atop « Notre liste » and « Mes sorties », never with anything else there: a banner, an answer to a message (item 7), then the ask « Alors, Pomme hier ? » win; an offer revealed by `push.js` after a first answer hides it (`:has`, U4). From one store query over all the account's members, so someone active in another group gets no beginner's tip; `listings` and `agenda`, which lead to the current group, look at it alone (S7, F2). First that applies:
    - `answer`: no answer ever, from the second day, with an outing to come in « Notre liste » and not on an empty « Mes sorties », which says it already (U3): how to answer, and that the group sees it, to `help#answer`.
    - `listings`: the group has « À l'affiche », and the member answered outings but never an announced one: what « À l'affiche » holds, and that an answer puts it in « Notre liste », to `/listings`.
    - `agenda`: two upcoming « J'y vais » or more, no feed: « Mets tes sorties dans ton agenda », to `settings#agenda`.
    - `add`: three answers or more, no outing added: « Tu as repéré une sortie ? Colle le lien de la billetterie », to the add form.

    Each tip: one sentence, in the existing `.banner` style, no new visual language. Proven by: a table test of the choice, one case per tip, one per thing that wins over it, one with two groups; `make verify-ui` with a tip shown, closed by keyboard, and hidden by the offer.
13. ~~Look: a sample of the tip on `/catalog`.~~ No new component; the style is in item 12 (F).
14. Measure: `scripts/later-figures` gains: members who joined since a date and answered an outing, members who added an outing by hand since it, members with a feed, tips by outcome, messages received and answered. `docs/later.md`'s « Navigation and a « Comment ça marche » page » entry is replaced by one entry: figures just before the deploy, compared a month after; a tip neither followed nor used by anyone by then is removed. Proven by: the script's output on production, in the entry.

### Slice 62: shorter help (branch `short-help`)

15. « Comment ça marche » opens with a table of contents (one link per section), then « Les écrans »: one line for each tab, saying how « Notre liste » and « À l'affiche » differ. Each panel is cut to two sentences at most, its state and its link; only the install steps stay longer. Proven by: `TestHelpPage` and `TestHelpLinks` updated; page height at 390 px before and after in the commit body.
16. Links to « Les écrans » from the hint atop « À l'affiche » and from the empty « Notre liste », worded, no « ? » icon. Not from the add form or « Réglages »: their help panels lead straight back there, and leaving the form loses what was typed (U7). Proven by: both links followed once on the demo.

### Added by the review

17. Slice 61. iPhone outside the installed app: the offer after « J'y vais » never shows there (`push.js:96`), so those members are never told how to get reminders. It shows there too, same limit of 3 visits, reading « Te rappeler la veille ? Sur iPhone, les rappels passent par l'appli installée. » (true too for who has it but opened a link in Safari) with the link « Comment faire » to `help#install`, and its own text for screen readers, as `data-said` (`partials.html:72`) announces an « Activer » it lacks. `design.md:191` follows. Replaces an `install` tip, which the server could not tell was seen. Proven by: `verify-ui`'s iPhone case (`verify-ui.mjs:797`), which asserts no offer today, reversed; on a real iPhone by the owner before the push.
18. Every slice: page weight. The group page's limit is 42,000 bytes (`verify-ui.sh:7`) and the longest view was close to it before slice 59. Measure on `main` first, then after each slice; over the limit, trim what the slice added, and raising the limit is the owner's choice. Proven by: `make verify-ui`'s figures in each merge commit's body.

## Pace

One group: the three slices all touch the layout, the list pages, the help page and `design.md`, and slice 61 reuses the place slice 60's answer banner opens.

## Dropped

- A guided tour (bubbles over the tabs): usually skipped, adds JavaScript and accessibility work, and breaks at each screen change.
- A « first steps » checklist: takes the top of the most opened screen and reads as homework.
- Improving the help page alone: helps only whoever looks for help.
- A prefilled WhatsApp message or e-mail: leaves the app, depends on `CONTACT_URL`'s kind, and nothing tells the author what became of it.
- A prefilled GitHub issue: members rarely have an account, and a public issue could show first names or outings.
- Messages visible to the group, with « moi aussi »: intimidating, and much more to build for about 20 members.
- Points, badges, rankings: they reward quantity, between friends.
- Usage analytics: out of scope in `design.md`; the data already says who uses what.
- A conversation thread on a message: the operator and the members already talk on WhatsApp.
- An `install` tip: the server cannot tell an installed app or a computer from a phone's browser, so it would be used up unseen; items 10 and 17 cover it.

## Open questions

None.
