package web

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"concerts/internal/push"
	"concerts/internal/store"
	"concerts/internal/validate"
)

// answer is one value of a member's answer, rating or ticket: its button and its line (one or several names).
type answer struct{ Value, Button, One, Many string }

// statusLabels: button order is interested, going; lines list them the other way round.
var statusLabels = []answer{
	{Value: store.Interested, Button: "Ça m'intéresse", One: "Intéresse", Many: "Intéresse"},
	{Value: store.Going, Button: "J'y vais", One: "Y va", Many: "Y vont"},
}

// ratingLabels, in button and line order: four levels, no neutral.
var ratingLabels = []answer{
	{Value: store.Loved, Button: "J'ai adoré", One: "A adoré", Many: "Ont adoré"},
	{Value: store.Liked, Button: "J'ai aimé", One: "A aimé", Many: "Ont aimé"},
	{Value: store.Disliked, Button: "J'ai pas aimé", One: "N'a pas aimé", Many: "N'ont pas aimé"},
	{Value: store.Hated, Button: "J'ai détesté", One: "A détesté", Many: "Ont détesté"},
}

// spareLabels, in button order, the values the ticket field takes: the digit is the button;
// the line counts places, not names.
var spareLabels = []answer{
	{Value: store.Spare1, Button: "1"},
	{Value: store.Spare2, Button: "2"},
	{Value: store.Spare3, Button: "3"},
	{Value: store.Spare4, Button: "4"},
}

// notRateable answers a rating of a concert not past or not answered « J'y vais ».
const notRateable = "Pour noter une sortie passée, il faut avoir répondu «\u202fJ'y vais\u202f»."

// noTicket answers spare places on a concert not upcoming or not answered « J'y vais ».
const noTicket = "Pour proposer des places sur une sortie à venir, réponds «\u202fJ'y vais\u202f»."

// wentLabel replaces going's labels on a past concert: an interest no longer matters, being there does.
var wentLabel = answer{Value: store.Going, Button: "J'y étais", One: "Y était", Many: "Y étaient"}

// statusLine is one line of names; Icon names its icon (a status, a rating or "spare"). People, on
// the going and interested lines, replace the icon with the members' discs, at most maxDiscs, More
// counting the rest.
type statusLine struct {
	Icon, Label, Names string
	People             []disc
	More               int
}

type statusButton struct {
	Status, Label string // Status is the value posted: a status, a rating or a ticket
	Icon          string // "" for none
	Name          string // the accessible name when Label alone is not enough
	Pressed       bool
}

// buttonForm is one row of buttons posting to Field (route and field: "status", "rating" or "ticket").
type buttonForm struct {
	Field, Class string // Class: "", "rating" or "spare"
	Group        string // the buttons' group label, hidden unless Legend
	Legend       bool   // Group is shown beside the buttons, with « pour <artist> » hidden
	Asks         bool   // Legend is a question, shown as is
	Buttons      []statusButton
}

// statusBlock is the names per status (and rating, once past) and, for an identified member,
// their buttons; the card and the concert page share it, and htmx swaps it alone.
type statusBlock struct {
	Base      string
	ConcertID int64
	Artist    string
	Back      string // where a no-JS answer returns: "list", "mine", "concert", "listings", "search" or "news"
	Query     string // under "search", the searched text, kept by a no-JS answer or rating
	Salle     string // under « À l'affiche », the view's venue filter, kept by a no-JS answer
	Genre     string // in a list, the view's genre filter, kept by a no-JS answer or rating
	Lines     []statusLine
	SameDay   []sameDay    // my other outings that day
	Forms     []buttonForm // the status buttons, then the rating (past, if I went) or ticket buttons
	Note      string       // after a swap that moved the import into or out of the list or took my spare places, or refused a rating or ticket
	Refused   bool         // Note says a rating or ticket was refused: the pressed button may be gone, so it takes the focus
	Said      string       // after an answer's swap, written out of band into the page's status region
	IsAsk     bool         // the rating ask atop the list (askBlock): no lines, only the rating form
	OfferPush string       // after « J'y vais », push.js offers the eve's reminder; once on, this says what comes
}

// sameDay is another outing of mine the same day: « Karaoké », then « , 21 h (Les collègues), ça t'intéresse ».
type sameDay struct{ Token, Artist, Rest string }

