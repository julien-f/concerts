package web

import (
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

// kindLabels name push.Kinds in the settings.
var kindLabels = map[string]string{
	push.KindAdded:     "Sorties ajoutées à notre liste",
	push.KindAnswers:   "Toutes les réponses du groupe",
	push.KindJoins:     "Réponses aux sorties où je vais ou que j'ai ajoutées",
	push.KindAffiche:   "Nouvelles sorties à l'affiche des salles suivies",
	push.KindReminders: "Rappels avant mes sorties (la veille, ou 7 jours avant si ça m'intéresse)",
	push.KindAfter:     "Le lendemain de mes sorties, pour donner mon avis",
	push.KindTickets:   "Places en trop pour une sortie qui m'intéresse",
	push.KindNight:     "Aussi la nuit (22\xc2\xa0h – 8\xc2\xa0h)",
}

// kindNames are push.Kinds' short names, for « Notifications activées : rappels et places en trop. ».
var kindNames = map[string]string{
	push.KindAdded:     "sorties ajoutées",
	push.KindAnswers:   "réponses",
	push.KindJoins:     "réponses à mes sorties",
	push.KindAffiche:   "nouveautés à l'affiche",
	push.KindReminders: "rappels",
	push.KindAfter:     "avis après mes sorties",
	push.KindTickets:   "places en trop",
}

// pushDone says which of kinds a new subscription brings: the member's own, not only the eve's reminder.
func pushDone(kinds []string) string {
	var names []string
	for _, k := range push.Kinds {
		if n, ok := kindNames[k]; ok && slices.Contains(kinds, k) {
			names = append(names, n)
		}
	}
	return "Notifications activées\u202f: " + push.FrList(names) + "."
}

type kindOption struct {
	Value, Label   string
	Checked, Shown bool
}

// pushKinds lists the kinds for the settings' checkboxes, checked as m chose; « Nouveautés à
// l'affiche » shown only where the group has imports (affiche), else kept as chosen.
func pushKinds(m *store.Member, affiche bool) []kindOption {
	opts := make([]kindOption, len(push.Kinds))
	for i, k := range push.Kinds {
		opts[i] = kindOption{k, kindLabels[k], slices.Contains(m.PushKinds, k), k != push.KindAffiche || affiche}
	}
	return opts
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

// subscribe records this browser's subscription for the current member. push.js posts it on
// each load with refresh=1, which moves the group's row to this device's member and
// creates none.
func (s *server) subscribe(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	if !parseForm(w, r) {
		return
	}
	endpoint, p256dh, auth, err := subscriptionForm(r)
	if err != nil {
		http.Error(w, "Abonnement invalide.", http.StatusBadRequest)
		return
	}
	t := store.PushTarget{GroupID: gr.Group.ID, MemberID: gr.Me.ID}
	if r.PostForm.Get("refresh") == "1" {
		err = s.store.Refresh(r.Context(), gr.Me.AccountID, gr.device.ID, t, endpoint, p256dh, auth)
	} else {
		err = s.store.Subscribe(r.Context(), gr.device.ID, []store.PushTarget{t}, endpoint, p256dh, auth)
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		http.Error(w, "Pas de notifications pour ce groupe sur cet appareil.", http.StatusNotFound)
	case errors.Is(err, store.ErrLimit):
		http.Error(w, "Trop d'appareils abonnés : désactive les notifications sur un autre.", http.StatusUnprocessableEntity)
	case err != nil:
		s.fail(w, r, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// unsubscribe deletes this group's row for the endpoint and tells push.js whether another group
// still uses it: only if none may the browser drop its subscription.
func (s *server) unsubscribe(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	if !parseForm(w, r) {
		return
	}
	if err := s.store.Unsubscribe(r.Context(), r.PostForm.Get("endpoint")); err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]bool{"elsewhere": false})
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

// setPushKinds saves the member's kinds: 204 for htmx, else back to « Quoi de neuf », which has the settings.
func (s *server) setPushKinds(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	if !parseForm(w, r) {
		return
	}
	var kinds []string
	for _, k := range push.Kinds {
		if slices.Contains(r.PostForm["kind"], k) {
			kinds = append(kinds, k)
		}
	}
	if len(kinds) != len(r.PostForm["kind"]) {
		http.Error(w, "Choix invalide.", http.StatusBadRequest)
		return
	}
	if err := s.store.SetPushKinds(r.Context(), gr.Me.ID, kinds, true); err != nil {
		s.fail(w, r, err)
		return
	}
	if isHTMX(r) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	seeOther(w, r, gr.Base+"/news")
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
			}
			if gr.Welcome { // migrated by this request: the banner goes with it
				to = withWelcome(to)
			}
			seeOther(w, r, to)
		}
	}
}
