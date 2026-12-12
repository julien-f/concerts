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
	Code  string // the code page's code, its digits grouped by three
	Until string // the code's expiry, Paris time (« 14 h 32 »)
}

// device is « Cet appareil »: « Ajouter un appareil ».
func (s *server) device(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	s.render(w, r, http.StatusOK, "device", &devicePage{groupRequest: gr})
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
	if s.codes.locked(gr.Group.ID, s.now()) {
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
	accountID, err := s.store.UseDeviceCode(r.Context(), code, gr.Group.ID)
	if errors.Is(err, store.ErrNotFound) {
		s.codes.fail(gr.Group.ID, s.now())
		p.CodeError = "Ce code ne marche pas\u202f: il est faux, expiré ou déjà utilisé. Demandes-en un nouveau."
		s.invitation(w, r, http.StatusUnprocessableEntity, p)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if gr.device != nil {
		if err := s.store.DeleteDevice(r.Context(), gr.device.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
			s.fail(w, r, err)
			return
		}
	}
	token, err := s.store.AddDevice(r.Context(), accountID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.setAccountCookie(w, token, cookieMaxAge)
	seeOther(w, r, gr.Base+next)
}
