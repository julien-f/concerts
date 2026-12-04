package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"concerts/internal/store"
)

// answer is one value of a member's answer, rating or ticket: its button and its line (one or several names).
type answer struct{ Value, Button, One, Many string }

// statusLabels: button order is interested, going; lines list them the other way round.
var statusLabels = []answer{
	{Value: store.Interested, Button: "Ça m'intéresse", One: "Intérêt", Many: "Intérêt"},
	{Value: store.Going, Button: "J'y vais", One: "Y va", Many: "Y vont"},
}

// ratingLabels, in button and line order: four levels, no neutral.
var ratingLabels = []answer{
	{Value: store.Loved, Button: "J'ai adoré", One: "A adoré", Many: "Ont adoré"},
	{Value: store.Liked, Button: "J'ai aimé", One: "A aimé", Many: "Ont aimé"},
	{Value: store.Disliked, Button: "J'ai pas aimé", One: "N'a pas aimé", Many: "N'ont pas aimé"},
	{Value: store.Hated, Button: "J'ai détesté", One: "A détesté", Many: "Ont détesté"},
}

// seekLabel is the ticket sought; its line counts names.
var seekLabel = answer{Value: store.Seek, Button: "Je cherche un billet", One: "Cherche un billet", Many: "Cherchent un billet"}

// spareLabels, in button order: the digit is the button; the line counts places, not names.
var spareLabels = []answer{
	{Value: store.Spare1, Button: "1"},
	{Value: store.Spare2, Button: "2"},
	{Value: store.Spare3, Button: "3"},
	{Value: store.Spare4, Button: "4"},
}

// ticketLabels are the values the ticket field takes.
var ticketLabels = append([]answer{seekLabel}, spareLabels...)

// notRateable answers a rating of a concert not past or not answered « J'y vais ».
const notRateable = "Pour noter un concert passé, il faut avoir répondu “J'y vais”."

// noTicket answers a ticket on a concert not upcoming or not answered (« J'y vais » for spare places).
const noTicket = "Pour chercher un billet sur un concert à venir, réponds d'abord\u202f; pour proposer des places, réponds “J'y vais”."

// wentLabel replaces going's labels on a past concert: an interest no longer matters, being there does.
var wentLabel = answer{Value: store.Going, Button: "J'y étais", One: "Y était", Many: "Y étaient"}

// statusLine is one line of names; Icon names its icon (a status, a rating, "seek" or "spare").
type statusLine struct{ Icon, Label, Names string }

type statusButton struct {
	Status, Label string // Status is the value posted: a status, a rating or a ticket
	Icon          string // "" for none
	Name          string // the accessible name when Label alone is not enough
	Pressed       bool
}

