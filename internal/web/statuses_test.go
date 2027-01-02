package web

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"concerts/internal/store"
)

// TestAnswerStatusRegion: every page with answer buttons holds the status region from load, and an
// answer's swap writes its outcome there out of band.
func TestAnswerStatusRegion(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	lea.postRedirect(t, g+"/concerts", validConcert())
	region := `<p id="answer-status" class="visually-hidden" role="status"></p>`
	page := ts.concertURL(t, secret, 1)
	for _, path := range []string{g, g + "/mine", page} {
		_, body := lea.get(t, path)
		assertContains(t, body, region)
	}
	_, body := ts.get(t, page) // the public card has no buttons
	assertLacks(t, body, "answer-status")
	for _, tc := range []struct{ back, status, want string }{
		{"list", "going", "A : J&#39;y vais."},
		{"mine", "interested", "A : Ça m&#39;intéresse."},
		{"concert", "", "A : réponse retirée."},
	} {
		body := htmxPost(t, lea, g+"/concerts/1/status", url.Values{"status": {tc.status}, "back": {tc.back}})
		assertContains(t, body, `<p id="answer-status" data-hx-swap-oob="innerHTML">`+tc.want+`</p>`)
	}
}

func TestStatusWithoutJS(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	lea.postRedirect(t, g+"/concerts", validConcert())
	marc := ts.browser(t)
	marc.join(t, secret, "Marc")
	sam := ts.browser(t)
	sam.join(t, secret, "Sam")

	marc.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {"going"}, "back": {"list"}})
	_, body := sam.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {"going"}, "back": {"list"}})
	assertContains(t, body, "<!doctype html>", "Y vont : Marc, toi",
		`id="c1-going" name="status" value="" aria-pressed="true"`, `id="c1-interested" name="status" value="interested" aria-pressed="false"`)

	// Same answer twice is harmless; the pressed button (empty status) clears it.
	resp, _ := sam.post(t, g+"/concerts/1/status", url.Values{"status": {"going"}, "back": {"concert"}})
	if loc := resp.Header.Get("Location"); loc != g+"/concerts/1" {
		t.Fatalf("back=concert: Location = %q", loc)
	}
	_, body = sam.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {""}, "back": {"concert"}})
	assertContains(t, body, "<h1>A</h1>", "Y va : Marc", `id="c1-going" name="status" value="going" aria-pressed="false"`)

	lea.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {"going"}})
	lea.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {"interested"}})
	_, body = lea.get(t, g)
	assertContains(t, body, "Intéresse : toi")
	if strings.Contains(body, "toi, Marc") {
		t.Errorf("a changed answer left the old one:\n%s", body)
	}

	// Without identity, names show but no buttons.
	_, body = ts.browser(t).follow(t, g+"/concerts/1")
	assertContains(t, body, "Y va : Marc")
	if strings.Contains(body, `name="status"`) {
		t.Errorf("status buttons offered without identity")
	}
}

func TestStatusWithHTMX(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	b.postRedirect(t, g+"/concerts", validConcert())

	req := b.postRequest(t, g+"/concerts/1/status", url.Values{"status": {"going"}, "back": {"concert"}})
	req.Header.Set("HX-Request", "true")
	resp, body := b.do(t, req)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if !strings.HasPrefix(body, `<div class="statuses">`) || strings.Contains(body, "<html") {
		t.Fatalf("want only the status block, got:\n%s", body)
	}
	// who-list: the desktop card lays out the swapped block's lines through it.
	assertContains(t, body, `<div class="who-list">`, "Y va : toi", `id="c1-going" name="status" value="" aria-pressed="true"`,
		`name="back" value="concert"`, `data-hx-target="closest .statuses"`)
}

