package web

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"

	"concerts/internal/store"
)

func TestFeedGolden(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		group string
		cs    []store.FeedConcert
	}{
		"feed.ics": {`Les potes, du jeudi; à\b`, []store.FeedConcert{
			// Winter time: 20:30 in Paris is 19:30 UTC.
			{Concert: store.Concert{ID: 3, Token: "t3", Artist: "Zaz", Date: "2027-03-12", Time: "20:30", Venue: "L’Olympia",
				Address: "28 bd des Capucines; Paris", TicketURL: "https://tickets.example/zaz?a=1&b=2"}, Status: store.Going},
			{Concert: store.Concert{ID: 5, Token: "t5", Artist: "Pomme", Date: "2027-07-04", Time: "21:00", Venue: "La Cigale"}, Status: store.Interested},
			{Concert: store.Concert{ID: 4, Token: "t4", Artist: "Les Négresses Vertes 🎸", Date: "2027-12-31", Venue: "Plein air"}, Status: store.Interested},
			{Concert: store.Concert{ID: 6, Token: "t6", Artist: "Orchestre national de Lille, Chœur régional; « Requiem » de Fauré", Date: "2028-01-15",
				Time: "20:00", Venue: "Philharmonie"}, Status: store.Going},
		}},
		// Still valid iCalendar: the VTIMEZONE is its one component.
		"feed-empty.ics": {"Potes", nil},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			want, err := os.ReadFile("testdata/" + name)
			if err != nil {
				t.Fatal(err)
			}
			if got := feed(tc.group, 7, testBase, tc.cs, stamp); got != string(want) {
				t.Fatalf("feed =\n%q\nwant\n%q", got, want)
			}
		})
	}
}

// memberIDs are the group of secret and its member name.
func (ts *testServer) memberIDs(t *testing.T, secret, name string) (groupID, memberID int64) {
	t.Helper()
	ctx := context.Background()
	g, err := ts.store.GroupBySecret(ctx, secret)
	if err != nil {
		t.Fatal(err)
	}
	ms, err := ts.store.Members(ctx, g.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range ms {
		if m.Name == name {
			return g.ID, m.ID
		}
	}
	t.Fatalf("no member %q", name)
	return 0, 0
}

// feedToken creates name's feed in the group of secret and returns its token.
func (ts *testServer) feedToken(t *testing.T, secret, name string) string {
	t.Helper()
	_, m := ts.memberIDs(t, secret, name)
	token, err := ts.store.SetFeedToken(context.Background(), secret, m)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

// memberFeed is name's feed token in the group of secret, "" if none.
func (ts *testServer) memberFeed(t *testing.T, secret, name string) string {
	t.Helper()
	g, id := ts.memberIDs(t, secret, name)
	m, err := ts.store.Member(context.Background(), g, id)
	if err != nil {
		t.Fatal(err)
	}
	return m.FeedToken
}

func feedPath(token string) string { return "/agenda/" + token + "/concerts.ics" }

func TestAgendaFeed(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	tom := ts.browser(t)
	tom.join(t, secret, "Tom")
	lea.postRedirect(t, g+"/concerts", concertValues("Zaz", "2026-07-01", "20:30", "Olympia", "https://tickets.example/z", "")) // 1
	lea.postRedirect(t, g+"/concerts", concertValues("Pomme", "2026-07-02", "", "Cigale", "", ""))                              // 2
	lea.postRedirect(t, g+"/concerts", concertValues("Tom seul", "2026-07-03", "", "V", "", ""))                                // 3
	for _, a := range []struct {
		b          *browser
		id, status string
	}{{lea, "1", "going"}, {lea, "2", "interested"}, {tom, "3", "going"}, {tom, "1", "going"}} {
		a.b.postRedirect(t, g+"/concerts/"+a.id+"/status", url.Values{"status": {a.status}, "back": {"list"}})
	}
	token := ts.feedToken(t, secret, "Léa")
	empty := ts.feedToken(t, secret, "Tom")
	tom.postRedirect(t, g+"/concerts/3/delete", nil)
	tom.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {""}, "back": {"list"}})

	// A calendar provider fetches it: no cookie.
	resp, body := ts.get(t, feedPath(token))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	for k, want := range map[string]string{
		"Content-Type":        "text/calendar; charset=utf-8",
		"Content-Disposition": `inline; filename="concerts.ics"`,
		"Cache-Control":       "private, no-store",
		"X-Robots-Tag":        "noindex",
		"ETag":                "",
	} {
		if got := resp.Header.Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	assertOrder(t, body, "X-WR-CALNAME:Sorties · g\r\n", "SUMMARY:Zaz\r\n", "SUMMARY:Peut-être · Pomme\r\n", "TRANSP:TRANSPARENT\r\n")
	// Each event links its public page, which shows the concert, never the group.
	assertContains(t, body, "URL:http://example.test"+ts.concertURL(t, secret, 1)+"\r\n", "URL:http://example.test"+ts.concertURL(t, secret, 2)+"\r\n")
	// Nothing opens the group or names its members.
	assertLacks(t, body, secret, "/g/", "Tom", "Léa")

	resp, body = ts.get(t, feedPath(empty))
	if resp.StatusCode != http.StatusOK || strings.Contains(body, "BEGIN:VEVENT") {
		t.Errorf("empty feed: status = %d, body:\n%s", resp.StatusCode, body)
	}

	rotated := ts.feedToken(t, secret, "Léa")
	for _, path := range []string{feedPath(token), feedPath("unknown"), "/agenda/" + rotated + "/autre.ics"} {
		resp, body := ts.get(t, path)
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("GET %s: status = %d, want 404", path, resp.StatusCode)
		}
		// The 404 of any unknown path: it names no group.
		assertContains(t, body, "Page introuvable")
		assertLacks(t, body, ">g<")
	}
	if resp, _ := ts.get(t, feedPath(rotated)); resp.StatusCode != http.StatusOK {
		t.Errorf("new token: status = %d", resp.StatusCode)
	}

	logs := ts.logs.String()
	assertContains(t, logs, `route="GET /agenda/{token}/concerts.ics"`)
	assertLacks(t, logs, token, rotated, empty)
}

