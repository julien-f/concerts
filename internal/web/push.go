package web

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"concerts/internal/push"
	"concerts/internal/store"
)

// serviceWorkerJS is served at /sw.js, outside /static: a worker's URL must stay the same
// for the browser to update it, and its scope is its directory. @BADGE@ and @ICON@ are images' URLs.
//
//go:embed sw.js
var serviceWorkerJS string

// kindLabels name push.Kinds in the settings; labels say « je », sentences to the member « tu ».
var kindLabels = map[string]string{
	push.KindAdded:    "Sorties ajoutées à notre liste",
	push.KindActivity: "Activités sur mes sorties",
	push.KindAffiche:  "Nouveautés des salles suivies (à 10\xc2\xa0h)",
	push.KindDigest:   "Recevoir ces infos en un seul résumé, à 10\xc2\xa0h",
}

// activityHint says what « Activités sur mes sorties » covers.
const activityHint = "Les réponses des autres et les changements, pour les sorties où je vais ou qui m'intéressent"

// kindNames are the « Pour info » kinds' short names, for « Pour info : sorties ajoutées et activités sur tes sorties. ».
var kindNames = map[string]string{
	push.KindAdded:    "sorties ajoutées",
	push.KindActivity: "activités sur tes sorties",
	push.KindAffiche:  "nouveautés des salles suivies",
}

// pushDone says what a new subscription brings: « À faire », always, then the « Pour info » chosen and their rhythm.
func pushDone(kinds []string) string {
	done := "Notifications activées\xe2\x80\xaf: rappels, places en trop et changements de tes sorties."
	var names []string
	for _, k := range push.Kinds {
		if n, ok := kindNames[k]; ok && slices.Contains(kinds, k) {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		return done
	}
	done += " Pour info\xe2\x80\xaf: " + push.FrList(names)
	if slices.Contains(kinds, push.KindDigest) {
		done += ", en un résumé à 10\xc2\xa0h"
	}
	return done + "."
}

type kindOption struct {
	Value, Label, Hint string
	Checked, Shown     bool
}

// pushKinds lists the « Pour info » checkboxes, checked as in kinds; « Nouveautés des salles suivies »
// shown only where the group follows a venue (affiche), else kept as chosen.
func pushKinds(kinds []string, affiche bool) []kindOption {
	opts := make([]kindOption, len(push.Kinds))
	for i, k := range push.Kinds {
		opts[i] = kindOption{Value: k, Label: kindLabels[k], Checked: slices.Contains(kinds, k), Shown: k != push.KindAffiche || affiche}
		if k == push.KindActivity {
			opts[i].Hint = activityHint
		}
	}
	return opts
}

// pushQuiet reports whether kinds send nothing: « Rien pour ce groupe », without « À faire », whose sentence
// « Quoi de neuf » then hides.
func pushQuiet(kinds []string) bool {
	return !slices.Contains(kinds, push.KindTodo)
}

// pushScope is « Pour <groupe> » on « Réglages », for an account in several groups or whose
// member here has its own kinds: where this group's kinds come from.
type pushScope struct {
	Scope   string   // "account" (« Comme mes autres groupes »), "group" (« Réglages à part ») or "none" (« Rien »)
	Account []string // the account's kinds
	Own     []string // this group's own; the account's while it has none, so « Réglages à part » starts from them
	Others  string   // the account's other groups following its kinds, « A et B »
}

// newPushScope returns gr.Me's pushScope, nil for an account in this group only that follows its kinds.
func (s *server) newPushScope(ctx context.Context, gr *groupRequest) (*pushScope, error) {
	ms, err := s.store.AccountMembers(ctx, gr.Me.AccountID)
	if err != nil || (len(ms) < 2 && !gr.Me.Override) {
		return nil, err
	}
	p := &pushScope{Scope: "account", Account: gr.Me.PushKinds, Own: gr.Me.PushKinds}
	if gr.Me.Override {
		if p.Account, err = s.store.AccountPushKinds(ctx, gr.Me.AccountID); err != nil {
			return nil, err
		}
		p.Scope = "group"
		if len(gr.Me.PushKinds) == 0 {
			p.Scope, p.Own = "none", p.Account
		}
	}
	var others []string
	for _, m := range ms {
		if m.Group.ID != gr.Group.ID && !m.Override {
			others = append(others, m.Group.Name)
		}
	}
	p.Others = push.FrList(others)
	return p, nil
}

type manifestIcon struct {
	Src     string `json:"src"`
	Sizes   string `json:"sizes"`
	Type    string `json:"type"`
	Purpose string `json:"purpose"`
}

// manifest makes the group installable on the home screen (iPhone Web Push needs it). Its id
// holds the group id, not the secret; its scope is the whole site, so a notification opening
// a /c/ page stays in the app.
func (s *server) manifest(w http.ResponseWriter, _ *http.Request, gr *groupRequest) {
	var icons []manifestIcon
	for _, i := range []struct{ name, size, purpose string }{
		{"icon-192.png", "192x192", "any"}, {"icon-512.png", "512x512", "any"}, {"icon-512.png", "512x512", "maskable"},
	} {
		u, _ := s.static.url(i.name) // embedded: loadStatic hashed it
		icons = append(icons, manifestIcon{u, i.size, "image/png", i.purpose})
	}
	const bg = "#f3f3f3" // style.css's --bg
	w.Header().Set("Content-Type", "application/manifest+json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id":               "/g/" + strconv.FormatInt(gr.Group.ID, 10),
		"start_url":        gr.Base,
		"scope":            "/",
		"name":             "Sorties · " + gr.Group.Name,
		"short_name":       gr.Group.Name,
		"lang":             "fr",
		"display":          "standalone",
		"background_color": bg,
		"theme_color":      bg,
		"icons":            icons,
	})
}

