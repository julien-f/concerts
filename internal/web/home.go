package web

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"concerts/internal/store"
)

// card is a concert in a list with its status block.
type card struct {
	store.Concert
	Statuses statusBlock
	New      bool // under « À l'affiche », see store.NewImports
	Upcoming bool // not past: the card links to the ticketing site
	Added    bool // the concert ?added= names: outlined and tagged « Ajoutée »
}

type month struct {
	Label string // « mars 2027 »
	Cards []card
}

// venueLink is a followed venue in the « Annoncé par » selector.
type venueLink struct{ Key, Name string }

// picker is a selector (« Genre », « Annoncé par »): a button naming the current choice, opening over the page
// (a popover: no JS) a list of links, the first one leaving the filter; beside it while a choice is selected, a link clearing it.
type picker struct {
	ID      string // the list's id, unique in the page
	Label   string // the nav's name and the button's prefix
	Current string // the button's choice: the selected one's label, else « tous » or « toutes »
	Choices []pickerChoice
	Clear   string // the view without this filter while a choice is selected, else ""
	Open    bool   // the list shown in the page flow, not as a popover (the catalogue)
}

type pickerChoice struct {
	URL, Label string
	Swatch     string // the class of a genre's swatch (family.Class), "" for none
	Current    bool
}

// pastShown bounds the past cards rendered by default: a group's history grows without end.
const pastShown = 30

type homePage struct {
	*groupRequest
	Mine      bool        // « Mes sorties »: only concerts I answered
	Affiche   bool        // « À l'affiche »: every upcoming concert, imports answered or not
	Salle     string      // under Affiche, the venue key the cards are limited to, or ""
	Nouveau   bool        // under Affiche, ?new=1: the « Nouveau » cards only
	NewCount  int         // under Affiche, the « Nouveau » cards of the view, Nouveau or not
	Genre     family      // the family the cards are limited to; Key "" if none
	Genres    []family    // the « Genre » filter: families of the view, ignoring Genre, plus Genre; compiled, dynamic, « Autres »
	Venues    []venueLink // followed venues, the « Annoncé par » filter
	Months    []month     // upcoming, chronological
	Past      []card      // newest first, in a collapsed section; the pastShown newest unless PastOpen
	PastTotal int
	PastMore  int64          // first past concert not rendered (link to all of them), 0 if none
	PastOpen  bool           // ?past=all, or a banner targets a past concert: all of them, section open
	pastAll   bool           // ?past=all itself, kept by the genre links
	Added     *store.Concert // banner « Sortie ajoutée » with « Partager »
	Share     shareLink
	Restored  *store.Concert // banner « Sortie rétablie »
	Deleted   *store.Concert // banner « Sortie supprimée » with « Annuler la suppression »
	Others    []knownGroup   // « Autres groupes » under the group name
	Ask       *statusBlock   // « Alors, Pomme hier ? »: my newest unrated « J'y vais » of the last askDays days
	Tip       *tip           // one feature to discover, when nothing else is atop the list (showTip)

	Latest string // week.Latest, for the « Quoi de neuf » tab's dot
}

// ShowGenres tells whether the « Genre » filter has a choice to offer, or one to leave.
func (p *homePage) ShowGenres() bool {
	return len(p.Genres) > 1 || p.Genre.Key != ""
}

// viewURL is this view limited to the venue key (under Affiche) and the family key, "" for none.
func (p *homePage) viewURL(salle, genre string) string {
	return p.url(salle, genre, p.Nouveau)
}

// NewToggle is « À l'affiche » with the « Nouveau » filter toggled.
func (p *homePage) NewToggle() string {
	return p.url(p.Salle, p.Genre.Key, !p.Nouveau)
}

func (p *homePage) url(salle, genre string, nouveau bool) string {
	path, v := p.Base, url.Values{}
	switch {
	case p.Mine:
		path += "/mine"
	case p.Affiche:
		path += "/listings"
		if salle != "" {
			v.Set("venue", salle)
		}
		if nouveau {
			v.Set("new", "1")
		}
	}
	if genre != "" {
		v.Set("genre", genre)
	}
	if p.pastAll && !p.Affiche {
		v.Set("past", "all")
	}
	if len(v) == 0 {
		return path
	}
	return path + "?" + v.Encode()
}

// GenrePicker is the « Genre » selector: « Tous », then the view's families with their stubs' swatch.
func (p *homePage) GenrePicker() picker {
	k := picker{ID: "pick-genre", Label: "Genre", Current: "tous", Choices: []pickerChoice{{URL: p.viewURL(p.Salle, ""), Label: "Tous", Current: p.Genre.Key == ""}}}
	for _, f := range p.Genres {
		k.Choices = append(k.Choices, pickerChoice{URL: p.viewURL(p.Salle, f.Key), Label: f.Label, Swatch: f.Class(), Current: f.Key == p.Genre.Key})
	}
	if p.Genre.Key != "" {
		k.Current, k.Clear = p.Genre.Label, p.viewURL(p.Salle, "")
	}
	return k
}

