package web

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"concerts/internal/store"
)

func TestManifest(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	resp, body := b.get(t, "/g/"+secret+"/manifest.webmanifest")
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/manifest+json" ||
		resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("status %d, headers %v", resp.StatusCode, resp.Header)
	}
	var m struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Lang      string `json:"lang"`
		Display   string `json:"display"`
		StartURL  string `json:"start_url"`
		Scope     string `json:"scope"`
		ShortName string `json:"short_name"`
		Theme     string `json:"theme_color"`
		Icons     []struct{ Src, Purpose string }
	}
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		t.Fatal(err)
	}
	if m.ID != "/g/1" || m.StartURL != "/g/"+secret || m.Scope != "/" || m.ShortName != "g" || m.Name != "Sorties · g" ||
		m.Lang != "fr" || m.Display != "standalone" || len(m.Icons) != 3 || m.Icons[2].Purpose != "maskable" {
		t.Fatalf("manifest %+v", m)
	}
	// The installed app's splash and bar follow the page's light background.
	css, err := os.ReadFile("static/style.css")
	if err != nil {
		t.Fatal(err)
	}
	if want := regexp.MustCompile(`--bg: (#[0-9a-f]{6})`).FindSubmatch(css); want == nil || m.Theme != string(want[1]) {
		t.Errorf("theme_color %q, style.css's first --bg %q", m.Theme, want)
	}
	for _, i := range m.Icons {
		if r, _ := b.get(t, i.Src); r.StatusCode != http.StatusOK {
			t.Errorf("icon %s: %d", i.Src, r.StatusCode)
		}
	}

	// Group pages link it; the concert pages, whose URL lacks the secret, do not.
	_, body = b.get(t, "/g/"+secret)
	assertContains(t, body, `<link rel="manifest" href="/g/`+secret+`/manifest.webmanifest">`)
	_, body = ts.browser(t).get(t, "/g/"+secret)
	assertContains(t, body, `rel="manifest"`) // the picker: iPhone users add the app from it too
	b.postRedirect(t, "/g/"+secret+"/concerts", validConcert())
	c := ts.concertURL(t, secret, 1)
	_, body = b.get(t, c)
	assertLacks(t, body, `rel="manifest"`)
	_, body = ts.get(t, c)
	assertLacks(t, body, `rel="manifest"`)

	// A home-screen app whose link was rotated is told to add it again.
	if err := ts.store.RotateSecret(t.Context(), 1, NewSecret()); err != nil {
		t.Fatal(err)
	}
	resp, body = b.get(t, "/g/"+secret+"/manifest.webmanifest")
	if resp.StatusCode != http.StatusNotFound || !strings.Contains(body, "supprime l&#39;appli et rajoute-la depuis le nouveau lien") {
		t.Fatalf("rotated: %d %q", resp.StatusCode, body)
	}
}

func TestServiceWorker(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	resp, body := ts.get(t, "/sw.js")
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Cache-Control") != "no-cache" ||
		!strings.HasPrefix(resp.Header.Get("Content-Type"), "text/javascript") {
		t.Fatalf("status %d, headers %v", resp.StatusCode, resp.Header)
	}
	assertContains(t, body, `badge: "/static/badge.`, `icon: "/static/icon-192.`)
	assertLacks(t, body, "@BADGE@", "@ICON@")
}

// subscription returns a valid PushSubscription form for endpoint.
func subscription(t *testing.T, endpoint string) url.Values {
	t.Helper()
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	enc := base64.RawURLEncoding.EncodeToString
	return url.Values{"endpoint": {endpoint}, "p256dh": {enc(k.PublicKey().Bytes())}, "auth": {enc(make([]byte, 16))}}
}

