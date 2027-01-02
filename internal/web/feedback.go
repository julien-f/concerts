package web

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"concerts/internal/prefill"
	"concerts/internal/store"
	"concerts/internal/validate"
)

const (
	maxFeedbackRunes  = 2000 // a message to the operator
	maxAnswerRunes    = 500  // the operator's
	maxUserAgentRunes = 300
)

// feedbackPages names the pages a message can come from (?from=), as the operator and its author read them.
var feedbackPages = map[string]string{
	"list":     "Notre liste",
	"listings": "À l'affiche",
	"mine":     "Mes sorties",
	"news":     "Quoi de neuf",
	"search":   "Chercher une sortie",
	"concert":  "Page d'une sortie",
	"history":  "Historique d'une sortie",
	"add":      "Ajouter une sortie",
	"edit":     "Modifier une sortie",
	"settings": "Réglages",
	"help":     "Comment ça marche",
}

// feedbackFrom names the page each route renders in feedbackPages' names, but the concert page (showConcertPage).
var feedbackFrom = map[string]string{
	"GET /g/{secret}":                       "list",
	"GET /g/{secret}/listings":              "listings",
	"GET /g/{secret}/mine":                  "mine",
	"GET /g/{secret}/news":                  "news",
	"GET /g/{secret}/search":                "search",
	"GET /g/{secret}/concerts/{id}/history": "history",
	"GET /g/{secret}/concerts/new":          "add",
	"POST /g/{secret}/concerts":             "add",
	"GET /g/{secret}/concerts/{id}/edit":    "edit",
	"POST /g/{secret}/concerts/{id}":        "edit",
	"GET /g/{secret}/settings":              "settings",
	"GET /g/{secret}/help":                  "help",
}

// cameFrom notes r's page and outing, for FeedbackURL.
func (gr *groupRequest) cameFrom(r *http.Request) {
	gr.from = feedbackFrom[r.Pattern]
	gr.concert = r.PathValue("id")
}

// FeedbackURL is the link to « Une idée, un bug ? », with the page it is on and its outing.
func (gr *groupRequest) FeedbackURL() string {
	u := gr.Base + "/feedback"
	if gr.from == "" {
		return u
	}
	u += "?from=" + gr.from
	if gr.concert != "" {
		u += "&concert=" + url.QueryEscape(gr.concert)
	}
	return u
}

// reportURL is the form's for a 500 on r, "" outside a group or for a browser without an account; formFailed when
// the form itself failed: it would not open. From r alone, as the database may be what failed.
func reportURL(r *http.Request) (link string, formFailed bool) {
	secret := r.PathValue("secret")
	if _, err := r.Cookie(accountCookie); err != nil || secret == "" {
		return "", false
	}
	if strings.Contains(r.Pattern, "/feedback") {
		return "", true
	}
	gr := &groupRequest{Base: "/g/" + url.PathEscape(secret)}
	gr.cameFrom(r)
	return gr.FeedbackURL(), false
}

// feedbackDisplay is what feedback.js says of the display.
var feedbackDisplay = regexp.MustCompile(`^(appli installée|navigateur), [0-9]{1,5} × [0-9]{1,5}$`)

type feedbackPage struct {
	*groupRequest
	Feedback      store.Feedback // the form's message and context, refilled after a refusal
	Concert       *store.Concert // Feedback.ConcertID's, nil if none
	Attached      []attached
	Max           int
	Sent, Deleted bool // the banners after each
	Error         string
	Full          bool // refused: too many unanswered messages
	Messages      []store.Feedback
}

// feedback is « Une idée, un bug ? »: a form for the operator, then my messages sent from this group.
func (s *server) feedback(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	q := r.URL.Query()
	p, err := s.newFeedbackPage(r, gr, q)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p.Sent, p.Deleted = q.Has("sent"), q.Has("deleted")
	if c, err := r.Cookie(accountCookie); err == nil {
		if x, ok := s.lastErrs.get(c.Value, s.now()); ok {
			p.Feedback.Error = x.String()
		}
	}
	switch {
	case p.Sent:
		p.Notice = "Message envoyé"
	case p.Deleted:
		p.Notice = "Message supprimé"
	}
	s.renderFeedback(w, r, http.StatusOK, p)
}

// newReplies finds the operator's answers I have not seen, for the banner; false once it answered the error.
func (s *server) newReplies(w http.ResponseWriter, r *http.Request, gr *groupRequest) bool {
	var err error
	if gr.Replies, err = s.store.UnseenAnswers(r.Context(), gr.Group.ID, gr.Me.ID, time.Time{}, s.now()); err != nil {
		s.fail(w, r, err)
		return false
	}
	return true
}

