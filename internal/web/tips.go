package web

import (
	"context"
	"net/http"
	"slices"

	"concerts/internal/store"
	"concerts/internal/validate"
)

// tip tells a member of one feature, atop « Notre liste » and « Mes sorties ».
type tip struct {
	Key          string
	Text, Action string // its button's label
	target       string // where the button leads, in the group
}

// tips by priority; their keys are stored.
var tips = []tip{
	{"answer", "Touche «\u202fJ'y vais\u202f» ou «\u202fÇa m'intéresse\u202f» sur une sortie\u202f: tout le groupe voit ta réponse.", "Comment répondre", "/help#answer"},
	{"listings", "«\u202fÀ l'affiche\u202f» montre ce qu'annoncent les salles\u202f: réponds à une sortie pour l'ajouter à notre liste.", "Voir l'affiche", "/listings"},
	{"agenda", "Mets tes sorties dans ton agenda\u202f: il se met à jour tout seul.", "Mon agenda", "/settings#agenda"},
	{"add", "Tu as repéré une sortie\u202f? Colle le lien de la billetterie pour l'ajouter.", "Ajouter une sortie", "/concerts/new"},
}

// tipStates is which tips suit a member with these facts today: listed, whether « Notre liste » has an outing to come.
func tipStates(f store.TipFacts, today string, mine, affiche, listed bool) []store.Tip {
	// As tips; « Mes sorties », empty before the first answer, already says how to answer.
	return []store.Tip{
		{Key: "answer", Due: validate.Today(f.Since) < today && listed && !mine, Used: f.Answers > 0},
		{Key: "listings", Due: affiche && f.AnswersHere > 0, Used: f.ImportsHere > 0, Here: true},
		{Key: "agenda", Due: f.GoingHere >= 2, Used: f.FeedHere, Here: true},
		{Key: "add", Due: f.Answers >= 3, Used: f.Added},
	}
}

// showTip sets p's tip, if one is due and nothing else is atop the list.
func (s *server) showTip(ctx context.Context, p *homePage, today string, listed bool) error {
	if p.Welcome || p.Replies != nil || p.Added != nil || p.Restored != nil || p.Deleted != nil || p.Ask != nil {
		return nil
	}
	f, err := s.store.TipFacts(ctx, p.device.AccountID, p.Group.ID, today)
	if err != nil {
		return err
	}
	key, err := s.store.NextTip(ctx, p.device.AccountID, p.Group.ID, today, tipStates(f, today, p.Mine, p.AfficheLink, listed))
	if i := slices.IndexFunc(tips, func(t tip) bool { return t.Key == key }); i >= 0 {
		p.Tip = &tips[i]
	}
	return err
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