func TestSubscribe(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	const ep = "https://fcm.googleapis.com/fcm/send/"
	with := func(field, value string) url.Values {
		v := subscription(t, ep+"x")
		v.Set(field, value)
		return v
	}
	for _, tc := range []struct {
		name string
		form url.Values
		want int
	}{
		{"valid", subscription(t, ep+"a"), http.StatusNoContent},
		{"padded keys", with("auth", "AAAAAAAAAAAAAAAAAAAAAA=="), http.StatusNoContent},
		{"http endpoint", with("endpoint", "http://fcm.googleapis.com/x"), http.StatusBadRequest},
		{"unknown host", with("endpoint", "https://example.com/x"), http.StatusBadRequest},
		{"port", with("endpoint", "https://fcm.googleapis.com:444/x"), http.StatusBadRequest},
		{"credentials", with("endpoint", "https://u:p@fcm.googleapis.com/x"), http.StatusBadRequest},
		{"1 KiB + 1", with("endpoint", ep+strings.Repeat("a", 1025-len(ep))), http.StatusBadRequest},
		{"bad key", with("p256dh", "AAAA"), http.StatusBadRequest},
		{"short auth", with("auth", "AAAA"), http.StatusBadRequest},
	} {
		if resp, body := b.post(t, g+"/push", tc.form); resp.StatusCode != tc.want {
			t.Errorf("%s: status %d, want %d: %s", tc.name, resp.StatusCode, tc.want, body)
		}
	}
	for i := range 8 { // 2 so far
		if resp, _ := b.post(t, g+"/push", subscription(t, fmt.Sprint(ep, i))); resp.StatusCode != http.StatusNoContent {
			t.Fatalf("subscription %d: %d", i+3, resp.StatusCode)
		}
	}
	if resp, _ := b.post(t, g+"/push", subscription(t, ep+"11th")); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("11th subscription: %d, want 422", resp.StatusCode)
	}
	resp, _ := ts.browser(t).post(t, g+"/push", subscription(t, ep+"b"))
	if location(t, resp) != g {
		t.Errorf("no identity: to %s, want the invitation", resp.Header.Get("Location"))
	}

	// Deleting turns the browser off in every group.
	other := ts.newGroup(t, "Collègues")
	b.join(t, other, "Léa")
	if resp, _ := b.post(t, "/g/"+other+"/push", subscription(t, ep+"a")); resp.StatusCode != http.StatusNoContent {
		t.Fatal(resp.StatusCode)
	}
	// Each load refreshes: only a group that has the row, so one turned off stays off.
	refresh := subscription(t, ep+"a")
	refresh.Set("refresh", "1")
	if resp, _ := b.post(t, "/g/"+other+"/push", refresh); resp.StatusCode != http.StatusNoContent {
		t.Errorf("refresh with a row: %d, want 204", resp.StatusCode)
	}
	refresh.Set("endpoint", ep+"never")
	if resp, _ := b.post(t, "/g/"+other+"/push", refresh); resp.StatusCode != http.StatusNotFound {
		t.Errorf("refresh without a row: %d, want 404", resp.StatusCode)
	}
	for i, want := range []string{`{"elsewhere":false}`, `{"elsewhere":false}`, `{"elsewhere":false}`} {
		if i > 0 {
			g = "/g/" + other
		}
		_, body := b.post(t, g+"/push/delete", url.Values{"endpoint": {ep + "a"}})
		if strings.TrimSpace(body) != want {
			t.Errorf("delete: %s, want %s", body, want)
		}
	}

	// A subscription belongs to the browser's device: signing the device out deletes it.
	ctx := context.Background()
	d, err := ts.store.DeviceAccount(ctx, b.token(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := ts.store.DeleteDevice(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := ts.store.GroupSubscription(ctx, 1, ep+"0"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("subscription after its device was deleted: err = %v, want ErrNotFound", err)
	}
}

// « M'envoyer un essai » pushes through the stored subscription's push service and tells the outcome.
func TestTestPush(t *testing.T) {
	t.Parallel()
	var status atomic.Int64
	var got atomic.Pointer[http.Request]
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.Store(r)
		w.WriteHeader(int(status.Load()))
	}))
	t.Cleanup(service.Close)
	ts := newTestServerWith(t, Config{BaseURL: "http://example.test", Push: service.Client()})
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	form := subscription(t, service.URL+"/sub")
	p256dh, _ := base64.RawURLEncoding.DecodeString(form.Get("p256dh"))
	// Stored directly: the form's check accepts only the real push services' hosts.
	if err := ts.store.Subscribe(t.Context(), 0, []store.PushTarget{{GroupID: 1, MemberID: 1}}, form.Get("endpoint"), p256dh, make([]byte, 16)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		service, want int
		body          string
	}{
		{http.StatusCreated, http.StatusNoContent, ""},
		{http.StatusTooManyRequests, http.StatusBadGateway, "réessaie plus tard"},
		{http.StatusBadRequest, http.StatusBadGateway, "réessaie plus tard"},
		{http.StatusGone, http.StatusGone, "touche « Activer les notifications »"},
		{http.StatusCreated, http.StatusGone, "touche « Activer les notifications »"}, // the row went with the 410
	} {
		status.Store(int64(tc.service))
		got.Store(nil)
		resp, body := b.post(t, g+"/push/test", url.Values{"endpoint": {form.Get("endpoint")}})
		if resp.StatusCode != tc.want || !strings.Contains(body, tc.body) {
			t.Errorf("service %d: %d %q, want %d %q", tc.service, resp.StatusCode, body, tc.want, tc.body)
		}
		if r := got.Load(); tc.want != http.StatusGone || tc.service == http.StatusGone {
			if r == nil || r.Header.Get("Content-Encoding") != "aes128gcm" || !strings.HasPrefix(r.Header.Get("Authorization"), "vapid ") {
				t.Errorf("service %d: push request %v", tc.service, r)
			}
		} else if r != nil {
			t.Errorf("service %d: pushed without a subscription", tc.service)
		}
	}
	if resp, _ := ts.browser(t).post(t, g+"/push/test", url.Values{"endpoint": {form.Get("endpoint")}}); location(t, resp) != g {
		t.Errorf("no identity: to %s, want the invitation", resp.Header.Get("Location"))
	}
}

