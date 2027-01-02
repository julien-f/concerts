package web

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"concerts/internal/store"
)

// TestFeedback: a message is sent, listed to its author alone with its state and answer, and deleted by them alone
// while unanswered.
func TestFeedback(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ts.member(t, "Léa")
	page := "/g/" + secret + "/feedback"
	tom := ts.browser(t)
	if resp, _ := tom.get(t, page); location(t, resp) != "/g/"+secret+"?next=/feedback" {
		t.Errorf("without identity: to %s", resp.Header.Get("Location"))
	}
	tom.join(t, secret, "Tom")

	_, body := lea.get(t, page)
	assertContains(t, body, `value="bug" checked>Un problème`, `aria-describedby="body-hint"`)
	assertLacks(t, body, "Tes messages", "écris-nous")

	// An emoji's invisible characters are dropped, not refused.
	resp, _ := lea.post(t, page, url.Values{"kind": {"idea"}, "body": {"Un plan de la salle \u2764\ufe0f\r\n\r\nMerci"}})
	if location(t, resp) != page+"?sent=1" {
		t.Fatalf("sent: to %s", resp.Header.Get("Location"))
	}
	_, body = lea.get(t, page+"?sent=1")
	assertContains(t, body, "<title>Message envoyé", "Merci\u202f! La réponse s'affichera ici.")
	assertOrder(t, body, "Tes messages", "Une idée", "<b>Reçu</b> · envoyé le 01/06 à 22\u00a0h", "<p>Un plan de la salle \u2764</p>", "<p>Merci</p>", "Supprimer<")

	if _, body := tom.get(t, page); strings.Contains(body, "Un plan de la salle") {
		t.Error("Tom reads Léa's message")
	}
	for _, id := range []string{"1", "x"} {
		if resp, _ := tom.post(t, page+"/"+id+"/delete", nil); location(t, resp) != page {
			t.Errorf("Tom deletes %s: to %s, want %s", id, resp.Header.Get("Location"), page)
		}
	}
	_, body = lea.get(t, page)
	assertContains(t, body, "Un plan de la salle")

	ts.exec(t, "UPDATE feedback SET state = 'declined', answer = 'Trop\ntard', answered_at = '2026-06-01T20:00:00Z'")
	if resp, _ := lea.post(t, page+"/1/delete", nil); location(t, resp) != page {
		t.Errorf("deleting an answered message: to %s, want %s", resp.Header.Get("Location"), page)
	}
	_, body = lea.get(t, page)
	assertOrder(t, body, "<b>Pas retenu</b>", "Un plan de la salle", "<p>Trop</p>\n<p>tard</p>")
	assertLacks(t, body, "Supprimer<")

	lea.postRedirect(t, page, url.Values{"kind": {"bug"}, "body": {"Rien ne marche"}})
	_, body = lea.postRedirect(t, page+"/2/delete", nil)
	assertContains(t, body, "Message supprimé.")
	assertLacks(t, body, "Rien ne marche")
}

// TestFeedbackRefused: an empty or too long message, or one past the cap, comes back with its text.
func TestFeedbackRefused(t *testing.T) {
	t.Parallel()
	ts := newTestServerWith(t, Config{BaseURL: "http://example.test", ContactURL: "https://chat.example/x"})
	lea, secret := ts.member(t, "Léa")
	page := "/g/" + secret + "/feedback"
	refused := func(text string) string {
		t.Helper()
		resp, body := lea.post(t, page, url.Values{"kind": {"idea"}, "body": {text}})
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("%.20q: status = %d, want 422", text, resp.StatusCode)
		}
		assertContains(t, body, "<title>Erreur", `value="idea" checked`, ">"+strings.TrimSpace(text)+"</textarea>", `href="https://chat.example/x"`)
		return body
	}
	assertContains(t, refused(" \n"), `aria-describedby="body-error body-hint"`, "Écris ton message")
	refused(strings.Repeat("é", maxFeedbackRunes+1))
	for i := range store.MaxAccountFeedback {
		lea.postRedirect(t, page, url.Values{"kind": {"bug"}, "body": {fmt.Sprint("Message ", i)}})
	}
	assertContains(t, refused("Un de trop"), "Ton message n'est pas envoyé")
}

