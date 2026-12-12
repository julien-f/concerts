package web

import "net/http"

// startPage is the site's root: the groups of this browser's account.
type startPage struct {
	*groupRequest
	Groups []knownGroup
}

// start lists the groups of the browser's account; with exactly one it can link to, it opens that group;
// with none, it answers like any unknown path, so the root reveals nothing more to a stranger.
func (s *server) start(w http.ResponseWriter, r *http.Request) {
	id, err := s.identify(w, r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	gs, err := s.knownGroups(r, id.device, 0)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("Vary", "Cookie")
	switch {
	case len(gs) == 0:
		s.notFound(w, r, nil)
		return
	case len(gs) == 1 && gs[0].Base != "" && id.migrated:
		seeOther(w, r, withWelcome(gs[0].Base))
		return
	case len(gs) == 1 && gs[0].Base != "":
		seeOther(w, r, gs[0].Base)
		return
	}
	s.render(w, r, http.StatusOK, "start", &startPage{groupRequest: &groupRequest{}, Groups: gs})
}
