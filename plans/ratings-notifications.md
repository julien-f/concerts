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
- **No migration.** New kinds are words in `members.push_kinds`, off unless ticked; `CreateMember` keeps `'added reminders tickets'` (`store/members.go:57`). « Après mes sorties » reuses `members.reminded_on` (item 3).
- **The in-app line** sits at the top of « Notre liste » and « Mes sorties », inside `#concerts`: the most opened screen (manifest `start_url`, `push.go:71`; where `/n/<group>` lands). « Quoi de neuf » is reached only through the bell.
- **Window: 7 days** (`newsDays`, as « Cette semaine »): a weekly visitor sees each line once; older outings keep their past card's buttons; no per-member state.
- **« Once »**: the push goes once, the day after; the line stays while true (unrated, within the window), never repeated after. No dismiss button (it would need a column).
- **Slice 39** (`design.md:670`, 38 is the last). The `venue-data` branch, also from `main`, may take the same number: whichever merges second renumbers.

## Items

Each item is one commit passing `make test` alone, with its own `docs/design.md` paragraph; item 6 closes the slice.

1. **« Nouveautés à l'affiche » names its artists.**
   - `message.affiche int` (`notify.go:184-192`) becomes `[]store.Concert`; `collect` appends instead of counting (`:238-243`).
   - `payload` (`:291-297`): up to `maxNamed` (3) new imports, one line per venue, worded as a member's added concerts: « La Source a annoncé Pomme et Zaz » (group by `c.Venue`, `frList`; factor the grouping into one helper shared with `:264-281`). More than 3: « 4 nouvelles sorties à l'affiche », as today.
   - `len(m.affiche)` in `empty` (`:249`), the « N nouveautés » count (`:299`), the URL switch (`:331`, `:338`). Imports alone still open `?affiche=1&nouveau=1`: import tokens stay out of `tokens`.
   - `docs/design.md:237` (« A notification »).
   - Proven by: `TestNotifyAffiche` (`notify_test.go:357`): `:380` → « V a annoncé A4 », `:384` → « V a annoncé A5 et A6 »; new cases: 4 imports give the count, 2 venues give 2 lines. `TestNotifyTicketsMerged` `:577` → « 2 nouveautés : Tom a une place en trop pour Air, V a annoncé A2 → /n/1?news ». The word check in `run()` (`notify_test.go:131`) still passes.

2. **« Quelqu'un te rejoint », kind `joins`, opt-in.**
   - Store (`internal/store/push.go`): `answers` (`:222-228`) switches to numbered parameters (`?1` group … `?5` to) so a clause can reuse `?3` (the member). New `Joins(ctx, groupID, memberID, from, to, today)`: `answers` plus `AND (c.created_by = ?3 OR EXISTS (SELECT 1 FROM statuses me WHERE me.concert_id = s.concert_id AND me.member_id = ?3 AND me.status = 'going'))`. Both statuses count: on my outing, a « Ça m'intéresse » is the friend to persuade. A cleared answer is gone with its row; upcoming only (`today`).
   - Push (`notify.go`): `KindJoins = "joins"`, in `Kinds` after `KindAnswers` (`:22-32`). In `collect` (`:210-220`): `if KindAnswers { m.answers = Answers } else if KindJoins { m.answers = Joins }`, then the existing dedupe against `m.added`; both on → « Toutes les réponses » covers every join, told once. The tickets dedupe (`:226-228`) applies unchanged; `payload` unchanged (joins are answers).
   - Web: `kindLabels` (`web/push.go:24-31`) gets `push.KindJoins: "Réponses à mes sorties (où je vais, ou que j'ai ajoutées)"`.
   - `design.md:232` (kinds list).
   - Proven by: new `TestNotifyJoins`, table over steps with a third member (`st.CreateMember`): Tom answers an outing Léa added but hasn't answered → told; one Léa goes to → told; one Léa is only interested in → not told; a past outing → not; Léa's own answer → not; `KindAnswers` + `KindJoins` → once; with `KindTickets`, Tom's spare places tell his « J'y vais » once; with `KindAdded`, an import's first answer by Tom, Léa going → once, as added. Web `TestPushKinds` (`push_test.go:218`): `value="joins">` unchecked for a new member; a save of `joins` round-trips.