// sameDays lists my other outings on upcoming c's day, in any of my groups, those I go to first: all once I
// answered c (mine), else those only.
func sameDays(gr *groupRequest, c store.Concert, mine string) []sameDay {
	var others []store.AccountAnswer
	for _, a := range gr.answers {
		if a.Date == c.Date && a.ConcertID != c.ID && (mine != "" || a.Status == store.Going) &&
			!sameOuting(a, store.AccountAnswer{Group: gr.Group, Artist: c.Artist, Time: c.Time}) {
			others = append(others, a)
		}
	}
	rank := func(a store.AccountAnswer) int {
		n := 0
		if a.Status != store.Going {
			n += 2
		}
		if a.Group.ID != gr.Group.ID {
			n++
		}
		return n
	}
	slices.SortStableFunc(others, func(a, b store.AccountAnswer) int { return cmp.Compare(rank(a), rank(b)) })
	var ds []sameDay
	for i, a := range others {
		if slices.ContainsFunc(others[:i], func(b store.AccountAnswer) bool {
			return sameOuting(a, b)
		}) {
			continue
		}
		d := sameDay{Token: a.Token, Artist: a.Artist}
		if a.Time != "" {
			d.Rest = ", " + validate.FrTime(a.Time)
		}
		if a.Group.ID != gr.Group.ID {
			d.Rest += " (" + a.Group.Name + ")"
		}
		if a.Status == store.Going {
			d.Rest += ", tu y vas"
		} else {
			d.Rest += ", ça t'intéresse"
		}
		ds = append(ds, d)
	}
	return ds
}

// sameOuting reports whether a and b, of one day, are one outing in two groups: the same bill, unless at two
// times (« Karaoké » at 19 h and 21 h). Two sessions in one group are two.
func sameOuting(a, b store.AccountAnswer) bool {
	return a.Group.ID != b.Group.ID && store.SameBill(a.Artist, b.Artist) && (a.Time == b.Time || a.Time == "" || b.Time == "")
}

// sameDayText is the block's « Même jour » line for the status region, "" if none.
func sameDayText(ds []sameDay) string {
	if len(ds) == 0 {
		return ""
	}
	var ts []string
	for _, d := range ds {
		ts = append(ts, d.Artist+d.Rest)
	}
	return "Même jour\u202f: " + strings.Join(ts, "\u202f; ") + "."
}

// IDBase starts the block's element ids: the ask and the past card of the same concert may share a page.
func (b statusBlock) IDBase() string {
	if b.IsAsk {
		return "a" + strconv.FormatInt(b.ConcertID, 10)
	}
	return "c" + strconv.FormatInt(b.ConcertID, 10)
}

// askDays is how many days back the ask looks for an unrated « J'y vais »: one panel after a busy weekend.
const askDays = 3

// askBlock asks me to rate c, a recent concert I went to: « Alors, Pomme hier ? ».
func askBlock(gr *groupRequest, c store.Concert, mine store.Status, back, today string) statusBlock {
	f := ratingForm(c, mine)
	f.Group, f.Legend, f.Asks = "Alors, "+c.Artist+" "+askDay(c.Date, today)+"\u202f?", true, true
	return statusBlock{Base: gr.Base, ConcertID: c.ID, Artist: c.Artist, Back: back, IsAsk: true, Forms: []buttonForm{f}}
}

