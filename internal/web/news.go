package web

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"concerts/internal/store"
	"concerts/internal/validate"
)

// newsDays is how far « Cette semaine » looks back and « Bientôt » ahead.
const newsDays = 7

// newsBlock is a concert of « Quoi de neuf »: of « Bientôt », with my answers; of « Cette semaine »,
// why it is there and its status lines, as on its card.
type newsBlock struct {
	store.PushEvent        // the concert's fields; of « Cette semaine », its newest event's
	When            string // « jeu. 2 juil. · 20 h, La Cigale »
	Href            string // « Cette semaine »: the concert, or for a deleted one the group page's banner
	Why             string // « modifiée par Léa · ajoutée par Tom · Nina, Inès ont répondu · hier »
	New             bool   // « Cette semaine »: newer than what the member was last shown
	Lines           []statusLine
	Statuses        statusBlock // « Bientôt »: my answer buttons, as on the cards
}

type newsPage struct {
	*groupRequest
	Soon []newsBlock // « Ça m'intéresse » from tomorrow to newsDays ahead
	week
	Blocks      []newsBlock  // week.Events by concert, ordered by each one's newest
	SeenUpTo    string       // what this page shows as seen, stored by the server and by its bell in the browser
	NewCountNew bool         // the « N nouvelles sorties » line has an import newer than what the member was last shown
	AfficheLink bool         // as homePage's: « Nouveautés à l'affiche » among the kinds
	PushScope   *pushScope   // nil: the kinds alone, the account's
	Agenda      *agendaLinks // my calendar feed, nil without one
	AgendaNew   bool         // the banner after « Nouvelle adresse »
}