// VenuePicker is the « Annoncé par » selector of « À l'affiche »: « Toutes », then the followed venues.
func (p *homePage) VenuePicker() picker {
	k := picker{ID: "pick-salle", Label: "Annoncé par", Current: "toutes", Choices: []pickerChoice{{URL: p.viewURL("", p.Genre.Key), Label: "Toutes", Current: p.Salle == ""}}}
	for _, v := range p.Venues {
		k.Choices = append(k.Choices, pickerChoice{URL: p.viewURL(v.Key, p.Genre.Key), Label: v.Name, Current: v.Key == p.Salle})
		if v.Key == p.Salle {
			k.Current, k.Clear = v.Name, p.viewURL("", p.Genre.Key)
		}
	}
	return k
}

// viewFamilies lists the « Genre » picker's families that keep holds: the compiled ones in table
// order, then the group's dynamic ones (ks) by label, then « Autres ».
func viewFamilies(ks kinds, keep func(family) bool) []family {
	fs := slices.Concat(families[:len(families)-1], ks.sorted(), families[len(families)-1:])
	return slices.DeleteFunc(fs, func(f family) bool { return !keep(f) })
}

// visible reports whether a concert is in the list (« Notre liste », « Mes sorties », « Passées »):
// added by a member, or imported from a venue and answered by someone.
func visible(c store.Concert, statuses []store.Status) bool {
	return c.Source == "" || len(statuses) > 0
}

// nextOuting is the outing the welcome banner asks for, « première » or « prochaine », when the list (under
// affiche, « À l'affiche ») has none to come, cancelled ones aside, else "". The genre filter doesn't count.
func nextOuting(cs []store.Concert, statuses map[int64][]store.Status, today string, affiche bool) string {
	next := "première"
	for _, c := range cs {
		switch listed := visible(c, statuses[c.ID]); {
		case c.Date >= today && c.VenueNotice != store.Cancelled && (listed || affiche):
			return ""
		case listed:
			next = "prochaine"
		}
	}
	return next
}

// outings loads what a list of cards needs: the group's concerts by date, their statuses by concert id, the members.
func (s *server) outings(ctx context.Context, groupID int64) ([]store.Concert, map[int64][]store.Status, map[int64]person, error) {
	cs, err := s.store.Concerts(ctx, groupID)
	if err != nil {
		return nil, nil, nil, err
	}
	ss, err := s.store.Statuses(ctx, groupID, 0)
	if err != nil {
		return nil, nil, nil, err
	}
	statuses := map[int64][]store.Status{}
	for _, st := range ss {
		statuses[st.ConcertID] = append(statuses[st.ConcertID], st)
	}
	roster, err := s.roster(ctx, groupID)
	return cs, statuses, roster, err
}

// byMonth groups cards, in date order, under their months.
func byMonth(cards []card) []month {
	var ms []month
	last := ""
	for _, c := range cards {
		if c.Date[:7] != last {
			last = c.Date[:7]
			ms = append(ms, month{Label: monthOf(c.Date)})
		}
		m := &ms[len(ms)-1]
		m.Cards = append(m.Cards, c)
	}
	return ms
}

// home is « Notre liste » (/g/{secret}); the views' former flags redirect to their paths.
func (s *server) home(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	if to, ok := oldView(r.URL.Query()); ok {
		// 301 under inGroup's Cache-Control: revalidated, so a rollback leaves no old URL stuck on its new path (ADR 0016).
		http.Redirect(w, r, gr.Base+to, http.StatusMovedPermanently) //nolint:gosec // G710: Base, a fixed path, then an encoded query
		return
	}
	s.view(w, r, gr, "")
}

// oldView maps the views' former query (?affiche=1, ?mine=1, &salle=, &nouveau=) to the view's
// path and English query, every other parameter kept; false for a query of « Notre liste ».
func oldView(q url.Values) (string, bool) {
	var path string
	switch {
	case q.Get("affiche") == "1":
		path = "/listings"
	case q.Get("mine") == "1":
		path = "/mine"
	default:
		return "", false
	}
	if v := q.Get("salle"); v != "" {
		q.Set("venue", v)
	}
	if q.Has("nouveau") {
		q["new"] = q["nouveau"]
	}
	for _, k := range []string{"affiche", "mine", "salle", "nouveau"} {
		q.Del(k)
	}
	if len(q) == 0 {
		return path, true
	}
	return path + "?" + q.Encode(), true
}

// mine is « Mes sorties » (/g/{secret}/mine).
func (s *server) mine(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	s.view(w, r, gr, "/mine")
}

// listings is « À l'affiche » (/g/{secret}/listings).
func (s *server) listings(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	s.view(w, r, gr, "/listings")
}

