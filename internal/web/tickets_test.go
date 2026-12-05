package web

import (
	"html"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"concerts/internal/store"
)

// ticketGroup creates, as Léa, concert 1 upcoming and concert 2 dated yesterday (the test
// server's today is 2026-06-01); Léa answers « J'y vais » to both.
func ticketGroup(t *testing.T, ts *testServer) (*browser, string) {
	t.Helper()
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	lea.postRedirect(t, g+"/concerts", validConcert())
	lea.postRedirect(t, g+"/concerts", concertValues("P", "2026-05-31", "", "V", "", ""))
	for _, id := range []string{"1", "2"} {
		lea.postRedirect(t, g+"/concerts/"+id+"/status", url.Values{"status": {"going"}})
	}
	return lea, secret
}

// htmxPost posts form under htmx and returns the status block it gets back.
func htmxPost(t *testing.T, b *browser, path string, form url.Values) string {
	t.Helper()
	req := b.postRequest(t, path, form)
	req.Header.Set("HX-Request", "true")
	resp, body := b.do(t, req)
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(body, `<div class="statuses">`) {
		t.Fatalf("want the status block, got %d:\n%s", resp.StatusCode, body)
	}
	return body
}

// pressed is the button for ticket as rendered, pressed or not.
func pressed(id, ticket string, on bool) string {
	if on {
		return `id="c` + id + `-` + ticket + `" name="ticket" value="" aria-pressed="true"`
	}
	return `id="c` + id + `-` + ticket + `" name="ticket" value="` + ticket + `" aria-pressed="false"`
}

func TestTicketWithoutJS(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ticketGroup(t, ts)
	g := "/g/" + secret

	resp, _ := lea.post(t, g+"/concerts/1/ticket", url.Values{"ticket": {"spare2"}, "back": {"list"}})
	if got := location(t, resp); resp.StatusCode != http.StatusSeeOther || got != g+"/concerts/1" {
		t.Fatalf("%d %q, want 303 to the concert page", resp.StatusCode, got)
	}
	_, body := lea.follow(t, g+"/concerts/1")
	assertContains(t, body, `<use href="#i-spare"/></svg>`+who("Places en trop", "toi (2)"),
		pressed("1", "spare2", true), pressed("1", "spare1", false), `aria-label="2 places en trop"`)
	assertLacks(t, body, "Je cherche un billet", "i-seek")
}

func TestTicketWithHTMX(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ticketGroup(t, ts)
	g := "/g/" + secret
	path := g + "/concerts/1/ticket"

	// Posted from anywhere, the block stays the concert page's, spare buttons included.
	body := htmxPost(t, lea, path, url.Values{"ticket": {"spare1"}, "back": {"list"}})
	assertContains(t, body, `name="back" value="concert"`, `data-hx-post="`+path+`"`, `class="mine spare"`,
		pressed("1", "spare1", true), pressed("1", "spare2", false), `aria-labelledby="c1-ticket-label"`,
		who("Place en trop", "toi"))
	assertLacks(t, body, "autofocus")

	// Pressing another replaces it.
	body = htmxPost(t, lea, path, url.Values{"ticket": {"spare2"}, "back": {"concert"}})
	assertContains(t, body, pressed("1", "spare2", true), pressed("1", "spare1", false), who("Places en trop", "toi (2)"))

	// The pressed button clears.
	body = htmxPost(t, lea, path, url.Values{"ticket": {""}, "back": {"concert"}})
	assertContains(t, body, pressed("1", "spare2", false))
	assertLacks(t, body, "Places en trop :", "Place en trop :")

	// A stale tab: Léa switched to « Ça m'intéresse » since. The reason, focused, and no spare buttons left.
	lea.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {"interested"}})
	body = htmxPost(t, lea, path, url.Values{"ticket": {"spare1"}, "back": {"concert"}})
	assertContains(t, body, `<p class="note" tabindex="-1" autofocus>`+html.EscapeString(noTicket)+`</p>`)
	assertLacks(t, body, "spare1", `name="ticket"`)
}

