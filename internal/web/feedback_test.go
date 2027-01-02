package web

import (
	"context"
	"database/sql"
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

// TestReportError: a member's 500 page leads to the form, or to the contact link alone when the form itself failed;
// the database may be down.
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
		{"the form", g + "/feedback", contact, lea},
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
		if tc.want == contact {
			assertContains(t, body, `Si ça continue, <a href="`+contact+`">écris-nous directement</a>`)
			assertLacks(t, body, "Signaler")
			continue
		}
		assertContains(t, body, `href="`+tc.want+`">Signaler ce problème</a>`, "Un peu plus tard si ça ne s'ouvre pas", `href="`+contact+`"`)
	}
}

// TestAnswerFeedback: the operator reads a message with its context and answers; its author sees state and answer.
// A question keeps the browser's details, a closed message loses them; the same answer twice changes nothing.
func TestAnswerFeedback(t *testing.T) {
	t.Parallel()
	e := newOperatorEnv(t)
	tom := e.ts.browser(t)
	tom.join(t, e.secret, "Tom")
	page := "/g/" + e.secret + "/feedback"
	assertContains(t, e.status(t), "Aucun message à traiter.")
	tom.postRedirect(t, "/g/"+e.secret+"/concerts", validConcert())
	tom.postRedirect(t, page, url.Values{"body": {"Avant"}})
	const display = "navigateur, 390 × 844"
	tom.postRedirect(t, page, url.Values{"kind": {"idea"}, "body": {"Un filtre"}, "from": {"concert"}, "concert": {"1"},
		"error": {"2026-06-01T10:00:00Z GET /g/{secret}/news"}, "display": {display}})
	assertOrder(t, e.status(t), `id="messages"`, "Une idée · Tom", "g · envoyé le 01/06 à 12\u00a0h", "<p>Un filtre</p>", "<dd>Page d&#39;une sortie</dd>",
		"<dd>A, ", "GET /g/{secret}/news</dd>", "<dd>Go-http-client/1.1</dd>", "<dd>"+display+"</dd>", "Son message précédent", "<p>Avant</p>",
		`value="new" checked>Reçu`, "Un problème · Tom")

	answer := func(state, text string) *http.Response {
		t.Helper()
		resp, _ := e.lea.post(t, "/status/feedback/2", url.Values{"state": {state}, "answer": {text}})
		return resp
	}
	// stored is what the answers change: state, answer, time, whether its author saw it, browser details.
	stored := func() (f store.Feedback, seen bool) {
		t.Helper()
		db, err := sql.Open("sqlite", e.ts.dbPath)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = db.Close() }()
		if err := db.QueryRow(`SELECT state, coalesce(answer, ''), coalesce(answered_at, ''), seen_at IS NOT NULL,
			coalesce(user_agent, '') || coalesce(display, '') || coalesce(error, '') FROM feedback WHERE id = 2`).
			Scan(&f.State, &f.Answer, &f.AnsweredAt, &seen, &f.UserAgent); err != nil {
			t.Fatal(err)
		}
		return f, seen
	}
	// Refused: a question without text, an unknown state, a text too long, kept in the form.
	long := strings.Repeat("é", maxAnswerRunes+1)
	for _, x := range [][2]string{{"new", " "}, {"x", "Oui"}, {"done", long}} {
		if resp := answer(x[0], x[1]); resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("%s, %.10q: status = %d, want 422", x[0], x[1], resp.StatusCode)
		}
	}
	_, body := e.lea.post(t, "/status/feedback/2", url.Values{"state": {"done"}, "answer": {long}})
	assertOrder(t, body, "<title>Erreur", `value="done" checked>Fait`, ">"+long+"</textarea>", "Écris une réponse, 500 caractères au plus.")
	if f, _ := stored(); f.AnsweredAt != "" {
		t.Errorf("a refused answer stored: %+v", f)
	}

	if resp := answer("new", "Par ville ? Comme sur https://x.test/g/"+e.secret); location(t, resp) != "/status#messages" {
		t.Errorf("answered: to %s", resp.Header.Get("Location"))
	}
	assertOrder(t, e.status(t), "Une idée · Tom", "<b>Répondu</b>", "<dd>"+display+"</dd>", "<b>Ta réponse</b>", "https://x.test/g/…</p>", "></textarea>", "Un problème · Tom")
	_, body = tom.get(t, page)
	assertOrder(t, body, "Une idée", "<b>Reçu</b>", "<p>Un filtre</p>", "<p>Par ville ? Comme sur https://x.test/g/…</p>", "Un problème")
	assertLacks(t, body, e.secret+"</p>")

	// Each a minute after the one before, which its author has seen.
	before, _ := stored()
	for _, x := range []struct {
		name, state, text string
		same              bool
	}{{"closed", "done", "C'est fait", false}, {"the same", "done", "C'est fait", true}, {"another, without text", "declined", "", false}} {
		e.ts.exec(t, "UPDATE feedback SET seen_at = 'x' WHERE id = 2")
		e.ts.clock.Advance(time.Minute)
		answer(x.state, x.text)
		f, seen := stored()
		if f.State != x.state || f.Answer != x.text || f.UserAgent != "" {
			t.Errorf("%s: stored %+v, want no browser details", x.name, f)
		}
		if seen != x.same || (f.AnsweredAt == before.AnsweredAt) != x.same {
			t.Errorf("%s: seen %v, answered at %s after %s", x.name, seen, f.AnsweredAt, before.AnsweredAt)
		}
		before = f
	}
	_, body = tom.get(t, page)
	assertContains(t, body, "<b>Pas retenu</b>")
	assertOrder(t, e.status(t), "Un problème · Tom", "Derniers messages clos", "Une idée · Tom", "<b>Pas retenu</b>", "Alertes")
	answer("declined", "Trop cher")
	assertContains(t, e.status(t), ">Trop cher</textarea>") // refilled, to correct it

	tom.postRedirect(t, page+"/1/delete", nil)
	if resp, body := e.lea.post(t, "/status/feedback/1", url.Values{"state": {"done"}}); resp.StatusCode != http.StatusNotFound {
		t.Errorf("answering a deleted message: status = %d, want 404", resp.StatusCode)
	} else {
		assertContains(t, body, "Message introuvable")
	}
}

