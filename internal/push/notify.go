package push

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	neturl "net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"concerts/internal/store"
	"concerts/internal/validate"
)

// Kinds stored in a member's setting (ADR 0019). KindTodo is in every list but « Rien pour ce groupe » (”).
const (
	KindTodo     = "todo"     // « À faire », no checkbox: reminders, spare places, changes to my « J'y vais », the day after
	KindAdded    = "added"    // « Sorties ajoutées à notre liste »: added by hand, or an import's first answer
	KindActivity = "activity" // « Activités sur mes sorties »: others' answers and changes on concerts I go to or am interested in
	KindAffiche  = "affiche"  // « Nouveautés des salles suivies »: always in the daily run
	KindDigest   = "digest"   // « Résumé »: added and activity in the daily run; without it, « Tout de suite »
)

// Kinds lists the « Pour info » choices, in the settings' order.
var Kinds = []string{KindAdded, KindActivity, KindAffiche, KindDigest}

const (
	lag             = time.Minute    // events this recent wait: a write may commit with an older time
	maxAge          = 24 * time.Hour // older events are dropped, as a push service would drop them
	dailyAt         = 10             // Paris hour of the daily run, which ends its window
	interestedAhead = 7              // days before a concert one is interested in, its « tu y vas ? » reminder
	maxBody         = 2 << 10        // bytes of body text, so the payload stays in one record
	maxNamed        = 3              // changes, added concerts or answers named one by one; more are counted
)

// NewAtVenues is « À l'affiche » limited to its new imports, under the group page and /n/<group id>:
// a notification of those only opens /n/<group id>NewAtVenues, which keeps it.
const NewAtVenues = "/listings?new=1"

// News is « Quoi de neuf », under the group page and /n/<group id>: a notification merging several
// events opens it, where a swiped notification's events are found again.
const News = "/news"

// nnbsp is the narrow no-break space French typography puts before « : ».
const nnbsp = "\xe2\x80\xaf"

// Payload is what the service worker reads from a push message.
type Payload struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	URL   string `json:"url"` // path on this site: the concert, /n/<group id> for the group page (+ News, NewAtVenues or Feedback), or StatusPage (alertURL, feedbackURL)
}