3. **« Après mes sorties », kind `after`, opt-in, the day after, at `remindFrom`.**
   - Store: `Unrated(ctx, groupID, memberID, date string)` beside `Answered` (`push.go:230-237`): live concerts dated exactly `date` the member answered `going` with `rating IS NULL`; same columns and order as `Answered`. Comment `Subscription.RemindedOn` (`:131`) and `SetReminded` (`:171-175`) as « the Paris date of the member's last day message: reminders or Après mes sorties ».
   - Push: `KindAfter = "after"`, in `Kinds` after `KindReminders`. In `Notify` (`:99-106`): `daily := !night && paris.Hour() >= remindFrom && sub.RemindedOn < today`; reminders keep their branch under `daily`; `if daily && KindAfter { m.after, err = st.Unrated(…, yesterday) }`, `yesterday := paris.AddDate(0, 0, -1)`. The `reminded` bookkeeping (`:154-157`) counts `len(m.after)` too. No own bookkeeping: concerts dated exactly yesterday plus `reminded_on` make it once per concert; a failed send stays unmarked as reminders do (`TestNotifyReminderRetried`); `MergeMembers` already keeps the latest `reminded_on` (`members.go:236`). Accepted gap: ticking the kind after that day's 10:00 message misses yesterday's outing.
   - Payload: `after []store.PushEvent` in `message`, `empty`, the `tokens` loop (`:325`). Line « Tu as vu Pomme hier, alors ? » (`frList`, `nnbsp` before `?`), after « Demain » and « Dans 7 jours », before the news; the `?` rule (`:314`) skips the period. One outing opens its concert page; several open `/n/<group>` (item 4's lines); neither adds `?news` (`:338` unchanged).
   - `kindLabels`: `push.KindAfter: "Après mes sorties : donner mon avis le lendemain"` (U+202F before `:`).
   - Docs: `design.md:232`, `:237`, data model `reminded_on` (`:462`); `operations.md:140` (« reminders and « Après mes sorties » after 10:00 »).
   - Proven by: new `TestNotifyAfter` at 2027-03-01, outings dated 2027-02-28: 09:50 nothing; 10:05 « Tu as vu Pomme hier, alors ? → /c/<token> »; 10:20 nothing (once); rated, interested-only, deleted or two days back → never; two outings → « Tu as vu Pomme et Zaz hier, alors ? → /n/1 »; with `KindReminders` the same day → « Demain : Iliona (La Source). Tu as vu Pomme hier, alors ? → /n/1 »; at night or kind off → nothing. `TestNotifyReminderRetried` (`:708`) gains an `after`-only case left unmarked. New `TestUnrated` in `store/push_test.go` beside `TestAnswered` (`:163`). `TestPushKinds`: `value="after">` unchecked.

4. **In-app « Tu as vu X hier, alors ? »**
   - Shared rating form: extract `ratingForm(c, mine) buttonForm` from `newStatusBlock` (`statuses.go:197-202`).
   - `statusBlock` (`:78-91`): `Ask bool` (no lines, only the rating form, labels visible) and `IDBase() string` returning `"a<id>"` on an ask, `"c<id>"` otherwise: the past card of the same concert may be on the page (vnu, duplicate ids).
   - `partials.html`: `c{{$.ConcertID}}` → `{{$.IDBase}}` at `:45` (twice) and `:48`; `{{if $.Ask}}<input type="hidden" name="ask" value="1">{{end}}` beside the `genre` input (`:42`); the `title` condition (`:49`) excludes `Ask`.
   - `askBlock(gr, c, mine, back, today)` in `statuses.go`: rating form with `Group` « Tu as vu <Artiste> <jour>, alors ? », `Legend` and `Ask` true (the question labels the button group, as « Tu y vas ? » does). `<jour>` from a new `askDay(date, today)` in `dates.go` with a `fullWeekdays` array: « hier » at 1 day, the weekday (« samedi ») at 2–6, « samedi dernier » at 7.
   - `home.go`: `Asks []statusBlock` on `homePage` (`:50-77`); unless `p.Affiche`, after `today` (`:207`), walk `cs` newest first, keep `today-7 ≤ Date < today` (`askDays = newsDays`) where `answerOf(statuses[c.ID], me)` is `Going` with `Rating == ""`; one `askBlock` each with `back` (`list` or `mine`). No new query; the genre filter is ignored (the line is about me, not the view).
   - `group.html`, start of `#concerts` (`:47`), so « Aller aux sorties » doesn't skip it:
     ```html
     {{with .Asks}}<section aria-labelledby="asks-title">
     <h2 id="asks-title" class="visually-hidden">Ton avis</h2>
     <ul class="concerts" role="list">
       {{range .}}<li><article class="panel ask">{{template "statuses" .}}</article></li>{{end}}
     </ul>
     </section>{{end}}
     ```
   - `setChoice` (`statuses.go:358`): for `ch.field == "rating"` with `ask=1`, render `askBlock` instead of `newStatusBlock`; refusals keep `Note` and `Refused`. Without JS, `ratingChoice.targets` unchanged: 303 to `?past=all#c<id>` (`?mine=1&past=all` for `mine`), the rated card pressed.
   - CSS: `.ask` joins the concert page's labelled-ratings layout, `:is(.ticket, .ask) .rating …` at `style.css:261-278` (one row, 2 × 2 or one column, never 3 + 1); no new `:root` value, no literal. `.ask` joins the `.answer` section, so `TestCatalogue`'s 12 sections (`catalogue_test.go:52`) hold.
   - `/catalogue`: `Ask statusBlock` on `cataloguePage` (`catalogue.go:37-49`), a sample in `catalogue.html` beside « Bientôt ».
   - Demo: at the end of the first group (after `demo.go:148`, so ids `verify-ui` relies on stay put), a concert dated `day(-1)` Léa answered « J'y vais », unrated; `TestDemo`'s count 47 → 48 (`main_test.go:584-585`).
   - Docs: `design.md` Main screen bullet after `:147`, a line in the ASCII mock.
   - Proven by: new `TestRatingAsk` in `ratings_test.go` (`ratingGroup`; test server today 2026-06-01, concert 1 yesterday), table over views: « Notre liste » and `?mine=1` show « Tu as vu A hier, alors » (` `), `id="a1-liked"`, `name="ask" value="1"`, and still `id="c1-liked"` with `?past=all`; `?affiche=1` lacks it; gone after a rating or for an interested member; none 8 days back; htmx `ask=1` returns `class="mine rating"` with `aria-pressed="true"` on `a1-liked` and no `.who`; no JS: 303 as above. Table test of `askDay` (1, 2, 6, 7 days). `TestCatalogue`, `TestDemo`. `make verify-ui`: axe and vnu on `group`; a new `rate-ask` screen after `rate-htmx` clicks `.ask button:has-text("J'ai aimé")`, waits for `aria-pressed="true"`, checks `concert-past`'s rows rule (`verify-ui.mjs:468-490`) on `.ask .rating .answer` at 320, 390 px and 200 %, reloads, checks `.ask` is gone; page weight < 40 000 B. `make shots-diff` looked at (`group`, `catalogue`).

5. **« Te rappeler la veille ? Activer » after « J'y vais ».**
   - Server: `OfferPush bool` on `statusBlock`, set only in `setStatus`'s htmx branch (`statuses.go:426-448`) when `status == store.Going && c.Date > today && slices.Contains(gr.Me.PushKinds, push.KindReminders)`. Never on load (every going card), never for today (no eve left), never without JS (push needs JS and a service worker: no plain-POST path to keep).
   - `partials.html` after the note (`:57`): `{{if .OfferPush}}<p class="note" data-push-offer hidden>Te rappeler la veille ? <button type="button" class="link" data-push-offer-on>Activer<span class="visually-hidden"> les notifications</span></button></p>{{end}}` (visible word starts the accessible name, WCAG 2.5.3; U+202F before `?`).
   - `layout.html:14`: `data-key="{{pushKey}}"` and `data-icon="{{static "icon-192.png"}}"` move from `#push` (`news.html:24`) onto the `push.js` `<script>`, so every member page has the VAPID key; `push.js` reads them from `document.currentScript` at load.
   - `push.js`: split `enable()` (`:81-104`) into a subscribe step returning `{state, message}`, used by the box (`show`) and the offer; keep a `pushState` set by `status()` (`:187-191`); reveal `[data-push-offer]` on `htmx:load` (and when `status` resolves) only while `pushState === "off"` (Web Push supported, not iPhone Safari outside the app, not denied, no row for this group in this browser: refresh 404). On success `setPushOff(false)`, every offer becomes « Notifications activées : on te rappellera la veille. », focus the tapped offer's `<p>` (`tabindex=-1`) and write the same text into `#answer-status` (present on the list, « À l'affiche », the concert page, « Quoi de neuf »). Denied: `messages.denied` in the offer. The first notification shows as on « Activer » (`:94-102`).
   - Docs: `design.md` « Answer outcomes » bullet, « Notifications sur cet appareil » (`:226-238`).
   - Proven by: new `TestPushOffer` in `statuses_test.go`, table over htmx answers: offer for « J'y vais » on an upcoming outing with `back` `list`, `affiche`, `concert`, `news`; none for « Ça m'intéresse », a cleared answer, an outing today or past, kinds without `reminders`, a no-JS POST (still 303). `TestPushKinds`' `#push` prefix (`push_test.go:218`) holds. `make verify-ui`: `status-htmx` (`verify-ui.mjs:383-427`) asserts `#c1 [data-push-offer]` visible (earlier push screens leave this browser off); a new `push-offer` screen clicks `[data-push-offer-on]`, waits for « Notifications activées », checks the bell no longer crossed (`bellOff(p, false)`), then turns it off from `/news` (`[data-push-off]`) so later screens start off; with `pushStub` `denied` or `ios`, no offer.

