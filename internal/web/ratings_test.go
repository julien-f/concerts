package web

import (
	"html"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// who is a status block line as rendered: a narrow no-break space before the colon.
func who(label, names string) string {
	return label + string(rune(0x202f)) + ": " + names
}

// ratingGroup creates, as Léa, concert 1 dated yesterday (the test server's today is 2026-06-01)
// and concert 2 upcoming; Léa answers « J'y vais » to both.
func ratingGroup(t *testing.T, ts *testServer) (*browser, string) {
	t.Helper()
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	lea.postRedirect(t, g+"/concerts", concertValues("A", "2026-05-31", "", "V", "", ""))
	lea.postRedirect(t, g+"/concerts", validConcert())
	for _, id := range []string{"1", "2"} {
		lea.postRedirect(t, g+"/concerts/"+id+"/status", url.Values{"status": {"going"}})
	}
	return lea, secret
}

func TestRatingWithoutJS(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ratingGroup(t, ts)
	g := "/g/" + secret

	for _, tt := range []struct{ back, want string }{
		{"list", g + "?past=all#c1"},
		{"", g + "?past=all#c1"},
		{"affiche", g + "?past=all#c1"},
		{"mine", g + "?mine=1&past=all#c1"},
		{"concert", g + "/concerts/1"},
	} {
		resp, _ := lea.post(t, g+"/concerts/1/rating", url.Values{"rating": {"liked"}, "back": {tt.back}})
		if got := location(t, resp); resp.StatusCode != http.StatusSeeOther || got != tt.want {
			t.Errorf("back=%q: %d %q, want 303 %q", tt.back, resp.StatusCode, got, tt.want)
		}
	}
	_, body := lea.get(t, g+"?past=all")
	assertContains(t, body, who("A aimé", "toi"), `id="c1-liked" name="rating" value="" aria-pressed="true"`,
		`id="c1-hated" name="rating" value="hated" aria-pressed="false"`, `aria-label="Mon avis sur A"`)

	// The pressed button clears the rating; Léa still went.
	_, body = lea.postRedirect(t, g+"/concerts/1/rating", url.Values{"rating": {""}, "back": {"concert"}})
	assertContains(t, body, "<h1>A</h1>", who("Y était", "toi"), `id="c1-liked" name="rating" value="liked" aria-pressed="false"`)
	assertLacks(t, body, "A aimé")
}

func TestRatingWithHTMX(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ratingGroup(t, ts)
	g := "/g/" + secret

	req := lea.postRequest(t, g+"/concerts/1/rating", url.Values{"rating": {"hated"}, "back": {"list"}})
	req.Header.Set("HX-Request", "true")
	resp, body := lea.do(t, req)
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(body, `<div class="statuses">`) {
		t.Fatalf("want the status block, got %d:\n%s", resp.StatusCode, body)
	}
	assertContains(t, body, `action="`+g+`/concerts/1/rating" class="mine rating"`, `data-hx-post="`+g+`/concerts/1/rating"`,
		`name="back" value="list"`, `id="c1-hated" name="rating" value="" aria-pressed="true"`,
		`<use href="#i-hated"/></svg>`+who("A détesté", "toi"))
	assertLacks(t, body, "answer-status", "autofocus")

	// Stale tabs. htmx swaps no 4xx, so a refusal comes as the fresh block with the reason,
	// focused: the pressed rating button is gone either way.
	refused := func() string {
		t.Helper()
		req := lea.postRequest(t, g+"/concerts/1/rating", url.Values{"rating": {"liked"}, "back": {"list"}})
		req.Header.Set("HX-Request", "true")
		resp, body := lea.do(t, req)
		if resp.StatusCode != http.StatusOK || !strings.HasPrefix(body, `<div class="statuses">`) {
			t.Fatalf("refused: want the status block, got %d:\n%s", resp.StatusCode, body)
		}
		assertContains(t, body, `<p class="note" tabindex="-1" autofocus>`+html.EscapeString(notRateable)+`</p>`)
		assertLacks(t, body, `name="rating"`, "détesté")
		return body
	}
	// Léa switched to « Ça m'intéresse » since: a past concert, only « J'y étais » left.
	lea.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {"interested"}})
	body = refused()
	assertContains(t, body, who("Intéresse", "toi"), `id="c1-going" name="status" value="going" aria-pressed="false"`)
	assertLacks(t, body, `class="mine rating`, "Y était")
	// The concert moved to the future since: status buttons, no rating.
	lea.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {"going"}})
	ts.exec(t, "UPDATE concerts SET date = '2026-06-10' WHERE id = 1")
	body = refused()
	assertContains(t, body, who("Y va", "toi"), `name="status"`)
}

