package web

import (
	"net/http"

	"concerts/internal/store"
)

type helpPage struct {
	*groupRequest
	store.Progress
	Agenda bool // I have a calendar feed
}

// help is « Comment ça marche »: one section per feature, each with my own state and a link to where it is done.
func (s *server) help(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	p, err := s.store.MemberProgress(r.Context(), gr.Me.ID, s.today())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, "help", &helpPage{groupRequest: gr, Progress: p, Agenda: gr.Me.FeedToken != ""})
}