// news is « Quoi de neuf »: what others did this week, my concerts soon, and the push settings.
func (s *server) news(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	ctx := r.Context()
	now := s.now()
	paris := now.In(validate.Paris)
	today := validate.Today(now)
	date := func(days int) string { return paris.AddDate(0, 0, days).Format(time.DateOnly) }
	p := &newsPage{groupRequest: gr}
	var err error
	if p.PushScope, err = s.newPushScope(ctx, gr); err != nil {
		s.fail(w, r, err)
		return
	}
	if gr.Me.FeedToken != "" {
		p.Agenda = s.agendaLinks(gr.Me.FeedToken)
		if r.URL.Query().Has("agenda") {
			p.AgendaNew, p.Notice = true, "Nouvelle adresse créée"
		}
	}

	soon, err := s.store.Answered(ctx, gr.Group.ID, gr.Me.ID, date(1), date(newsDays), store.Interested, false)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for _, e := range soon {
		b := s.newsBlock(e)
		// Answered lists my « Ça m'intéresse »: the buttons need nothing more.
		mine := []store.Status{{ConcertID: e.ID, Member: *gr.Me, Status: store.Interested}}
		b.Statuses = newStatusBlock(gr, nil, store.Concert{ID: e.ID, Artist: e.Artist}, mine, "news", true)
		p.Soon = append(p.Soon, b)
	}

	cs, err := s.store.Concerts(ctx, gr.Group.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	followed, err := s.store.Followed(ctx, gr.Group.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p.AfficheLink = afficheLink(cs, followed, today)
	if p.week, err = s.week(r.Context(), gr, cs, followed); err != nil {
		s.fail(w, r, err)
		return
	}
	// What's newer than what the member was last shown gets a dot.
	prev := gr.Me.NewsSeenAt
	isNew := func(at time.Time) bool { return at.UTC().Format(time.RFC3339) > prev }
	p.NewCountNew = p.NewCount > 0 && isNew(p.newestImport)
	// render stores what the page shows once nothing can fail before it: up to the last elapsed second, since
	// times are whole seconds and an event later in this one would read as seen. Not on HEAD, nor when
	// « Nouvelle adresse » reloads the page while the member reads it; a failure only leaves a stale dot.
	render := func() {
		p.SeenUpTo = min(p.Latest, now.Add(-time.Second).UTC().Format(time.RFC3339))
		if r.Method == http.MethodGet && !r.URL.Query().Has("agenda") && p.SeenUpTo > prev {
			if err := s.store.SetNewsSeen(ctx, gr.Me.ID, p.SeenUpTo); err != nil {
				s.log.WarnContext(ctx, "news seen", "err", err)
			}
		}
		s.render(w, r, http.StatusOK, "news", p)
	}
	if len(p.Events) == 0 {
		render()
		return
	}
	ss, err := s.store.Statuses(ctx, gr.Group.ID, 0)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	roster, err := s.roster(ctx, gr.Group.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	statuses := map[int64][]store.Status{} // by concert id
	for _, st := range ss {
		statuses[st.ConcertID] = append(statuses[st.ConcertID], st)
	}
	events := map[int64][]store.Change{} // by concert id, newest first
	for _, e := range p.Events {
		if events[e.ID] == nil {
			b := s.newsBlock(e.PushEvent)
			b.Href = "/c/" + e.Token
			if e.Kind == store.Deleted { // its page is a 404: the banner offers the undo
				b.Href = gr.Base + "?deleted=" + strconv.FormatInt(e.ID, 10)
			}
			b.Lines = statusLines(roster, statuses[e.ID], gr.Me.ID, true)
			b.New = isNew(e.At)
			p.Blocks = append(p.Blocks, b)
		}
		events[e.ID] = append(events[e.ID], e)
	}
	for i, b := range p.Blocks {
		day := b.At.In(validate.Paris).Format(time.DateOnly)
		switch day {
		case today:
			day = "aujourd'hui"
		case date(-1):
			day = "hier"
		default:
			day = s.frDate(day)
		}
		p.Blocks[i].Why = strings.Join(append(why(events[b.ID]), day), " · ")
	}
	render()
}

// why names who acted this week on one concert, from its events: first its changes, « modifiée par Léa »
// (« modifiée » by the sync or a member since deleted), « supprimée », « remise », then « ajoutée par Tom »,
// « Nina, Inès ont répondu », « Sam a des places en trop ». A member named for adding it or for
// spare places is not named again for an answer, which the status lines show.
func why(events []store.Change) []string {
	var added, answered, spare []string
	changes := map[string][]string{} // by kind, their authors
	for _, e := range events {
		switch {
		case e.Kind != "":
			changes[e.Kind] = append(changes[e.Kind], e.Member)
		case e.Ticket != "":
			spare = append(spare, e.Member)
		case e.Status != "":
			answered = append(answered, e.Member)
		default:
			added = append(added, e.Member)
		}
	}
	spare = uniq(spare)
	answered = slices.DeleteFunc(uniq(answered), func(m string) bool {
		return slices.Contains(added, m) || slices.Contains(spare, m)
	})
	var out []string
	for _, k := range []struct{ kind, done string }{{store.Deleted, "supprimée"}, {store.Restored, "remise"}, {store.Moved, "modifiée"}} {
		if authors, ok := changes[k.kind]; ok {
			authors = slices.DeleteFunc(uniq(authors), func(m string) bool { return m == "" })
			if len(authors) > 0 {
				k.done += " par " + strings.Join(authors, ", ")
			}
			out = append(out, k.done)
		}
	}
	if len(added) > 0 {
		out = append(out, "ajoutée par "+added[0])
	}
	plural := func(names []string, one, many string) {
		switch len(names) {
		case 0:
		case 1:
			out = append(out, names[0]+" "+one)
		default:
			out = append(out, strings.Join(names, ", ")+" "+many)
		}
	}
	plural(answered, "a répondu", "ont répondu")
	plural(spare, "a des places en trop", "ont des places en trop")
	return out
}

// uniq is names without repeats, in their first order.
func uniq(names []string) []string {
	var out []string
	for _, n := range names {
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

func (s *server) newsBlock(e store.PushEvent) newsBlock {
	return newsBlock{PushEvent: e, When: s.when(store.Concert{Date: e.Date, Time: e.Time}) + ", " + e.Venue}
}

// week is « Cette semaine », which the bell's dot also tells about.
type week struct {
	Events   []store.Change // of the last newsDays, newest first: others' added concerts, answers and tickets (Kind ""), and changes to concerts I answered
	NewCount int            // « Nouveau » imports, where the group follows a venue
	Latest   string         // RFC 3339 UTC time of the newest event or new import, "" if none

	newestImport time.Time // of the NewCount imports
}

// A change made before I answered a concert shows up once I answer, possibly older than what I was last
// shown: listed without a dot, rare enough.

// week gathers gr.Me's week from the group's live concerts cs and followed venues.
func (s *server) week(ctx context.Context, gr *groupRequest, cs []store.Concert, followed []string) (week, error) {
	now := s.now()
	today := validate.Today(now)
	from := now.Add(-newsDays * 24 * time.Hour)
	added, err := s.store.Added(ctx, gr.Group.ID, gr.Me.ID, from, now, today)
	if err != nil {
		return week{}, err
	}
	answers, err := s.store.Answers(ctx, gr.Group.ID, gr.Me.ID, from, now, today)
	if err != nil {
		return week{}, err
	}
	// Every member's tickets: this page is looked at, not pushed, as every answer is listed.
	tickets, err := s.store.Tickets(ctx, gr.Group.ID, gr.Me.ID, from, now, today, false)
	if err != nil {
		return week{}, err
	}
	// Members' and the sync's: this page is looked at, so whatever the member's kinds.
	moves, err := s.store.Changes(ctx, gr.Group.ID, gr.Me.ID, from, now, today, false)
	if err != nil {
		return week{}, err
	}
	syncMoves, err := s.store.Changes(ctx, gr.Group.ID, gr.Me.ID, from, now, today, true)
	if err != nil {
		return week{}, err
	}
	// All oldest first: reversed, a concert's change comes before its ticket, its answer, then its adding, at the same second.
	var wk week
	for _, e := range slices.Concat(added, answers, tickets) {
		wk.Events = append(wk.Events, store.Change{PushEvent: e})
	}
	wk.Events = slices.Concat(wk.Events, moves, syncMoves)
	slices.Reverse(wk.Events)
	slices.SortStableFunc(wk.Events, func(a, b store.Change) int {
		return cmp.Or(b.At.Compare(a.At), cmp.Compare(b.ID, a.ID))
	})
	var latest time.Time
	if len(wk.Events) > 0 {
		latest = wk.Events[0].At
	}
	isNew := store.NewImports(cs, now)
	for _, c := range cs {
		if len(followed) > 0 && c.Date >= today && isNew(c) {
			wk.NewCount++
			if c.CreatedAt.After(wk.newestImport) {
				wk.newestImport = c.CreatedAt
			}
			if c.CreatedAt.After(latest) {
				latest = c.CreatedAt
			}
		}
	}
	if !latest.IsZero() {
		wk.Latest = latest.UTC().Format(time.RFC3339)
	}
	return wk, nil
}