func TestRatingRejected(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ratingGroup(t, ts)
	g := "/g/" + secret
	marc := ts.browser(t)
	marc.join(t, secret, "Marc")
	marc.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {"interested"}})
	sam := ts.browser(t)
	sam.join(t, secret, "Sam")
	lea.postRedirect(t, g+"/concerts", concertValues("Today", "2026-06-01", "", "V", "", "")) // 3
	lea.postRedirect(t, g+"/concerts/3/status", url.Values{"status": {"going"}})
	lea.postRedirect(t, g+"/concerts", concertValues("Gone", "2026-05-30", "", "V", "", "")) // 4
	lea.postRedirect(t, g+"/concerts/4/status", url.Values{"status": {"going"}})
	lea.postRedirect(t, g+"/concerts/4/delete", nil)
	intruder, other := ts.member(t, "Intrus")

	for _, tt := range []struct {
		name   string
		b      *browser
		path   string
		rating string
		want   int
	}{
		{"unknown rating", lea, g + "/concerts/1/rating", "king", http.StatusBadRequest},
		{"upcoming", lea, g + "/concerts/2/rating", "liked", http.StatusUnprocessableEntity},
		{"today", lea, g + "/concerts/3/rating", "liked", http.StatusUnprocessableEntity},
		{"interested", marc, g + "/concerts/1/rating", "liked", http.StatusUnprocessableEntity},
		{"no answer", sam, g + "/concerts/1/rating", "liked", http.StatusUnprocessableEntity},
		{"deleted concert", lea, g + "/concerts/4/rating", "liked", http.StatusNotFound},
		{"unknown concert", lea, g + "/concerts/9/rating", "liked", http.StatusNotFound},
		{"other group's concert", intruder, "/g/" + other + "/concerts/1/rating", "liked", http.StatusNotFound},
		{"anonymous", ts.browser(t), g + "/concerts/1/rating", "liked", http.StatusSeeOther},
	} {
		t.Run(tt.name, func(t *testing.T) {
			resp, body := tt.b.post(t, tt.path, url.Values{"rating": {tt.rating}})
			if resp.StatusCode != tt.want {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tt.want)
			}
			if tt.want == http.StatusUnprocessableEntity {
				assertContains(t, body, "il faut avoir répondu")
			}
			if got := resp.Header.Get("Location"); tt.want == http.StatusSeeOther && got != g {
				t.Errorf("Location = %q, want the picker %q", got, g)
			}
		})
	}

	req := lea.postRequest(t, g+"/concerts/1/rating", url.Values{"rating": {"liked"}})
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	if resp, _ := lea.do(t, req); resp.StatusCode != http.StatusForbidden {
		t.Errorf("cross-site: status = %d, want 403", resp.StatusCode)
	}
	if _, body := lea.get(t, g+"?past=all"); strings.Contains(body, "aimé :") || strings.Contains(body, "A aimé") {
		t.Errorf("a rejected rating was recorded")
	}
}