// ratingForm is the rating buttons of c, mine pressed.
func ratingForm(c store.Concert, mine store.Status) buttonForm {
	rating := buttonForm{Field: "rating", Class: "rating", Group: "Mon avis sur " + c.Artist}
	for _, l := range ratingLabels {
		rating.Buttons = append(rating.Buttons, statusButton{Status: l.Value, Label: l.Button, Icon: l.Value, Pressed: l.Value == mine.Rating})
	}
	return rating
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

// statusLines is the names per status (and rating, once past): upcoming, the status lines then the
// spare places line; past, rated members on their rating's line, before « Y était » and « Intéresse ».
// A rating kept on a concert moved to the future is ignored, as tickets kept on one moved to the past.
// Within a line, me is « toi », last; roster (nil for none) gives the discs, mine kept when « +N » folds
// the rest.
func statusLines(roster map[int64]person, statuses []store.Status, me int64, upcoming bool) []statusLine {
	var lines []statusLine
	members := map[string][]store.Member{}
	for _, st := range meLast(statuses, me) {
		key := st.Status
		if !upcoming && st.Rating != "" {
			key = st.Rating
		}
		members[key] = append(members[key], st.Member)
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
		ms := members[l.Value]
		if len(ms) == 0 {
			continue
		}
		line := statusLine{Icon: l.Value, Label: l.Many}
		if len(ms) == 1 {
			line.Label = l.One
		}
		var names []string
		for _, m := range ms {
			names = append(names, nameFor(m, me))
		}
		line.Names = strings.Join(names, ", ")
		if roster != nil && (l.Value == store.Going || l.Value == store.Interested) {
			shown := ms
			if len(ms) > maxDiscs {
				line.More = len(ms) - maxDiscs
				shown = ms[:maxDiscs]
				if last := ms[len(ms)-1]; last.ID == me { // mine is last: fold another instead
					shown = append(slices.Clone(ms[:maxDiscs-1]), last)
				}
			}
			for _, m := range shown {
				p, ok := roster[m.ID]
				if !ok { // joined since the roster was read
					p = newRoster([]store.Member{m})[m.ID]
					p.Tone = int64(len(roster) % tones) // their rank once the roster is read again
				}
				line.People = append(line.People, disc{person: p, Me: m.ID == me})
			}
		}
		lines = append(lines, line)
	}
	if upcoming {
		lines = append(lines, ticketLines(meLast(statuses, me), me)...)
	}
	return lines
}

// newStatusBlock builds the block: statusLines, and for an identified member, their buttons. Upcoming:
// status buttons. Past: one status button, « J'y étais » (going), then rating buttons for a member who
// went. Upcoming, on the concert page, a member going gets spare places buttons. « Quoi de neuf » (back
// "news") shows the buttons only, asking « Tu y vas ? ». Cancelled: nobody went, so past, it asks nothing. roster is nil on « Quoi de neuf ».
func newStatusBlock(gr *groupRequest, roster map[int64]person, c store.Concert, statuses []store.Status, back string, upcoming bool) statusBlock {
	b := statusBlock{Base: gr.Base, ConcertID: c.ID, Artist: c.Artist, Back: back}
	cancelled := c.VenueNotice == store.Cancelled
	if back != "news" {
		var me int64
		if gr.Me != nil {
			me = gr.Me.ID
		}
		b.Lines = statusLines(roster, statuses, me, upcoming || cancelled)
	}
	if gr.Me == nil || cancelled && !upcoming {
		return b
	}
	mine := answerOf(statuses, gr.Me.ID)
	status := buttonForm{Field: "status", Group: "Ma réponse pour " + c.Artist}
	if back == "news" { // the block's heading names the concert; each button, its artist
		status.Group, status.Legend, status.Asks = "Tu y vas\u202f?", true, true
	}
	if !upcoming {
		status.Buttons = []statusButton{{Status: store.Going, Label: wentLabel.Button, Icon: store.Going, Pressed: mine.Status == store.Going}}
		b.Forms = append(b.Forms, status)
		if mine.Status == store.Going {
			b.Forms = append(b.Forms, ratingForm(c, mine))
		}
		return b
	}
	if !cancelled {
		b.SameDay = sameDays(gr, c, mine.Status)
	}
	for _, l := range statusLabels {
		status.Buttons = append(status.Buttons, statusButton{Status: l.Value, Label: l.Button, Icon: l.Value, Pressed: l.Value == mine.Status})
	}
	b.Forms = append(b.Forms, status)
	if back != "concert" || mine.Status != store.Going {
		return b
	}
	spare := buttonForm{Field: "ticket", Class: "spare", Group: "Places en trop", Legend: true}
	for i, l := range spareLabels {
		name := l.Button + " place en trop"
		if i > 0 {
			name = l.Button + " places en trop"
		}
		spare.Buttons = append(spare.Buttons, statusButton{Status: l.Value, Label: l.Button, Name: name, Pressed: l.Value == mine.Ticket})
	}
	b.Forms = append(b.Forms, spare)
	return b
}

// meLast is statuses with mine, if any, moved last.
func meLast(statuses []store.Status, me int64) []store.Status {
	i := slices.IndexFunc(statuses, func(st store.Status) bool { return st.Member.ID == me })
	if i < 0 {
		return statuses
	}
	out := slices.Concat(statuses[:i], statuses[i+1:])
	return append(out, statuses[i])
}

// nameFor is how a status line names m: « toi » when m is me.
func nameFor(m store.Member, me int64) string {
	if m.ID == me {
		return "toi"
	}
	return m.Name
}

// ticketLines is « Place(s) en trop », with each member's places from 2 and singular only for
// one place in all; me is « toi ».
func ticketLines(statuses []store.Status, me int64) []statusLine {
	var spares []string
	places := 0
	for _, st := range statuses {
		switch n := spareCount(st.Ticket); {
		case n == 1:
			places++
			spares = append(spares, nameFor(st.Member, me))
		case n > 1:
			places += n
			spares = append(spares, fmt.Sprintf("%s (%d)", nameFor(st.Member, me), n))
		}
	}
	switch places {
	case 0:
		return nil
	case 1:
		return []statusLine{{Icon: "spare", Label: "Place en trop", Names: spares[0]}}
	}
	return []statusLine{{Icon: "spare", Label: "Places en trop", Names: strings.Join(spares, ", ")}}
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
	// targets is the block's back and the no-JS redirect for a posted form (back, q).
	targets func(gr *groupRequest, id int64, form url.Values) (string, string)
}

var ratingChoice = choice{field: "rating", unknown: "Avis inconnu.", labels: ratingLabels, set: (*store.Store).SetRating,
	refusal: store.ErrNotRateable, refused: notRateable,
	targets: func(gr *groupRequest, id int64, form url.Values) (string, string) {
		switch form.Get("back") {
		case "concert":
			return "concert", fmt.Sprintf("%s/concerts/%d", gr.Base, id)
		case "mine":
			return "mine", fmt.Sprintf("%s/mine?past=all#c%d", gr.Base, id)
		case "search":
			return "search", searchURL(gr, form.Get("q"), id)
		}
		// Past cards are folded and may be beyond the first ones rendered: past=all opens them all.
		return "list", fmt.Sprintf("%s?past=all#c%d", gr.Base, id)
	}}

// ticketChoice's buttons are on the concert page only: the block it returns stays the page's,
// whatever was posted, so that its ticket buttons survive the swap.
var ticketChoice = choice{field: "ticket", unknown: "Billet inconnu.", labels: spareLabels, set: (*store.Store).SetTicket,
	refusal: store.ErrNoTicket, refused: noTicket,
	targets: func(gr *groupRequest, id int64, _ url.Values) (string, string) {
		return "concert", fmt.Sprintf("%s/concerts/%d", gr.Base, id)
	}}

func (s *server) setRating(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	s.setChoice(w, r, gr, ratingChoice)
}

func (s *server) setTicket(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	s.setChoice(w, r, gr, ticketChoice)
}

// setChoice records my rating or ticket; htmx gets the new status block (with the reason if
// refused: htmx swaps no 4xx), a browser without JS a 303 back or a 422 page.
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
	back, target := ch.targets(gr, c.ID, r.PostForm)
	genre := postedGenre(r, back)
	target = withGenre(target, genre)
	today := s.today() // once, so a refusal at midnight comes with the block of the same day
	err := ch.set(s.store, r.Context(), gr.Group.ID, c.ID, gr.Me.ID, value, today)
	refused := errors.Is(err, ch.refusal)
	switch {
	case refused && !isHTMX(r):
		s.errorPage(w, r, gr, http.StatusUnprocessableEntity, "Réponse refusée", ch.refused)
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
	roster, err := s.roster(r.Context(), gr.Group.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var b statusBlock
	switch {
	case ch.field == "rating" && r.PostForm.Get("ask") == "1":
		// The ask shows no names: the note says who sees the rating.
		b = askBlock(gr, c, answerOf(ss, gr.Me.ID), back, today)
		if !refused {
			b.Note = "Avis retiré."
			if value != "" {
				b.Note = "Noté\u202f: ton avis est visible du groupe."
			}
			b.Said = b.Note
		}
	default:
		b = newStatusBlock(gr, roster, c, ss, back, c.Date >= today)
		b.Genre, b.Query = genre, cleanQuery(r.PostForm.Get("q"))
	}
	if refused {
		b.Note, b.Refused = ch.refused, true
	}
	s.fragment(w, r, "statuses", b)
}

// setStatus records my answer; htmx gets the new status block, with the status region's text out
// of band, a browser without JS a 303 back.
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
		back, target = "mine", fmt.Sprintf("%s/mine#c%d", gr.Base, c.ID)
	case "listings", "affiche": // affiche: the former value, still posted by open tabs (ADR 0016)
		back = "listings"
	case "search":
		back, target = "search", searchURL(gr, r.PostForm.Get("q"), c.ID)
	case "news":
		back, target = "news", gr.Base+"/news#soon-title"
	}
	if back == "listings" && !isHTMX(r) {
		target = afficheURL(gr, postedVenue(r), c.ID)
	}
	genre := postedGenre(r, back) // added to the redirect once it is settled
	// Under htmx, the answers before this one: whether the import was in the list (« À l'affiche », search)
	// and whether this answer drops my spare places.
	var before []store.Status
	if isHTMX(r) && (back == "listings" || back == "search" || status == store.Interested && s.upcoming(c)) {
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
		s.done(w, r, gr, err, withGenre(target, genre))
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
			target = gr.Base + "/mine" // past, it is in no view
		default:
			target = gr.Base
		}
		seeOther(w, r, withGenre(target, genre))
	default:
		roster, err := s.roster(r.Context(), gr.Group.ID)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		b := newStatusBlock(gr, roster, c, ss, back, s.upcoming(c))
		b.Genre, b.Query = genre, cleanQuery(r.PostForm.Get("q"))
		var notes []string
		switch {
		case back == "listings", back == "search":
			b.Salle = postedVenue(r)
			notes = append(notes, listMove(c, ss, status, visible(c, before)))
		case leaving && !visible(c, ss) && s.upcoming(c):
			notes = append(notes, "Retirée de la liste du groupe, toujours à l'affiche.")
		}
		if status == store.Interested && s.upcoming(c) && spareCount(answerOf(before, gr.Me.ID).Ticket) > 0 {
			notes = append(notes, "Places en trop retirées.")
		}
		// The eve's reminder, for an upcoming outing.
		if status == store.Going && c.VenueNotice != store.Cancelled && c.Date > s.today() && slices.Contains(gr.Me.PushKinds, push.KindTodo) {
			b.OfferPush = pushDone(gr.Me.PushKinds)
		}
		b.Note = strings.TrimSpace(strings.Join(notes, " "))
		b.Said = strings.TrimSpace(answerText(c.Artist, status) + " " + b.Note)
		if status != "" {
			b.Said = strings.TrimSpace(b.Said + " " + sameDayText(b.SameDay))
		}
		s.fragment(w, r, "statuses", b)
	}
}

