package web

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"time"

	"concerts/internal/push"
	"concerts/internal/store"
	"concerts/internal/validate"
)

// newsDays is how far « Cette semaine » looks back and « Bientôt » ahead.
const newsDays = 7

// newsItem is a line of « Quoi de neuf »: an event, or a concert of « Bientôt ».
type newsItem struct {
	store.PushEvent
	Text     string      // the link's text
	When     string      // « jeu. 2 juil. · 20 h, La Cigale »
	Statuses statusBlock // « Bientôt »: my answer buttons, as on the cards
}

type newsDay struct {
	Label string // « Aujourd'hui », « Hier », « lun. 30 nov. »
	Items []newsItem
}

type newsPage struct {
	*groupRequest
	Soon []newsItem // « Ça m'intéresse » from tomorrow to newsDays ahead
	week
	Days        []newsDay // week.Events by Paris day
	AfficheLink bool      // as homePage's: « Nouveautés à l'affiche » among the kinds
}

// news is « Quoi de neuf »: what others did this week, my concerts soon, and the push settings.
func (s *server) news(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	ctx := r.Context()
	now := s.now()
	paris := now.In(validate.Paris)
	today := validate.Today(now)
	date := func(days int) string { return paris.AddDate(0, 0, days).Format(time.DateOnly) }
	p := &newsPage{groupRequest: gr}

	soon, err := s.store.Answered(ctx, gr.Group.ID, gr.Me.ID, date(1), date(newsDays), store.Interested)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for _, e := range soon {
		it := s.newsItem(e)
		it.Text = e.Artist + " · " + it.When + "\u202f: tu y vas\u202f?"
		// Answered lists my « Ça m'intéresse »: the buttons need nothing more.
		mine := []store.Status{{ConcertID: e.ID, Member: *gr.Me, Status: store.Interested}}
		it.Statuses = newStatusBlock(gr, nil, store.Concert{ID: e.ID, Artist: e.Artist}, mine, "news", true)
		p.Soon = append(p.Soon, it)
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
	for _, e := range p.Events {
		label := e.At.In(validate.Paris).Format(time.DateOnly)
		switch label {
		case today:
			label = "Aujourd'hui"
		case date(-1):
			label = "Hier"
		default:
			label = s.frDate(label)
		}
		if len(p.Days) == 0 || p.Days[len(p.Days)-1].Label != label {
			p.Days = append(p.Days, newsDay{Label: label})
		}
		it := s.newsItem(e)
		it.Text = push.Describe(e)
		p.Days[len(p.Days)-1].Items = append(p.Days[len(p.Days)-1].Items, it)
	}
	s.render(w, r, http.StatusOK, "news", p)
}

// week is « Cette semaine », which the bell's dot also tells about.
type week struct {
	Events   []store.PushEvent // others' added concerts, answers and tickets of the last newsDays, newest first
	NewCount int               // « Nouveau » imports, where the group follows a venue
	Latest   string            // RFC 3339 UTC time of the newest event or new import, "" if none
}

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
	// All oldest first: reversed, a concert's ticket comes before its answer, then its adding, at the same second.
	wk := week{Events: slices.Concat(added, answers, tickets)}
	slices.Reverse(wk.Events)
	slices.SortStableFunc(wk.Events, func(a, b store.PushEvent) int {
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

func (s *server) newsItem(e store.PushEvent) newsItem {
	return newsItem{PushEvent: e, When: s.when(store.Concert{Date: e.Date, Time: e.Time}) + ", " + e.Venue}
}