func TestTicketRejected(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ticketGroup(t, ts)
	g := "/g/" + secret
	marc := ts.browser(t)
	marc.join(t, secret, "Marc")
	marc.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {"interested"}})
	sam := ts.browser(t)
	sam.join(t, secret, "Sam")
	lea.postRedirect(t, g+"/concerts", concertValues("Gone", "2026-07-02", "", "V", "", "")) // 3
	lea.postRedirect(t, g+"/concerts/3/status", url.Values{"status": {"going"}})
	lea.postRedirect(t, g+"/concerts/3/delete", nil)
	intruder, other := ts.member(t, "Intrus")

	for _, tt := range []struct {
		name   string
		b      *browser
		path   string
		ticket string
		want   int
	}{
		{"unknown ticket", lea, g + "/concerts/1/ticket", "spare5", http.StatusBadRequest},
		{"seek, gone", lea, g + "/concerts/1/ticket", "seek", http.StatusBadRequest},
		{"spare while interested", marc, g + "/concerts/1/ticket", "spare1", http.StatusUnprocessableEntity},
		{"no answer", sam, g + "/concerts/1/ticket", "spare1", http.StatusUnprocessableEntity},
		{"past", lea, g + "/concerts/2/ticket", "spare1", http.StatusUnprocessableEntity},
		{"deleted concert", lea, g + "/concerts/3/ticket", "spare1", http.StatusNotFound},
		{"other group's concert", intruder, "/g/" + other + "/concerts/1/ticket", "spare1", http.StatusNotFound},
		{"anonymous", ts.browser(t), g + "/concerts/1/ticket", "spare1", http.StatusSeeOther},
	} {
		t.Run(tt.name, func(t *testing.T) {
			resp, body := tt.b.post(t, tt.path, url.Values{"ticket": {tt.ticket}})
			if resp.StatusCode != tt.want {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tt.want)
			}
			if tt.want == http.StatusUnprocessableEntity {
				assertContains(t, body, "<h1>Réponse refusée</h1>", html.EscapeString(noTicket), `href="`+g+`">Revenir à notre liste</a>`)
			}
			if got := resp.Header.Get("Location"); tt.want == http.StatusSeeOther && got != g {
				t.Errorf("Location = %q, want the picker %q", got, g)
			}
		})
	}

	// Past under htmx: the past block, with the reason and no ticket form.
	body := htmxPost(t, lea, g+"/concerts/2/ticket", url.Values{"ticket": {"spare1"}, "back": {"concert"}})
	assertContains(t, body, `tabindex="-1" autofocus>`+html.EscapeString(noTicket), `id="c2-going"`)
	assertLacks(t, body, `name="ticket"`)

	req := lea.postRequest(t, g+"/concerts/1/ticket", url.Values{"ticket": {"spare1"}})
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	if resp, _ := lea.do(t, req); resp.StatusCode != http.StatusForbidden {
		t.Errorf("cross-site: status = %d, want 403", resp.StatusCode)
	}
	if _, body := lea.follow(t, g+"/concerts/1"); strings.Contains(body, "en trop :") {
		t.Errorf("a rejected ticket was recorded")
	}
}

// TestTicketStatusChange: an answer other than « J'y vais » drops spare places, with a note;
// clearing the answer takes them along.
func TestTicketStatusChange(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	_, secret := ticketGroup(t, ts)
	g := "/g/" + secret
	status := g + "/concerts/1/status"
	marc := ts.browser(t)
	marc.join(t, secret, "Marc")
	marc.postRedirect(t, status, url.Values{"status": {"going"}})
	marc.postRedirect(t, g+"/concerts/1/ticket", url.Values{"ticket": {"spare2"}})

	body := htmxPost(t, marc, status, url.Values{"status": {"interested"}, "back": {"concert"}})
	// Shown on the block, announced by the page's status region.
	assertContains(t, body, `<p class="note">Places en trop retirées.</p>`,
		`<p id="answer-status" data-hx-swap-oob="innerHTML">A`+"\u202f"+`: Ça m&#39;intéresse. Places en trop retirées.</p>`)
	assertLacks(t, body, "Places en trop :", `value="spare`, "autofocus")

	marc.postRedirect(t, status, url.Values{"status": {"going"}})
	marc.postRedirect(t, g+"/concerts/1/ticket", url.Values{"ticket": {"spare1"}})
	body = htmxPost(t, marc, status, url.Values{"status": {""}, "back": {"concert"}})
	assertLacks(t, body, "Place en trop :", `name="ticket"`)
}

