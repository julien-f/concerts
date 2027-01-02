package web

import (
	"context"
	"database/sql"
	"net/http"
	"net/url"
	"regexp"
	"testing"
	"time"

	"concerts/internal/store"
)

// TestEndTip: a tip's buttons lead to its feature, or back to the view; an unknown tip is refused.
func TestEndTip(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	for _, tc := range []struct {
		tip  string
		form url.Values
		htmx bool
		want string // the 303's target, "" for none
		code int
	}{
		{"agenda", url.Values{"back": {"mine"}}, false, g + "/settings#agenda", http.StatusSeeOther},
		{"add", url.Values{"back": {"mine"}, "genre": {"rock"}, "close": {"1"}}, false, g + "/mine?genre=rock", http.StatusSeeOther},
		{"answer", url.Values{"back": {"list"}, "close": {"1"}}, true, "", http.StatusOK},
		{"install", nil, false, "", http.StatusNotFound},
	} {
		req := lea.postRequest(t, g+"/tips/"+tc.tip, tc.form)
		if tc.htmx {
			req.Header.Set("HX-Request", "true")
		}
		resp, body := lea.do(t, req)
		if resp.StatusCode != tc.code || resp.Header.Get("Location") != tc.want || tc.htmx && body != "" {
			t.Errorf("%s: %d to %q, want %d to %q", tc.tip, resp.StatusCode, resp.Header.Get("Location"), tc.code, tc.want)
		}
	}

	// Closed by the post: no other that day.
	ctx, id, offered := context.Background(), ts.device(t, lea).AccountID, []store.Tip{{Key: "listings", Due: true}, {Key: "agenda", Due: true}}
	for _, want := range []string{"listings", ""} {
		if got, err := ts.store.NextTip(ctx, id, 1, "2026-06-01", offered); err != nil || got != want {
			t.Errorf("tip %q, %v, want %q", got, err, want)
		}
		lea.post(t, g+"/tips/listings", url.Values{"close": {"1"}})
	}
}

var tipForm = regexp.MustCompile(`<form class="banner" method="post" action="/g/[^/]+/tips/([a-z]+)">`)

// TestTipChoice: one tip at most atop the list, from what the member did, never with a banner or the ask.
func TestTipChoice(t *testing.T) {
	t.Parallel()
	// Group 1 follows a venue, group 2 does not; Léa (member 1) is in both, on June 2nd. Outings 1 to 3 are Tom's, to come,
	// 4 is an import, 5 is past, 6 is group 2's.
	const going = "INSERT INTO statuses (member_id, status, concert_id) VALUES (1, 'going', "
	const one, two, three = going + "1)", going + "2)", going + "3)"
	const announced, other = going + "4)", "INSERT INTO statuses (member_id, status, concert_id) VALUES (3, 'going', 6)"
	const added = "UPDATE concerts SET created_by = 1 WHERE id = 5"
	const feed = "UPDATE members SET feed_token = 'x' WHERE id = 1"
	for _, tc := range []struct {
		name  string
		setup []string
		path  string
		want  string
	}{
		{"answer", nil, "", "answer"},
		{"no answer, on the empty « Mes sorties »", nil, "/mine", ""},
		{"no answer, on « À l'affiche »", nil, "/listings", ""},
		{"no answer, the first day", []string{"UPDATE accounts SET created_at = '2026-06-02T08:00:00Z'"}, "", ""},
		{"no answer, those to come cancelled", []string{"UPDATE concerts SET notice = 'cancelled'"}, "", ""},
		{"listings", []string{one}, "", "listings"},
		{"listings, on « Mes sorties »", []string{one}, "/mine", "listings"},
		{"an announced one answered", []string{one, announced}, "", "agenda"},
		{"one in each group", []string{announced, other}, "", ""},
		{"one of the two cancelled", []string{one, announced, "UPDATE concerts SET notice = 'cancelled' WHERE id = 4"}, "", ""},
		{"add", []string{one, two, announced, feed}, "", "add"},
		{"everything used", []string{one, two, three, announced, feed, added}, "", ""},
		{"answered in the other group only", []string{other}, "", ""},
		{"the welcome wins", nil, "?" + welcomeQuery, ""},
		{"an answered message wins", []string{`INSERT INTO feedback (account_id, group_id, kind, body, created_at, state, answered_at)
			VALUES (1, 1, 'bug', 'x', '2026-06-01T20:00:00Z', 'done', '2026-06-01T21:00:00Z')`}, "", ""},
		{"an outing added wins", nil, "?added=1", ""},
		{"an outing restored wins", nil, "?restored=1", ""},
		{"an outing deleted wins", []string{"UPDATE concerts SET deleted_at = '2026-06-02T08:00:00Z' WHERE id = 3"}, "?deleted=3", ""},
		{"the ask wins", []string{going + "5)"}, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ts := newTestServer(t)
			lea, secret := ts.member(t, "Léa")
			ts.addMember(t, secret, "Tom")
			lea.join(t, ts.newGroup(t, "other"), "Léa")
			ts.exec(t, `INSERT INTO concerts (id, group_id, token, artist, date, venue, created_by, source, source_id, created_at) VALUES
				(1, 1, 'a', 'A', '2026-07-01', 'V', 2, NULL, NULL, '2026-06-01T20:00:00Z'), (2, 1, 'b', 'B', '2026-07-02', 'V', 2, NULL, NULL, '2026-06-01T20:00:00Z'),
				(3, 1, 'c', 'C', '2026-07-03', 'V', 2, NULL, NULL, '2026-06-01T20:00:00Z'), (4, 1, 'd', 'D', '2026-07-04', 'V', NULL, 'v', 'd', '2026-06-01T20:00:00Z'),
				(5, 1, 'e', 'E', '2026-06-01', 'V', 2, NULL, NULL, '2026-06-01T20:00:00Z'), (6, 2, 'f', 'F', '2026-07-05', 'V', NULL, NULL, NULL, '2026-06-01T20:00:00Z')`)
			for _, q := range tc.setup {
				ts.exec(t, q)
			}
			ts.clock.Advance(24 * time.Hour)
			_, body := lea.get(t, "/g/"+secret+tc.path)
			got := ""
			if m := tipForm.FindAllStringSubmatch(body, -1); len(m) == 1 {
				got = m[0][1]
			} else if len(m) > 1 {
				t.Errorf("%d tips at once", len(m))
			}
			if got != tc.want {
				t.Errorf("tip %q, want %q", got, tc.want)
			}
		})
	}
}

