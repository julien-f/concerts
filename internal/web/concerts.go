package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"concerts/internal/store"
	"concerts/internal/validate"
)

// field is one input of the concert form; a checkbox's Value is "1" when ticked, else "".
type field struct {
	Name, Label, Type, Value string
	Hint                     string // after the label, in parentheses
	Placeholder              string // an example inside the empty input
	Autocomplete             string // "off" where browsers would offer the user's own data
	Max                      int    // maxlength, 0 for none
	Optional                 bool
	Fold                     bool // under « Plus de détails » (concertForm.fold)
	Error                    string
	Autofocus                bool   // first invalid field, or the artist after a prefill
	DescribedBy              string // ids of extra descriptions (the prefill outcome, the source's value)
	// After « Relire la billetterie »: the source's value, differing from Value, offered with « Utiliser ».
	Offered            bool
	Source, SourceText string // as the form posts it, as the page shows it
}

// concertForm is the add (ID 0) and edit page.
type concertForm struct {
	*groupRequest
	ID           int64
	Fields       []field
	FormError    string         // error not tied to a field
	PrefillURL   string         // ticketing page last read (add form only)
	PrefillMsg   string         // outcome of that read, or of « Relire la billetterie » (edit form)
	BadLink      bool           // the prefill link itself is invalid: focus goes there
	RefreshFocus bool           // nothing filled by « Relire la billetterie »: focus stays on it
	Summary      string         // above the form, once « Relire la billetterie » offered values
	Duplicate    *store.Concert // live concert with the same artist and date (add form only)
	OnAffiche    bool           // Duplicate is an import nobody answered: answering it adds it, not « Ajouter quand même »
	Listen       []listenInput  // « Liens d'écoute », one per artist of the line-up, under « Quoi »
	Venues       []string       // offered under « Où » (knownVenues)
	Genres       []string       // offered under « Genre » (genreChoices, or genreSuggestions for an import)
	imported     bool           // an import: its genre never makes a kind of outing
	Fold         bool           // add form unless a read failed: its empty optional fields under « Plus de détails »; posted back
}

// fold puts the optional fields still empty under « Plus de détails », bringing « Enregistrer » closer:
// a value prefilled or typed always shows, and so does a field with an error, which autofocus and the
// error's link must reach without opening anything. « Heure » pairs with « Date » on wide screens, and
// the ticket link is the one the duplicate and prefill messages point to: neither folds.
func (f *concertForm) fold() {
	f.Fold = true
	for i := range f.Fields {
		fd := &f.Fields[i]
		fd.Fold = fd.Optional && fd.Value == "" && fd.Error == "" && fd.Name != "time" && fd.Name != "ticket_url"
	}
}

// Folded is the fields under « Plus de détails ».
func (f *concertForm) Folded() []field {
	var out []field
	for _, fd := range f.Fields {
		if fd.Fold {
			out = append(out, fd)
		}
	}
	return out
}

// FoldedNames names the folded fields in their summary, so one knows what is inside.
func (f *concertForm) FoldedNames() string {
	var names []string
	for _, fd := range f.Folded() {
		names = append(names, strings.ToLower(fd.Label))
	}
	return strings.Join(names, ", ")
}

// fieldView is a field with its form, for the "field" template.
type fieldView struct {
	field
	Form *concertForm
}

func (f *concertForm) View(fd field) fieldView { return fieldView{fd, f} }

// Offers reports whether a field offers the source's value.
func (f *concertForm) Offers() bool {
	return slices.ContainsFunc(f.Fields, func(fd field) bool { return fd.Offered })
}

