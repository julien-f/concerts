package web

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"concerts/internal/store"
)

// card is a concert in a list with its status block.
type card struct {
	store.Concert
	Statuses  statusBlock
	Announced string // under « À l'affiche », the venue's name for « annoncé par »
	New       bool   // under « À l'affiche », see isNew
	Upcoming  bool   // not past: the card links to the ticketing site
}

const (
	newFor    = 7 * 24 * time.Hour // how long an import is « Nouveau »
	firstSync = 24 * time.Hour     // after a venue's first import, what its first sync brought
)

// isNew reports whether import c is « Nouveau »: imported within newFor, and not within firstSync
// of its venue's first import in the group (first), which only shows the venue was followed.
func isNew(c store.Concert, first map[string]time.Time, now time.Time) bool {
	return c.Source != "" && now.Sub(c.CreatedAt) < newFor && c.CreatedAt.Sub(first[c.Source]) >= firstSync
}

type month struct {
	Label string // « mars 2027 »
	Cards []card
}

// venueLink is a followed venue in the « Annoncé par » nav.
type venueLink struct{ Key, Name string }

// pastShown bounds the past cards rendered by default: a group's history grows without end.
const pastShown = 30

type homePage struct {
	*groupRequest
	Mine      bool        // « Mes concerts »: only concerts I answered
	Affiche   bool        // « À l'affiche »: every upcoming concert, imports answered or not
	Salle     string      // under Affiche, the venue key the cards are limited to, or ""
	Nouveau   bool        // under Affiche, ?nouveau=1: the « Nouveau » cards only
	NewCount  int         // under Affiche, the « Nouveau » cards of the view, Nouveau or not
	Venues    []venueLink // followed venues, the « Annoncé par » filter
	Months    []month     // upcoming, chronological
	Past      []card      // newest first, in a collapsed section; the pastShown newest unless PastOpen
	PastTotal int
	PastMore  int64          // first past concert not rendered (link to all of them), 0 if none
	PastOpen  bool           // ?past=all, or a banner targets a past concert: all of them, section open
	Added     *store.Concert // banner « Concert ajouté » with « Partager »
	Share     shareLink
	Restored  *store.Concert // banner « Concert rétabli »
	Deleted   *store.Concert // banner « Concert supprimé » with « Annuler la suppression »
	Others    []otherGroup   // « Autres groupes » under the group name

	// AfficheLink: the group follows a venue or has upcoming imports (some kept after an unfollow).
	AfficheLink bool
}

// visible reports whether a concert is in the list (« Notre liste », « Mes concerts », « Passés »):
// added by a member, or imported from a venue and answered by someone.
func visible(c store.Concert, statuses []store.Status) bool {
	return c.Source == "" || len(statuses) > 0
}

// home is the picker without identity, else the concert list.
func (s *server) home(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	q := r.URL.Query()
	if gr.Me == nil {
		s.picker(w, r, http.StatusOK, &pickerPage{groupRequest: gr, Next: validNext(q.Get("next"))})
		return
	}
	cs, err := s.store.Concerts(r.Context(), gr.Group.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	ss, err := s.store.Statuses(r.Context(), gr.Group.ID, 0)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	followed, err := s.store.Followed(r.Context(), gr.Group.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	others, err := s.otherGroups(r, gr)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	statuses := map[int64][]store.Status{} // by concert id
	for _, st := range ss {
		statuses[st.ConcertID] = append(statuses[st.ConcertID], st)
	}
	p := &homePage{groupRequest: gr, Affiche: q.Get("affiche") == "1", Others: others}
	p.Mine = !p.Affiche && q.Get("mine") == "1"
	p.Nouveau = p.Affiche && q.Get("nouveau") == "1"
	if salle := q.Get("salle"); p.Affiche && slices.Contains(followed, salle) {
		p.Salle = salle
	}
	p.AfficheLink = len(followed) > 0
	for _, v := range followed {
		p.Venues = append(p.Venues, venueLink{v, s.venue(v)})
	}
	back := "list"
	switch {
	case p.Mine:
		back = "mine"
	case p.Affiche:
		back = "affiche"
	}
	today, now := s.today(), s.now() // once, so every card of the page agrees
	first := map[string]time.Time{}  // each venue's first import still in the group
	for _, c := range cs {
		if t, ok := first[c.Source]; c.Source != "" && (!ok || c.CreatedAt.Before(t)) {
			first[c.Source] = c.CreatedAt
		}
	}
	var upcoming, past []store.Concert
	for _, c := range cs {
		st := statuses[c.ID]
		if c.Source != "" && c.Date >= today {
			p.AfficheLink = true
		}
		switch {
		case p.Affiche:
			if c.Date < today || (p.Salle != "" && c.Source != p.Salle) {
				continue
			}
			if isNew(c, first, now) {
				p.NewCount++
			} else if p.Nouveau {
				continue
			}
		case !visible(c, st), p.Mine && statusOf(st, gr.Me.ID) == "":
			continue
		case c.Date < today:
			past = append(past, c)
			continue
		}
		upcoming = append(upcoming, c)
	}
	lastMonth := ""
	for _, c := range upcoming {
		cd := card{Concert: c, Upcoming: true}
		cd.Statuses = newStatusBlock(gr, c, statuses[c.ID], back, cd.Upcoming)
		if p.Affiche {
			cd.Statuses.Salle, cd.New = p.Salle, isNew(c, first, now)
			if c.Source != "" {
				cd.Announced = s.venue(c.Source)
			}
		}
		if c.Date[:7] == lastMonth {
			p.Months[len(p.Months)-1].Cards = append(p.Months[len(p.Months)-1].Cards, cd)
		} else {
			lastMonth = c.Date[:7]
			p.Months = append(p.Months, month{monthOf(c.Date), []card{cd}})
		}
	}
	slices.Reverse(past) // newest first

	// Banners come from the URL, so each is shown only while still true: added and
	// restored concerts must have their card in this view, a deleted one be still deleted.
	find := func(param string) *store.Concert {
		id, err := strconv.ParseInt(q.Get(param), 10, 64)
		if err != nil {
			return nil
		}
		for _, l := range [][]store.Concert{upcoming, past} {
			for i := range l {
				if l[i].ID == id {
					return &l[i]
				}
			}
		}
		return nil
	}
	if p.Added = find("added"); p.Added != nil {
		p.Share, p.Notice = s.shareLink(*p.Added), "Concert ajouté"
	}
	if p.Restored = find("restored"); p.Restored != nil {
		p.Notice = "Concert rétabli"
	}
	p.PastOpen = q.Get("past") == "all"
	for _, c := range []*store.Concert{p.Added, p.Restored} {
		if c != nil && c.Date < today {
			p.PastOpen = true
		}
	}
	// Cards are built for the shown concerts only: most of the cost of a long history.
	if p.PastTotal = len(past); !p.PastOpen && p.PastTotal > pastShown {
		p.PastMore, past = past[pastShown].ID, past[:pastShown]
	}
	for _, c := range past {
		cd := card{Concert: c}
		cd.Statuses = newStatusBlock(gr, c, statuses[c.ID], back, cd.Upcoming)
		p.Past = append(p.Past, cd)
	}
	if id, err := strconv.ParseInt(q.Get("deleted"), 10, 64); err == nil {
		c, err := s.store.Concert(r.Context(), gr.Group.ID, id)
		switch {
		case err == nil && c.Deleted:
			p.Deleted, p.Notice = &c, "Concert supprimé"
		case err != nil && !errors.Is(err, store.ErrNotFound):
			s.fail(w, r, err)
			return
		}
	}
	s.render(w, r, http.StatusOK, "group", p)
}