// Notify sends each subscription, in one message, what happened in its group since the last run:
// at once, from its cursor, spare places and members' changes (« À faire »), the operator's answers to the
// member's messages, and in « Tout de suite » the « Pour info » news; once a day from dailyAt, over the day's
// fixed window, the reminders, the sync's changes, the venues' news and in « Résumé » the other news. The
// operator's source alerts, then the members' messages to them, go first, on their own (alertOperator,
// tellFeedback). It fails on a database error or when every send failed; one failed subscription is only logged.
func Notify(ctx context.Context, st *store.Store, s *Sender, now time.Time, log *slog.Logger) error {
	start := s.Now()
	down := map[string]bool{} // hosts that timed out this run
	opSent, opGone, opFailed, err := alertOperator(ctx, st, s, now, down, log)
	if err != nil {
		return err
	}
	fbSent, fbGone, fbFailed, err := tellFeedback(ctx, st, s, down, log)
	if err != nil {
		return err
	}
	opSent, opGone, opFailed = opSent+fbSent, opGone+fbGone, opFailed+fbFailed
	var sent, gone, failed int         // members' browsers alone, recorded for /status
	subs, err := st.Subscriptions(ctx) // after the operator's messages, which delete the subscriptions gone
	if err != nil {
		return err
	}
	d := newDay(now)
	to := now.Add(-lag)
	concerts := map[int64][]store.Concert{} // per group, for « Nouveautés des salles suivies »
	for _, sub := range subs {
		from := sub.NotifiedUntil
		if oldest := now.Add(-maxAge); from.Before(oldest) {
			from = oldest
		}
		m := message{group: sub.GroupID}
		if from.Before(to) {
			if err := m.atOnce(ctx, st, sub, from, to, d.today); err != nil {
				return err
			}
		}
		daily := d.due && sub.DailyOn < d.today
		if daily {
			if err := m.daily(ctx, st, sub, d, concerts, now); err != nil {
				return err
			}
		}
		if m.empty() {
			if from.Before(to) {
				if err := st.SetNotified(ctx, sub.ID, to); err != nil {
					return err
				}
			}
			if daily {
				if err := st.SetDaily(ctx, sub.ID, d.today); err != nil {
					return err
				}
			}
			continue
		}
		body, err := json.Marshal(m.payload(sub.GroupName))
		if err != nil {
			return err
		}
		// One hanging push service must not use up the unit's time limit before the others' turn.
		host := hostOf(sub.Endpoint)
		out, err := Retry, fmt.Errorf("push to %s: skipped, timed out earlier in this run", host)
		if !down[host] {
			out, err = s.Send(ctx, sub.Endpoint, sub.P256dh, sub.Auth, body)
			if ne := net.Error(nil); errors.As(err, &ne) && ne.Timeout() {
				down[host] = true
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		until := to
		switch out {
		case Sent:
			sent++
		case Gone:
			gone++
			if err := st.DeleteSubscription(ctx, sub.ID); err != nil {
				return err
			}
			continue
		case Rejected:
			failed++
			log.WarnContext(ctx, "push rejected, message dropped", "group", sub.GroupID, "err", err)
		case Retry:
			failed++
			log.WarnContext(ctx, "push failed, retrying next run", "group", sub.GroupID, "err", err)
			until = from // events older than maxAge go anyway
		}
		if until.After(sub.NotifiedUntil) {
			if err := st.SetNotified(ctx, sub.ID, until); err != nil {
				return err
			}
		}
		if daily && out != Retry { // this device alone retries the daily run
			if err := st.SetDaily(ctx, sub.ID, d.today); err != nil {
				return err
			}
		}
	}
	if sent+gone+failed > 0 {
		if err := st.RecordPushRun(ctx, sent, gone, failed); err != nil {
			return err
		}
	}
	allSent, allGone, allFailed := sent+opSent, gone+opGone, failed+opFailed
	if allSent+allGone+allFailed > 0 {
		log.InfoContext(ctx, "notify", "sent", allSent, "gone", allGone, "failed", allFailed, "duration", s.Now().Sub(start).Round(time.Millisecond))
	}
	if allFailed > 0 && allSent == 0 {
		return errors.New("every push failed")
	}
	return nil
}

// day is a run's Paris dates and its daily window.
type day struct {
	today, tomorrow, yesterday, ahead string
	due                               bool      // from dailyAt: the daily run is due, for subscriptions without it today
	from, to                          time.Time // the daily window: (yesterday dailyAt, today dailyAt], both lag earlier
}

// newDay returns now's day. The window is shifted by lag so the dailyAt run still sends at dailyAt while a
// write stamped just before lands in the next window; on a clock change day it lasts 23 or 25 h.
func newDay(now time.Time) day {
	paris := now.In(validate.Paris)
	y, mo, dd := paris.Date()
	at := time.Date(y, mo, dd, dailyAt, 0, 0, 0, validate.Paris)
	return day{
		today:     validate.Today(now),
		tomorrow:  paris.AddDate(0, 0, 1).Format(time.DateOnly),
		yesterday: paris.AddDate(0, 0, -1).Format(time.DateOnly),
		ahead:     paris.AddDate(0, 0, interestedAhead).Format(time.DateOnly),
		due:       !now.Before(at),
		from:      time.Date(y, mo, dd-1, dailyAt, 0, 0, 0, validate.Paris).Add(-lag),
		to:        at.Add(-lag),
	}
}

func hostOf(endpoint string) string {
	if u, err := neturl.Parse(endpoint); err == nil {
		return u.Host
	}
	return ""
}

// message is one subscription's events of a run.
type message struct {
	group      int64
	changes    []store.Change    // moves, deletions and restores of concerts the member answered
	added      []store.PushEvent // sorties ajoutées
	answers    []store.PushEvent // others' answers on concerts the member answered
	affiche    []store.Concert   // new imports
	tickets    []store.PushEvent // spare places on a concert the member is interested in
	reminders  []store.PushEvent // « J'y vais » tomorrow
	interested []store.PushEvent // « Ça m'intéresse » in interestedAhead days
	after      []store.PushEvent // unrated « J'y vais » yesterday
	replies    []store.Feedback  // the member's messages the operator answered
}

// atOnce collects the events in (from, to] sent at once: spare places and members' changes to a concert
// the member goes to (« À faire »), the operator's answers not seen yet; in « Tout de suite », the news and changes to one they're interested in.
func (m *message) atOnce(ctx context.Context, st *store.Store, sub store.Subscription, from, to time.Time, today string) (err error) {
	has := func(k string) bool { return slices.Contains(sub.Kinds, k) }
	if has(KindTodo) {
		if m.tickets, err = st.Tickets(ctx, sub.GroupID, sub.MemberID, from, to, today, true); err != nil {
			return err
		}
		// Not a kind of its own: whoever wrote waits for the answer, unless « Rien pour ce groupe ».
		if m.replies, err = st.UnseenAnswers(ctx, sub.GroupID, sub.MemberID, from, to); err != nil {
			return err
		}
	}
	now := !has(KindDigest)
	if err := m.addChanges(ctx, st, sub, from, to, today, false, has(KindTodo), now && has(KindActivity)); err != nil {
		return err
	}
	if now {
		return m.news(ctx, st, sub, from, to, today)
	}
	return nil
}

// daily collects the daily run's events: the reminders and the sync's changes (« À faire »), the venues'
// news, and in « Résumé » the news and members' changes to concerts the member is interested in.
func (m *message) daily(ctx context.Context, st *store.Store, sub store.Subscription, d day, concerts map[int64][]store.Concert, now time.Time) (err error) {
	has := func(k string) bool { return slices.Contains(sub.Kinds, k) }
	if has(KindTodo) {
		if m.reminders, err = st.Answered(ctx, sub.GroupID, sub.MemberID, d.tomorrow, d.tomorrow, store.Going, false); err != nil {
			return err
		}
		if m.interested, err = st.Answered(ctx, sub.GroupID, sub.MemberID, d.ahead, d.ahead, store.Interested, false); err != nil {
			return err
		}
		if m.after, err = st.Answered(ctx, sub.GroupID, sub.MemberID, d.yesterday, d.yesterday, store.Going, true); err != nil {
			return err
		}
	}
	if err := m.addChanges(ctx, st, sub, d.from, d.to, d.today, true, has(KindTodo), has(KindActivity)); err != nil {
		return err
	}
	if has(KindDigest) {
		if err := m.addChanges(ctx, st, sub, d.from, d.to, d.today, false, false, has(KindActivity)); err != nil {
			return err
		}
		if err := m.news(ctx, st, sub, d.from, d.to, d.today); err != nil {
			return err
		}
	}
	if has(KindAffiche) {
		cs, ok := concerts[sub.GroupID]
		if !ok {
			if cs, err = st.Concerts(ctx, sub.GroupID); err != nil {
				return err
			}
			concerts[sub.GroupID] = cs
		}
		isNew := store.NewImports(cs, now)
		for _, c := range cs {
			if c.Date >= d.today && c.CreatedAt.After(d.from) && !c.CreatedAt.After(d.to) && isNew(c) {
				m.affiche = append(m.affiche, c)
			}
		}
	}
	return nil
}

// addChanges adds the changes in (from, to], the sync's or the members', to concerts the member goes to
// if going, and to those they're interested in if interested.
func (m *message) addChanges(ctx context.Context, st *store.Store, sub store.Subscription, from, to time.Time, today string,
	bySync, going, interested bool,
) error {
	if !going && !interested {
		return nil
	}
	cs, err := st.Changes(ctx, sub.GroupID, sub.MemberID, from, to, today, bySync)
	if err != nil {
		return err
	}
	for _, c := range cs {
		if c.Status == store.Going && going || c.Status == store.Interested && interested {
			m.changes = append(m.changes, c)
		}
	}
	return nil
}

// news collects the « Pour info » events in (from, to]: concerts added, and others' answers.
func (m *message) news(ctx context.Context, st *store.Store, sub store.Subscription, from, to time.Time, today string) (err error) {
	if slices.Contains(sub.Kinds, KindAdded) {
		added, err := st.Added(ctx, sub.GroupID, sub.MemberID, from, to, today)
		if err != nil {
			return err
		}
		first, err := st.FirstAnswers(ctx, sub.GroupID, sub.MemberID, from, to, today)
		if err != nil {
			return err
		}
		// Both oldest first; stable, so a concert added by hand comes before an answer of the same second.
		m.added = slices.Concat(added, first)
		slices.SortStableFunc(m.added, func(a, b store.PushEvent) int { return a.At.Compare(b.At) })
	}
	if slices.Contains(sub.Kinds, KindActivity) {
		if m.answers, err = st.Activity(ctx, sub.GroupID, sub.MemberID, from, to, today); err != nil {
			return err
		}
	}
	return nil
}

func (m *message) empty() bool {
	return len(m.changes)+len(m.added)+len(m.answers)+len(m.affiche)+len(m.tickets)+len(m.reminders)+len(m.interested)+len(m.after)+len(m.replies) == 0
}

// payload merges the events into one notification: the changes first, then the reminders, the operator's
// answer, then each news kind's event, or its count when several. Tickets, rare and the most actionable,
// come first among the news and are all named.
func (m *message) payload(group string) Payload {
	// A first answer already told as the concert entering « Notre liste » is not told twice; spare places
	// tell their member's « J'y vais » too.
	answers := slices.DeleteFunc(slices.Clone(m.answers), func(a store.PushEvent) bool {
		return slices.ContainsFunc(m.added, func(e store.PushEvent) bool { return e.Status != "" && e.ID == a.ID && e.Member == a.Member }) ||
			slices.ContainsFunc(m.tickets, func(e store.PushEvent) bool { return e.ID == a.ID && e.Member == a.Member })
	})
	var news []string
	for _, e := range m.tickets {
		news = append(news, Describe(e))
	}
	switch n := len(m.added); {
	case n > maxNamed:
		news = append(news, strconv.Itoa(n)+" sorties ajoutées")
	case n > 0:
		// A member's concerts added by hand share one line; a first answer to an import is worded
		// as an answer.
		var byMember lines
		for _, e := range m.added {
			if e.Status != "" {
				news = append(news, Describe(e))
				continue
			}
			news = byMember.add(news, e.Member, e.Artist)
		}
		byMember.fill(news, " a ajouté ")
	}
	switch n := len(answers); {
	case n > maxNamed:
		news = append(news, strconv.Itoa(n)+" réponses")
	default:
		for _, e := range answers {
			news = append(news, Describe(e))
		}
	}
	switch n := len(m.affiche); {
	case n > maxNamed:
		news = append(news, strconv.Itoa(n)+" nouvelles sorties à l'affiche")
	case n > 0:
		var byVenue lines
		for _, c := range m.affiche {
			news = byVenue.add(news, c.Venue, c.Artist)
		}
		byVenue.fill(news, " a annoncé ")
	}
	body := strings.Join(news, ", ")
	if n := len(m.tickets) + len(m.added) + len(answers) + len(m.affiche); len(news) > 1 {
		body = fmt.Sprintf("%d nouveautés%s: %s", n, nnbsp, body)
	}
	var parts []string
	if len(m.reminders) > 0 {
		parts = append(parts, "Demain"+nnbsp+": "+concertList(m.reminders))
	}
	if len(m.interested) > 0 {
		parts = append(parts, "Dans "+strconv.Itoa(interestedAhead)+" jours"+nnbsp+": "+concertList(m.interested)+". Tu y vas"+nnbsp+"?")
	}
	if len(m.after) > 0 {
		artists := make([]string, len(m.after))
		for i, e := range m.after {
			artists[i] = e.Artist
		}
		parts = append(parts, "Alors, "+FrList(artists)+" hier"+nnbsp+"?")
	}
	if len(m.replies) > 0 {
		parts = append(parts, describeReplies(m.replies))
	}
	if body != "" {
		parts = append(parts, body)
	}
	var changes []string
	for _, c := range m.changes[:min(len(m.changes), maxNamed)] {
		changes = append(changes, describeChange(c))
	}
	switch n := len(m.changes) - maxNamed; {
	case n == 1:
		changes = append(changes, "Et 1 autre changement")
	case n > 1:
		changes = append(changes, "Et "+strconv.Itoa(n)+" autres changements")
	}
	body = cut(sentences(append(changes, parts...)), maxBody)

	url := "/n/" + strconv.FormatInt(m.group, 10)
	tokens := map[string]bool{}
	for _, es := range [][]store.PushEvent{m.added, answers, m.tickets, m.reminders, m.interested, m.after} {
		for _, e := range es {
			tokens[e.Token] = true
		}
	}
	var deleted []int64 // their page is a 404: the group page's banner offers the undo
	for _, c := range m.changes {
		if c.Kind == store.Deleted {
			deleted = append(deleted, c.ID)
		} else {
			tokens[c.Token] = true
		}
	}
	switch {
	case len(tokens)+len(deleted) == 1 && len(m.affiche) == 0:
		for t := range tokens {
			url = "/c/" + t
		}
		for _, id := range deleted {
			url += "?deleted=" + strconv.FormatInt(id, 10)
		}
	case len(tokens)+len(deleted)+len(m.affiche) == 0: // the replies alone
		url += Feedback
	case len(tokens)+len(deleted) == 0:
		url += NewAtVenues
	// Reminders only stay on the main screen: « Quoi de neuf » lists none of them.
	case len(m.changes) > 0 || len(m.added) > 0 || len(answers) > 0 || len(m.tickets) > 0 || len(m.affiche) > 0:
		url += News
	}
	return Payload{Title: group, Body: body, URL: url}
}

// sentences joins parts as sentences: a period after each that ends without punctuation, then a space.
func sentences(parts []string) string {
	var body string
	for _, part := range parts {
		if part == "" {
			continue
		}
		if last, _ := utf8.DecodeLastRuneInString(body); body != "" && !strings.ContainsRune(".!?…", last) {
			body += "."
		}
		if body != "" {
			body += " "
		}
		body += part
	}
	return body
}

// describeChange phrases a change, as notifications show it: « Tom a modifié Pomme : jeu. 8 janv. (20 h,
// La Cigale) »; without an author (the sync, or a member since deleted), « Changement pour Pomme : … »; its
// venue's notices, « Pomme est annulé (jeu. 8 janv., 20 h, La Cigale) ».
func describeChange(c store.Change) string {
	when := validate.FrDate(c.Date) + " (" + c.Venue + ")"
	if c.Time != "" {
		when = validate.FrDate(c.Date) + " (" + validate.FrTime(c.Time) + ", " + c.Venue + ")"
	}
	switch {
	case c.Kind == store.Cancelled:
		return c.Artist + " est annulé (" + strings.Replace(when, " (", ", ", 1)
	case c.Kind == store.Postponed && c.Rescheduled:
		return c.Artist + " est reporté au " + when
	case c.Kind == store.Postponed:
		return c.Artist + " est reporté" + nnbsp + ": vérifie la date"
	case c.Kind == store.Withdrawn:
		return c.Artist + " est finalement maintenu" + nnbsp + ": " + when
	case c.Kind == store.Deleted && c.Member == "":
		return "Sortie supprimée" + nnbsp + ": " + c.Artist
	case c.Kind == store.Deleted:
		return c.Member + " a supprimé " + c.Artist
	case c.Kind == store.Restored && c.Member == "":
		return "Sortie remise" + nnbsp + ": " + c.Artist + ", " + when
	case c.Kind == store.Restored:
		return c.Member + " a remis " + c.Artist + nnbsp + ": " + when
	case c.Member == "":
		return "Changement pour " + c.Artist + nnbsp + ": " + when
	}
	return c.Member + " a modifié " + c.Artist + nnbsp + ": " + when
}

// lines gathers items under one line per key, placed where the key's first item came.
type lines struct {
	at    map[string]int
	items map[string][]string
}

// add returns news with a placeholder line for key if it has none yet.
func (l *lines) add(news []string, key, item string) []string {
	if l.at == nil {
		l.at, l.items = map[string]int{}, map[string][]string{}
	}
	if _, ok := l.at[key]; !ok {
		l.at[key] = len(news)
		news = append(news, "")
	}
	l.items[key] = append(l.items[key], item)
	return news
}

// fill writes each key's line: « key verb A, B et C ».
func (l *lines) fill(news []string, verb string) {
	for key, i := range l.at {
		news[i] = key + verb + FrList(l.items[key])
	}
}

// Describe phrases one added concert, answer or ticket, as notifications show it.
func Describe(e store.PushEvent) string {
	switch e.Ticket {
	case "":
	case store.Spare1:
		return e.Member + " a une place en trop pour " + e.Artist
	default:
		return e.Member + " a " + strings.TrimPrefix(e.Ticket, "spare") + " places en trop pour " + e.Artist
	}
	switch e.Status {
	case store.Going:
		return e.Member + " va à " + e.Artist
	case store.Interested:
		return e.Artist + " intéresse " + e.Member
	}
	return e.Member + " a ajouté " + e.Artist
}

// concertList names each concert with its time and venue: « Pomme (20 h, La Cigale), Zaz (La Source) », and
// its venue's notice when its date is in doubt.
func concertList(es []store.PushEvent) string {
	concerts := make([]string, len(es))
	for i, e := range es {
		where := e.Venue
		if e.Time != "" {
			where = validate.FrTime(e.Time) + ", " + where
		}
		switch {
		case e.VenueNotice == store.Postponed && !e.Rescheduled:
			where += nnbsp + "; reporté, vérifie la date"
		case e.VenueNotice == store.Gone:
			where += nnbsp + "; la salle ne l'annonce plus, vérifie auprès d'elle"
		}
		concerts[i] = e.Artist + " (" + where + ")"
	}
	return strings.Join(concerts, ", ")
}

// FrList joins items the French way: « A », « A et B », « A, B et C ».
func FrList(items []string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " et " + items[len(items)-1]
}

// cut shortens s to at most n bytes, on a UTF-8 boundary, ending with « … » when it cut.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	const ellipsis = "…"
	i := n - len(ellipsis)
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	return s[:i] + ellipsis
}
