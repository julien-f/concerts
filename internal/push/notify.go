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

// Kinds a member can choose, in the settings' order: events, then KindNight.
const (
	KindAdded     = "added"     // « Nouveautés de notre liste »: added by hand, or an import's first answer
	KindAnswers   = "answers"   // « Toutes les réponses »
	KindJoins     = "joins"     // « Quelqu'un te rejoint »: answers on concerts I added or go to
	KindAffiche   = "affiche"   // « Nouveautés à l'affiche »
	KindReminders = "reminders" // « Rappels avant mes concerts »: the day before if going, 7 days before if interested
	KindAfter     = "after"     // « Après mes sorties »: the day after an unrated « J'y vais », to rate it
	KindTickets   = "tickets"   // « Places en trop »: spare places on a concert I'm interested in
	KindNight     = "night"     // « Aussi la nuit »: no event, sends the others from quietFrom to quietUntil too
)

// Kinds lists every kind, in the settings' order.
var Kinds = []string{KindAdded, KindAnswers, KindJoins, KindAffiche, KindReminders, KindAfter, KindTickets, KindNight}

const (
	lag             = time.Minute    // events this recent wait: a write may commit with an older time
	maxAge          = 24 * time.Hour // older events are dropped, as a push service would drop them
	quietFrom       = 22             // Paris hour from which nothing is sent…
	quietUntil      = 8              // …until this one
	remindFrom      = 10             // Paris hour from which reminders go
	interestedAhead = 7              // days before a concert one is interested in, its « tu y vas ? » reminder
	maxBody         = 2 << 10        // bytes of body text, so the payload stays in one record
	maxNamed        = 3              // added concerts or answers named one by one; more are counted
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
	URL   string `json:"url"` // path on this site: the concert, /n/<group id> for the group page, or StatusPage
}

// Night reports whether now is in the quiet hours, when only browsers with KindNight get anything.
func Night(now time.Time) bool {
	h := now.In(validate.Paris).Hour()
	return h >= quietFrom || h < quietUntil
}