// TestRatingBlock checks who sees which buttons and how lines read, on the list and the concert page.
func TestRatingBlock(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ratingGroup(t, ts)
	g := "/g/" + secret
	marc := ts.browser(t)
	marc.join(t, secret, "Marc")
	marc.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {"interested"}})
	marc.postRedirect(t, g+"/concerts/2/status", url.Values{"status": {"interested"}})

	// A going member gets « J'y étais » and rating buttons on the past card and page; upcoming
	// keeps status buttons.
	_, body := lea.get(t, g+"?past=all")
	assertContains(t, body, `id="c1-going"`, `id="c1-loved"`, `id="c1-liked"`, `id="c1-disliked"`, `id="c1-hated"`, `id="c2-going"`, `id="c2-interested"`)
	assertLacks(t, body, `id="c1-interested"`, `id="c2-liked"`)
	_, body = lea.follow(t, g+"/concerts/1")
	assertContains(t, body, `id="c1-loved"`, "J&#39;ai adoré", "J&#39;ai détesté")
	// Neither an interested member (who still gets « J'y étais ») nor a visitor without identity can rate.
	_, body = marc.get(t, g+"?past=all")
	assertContains(t, body, `id="c1-going" name="status" value="going"`)
	assertLacks(t, body, `name="rating"`)
	_, body = marc.follow(t, g+"/concerts/1")
	assertLacks(t, body, `name="rating"`)
	_, body = ts.browser(t).follow(t, g+"/concerts/1")
	assertLacks(t, body, `name="rating"`)

	// Lines on a past concert: ratings first, in button order, count-aware; then the unrated
	// « Y était », then « Intéresse »; ratings with their icon, the others with discs.
	members := map[string]*browser{}
	for _, n := range []string{"Zoé", "Yan", "Xavier", "Will", "Vera", "Ugo"} {
		b := ts.browser(t)
		members[n] = b
		b.join(t, secret, n)
		b.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {"going"}})
		if rating := map[string]string{"Zoé": "liked", "Yan": "disliked", "Xavier": "disliked", "Will": "hated", "Ugo": "loved"}[n]; rating != "" {
			b.postRedirect(t, g+"/concerts/1/rating", url.Values{"rating": {rating}})
		}
	}
	lea.postRedirect(t, g+"/concerts/1/rating", url.Values{"rating": {"liked"}})
	_, body = marc.follow(t, g+"/concerts/1")
	want := []string{
		`<use href="#i-loved"/></svg>` + who("A adoré", "Ugo"),
		`<use href="#i-liked"/></svg>` + who("Ont aimé", "Léa, Zoé"),
		`<use href="#i-disliked"/></svg>` + who("N&#39;ont pas aimé", "Xavier, Yan"),
		`<use href="#i-hated"/></svg>` + who("A détesté", "Will"),
		`</span></span>` + who("Y était", "Vera"), // discs, not an icon
		`</span></span>` + who("Intéresse", "toi"),
	}
	last := -1
	for _, w := range want {
		i := strings.Index(body, w)
		if i <= last {
			t.Fatalf("line %q missing or out of order:\n%s", w, body)
		}
		last = i
	}

	// One rater per line, everyone rated: singular labels, no « Y était » line.
	for _, b := range []*browser{lea, marc, members["Xavier"], members["Will"], members["Vera"], members["Ugo"]} {
		b.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {""}})
	}
	_, body = marc.follow(t, g+"/concerts/1")
	assertContains(t, body, who("A aimé", "Zoé"), who("N&#39;a pas aimé", "Yan"))
	assertLacks(t, body, "Y était", "Intéresse", "adoré", "détesté")

	// Moved to the future, the concert hides its ratings: raters are back under « Y vont ».
	ts.exec(t, "UPDATE concerts SET date = '2026-06-10' WHERE id = 1")
	_, body = marc.follow(t, g+"/concerts/1")
	assertContains(t, body, who("Y vont", "Yan, Zoé"))
	assertLacks(t, body, "aimé", `name="rating"`)
}

