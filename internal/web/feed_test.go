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
			{Concert: store.Concert{ID: 3, Artist: "Zaz", Date: "2027-03-12", Time: "20:30", Venue: "L’Olympia",
				Address: "28 bd des Capucines; Paris", TicketURL: "https://tickets.example/zaz?a=1&b=2"}, Status: store.Going},
			{Concert: store.Concert{ID: 5, Artist: "Pomme", Date: "2027-07-04", Time: "21:00", Venue: "La Cigale"}, Status: store.Interested},
			{Concert: store.Concert{ID: 4, Artist: "Les Négresses Vertes 🎸", Date: "2027-12-31", Venue: "Plein air"}, Status: store.Interested},
			{Concert: store.Concert{ID: 6, Artist: "Orchestre national de Lille, Chœur régional; « Requiem » de Fauré", Date: "2028-01-15",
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
			if got := feed(tc.group, 7, tc.cs, stamp); got != string(want) {
				t.Fatalf("feed =\n%q\nwant\n%q", got, want)
			}
		})
	}
}

// feedToken creates name's feed in the group of secret and returns its path.
func (ts *testServer) feedToken(t *testing.T, secret, name string) string {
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
			token, err := ts.store.SetFeedToken(ctx, g.ID, m.ID)
			if err != nil {
				t.Fatal(err)
			}
			return token
		}
	}
	t.Fatalf("no member %q", name)
	return ""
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
	assertOrder(t, body, "X-WR-CALNAME:Concerts · g\r\n", "SUMMARY:Zaz\r\n", "SUMMARY:Peut-être · Pomme\r\n", "TRANSP:TRANSPARENT\r\n")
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
