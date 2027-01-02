package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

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
