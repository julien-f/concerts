package web

import (
	"cmp"
	"net/http"
	"slices"
	"time"

	"concerts/internal/push"
	"concerts/internal/store"
	"concerts/internal/validate"
)

// newsDays is how far « Cette semaine » looks back and « Bientôt » ahead.
const newsDays = 7

// nnbsp is the narrow no-break space French typography puts before « : » and « ? ».
const nnbsp = "\xe2\x80\xaf"

// newsItem is a line of « Quoi de neuf »: an event, or a concert of « Bientôt ».
type newsItem struct {
	store.PushEvent
	Text string // the link's text
	When string // « jeu. 2 juil. · 20 h, La Cigale »
}

type newsDay struct {
	Label string // « Aujourd'hui », « Hier », « lun. 30 nov. »
	Items []newsItem
}

type newsPage struct {
	*groupRequest
	Soon        []newsItem // « Ça m'intéresse » from tomorrow to newsDays ahead
	NewCount    int        // « Nouveau » imports, where the group follows a venue
	Days        []newsDay  // others' events of the last newsDays, newest first
	AfficheLink bool       // as homePage's: « Nouveaux à l'affiche » among the kinds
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
		it.Text = e.Artist + " · " + it.When + nnbsp + ": tu y vas" + nnbsp + "?"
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
	p.AfficheLink = len(followed) > 0
	isNew := store.NewImports(cs, now)
	for _, c := range cs {
		if c.Source != "" && c.Date >= today {
			p.AfficheLink = true
			if len(followed) > 0 && isNew(c) {
				p.NewCount++
			}
		}
	}

	from := now.Add(-newsDays * 24 * time.Hour)
	added, err := s.store.Added(ctx, gr.Group.ID, gr.Me.ID, from, now, today)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	answers, err := s.store.Answers(ctx, gr.Group.ID, gr.Me.ID, from, now, today)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// Both lists are oldest first: reversed, a concert's answer comes before its adding at the same second.
	events := slices.Concat(added, answers)
	slices.Reverse(events)
	slices.SortStableFunc(events, func(a, b store.PushEvent) int {
		return cmp.Or(b.At.Compare(a.At), cmp.Compare(b.ID, a.ID))
	})
	for _, e := range events {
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

func (s *server) newsItem(e store.PushEvent) newsItem {
	return newsItem{PushEvent: e, When: s.when(store.Concert{Date: e.Date, Time: e.Time}) + ", " + e.Venue}
}
