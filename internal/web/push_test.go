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
		{"valid", subscription(t, ep+"a"), http.StatusOK},
		{"padded keys", with("auth", "AAAAAAAAAAAAAAAAAAAAAA=="), http.StatusOK},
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
		if resp, _ := b.post(t, g+"/push", subscription(t, fmt.Sprint(ep, i))); resp.StatusCode != http.StatusOK {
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

	// « Activer » in another group of the account subscribes this one too, all or nothing: Léa's 10
	// devices in g refuse it, naming g.
	ctx := context.Background()
	other := ts.newGroup(t, "Collègues")
	b.join(t, other, "Léa")
	gid, oid := ts.groupID(t, secret), ts.groupID(t, other)
	if resp, body := b.post(t, "/g/"+other+"/push", subscription(t, ep+"new")); resp.StatusCode != http.StatusUnprocessableEntity ||
		!strings.Contains(body, "dans « g »") {
		t.Errorf("past the limit in g: %d %q, want 422 naming g", resp.StatusCode, body)
	}
	if _, err := ts.store.GroupSubscription(ctx, oid, ep+"new"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("row in the other group after a refused tap: %v", err)
	}
	// An endpoint g already has is no new device there.
	if resp, _ := b.post(t, "/g/"+other+"/push", subscription(t, ep+"a")); resp.StatusCode != http.StatusOK {
		t.Fatal(resp.StatusCode)
	}
	subscribed := func(endpoint string) string {
		t.Helper()
		var in []string
		for _, id := range []int64{gid, oid} {
			if _, err := ts.store.GroupSubscription(ctx, id, endpoint); err == nil {
				in = append(in, fmt.Sprint(id))
			} else if !errors.Is(err, store.ErrNotFound) {
				t.Fatal(err)
			}
		}
		return strings.Join(in, " ")
	}
	if got, want := subscribed(ep+"a"), fmt.Sprint(gid, " ", oid); got != want {
		t.Errorf("rows of a in groups %q, want %q", got, want)
	}
	// Each load refreshes: only an endpoint this device subscribed, so one turned off stays off.
	refresh := subscription(t, ep+"a")
	refresh.Set("refresh", "1")
	if resp, _ := b.post(t, "/g/"+other+"/push", refresh); resp.StatusCode != http.StatusNoContent {
		t.Errorf("refresh with a row: %d, want 204", resp.StatusCode)
	}
	refresh.Set("endpoint", ep+"never")
	if resp, _ := b.post(t, "/g/"+other+"/push", refresh); resp.StatusCode != http.StatusNotFound {
		t.Errorf("refresh without a row: %d, want 404", resp.StatusCode)
	}
	// Turning off is per device, for every group, and says so.
	_, body := b.post(t, g+"/push/delete", url.Values{"endpoint": {ep + "a"}})
	if want := `{"message":"Notifications désactivées sur cet appareil pour tous tes groupes."}`; strings.TrimSpace(body) != want {
		t.Errorf("delete: %s, want %s", body, want)
	}
	if got := subscribed(ep + "a"); got != "" {
		t.Errorf("rows of a after delete in groups %q, want none", got)
	}

	// A subscription belongs to the browser's device: signing the device out deletes it.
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

func (ts *testServer) groupID(t *testing.T, secret string) int64 {
	t.Helper()
	g, err := ts.store.GroupBySecret(context.Background(), secret)
	if err != nil {
		t.Fatal(err)
	}
	return g.ID
}

// « Activer » subscribes the account's groups whose valid cookie the request carries, besides its own.
func TestSubscribeCookies(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ts := newTestServer(t)
	u, err := url.Parse(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	setCookie := func(b *browser, groupID int64, value string, maxAge int) {
		b.client.Jar.SetCookies(u, []*http.Cookie{{Name: fmt.Sprint("g", groupID), Value: value, Path: "/", MaxAge: maxAge}}) //nolint:gosec // G124: the test server is plain http
	}
	foreign := ts.newGroup(t, "Ailleurs") // the browser holds its link, its account no member there
	for _, tc := range []struct {
		name  string
		setup func(b *browser, groups []string) // before joining groups[0] and groups[1]
		after func(b *browser, groups []string) // after
		want  []bool                            // a row in groups[0], groups[1], foreign
	}{
		{"cookies of 2 groups", nil, nil, []bool{true, true, false}},
		{"a group the account isn't in", nil, func(b *browser, _ []string) {
			setCookie(b, ts.groupID(t, foreign), foreign+".", 0)
		}, []bool{true, true, false}},
		{"a stale secret", nil, func(_ *browser, groups []string) {
			if err := ts.store.RotateSecret(ctx, ts.groupID(t, groups[1]), "0123456789abcdefghijkl"); err != nil {
				t.Fatal(err)
			}
		}, []bool{true, false, false}},
		{"more cookies than the cap", func(b *browser, _ []string) {
			for i := range maxOldCookies {
				setCookie(b, int64(900+i), "x", 0) // looked at before the real ones, set later
			}
		}, nil, []bool{true, false, false}},
		{"none", nil, func(b *browser, groups []string) {
			for _, g := range groups {
				setCookie(b, ts.groupID(t, g), "", -1)
			}
		}, []bool{true, false, false}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			groups := []string{ts.newGroup(t, "Potes"), ts.newGroup(t, "Collègues")}
			b := ts.browser(t)
			if tc.setup != nil {
				tc.setup(b, groups)
			}
			b.join(t, groups[0], "Léa")
			b.join(t, groups[1], "Léa")
			ids := []int64{ts.groupID(t, groups[0]), ts.groupID(t, groups[1]), ts.groupID(t, foreign)}
			if tc.after != nil {
				tc.after(b, groups)
			}
			ep := "https://fcm.googleapis.com/fcm/send/" + strings.ReplaceAll(tc.name, " ", "-")
			resp, body := b.post(t, "/g/"+groups[0]+"/push", subscription(t, ep))
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("subscribe: %d %s", resp.StatusCode, body)
			}
			// What push.js says: the groups subscribed, then those without a link here.
			want := `{"message":"Activées pour Potes et Collègues."}`
			if !tc.want[1] {
				want = `{"message":"Activées pour Potes.\nCollègues` + nnbsp + `: ouvre son lien sur cet appareil."}`
			}
			if strings.TrimSpace(body) != want {
				t.Errorf("subscribe: %s, want %s", body, want)
			}
			for i, id := range ids {
				_, err := ts.store.GroupSubscription(ctx, id, ep)
				if got := err == nil; got != tc.want[i] || (err != nil && !errors.Is(err, store.ErrNotFound)) {
					t.Errorf("group %d: subscribed %v (%v), want %v", i, got, err, tc.want[i])
				}
			}
		})
	}
}

