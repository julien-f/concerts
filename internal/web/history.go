package web

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"concerts/internal/store"
	"concerts/internal/validate"
)

// change is one field an edit changed, formatted for reading; "" is an empty value.
type change struct{ Label, Before, After string }

// edit is one entry of a concert's history.
type edit struct {
	RevID   int64
	By, At  string  // « Tom » ("" once deleted), « mar. 3 mars à 18 h 05 »
	Disc    *person // the editor's, nil once deleted
	Changes []change
}

type historyPage struct {
	*groupRequest
	store.Concert
	Edits   []edit
	Created string // when it was added or imported: « lun. 1 juin à 22 h »
}

// showHistory lists a concert's edits, newest first, each with the fields it changed.
func (s *server) showHistory(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	c, ok := s.concert(w, r, gr)
	if !ok {
		return
	}
	rs, err := s.store.Revisions(r.Context(), gr.Group.ID, c.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	roster, err := s.roster(r.Context(), gr.Group.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p := &historyPage{groupRequest: gr, Concert: c, Created: s.at(c.CreatedAt)}
	after := c // values each edit produced: the next newer revision's, or the current ones
	for _, rev := range rs {
		e := edit{RevID: rev.ID, By: rev.EditedBy, At: s.at(rev.EditedAt), Changes: s.editChanges(rev, after)}
		if d, ok := roster[rev.EditedByID]; ok {
			e.Disc = &d
		}
		p.Edits = append(p.Edits, e)
		after = rev.Concert
	}
	s.render(w, r, http.StatusOK, "history", p)
}

// at is t in Paris, as the history dates it: « lun. 1 juin à 22 h ».
func (s *server) at(t time.Time) string {
	t = t.In(validate.Paris)
	return s.frDate(t.Format(time.DateOnly)) + " à " + validate.FrTime(t.Format("15:04"))
}

// editChanges lists what revision rev's edit changed, after being the values it produced: the
// genre alone for a genre-only revision, as a sync's later updates of the other fields leave no revision.
func (s *server) editChanges(rev store.Revision, after store.Concert) []change {
	if rev.GenreOnly {
		genre := after.Genre
		after = rev.Concert
		after.Genre = genre
	}
	return s.changes(rev.Concert, after)
}

// changes lists the form fields that differ between before and after, labelled as in the form.
func (s *server) changes(before, after store.Concert) []change {
	b, a := newConcertForm(nil, before, nil).Fields, newConcertForm(nil, after, nil).Fields
	var cs []change
	for i := range b {
		if b[i].Value != a[i].Value {
			cs = append(cs, change{b[i].Label, s.changeText(b[i].Name, b[i].Value), s.changeText(a[i].Name, a[i].Value)})
		}
		if b[i].Name == "artist" && before.Listen != after.Listen { // as in the form, under « Artiste »
			cs = append(cs, change{"Liens d'écoute", listenText(before.Listen), listenText(after.Listen)})
		}
	}
	return cs
}

// changeText is fieldText, but "" for an empty value, which the history shows apart.
func (s *server) changeText(name, v string) string {
	if v == "" && name != "sold_out" {
		return ""
	}
	return s.fieldText(name, v)
}

// fieldText is a form value as the concert page shows it.
func (s *server) fieldText(name, v string) string {
	switch {
	case name == "sold_out" && v == "":
		return "non"
	case name == "sold_out":
		return "oui"
	case v == "":
		return "(vide)"
	case name == "date" || name == "on_sale_date":
		return s.frDate(v)
	case name == "time":
		return validate.FrTime(v)
	}
	return v
}

// revertConcert goes back to a revision: an ordinary edit with its values, which today's
// validation must still accept, so it is recorded and can be undone in turn.
func (s *server) revertConcert(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	id, ok := s.pathID(w, r, gr)
	if !ok {
		return
	}
	revID, err := strconv.ParseInt(r.PathValue("rev"), 10, 64)
	if err != nil {
		s.notFound(w, r, gr)
		return
	}
	rev, err := s.store.Revision(r.Context(), gr.Group.ID, id, revID)
	if errors.Is(err, store.ErrNotFound) {
		s.notFound(w, r, gr)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if rev.GenreOnly && s.revertGenre(w, r, gr, id, rev) {
		return
	}
	c, errs := validate.Concert(rev.Concert)
	if len(errs) > 0 {
		s.errorPage(w, r, gr, http.StatusUnprocessableEntity, "Version plus valide", "Cette version n'est plus valide : modifie le concert à la main.")
		return
	}
	newRev, err := s.store.UpdateConcert(r.Context(), gr.Group.ID, gr.Me.ID, id, c, s.today())
	s.done(w, r, gr, err, revisedURL(gr, id, "reverted", newRev))
}

// revertGenre goes back before a genre-only revision: its genre alone, as the venue's later
// updates of the other fields are no member's edit; itself genre only, so it can be undone the
// same way. It returns false, having answered nothing, if a full revision followed rev: then
// going back is an ordinary revert.
func (s *server) revertGenre(w http.ResponseWriter, r *http.Request, gr *groupRequest, id int64, rev store.Revision) bool {
	genre := rev.Genre
	if genre != "" {
		var ok bool
		if genre, ok = validate.Text(genre, validate.MaxGenreRunes); !ok {
			s.errorPage(w, r, gr, http.StatusUnprocessableEntity, "Version plus valide", "Cette version n'est plus valide : modifie le concert à la main.")
			return true
		}
	}
	newRev, err := s.store.RevertGenre(r.Context(), gr.Group.ID, gr.Me.ID, id, rev.ID, genre)
	if errors.Is(err, store.ErrEditedSince) {
		return false
	}
	s.done(w, r, gr, err, revisedURL(gr, id, "reverted", newRev))
	return true
}