func newConcertForm(gr *groupRequest, c store.Concert, errs map[string]string) *concertForm {
	f := &concertForm{groupRequest: gr, ID: c.ID, FormError: errs[""], Fields: []field{
		{Name: "artist", Label: "Quoi", Type: "text", Value: c.Artist, Max: validate.MaxTextRunes, Placeholder: "Artiste, pièce, film, rando…"},
		{Name: "date", Label: "Date", Type: "date", Value: c.Date},
		{Name: "time", Label: "Heure", Type: "time", Value: c.Time, Optional: true},
		{Name: "venue", Label: "Où", Type: "text", Value: c.Venue, Max: validate.MaxTextRunes},
		{Name: "address", Label: "Adresse", Type: "text", Value: c.Address, Max: validate.MaxTextRunes, Optional: true, Autocomplete: "off"},
		{Name: "ticket_url", Label: "Lien de billetterie", Type: "url", Value: c.TicketURL, Max: validate.MaxURLBytes, Optional: true},
		{Name: "price", Label: "Prix", Type: "text", Value: c.Price, Max: validate.MaxPriceRunes, Optional: true},
		{Name: "genre", Label: "Genre", Type: "text", Value: c.Genre, Max: validate.MaxGenreRunes, Optional: true, Autocomplete: "off"},
		{Name: "sold_out", Label: "Complet", Hint: "plus de billets en vente", Type: "checkbox", Value: checked(c.SoldOut), Optional: true},
		{Name: "on_sale_date", Label: "Mise en vente", Type: "date", Value: c.OnSaleDate, Optional: true},
		{Name: "description", Label: "Description", Type: "textarea", Value: c.Description, Max: validate.MaxDescriptionRunes, Optional: true},
	}, Listen: listenInputs(c, errs), imported: c.Source != ""}
	focused := false
	focus := func(err string, autofocus *bool) {
		if err != "" && !focused {
			*autofocus, focused = true, true
		}
	}
	for i := range f.Fields {
		fd := &f.Fields[i]
		fd.Value = strings.ToValidUTF8(fd.Value, "\uFFFD") // a rejected value comes back as typed, the page stays UTF-8
		fd.Error = errs[fd.Name]
		focus(fd.Error, &fd.Autofocus)
		if fd.Name == "artist" { // the links follow it
			for j := range f.Listen {
				focus(f.Listen[j].Error, &f.Listen[j].Autofocus)
			}
		}
	}
	if len(errs) > 0 {
		f.Notice = "Erreur"
	}
	return f
}

// checked is a checkbox field's Value.
func checked(b bool) string {
	if b {
		return "1"
	}
	return ""
}

// parseConcert validates the concert form; errs is keyed by field name.
func parseConcert(f url.Values) (store.Concert, map[string]string) {
	return validate.Concert(store.Concert{Artist: f.Get("artist"), Date: f.Get("date"), Time: f.Get("time"),
		Venue: f.Get("venue"), Address: f.Get("address"), TicketURL: f.Get("ticket_url"), OnSaleDate: f.Get("on_sale_date"),
		Price: f.Get("price"), Description: f.Get("description"), Genre: f.Get("genre"), SoldOut: f.Get("sold_out") != "",
		Listen: formListen(f)})
}

// pathID parses the {id} path value; it answers 404 and returns false if invalid.
func (s *server) pathID(w http.ResponseWriter, r *http.Request, gr *groupRequest) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.notFound(w, r, gr)
	}
	return id, err == nil
}

// concert loads the live concert named by the {id} path value; it answers 404 and returns false otherwise.
func (s *server) concert(w http.ResponseWriter, r *http.Request, gr *groupRequest) (store.Concert, bool) {
	id, ok := s.pathID(w, r, gr)
	if !ok {
		return store.Concert{}, false
	}
	c, err := s.store.Concert(r.Context(), gr.Group.ID, id)
	if errors.Is(err, store.ErrNotFound) || (err == nil && c.Deleted) {
		s.notFound(w, r, gr)
		return c, false
	}
	if err != nil {
		s.fail(w, r, err)
		return c, false
	}
	return c, true
}

// done ends a write: 404 for ErrNotFound, a 422 page for ErrLimit, 500 for other errors, else a 303 to target.
func (s *server) done(w http.ResponseWriter, r *http.Request, gr *groupRequest, err error, target string) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		s.notFound(w, r, gr)
	case errors.Is(err, store.ErrLimit):
		s.errorPage(w, r, gr, http.StatusUnprocessableEntity, "Groupe complet",
			fmt.Sprintf("Le groupe a atteint %d sorties à venir : supprimes-en d'abord.", store.MaxConcerts))
	case err != nil:
		s.fail(w, r, err)
	default:
		seeOther(w, r, target)
	}
}

