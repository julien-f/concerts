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
- Tips are chosen by the server from what the member has already done, so a tip whose feature is used never shows, and no usage tracking is added.

## Items

### Slice 60: « Une idée, un bug ? » (branch `feedback`)

1. Migration and store (`internal/store/feedback.go`): table `feedback`: `id` (AUTOINCREMENT), `account_id` → accounts, `group_id` → groups `ON DELETE CASCADE`, `kind` (`bug`, `idea`), `body`, `route`, `concert_id` → concerts `ON DELETE SET NULL`, `error`, `user_agent`, `display`, `version`, `created_at`, `told_at` (operator notified), `state` (`new`, `done`, `declined`), `answer`, `answered_at`, `seen_at` (answer seen by the author). Caps: 10 unanswered per account, 50 per group, else `ErrLimit`. Proven by: a store test of both caps and of an author reading only their own messages (access rights); the migration applied to `prod.db` (CLAUDE.md, Conventions).
2. Page `/g/{secret}/feedback` (`GET`, `POST`; `inGroup(requireMe(…))`, `parseForm`, `validate.Paragraphs`, 2,000 characters). « Un problème » or « Une idée » (radio, problem first), then one required field whose hint follows the choice without JS (`:has`): « Qu'est-ce que tu voulais faire, et qu'est-ce qui s'est passé ? », « Qu'est-ce qui te manque, et à quel moment ? ». `<details>` « Ce qui est joint » lists every attached value as stored. Then « Envoyer » → 303 to the page with « Merci ! La réponse s'affichera ici. », and the member's messages, newest first, with state and answer. At the cap: 422, the text kept, and the other way (`CONTACT_URL`) when set. Proven by: an HTTP test of send, 303, the member's list, another member not seeing it, and the 422 keeping the text; `make verify-ui` with the screen added in both states.
3. Context attached: the page one came from, as a route name from a compiled list (`from=`, anything else ignored: never a raw path, never the secret); the outing when on its page (`concert=<id>`, dropped unless it is in this group); the browser's `User-Agent` cut to 300 characters; « appli installée » or « navigateur » and the window's size, filled by a small script (absent without JS); the running version (`s.version`); the last server error this browser met within the hour: `fail` keeps time and route pattern in memory, keyed by the account cookie's hash, 100 entries at most. Proven by: a test that a forged `from` and a concert of another group are dropped, and that an error met before is attached; the secret absent from the stored row.
4. Ways in: the footer link (`layout.html`, with `from` and the outing), « Réglages » (« Aide »), a panel in « Comment ça marche », « Signaler ce problème » on the 500 page (`fail`; its base from the request's own `/g/{secret}` route, as the database may be down) and on the group's 404. The public card, the invitation and pages outside a group get none, as today. The concert page, beside « Modifier »: « Une info fausse ? Tout le monde peut la corriger. » Proven by: `footer_test.go` and `TestHelpLinks` updated; the 500 page's link seen on the demo's `/catalog/error` or by test.
5. Tell the operator: `notify` sends the untold messages to the operator's browsers, apart from the source alerts: title « Sorties : un message », body « Léa : <start of the text> » (several: « 3 messages : Léa, Tom »), opening `/status#messages`. The send loop of `alertOperator` (`internal/push/alerts.go:31`) is shared, not copied; `told_at` set once a browser took it. Proven by: a `notify` test: told once, retried after a refusal, source alerts unchanged.
6. Read and answer on `/status`: « Messages » (`id="messages"`) lists the unanswered first, each with author, group, time, text and context, then a form: the state, an answer (optional for « Fait » and « Pas retenu », 500 characters), « Répondre »; the 20 last answered are folded. Answering again overwrites and is told again. `POST /status/feedback/{id}` is guarded by `operatorDevice`, answering anyone else as `askTest` does. Proven by: an HTTP test that a member gets the unknown-path answer and writes nothing (access rights), and that the author then sees state and answer.
7. Tell the author: an answer joins their next message from `Notify` (at once, in the group it was sent from, unless « Rien pour ce groupe »), « Réponse à ton message : … », opening `/n/<group id>/feedback` (new `openGroup` route). In the app, for the 3 members in 4 without notifications: a banner atop « Notre liste », « Mes sorties » and « À l'affiche », « Réponse à ton message : <state>. Voir », until the page is opened (`seen_at`). Proven by: a `notify` test that only the author's subscriptions get it; an HTTP test of the banner shown, then gone once the page is opened.
8. Docs: an ADR (reports in the app: why, what is attached, who sees it, rejected options below), [ADR 0019](../decisions/0019-notifications-act-or-inform.md) amended (an answer is sent outside « Pour info »), `design.md` (screen, routes, data model, threat model: what a leaked link can store, what is kept about a browser, a database leak exposing messages), `operations.md` (`CONTACT_URL`'s new place, answering on `/status`), the demo seeded with one answered and one new message. Proven by: `make check`; both states seen in `make demo`.

### Slice 61: welcome and tips (branch `welcome-tips`)

9. The invitation says what the app is for, under its title: « Vois qui va à quelle sortie, réponds, propose les tiennes. » Proven by: its `verify-ui` screenshot at 390 px, the names still on the first screen.
10. The welcome banner leads with the action: « Bienvenue, Léa ! Touche « J'y vais » ou « Ça m'intéresse » sur une sortie : le groupe voit ta réponse. », then as a hint « Ton nom est réservé à cet appareil. Ailleurs : Réglages, « Ajouter un appareil ». », and « Comment ça marche » as its one button. A member with answers already (the migration of old cookies, `identity.go:65`) keeps today's text, which is the news for them. Proven by: `TestHelpEntries` updated; both texts seen once.
11. Tip storage: table `tips` (`account_id`, `tip`, `shown_on`, `closed_on`; primary key both first columns). `POST /g/{secret}/tips/{tip}/close` (known keys only; htmx removes the block, without JS a 303 back). A tip shown for 7 days without being followed is closed by itself. After a close, no other tip before the next day. Proven by: a table test with the fake clock: shown, closed, expired after 7 days, next one the day after.
12. Tip choice, one function (`internal/web/tips.go`), at most one, atop « Notre liste » and « Mes sorties », and never with anything else there: a banner, an answer to a message (item 7), then the ask « Alors, Pomme hier ? » win. First that applies:
    - `answer`: no answer ever, from the second day: how to answer, and that the group sees it.
    - `listings`: the group has « À l'affiche », and the member answered outings but never an announced one: what « À l'affiche » holds, and that an answer puts it in « Notre liste ».
    - `agenda`: two upcoming « J'y vais » or more, no feed: « Mets tes sorties dans ton agenda », to `settings#agenda`.
    - `add`: three answers or more, no outing added: « Tu as repéré une sortie ? Colle le lien de la billetterie », to the add form.
    - `install`: from the second day, in a phone's browser only (CSS, `display-mode: browser`; the server cannot tell, so it comes last and blocks no other): to `help#install`.

    No tip for notifications: the offer after « J'y vais » (slice 39) already does it. Each tip: one sentence, one link, « Fermer ». Proven by: a table test of the choice, one case per tip and one per thing that wins over it; `make verify-ui` with a tip shown.
13. Look: the existing `.banner` and `.panel` styles, no new visual language; a sample of the tip on `/catalog`. Proven by: `make verify-ui` and `make shots-diff`.
14. Measure: `scripts/later-figures` gains: members who joined since a date and answered an outing, members who added an outing by hand since it, members with a feed, each tip shown, closed and followed, messages received and answered. `docs/later.md`'s « Navigation and a « Comment ça marche » page » entry is replaced by one entry: figures just before the deploy, compared a month after; a tip followed by nobody by then is removed. Proven by: the script's output on production, in the entry.

### Slice 62: shorter help (branch `short-help`)

15. « Comment ça marche » opens with a table of contents (one link per section), then « Les écrans »: one line for each tab, saying how « Notre liste » and « À l'affiche » differ. Each panel is cut to two sentences at most, its state and its link; only the install steps stay longer. Proven by: `TestHelpPage` and `TestHelpLinks` updated; page height at 390 px before and after in the commit body.
16. Links from where the question arises, each to its section: the add form (`#add`), « Notifications » (`#notifications`) and « Mon agenda » (`#agenda`) on « Réglages », the hint atop « À l'affiche », the empty « Notre liste ». Worded, no « ? » icon. Proven by: a test that each of these links names an existing section, in `TestHelpLinks`.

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

## Open questions

None.