func TestStatusRejected(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	b.postRedirect(t, g+"/concerts", validConcert())
	second := validConcert()
	second.Set("anyway", "1")
	b.postRedirect(t, g+"/concerts", second)
	b.postRedirect(t, g+"/concerts/2/delete", nil)
	intruder, other := ts.member(t, "Intrus")

	tests := []struct {
		name   string
		b      *browser
		path   string
		status string
		want   int
	}{
		{"unknown status", b, g + "/concerts/1/status", "king", http.StatusBadRequest},
		{"retired ticket status", b, g + "/concerts/1/status", "ticket", http.StatusBadRequest},
		{"deleted concert", b, g + "/concerts/2/status", "going", http.StatusNotFound},
		{"unknown concert", b, g + "/concerts/9/status", "going", http.StatusNotFound},
		{"other group's concert", intruder, "/g/" + other + "/concerts/1/status", "going", http.StatusNotFound},
		{"anonymous", ts.browser(t), g + "/concerts/1/status", "going", http.StatusSeeOther},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			resp, _ := tt.b.post(t, tt.path, url.Values{"status": {tt.status}})
			if resp.StatusCode != tt.want {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tt.want)
			}
			// An answer saved redirects too: the anonymous one must land on the picker.
			if got := resp.Header.Get("Location"); tt.want == http.StatusSeeOther && got != g {
				t.Errorf("Location = %q, want the picker %q", got, g)
			}
		})
	}
	// htmx follows a 303 silently and would swap the picker page into the card,
	// and swaps no 404: both become full navigations.
	for _, tt := range []struct {
		who          *browser
		path, header string
	}{{ts.browser(t), g + "/concerts/1/status", "HX-Redirect"}, {b, g + "/concerts/2/status", "HX-Refresh"}} {
		path, header := tt.path, tt.header
		req := tt.who.postRequest(t, path, url.Values{"status": {"going"}})
		req.Header.Set("HX-Request", "true")
		resp, body := tt.who.do(t, req)
		if resp.Header.Get(header) == "" || strings.Contains(body, "<html") {
			t.Errorf("htmx POST %s: want %s and no page, got %d %v", path, header, resp.StatusCode, resp.Header)
		}
	}

	req := b.postRequest(t, g+"/concerts/1/status", url.Values{"status": {"going"}})
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	if resp, _ := b.do(t, req); resp.StatusCode != http.StatusForbidden {
		t.Errorf("cross-site: status = %d, want 403", resp.StatusCode)
	}
	if _, body := b.get(t, g); strings.Contains(body, "Y va") {
		t.Errorf("a rejected answer was recorded")
	}
}

// TestStatusPast: a past concert takes « J'y étais » only; an earlier interest still shows.
func TestStatusPast(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	lea.postRedirect(t, g+"/concerts", validConcert())
	marc := ts.browser(t)
	marc.join(t, secret, "Marc")
	lea.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {"interested"}})
	ts.clock.Advance(31 * 24 * time.Hour)

	_, body := marc.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {"going"}, "back": {"list"}})
	assertContains(t, body, "Passées (1)", "Y était\u202f: toi", "Intéresse\u202f: Léa",
		`id="c1-going" name="status" value="" aria-pressed="true"`)

	req := lea.postRequest(t, g+"/concerts/1/status", url.Values{"status": {"going"}, "back": {"concert"}})
	req.Header.Set("HX-Request", "true")
	_, body = lea.do(t, req)
	assertContains(t, body, "Y étaient\u202f: ", `id="c1-going" name="status" value="" aria-pressed="true"`, `J&#39;y étais<span class="visually-hidden"> pour A</span></button>`)
	assertLacks(t, body, "Intéresse", `id="c1-interested"`)
}