// newConcert is the add form; with ?url= it first reads that ticketing page, else ?artist= (a search that found
// nothing) fills « Quoi ».
func (s *server) newConcert(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	u := validate.StripTracking(strings.TrimSpace(r.URL.Query().Get("url"))) // as the form keeps it, so c.TicketURL compares
	if u == "" {
		f := newConcertForm(gr, store.Concert{Artist: cleanQuery(r.URL.Query().Get("artist"))}, nil)
		f.fold()
		s.renderForm(w, r, http.StatusOK, f)
		return
	}
	c, _, msg, bad := s.prefill(r, gr, u)
	read := msg == "" // a failure leaves every field to type: none is folded
	switch {
	case msg != "":
	case c.TicketURL != u:
		msg = "Lien de billetterie trouvé sur cette page. Vérifie les champs pré-remplis avant d'enregistrer."
	default:
		msg = "Vérifie les champs pré-remplis avant d'enregistrer."
	}
	f := newConcertForm(gr, c, nil)
	f.PrefillURL, f.PrefillMsg, f.BadLink = u, msg, bad
	if read {
		f.fold()
	}
	if !bad {
		// htmx honours autofocus in swapped content; the outcome is read with the field.
		for i := range f.Fields {
			if f.Fields[i].Name == "artist" {
				f.Fields[i].Autofocus, f.Fields[i].DescribedBy = true, "prefill-msg"
			}
		}
	}
	s.renderForm(w, r, http.StatusOK, f)
}

func (s *server) createConcert(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	if !parseForm(w, r) {
		return
	}
	c, errs := parseConcert(r.PostForm)
	if len(errs) > 0 {
		s.renderForm(w, r, http.StatusUnprocessableEntity, newConcertForm(gr, c, errs))
		return
	}
	if !s.knownVenue(w, r, gr, &c) {
		return
	}
	if r.PostForm.Get("anyway") == "" {
		d, err := s.store.SameConcert(r.Context(), gr.Group.ID, c.Artist, c.Date)
		var ss []store.Status
		if err == nil {
			ss, err = s.store.Statuses(r.Context(), gr.Group.ID, d.ID)
		}
		switch {
		case err == nil:
			f := newConcertForm(gr, c, nil)
			f.Duplicate, f.Notice = &d, "Déjà dans la liste"
			if !visible(d, ss) && s.upcoming(d) { // a past one is in no view: the member may add it anyway
				f.OnAffiche, f.Notice = true, "Déjà à l'affiche"
			}
			s.renderForm(w, r, http.StatusUnprocessableEntity, f)
			return
		case !errors.Is(err, store.ErrNotFound):
			s.fail(w, r, err)
			return
		}
	}
	id, err := s.store.CreateConcert(r.Context(), gr.Group.ID, gr.Me.ID, c, s.today())
	// At its card, which the list marks: the banner alone left it to be found among the others.
	s.done(w, r, gr, err, fmt.Sprintf("%s?added=%d#c%d", gr.Base, id, id))
}

type concertPage struct {
	*groupRequest
	concertFacts
	Statuses statusBlock
	Share    shareLink
	Affiche  bool  // an upcoming import nobody answered: back to « À l'affiche », not the list
	Listed   bool  // in the list: the back link aims at its card
	Saved    bool  // banner after an edit
	Reverted bool  // banner after going back to a revision
	UndoRev  int64 // revision the banner offers to go back to, 0 for none
	// The Saved banner, when that edit added a missing genre alone: the labels of the families
	// it falls in, none when it stays in « Autres ».
	GenreAdded bool
	Families   []string
	AddGenre   *genreInput // the form adding a missing genre, nil for none
}

// genreInput is the concert page's form adding a missing genre.
type genreInput struct {
	Max         int
	Suggestions []string
}