func (s *server) serviceWorker(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write([]byte(s.sw))
}

// subscriptionForm reads push.js's POST: the PushSubscription's endpoint and keys, base64url.
func subscriptionForm(r *http.Request) (endpoint string, p256dh, auth []byte, err error) {
	dec := func(name string) []byte {
		b, e := base64.RawURLEncoding.DecodeString(strings.TrimRight(r.PostForm.Get(name), "="))
		err = errors.Join(err, e)
		return b
	}
	endpoint, p256dh, auth = r.PostForm.Get("endpoint"), dec("p256dh"), dec("auth")
	if err == nil {
		err = push.CheckSubscription(endpoint, p256dh, auth)
	}
	return endpoint, p256dh, auth, err
}

// subscribe records this browser's subscription: « Activer » subscribes it in this group and in
// every other group of the account whose group cookie the request carries, all or nothing, and
// answers what push.js then says ({"message": …}, see subscribed). push.js
// posts it again on each load with refresh=1, which adds this group only where this device is
// already subscribed, so a group joined later follows.
func (s *server) subscribe(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	if !parseForm(w, r) {
		return
	}
	endpoint, p256dh, auth, err := subscriptionForm(r)
	if err != nil {
		http.Error(w, "Abonnement invalide.", http.StatusBadRequest)
		return
	}
	names := map[int64]string{gr.Group.ID: gr.Group.Name}
	var ms []store.Membership // set by « Activer », not by a refresh
	if r.PostForm.Get("refresh") == "1" {
		err = s.store.Refresh(r.Context(), gr.Me.AccountID, gr.device.ID, store.PushTarget{GroupID: gr.Group.ID, MemberID: gr.Me.ID},
			endpoint, p256dh, auth)
	} else {
		var targets []store.PushTarget
		if targets, ms, err = s.pushTargets(r, gr, names); err == nil {
			err = s.store.Subscribe(r.Context(), gr.device.ID, targets, endpoint, p256dh, auth)
		}
	}
	var limit *store.LimitError
	switch {
	case errors.Is(err, store.ErrNotFound):
		http.Error(w, "Pas de notifications pour ce groupe sur cet appareil.", http.StatusNotFound)
	case errors.As(err, &limit):
		http.Error(w, "Trop d'appareils abonnés dans « "+names[limit.GroupID]+" » : désactive les notifications sur un autre.",
			http.StatusUnprocessableEntity)
	case err != nil:
		s.fail(w, r, err)
	case ms == nil:
		w.WriteHeader(http.StatusNoContent)
	default:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"message": subscribed(ms, names)})
	}
}

