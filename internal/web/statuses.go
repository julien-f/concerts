package web

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"concerts/internal/store"
)

// answer is one value of a member's answer or rating: its button and its line (one or several names).
type answer struct{ Value, Button, One, Many string }

// statusLabels: button order is interested, going; lines list them the other way round.
var statusLabels = []answer{
	{store.Interested, "Ça m'intéresse", "Intérêt", "Intérêt"},
	{store.Going, "J'y vais", "Y va", "Y vont"},
}

// ratingLabels, in button and line order; the third is a joke the group asked for, verbatim.
var ratingLabels = []answer{
	{store.Liked, "J'ai aimé", "A aimé", "Ont aimé"},
	{store.Disliked, "J'ai pas aimé", "N'a pas aimé", "N'ont pas aimé"},
	{store.Extreme, "C'était ultra méga ou yé trop naze", "Ultra méga ou yé trop naze", "Ultra méga ou yé trop naze"},
}

// notRateable answers a rating of a concert not past or not answered « J'y vais ».
const notRateable = "Pour noter un concert passé, il faut avoir répondu “J'y vais”."

// wentLabel replaces going's labels on a past concert: an interest no longer matters, being there does.
var wentLabel = answer{store.Going, "J'y étais", "Y était", "Y étaient"}

// statusLine is one line of names; Status (a status or a rating) names its icon.
type statusLine struct{ Status, Label, Names string }

type statusButton struct {
	Status, Label string // Status is the value posted: a status or a rating
	Pressed       bool
}

// buttonForm is one row of buttons posting to Field (route and field: "status" or "rating").
type buttonForm struct {
	Field, Group string // Group: the buttons' group label
	Buttons      []statusButton
}

// statusBlock is the names per status (and rating, once past) and, for an identified member,
// their buttons; the card and the concert page share it, and htmx swaps it alone.
type statusBlock struct {
	Base      string
	ConcertID int64
	Artist    string
	Back      string // where a no-JS answer returns: "list", "mine", "concert" or "affiche"
	Salle     string // under « À l'affiche », the view's venue filter, kept by a no-JS answer
	Lines     []statusLine
	Forms     []buttonForm // the status buttons, then, past and if I went, the rating buttons
	Note      string       // after a swap that took the import out of the list, or refused a rating
	Refused   bool         // Note says a rating was refused: the pressed button is gone, so it takes the focus
	Said      string       // after a swap under « À l'affiche », written out of band into its status region
}

// statusOf is memberID's answer among statuses, "" if none.
func statusOf(statuses []store.Status, memberID int64) string {
	return answerOf(statuses, memberID).Status
}

// answerOf is memberID's row among statuses, zero if none.
func answerOf(statuses []store.Status, memberID int64) store.Status {
	for _, st := range statuses {
		if st.Member.ID == memberID {
			return st
		}
	}
	return store.Status{}
}

// newStatusBlock builds the block. Upcoming: status lines, and status buttons for an identified
// member. Past: rated members on their rating's line, before « Y était » and « Intérêt »; one
// status button, « J'y étais » (going), then rating buttons for a member who went. A rating kept on
// a concert moved to the future is ignored.
func newStatusBlock(gr *groupRequest, c store.Concert, statuses []store.Status, back string, upcoming bool) statusBlock {
	b := statusBlock{Base: gr.Base, ConcertID: c.ID, Artist: c.Artist, Back: back}
	names := map[string][]string{}
	for _, st := range statuses {
		key := st.Status
		if !upcoming && st.Rating != "" {
			key = st.Rating
		}
		names[key] = append(names[key], st.Member.Name)
	}
	var order []answer
	if !upcoming {
		order = append(order, ratingLabels...)
	}
	for i := len(statusLabels) - 1; i >= 0; i-- {
		l := statusLabels[i]
		if !upcoming && l.Value == store.Going {
			l = wentLabel
		}
		order = append(order, l)
	}
	for _, l := range order {
		switch n := names[l.Value]; len(n) {
		case 0:
		case 1:
			b.Lines = append(b.Lines, statusLine{l.Value, l.One, n[0]})
		default:
			b.Lines = append(b.Lines, statusLine{l.Value, l.Many, strings.Join(n, ", ")})
		}
	}
	if gr.Me == nil {
		return b
	}
	mine := answerOf(statuses, gr.Me.ID)
	status := buttonForm{Field: "status", Group: "Ma réponse pour " + c.Artist}
	if !upcoming {
		status.Buttons = []statusButton{{store.Going, wentLabel.Button, mine.Status == store.Going}}
		b.Forms = append(b.Forms, status)
		if mine.Status == store.Going {
			rating := buttonForm{Field: "rating", Group: "Mon avis sur " + c.Artist}
			for _, l := range ratingLabels {
				rating.Buttons = append(rating.Buttons, statusButton{l.Value, l.Button, l.Value == mine.Rating})
			}
			b.Forms = append(b.Forms, rating)
		}
		return b
	}
	for _, l := range statusLabels {
		status.Buttons = append(status.Buttons, statusButton{l.Value, l.Button, l.Value == mine.Status})
	}
	b.Forms = append(b.Forms, status)
	return b
}

// valid reports whether v is "" (clearing) or one of labels' values.
func valid(labels []answer, v string) bool {
	return v == "" || slices.ContainsFunc(labels, func(l answer) bool { return l.Value == v })
}