// TestAnswerBanner: an answer shows a banner to its author alone, in the group the message was sent from, until a GET
// of the feedback page shows it; another answer brings it back.
func TestAnswerBanner(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	lea.postRedirect(t, g+"/concerts", validConcert())
	views := []string{g, g + "/mine", g + "/listings", g + "/news", ts.concertURL(t, secret, 1)}
	tom := ts.browser(t)
	tom.join(t, secret, "Tom")
	shown := func(step string, b *browser, text string) {
		t.Helper()
		for _, v := range views {
			_, body := b.get(t, v)
			if got := strings.Contains(body, `href="`+g+`/feedback#messages">Voir<`); got != (text != "") || !strings.Contains(body, text) {
				t.Errorf("%s: %s: banner %v, want %q", step, v, got, text)
			}
		}
	}
	answer := func(id int64, state, text string) {
		t.Helper()
		if err := ts.store.AnswerFeedback(context.Background(), id, state, text); err != nil {
			t.Fatal(err)
		}
	}
	for _, body := range []string{"Un", "Deux"} {
		lea.postRedirect(t, g+"/feedback", url.Values{"body": {body}})
	}
	shown("unanswered", lea, "")
	answer(1, store.FeedbackNew, "Où ?")
	shown("a question", lea, "Réponse à ton message\u202f: Reçu.")
	shown("another member", tom, "")
	tom.get(t, g+"/feedback")
	head, err := http.NewRequest(http.MethodHead, ts.URL+g+"/feedback", nil)
	if err != nil {
		t.Fatal(err)
	}
	lea.do(t, head)
	answer(2, store.FeedbackDone, "")
	shown("two", lea, "2 réponses à tes messages.")
	lea.get(t, g+"/feedback")
	shown("seen", lea, "")
	ts.clock.Advance(time.Second)
	answer(1, store.FeedbackDeclined, "")
	shown("answered again", lea, "Réponse à ton message\u202f: Pas retenu.")
}