// concertFacts is what the member page and the public card both show of a concert.
type concertFacts struct {
	store.Concert
	URL       string // absolute page URL, for Open Graph
	Map       string // OpenStreetMap search for the venue, "" without an address
	Listening []listenLink
	Past      bool // its date is before today (Paris)
	// A member's page only: « Tous mes concerts dans mon agenda » (MyAgenda, "" on the public card), and
	// whether I have a feed (HasFeed), which holds my answered concerts.
	MyAgenda string
	HasFeed  bool
}

func (s *server) facts(c store.Concert) concertFacts {
	return concertFacts{Concert: c, URL: s.pageURL(c), Map: mapURL(c), Listening: listenLinks(c), Past: !s.upcoming(c)}
}

// redirectToConcert redirects to the public link, banner query kept, so the address bar never shows the secret.
func (s *server) redirectToConcert(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	if c, ok := s.concert(w, r, gr); ok {
		target := "/c/" + c.Token
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		// The target is a token from the database: the query cannot change the host.
		http.Redirect(w, r, target, http.StatusSeeOther) //nolint:gosec // G710: see above
	}
}

// byToken loads the live concert named by the {token} path value, else answers 404: the same page for every
// miss, but a deleted concert of a group whose cookie the browser holds, which gets the group's way back.
func (s *server) byToken(w http.ResponseWriter, r *http.Request) (groupID int64, c store.Concert, ok bool) {
	groupID, id, err := s.store.ConcertByToken(r.Context(), r.PathValue("token"))
	if err == nil {
		c, err = s.store.Concert(r.Context(), groupID, id)
	}
	if err == nil && c.Deleted {
		gr, err := s.fromCookie(w, r, groupID)
		switch {
		case err != nil:
			s.fail(w, r, err)
			return 0, c, false
		case gr != nil:
			s.notFound(w, r, gr)
			return 0, c, false
		}
	}
	if errors.Is(err, store.ErrNotFound) || (err == nil && c.Deleted) {
		s.render(w, r, http.StatusNotFound, "notfound", &errorPage{groupRequest: &groupRequest{Notice: "Erreur"},
			Title: "Sortie introuvable", Text: "Elle a été supprimée ou ce lien est incomplet.",
			Hint: "Pour revoir notre liste, ouvre le lien du groupe dans WhatsApp."})
		return 0, c, false
	}
	if err != nil {
		s.fail(w, r, err)
		return 0, c, false
	}
	return groupID, c, true
}

// publicPage is a concert as anyone holding its public link sees it: no group, no first names.
type publicPage struct {
	*groupRequest // empty: the layout reads its fields
	concertFacts
	Going int // members answering « J'y vais », or « J'y étais » once Past; 0 for a cancelled concert
}