// subscribed is what push.js says after « Activer »: the groups it subscribed (names), and how to add the
// account's others (ms), which this browser has no link of.
func subscribed(ms []store.Membership, names map[int64]string) string {
	var on, missing []string
	for _, m := range ms {
		if _, ok := names[m.Group.ID]; ok {
			on = append(on, m.Group.Name)
		} else {
			missing = append(missing, m.Group.Name+"\u202f: ouvre son lien sur cet appareil.")
		}
	}
	return strings.Join(append([]string{"Activées pour " + push.FrList(on) + "."}, missing...), "\n")
}

// pushTargets lists the account's members to subscribe: in this group, and in each other group of
// the account whose cookie the request carries, checked by cookieGroup (a rotated secret is skipped);
// only the first maxOldCookies group cookies are looked at. It adds their groups' names to names, and
// returns the account's members too.
func (s *server) pushTargets(r *http.Request, gr *groupRequest, names map[int64]string) ([]store.PushTarget, []store.Membership, error) {
	targets := []store.PushTarget{{GroupID: gr.Group.ID, MemberID: gr.Me.ID}}
	ms, err := s.store.AccountMembers(r.Context(), gr.Me.AccountID)
	if err != nil {
		return nil, nil, err
	}
	mine := map[int64]store.Membership{}
	for _, m := range ms {
		mine[m.Group.ID] = m
	}
	seen := map[string]bool{}
	for _, c := range r.Cookies() {
		n := groupCookieName.FindStringSubmatch(c.Name)
		if n == nil || seen[c.Name] {
			continue
		}
		if seen[c.Name] = true; len(seen) > maxOldCookies {
			break
		}
		id, err := strconv.ParseInt(n[1], 10, 64)
		m, ok := mine[id]
		if err != nil || !ok || id == gr.Group.ID {
			continue
		}
		if _, secret, err := s.cookieGroup(r, id); err != nil {
			return nil, nil, err
		} else if secret == "" {
			continue
		}
		targets = append(targets, store.PushTarget{GroupID: id, MemberID: m.ID})
		names[id] = m.Group.Name
	}
	return targets, ms, nil
}

// unsubscribe turns this browser off in every group, and tells push.js what to say, the operator's
// alerts included: the browser then drops its subscription.
func (s *server) unsubscribe(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	if !parseForm(w, r) {
		return
	}
	if err := s.store.Unsubscribe(r.Context(), gr.Me.AccountID, gr.device.ID, r.PostForm.Get("endpoint")); err != nil {
		s.fail(w, r, err)
		return
	}
	message := "Notifications désactivées sur cet appareil pour tous tes groupes."
	op, err := s.store.Operator(r.Context())
	switch {
	case err == nil && op == gr.Me.AccountID:
		message = "Notifications désactivées sur cet appareil pour tous tes groupes et les alertes du service."
	case err != nil && !errors.Is(err, store.ErrNotFound):
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"message": message})
}

// notSubscribed answers a test for a subscription the group no longer has.
const notSubscribed = "Cet appareil n'est plus abonné : touche « Activer les notifications »."