// postedVenue is the venue filter a card's form under « À l'affiche » posted: venue, or salle,
// its former name still posted by open tabs (ADR 0016).
func postedVenue(r *http.Request) string {
	return cmp.Or(r.PostForm.Get("venue"), r.PostForm.Get("salle"))
}

// postedGenre is the genre filter a card's form posted, if a well-formed family key and back is a
// list: the list ignores a key the group has no family for.
func postedGenre(r *http.Request, back string) string {
	if g := r.PostForm.Get("genre"); validKey(g) && back != "concert" {
		return g
	}
	return ""
}

// withGenre adds the genre filter, unless "", to target, a list's URL with an optional fragment.
func withGenre(target, genre string) string {
	if genre == "" {
		return target
	}
	u, frag, hasFrag := strings.Cut(target, "#")
	if strings.Contains(u, "?") {
		u += "&genre=" + genre
	} else {
		u += "?genre=" + genre
	}
	if hasFrag {
		u += "#" + frag
	}
	return u
}

// afficheURL is « À l'affiche », under venue salle unless "", at concert id; the page ignores
// a venue the group does not follow.
func afficheURL(gr *groupRequest, salle string, id int64) string {
	u := gr.Base + "/listings"
	if salle != "" {
		u += "?venue=" + url.QueryEscape(salle)
	}
	return fmt.Sprintf("%s#c%d", u, id)
}

// answerText is how the status region words my answer: « <Artiste> : J'y vais. », or « réponse retirée. ».
func answerText(artist, status string) string {
	for _, l := range statusLabels {
		if l.Value == status {
			return artist + "\u202f: " + l.Button + "."
		}
	}
	return artist + "\u202f: réponse retirée."
}

// listMove is what an answer under « À l'affiche » or in the search's results shows on its card, and adds to the status region:
// whether it moved an import into or out of the list (listed: in it before the answer), "" if neither.
func listMove(c store.Concert, ss []store.Status, status string, listed bool) string {
	switch {
	case status != "" && !listed:
		return "Ajoutée à la liste du groupe."
	case status != "":
		return ""
	case visible(c, ss):
		return "Toujours dans la liste du groupe."
	case listed:
		return "Retirée de la liste du groupe."
	}
	return "" // a clear from a stale tab: nothing left the list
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