// buttonForm is one row of buttons posting to Field (route and field: "status", "rating" or "ticket").
type buttonForm struct {
	Field, Class string // Class: "", "rating", "seek" or "spare"
	Group        string // the buttons' group label, hidden unless Legend
	Legend       bool   // Group is shown beside the buttons, with « pour <artist> » hidden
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
	Forms     []buttonForm // the status buttons, then the rating (past, if I went) or ticket buttons
	Tickets   string       // on an upcoming card (not the concert page), the ticket link, « Billets »
	Note      string       // after a swap that took the import out of the list or my spare places, or refused a rating or ticket
	Refused   bool         // Note says a rating or ticket was refused: the pressed button may be gone, so it takes the focus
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
// a concert moved to the future is ignored, as tickets kept on one moved to the past. Upcoming, ticket
// lines follow, and on the concert page, a member who answered gets ticket buttons (spare places if going).
func newStatusBlock(gr *groupRequest, c store.Concert, statuses []store.Status, back string, upcoming bool) statusBlock {
	b := statusBlock{Base: gr.Base, ConcertID: c.ID, Artist: c.Artist, Back: back}
	if upcoming && back != "concert" {
		b.Tickets = c.TicketURL
	}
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
			b.Lines = append(b.Lines, statusLine{Icon: l.Value, Label: l.One, Names: n[0]})
		default:
			b.Lines = append(b.Lines, statusLine{Icon: l.Value, Label: l.Many, Names: strings.Join(n, ", ")})
		}
	}
	if upcoming {
		b.Lines = append(b.Lines, ticketLines(statuses)...)
	}
	if gr.Me == nil {
		return b
	}
	mine := answerOf(statuses, gr.Me.ID)
	status := buttonForm{Field: "status", Group: "Ma réponse pour " + c.Artist}
	if !upcoming {
		status.Buttons = []statusButton{{Status: store.Going, Label: wentLabel.Button, Icon: store.Going, Pressed: mine.Status == store.Going}}
		b.Forms = append(b.Forms, status)
		if mine.Status == store.Going {
			rating := buttonForm{Field: "rating", Class: "rating", Group: "Mon avis sur " + c.Artist}
			for _, l := range ratingLabels {
				rating.Buttons = append(rating.Buttons, statusButton{Status: l.Value, Label: l.Button, Icon: l.Value, Pressed: l.Value == mine.Rating})
			}
			b.Forms = append(b.Forms, rating)
		}
		return b
	}
	for _, l := range statusLabels {
		status.Buttons = append(status.Buttons, statusButton{Status: l.Value, Label: l.Button, Icon: l.Value, Pressed: l.Value == mine.Status})
	}
	b.Forms = append(b.Forms, status)
	if back != "concert" || mine.Status == "" {
		return b
	}
	// Both forms post the ticket field, so pressing one replaces the other.
	b.Forms = append(b.Forms, buttonForm{Field: "ticket", Class: "seek", Group: "Billet pour " + c.Artist, Buttons: []statusButton{
		{Status: store.Seek, Label: seekLabel.Button, Icon: "seek", Pressed: mine.Ticket == store.Seek},
	}})
	if mine.Status == store.Going {
		spare := buttonForm{Field: "ticket", Class: "spare", Group: "Places en trop", Legend: true}
		for i, l := range spareLabels {
			name := l.Button + " place en trop"
			if i > 0 {
				name = l.Button + " places en trop"
			}
			spare.Buttons = append(spare.Buttons, statusButton{Status: l.Value, Label: l.Button, Name: name, Pressed: l.Value == mine.Ticket})
		}
		b.Forms = append(b.Forms, spare)
	}
	return b
}

// ticketLines are « Cherche(nt) un billet » and « Place(s) en trop », the latter with each
// member's places from 2 and singular only for one place in all.
func ticketLines(statuses []store.Status) []statusLine {
	var seekers, spares []string
	places := 0
	for _, st := range statuses {
		switch n := spareCount(st.Ticket); {
		case st.Ticket == store.Seek:
			seekers = append(seekers, st.Member.Name)
		case n == 1:
			places++
			spares = append(spares, st.Member.Name)
		case n > 1:
			places += n
			spares = append(spares, fmt.Sprintf("%s (%d)", st.Member.Name, n))
		}
	}
	var lines []statusLine
	switch len(seekers) {
	case 0:
	case 1:
		lines = append(lines, statusLine{Icon: "seek", Label: seekLabel.One, Names: seekers[0]})
	default:
		lines = append(lines, statusLine{Icon: "seek", Label: seekLabel.Many, Names: strings.Join(seekers, ", ")})
	}
	switch places {
	case 0:
	case 1:
		lines = append(lines, statusLine{Icon: "spare", Label: "Place en trop", Names: spares[0]})
	default:
		lines = append(lines, statusLine{Icon: "spare", Label: "Places en trop", Names: strings.Join(spares, ", ")})
	}
	return lines
}

// spareCount is the number of spare places ticket offers, 0 if none.
func spareCount(ticket string) int {
	for i, l := range spareLabels {
		if l.Value == ticket {
			return i + 1
		}
	}
	return 0
}

// valid reports whether v is "" (clearing) or one of labels' values.
func valid(labels []answer, v string) bool {
	return v == "" || slices.ContainsFunc(labels, func(l answer) bool { return l.Value == v })
}