// TestFeedbackContext: what is attached is shown, kept by a refusal and stored as shown; a forged value is dropped.
func TestFeedbackContext(t *testing.T) {
	t.Parallel()
	ts := newTestServerWith(t, Config{BaseURL: "http://example.test", Catalogue: true}) // /catalog/error answers a 500
	tom, other := ts.member(t, "Tom")
	tom.postRedirect(t, "/g/"+other+"/concerts", concertValues("Ailleurs", "2026-07-01", "", "V", "", ""))
	lea, secret := ts.member(t, "Léa")
	lea.postRedirect(t, "/g/"+secret+"/concerts", concertValues("Pomme", "2026-07-01", "", "V", "", "")) // concert 2
	page := "/g/" + secret + "/feedback"
	const errorAt = "2026-06-01T20:00:00Z GET /catalog/error"
	if resp, _ := lea.get(t, "/catalog/error"); resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", resp.StatusCode)
	}

	ts.clock.Advance(time.Hour)
	_, body := lea.get(t, page+"?from=concert&concert=2&display=x&error=x")
	assertOrder(t, body, `name="from" value="concert"`, `name="concert" value="2"`, `name="error" value="`+errorAt+`"`,
		`name="display" id="display" value=""`, "<dd>Page d&#39;une sortie</dd>", "<dd>Pomme, ", "<dd>le 01/06 à 22\u00a0h, GET /catalog/error</dd>",
		"<dd>Go-http-client/1.1</dd>")
	_, body = lea.get(t, page+"?from=/g/"+secret+"&concert=1")
	assertLacks(t, body, `name="from"`, `name="concert"`, "Ailleurs")
	if _, body := tom.get(t, "/g/"+other+"/feedback"); strings.Contains(body, "/catalog/error") {
		t.Error("Tom gets Léa's error")
	}
	ts.clock.Advance(time.Second)
	_, body = lea.get(t, page)
	assertLacks(t, body, "/catalog/error")

	const display = "appli installée, 390 × 844"
	form := url.Values{"kind": {"bug"}, "body": {""}, "from": {"concert"}, "concert": {"2"}, "error": {errorAt}, "display": {display}}
	resp, body := lea.post(t, page, form)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", resp.StatusCode)
	}
	assertOrder(t, body, `name="from" value="concert"`, `name="concert" value="2"`, `name="error" value="`+errorAt+`"`,
		`name="display" id="display" value="`+display+`"`, `<dd id="display-shown">`+display+"</dd>")

	form.Set("body", "Vrai")
	lea.postRedirect(t, page, form)
	req := lea.postRequest(t, page, url.Values{"body": {"Forgé"}, "from": {"/g/" + secret}, "concert": {"1"},
		"error": {"2026-06-01T20:00:00Z GET /g/" + secret}, "display": {display + " " + secret}, "user_agent": {"x"}, "version": {"x"}})
	req.Header.Set("User-Agent", strings.Repeat("é", maxUserAgentRunes+1))
	if resp, _ := lea.do(t, req); location(t, resp) != page+"?sent=1" {
		t.Errorf("forged: to %s", resp.Header.Get("Location"))
	}
	fs, err := ts.store.OpenFeedback(context.Background())
	if err != nil || len(fs) != 2 {
		t.Fatalf("messages = %+v, %v; want 2", fs, err)
	}
	if f := fs[1]; f.Route != "concert" || f.ConcertID != 2 || f.Error != errorAt || f.Display != display || f.UserAgent != "Go-http-client/1.1" {
		t.Errorf("stored context = %+v", f)
	}
	if f := fs[0]; f.Route != "" || f.ConcertID != 0 || f.Error != "" || f.Display != "" || f.UserAgent != strings.Repeat("é", maxUserAgentRunes) || f.Version != "" {
		t.Errorf("forged context stored: %+v", f)
	}
}

// TestReportError: a member's 500 page leads to the form, unless the form itself failed; the database may be down.
func TestReportError(t *testing.T) {
	t.Parallel()
	const contact = "https://chat.example/x"
	ts := newTestServerWith(t, Config{BaseURL: "http://example.test", ContactURL: contact})
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	lea.postRedirect(t, g+"/concerts", validConcert())
	card := ts.concertURL(t, secret, 1)
	if err := ts.store.Close(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, path, want string
		b                *browser
	}{
		{"a view", g + "/news", g + "/feedback?from=news", lea},
		{"an outing", g + "/concerts/1/edit", g + "/feedback?from=edit&amp;concert=1", lea},
		{"the form", g + "/feedback", "", lea},
		{"the public link", card, "", lea},
		{"the root", "/", "", lea},
		{"the invitation", g, "", ts.browser(t)},
	} {
		resp, body := tc.b.get(t, tc.path)
		if resp.StatusCode != http.StatusInternalServerError {
			t.Fatalf("%s: status = %d, want 500", tc.name, resp.StatusCode)
		}
		if tc.want == "" {
			assertLacks(t, body, "Signaler", contact)
			continue
		}
		assertContains(t, body, `href="`+tc.want+`">Signaler ce problème</a>`, "Un peu plus tard si ça ne s'ouvre pas", `href="`+contact+`"`)
	}
}