// TestTicketNoteWhenPast: a past concert hides its tickets, so dropping one says nothing.
func TestTicketNoteWhenPast(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ticketGroup(t, ts)
	g := "/g/" + secret
	lea.postRedirect(t, g+"/concerts/1/ticket", url.Values{"ticket": {"spare2"}})
	ts.clock.Advance(31 * 24 * time.Hour)
	body := htmxPost(t, lea, g+"/concerts/1/status", url.Values{"status": {"interested"}, "back": {"concert"}})
	assertLacks(t, body, "Places en trop retirées.")
}

// TestTicketBlock checks how the spare places line reads and who sees spare buttons where.
func TestTicketBlock(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ticketGroup(t, ts)
	g := "/g/" + secret
	for _, n := range []string{"Marc", "Sam", "Zoé"} {
		b := ts.browser(t)
		b.join(t, secret, n)
		b.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {"going"}})
	}
	spare := `<use href="#i-spare"/></svg>`
	for _, tt := range []struct {
		name    string
		tickets map[string]string
		want    string // after the status line
	}{
		{"one place", map[string]string{"Marc": "spare1"}, spare + who("Place en trop", "Marc")},
		{"two places, one member", map[string]string{"Marc": "spare2"}, spare + who("Places en trop", "Marc (2)")},
		{"two members", map[string]string{"Marc": "spare2", "Zoé": "spare1"}, spare + who("Places en trop", "Marc (2), Zoé")},
		{"four places", map[string]string{"Zoé": "spare4"}, spare + who("Places en trop", "Zoé (4)")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ts.exec(t, "UPDATE statuses SET ticket = NULL")
			for name, tk := range tt.tickets {
				ts.exec(t, "UPDATE statuses SET ticket = ? WHERE concert_id = 1 AND member_id = (SELECT id FROM members WHERE name = ?)", tk, name)
			}
			_, body := lea.follow(t, g+"/concerts/1")
			if i := strings.Index(body, tt.want); i <= strings.Index(body, who("Y vont", "Léa, Marc, Sam, Zoé")) {
				t.Fatalf("line %q missing or out of order:\n%s", tt.want, body)
			}
		})
	}

	// A concert moved to the past hides its tickets; back in the future, they show again.
	ts.exec(t, "UPDATE statuses SET ticket = NULL")
	lea.postRedirect(t, g+"/concerts/1/ticket", url.Values{"ticket": {"spare1"}})
	ts.exec(t, "UPDATE concerts SET date = '2026-05-31' WHERE id = 1")
	_, body := lea.follow(t, g+"/concerts/1")
	assertContains(t, body, `id="c1-going"`)
	assertLacks(t, body, "Place en trop", `name="ticket"`)
	ts.exec(t, "UPDATE concerts SET date = '2026-07-01' WHERE id = 1")
	_, body = lea.follow(t, g+"/concerts/1")
	assertContains(t, body, who("Place en trop", "toi"), pressed("1", "spare1", true))

	// Lines on cards, buttons on the concert page only: not on the main card, nor « À l'affiche ».
	_, body = lea.get(t, g)
	assertContains(t, body, who("Place en trop", "toi"))
	assertLacks(t, body, `name="ticket"`)
	ts.importInto(t, secret, "salle-a", store.Concert{Artist: "Importé", Date: "2026-07-02", Venue: "Salle A"}) // 3
	lea.postRedirect(t, g+"/concerts/3/status", url.Values{"status": {"going"}})
	lea.postRedirect(t, g+"/concerts/3/ticket", url.Values{"ticket": {"spare3"}})
	_, body = lea.get(t, g+"?affiche=1")
	assertContains(t, body, `name="back" value="affiche"`, who("Places en trop", "toi (3)"))
	assertLacks(t, body, `name="ticket"`)

	// Spare buttons only when going; none for an interested member, one who did not answer, nor a visitor without identity.
	yan := ts.browser(t)
	yan.join(t, secret, "Yan")
	yan.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {"interested"}})
	_, body = yan.follow(t, g+"/concerts/1")
	assertContains(t, body, `id="c1-interested"`)
	assertLacks(t, body, `name="ticket"`, "c1-ticket-label")
	xavier := ts.browser(t)
	xavier.join(t, secret, "Xavier")
	_, body = xavier.follow(t, g+"/concerts/1")
	assertContains(t, body, `id="c1-going"`, who("Place en trop", "Léa"))
	assertLacks(t, body, `name="ticket"`)
	_, body = ts.browser(t).follow(t, g+"/concerts/1")
	assertContains(t, body, who("Place en trop", "Léa"))
	assertLacks(t, body, `name="ticket"`)
}