// TestStatusPeople: who answered, as names with mine « toi », last, in every line kind; discs on
// the going and interested lines only, 5 at most (mine kept) then « +N »; none on « Quoi de neuf ».
func TestStatusPeople(t *testing.T) {
	t.Parallel()
	ms := []store.Member{{ID: 1, Name: "Léa"}, {ID: 2, Name: "Marc"}, {ID: 3, Name: "Sam"}, {ID: 4, Name: "Tom"},
		{ID: 5, Name: "Ugo"}, {ID: 6, Name: "Vera"}, {ID: 7, Name: "Will"}}
	roster := newRoster(ms)
	gr := &groupRequest{Me: &ms[0]}
	st := func(m int, status, rating, ticket string) store.Status {
		return store.Status{ConcertID: 1, Member: ms[m-1], Status: status, Rating: rating, Ticket: ticket}
	}
	type line struct {
		text  string
		discs string // initials, « me » marked with *
		more  int
	}
	lines := func(b statusBlock) []line {
		var out []line
		for _, l := range b.Lines {
			d := ""
			for _, p := range l.People {
				d += p.Initials
				if p.Me {
					d += "*"
				}
			}
			out = append(out, line{l.Label + " : " + l.Names, d, l.More})
		}
		return out
	}
	c := store.Concert{ID: 1, Artist: "A"}
	for _, tc := range []struct {
		name     string
		statuses []store.Status
		upcoming bool
		back     string
		want     []line
	}{
		{"none", nil, true, "list", nil},
		{"mine alone", []store.Status{st(1, "going", "", "")}, true, "list", []line{{"Y va : toi", "L*", 0}}},
		{"toi last on every line", []store.Status{st(1, "going", "", "spare2"), st(2, "going", "", "spare1"),
			st(3, "interested", "", ""), st(4, "going", "", "")}, true, "list", []line{
			{"Y vont : Marc, Tom, toi", "MTL*", 0}, {"Intéresse : Sam", "S", 0}, {"Places en trop : Marc, toi (2)", "", 0}}},
		{"five discs", []store.Status{st(2, "going", "", ""), st(3, "going", "", ""), st(4, "going", "", ""),
			st(5, "going", "", ""), st(6, "going", "", "")}, true, "list", []line{{"Y vont : Marc, Sam, Tom, Ugo, Vera", "MSTUV", 0}}},
		{"six discs", []store.Status{st(1, "going", "", ""), st(2, "going", "", ""), st(3, "going", "", ""), st(4, "going", "", ""),
			st(5, "going", "", ""), st(6, "going", "", "")}, true, "list", []line{{"Y vont : Marc, Sam, Tom, Ugo, Vera, toi", "MSTUL*", 1}}},
		{"past", []store.Status{st(1, "going", "liked", ""), st(2, "going", "liked", ""), st(3, "going", "", ""),
			st(4, "interested", "", ""), st(5, "going", "", "")}, false, "list", []line{
			{"Ont aimé : Marc, toi", "", 0}, {"Y étaient : Sam, Ugo", "SU", 0}, {"Intéresse : Tom", "T", 0}}},
		{"past, mine unrated", []store.Status{st(1, "going", "", ""), st(2, "going", "", "")}, false, "list", []line{
			{"Y étaient : Marc, toi", "ML*", 0}}},
		{"news", []store.Status{st(1, "going", "", ""), st(2, "going", "", "")}, true, "news", nil},
	} {
		r := roster
		if tc.back == "news" {
			r = nil
		}
		got := fmt.Sprint(lines(newStatusBlock(gr, r, c, tc.statuses, tc.back, tc.upcoming)))
		if want := fmt.Sprint(tc.want); got != want {
			t.Errorf("%s: lines %s, want %s", tc.name, got, want)
		}
	}
	// Rendered: discs replace the icon, aria-hidden, rings told apart by the line's class.
	ts := newTestServer(t)
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	lea.postRedirect(t, g+"/concerts", validConcert())
	lea.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {"interested"}})
	_, body := lea.get(t, g)
	assertContains(t, body, `<p class="who who-interested"><span class="discs" aria-hidden="true"><span class="disc tone-0 disc-me">L</span></span>Intéresse`+"\u202f"+`: toi</p>`)
	assertLacks(t, body, `<use href="#i-interested"/></svg>Intéresse`)
}