// setRating records my rating of a past concert; htmx gets the new status block (with the reason
// if refused: htmx swaps no 4xx), a browser without JS a 303 back or a plain 422.
func (s *server) setRating(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	c, ok := s.concert(w, r, gr)
	if !ok || !parseForm(w, r) {
		return
	}
	rating := r.PostForm.Get("rating")
	if !valid(ratingLabels, rating) {
		http.Error(w, "Avis inconnu.", http.StatusBadRequest)
		return
	}
	// Past cards are folded and may be beyond the first ones rendered: past=all opens them all.
	back, target := "list", fmt.Sprintf("%s?past=all#c%d", gr.Base, c.ID)
	switch r.PostForm.Get("back") {
	case "concert":
		back, target = "concert", fmt.Sprintf("%s/concerts/%d", gr.Base, c.ID)
	case "mine":
		back, target = "mine", fmt.Sprintf("%s?mine=1&past=all#c%d", gr.Base, c.ID)
	}
	today := s.today() // once, so a refusal at midnight comes with the block of the same day
	err := s.store.SetRating(r.Context(), gr.Group.ID, c.ID, gr.Me.ID, rating, today)
	refused := errors.Is(err, store.ErrNotRateable)
	switch {
	case refused && !isHTMX(r):
		http.Error(w, notRateable, http.StatusUnprocessableEntity)
		return
	case !refused && (err != nil || !isHTMX(r)):
		s.done(w, r, gr, err, target)
		return
	}
	ss, err := s.store.Statuses(r.Context(), gr.Group.ID, c.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	b := newStatusBlock(gr, c, ss, back, c.Date >= today)
	if refused {
		b.Note, b.Refused = notRateable, true
	}
	s.fragment(w, r, "statuses", b)
}

// setStatus records my answer; htmx gets the new status block (under « À l'affiche », with the
// status region's text out of band), a browser without JS a 303 back.
func (s *server) setStatus(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	c, ok := s.concert(w, r, gr)
	if !ok || !parseForm(w, r) {
		return
	}
	status := r.PostForm.Get("status")
	if !valid(statusLabels, status) {
		http.Error(w, "Statut inconnu.", http.StatusBadRequest)
		return
	}
	back, target := "list", fmt.Sprintf("%s#c%d", gr.Base, c.ID)
	switch r.PostForm.Get("back") {
	case "concert":
		back, target = "concert", fmt.Sprintf("%s/concerts/%d", gr.Base, c.ID) // sets the group cookie on its way to /c
	case "mine":
		back, target = "mine", fmt.Sprintf("%s?mine=1#c%d", gr.Base, c.ID)
	case "affiche":
		back = "affiche"
	}
	var listed bool // under « À l'affiche », whether the import was in the list before this answer
	if back == "affiche" {
		if isHTMX(r) {
			ss, err := s.store.Statuses(r.Context(), gr.Group.ID, c.ID)
			if err != nil {
				s.fail(w, r, err)
				return
			}
			listed = len(ss) > 0
		} else {
			target = afficheURL(gr, r.PostForm.Get("salle"), c.ID)
		}
	}
	err := s.store.SetStatus(r.Context(), gr.Group.ID, c.ID, gr.Me.ID, status)
	// Without JS, clearing an import's answer in the list may take its card out of the list.
	leaving := c.Source != "" && status == "" && (back == "list" || back == "mine")
	if err != nil || (!isHTMX(r) && !leaving) {
		s.done(w, r, gr, err, target)
		return
	}
	ss, err := s.store.Statuses(r.Context(), gr.Group.ID, c.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	switch {
	case !isHTMX(r):
		switch {
		case visible(c, ss):
		case s.upcoming(c):
			target = afficheURL(gr, "", c.ID) // its card left the list: follow it
		case back == "mine":
			target = gr.Base + "?mine=1" // past, it is in no view
		default:
			target = gr.Base
		}
		seeOther(w, r, target)
	default:
		b := newStatusBlock(gr, c, ss, back, s.upcoming(c))
		if leaving && !visible(c, ss) && s.upcoming(c) {
			b.Note = "Retiré de la liste du groupe, toujours à l'affiche."
		}
		if back == "affiche" {
			b.Salle = r.PostForm.Get("salle")
			b.Said = afficheSaid(c, ss, gr.Me.ID, listed)
		}
		s.fragment(w, r, "statuses", b)
	}
}

// afficheURL is « À l'affiche », under venue salle unless "", at concert id; the page ignores
// a venue the group does not follow.
func afficheURL(gr *groupRequest, salle string, id int64) string {
	u := gr.Base + "?affiche=1"
	if salle != "" {
		u += "&salle=" + url.QueryEscape(salle)
	}
	return fmt.Sprintf("%s#c%d", u, id)
}

// afficheSaid is what an answer under « À l'affiche » writes into its status region: the answer,
// and whether it moved the import into or out of the list (listed: in it before the answer).
func afficheSaid(c store.Concert, ss []store.Status, me int64, listed bool) string {
	mine := statusOf(ss, me)
	for _, l := range statusLabels {
		if l.Value != mine {
			continue
		}
		if listed {
			return c.Artist + "\u202f: " + l.Button + "."
		}
		return c.Artist + "\u202f: " + l.Button + ". Ajouté à la liste du groupe."
	}
	switch {
	case len(ss) > 0:
		return c.Artist + "\u202f: réponse retirée, toujours dans la liste du groupe."
	case listed:
		return "Retiré de la liste du groupe."
	}
	return c.Artist + "\u202f: pas de réponse." // a clear from a stale tab: nothing left the list
}

// fragment renders one shared template (from partials.html) for htmx to swap in.
func (s *server) fragment(w http.ResponseWriter, r *http.Request, name string, data any) {
	var buf bytes.Buffer
	if err := s.pages["group"].ExecuteTemplate(&buf, name, data); err != nil {
		s.fail(w, r, fmt.Errorf("render %s: %w", name, err))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}
