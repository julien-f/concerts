package web

import (
	"net/http"
	"slices"

	"concerts/internal/store"
)

// tip tells a member of one feature, atop « Notre liste » and « Mes sorties ».
type tip struct {
	Key    string
	target string // where its button leads, in the group
}

// tips by priority; their keys are stored.
var tips = []tip{
	{Key: "answer", target: "/help#answer"},
	{Key: "listings", target: "/listings"},
	{Key: "agenda", target: "/settings#agenda"},
	{Key: "add", target: "/concerts/new"},
}

// endTip ends a tip: followed, to its target, or closed (close), back to the view (back, genre); htmx, which then
// removes it, gets an empty answer.
func (s *server) endTip(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	i := slices.IndexFunc(tips, func(t tip) bool { return t.Key == r.PathValue("tip") })
	if i < 0 {
		s.notFound(w, r, nil)
		return
	}
	if !parseForm(w, r) {
		return
	}
	outcome, target := store.TipFollowed, gr.Base+tips[i].target
	closed := r.PostForm.Has("close")
	if closed {
		back := r.PostForm.Get("back")
		outcome, target = store.TipClosed, gr.Base
		if back == "mine" {
			target += "/mine"
		}
		target = withGenre(target, postedGenre(r, back))
	}
	if err := s.store.EndTip(r.Context(), gr.device.AccountID, tips[i].Key, outcome, s.today()); err != nil {
		s.fail(w, r, err)
		return
	}
	if closed && isHTMX(r) {
		return
	}
	seeOther(w, r, target)
}