// testPush sends this browser's subscription, as the group stored it, a notification through
// its push service: the path the real ones take, which the one shown on « Activer » skips.
func (s *server) testPush(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	if !parseForm(w, r) {
		return
	}
	sub, err := s.store.GroupSubscription(r.Context(), gr.Group.ID, r.PostForm.Get("endpoint"))
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, notSubscribed, http.StatusGone)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	payload, err := json.Marshal(push.Payload{
		Title: gr.Group.Name,
		Body:  "Essai réussi\u202f: les notifications arrivent sur cet appareil.",
		URL:   "/n/" + strconv.FormatInt(gr.Group.ID, 10),
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	outcome, err := s.pusher.Send(r.Context(), sub.Endpoint, sub.P256dh, sub.Auth, payload)
	if err != nil {
		s.log.Warn("test push", "group", gr.Group.ID, "err", err)
	}
	switch outcome {
	case push.Sent:
		w.WriteHeader(http.StatusNoContent)
	case push.Gone:
		if err := s.store.DeleteSubscription(r.Context(), sub.ID); err != nil {
			s.fail(w, r, err)
			return
		}
		http.Error(w, notSubscribed, http.StatusGone)
	default:
		http.Error(w, "Le service de notifications n'a pas pris l'essai : réessaie plus tard.", http.StatusBadGateway)
	}
}

// oldKinds maps the words of pages from before ADR 0019 to today's, "" for those « À faire » now covers.
var oldKinds = map[string]string{
	"answers": push.KindActivity, "joins": push.KindActivity,
	"reminders": "", "tickets": "", "after": "", "night": "", push.KindTodo: "",
}

// setPushKinds saves the member's kinds at the form's scope: account (« Comme mes autres groupes »:
// the account's setting, which this group then follows), group (this group's own) or none (« Rien
// pour ce groupe »). Without scope, a form from before them: where the member's kinds come from.
// 204 for htmx, else back to « Quoi de neuf », which has the settings.
func (s *server) setPushKinds(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	if !parseForm(w, r) {
		return
	}
	scope := r.PostForm.Get("scope")
	if scope == "" {
		scope = "account"
		if gr.Me.Override {
			scope = "group"
		}
	}
	if scope != "account" && scope != "group" && scope != "none" {
		http.Error(w, "Choix invalide.", http.StatusBadRequest)
		return
	}
	posted := map[string]bool{}
	for _, k := range r.PostForm["kind"] {
		if old, ok := oldKinds[k]; ok { // a page from before ADR 0019 (ADR 0016: still accepted)
			posted[old] = true
			continue
		}
		if !slices.Contains(push.Kinds, k) {
			http.Error(w, "Choix invalide.", http.StatusBadRequest)
			return
		}
		posted[k] = true
	}
	var kinds []string
	if scope != "none" {
		kinds = []string{push.KindTodo} // « À faire » has no checkbox: always, but under « Rien »
		for _, k := range push.Kinds {
			if posted[k] {
				kinds = append(kinds, k)
			}
		}
	}
	if err := s.store.SetPushKinds(r.Context(), gr.Me.ID, kinds, scope != "account"); err != nil {
		s.fail(w, r, err)
		return
	}
	if isHTMX(r) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	seeOther(w, r, gr.Base+"/settings#push")
}

// openGroup is where a notification about the whole group leads, at the group page's view
// (path: "", "/listings" or "/news"): the server keeps only the secret's hash, so the payload
// names the group by id and the browser's group cookie gives the link.
func (s *server) openGroup(path string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("group"), 10, 64)
		if err != nil {
			s.notFound(w, r, nil)
			return
		}
		gr, err := s.fromCookie(w, r, id)
		switch {
		case err != nil:
			s.fail(w, r, err)
		case gr == nil:
			s.notFound(w, r, nil)
		default:
			w.Header().Set("Cache-Control", "no-store")
			to := gr.Base + path
			switch {
			case path == "/listings" && r.URL.Query().Get("new") == "1":
				to = gr.Base + push.NewAtVenues
			// The queries of notifications shown before ADR 0016, straight to the new URLs.
			case path == "" && r.URL.RawQuery == "affiche=1&nouveau=1":
				to += push.NewAtVenues
			case path == "" && r.URL.RawQuery == "news":
				to += push.News
			// A deletion's notification: the group page's banner offers the undo.
			case path == "" && r.URL.Query().Has("deleted"):
				if id, err := strconv.ParseInt(r.URL.Query().Get("deleted"), 10, 64); err == nil {
					to += "?deleted=" + strconv.FormatInt(id, 10)
				}
			}
			if gr.Welcome { // migrated by this request: the banner goes with it
				to = withWelcome(to)
			}
			if path == push.Feedback {
				to += "#messages" // under the form
			}
			seeOther(w, r, to)
		}
	}
}