6. **Docs: slice 39 and later.md.**
   - `design.md`: slice 39 after `:670`, « Ratings and notifications »: items 1–5, no migration, the decisions above, « Out of scope » naming this plan's Dropped list.
   - ADR 0013: amendment line after `:11`: two opt-in kinds, the offer after « J'y vais ».
   - `later.md` « Notifications » (`:21-29`): drop the artists part of the first bullet (keep « Then, if a member finds it too much: let each member pick the venues »), the « Te rappeler la veille ? » sentence (keep the WhatsApp message), the « Quelqu'un te rejoint » bullet.
   - `later.md` « Uses of the ratings » (`:41-49`): drop « Worth doing first »; status becomes « **When:** ~30–50 ratings from ~6 members », keeping « If the rate stays near a third after slice 39, stop building on ratings ».
   - Proven by: read in the implementation review.

## Checks for the whole

- `make fmt`, `make test` (`TestStyleLiterals`, `TestCatalogue`, `TestDemo`, `wording_test.go`, `notify_test.go:131`), `make lint`.
- `make verify-ui` (axe, vnu, contrasts, group page weight < 40 000 B with the extra `push.js` bytes and the demo's ask); `make shots-diff` looked at.
- No migration, so no `prod-copy` run.
- Measure after deploy: `scripts/later-figures` (ratings, subscriptions), quoted with `make measure` in the merge commit.
- `make measure-scroll` not run: no shadow, filter or mask added.

## Dropped

- A dismiss (« Plus tard ») on the ask: needs a per-member, per-concert column; the 7-day window ends it.
- The ask on « Quoi de neuf » too: a second place for the same line, behind the bell.
- Swapping the past card when rating from the ask (out-of-band swap): folded, refreshed on next load.
- Own « sent » bookkeeping for « Après mes sorties »: `reminded_on` plus « dated yesterday » suffice.
- Hiding `joins` while `answers` is ticked: the dedupe makes it harmless.
- « Quelqu'un te rejoint » for « J'y vais » only: « Ça m'intéresse » on my outing is the friend worth persuading.
- An offer after « Ça m'intéresse »: not in scope.
- A no-JS fallback for the offer: push needs JS.

## Open questions

- A member who answered « J'y vais » but didn't go sees the ask for 7 days and gets one push. Should the ask also carry « Je n'y suis pas allé » (clearing the answer, which changes the group's « Y étaient »)? Cheap: `setStatus` renders `askBlock` for `ask=1`. Off unless the owner wants it.