// publicConcert is /c/{token}: the full concert page for a member of its group, else the public card.
func (s *server) publicConcert(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("Vary", "Cookie")
	groupID, c, ok := s.byToken(w, r)
	if !ok {
		return
	}
	gr, err := s.fromCookie(w, r, groupID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if gr != nil {
		s.showConcertPage(w, r, gr, c)
		return
	}
	ss, err := s.store.Statuses(r.Context(), groupID, c.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p := &publicPage{groupRequest: &groupRequest{}, concertFacts: s.facts(c)}
	for _, st := range ss {
		if st.Status == store.Going && c.VenueNotice != store.Cancelled {
			p.Going++
		}
	}
	s.render(w, r, http.StatusOK, "public", p)
}

// mapURL is the OpenStreetMap search for the venue, "" without an address.
func mapURL(c store.Concert) string {
	if c.Address == "" {
		return ""
	}
	return "https://www.openstreetmap.org/search?query=" + url.QueryEscape(c.Venue+", "+c.Address)
}

func (s *server) showConcertPage(w http.ResponseWriter, r *http.Request, gr *groupRequest, c store.Concert) {
	gr.from, gr.concert = "concert", strconv.FormatInt(c.ID, 10) // its URL, /c/{token}, holds neither
	ss, err := s.store.Statuses(r.Context(), gr.Group.ID, c.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	roster, err := s.roster(r.Context(), gr.Group.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p := &concertPage{groupRequest: gr, concertFacts: s.facts(c), Statuses: newStatusBlock(gr, roster, c, ss, "concert", s.upcoming(c)),
		Share: s.shareLink(c), Affiche: !visible(c, ss) && s.upcoming(c), Listed: visible(c, ss)}
	if gr.Me != nil {
		p.MyAgenda = gr.Base + "/settings#agenda"
		p.HasFeed = gr.Me.FeedToken != ""
		if !s.newReplies(w, r, gr) {
			return
		}
	}
	q := r.URL.Query()
	var rev string
	switch {
	case q.Has("saved"):
		p.Saved, p.Notice, rev = true, "Sortie modifiée", q.Get("saved")
	case q.Has("reverted"):
		p.Reverted, p.Notice, rev = true, "Version rétablie", q.Get("reverted")
	}
	// Undo only while that edit is the newest, as banners show only while true.
	if id, err := strconv.ParseInt(rev, 10, 64); err == nil && id != 0 && id == c.LastRevID {
		p.UndoRev = id
	}
	if p.Saved && p.UndoRev != 0 {
		before, err := s.store.Revision(r.Context(), gr.Group.ID, c.ID, p.UndoRev)
		if err != nil && !errors.Is(err, store.ErrNotFound) { // deleted since c was read: the plain banner
			s.fail(w, r, err)
			return
		}
		if cs := s.editChanges(before, c); err == nil && before.Genre == "" && len(cs) == 1 && cs[0].Label == "Genre" {
			p.GenreAdded, p.Notice = true, "Genre ajouté"
			ks, err := s.kinds(r.Context(), gr.Group.ID)
			if err != nil {
				s.fail(w, r, err)
				return
			}
			p.Families = ks.labels(c)
		}
	}
	if gr.Me != nil && c.Genre == "" {
		gs := genreSuggestions
		if c.Source == "" { // an import's genre never makes a kind: « Il reste dans « Autres » »
			ks, err := s.kinds(r.Context(), gr.Group.ID)
			if err != nil {
				s.fail(w, r, err)
				return
			}
			gs = genreChoices(ks)
		}
		p.AddGenre = &genreInput{validate.MaxGenreRunes, gs}
	}
	s.render(w, r, http.StatusOK, "concert", p)
}

func (s *server) editConcert(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	if c, ok := s.concert(w, r, gr); ok {
		s.renderForm(w, r, http.StatusOK, newConcertForm(gr, c, nil))
	}
}

func (s *server) updateConcert(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	id, ok := s.pathID(w, r, gr)
	if !ok || !parseForm(w, r) {
		return
	}
	c, errs := parseConcert(r.PostForm)
	if len(errs) > 0 {
		// The store answers a valid edit of a deleted concert with ErrNotFound; an invalid one gets the same 404.
		saved, ok := s.concert(w, r, gr)
		if !ok {
			return
		}
		c.ID, c.Source = id, saved.Source // the source for the form only: never posted
		s.renderForm(w, r, http.StatusUnprocessableEntity, newConcertForm(gr, c, errs))
		return
	}
	if !s.knownVenue(w, r, gr, &c) {
		return
	}
	rev, err := s.store.UpdateConcert(r.Context(), gr.Group.ID, gr.Me.ID, id, c, s.today())
	s.done(w, r, gr, err, revisedURL(gr, id, "saved", rev))
}

// addGenre is the concert page's « Genre » form: it sets a missing genre and nothing else, so a
// sync since the page was read loses nothing. Already set: back to the page, which shows it,
// with the banner if this member's newest edit set it (a double tap).
func (s *server) addGenre(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	id, ok := s.pathID(w, r, gr)
	if !ok || !parseForm(w, r) {
		return
	}
	genre, ok := validate.Text(r.PostForm.Get("genre"), validate.MaxGenreRunes)
	if !ok {
		s.errorPage(w, r, gr, http.StatusUnprocessableEntity, "Genre invalide",
			fmt.Sprintf("Indique un genre (%d caractères au plus).", validate.MaxGenreRunes))
		return
	}
	rev, err := s.store.SetGenre(r.Context(), gr.Group.ID, gr.Me.ID, id, genre)
	if errors.Is(err, store.ErrHasGenre) {
		rev, err = s.ownGenreRev(r, gr, id)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if rev == 0 {
			seeOther(w, r, fmt.Sprintf("%s/concerts/%d", gr.Base, id))
			return
		}
	}
	s.done(w, r, gr, err, revisedURL(gr, id, "saved", rev))
}

// ownGenreRev returns the concert's newest revision if it is gr.Me's edit of an empty genre, else 0.
func (s *server) ownGenreRev(r *http.Request, gr *groupRequest, id int64) (int64, error) {
	c, err := s.store.Concert(r.Context(), gr.Group.ID, id)
	if err == nil && c.LastRevID != 0 {
		var before store.Revision
		if before, err = s.store.Revision(r.Context(), gr.Group.ID, id, c.LastRevID); err == nil && before.Genre == "" && before.EditedBy == gr.Me.Name {
			return c.LastRevID, nil
		}
	}
	if errors.Is(err, store.ErrNotFound) { // deleted since: the plain page answers 404
		err = nil
	}
	return 0, err
}

// kinds returns the group's dynamic families (groupKinds).
func (s *server) kinds(ctx context.Context, groupID int64) (kinds, error) {
	cs, err := s.store.Concerts(ctx, groupID)
	if err != nil {
		return nil, err
	}
	return groupKinds(cs), nil
}

// knownVenues lists the venues the form offers: those of the group's concerts, most used first,
// one spelling each, the most used (validate.KnownVenue). Not the followed sources' names: some
// are promoters whose events are elsewhere (Retour de Scène).
func (s *server) knownVenues(ctx context.Context, groupID int64) ([]string, error) {
	used, err := s.store.Venues(ctx, groupID)
	if err != nil {
		return nil, err
	}
	var known []string
	for _, v := range used {
		if validate.KnownVenue(v, known) == v && !slices.Contains(known, v) {
			known = append(known, v)
		}
	}
	return known, nil
}

// knownVenue spells c's venue as the group already does (« La Belle electrique » saved as
// « La Belle Électrique »); it answers 500 and returns false if the venues cannot be read.
func (s *server) knownVenue(w http.ResponseWriter, r *http.Request, gr *groupRequest, c *store.Concert) bool {
	known, err := s.knownVenues(r.Context(), gr.Group.ID)
	if err != nil {
		s.fail(w, r, err)
		return false
	}
	c.Venue = validate.KnownVenue(c.Venue, known)
	return true
}

// renderForm renders the concert form, the group's venues offered under « Où » and its genres under « Genre ».
func (s *server) renderForm(w http.ResponseWriter, r *http.Request, status int, f *concertForm) {
	vs, err := s.knownVenues(r.Context(), f.Group.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	f.Venues, f.Genres = vs, genreSuggestions
	if !f.imported { // an import's genre never makes a kind
		ks, err := s.kinds(r.Context(), f.Group.ID)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		f.Genres = genreChoices(ks)
	}
	if f.ID == 0 && r.PostForm.Get("fold") == "1" { // an add form back with an error or a duplicate
		f.fold()
	}
	s.render(w, r, status, "form", f)
}

// revisedURL is the concert page after a write, with its banner naming revision rev (none if 0: nothing changed).
func revisedURL(gr *groupRequest, id int64, banner string, rev int64) string {
	u := fmt.Sprintf("%s/concerts/%d?%s", gr.Base, id, banner)
	if rev != 0 {
		u += "=" + strconv.FormatInt(rev, 10)
	}
	return u
}

// refreshConcert is « Relire la billetterie »: it reads the posted ticket link's page (s.prefill,
// the hop to a venue's billetterie included), fills the empty fields of the edit form, as posted,
// from it (and replaces a venue page's ticket link by the billetterie it names), offers its other
// differing values under their field, « Complet » only when the page tells, and shows the form
// again without saving. One path for every concert, imported or added by hand. With use=<field>,
// « Utiliser » takes that field's offered value, posted back with the form, and reads nothing.
func (s *server) refreshConcert(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	saved, ok := s.concert(w, r, gr)
	if !ok || !parseForm(w, r) {
		return
	}
	c, errs := parseConcert(r.PostForm)
	c.ID, c.Source = saved.ID, saved.Source // the source for the form only: nothing is saved here
	if use := r.PostForm.Get("use"); use != "" {
		f := newConcertForm(gr, c, nil)
		src := map[string]string{}
		for _, fd := range f.Fields {
			if k := "source_" + fd.Name; r.PostForm.Has(k) {
				src[fd.Name] = r.PostForm.Get(k)
			}
		}
		used := ""
		for i := range f.Fields {
			if fd := &f.Fields[i]; fd.Name == use && r.PostForm.Has("source_"+use) && src[use] != fd.Value {
				fd.Value, fd.Autofocus, fd.DescribedBy, used = src[use], true, "refresh-summary", fd.Label
			}
		}
		if used != "" && use == "artist" { // the links follow the new line-up, as htmx does on a change
			f.Listen = listenInputs(store.Concert{Artist: src[use], Listen: c.Listen}, nil)
		}
		diffs := s.offer(f, src, used == "")
		if used != "" {
			f.Summary = used + " : valeur de la billetterie reprise. "
		}
		f.Summary += differ(diffs)
		s.renderForm(w, r, http.StatusOK, f)
		return
	}
	if errs["ticket_url"] == "" && c.TicketURL == "" {
		errs["ticket_url"] = "Indique d'abord le lien de billetterie."
	}
	// Other errors wait for « Enregistrer »; 200 like the add form's prefill, as htmx swaps no 4xx.
	if errs["ticket_url"] != "" {
		s.renderForm(w, r, http.StatusOK, newConcertForm(gr, c, map[string]string{"ticket_url": errs["ticket_url"]}))
		return
	}
	src, soldOutKnown, problem, _ := s.prefill(r, gr, c.TicketURL)
	if problem == unreadablePaste {
		problem = unreadableRefresh
	}
	if problem != "" {
		f := newConcertForm(gr, c, nil)
		f.PrefillMsg, f.RefreshFocus = problem, true
		s.renderForm(w, r, http.StatusOK, f)
		return
	}
	hopped := src.TicketURL != c.TicketURL // the ticket link was a venue page's, replaced by the billetterie it names
	f := newConcertForm(gr, c, nil)
	values := map[string]string{} // by field name; sold_out only when the page tells (offers.availability)
	for _, fd := range newConcertForm(nil, src, nil).Fields {
		if fd.Type != "checkbox" || soldOutKnown {
			values[fd.Name] = fd.Value
		}
	}
	var filled []string
	firstFilled := 0
	for i := range f.Fields {
		fd := &f.Fields[i]
		if fd.Type != "checkbox" && values[fd.Name] != "" && (fd.Value == "" || hopped && fd.Name == "ticket_url") {
			fd.Value = values[fd.Name]
			if filled == nil {
				firstFilled = i
			}
			filled = append(filled, fd.Label)
		}
	}
	firstLink := fillListen(f, src.Listen)
	if firstLink >= 0 {
		filled = append(filled, "Liens d'écoute")
	}
	diffs := s.offer(f, values, true) // focus on the first difference, if any
	switch {
	case diffs != nil:
		if filled != nil {
			f.Summary = "Complété depuis la billetterie : " + strings.Join(filled, ", ") + ". "
		}
		f.Summary += differ(diffs)
	case filled == nil:
		f.PrefillMsg, f.RefreshFocus = "Rien de nouveau sur la billetterie.", true
	default:
		f.PrefillMsg = "Complété depuis la billetterie : " + strings.Join(filled, ", ") + ". Vérifie puis enregistre."
		if firstLink >= 0 && (len(filled) == 1 || firstFilled > 0) { // the links come right after « Quoi »
			f.Listen[firstLink].Autofocus, f.Listen[firstLink].DescribedBy = true, "prefill-msg"
		} else {
			f.Fields[firstFilled].Autofocus, f.Fields[firstFilled].DescribedBy = true, "prefill-msg"
		}
	}
	s.renderForm(w, r, http.StatusOK, f)
}

// offer marks the fields whose source value differs from the form's, and returns their labels.
// The description is never compared, and an empty source value is offered only for the
// checkbox: a value the source leaves out is never cleared. With focus, the first one gets it.
func (s *server) offer(f *concertForm, src map[string]string, focus bool) (labels []string) {
	for i := range f.Fields {
		fd := &f.Fields[i]
		v, ok := src[fd.Name]
		if !ok || v == fd.Value || fd.Name == "description" || (v == "" && fd.Type != "checkbox") {
			continue
		}
		fd.Offered, fd.Source, fd.SourceText = true, v, s.fieldText(fd.Name, v)
		if fd.Name == "sold_out" {
			fd.SourceText = map[string]string{"": "pas complet", "1": "complet"}[v]
		}
		fd.DescribedBy = fd.Name + "-source"
		if focus && labels == nil {
			fd.Autofocus, fd.DescribedBy = true, "refresh-summary "+fd.DescribedBy
		}
		labels = append(labels, fd.Label)
	}
	return labels
}

// differ is the summary's sentence on the differing fields, then the reminder that nothing is saved.
func differ(labels []string) string {
	var b strings.Builder
	switch len(labels) {
	case 0:
	case 1:
		b.WriteString("1 champ diffère : " + labels[0] + ". ")
	default:
		fmt.Fprintf(&b, "%d champs diffèrent : %s. ", len(labels), strings.Join(labels, ", "))
	}
	b.WriteString("Rien n'est enregistré avant « Enregistrer ».")
	return b.String()
}

func (s *server) deleteConcert(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	if id, ok := s.pathID(w, r, gr); ok {
		err := s.store.DeleteConcert(r.Context(), gr.Group.ID, gr.Me.ID, id)
		s.done(w, r, gr, err, fmt.Sprintf("%s?deleted=%d", gr.Base, id))
	}
}

func (s *server) restoreConcert(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	id, ok := s.pathID(w, r, gr)
	if !ok {
		return
	}
	err := s.store.RestoreConcert(r.Context(), gr.Group.ID, gr.Me.ID, id, s.today())
	target := fmt.Sprintf("%s?restored=%d#c%d", gr.Base, id, id)
	if err == nil {
		// An import nobody answered is back in « À l'affiche », not in the list: the banner goes with
		// its card; once past, it is in no view.
		var c store.Concert
		var ss []store.Status
		if c, err = s.store.Concert(r.Context(), gr.Group.ID, id); err == nil {
			ss, err = s.store.Statuses(r.Context(), gr.Group.ID, id)
		}
		switch {
		case err != nil || visible(c, ss):
		case s.upcoming(c):
			target = fmt.Sprintf("%s/listings?restored=%d#c%d", gr.Base, id, id)
		default:
			target = gr.Base
		}
	}
	s.done(w, r, gr, err, target)
}

// pageURL is the absolute public link of a concert page, safe to hand outside the group.
func (s *server) pageURL(c store.Concert) string {
	return s.abs("/c/" + c.Token)
}

// shareURL is « Partager » without the share sheet: WhatsApp with the concert and its page.
func (s *server) shareURL(c store.Concert) string {
	text := s.shareText(c) + "\n" + s.pageURL(c)
	// %20, not +: WhatsApp shows a literal + otherwise.
	return "https://wa.me/?text=" + strings.ReplaceAll(url.QueryEscape(text), "+", "%20")
}

func (s *server) shareText(c store.Concert) string {
	return fmt.Sprintf("%s, %s, %s", noticedTitle(c), s.when(c), c.Venue)
}

// shareLink is « Partager »: the device's share sheet (share.js) with Text and URL, else WhatsApp (ADR 0010).
type shareLink struct{ WhatsApp, Text, URL string }

func (s *server) shareLink(c store.Concert) shareLink {
	return shareLink{s.shareURL(c), s.shareText(c), s.pageURL(c)}
}