// newFeedbackPage is the page for a problem, with its context: v's page and outing (the link's query, or the form
// posting them back), each dropped unless known, then the browser and the version, never read from v.
func (s *server) newFeedbackPage(r *http.Request, gr *groupRequest, v url.Values) (*feedbackPage, error) {
	p := &feedbackPage{groupRequest: gr, Feedback: store.Feedback{AccountID: gr.device.AccountID, GroupID: gr.Group.ID,
		Kind: store.FeedbackBug, Version: s.version}}
	ua := []rune(strings.ToValidUTF8(r.UserAgent(), ""))
	p.Feedback.UserAgent = string(ua[:min(len(ua), maxUserAgentRunes)])
	if from := v.Get("from"); feedbackPages[from] != "" {
		p.Feedback.Route = from
	}
	if id, err := strconv.ParseInt(v.Get("concert"), 10, 64); err == nil {
		c, err := s.store.Concert(r.Context(), gr.Group.ID, id)
		if err == nil {
			p.Concert, p.Feedback.ConcertID = &c, id
		} else if !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
	}
	return p, nil
}

// String is the error as a message stores it: « 2026-06-01T20:00:00Z GET /g/{secret}/news ».
func (x routeError) String() string { return x.at.UTC().Format(time.RFC3339) + " " + x.route }

// parseError reads routeError.String back, false unless it holds a time and one of the app's patterns.
func (s *server) parseError(v string) (routeError, bool) {
	at, route, _ := strings.Cut(v, " ")
	t, err := time.Parse(time.RFC3339, at)
	return routeError{t, route}, err == nil && s.routes[route]
}

// attached is a context value as « Ce qui est joint » shows it.
type attached struct{ Label, Value string }

// attachedTo lists a message's context but its display, which feedback.js fills; c is its outing, if any.
func (s *server) attachedTo(f store.Feedback, c *store.Concert) []attached {
	var out []attached
	add := func(label, value string) {
		if value != "" {
			out = append(out, attached{label, value})
		}
	}
	add("Page", cmp.Or(feedbackPages[f.Route], f.Route))
	if c != nil {
		add("Sortie", c.Artist+", "+s.when(*c))
	}
	if x, ok := s.parseError(f.Error); ok {
		add("Erreur récente", dayTime(x.at)+", "+x.route)
	} else {
		add("Erreur récente", f.Error) // a route gone since
	}
	add("Navigateur", f.UserAgent)
	add("Version de l'appli", f.Version)
	return out
}

func (s *server) renderFeedback(w http.ResponseWriter, r *http.Request, status int, p *feedbackPage) {
	var err error
	if p.Messages, err = s.store.AccountFeedback(r.Context(), p.Group.ID, p.device.AccountID); err != nil {
		s.fail(w, r, err)
		return
	}
	p.Max, p.Attached = maxFeedbackRunes, s.attachedTo(p.Feedback, p.Concert)
	if p.Error != "" || p.Full {
		p.Notice = "Erreur"
	}
	if r.Method == http.MethodGet { // not on HEAD, which shows nothing; a failure only leaves a stale banner
		if err := s.store.MarkAnswersSeen(r.Context(), p.Messages); err != nil {
			s.log.WarnContext(r.Context(), "answers seen", "err", err)
		}
	}
	s.render(w, r, status, "feedback", p)
}

// sendFeedback stores the message; at a cap, the form comes back as it was sent.
func (s *server) sendFeedback(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	if !parseForm(w, r) {
		return
	}
	p, err := s.newFeedbackPage(r, gr, r.PostForm)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	f := &p.Feedback
	if r.PostForm.Get("kind") == store.FeedbackIdea {
		f.Kind = store.FeedbackIdea
	}
	if x, ok := s.parseError(r.PostForm.Get("error")); ok {
		f.Error = x.String()
	}
	if d := r.PostForm.Get("display"); feedbackDisplay.MatchString(d) {
		f.Display = d
	}
	var ok bool
	f.Body, ok = cleanMessage(r.PostForm.Get("body"), maxFeedbackRunes)
	if !ok {
		p.Error = fmt.Sprintf("Écris ton message, %d caractères au plus.", maxFeedbackRunes)
		s.renderFeedback(w, r, http.StatusUnprocessableEntity, p)
		return
	}
	err = s.store.AddFeedback(r.Context(), *f)
	switch {
	case errors.Is(err, store.ErrLimit):
		p.Full = true
		s.renderFeedback(w, r, http.StatusUnprocessableEntity, p)
	case err != nil:
		s.fail(w, r, err)
	default:
		seeOther(w, r, gr.Base+"/feedback?sent=1")
	}
}

// cleanMessage is validate.Paragraphs without the characters it refuses: an emoji may hold some.
func cleanMessage(v string, maxRunes int) (string, bool) {
	return validate.Paragraphs(strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && prefill.Invisible(r) {
			return -1
		}
		return r
	}, v), maxRunes)
}

// deleteFeedback deletes one of my unanswered messages; one answered or deleted meanwhile, or not mine, only
// leads back to the page, which shows what is left.
func (s *server) deleteFeedback(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err == nil {
		err = s.store.DeleteFeedback(r.Context(), gr.Group.ID, gr.device.AccountID, id)
	} else {
		err = store.ErrNotFound
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		seeOther(w, r, gr.Base+"/feedback")
	case err != nil:
		s.fail(w, r, err)
	default:
		seeOther(w, r, gr.Base+"/feedback?deleted=1")
	}
}

// storedTime is a stored *_at time as « 16/12 à 14 h 15 », "" if unreadable.
func storedTime(at string) string {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return ""
	}
	return dayTimeBare(t)
}