// The operator's « Désactiver » names the service's alerts too.
func TestUnsubscribeOperator(t *testing.T) {
	t.Parallel()
	e := newOperatorEnv(t)
	e.subscribe(t)
	_, body := e.lea.post(t, "/g/"+e.secret+"/push/delete", url.Values{"endpoint": {"https://push.example/a"}})
	if want := `{"message":"Notifications désactivées sur cet appareil pour tous tes groupes et les alertes du service."}`; strings.TrimSpace(body) != want {
		t.Errorf("delete: %s, want %s", body, want)
	}
	assertContains(t, e.status(t), "Aucun appareil ne reçoit les alertes"+nnbsp+": active les notifications sur un de tes appareils.")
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
	// A push service's refusal (502) is not the server's error on /status.
	if _, err := ts.store.SetOperator(t.Context(), 1, "Léa"); err != nil {
		t.Fatal(err)
	}
	_, body := b.get(t, "/status")
	assertContains(t, body, "Aucune erreur depuis le démarrage")
}

func TestPushKinds(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	_, body := b.get(t, g+"/news")
	assertContains(t, body, `<section id="push" class="push panel" hidden`, `<p id="push-todo">On te prévient toujours`,
		`<fieldset class="push-info" aria-describedby="push-todo"><legend>Pour info</legend>`,
		`value="added" checked> Sorties ajoutées à notre liste</label>`,
		`value="activity" checked> <span>Activités sur mes sorties<span class="hint">Les réponses des autres et les changements, pour les sorties où je vais ou qui m&#39;intéressent</span></span></label>`,
		`value="digest"> Recevoir ces infos en un seul résumé, à 10`)
	assertOrder(t, body, `value="added"`, `value="activity"`, `value="digest"`, "</fieldset>")
	assertLacks(t, body, `value="affiche"`, `name="scope"`, "data-quiet") // no venue followed; one group, no kinds of its own

	// Without JS, the save returns to « Quoi de neuf », where the form is.
	if resp, _ := b.post(t, g+"/push/kinds", url.Values{"kind": {"added"}}); location(t, resp) != g+"/news" {
		t.Errorf("no-JS save: to %s, want %s/news", resp.Header.Get("Location"), g)
	}
	// What is stored: « À faire » always, but under « Rien »; the words of a page from before ADR 0019 still accepted.
	ctx := context.Background()
	d, err := ts.store.DeviceAccount(ctx, b.token(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		form url.Values
		want string
	}{
		{url.Values{}, "[todo]"}, // every box unticked
		{url.Values{"kind": {"added", "activity", "digest"}}, "[todo added activity digest]"},
		{url.Values{"kind": {"answers", "joins", "reminders", "after", "tickets", "night"}}, "[todo activity]"},
		{url.Values{"kind": {"todo", "added", "added"}}, "[todo added]"},
		{url.Values{"kind": {"activity", "added"}}, "[todo added activity]"}, // push.Kinds' order
		{url.Values{"scope": {"none"}, "kind": {"added"}}, "[]"},
	} {
		b.postRedirect(t, g+"/push/kinds", tc.form)
		m, err := ts.store.AccountMember(ctx, ts.groupID(t, secret), d.AccountID)
		if got := fmt.Sprint(m.PushKinds); err != nil || got != tc.want {
			t.Errorf("%v: stored %s, %v; want %s", tc.form, got, err, tc.want)
		}
	}
	// Under a saved « Rien », the « À faire » sentence is hidden and the bell crossed out.
	_, body = b.get(t, g+"/news")
	assertContains(t, body, `<p id="push-todo" hidden>`, " data-quiet defer>")
	_, body = b.postRedirect(t, g+"/push/kinds", url.Values{"scope": {"account"}, "kind": {"reminders", "answers", "joins", "night"}})
	assertContains(t, body, `value="added">`, `value="activity" checked>`, `<p id="push-todo">`)
	assertLacks(t, body, "data-quiet")
	req := b.postRequest(t, g+"/push/kinds", url.Values{})
	req.Header.Set("HX-Request", "true")
	if resp, _ := b.do(t, req); resp.StatusCode != http.StatusNoContent {
		t.Errorf("htmx: %d, want 204", resp.StatusCode)
	}
	_, body = b.get(t, g+"/news")
	assertContains(t, body, `value="added">`, `value="activity">`)
	// A kind the page hides (no venue followed) stays as chosen through a save.
	b.postRedirect(t, g+"/push/kinds", url.Values{"kind": {"affiche", "added"}})
	_, body = b.get(t, g+"/news")
	assertContains(t, body, `<input type="hidden" name="kind" value="affiche">`)
	if resp, _ := b.post(t, g+"/push/kinds", url.Values{"kind": {"everything"}}); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("unknown kind: %d, want 400", resp.StatusCode)
	}

	// The scope: the account's setting, which every group without its own follows, this group's own, or none here.
	other := ts.newGroup(t, "Collègues")
	b.join(t, other, "Léa")
	kinds := func(secret string) string {
		t.Helper()
		m, err := ts.store.AccountMember(ctx, ts.groupID(t, secret), d.AccountID)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprint(m.PushKinds, m.Override)
	}
	for _, step := range []struct {
		form      url.Values
		g, others string
	}{
		{url.Values{"scope": {"account"}, "kind": {"joins"}}, "[todo activity] false", "[todo activity] false"},
		{url.Values{"scope": {"group"}, "kind": {"after"}}, "[todo] true", "[todo activity] false"},
		{url.Values{"kind": {"answers"}}, "[todo activity] true", "[todo activity] false"}, // without scope: this group's own, as it has one
		{url.Values{"scope": {"none"}, "kind": {"added"}}, "[] true", "[todo activity] false"},
		{url.Values{"scope": {"account"}, "kind": {"added"}}, "[todo added] false", "[todo added] false"},
	} {
		if resp, _ := b.post(t, g+"/push/kinds", step.form); resp.StatusCode != http.StatusSeeOther {
			t.Fatalf("%v: %d, want 303", step.form, resp.StatusCode)
		}
		if gotG, gotO := kinds(secret), kinds(other); gotG != step.g || gotO != step.others {
			t.Errorf("after %v: %s here, %s in the other group; want %s, %s", step.form, gotG, gotO, step.g, step.others)
		}
	}
	if resp, _ := b.post(t, g+"/push/kinds", url.Values{"scope": {"everywhere"}}); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("unknown scope: %d, want 400", resp.StatusCode)
	}

	// The form, in several groups: the scopes, the kinds under the checked one, the others' disabled.
	scoped := func(kinds string) string { return `<fieldset class="push-scoped"` + kinds + `><legend` }
	_, body = b.get(t, g+"/news")
	assertContains(t, body, `<legend>Pour g</legend>`, `value="account" checked>Comme mes autres groupes</label>`,
		scoped("")+` class="hint">S'applique aussi à Collègues</legend>`, `<fieldset class="push-scoped" disabled hidden>`+"\n"+`<fieldset class="push-info"`,
		`value="group">Réglages à part pour g</label>`, `value="none">Rien pour g</label>`, `Désactiver sur cet appareil</button>`)
	assertLacks(t, body, "data-quiet")
	b.postRedirect(t, g+"/push/kinds", url.Values{"scope": {"group"}, "kind": {"after"}})
	_, body = b.get(t, g+"/news")
	assertContains(t, body, `value="group" checked>`, scoped(" disabled hidden")+` class="hint">`, `<fieldset class="push-scoped">`+"\n"+`<fieldset class="push-info"`)
	// The « À faire » sentence once, outside the scopes, describing each « Pour info ».
	if n := strings.Count(body, `id="push-todo"`); n != 1 {
		t.Errorf("« À faire » sentence %d times, want 1", n)
	}
	assertOrder(t, body, `<p id="push-todo">`, `<legend>Pour g</legend>`)
	// Its own kinds here: Collègues alone follows the account, for groups joined later too.
	_, body = b.get(t, "/g/"+other+"/news")
	assertContains(t, body, `value="account" checked>`, `S'applique aussi aux groupes que tu rejoindras</legend>`)
	// « Rien »: no kinds shown, « Réglages à part » starting from the account's; the bell crossed out.
	b.postRedirect(t, g+"/push/kinds", url.Values{"scope": {"none"}})
	_, body = b.get(t, g+"/news")
	assertContains(t, body, `value="none" checked>`, " data-quiet defer>", `<p id="push-todo" hidden>`)
	_, own, _ := strings.Cut(body, `<fieldset class="push-scoped" disabled hidden>`+"\n")
	own, _, _ = strings.Cut(own, "</fieldset>")
	assertContains(t, own, `value="added" checked>`)

	// An account left at '' by migration 0035 (« Rien » before scopes), with kinds of its own here: this group sends,
	// the one following the account doesn't.
	ts.exec(t, "UPDATE accounts SET push_kinds = '' WHERE id = ?", d.AccountID)
	b.postRedirect(t, g+"/push/kinds", url.Values{"scope": {"group"}, "kind": {"added"}})
	_, body = b.get(t, g+"/news")
	assertContains(t, body, `value="group" checked>`, `<p id="push-todo">`)
	assertLacks(t, body, "data-quiet")
	_, account, _ := strings.Cut(body, `class="hint">S'applique aussi à Collègues</legend>`)
	account, _, _ = strings.Cut(account, "</fieldset>")
	assertContains(t, account, `value="added">`, `value="activity">`)
	_, body = b.get(t, "/g/"+other+"/news")
	assertContains(t, body, `value="account" checked>`, `<p id="push-todo" hidden>`, " data-quiet defer>")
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
		// A deletion's notification: the banner with « Annuler la suppression ».
		{"/n/1?deleted=5", g + "?deleted=5"},
		{"/n/1?deleted=x", g},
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