// tipEnd is how and when the tip ended, "" while it may show again.
func (ts *testServer) tipEnd(t *testing.T, tip string) string {
	t.Helper()
	db, err := sql.Open("sqlite", ts.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var end string
	if err := db.QueryRow("SELECT coalesce(outcome || ' ' || ended_on, '') FROM tips WHERE tip = ?", tip).Scan(&end); err != nil {
		t.Fatal(err)
	}
	return end
}

// TestTipTwoGroups: a tip about the group viewed shows by what the member did there, and ends as used only from the
// group it was first shown in.
func TestTipTwoGroups(t *testing.T) {
	t.Parallel()
	const answer = "INSERT INTO statuses (status, member_id, concert_id) VALUES "
	for tip, tc := range map[string]struct{ setup, useB, useA string }{
		"listings": {answer + "('going', 1, 1), ('going', 2, 4)", answer + "('interested', 2, 6)", answer + "('going', 1, 3)"},
		"agenda": {answer + "('going', 1, 1), ('going', 1, 2), ('interested', 1, 3), ('going', 2, 4), ('going', 2, 5), ('interested', 2, 6)",
			"UPDATE members SET feed_token = 'b' WHERE id = 2", "UPDATE members SET feed_token = 'a' WHERE id = 1"},
	} {
		t.Run(tip, func(t *testing.T) {
			t.Parallel()
			ts := newTestServer(t)
			lea, a := ts.member(t, "Léa")
			b := ts.newGroup(t, "b")
			lea.join(t, b, "Léa")
			ts.exec(t, `INSERT INTO concerts (id, group_id, token, artist, date, venue, created_by, source, source_id, created_at) VALUES
				(1, 1, 'a', 'A', '2026-07-01', 'V', 1, NULL, NULL, '2026-06-01T20:00:00Z'), (2, 1, 'b', 'B', '2026-07-02', 'V', 1, NULL, NULL, '2026-06-01T20:00:00Z'),
				(3, 1, 'c', 'C', '2026-07-03', 'V', NULL, 'v', 'c', '2026-06-01T20:00:00Z'), (4, 2, 'd', 'D', '2026-07-01', 'V', 2, NULL, NULL, '2026-06-01T20:00:00Z'),
				(5, 2, 'e', 'E', '2026-07-02', 'V', 2, NULL, NULL, '2026-06-01T20:00:00Z'), (6, 2, 'f', 'F', '2026-07-03', 'V', NULL, 'v', 'f', '2026-06-01T20:00:00Z')`)
			ts.exec(t, tc.setup)
			ts.exec(t, tc.useB)
			visit := func(secret, want string) {
				t.Helper()
				_, body := lea.get(t, "/g/"+secret)
				got := ""
				if m := tipForm.FindStringSubmatch(body); m != nil {
					got = m[1]
				}
				if got != want {
					t.Errorf("tip %q, want %q", got, want)
				}
			}
			visit(a, tip)
			visit(b, "")
			visit(a, tip)
			ts.exec(t, tc.useA)
			visit(b, "")
			visit(a, "")
			if got := ts.tipEnd(t, tip); got != "used 2026-06-01" {
				t.Errorf("ended %q, want used", got)
			}
		})
	}
}

// TestTipShown: a GET alone counts as showing a tip, whose form keeps the view's genre; « Fermer » ends it for the day.
func TestTipShown(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	c := validConcert()
	c.Set("genre", "Rock")
	lea.postRedirect(t, g+"/concerts", c)
	ts.clock.Advance(24 * time.Hour)
	head, err := http.NewRequest(http.MethodHead, ts.URL+g, nil)
	if err != nil {
		t.Fatal(err)
	}
	lea.do(t, head)
	id := ts.device(t, lea).AccountID
	if err := ts.store.EndTip(context.Background(), id, "answer", store.TipClosed, "2026-06-01"); err != nil {
		t.Fatal(err)
	}
	// Ended had the HEAD stored it: it would not show.
	_, body := lea.get(t, g+"?genre=rock")
	assertContains(t, body, `action="`+g+`/tips/answer"`, `<input type="hidden" name="back" value="list">`, `Fermer<span class="visually-hidden"> l'astuce</span>`)
	assertContains(t, tipPart(body), `<input type="hidden" name="genre" value="rock">`)
	_, body = lea.postRedirect(t, g+"/tips/answer", url.Values{"back": {"list"}, "genre": {"rock"}, "close": {"1"}})
	if tipForm.MatchString(body) {
		t.Error("the tip is back once closed")
	}
}

// tipPart is the page's tip, "" for none.
func tipPart(body string) string {
	return regexp.MustCompile(`(?s)<form class="banner".*?</form>`).FindString(body)
}