// choice is a field set by buttons beside the answer, through setChoice: the rating or the ticket.
type choice struct {
	field, unknown string // unknown: the 400 message for a value not in labels
	labels         []answer
	set            func(st *store.Store, ctx context.Context, groupID, concertID, memberID int64, value, today string) error
	refusal        error  // set's error when the concert or my answer does not allow the value
	refused        string // what the refusal tells the member
	// targets is the block's back and the no-JS redirect for a posted back.
	targets func(gr *groupRequest, id int64, back string) (string, string)
}

var ratingChoice = choice{field: "rating", unknown: "Avis inconnu.", labels: ratingLabels, set: (*store.Store).SetRating,
	refusal: store.ErrNotRateable, refused: notRateable,
	targets: func(gr *groupRequest, id int64, back string) (string, string) {
		switch back {
		case "concert":
			return "concert", fmt.Sprintf("%s/concerts/%d", gr.Base, id)
		case "mine":
			return "mine", fmt.Sprintf("%s?mine=1&past=all#c%d", gr.Base, id)
		}
		// Past cards are folded and may be beyond the first ones rendered: past=all opens them all.
		return "list", fmt.Sprintf("%s?past=all#c%d", gr.Base, id)
	}}

// ticketChoice's buttons are on the concert page only: the block it returns stays the page's,
// whatever was posted, so that its ticket buttons survive the swap.
var ticketChoice = choice{field: "ticket", unknown: "Billet inconnu.", labels: ticketLabels, set: (*store.Store).SetTicket,
	refusal: store.ErrNoTicket, refused: noTicket,
	targets: func(gr *groupRequest, id int64, _ string) (string, string) {
		return "concert", fmt.Sprintf("%s/concerts/%d", gr.Base, id)
	}}

func (s *server) setRating(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	s.setChoice(w, r, gr, ratingChoice)
}

func (s *server) setTicket(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	s.setChoice(w, r, gr, ticketChoice)
}

// setChoice records my rating or ticket; htmx gets the new status block (with the reason if
// refused: htmx swaps no 4xx), a browser without JS a 303 back or a plain 422.
func (s *server) setChoice(w http.ResponseWriter, r *http.Request, gr *groupRequest, ch choice) {
	c, ok := s.concert(w, r, gr)
	if !ok || !parseForm(w, r) {
		return
	}
	value := r.PostForm.Get(ch.field)
	if !valid(ch.labels, value) {
		http.Error(w, ch.unknown, http.StatusBadRequest)
		return
	}
	back, target := ch.targets(gr, c.ID, r.PostForm.Get("back"))
	today := s.today() // once, so a refusal at midnight comes with the block of the same day
	err := ch.set(s.store, r.Context(), gr.Group.ID, c.ID, gr.Me.ID, value, today)
	refused := errors.Is(err, ch.refusal)
	switch {
	case refused && !isHTMX(r):
		http.Error(w, ch.refused, http.StatusUnprocessableEntity)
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
		b.Note, b.Refused = ch.refused, true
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
	if back == "affiche" && !isHTMX(r) {
		target = afficheURL(gr, r.PostForm.Get("salle"), c.ID)
	}
	// Under htmx, the answers before this one: whether the import was in the list (« À l'affiche »)
	// and whether this answer drops my spare places.
	var before []store.Status
	if isHTMX(r) && (back == "affiche" || status == store.Interested && s.upcoming(c)) {
		var err error
		if before, err = s.store.Statuses(r.Context(), gr.Group.ID, c.ID); err != nil {
			s.fail(w, r, err)
			return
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
		switch {
		case leaving && !visible(c, ss) && s.upcoming(c):
			b.Note = "Retiré de la liste du groupe, toujours à l'affiche."
		case status == store.Interested && s.upcoming(c) && spareCount(answerOf(before, gr.Me.ID).Ticket) > 0:
			b.Note = "Places en trop retirées."
		}
		if back == "affiche" {
			b.Salle = r.PostForm.Get("salle")
			b.Said = afficheSaid(c, ss, gr.Me.ID, len(before) > 0)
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