// TestRatingAsk: « Alors, A hier ? » atop « Notre liste » and « Mes sorties », for my newest
// unrated « J'y vais » of the last 3 days.
func TestRatingAsk(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ratingGroup(t, ts)
	g := "/g/" + secret
	ask := "Alors, A hier\u202f?"

	for _, tt := range []struct {
		path  string
		shown bool
		extra []string
	}{
		{g, true, nil},
		{g + "?mine=1", true, nil},
		{g + "?past=all", true, []string{`id="c1-liked"`}}, // the past card's own buttons, apart
		{g + "?affiche=1", false, nil},
	} {
		_, body := lea.get(t, tt.path)
		if !tt.shown {
			assertLacks(t, body, ask, `id="a1-`)
			continue
		}
		assertContains(t, body, append(tt.extra, ask, `<article class="panel ask">`, `id="a1-liked"`, `name="ask" value="1"`,
			`aria-labelledby="a1-rating-label"`)...)
	}
	_, body := lea.get(t, g)
	assertContains(t, body, `id="a1-liked" name="rating" value="liked" aria-pressed="false"><svg`) // labels shown, no tooltip

	rate := func(rating, back string) (*http.Response, string) {
		t.Helper()
		req := lea.postRequest(t, g+"/concerts/1/rating", url.Values{"rating": {rating}, "back": {back}, "ask": {"1"}})
		req.Header.Set("HX-Request", "true")
		return lea.do(t, req)
	}
	_, body = rate("liked", "list")
	noted := "Noté\u202f: ton avis est visible du groupe."
	assertContains(t, body, `class="mine rating"`, `id="a1-liked" name="rating" value="" aria-pressed="true"`, ask,
		`<p class="note">`+noted+`</p>`, `<p id="answer-status" data-hx-swap-oob="innerHTML">`+noted+`</p>`)
	assertLacks(t, body, `class="who`, `id="c1-`)
	_, body = lea.get(t, g)
	assertLacks(t, body, ask)
	// The buttons toggle: the pressed one clears, and the ask is back.
	_, body = rate("", "list")
	assertContains(t, body, `id="a1-liked" name="rating" value="liked" aria-pressed="false"`, "Avis retiré.")
	_, body = lea.get(t, g)
	assertContains(t, body, ask)

	// Answer cleared in another tab: the refusal comes in the ask, focused.
	lea.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {""}})
	_, body = rate("liked", "list")
	assertContains(t, body, `id="a1-liked"`, "il faut avoir répondu", "autofocus")
	assertLacks(t, body, noted, "answer-status")
	lea.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {"going"}})

	// Without JS, back to the past card, pressed.
	for _, tt := range []struct{ back, want string }{
		{"list", g + "?past=all#c1"},
		{"mine", g + "?mine=1&past=all#c1"},
	} {
		resp, _ := lea.post(t, g+"/concerts/1/rating", url.Values{"rating": {"liked"}, "back": {tt.back}, "ask": {"1"}})
		if got := location(t, resp); resp.StatusCode != http.StatusSeeOther || got != tt.want {
			t.Errorf("no JS, back=%q: %d %q, want 303 %q", tt.back, resp.StatusCode, got, tt.want)
		}
	}
	_, body = lea.get(t, g+"?past=all")
	assertContains(t, body, `id="c1-liked" name="rating" value="" aria-pressed="true"`)

	// Only for « J'y vais ».
	marc := ts.browser(t)
	marc.join(t, secret, "Marc")
	marc.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {"interested"}})
	_, body = marc.get(t, g)
	assertLacks(t, body, "Alors,")
}

// TestRatingAskWindow: the ask looks 1 to 3 days back, and shows the newest outing only.
func TestRatingAskWindow(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	going := func(id, artist, date string) string {
		t.Helper()
		lea.postRedirect(t, g+"/concerts", concertValues(artist, date, "", "V", "", ""))
		lea.postRedirect(t, g+"/concerts/"+id+"/status", url.Values{"status": {"going"}})
		_, body := lea.get(t, g)
		return body
	}
	assertLacks(t, going("1", "Quatre", "2026-05-28"), "Alors,")
	assertContains(t, going("2", "Trois", "2026-05-29"), "Alors, Trois vendredi\u202f?")
	assertContains(t, going("3", "Aujourd'hui", "2026-06-01"), "Alors, Trois vendredi\u202f?")
	body := going("4", "Deux", "2026-05-30")
	assertContains(t, body, "Alors, Deux samedi\u202f?")
	assertLacks(t, body, "Alors, Trois")
}

func TestAskDay(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ date, want string }{
		{"2026-05-31", "hier"},
		{"2026-05-30", "samedi"},
		{"2026-05-29", "vendredi"},
	} {
		if got := askDay(tt.date, "2026-06-01"); got != tt.want {
			t.Errorf("askDay(%s) = %q, want %q", tt.date, got, tt.want)
		}
	}
}
