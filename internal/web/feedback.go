package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"concerts/internal/prefill"
	"concerts/internal/store"
	"concerts/internal/validate"
)

// maxFeedbackRunes caps a message to the operator.
const maxFeedbackRunes = 2000

type feedbackPage struct {
	*groupRequest
	Feedback      store.Feedback // the form's message, refilled after a refusal
	Max           int
	Sent, Deleted bool // the banners after each
	Error         string
	Full          bool // refused: too many unanswered messages
	Messages      []store.Feedback
}

// feedback is « Une idée, un bug ? »: a form for the operator, then my messages sent from this group.
func (s *server) feedback(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	q := r.URL.Query()
	p := &feedbackPage{groupRequest: gr, Feedback: store.Feedback{Kind: store.FeedbackBug}, Sent: q.Has("sent"), Deleted: q.Has("deleted")}
	switch {
	case p.Sent:
		p.Notice = "Message envoyé"
	case p.Deleted:
		p.Notice = "Message supprimé"
	}
	s.renderFeedback(w, r, http.StatusOK, p)
}

func (s *server) renderFeedback(w http.ResponseWriter, r *http.Request, status int, p *feedbackPage) {
	var err error
	if p.Messages, err = s.store.AccountFeedback(r.Context(), p.Group.ID, p.device.AccountID); err != nil {
		s.fail(w, r, err)
		return
	}
	p.Max = maxFeedbackRunes
	if p.Error != "" || p.Full {
		p.Notice = "Erreur"
	}
	s.render(w, r, status, "feedback", p)
}

// sendFeedback stores the message; at a cap, the form comes back as it was sent.
func (s *server) sendFeedback(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	if !parseForm(w, r) {
		return
	}
	f := store.Feedback{AccountID: gr.device.AccountID, GroupID: gr.Group.ID, Kind: store.FeedbackBug}
	if r.PostForm.Get("kind") == store.FeedbackIdea {
		f.Kind = store.FeedbackIdea
	}
	var ok bool
	f.Body, ok = cleanMessage(r.PostForm.Get("body"))
	p := &feedbackPage{groupRequest: gr, Feedback: f}
	if !ok {
		p.Error = fmt.Sprintf("Écris ton message, %d caractères au plus.", maxFeedbackRunes)
		s.renderFeedback(w, r, http.StatusUnprocessableEntity, p)
		return
	}
	err := s.store.AddFeedback(r.Context(), f)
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
func cleanMessage(v string) (string, bool) {
	return validate.Paragraphs(strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && prefill.Invisible(r) {
			return -1
		}
		return r
	}, v), maxFeedbackRunes)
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

// feedbackState is a message's state as its author reads it.
func feedbackState(state string) string {
	switch state {
	case store.FeedbackDone:
		return "Fait"
	case store.FeedbackDeclined:
		return "Pas retenu"
	}
	return "Reçu"
}

// storedTime is a stored *_at time as « 16/12 à 14 h 15 », "" if unreadable.
func storedTime(at string) string {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return ""
	}
	return dayTimeBare(t)
}
