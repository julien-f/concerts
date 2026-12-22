package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// TestPublicCard: a concert's public link shows outsiders the concert and a count, nothing of the group.
func TestPublicCard(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	v := concertValues("Zaz", "2026-07-01", "20:30", "Olympia", "https://tickets.example/z", "2026-06-05")
	v.Set("price", "20 €")
	lea.postRedirect(t, g+"/concerts", v)
	c := ts.concertURL(t, secret, 1)
	outsider := ts.browser(t)

	_, body := outsider.get(t, c)
	assertContains(t, body, "<title>Zaz · Sorties</title>", `<span class="brand">Sorties</span>`, "<h1>Zaz</h1>",
		`<span class="stub-label" aria-hidden="true"><span>mer.</span><b>1</b><span>juil.</span><span class="hour">20`+"\u00a0h\u00a0"+`30</span></span>`,
		"20 €", ">Écouter <span class=\"platform\">",
		"Olympia", "<dt>Mise en vente</dt>", `href="https://tickets.example/z"`, `href="`+c+`/agenda.ics"`,
		"Tu fais partie du groupe ?", "Un ami t'a envoyé cette sortie.")
	assertLacks(t, body, "Léa", "/g/", secret, "/device", " y va", "Sorties · g", "noms du groupe")

	lea.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {"going"}})
	_, body = outsider.get(t, c)
	assertContains(t, body, "1 ami y va")
	tom := ts.browser(t)
	tom.join(t, secret, "Tom")
	tom.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {"going"}})
	sam := ts.browser(t)
	sam.join(t, secret, "Sam")
	sam.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {"interested"}})
	resp, body := outsider.get(t, c+"?saved=1")
	assertContains(t, body, "2 amis y vont")
	assertLacks(t, body, "Léa", "Tom", "Sam", "Modifications enregistrées")
	ts.clock.Advance(31 * 24 * time.Hour) // the concert is past
	_, body = outsider.get(t, c)
	assertContains(t, body, "2 amis y étaient")
	if got := resp.Header.Get("Vary"); got != "Cookie" {
		t.Errorf("Vary = %q, want Cookie", got)
	}
	if strings.Contains(ts.logs.String(), strings.TrimPrefix(c, "/c/")) {
		t.Errorf("the log holds the token:\n%s", ts.logs.String())
	}
}

// TestPublicLinkForMembers: the cookie a group visit leaves lets the same link show the full page.
func TestPublicLinkForMembers(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	lea.postRedirect(t, g+"/concerts", validConcert())
	c := ts.concertURL(t, secret, 1)

	resp, _ := lea.get(t, g+"/concerts/1?saved=1")
	if got := location(t, resp); got != c+"?saved=1" {
		t.Fatalf("group concert URL: Location = %q, want %q", got, c+"?saved=1")
	}
	_, body := lea.get(t, c)
	assertContains(t, body, "<h1>A</h1>", `aria-label="Réglages"`, `id="c1-going"`, "Modifier", `href="`+c+`/agenda.ics"`)

	lea.postRedirect(t, g+"/device/sign-out", nil)
	_, body = lea.get(t, c)
	assertContains(t, body, `href="`+g+`?next=/concerts/1"`, "Choisis ton nom")
	assertLacks(t, body, `aria-label="Réglages"`)

	// A cookie holding a rotated secret, another group's or a malformed one gives the card.
	other := ts.newGroup(t, "other")
	for name, cookie := range map[string]string{
		"another group's secret": other + ".",
		"malformed":              secret + ".x",
		"no separator":           secret,
	} {
		t.Run(name, func(t *testing.T) {
			b := ts.browser(t)
			req, err := http.NewRequest(http.MethodGet, ts.URL+c, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Cookie", "g1="+cookie)
			_, body := b.do(t, req)
			assertContains(t, body, `<span class="brand">Sorties</span>`)
		})
	}
	// An account of another group with this group's cookie: the invitation's prompt, not a member's page.
	intrus := ts.browser(t)
	intrus.join(t, other, "Intrus")
	intrus.get(t, g)
	_, body = intrus.get(t, c)
	assertContains(t, body, "Choisis ton nom")
	assertLacks(t, body, `aria-label="Réglages"`)

	if err := ts.store.RotateSecret(context.Background(), 1, NewSecret()); err != nil {
		t.Fatal(err)
	}
	_, body = lea.get(t, c)
	assertContains(t, body, `<span class="brand">Sorties</span>`)
	assertLacks(t, body, secret)
}

// TestAnswerWithoutGroupCookie: the account cookie alone identifies the member, the group cookie lost.
func TestAnswerWithoutGroupCookie(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	lea.postRedirect(t, g+"/concerts", validConcert())

	old := ts.browser(t)
	u, err := url.Parse(ts.URL + g)
	if err != nil {
		t.Fatal(err)
	}
	old.client.Jar.SetCookies(u, []*http.Cookie{{Name: accountCookie, Value: lea.token(t), Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode}}) //nolint:gosec // G124: the test server is plain http
	_, body := old.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {"going"}, "back": {"concert"}})
	assertContains(t, body, `aria-label="Réglages"`, "Le lien montre la sortie, pas les noms du groupe.", "Y va : toi")
}

// TestPublicLinkNotFound: unknown and deleted tokens answer alike, but a deleted concert to a member of its group,
// who gets the group's way back.
func TestPublicLinkNotFound(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	lea.postRedirect(t, g+"/concerts", validConcert())
	deleted := ts.concertURL(t, secret, 1)
	lea.postRedirect(t, g+"/concerts/1/delete", nil)

	_, want := ts.get(t, "/c/unknown")
	// Its own line points to the group's link, the way back without the cookie.
	assertContains(t, want, `<html lang="fr">`, "<h1>Sortie introuvable</h1>", "<p>Elle a été supprimée ou ce lien est incomplet.</p>\n<p>Pour revoir notre liste, ouvre le lien du groupe dans WhatsApp.</p>")
	assertLacks(t, want, "Revenir à notre liste")
	assertLacks(t, want, "/g/")
	for name, get := range map[string]func() (*http.Response, string){
		"deleted, outsider": func() (*http.Response, string) { return ts.get(t, deleted) },
		"unknown, member":   func() (*http.Response, string) { return lea.get(t, "/c/unknown") },
	} {
		resp, body := get()
		if resp.StatusCode != http.StatusNotFound || body != want || resp.Header.Get("Vary") != "Cookie" {
			t.Errorf("%s: status %d, Vary %q, body %q; want 404, Cookie, %q", name, resp.StatusCode, resp.Header.Get("Vary"), body, want)
		}
	}

	resp, body := lea.get(t, deleted)
	if resp.StatusCode != http.StatusNotFound || resp.Header.Get("Vary") != "Cookie" {
		t.Errorf("deleted, member: status %d, Vary %q; want 404, Cookie", resp.StatusCode, resp.Header.Get("Vary"))
	}
	assertContains(t, body, "<h1>Sortie introuvable</h1>", `<a class="button block" href="`+g+`">Revenir à notre liste</a>`)
}
