# More ratings, more notifications

Branch: `ratings-notifications` (worktree `.claude/worktrees/ratings-notifications`, from `main` 64ab0c1).

## Problem

On 2026-12-07, 8 ratings came from 3 of 16 members for 26 past « J'y vais », and 2 of 16 members had notifications on (`docs/later.md` « Uses of the ratings », « Notifications »). A member rates only from a past card, folded into `<details>` at the bottom of « Notre liste » (`group.html:61-73`), or from the concert page; nothing asks. Notifications are offered only on « Quoi de neuf » (`news.html:24-37`), behind the bell. « Nouveautés à l'affiche » only counts (`notify.go:291-297`). « Toutes les réponses » is too noisy for a member who only wants answers on their own outings.

Scope decided by the owner, not reopened:
1. A private in-app line for each unrated past « J'y vais ».
2. Its push version, a **new opt-in kind** (owner's choice: not folded into reminders).
3. An inline offer to turn notifications on after « J'y vais ».
4. Named artists in « Nouveautés à l'affiche ».
5. A new opt-in kind « Quelqu'un te rejoint ».

Out of scope: on-sale reminder, sold-out or moved alerts, iPhone start URL, artist memory, the WhatsApp message.

Decisions:
- **One migration, `0029_member_after_on.sql`**: `members.after_on TEXT`, the Paris date of the member's last « Après mes sorties » message (item 3) [F1]. New kinds are words in `members.push_kinds`, off unless ticked; `CreateMember` keeps `'added reminders tickets'` (`store/members.go:57`).
- **The in-app line** sits at the top of « Notre liste » and « Mes sorties », inside `#concerts`: the most opened screen (manifest `start_url`, `push.go:71`; where `/n/<group>` lands). « Quoi de neuf » is reached only through the bell.
- **One line at a time, window 3 days** [U1]: only the newest unrated past « J'y vais » dated 1–3 days back (« hier », the weekday); older ones keep their past card's buttons. A busy weekend gives one panel, not three, and a daily visitor sees it at most 3 days; no per-member state.
- **« Once »**: the push goes once, the day after; the line stays while true (unrated, within the window). No dismiss button (it would need a column).
- **Wording**: « Alors, Pomme hier ? » rather than « Tu as vu Pomme hier, alors ? », which reads oddly for « Randonnée » or « Bal folk » (slice 38's kinds) [U6, W8].
- **Slice 39** (`design.md:670`, 38 is the last). Migration numbers must have no gap (`store.go:96-99` requires version `i+1`): whichever of this branch and `venue-data` merges first takes 0028, the other renumbers to the next free number, then reruns the prod-copy check; production never runs a database migrated by one branch before the other's renumbered file [F7]. The plan says 0029 below for this branch's file, assuming `venue-data` merges first.

## Items

Each item is one commit passing `make test` alone, with its own `docs/design.md` paragraph; item 6 closes the slice.

1. **« Nouveautés à l'affiche » names its artists.**
   - `message.affiche int` (`notify.go:184-192`) becomes `[]store.Concert`; `collect` appends instead of counting (`:238-243`).
   - `payload` (`:291-297`): up to `maxNamed` (3) new imports, one line per venue, worded as a member's added concerts: « La Source a annoncé Pomme et Zaz » (group by `c.Venue`, `frList`; factor the grouping into one helper shared with `:264-281`). More than 3: « 4 nouvelles sorties à l'affiche », as today.
   - `len(m.affiche)` in `empty` (`:249`), the « N nouveautés » count (`:299`), the URL switch (`:331`, `:338`). Imports alone still open `?affiche=1&nouveau=1`: import tokens stay out of `tokens`.
   - `docs/design.md:237` (« A notification »).
   - « N nouveautés » counts imports, not venue lines [F5].
   - Proven by: `TestNotifyAffiche` (`notify_test.go:357`): `:380` → « V a annoncé A4 », `:384` → « V a annoncé A5 et A6 »; new cases: exactly 3 imports across 2 venues give 2 named lines, 4 imports give the count [F5]. `TestNotifyTicketsMerged` (`want` at `:578`) → « 2 nouveautés : Tom a une place en trop pour Air, V a annoncé A2 → /n/1?news ». The word check in `run()` (`notify_test.go:131`) and the `masculineWording` check (`:116`) still pass.

2. **« Quelqu'un te rejoint », kind `joins`, opt-in.**
   - Store (`internal/store/push.go`): `answers` (`:222-228`) switches to numbered parameters (`?1` group … `?5` to) so a clause can reuse `?3` (the member). New `Joins(ctx, groupID, memberID, from, to, today)`: `answers` plus `AND (c.created_by = ?3 OR EXISTS (SELECT 1 FROM statuses me WHERE me.concert_id = s.concert_id AND me.member_id = ?3 AND me.status = 'going'))`. Both statuses count: on my outing, a « Ça m'intéresse » is the friend to persuade. A cleared answer is gone with its row; upcoming only (`today`).
   - Push (`notify.go`): `KindJoins = "joins"`, in `Kinds` after `KindAnswers` (`:22-32`). In `collect` (`:210-220`): `if KindAnswers { m.answers = Answers } else if KindJoins { m.answers = Joins }`, then the existing dedupe against `m.added`; both on → « Toutes les réponses » covers every join, told once. The tickets dedupe (`:226-228`) applies unchanged; `payload` unchanged (joins are answers).
   - Web: `kindLabels` (`web/push.go:24-31`) gets `push.KindJoins: "Réponses aux sorties où je vais ou que j'ai ajoutées"` [U4].
   - `design.md:232` (kinds list).
   - Proven by: new `TestNotifyJoins`, table over steps with a third member (`st.CreateMember`): Tom answers an outing Léa added but hasn't answered → told; one Léa goes to → told; one Léa is only interested in → not told; a past outing → not; Léa's own answer → not; `KindAnswers` + `KindJoins` → once; with `KindTickets`, Tom's spare places tell his « J'y vais » once; with `KindAdded`, an import's first answer by Tom then Léa's « J'y vais », both inside one run window → once, as added; the tickets case uses an outing Léa added and is interested in (`Tickets` with `concerned`, `push.go:244`) [F2]. Web `TestPushKinds` (`push_test.go:218`): `value="joins">` unchecked for a new member; a save of `joins` round-trips.

3. **« Après mes sorties », kind `after`, opt-in, the day after, at `remindFrom`.**
   - Store: an `unrated bool` option on `Answered` (`push.go:230-237`) adding `AND s.rating IS NULL`, rather than a new query [F4]. Migration `0029_member_after_on.sql` adds `members.after_on TEXT`; `Subscription.AfterOn` read beside `RemindedOn` (`:131`), `SetAfter` beside `SetReminded` (`:171-175`); `MergeMembers` keeps the later one, as for `reminded_on` (`members.go:236-238`).
   - Push: `KindAfter = "after"`, in `Kinds` after `KindReminders`. In `Notify` (`:99-106`): `if KindAfter && !night && paris.Hour() >= remindFrom && sub.AfterOn < today { m.after, err = st.Answered(…, yesterday, unrated) }`, `yesterday := paris.AddDate(0, 0, -1)`; `SetAfter(today)` is decided per member, in its own map kept beside `reminded` (`:154-157`): marked only if no device's send came back `Retry` (`Rejected` counts as done, as for reminders), so a member with two phones where one fails gets neither a lost nor a repeated « Après » [F8]. Own bookkeeping, not `reminded_on`: sharing it would stop a reminder for a « J'y vais » given after 10:00 on a day an « Après » went [F1]. A failed send stays unmarked and goes again next run; one failing until the next day is lost (the outing is then two days back): accepted [F3]. Accepted gap: ticking the kind after that day's message misses yesterday's outing. `KindNight` changes nothing (daytime only).
   - Payload: `after []store.PushEvent` in `message`, `empty`, the `tokens` loop (`:325`). Line « Alors, Pomme hier ? » (`frList`, `nnbsp` before `?`), after « Demain » and « Dans 7 jours », before the news; the `?` rule (`:314`) skips the period. One outing opens its concert page; several open `/n/<group>` (item 4's lines); neither adds `?news` (`:338` unchanged).
   - `kindLabels`: `push.KindAfter: "Le lendemain de mes sorties, pour donner mon avis"` [U4].
   - Docs: `design.md:232`, `:237`, data model (`:462`: `after_on`); `operations.md:140` (« reminders and « Après mes sorties » after 10:00 »).
   - Proven by: new `TestNotifyAfter` at 2027-03-01, outings dated 2027-02-28: 09:50 nothing; 10:05 « Alors, Pomme hier ? → /c/<token> »; 10:20 nothing (once); rated, interested-only, deleted or two days back → never; two outings → « Alors, Pomme et Zaz hier ? → /n/1 »; with `KindReminders` the same day → « Demain : Iliona (La Source). Alors, Pomme hier ? → /n/1 »; an « Après » sent at 10:05, then a « J'y vais » for tomorrow at 15:00 → its reminder still goes [F1]; at night or kind off → nothing; with `KindNight` at 10:05 → sent [F3]. A failed send: unmarked, the next run sends it and marks it [F3]; in `TestNotifyReminderRetried`'s two-device setup, an `after` case: one phone failing leaves `after_on` unset, the next run sends to both and marks it [F8]. `TestAnswered` (`store/push_test.go:163`) gains `unrated` cases: another member's « J'y vais », another group, rated, interested, deleted, the day before and after, empty [F4]. A migration test: `after_on` NULL for existing members. `TestPushKinds`: `value="after">` unchecked.

4. **In-app « Alors, X hier ? »**
   - Shared rating form: extract `ratingForm(c, mine) buttonForm` from `newStatusBlock` (`statuses.go:197-202`).
   - `statusBlock` (`:78-91`): `IsAsk bool` (named apart from `buttonForm.Asks`, `:72`, to avoid mixing them up [W2]; no lines, only the rating form, labels visible) and `IDBase() string` returning `"a<id>"` on an ask, `"c<id>"` otherwise: the past card of the same concert may be on the page (vnu, duplicate ids).
   - `partials.html`: `c{{$.ConcertID}}` → `{{$.IDBase}}` at `:45` (twice) and `:48`; `{{if $.IsAsk}}<input type="hidden" name="ask" value="1">{{end}}` beside the `genre` input (`:43`); the `title` condition (`:49`) excludes `IsAsk`.
   - `askBlock(gr, c, mine, back, today)` in `statuses.go`: rating form with `Group` « Alors, <Artiste> <jour> ? », `Legend` true and `buttonForm.Asks = true` (as at `:192`, else `:45` appends « pour A : ») [W2]; the question labels the button group, as « Tu y vas ? » does. `<jour>` from a new `askDay(date, today)` in `dates.go` with a `fullWeekdays` array: « hier » at 1 day, the weekday (« samedi ») at 2–3.
   - `home.go`: `Ask *statusBlock` on `homePage` (`:50-77`); unless `p.Affiche`, after `today` (`:207`), walk `cs` newest first and take the first with `today-3 ≤ Date < today` (`askDays = 3`) where `answerOf(statuses[c.ID], me)` is `Going` with `Rating == ""` [U1]; `back` `list` or `mine`. No new query; the genre filter is ignored (the line is about me, not the view).
   - `group.html`, start of `#concerts` (`:47`), so « Aller aux sorties » doesn't skip it:
     ```html
     {{with .Ask}}<section aria-labelledby="ask-title">
     <h2 id="ask-title" class="visually-hidden">Ton avis</h2>
     <article class="panel ask">{{template "statuses" .}}</article>
     </section>{{end}}
     ```
   - `setChoice` (`statuses.go:358`): for `ch.field == "rating"` with `ask=1`, render `askBlock` instead of `newStatusBlock`, with a note when a rating was set: « Noté : ton avis est visible du groupe. » (U+202F before `:`), since the ask shows no `.who` [U5], and « Avis retiré. » when the tap cleared it (the buttons toggle); the note also goes to `b.Said` so `#answer-status` announces it, as `setStatus` does [U, W round 2]; refusals keep `Note` and `Refused`. Without JS, `ratingChoice.targets` unchanged: 303 to `?past=all#c<id>` (`?mine=1&past=all` for `mine`), the rated card pressed.
   - CSS: `.ask` joins the concert page's labelled-ratings layout, `:is(.ticket, .ask) .rating …` at `style.css:261-278` (one row, 2 × 2 or one column, never 3 + 1), plus `.ask .rating .legend { grid-column: 1 / -1; }` so the legend doesn't take the grid's first cell [W1], and `.ask { isolation: isolate; }` so pressed buttons (`.mine`, `z-index: 1`, `:227`) don't paint over the « Ajouter » bar, as `.card` does (`:288`) [W3]; no new `:root` value, no literal. `.ask` joins the `.answer` section, so `TestCatalogue`'s 12 sections (`catalogue_test.go:52`) hold if the sample carries `class="ask"`.
   - `/catalogue`: `Ask statusBlock` on `cataloguePage` (`catalogue.go:37-49`), a sample in `catalogue.html` beside « Bientôt ».
   - Demo: at the end of the first group (after `demo.go:148`, so ids `verify-ui` relies on stay put), a concert dated `day(-1)` Léa answered « J'y vais », unrated; `TestDemo`'s count 47 → 48 (`main_test.go:584-585`).
   - Docs: `design.md` Main screen bullet after `:147`, a line in the ASCII mock.
   - Proven by: new `TestRatingAsk` in `ratings_test.go` (`ratingGroup`; test server today 2026-06-01, concert 1 yesterday), table over views: « Notre liste » and `?mine=1` show « Alors, A hier » (` ?`), `id="a1-liked"`, `name="ask" value="1"`, and still `id="c1-liked"` with `?past=all`; `?affiche=1` lacks it; gone after a rating or for an interested member; a concert 3 days back shown, 4 days back and today not [W6]; two unrated outings give one ask, the newest [U1]; htmx `ask=1` returns `class="mine rating"` with `aria-pressed="true"` on `a1-liked`, the « Noté » note in the body and `#answer-status`, and no `.who`; tapping the pressed one returns « Avis retiré. »; a refusal through `ask=1` (answer cleared in another tab) returns `Note` and `Refused` [W6]; no JS: 303 as above. Existing `ratingGroup` tests checked for assertions that count ids, now that concert 1 also renders an ask [W6]. Table test of `askDay` (1, 2, 3 days). `TestCatalogue`, `TestDemo`. `make verify-ui`: axe and vnu on `group`; the group check's « covers the Ajouter bar » loop (`verify-ui.mjs:139`) includes `.ask .answer button` [W3]; a new `rate-ask` screen after `rate-htmx` clicks `.ask button:has-text("J'ai aimé")`, waits for `aria-pressed="true"`, checks `concert-past`'s rows rule (`verify-ui.mjs:468-490`) on `.ask .rating .answer` at 320, 390 px and 200 % (legend on its own row) [W1], reloads, checks `.ask` is gone, then clears the rating (taps the pressed button on the past card) so the ask stays for later screens and counts in the page weight < 40 000 B measured at the end (`verify-ui.mjs:1293`) [W6, round 2]. `make shots-diff` looked at (`group`, `catalogue`).

5. **« Te rappeler la veille ? Activer » after « J'y vais ».**
   - Server: `OfferPush bool` on `statusBlock`, set only in `setStatus`'s htmx branch (`statuses.go:426-448`) when `status == store.Going && c.Date > s.today() && slices.Contains(gr.Me.PushKinds, push.KindReminders) && back != "news"` (`setStatus` has no `today`: compute it once; « Quoi de neuf » already has its own « Activer » box [W5]). Never on load (every going card), never for today (no eve left), never without JS (push needs JS and a service worker: no plain-POST path to keep).
   - `partials.html` after the note (`:57`): `{{if .OfferPush}}<p class="note" data-push-offer hidden>Te rappeler la veille ? <button type="button" class="link" data-push-offer-on>Activer<span class="visually-hidden"> les notifications</span></button></p>{{end}}` (visible word starts the accessible name, WCAG 2.5.3; U+202F before `?`).
   - `layout.html:14`: `data-key="{{pushKey}}"` and `data-icon="{{static "icon-192.png"}}"` move from `#push` (`news.html:24`) onto the `push.js` `<script>`, so every member page has the VAPID key; `push.js` reads them from `document.currentScript` at load.
   - `push.js`: split `enable()` (`:81-104`) into a subscribe step returning `{state, message}`, used by the box (`show`) and the offer; `Notification.requestPermission()` stays its first call, synchronous in the tap with nothing awaited before it (`:69-71`: Safari asks only inside the tap) [W4]. Keep a `pushState` set by `status()` (`:187-191`); reveal `[data-push-offer]` on `htmx:load` (and when `status` resolves) only while `pushState === "off"` (Web Push supported, not iPhone Safari outside the app, not denied, no row for this group in this browser: refresh 404) and the offer was shown fewer than 3 times in this browser (a `localStorage` count, incremented once per `[data-push-offer]` element going from hidden to shown, not per `htmx:load`, which fires on every swap) [U3, W round 2]; on reveal, append « Te rappeler la veille ? « Activer » est sous tes réponses. » (U+202F before `?` and inside « ») to `#answer-status` after htmx's out-of-band swap wrote « X : J'y vais. », adding to it, not replacing it [W7, U, W round 2]. On success `setPushOff(false)`, every offer becomes its `data-done` text, rendered by the server from `gr.Me.PushKinds` with short names joined by `frList` (« rappels », « sorties ajoutées », « places en trop », « nouveautés à l'affiche », « réponses »…): « Notifications activées : rappels et places en trop. », with a link « Choisir quoi recevoir » to `…/news#push`, since a new subscription turns on the member's own ticked kinds, not only the eve reminder [U2, W5, round 2]; focus the tapped offer's `<p>` (`tabindex=-1`) and write the same text into `#answer-status` (present on the list, « À l'affiche », the concert page). Denied: `messages.denied` in the offer. The first notification shows as on « Activer » (`:94-102`).
   - Docs: `design.md` « Answer outcomes » bullet, « Notifications sur cet appareil » (`:226-238`).
   - Proven by: new `TestPushOffer` in `statuses_test.go`, table over htmx answers: offer for « J'y vais » on an upcoming outing with `back` `list`, `affiche`, `concert`; `data-done` names the member's kinds (a member with `reminders` only: « Notifications activées : rappels. ») [round 2]; none with `back` `news`, for « Ça m'intéresse », a cleared answer, an outing today or past, kinds without `reminders`, a no-JS POST (still 303). `TestPushKinds`' `#push` prefix (`push_test.go:218`) holds. `make verify-ui`: `status-htmx` (`verify-ui.mjs:383-427`) asserts `#c1 [data-push-offer]` visible (earlier push screens leave this browser off); a new `push-offer` screen clicks `[data-push-offer-on]`, waits for « Notifications activées », checks the bell no longer crossed (`bellOff(p, false)`), then turns it off from `/news` (`[data-push-off]`) so later screens start off; with `pushStub` `denied` or `ios`, no offer; after 3 showings (`localStorage` count set), no offer; tapping « J'y vais » off and on in one visit counts one showing; `#answer-status` holds both « … : J'y vais. » and the offer's text [U3, W round 2].

6. **Docs: slice 39 and later.md.**
   - `design.md`: slice 39 after `:670`, « Ratings and notifications »: items 1–5, migration 0029, the decisions above, « Out of scope » naming this plan's Dropped list.
   - ADR 0013: amendment line after `:11`, worded against `push.Kinds` (line 9's list is already out of date): two opt-in kinds, `after_on` apart from `reminded_on` and why, the in-app rating line, the offer after « J'y vais » [F6].
   - `scripts/later-figures`: add the share of rated « J'y vais » among outings dated since the deploy, raters among members going, members with `after` or `joins` ticked [U7].
   - `later.md` « Notifications » (`:21-29`): drop the artists part of the first bullet (keep « Then, if a member finds it too much: let each member pick the venues »), the « Te rappeler la veille ? » sentence (keep the WhatsApp message), the « Quelqu'un te rejoint » bullet.
   - `later.md` « Uses of the ratings » (`:41-49`): drop « Worth doing first »; status becomes « **When:** ~30–50 ratings from ~6 members », keeping « If the rate stays near a third after slice 39, stop building on ratings », with a dated recheck around 2027-01-15 against the baseline (8 ratings for 26 past « J'y vais », about 31 %; 2 of 16 subscribed) [U7].
   - Proven by: read in the implementation review.

## Checks for the whole

- `make fmt`, `make test` (`TestStyleLiterals`, `TestCatalogue`, `TestDemo`, `wording_test.go`, `notify_test.go:131`), `make lint`.
- `make verify-ui` (axe, vnu, contrasts, group page weight < 40 000 B with the extra `push.js` bytes and the demo's ask); `make shots-diff` looked at.
- The migration (0028 or 0029, per the rule above) tried on real data before merging, after any renumber: `scripts/prod-copy`, `CONCERTS_DB=prod.db bin/concerts list-groups`, `after_on` NULL for every member.
- Measure after deploy: `scripts/later-figures` (ratings, subscriptions), quoted with `make measure` in the merge commit.
- `make measure-scroll` not run: no shadow, filter or mask added.

## Dropped

- A dismiss (« Plus tard ») on the ask: needs a per-member, per-concert column, or a cookie; one line for 3 days at most is small enough [U1].
- Several asks at once, a 7-day window: a busy weekend pushed the list off a phone's first screen [U1].
- « Tu as vu X hier, alors ? »: reads oddly for outings that aren't concerts [U6, W8].
- The ask on « Quoi de neuf » too: a second place for the same line, behind the bell.
- Swapping the past card when rating from the ask (out-of-band swap): folded, refreshed on next load.
- Sharing `reminded_on` with « Après mes sorties »: it would stop a reminder for a « J'y vais » given after 10:00 on a day an « Après » went [F1].
- The offer on « Quoi de neuf »: the page has its own « Activer » box [W5].
- A « Non merci » on the offer: the 3-showing cap ends it without another control [U3].
- Hiding `joins` while `answers` is ticked: the dedupe makes it harmless.
- « Quelqu'un te rejoint » for « J'y vais » only: « Ça m'intéresse » on my outing is the friend worth persuading.
- An offer after « Ça m'intéresse »: not in scope.
- A no-JS fallback for the offer: push needs JS.

## Open questions

- A member who answered « J'y vais » but didn't go sees the ask for up to 3 days and gets one push. Should the ask carry a secondary link « Je n'y étais pas » (clears the answer, so « Y étaient » and the public « N amis y étaient » become right; note « Réponse retirée. »)? U for (the honest way out; fixes wrong data), F and W against (rewrites who went, a wrong tap is costly; the short window ends it). Off unless the owner wants it.
