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
			if resp, _ := b.post(t, g+"/me", url.Values{"name": {"Léa" + view}, "next": {view}}); location(t, resp) != g+view+"?account=new" {
				t.Errorf("after joining: to %s, want %s", resp.Header.Get("Location"), g+view+"?account=new")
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
	_, body := b.follow(t, g+"/concerts/5") // an import nobody answered: its back link is « À l'affiche »
	check("concert page", body, oldURL)
	assertContains(t, body, `href="`+g+`/listings#c5"`)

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

// TestOldViewURLs: the views' former query flags answer a revalidated 301 to their paths, every
// other parameter kept.
func TestOldViewURLs(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	for _, tc := range []struct {
		name, method, path string
		anonymous          bool
		status             int
		want               string // Location
	}{
		{"mine", "GET", g + "?mine=1", false, 301, g + "/mine"},
		{"mine, filters kept", "GET", g + "?mine=1&past=all&genre=rock", false, 301, g + "/mine?genre=rock&past=all"},
		{"affiche", "GET", g + "?affiche=1", false, 301, g + "/listings"},
		{"venue and genre", "GET", g + "?affiche=1&salle=mc2&genre=jazz", false, 301, g + "/listings?genre=jazz&venue=mc2"},
		{"empty venue dropped", "GET", g + "?affiche=1&salle=", false, 301, g + "/listings"},
		{"nouveau", "GET", g + "?affiche=1&nouveau=1", false, 301, g + "/listings?new=1"},
		{"affiche wins over mine", "GET", g + "?affiche=1&mine=1", false, 301, g + "/listings"},
		{"affiche=0", "GET", g + "?affiche=0&mine=1", false, 301, g + "/mine"},
		{"past kept, ignored by listings", "GET", g + "?affiche=1&past=all", false, 301, g + "/listings?past=all"},
		{"banners kept", "GET", g + "?affiche=1&added=2&restored=3&deleted=4", false, 301, g + "/listings?added=2&deleted=4&restored=3"},
		{"mine=0: the list", "GET", g + "?mine=0", false, 200, ""},
		{"without identity", "GET", g + "?affiche=1", true, 301, g + "/listings"},
		{"unknown secret", "GET", "/g/" + NewSecret() + "?affiche=1", false, 404, ""},
		{"HEAD", "HEAD", g + "?mine=1", false, 301, g + "/mine"},
		{"new path: no loop", "GET", g + "/listings?affiche=1&mine=1", false, 200, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			who := b
			if tc.anonymous {
				who = ts.browser(t)
			}
			req, err := http.NewRequest(tc.method, ts.URL+tc.path, nil)
			if err != nil {
				t.Fatal(err)
			}
			resp, _ := who.do(t, req)
			if resp.StatusCode != tc.status || resp.Header.Get("Location") != tc.want {
				t.Fatalf("%d to %q, want %d to %q", resp.StatusCode, resp.Header.Get("Location"), tc.status, tc.want)
			}
			if tc.status == 301 && resp.Header.Get("Cache-Control") != "private, no-cache" {
				t.Errorf("Cache-Control = %q, want private, no-cache", resp.Header.Get("Cache-Control"))
			}
		})
	}
}

// TestOldAnswerFields: a card of an open tab still posts back=affiche and salle.
func TestOldAnswerFields(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := afficheGroup(t, ts)
	g := "/g/" + secret
	for _, form := range []url.Values{
		{"status": {"going"}, "back": {"affiche"}, "salle": {"mc2"}},
		{"status": {"interested"}, "back": {"listings"}, "venue": {"mc2"}},
	} {
		if resp, _ := b.post(t, g+"/concerts/2/status", form); location(t, resp) != g+"/listings?venue=mc2#c2" {
			t.Errorf("%v: to %s, want %s", form, resp.Header.Get("Location"), g+"/listings?venue=mc2#c2")
		}
	}
	req := b.postRequest(t, g+"/concerts/3/status", url.Values{"status": {"going"}, "back": {"affiche"}, "salle": {"salle-a"}})
	req.Header.Set("HX-Request", "true")
	_, body := b.do(t, req)
	assertContains(t, body, `<input type="hidden" name="back" value="listings">`, `<input type="hidden" name="venue" value="salle-a">`)
}
