package web

import (
	"net/http"
	"net/url"
	"regexp"
	"testing"
)

// TestViewPicker: a view opened without identity shows the picker, which returns to that view.
func TestViewPicker(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	secret := ts.newGroup(t, "g")
	g := "/g/" + secret
	for _, view := range []string{"/mine", "/listings"} {
		t.Run(view, func(t *testing.T) {
			t.Parallel()
			b := ts.browser(t)
			resp, body := b.get(t, g+view+"?genre=rock&new=1")
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want 200", resp.StatusCode)
			}
			assertContains(t, body, `<input type="hidden" name="next" value="`+view+`">`)
			if resp, _ := b.post(t, g+"/me", url.Values{"name": {"Léa" + view}, "next": {view}}); location(t, resp) != g+view {
				t.Errorf("after joining: to %s, want %s", resp.Header.Get("Location"), g+view)
			}
		})
	}
	if resp, _ := ts.get(t, "/g/"+NewSecret()+"/listings"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown secret: %d, want 404", resp.StatusCode)
	}
}

// oldURL is a link, form target or form field the app no longer builds (ADR 0016); the push
// settings' value="affiche" is a kind, not matched.
var oldURL = regexp.MustCompile(`(?:href|action|data-hx-[a-z-]+)="[^"]*(?:affiche=|mine=|salle=|nouveau=)|name="salle"|name="back" value="affiche"`)

var oldQuery = regexp.MustCompile(`affiche=|mine=|salle=|nouveau=`)

// TestNoOldURLs: every view, and every redirect an answer leads to, uses the English URLs.
func TestNoOldURLs(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := afficheGroup(t, ts)
	g := "/g/" + secret
	b.postRedirect(t, g+"/concerts/2/status", url.Values{"status": {"going"}, "back": {"listings"}})
	check := func(what, s string, re *regexp.Regexp) {
		t.Helper()
		if m := re.FindString(s); m != "" {
			t.Errorf("%s holds an old URL: %s", what, m)
		}
	}
	for _, path := range []string{g, g + "?past=all", g + "/mine", g + "/mine?past=all",
		g + "/listings?venue=salle-a&new=1&genre=autres", g + "/listings?venue=salle-b", g + "/news"} {
		_, body := b.get(t, path)
		check(path, body, oldURL)
	}
	_, body := b.follow(t, g+"/concerts/5")
	check("concert page", body, oldURL)

	req := b.postRequest(t, g+"/concerts/3/status", url.Values{"status": {"interested"}, "back": {"listings"}, "venue": {"salle-a"}})
	req.Header.Set("HX-Request", "true")
	_, body = b.do(t, req)
	check("status fragment", body, oldURL)

	// Answers without JS: back to each view, or following an import out of the list.
	for _, tc := range []struct{ id, status, back string }{
		{"3", "going", "listings"}, {"3", "interested", "mine"}, {"2", "", "mine"}, {"3", "", "list"},
	} {
		form := url.Values{"status": {tc.status}, "back": {tc.back}, "venue": {"salle-a"}, "genre": {"rock"}}
		resp, _ := b.post(t, g+"/concerts/"+tc.id+"/status", form)
		if resp.StatusCode != http.StatusSeeOther {
			t.Fatalf("%s from %s: status = %d, want 303", tc.id, tc.back, resp.StatusCode)
		}
		check("Location of "+tc.id+" from "+tc.back, resp.Header.Get("Location"), oldQuery)
	}
}
