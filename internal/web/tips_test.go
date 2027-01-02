package web

import (
	"context"
	"net/http"
	"net/url"
	"testing"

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
		if got, err := ts.store.NextTip(ctx, id, "2026-06-01", offered); err != nil || got != want {
			t.Errorf("tip %q, %v, want %q", got, err, want)
		}
		lea.post(t, g+"/tips/listings", url.Values{"close": {"1"}})
	}
}