// view is the invitation without identity, returning to the view (path, "" for the list), else the view.
func (s *server) view(w http.ResponseWriter, r *http.Request, gr *groupRequest, path string) {
	q := r.URL.Query()
	if gr.Me == nil {
		next := path
		if next == "" {
			next = validNext(q.Get("next"))
		}
		s.invitation(w, r, http.StatusOK, &joinPage{groupRequest: gr, Next: next})
		return
	}
	if !s.newReplies(w, r, gr) {
		return
	}
	cs, statuses, roster, err := s.outings(r.Context(), gr.Group.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	followed, err := s.store.Followed(r.Context(), gr.Group.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	others, err := s.knownGroups(r, gr.device, gr.Group.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p := &homePage{groupRequest: gr, Mine: path == "/mine", Affiche: path == "/listings", Others: others}
	p.Nouveau = p.Affiche && q.Get("new") == "1"
	if salle := q.Get("venue"); p.Affiche && slices.Contains(followed, salle) {
		p.Salle = salle
	}
	ks := groupKinds(cs)
	p.Genre, _ = ks.family(q.Get("genre"))
	present := map[string]bool{} // families of the view, before the genre filter
	for _, v := range followed {
		p.Venues = append(p.Venues, venueLink{v, s.venue(v)})
	}
	back := "list"
	switch {
	case p.Mine:
		back = "mine"
	case p.Affiche:
		back = "listings"
	}
	gr.Tab = back
	today := s.today() // once, so every card of the page agrees
	if !p.Affiche {
		// About me, not the view: the genre filter doesn't hide it.
		for _, c := range slices.Backward(cs) {
			if c.Date < daysBefore(today, askDays) {
				break
			}
			if c.VenueNotice == store.Cancelled || c.VenueNotice == store.Postponed && !c.Rescheduled {
				continue // it did not take place that day
			}
			if mine := answerOf(statuses[c.ID], gr.Me.ID); c.Date < today && mine.Status == store.Going && mine.Rating == "" {
				b := askBlock(gr, c, mine, back, today)
				p.Ask = &b
				break
			}
		}
	}
	if gr.Welcome {
		gr.NextOuting = nextOuting(cs, statuses, today, p.Affiche)
	}
	isNew := store.NewImports(cs, s.now()) // likewise
	var upcoming, past []store.Concert
	for _, c := range cs {
		st := statuses[c.ID]
		switch {
		case p.Affiche:
			if c.Date < today || (p.Salle != "" && c.Source != p.Salle) {
				continue
			}
		case !visible(c, st), p.Mine && statusOf(st, gr.Me.ID) == "":
			continue
		}
		// The chips follow the other filters, « Nouveau » included, but not the genre itself;
		// NewCount follows the genre.
		fams := genreFamilies(c.Genre, c.Source == "")
		if !p.Nouveau || isNew(c) {
			for _, f := range fams {
				present[f.Key] = true
			}
		}
		if p.Genre.Key != "" && !slices.ContainsFunc(fams, func(f family) bool { return f.Key == p.Genre.Key }) {
			continue
		}
		switch {
		case p.Affiche:
			if isNew(c) {
				p.NewCount++
			} else if p.Nouveau {
				continue
			}
		case c.Date < today:
			past = append(past, c)
			continue
		}
		upcoming = append(upcoming, c)
	}
	p.Genres = viewFamilies(ks, func(f family) bool { return present[f.Key] || f.Key == p.Genre.Key })

	added, _ := strconv.ParseInt(q.Get("added"), 10, 64)
	var cards []card
	for _, c := range upcoming {
		cd := card{Concert: c, Upcoming: true, Added: c.ID == added}
		cd.Statuses = newStatusBlock(gr, roster, c, statuses[c.ID], back, cd.Upcoming)
		cd.Statuses.Genre = p.Genre.Key
		if p.Affiche {
			cd.Statuses.Salle, cd.New = p.Salle, isNew(c)
		}
		cards = append(cards, cd)
	}
	p.Months = byMonth(cards)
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
		p.Share, p.Notice = s.shareLink(*p.Added), "Sortie ajoutée"
	}
	if p.Restored = find("restored"); p.Restored != nil {
		p.Notice = "Sortie rétablie"
	}
	p.pastAll = q.Get("past") == "all"
	p.PastOpen = p.pastAll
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
		cd := card{Concert: c, Added: c.ID == added}
		cd.Statuses = newStatusBlock(gr, roster, c, statuses[c.ID], back, cd.Upcoming)
		cd.Statuses.Genre = p.Genre.Key
		p.Past = append(p.Past, cd)
	}
	if id, err := strconv.ParseInt(q.Get("deleted"), 10, 64); err == nil {
		c, err := s.store.Concert(r.Context(), gr.Group.ID, id)
		switch {
		case err == nil && c.Deleted:
			p.Deleted, p.Notice = &c, "Sortie supprimée"
		case err != nil && !errors.Is(err, store.ErrNotFound):
			s.fail(w, r, err)
			return
		}
	}
	if !p.Affiche && r.Method == http.MethodGet { // a HEAD shows nothing, so counts for nothing
		if err := s.showTip(r.Context(), p, today, nextOuting(cs, statuses, today, false) == ""); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	wk, err := s.week(r.Context(), gr, cs, followed)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p.Latest = wk.Latest
	s.render(w, r, http.StatusOK, "group", p)
}