// TestAgendaFeedStoreFailure: a failure logs the error, never the token.
func TestAgendaFeedStoreFailure(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	_, secret := ts.member(t, "Léa")
	token := ts.feedToken(t, secret, "Léa")
	if err := ts.store.Close(); err != nil {
		t.Fatal(err)
	}
	if resp, _ := ts.get(t, feedPath(token)); resp.StatusCode != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", resp.StatusCode)
	}
	logs := ts.logs.String()
	assertContains(t, logs, "internal error", `route="GET /agenda/{token}/concerts.ics"`)
	assertLacks(t, logs, token)
}

// joinInsecure is join for a test server whose base URL is https: its jar would never send the
// Secure cookie back to the plain http test server.
func (b *browser) joinInsecure(t *testing.T, secret, name string) {
	t.Helper()
	resp, _ := b.post(t, "/g/"+secret+"/me", url.Values{"name": {name}})
	u, err := url.Parse(b.ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	cs := resp.Cookies()
	for _, c := range cs {
		c.Secure = false
	}
	b.client.Jar.SetCookies(u, cs)
}

func TestAgendaSection(t *testing.T) {
	t.Parallel()
	ts := newTestServerWith(t, Config{BaseURL: "https://concerts.example"})
	secret := ts.newGroup(t, "Potes")
	g := "/g/" + secret
	lea, tom := ts.browser(t), ts.browser(t)
	lea.joinInsecure(t, secret, "Léa")
	tom.joinInsecure(t, secret, "Tom")

	// Off: what it brings, then one button.
	_, body := lea.get(t, g+"/settings")
	_, section, _ := strings.Cut(body, `<section class="panel" aria-labelledby="agenda">`)
	assertContains(t, section, `<h2 id="agenda" tabindex="-1">Mon agenda</h2>`,
		`<p id="agenda-what">Les sorties où tu vas, et celles qui t'intéressent marquées`,
		`<form method="post" action="`+g+`/agenda"><button class="button" aria-describedby="agenda-what">Mettre mes sorties dans mon agenda</button></form>`)
	assertLacks(t, section, "/agenda/", "Nouvelle adresse")

	// Without a chosen name, requireMe's answer: back to the invitation.
	if resp, _ := ts.browser(t).post(t, g+"/agenda", nil); location(t, resp) != g {
		t.Errorf("without a name: Location = %q", resp.Header.Get("Location"))
	}

	// The first address replaces none: no « Nouvelle adresse créée. ».
	resp, _ := lea.post(t, g+"/agenda", nil)
	if got := location(t, resp); got != g+"/settings#agenda" {
		t.Errorf("first address: Location = %q", got)
	}
	token := ts.memberFeed(t, secret, "Léa")
	feed := "https://concerts.example/agenda/" + token + "/concerts.ics"
	_, body = lea.get(t, g+"/settings")
	_, section, _ = strings.Cut(body, `aria-labelledby="agenda">`)
	assertLacks(t, body, "Nouvelle adresse créée")
	assertContains(t, section, `href="https://www.google.com/calendar/render?cid=webcal%3A%2F%2Fconcerts.example%2Fagenda%2F`+token+`%2Fconcerts.ics"`,
		`Ajouter à Google Agenda`, "synchronisation de «", "Sorties · Potes",
		`<a class="button secondary" href="webcal://concerts.example/agenda/`+token+`/concerts.ics">iPhone, Mac</a>`,
		`<input id="agenda-url" value="`+feed+`" readonly aria-describedby="agenda-url-hint">`,
		`data-copy="agenda-url" hidden>Copier l'adresse</button>`, `<span id="agenda-url-status" role="status"></span>`,
		"L'ancienne adresse ne marchera plus", "supprime l'ancien agenda et abonne-toi de nouveau.",
		`aria-describedby="agenda-rotate">Nouvelle adresse</button>`)
	assertContains(t, body, `<script src="/static/share.`)

	tom.post(t, g+"/agenda", nil)
	tomFeed := feedPath(ts.memberFeed(t, secret, "Tom"))

	// « Nouvelle adresse »: its banner, only right after the redirect; the old one stops, the new one works,
	// others' feeds are untouched.
	resp, _ = lea.post(t, g+"/agenda", nil)
	if got := location(t, resp); got != g+"/settings?agenda=new#agenda" {
		t.Errorf("new address: Location = %q", got)
	}
	_, body = lea.get(t, g+"/settings?agenda=new")
	_, section, _ = strings.Cut(body, `aria-labelledby="agenda">`)
	assertContains(t, body, "<title>Nouvelle adresse créée – ")
	assertContains(t, section, `<div class="banner" role="status"><p>Nouvelle adresse créée.</p></div>`)
	_, body = lea.get(t, g+"/settings")
	assertLacks(t, body, "Nouvelle adresse créée")
	rotated := ts.memberFeed(t, secret, "Léa")
	if rotated == token || rotated == "" {
		t.Fatalf("rotated token %q, was %q", rotated, token)
	}
	for path, want := range map[string]int{feedPath(token): http.StatusNotFound, feedPath(rotated): http.StatusOK, tomFeed: http.StatusOK} {
		if resp, _ := ts.get(t, path); resp.StatusCode != want {
			t.Errorf("GET %s: status = %d, want %d", path, resp.StatusCode, want)
		}
	}
}

// TestAgendaSectionHTTP: Google subscribes to https feeds only.
func TestAgendaSectionHTTP(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	_, body := b.postRedirect(t, "/g/"+secret+"/agenda", nil)
	token := ts.memberFeed(t, secret, "Léa")
	assertContains(t, body, `href="webcal://example.test/agenda/`+token+`/concerts.ics"`, `value="http://example.test/agenda/`+token+`/concerts.ics"`)
	assertLacks(t, body, "google.com", "Google Agenda", "synchronisation")
}