func TestPushKinds(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	_, body := b.get(t, g+"/news")
	assertContains(t, body, `<section id="push" class="push panel" hidden`,
		`value="added" checked> Sorties ajoutées à notre liste</label>`, `value="answers">`, `value="joins">`, `value="reminders" checked>`, `value="after"> Le lendemain de mes sorties, pour donner mon avis</label>`, `value="night"> Aussi la nuit (22`+"\xc2\xa0"+`h`)
	assertLacks(t, body, `value="affiche"`) // the group follows no venue

	// Without JS, the save returns to « Quoi de neuf », where the form is.
	if resp, _ := b.post(t, g+"/push/kinds", url.Values{"kind": {"added"}}); location(t, resp) != g+"/news" {
		t.Errorf("no-JS save: to %s, want %s/news", resp.Header.Get("Location"), g)
	}
	_, body = b.postRedirect(t, g+"/push/kinds", url.Values{"kind": {"reminders", "answers", "joins", "night"}})
	assertContains(t, body, `value="added">`, `value="answers" checked>`, `value="joins" checked>`, `value="reminders" checked>`, `value="night" checked>`)
	req := b.postRequest(t, g+"/push/kinds", url.Values{})
	req.Header.Set("HX-Request", "true")
	if resp, _ := b.do(t, req); resp.StatusCode != http.StatusNoContent {
		t.Errorf("htmx: %d, want 204", resp.StatusCode)
	}
	_, body = b.get(t, g+"/news")
	assertContains(t, body, `value="added">`, `value="answers">`, `value="reminders">`)
	// A kind the page hides (no venue followed) stays as chosen through a save.
	b.postRedirect(t, g+"/push/kinds", url.Values{"kind": {"affiche", "added"}})
	_, body = b.get(t, g+"/news")
	assertContains(t, body, `<input type="hidden" name="kind" value="affiche">`)
	if resp, _ := b.post(t, g+"/push/kinds", url.Values{"kind": {"everything"}}); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("unknown kind: %d, want 400", resp.StatusCode)
	}
}

// A notification about the whole group opens /n/<id>, which the group cookie turns into its link.
func TestOpenGroup(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	for _, tc := range []struct{ path, want string }{
		{"/n/1", g},
		{"/n/1/listings?new=1", g + "/listings?new=1"},
		{"/n/1/listings", g + "/listings"},
		{"/n/1/news", g + "/news"},
		// Notifications shown before the English URLs, straight to the new ones.
		{"/n/1?affiche=1&nouveau=1", g + "/listings?new=1"},
		{"/n/1?news", g + "/news"},
		{"/n/1?mine=1", g},
	} {
		if resp, _ := b.get(t, tc.path); location(t, resp) != tc.want {
			t.Errorf("%s: to %s, want %s", tc.path, resp.Header.Get("Location"), tc.want)
		}
	}
	for _, p := range []string{"/n/2", "/n/x", "/n/1/foo", "/n/2/news"} {
		if resp, body := b.get(t, p); resp.StatusCode != http.StatusNotFound || !strings.Contains(body, "Page introuvable") {
			t.Errorf("%s: %d, want the 404 page", p, resp.StatusCode)
		}
	}
	for _, p := range []string{"/n/1", "/n/1/listings?new=1"} {
		if resp, _ := ts.get(t, p); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s without cookie: %d, want 404", p, resp.StatusCode)
		}
	}
}