// TestPushOffer: after « J'y vais » on an upcoming outing, push.js may offer the eve's reminder, or how to install the app on an iPhone;
// once on, the offer says which of the member's kinds come.
func TestPushOffer(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	lea.postRedirect(t, g+"/concerts", validConcert())                                        // 1, upcoming
	lea.postRedirect(t, g+"/concerts", concertValues("Today", "2026-06-01", "", "V", "", "")) // 2
	lea.postRedirect(t, g+"/concerts", concertValues("Past", "2026-05-31", "", "V", "", ""))  // 3
	done := "Notifications activées\u202f: rappels, places en trop et changements de tes sorties."
	defaults := " Pour info\u202f: sorties ajoutées et activités sur tes sorties."
	digest := " Pour info\u202f: sorties ajoutées et activités sur tes sorties, en un résumé à 10\u00a0h."
	answer := func(id, status, back string) string {
		t.Helper()
		req := lea.postRequest(t, g+"/concerts/"+id+"/status", url.Values{"status": {status}, "back": {back}})
		req.Header.Set("HX-Request", "true")
		_, body := lea.do(t, req)
		return body
	}

	gid := ts.groupID(t, secret)
	ms, err := ts.store.Members(context.Background(), gid)
	if err != nil || len(ms) != 1 {
		t.Fatalf("members = %v, %v", ms, err)
	}
	override := func() bool {
		t.Helper()
		m, err := ts.store.Member(context.Background(), gid, ms[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		return m.Override
	}

	for _, tt := range []struct {
		name, id, status, back string
		scope                  string // of kinds, "" as the form from before scopes
		kinds                  []string
		want                   string // the kinds named once on, "" for no offer
	}{
		// A new member has no kinds of their own: their account's, « À faire » with additions and activities.
		{"list", "1", "going", "list", "", nil, done + defaults},
		{"affiche", "1", "going", "affiche", "", nil, done + defaults},
		{"concert", "1", "going", "concert", "", nil, done + defaults},
		{"todo only", "1", "going", "list", "", []string{"reminders"}, done},
		// « Quoi de neuf » lost its own « Activer » to « Réglages ».
		{"news", "1", "going", "news", "", nil, done + defaults},
		{"interested", "1", "interested", "list", "", nil, ""},
		{"cleared", "1", "", "list", "", nil, ""},
		{"today", "2", "going", "list", "", nil, ""},
		{"past", "3", "going", "list", "", nil, ""},
		{"nothing here", "1", "going", "list", "none", []string{"added"}, ""},
		// Following the account (no kinds of its own here): the account's « Résumé ».
		{"account's digest", "1", "going", "list", "account", []string{"added", "activity", "digest"}, done + digest},
		// This group's own kinds win over the account's.
		{"own kinds", "1", "going", "list", "group", []string{"affiche"}, done + " Pour info\u202f: nouveautés des salles suivies."},
	} {
		if tt.kinds != nil {
			form := url.Values{"kind": tt.kinds}
			if tt.scope != "" {
				form.Set("scope", tt.scope)
			}
			lea.postRedirect(t, g+"/push/kinds", form)
		}
		if got, want := override(), tt.scope == "group" || tt.scope == "none"; got != want {
			t.Fatalf("%s: kinds of its own %v, want %v", tt.name, got, want)
		}
		body := answer(tt.id, tt.status, tt.back)
		if tt.want == "" {
			assertLacks(t, body, "data-push-offer")
		} else {
			assertContains(t, body, `<p class="note" data-push-offer="off" data-said="Te rappeler la veille`,
				`hidden><span>Te rappeler la veille`+"\u202f"+`? <button type="button" class="link" data-push-offer-on>Activer<span class="visually-hidden"> les notifications</span></button></span>`,
				`<span hidden>`+tt.want+` <a href="`+g+`/settings#push">Choisir quoi recevoir</a></span></p>`,
				`l'appli installée. <a href="`+g+`/help#install">Comment faire</a></p>`)
		}
		if tt.kinds != nil {
			lea.postRedirect(t, g+"/push/kinds", url.Values{"scope": {"account"}, "kind": {"added", "activity"}})
		}
	}

	// Without JS, no offer: push needs JS.
	resp, _ := lea.post(t, g+"/concerts/1/status", url.Values{"status": {"going"}, "back": {"list"}})
	if resp.StatusCode != http.StatusSeeOther {
		t.Errorf("no JS: %d, want 303", resp.StatusCode)
	}
	// Never on load.
	_, body := lea.get(t, g)
	assertLacks(t, body, "data-push-offer")
}

// TestSameDay: « Même jour » names my other outings that day across my groups, when I go to one or answered both.
func TestSameDay(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	a, b := "/g/"+ts.newGroup(t, "Les copains"), "/g/"+ts.newGroup(t, "Les collègues")
	lea := ts.browser(t)
	lea.join(t, a[3:], "Léa")
	lea.join(t, b[3:], "Léa")
	date := ts.clock.Now().AddDate(0, 0, 2).Format(time.DateOnly)
	add := func(g, artist, tm string) {
		t.Helper()
		form := concertValues(artist, date, tm, "V", "", "")
		form.Set("anyway", "1") // a second session: the form warns of a duplicate
		lea.postRedirect(t, g+"/concerts", form)
	}
	answer := func(g string, id int, status string) string {
		t.Helper()
		return htmxPost(t, lea, fmt.Sprintf("%s/concerts/%d/status", g, id), url.Values{"status": {status}})
	}
	count := func(path string, want int) string {
		t.Helper()
		_, body := lea.get(t, path)
		if n := strings.Count(body, `class="same-day"`); n != want {
			t.Errorf("GET %s: %d « Même jour » lines, want %d", path, n, want)
		}
		return body
	}
	add(a, "Pomme", "20:00") // 1
	add(b, "Karaoké", "")    // 2
	for id, g := range map[int]string{1: a, 2: b} {
		answer(g, id, "") // whatever adding answered
	}
	line := func(secret string, id int64, artist, rest string) string {
		return `<a href="` + ts.concertURL(t, secret, id) + `">` + artist + `</a>` + rest
	}
	karaoke := line(b[3:], 2, "Karaoké", " (Les collègues), ça t&#39;intéresse")

	answer(b, 2, "interested")
	count(a, 0) // not answered here, only interested there
	body := answer(a, 1, "interested")
	assertContains(t, body, karaoke, "Même jour\u202f: Karaoké (Les collègues), ça t&#39;intéresse.")
	assertContains(t, count(a+"/news", 1), karaoke)
	assertContains(t, count(ts.concertURL(t, a[3:], 1), 1), karaoke)
	assertContains(t, count(b, 1), line(a[3:], 1, "Pomme", ", 20\u00a0h (Les copains), ça t&#39;intéresse"))
	assertLacks(t, answer(a, 1, ""), "Même jour")
	answer(b, 2, "going")
	count(a, 1)

	// The same bill in both groups is one outing: no line on its own card, one mention on another's.
	add(b, "Pomme / invités", "20:00") // 3
	answer(a, 1, "going")
	answer(b, 3, "going")
	answer(b, 2, "")
	count(a, 0)
	answer(b, 2, "interested")
	assertContains(t, count(b, 2), line(b[3:], 3, "Pomme / invités", ", 20\u00a0h, tu y vas</p>")) // and no second « Pomme »
	answer(b, 3, "interested")                                                                     // then the one I go to is named, in the other group
	assertContains(t, count(b, 2), line(a[3:], 1, "Pomme", ", 20\u00a0h (Les copains), tu y vas</p>"))

	// Two sessions in one group are two outings.
	add(a, "Pomme", "15:00") // 4
	answer(a, 4, "going")
	assertContains(t, count(a, 2), line(a[3:], 4, "Pomme", ", 15\u00a0h, tu y vas"))
	// Nor is the other group's outing of that name at another time the same: both are on its card.
	assertContains(t, count(ts.concertURL(t, b[3:], 3), 1), line(a[3:], 4, "Pomme", ", 15\u00a0h (Les copains), tu y vas"))
}
