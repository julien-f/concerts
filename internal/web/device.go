package web

import (
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"

	"concerts/internal/store"
	"concerts/internal/validate"
)

// deviceCodeTTL is how long a code from « Ajouter un appareil » stays valid.
const deviceCodeTTL = 10 * time.Minute

type devicePage struct {
	*groupRequest
	Last  bool   // the sign-out confirmation: this browser is its account's only device
	Code  string // the code page's code, its digits grouped by three
	Until string // the code's expiry, Paris time (« 14 h 32 »)
}

type settingsPage struct {
	*groupRequest
	PushScope *pushScope   // nil: the kinds alone, the account's
	Agenda    *agendaLinks // my calendar feed, nil without one
	AgendaNew bool         // the banner after « Nouvelle adresse »
	Members   []pickName   // the group's, alphabetical
	// Operator: this account gets the source alerts, so « État du service » links to their page.
	Operator bool
}

// settings is « Réglages », reached from the header's gear: notifications, « Mon agenda », devices, the group's
// members and sign-out.
func (s *server) settings(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	ctx := r.Context()
	p := &settingsPage{groupRequest: gr}
	var err error
	if p.PushScope, err = s.newPushScope(ctx, gr); err != nil {
		s.fail(w, r, err)
		return
	}
	if gr.Me.FeedToken != "" {
		p.Agenda = s.agendaLinks(gr.Me.FeedToken)
		if r.URL.Query().Has("agenda") {
			p.AgendaNew, p.Notice = true, "Nouvelle adresse créée"
		}
	}
	ms, err := s.store.Members(ctx, gr.Group.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	discs := newRoster(ms)
	for _, m := range ms {
		p.Members = append(p.Members, pickName{m, discs[m.ID]})
	}
	op, err := s.store.Operator(ctx)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		s.fail(w, r, err)
		return
	}
	p.Operator = err == nil && op == gr.device.AccountID
	s.render(w, r, http.StatusOK, "settings", p)
}

// toSettings answers the former « Cet appareil » (GET …/device, 301, query kept) and « Ce n'est pas moi » (POST
// …/logout, from stale tabs: 303, deleting nothing) with « Réglages »; a visitor goes on to the invitation from there.
func toSettings(code int) groupHandler {
	return func(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
		target := gr.Base + "/settings"
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, code) //nolint:gosec // G710: the group's own path
	}
}

// signOutPage confirms the sign-out, warning when this browser is the account's last device.
func (s *server) signOutPage(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	n, err := s.store.AccountDevices(r.Context(), gr.device.AccountID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, "sign-out", &devicePage{groupRequest: gr, Last: n <= 1})
}

// signOut deletes this browser's device (its push subscriptions, of every group, go with it) and expires its
// cookies' identity: the account cookie, and the member ids old group cookies may still carry, so no migration
// signs it back in (D1).
func (s *server) signOut(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	if err := s.store.DeleteDevice(r.Context(), gr.device.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
		s.fail(w, r, err)
		return
	}
	s.setAccountCookie(w, "", -1)
	seen := 0
	for _, c := range r.Cookies() {
		n := groupCookieName.FindStringSubmatch(c.Name)
		v := groupCookieValue.FindStringSubmatch(c.Value)
		if n == nil || v == nil || v[2] == "" {
			continue
		}
		if seen++; seen > maxOldCookies {
			break
		}
		http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: as setGroupCookie
			Name: c.Name, Value: v[1] + ".", Path: "/",
			MaxAge: cookieMaxAge, HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode,
		})
	}
	seeOther(w, r, gr.Base)
}

// deviceCode shows a new code for adding a device to this account, replacing any live one: reloading the page
// (a POST again) makes another. Never cached: the code opens the account.
func (s *server) deviceCode(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	code, expires, err := s.store.NewDeviceCode(r.Context(), gr.device.AccountID, deviceCodeTTL)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	s.render(w, r, http.StatusOK, "code", &devicePage{
		groupRequest: gr,
		Code:         code[:3] + "\u202f" + code[3:],
		Until:        validate.FrTime(expires.In(validate.Paris).Format("15:04")),
	})
}

// joinCode signs this browser in with a code from another device of an account in the group, typed on the
// invitation. A browser signed in to another account leaves it: its device is deleted first.
func (s *server) joinCode(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	if !parseForm(w, r) {
		return
	}
	next := validNext(r.PostForm.Get("next"))
	if gr.Me != nil { // a replayed code: this browser is already in
		seeOther(w, r, gr.Base+next)
		return
	}
	p := &joinPage{groupRequest: gr, Next: next}
	at := s.now()
	if !s.codes.reserve(gr.Group.ID, at) {
		p.CodeError = "Trop d'essais, réessaie dans 10\u00a0minutes."
		s.invitation(w, r, http.StatusTooManyRequests, p)
		return
	}
	// Spaces typed or pasted (« 482 913 ») are dropped; the code only ever comes from the body.
	code := strings.Map(func(c rune) rune {
		if unicode.IsSpace(c) {
			return -1
		}
		return c
	}, r.PostForm.Get("code"))
	var oldDevice int64
	if gr.device != nil {
		oldDevice = gr.device.ID
	}
	_, token, err := s.store.UseDeviceCode(r.Context(), code, gr.Group.ID, oldDevice)
	if errors.Is(err, store.ErrNotFound) {
		s.codes.fail(gr.Group.ID, s.now())
		p.CodeError = "Ce code ne marche pas\u202f: il est faux, expiré ou déjà utilisé. Demandes-en un nouveau."
		s.invitation(w, r, http.StatusUnprocessableEntity, p)
		return
	}
	if err != nil { // the attempt stays counted: the store may have looked the code up
		s.fail(w, r, err)
		return
	}
	s.codes.release(gr.Group.ID, at)
	s.setAccountCookie(w, token, cookieMaxAge)
	seeOther(w, r, gr.Base+next)
}
