package web

import "net/http"

// startPage is the site's root: the groups this browser opened.
type startPage struct {
	*groupRequest
	Groups []knownGroup
}

// start lists the groups whose cookie the browser sends; with exactly one, it opens that group; with none,
// it answers like any unknown path, so the root reveals nothing more to a stranger.
func (s *server) start(w http.ResponseWriter, r *http.Request) {
	gs, err := s.knownGroups(r, 0)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("Vary", "Cookie")
	switch len(gs) {
	case 0:
		s.notFound(w, r, nil)
		return
	case 1:
		seeOther(w, r, gs[0].Base)
		return
	}
	s.render(w, r, http.StatusOK, "start", &startPage{groupRequest: &groupRequest{}, Groups: gs})
}