// Notify sends each subscription, in one message, what happened in its group since the last run.
// At night, only to members with KindNight: the others' events wait for the first run after
// quietUntil, and reminders for remindFrom. The operator's source alerts go first, on their own
// and night too (alertOperator). It fails on a database error or when every send failed; one failed subscription is only logged.
func Notify(ctx context.Context, st *store.Store, s *Sender, now time.Time, log *slog.Logger) error {
	start := s.Now()
	paris := now.In(validate.Paris)
	night := Night(now)
	down := map[string]bool{} // hosts that timed out this run
	sent, gone, failed, err := alertOperator(ctx, st, s, down, log)
	if err != nil {
		return err
	}
	subs, err := st.Subscriptions(ctx) // after the alerts, which delete the subscriptions gone
	if err != nil {
		return err
	}
	today := validate.Today(now)
	tomorrow := paris.AddDate(0, 0, 1).Format(time.DateOnly)
	yesterday := paris.AddDate(0, 0, -1).Format(time.DateOnly)
	ahead := paris.AddDate(0, 0, interestedAhead).Format(time.DateOnly)
	to := now.Add(-lag)
	var (
		concerts = map[int64][]store.Concert{} // per group, for « Nouveautés à l'affiche »
		reminded = map[int64]bool{}            // per member: false while one of their reminders awaits a retry
		after    = map[int64]bool{}            // the same for « Après mes sorties »
	)
	for _, sub := range subs {
		if night && !slices.Contains(sub.Kinds, KindNight) {
			continue
		}
		from := sub.NotifiedUntil
		if oldest := now.Add(-maxAge); from.Before(oldest) {
			from = oldest
		}
		m := message{group: sub.GroupID}
		if from.Before(to) {
			if err := m.collect(ctx, st, sub, from, to, today, concerts, now); err != nil {
				return err
			}
		}
		day := !night && paris.Hour() >= remindFrom
		if slices.Contains(sub.Kinds, KindReminders) && day && sub.RemindedOn < today {
			if m.reminders, err = st.Answered(ctx, sub.GroupID, sub.MemberID, tomorrow, tomorrow, store.Going, false); err != nil {
				return err
			}
			if m.interested, err = st.Answered(ctx, sub.GroupID, sub.MemberID, ahead, ahead, store.Interested, false); err != nil {
				return err
			}
		}
		if slices.Contains(sub.Kinds, KindAfter) && day && sub.AfterOn < today {
			if m.after, err = st.Answered(ctx, sub.GroupID, sub.MemberID, yesterday, yesterday, store.Going, true); err != nil {
				return err
			}
		}
		if m.empty() {
			if from.Before(to) {
				if err := st.SetNotified(ctx, sub.ID, to); err != nil {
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
		if len(m.reminders)+len(m.interested) > 0 {
			markDone(reminded, sub.MemberID, out != Retry)
		}
		if len(m.after) > 0 {
			markDone(after, sub.MemberID, out != Retry)
		}
	}
	for _, x := range []struct {
		done map[int64]bool
		set  func(context.Context, int64, string) error
	}{{reminded, st.SetReminded}, {after, st.SetAfter}} {
		for id, ok := range x.done {
			if !ok {
				continue
			}
			if err := x.set(ctx, id, today); err != nil {
				return err
			}
		}
	}
	if sent+gone+failed > 0 {
		log.InfoContext(ctx, "notify", "sent", sent, "gone", gone, "failed", failed, "duration", s.Now().Sub(start).Round(time.Millisecond))
	}
	if failed > 0 && sent == 0 {
		return errors.New("every push failed")
	}
	return nil
}

// markDone records whether a member's device got its message: the member is done only once
// every device is, so one failing phone gets the message again with the others.
func markDone(done map[int64]bool, member int64, ok bool) {
	prev, seen := done[member]
	done[member] = ok && (prev || !seen)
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
	added      []store.PushEvent
	answers    []store.PushEvent
	affiche    []store.Concert   // new imports
	tickets    []store.PushEvent // spare places on a concert the member is interested in
	reminders  []store.PushEvent // « J'y vais » tomorrow
	interested []store.PushEvent // « Ça m'intéresse » in interestedAhead days
	after      []store.PushEvent // unrated « J'y vais » yesterday
}

func (m *message) collect(ctx context.Context, st *store.Store, sub store.Subscription, from, to time.Time, today string,
	concerts map[int64][]store.Concert, now time.Time,
) (err error) {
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
	// Every answer covers the joins, told once.
	answers := st.Answers
	if !slices.Contains(sub.Kinds, KindAnswers) {
		answers = st.Joins
	}
	if slices.Contains(sub.Kinds, KindAnswers) || slices.Contains(sub.Kinds, KindJoins) {
		if m.answers, err = answers(ctx, sub.GroupID, sub.MemberID, from, to, today); err != nil {
			return err
		}
		// A first answer already told as the concert entering « Notre liste » is not told twice.
		m.answers = slices.DeleteFunc(m.answers, func(a store.PushEvent) bool {
			return slices.ContainsFunc(m.added, func(e store.PushEvent) bool {
				return e.Status != "" && e.ID == a.ID && e.Member == a.Member
			})
		})
	}
	if slices.Contains(sub.Kinds, KindTickets) {
		if m.tickets, err = st.Tickets(ctx, sub.GroupID, sub.MemberID, from, to, today, true); err != nil {
			return err
		}
		// Spare places tell their member's « J'y vais » too.
		m.answers = slices.DeleteFunc(m.answers, func(a store.PushEvent) bool {
			return slices.ContainsFunc(m.tickets, func(e store.PushEvent) bool { return e.ID == a.ID && e.Member == a.Member })
		})
	}
	if slices.Contains(sub.Kinds, KindAffiche) {
		cs, ok := concerts[sub.GroupID]
		if !ok {
			if cs, err = st.Concerts(ctx, sub.GroupID); err != nil {
				return err
			}
			concerts[sub.GroupID] = cs
		}
		isNew := store.NewImports(cs, now)
		for _, c := range cs {
			if c.Date >= today && c.CreatedAt.After(from) && !c.CreatedAt.After(to) && isNew(c) {
				m.affiche = append(m.affiche, c)
			}
		}
	}
	return nil
}

func (m *message) empty() bool {
	return len(m.added)+len(m.answers)+len(m.affiche)+len(m.tickets)+len(m.reminders)+len(m.interested)+len(m.after) == 0
}

// payload merges the events into one notification: each kind's event, or its count when
// several, after the reminder of tomorrow's concerts. Tickets, rare and the most actionable,
// come first and are all named.
func (m *message) payload(group string) Payload {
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
	switch n := len(m.answers); {
	case n > maxNamed:
		news = append(news, strconv.Itoa(n)+" réponses")
	default:
		for _, e := range m.answers {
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
	if n := len(m.tickets) + len(m.added) + len(m.answers) + len(m.affiche); len(news) > 1 {
		body = fmt.Sprintf("%d nouveautés%s: %s", n, nnbsp, body)
	}
	var reminders []string
	if len(m.reminders) > 0 {
		reminders = append(reminders, "Demain"+nnbsp+": "+concertList(m.reminders))
	}
	if len(m.interested) > 0 {
		reminders = append(reminders, "Dans "+strconv.Itoa(interestedAhead)+" jours"+nnbsp+": "+concertList(m.interested)+". Tu y vas"+nnbsp+"?")
	}
	if len(m.after) > 0 {
		artists := make([]string, len(m.after))
		for i, e := range m.after {
			artists[i] = e.Artist
		}
		reminders = append(reminders, "Alors, "+FrList(artists)+" hier"+nnbsp+"?")
	}
	if body != "" {
		reminders = append(reminders, body)
	}
	body = ""
	for i, part := range reminders {
		if i > 0 && !strings.HasSuffix(body, "?") {
			body += "."
		}
		if i > 0 {
			body += " "
		}
		body += part
	}

	url := "/n/" + strconv.FormatInt(m.group, 10)
	tokens := map[string]bool{}
	for _, es := range [][]store.PushEvent{m.added, m.answers, m.tickets, m.reminders, m.interested, m.after} {
		for _, e := range es {
			tokens[e.Token] = true
		}
	}
	switch {
	case len(tokens) == 1 && len(m.affiche) == 0:
		for t := range tokens {
			url = "/c/" + t
		}
	case len(tokens) == 0:
		url += NewAtVenues
	// Reminders only stay on the main screen: « Quoi de neuf » lists none of my « J'y vais ».
	case len(m.added) > 0 || len(m.answers) > 0 || len(m.tickets) > 0 || len(m.affiche) > 0:
		url += News
	}
	return Payload{Title: group, Body: cut(body, maxBody), URL: url}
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

// concertList names each concert with its time and venue: « Pomme (20 h, La Cigale), Zaz (La Source) ».
func concertList(es []store.PushEvent) string {
	concerts := make([]string, len(es))
	for i, e := range es {
		where := e.Venue
		if e.Time != "" {
			where = validate.FrTime(e.Time) + ", " + where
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
