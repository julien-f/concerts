package web

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"concerts/internal/store"
	"concerts/internal/validate"
)

func TestSearchMatch(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		q, artist, venue string
		want             bool
	}{
		{"chatt", "Feu! Chatterton", "MC2", true},
		{"FEU chatterton", "Feu! Chatterton", "MC2", true},
		{"atterton", "Feu! Chatterton", "MC2", false}, // not from a word's start
		{"feu pomme", "Feu! Chatterton", "MC2", false},
		{"pomme mc2", "Pomme", "MC2", true},
		{"mc 2", "Pomme", "MC2", true},
		{"pommemc2", "Pomme", "MC2", false}, // not across the two
		{"ac/dc", "AC/DC", "V", true},
		{"acdc", "AC/DC", "V", true},
		{"ac dc", "ACDC", "V", true},
		{"dc", "Fontaines D.C.", "V", true},
		{"olympia", "Zaz", "L'Olympia", true},
		{"zoe", "Zoé", "V", true},
		{"zo" + "e" + string(rune(0x301)), "Zoé", "V", true}, // decomposed accent
		{"manana", "Mañana", "V", true},
		{"sigur ros", "Sigur Rós", "V", true},
		{"mañana", "Manana", "V", true},
		{"bregovic", "Goran Bregović", "V", true},
		{"dvorak", "Antonín Dvořák", "V", true},
		{"Motorhead lodz", "Motörhead", "Łódź", true},
		{"m", "M", "V", true},
	} {
		if got := matches(store.Concert{Artist: tc.artist, Venue: tc.venue}, foldedWords(tc.q, validate.Unaccent)); got != tc.want {
			t.Errorf("%q in %q, %q: %v, want %v", tc.q, tc.artist, tc.venue, got, tc.want)
		}
	}
	if w := foldedWords(" !? ", validate.Unaccent); len(w) != 0 {
		t.Errorf("symbols give words %q", w)
	}
}

var cardID = regexp.MustCompile(`<article class="card" id="(c\d+)"`)

// found is the status line and the cards of a search, in page order.
func (b *browser) found(t *testing.T, path string) (status, cards, body string) {
	t.Helper()
	resp, body := b.get(t, path)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s: status %d", path, resp.StatusCode)
	}
	_, status, _ = strings.Cut(body, `<p id="search-status" class="search-status" role="status">`)
	status, _, _ = strings.Cut(status, "</p>")
	var ids []string
	for _, m := range cardID.FindAllStringSubmatch(body, -1) {
		ids = append(ids, m[1])
	}
	return status, strings.Join(ids, " "), body
}

func TestSearchPage(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t) // 2026-06-01
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	const hint = `<p class="hint">Cherche dans notre liste et dans les sorties passées.</p>`
	_, _, body := b.found(t, g+"/search")
	assertContains(t, body, "<title>Chercher une sortie · g · Sorties</title>", "<h1>Chercher une sortie</h1>", hint, " autofocus\n",
		`<a class="skip" href="#results">`, `<div id="results">`, `<p id="answer-status"`)

	for _, c := range [][2]string{{"Zaz un", "2026-07-01"}, {"Zaz passé", "2026-05-01"}, {"Zaz supprimé", "2026-07-02"}, {"Autre", "2026-07-03"}, {"Zaz ancien", "2026-04-01"}} {
		b.postRedirect(t, g+"/concerts", concertValues(c[0], c[1], "", "V", "", "")) // 1 to 5
	}
	b.postRedirect(t, g+"/concerts/3/delete", nil)
	ts.importInto(t, secret, "salle", store.Concert{Artist: "Zaz annoncé", Date: "2027-06-15", Venue: "Salle"}, // 6
		store.Concert{Artist: "Zaz jamais répondu", Date: "2026-06-02", Venue: "Salle"}, // 7
		store.Concert{Artist: "Zaz répondu", Date: "2026-06-03", Venue: "Salle"})        // 8
	b.postRedirect(t, g+"/concerts/8/status", url.Values{"status": {"going"}})
	ts.importInto(t, ts.newGroup(t, "autre"), "salle", store.Concert{Artist: "Zaz ailleurs", Date: "2026-07-01", Venue: "Salle"})
	ts.clock.Advance(3 * 24 * time.Hour) // June 4th: 7 and 8 are past

	for _, tc := range []struct{ q, status, cards string }{
		{"", "", ""},
		{"!!", "", ""},
		{"zaz", "5 sorties trouvées pour «~zaz~».", "c1 c6 c8 c2 c5"},
		{" autre ", "1 sortie trouvée pour «~autre~».", "c4"},
		{"zaz supp", "Aucune sortie trouvée pour «~zaz supp~».", ""},
		{"jamais", "Aucune sortie trouvée pour «~jamais~».", ""},
		{"ailleurs", "Aucune sortie trouvée pour «~ailleurs~».", ""},
		{"<b>x&\xff", "Aucune sortie trouvée pour «~&lt;b&gt;x&amp;~».", ""},
	} {
		status, cards, body := b.found(t, g+"/search?q="+url.QueryEscape(tc.q))
		if want := strings.ReplaceAll(tc.status, "~", nnbsp); status != want || cards != tc.cards {
			t.Errorf("%q: %q, cards %q; want %q, %q", tc.q, status, cards, want, tc.cards)
		}
		if asked := tc.status != ""; asked == strings.Contains(body, "Cherche dans notre liste, à l'affiche et dans") {
			t.Errorf("%q: hint shown = %v", tc.q, !asked)
		}
	}
	_, _, body = b.found(t, g+"/search?q=zaz")
	assertOrder(t, body, `<h2 class="month">juillet 2026</h2>`, `<h2 class="month">juin 2027</h2>`, `<h2 class="month">Passées (3)</h2>`)
	assertContains(t, body, `value="zaz"`)
	assertLacks(t, body, " autofocus", "Précise ta recherche")
	_, _, body = b.found(t, g+"/search?q=a+%26+b")
	assertContains(t, body, `<a class="button" href="`+g+`/concerts/new?artist=a%20%26%20b">+ Ajouter une sortie</a>`)

	// Cut at the longest name, counted in characters.
	for _, n := range []int{validate.MaxTextRunes, validate.MaxTextRunes + 1} {
		_, _, body := b.found(t, g+"/search?q="+url.QueryEscape(strings.Repeat("é", n)))
		assertContains(t, body, `value="`+strings.Repeat("é", validate.MaxTextRunes)+`"`)
	}

	// Without identity: the invitation, which returns here.
	if resp, _ := ts.browser(t).get(t, g+"/search?q=zaz"); location(t, resp) != g+"?next=/search" {
		t.Errorf("without identity: Location = %q", location(t, resp))
	}
}

// TestSearchPast: only the newest past outings are shown, all are counted.
func TestSearchPast(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	const more = "Précise ta recherche pour voir les plus anciennes."
	for i := range pastShown + 1 {
		if i == pastShown {
			_, cards, body := b.found(t, g+"/search?q=zaz")
			if n := len(strings.Fields(cards)); n != pastShown {
				t.Errorf("%d cards, want %d", n, pastShown)
			}
			assertLacks(t, body, more)
		}
		b.postRedirect(t, g+"/concerts", concertValues(fmt.Sprint("Zaz ", i), fmt.Sprintf("2025-01-%02d", 31-i), "", "V", "", ""))
	}
	status, cards, body := b.found(t, g+"/search?q=zaz")
	if n := len(strings.Fields(cards)); n != pastShown || strings.Contains(cards, fmt.Sprint("c", pastShown+1)) || !strings.HasPrefix(status, "31 ") {
		t.Errorf("%q, %d cards: %s", status, n, cards)
	}
	assertContains(t, body, more, "Passées (31)")
}

func TestSearchAnswer(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := afficheGroup(t, ts) // 1 by hand, 2 to 5 imports
	tom := ts.browser(t)
	tom.join(t, secret, "Tom")
	g := "/g/" + secret
	form := func(field, value string) url.Values {
		return url.Values{field: {value}, "back": {"search"}, "q": {"a & é"}}
	}
	post := func(b *browser, id, field, value string) string {
		t.Helper()
		req := b.postRequest(t, g+"/concerts/"+id+"/"+field, form(field, value))
		req.Header.Set("HX-Request", "true")
		resp, body := b.do(t, req)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s %s: status %d", field, value, resp.StatusCode)
		}
		assertContains(t, body, `name="back" value="search"`, `<input type="hidden" name="q" value="a &amp; é">`)
		return body
	}
	const note = `<p class="note">`
	assertContains(t, post(lea, "2", "status", "interested"), note+"Ajoutée à la liste du groupe.</p>")
	assertLacks(t, post(lea, "2", "status", "going"), note+"Ajoutée") // an answer changed
	assertLacks(t, post(tom, "2", "status", "going"), note+"Ajoutée") // already answered by another
	assertContains(t, post(tom, "2", "status", ""), note+"Toujours dans la liste du groupe.</p>")
	assertContains(t, post(lea, "2", "status", ""), note+"Retirée de la liste du groupe.</p>")
	assertLacks(t, post(lea, "1", "status", "interested"), note) // a member's outing

	// Without JS: back to the results, at the card.
	to := g + "/search?q=a+%26+%C3%A9#c5"
	for _, f := range []url.Values{form("status", "going"), form("status", ""), form("status", "going")} {
		if resp, _ := lea.post(t, g+"/concerts/5/status", f); location(t, resp) != to {
			t.Errorf("status: to %s, want %s", location(t, resp), to)
		}
	}
	ts.clock.Advance(3 * 24 * time.Hour) // 5 is past
	post(lea, "5", "rating", "loved")
	if resp, _ := lea.post(t, g+"/concerts/5/rating", form("rating", "liked")); location(t, resp) != to {
		t.Errorf("rating: to %s, want %s", location(t, resp), to)
	}
	// Its last answer cleared, a past import is in no view.
	lea.postRedirect(t, g+"/concerts/5/status", form("status", ""))
	if _, cards, _ := lea.found(t, g+"/search?q=demain"); cards != "" {
		t.Errorf("past import nobody answers any more: cards %s", cards)
	}
}

func TestNewConcertArtist(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	long := strings.Repeat("é", validate.MaxTextRunes)
	for q, want := range map[string]string{" Feu! & co ": "Feu! &amp; co", long + "é": long, "a\xffb": "ab", "": ""} {
		_, body := b.get(t, g+"/concerts/new?artist="+url.QueryEscape(q))
		assertContains(t, body, `<input id="artist" name="artist" type="text" value="`+want+`"`)
	}
	_, body := b.get(t, g+"/concerts/new?artist=Zaz&url=ftp://x") // a link is read first, though this one can't be
	assertContains(t, body, `<input id="artist" name="artist" type="text" value=""`)
	_, body = b.get(t, g+"/concerts/new?artist=Zaz+%2B+Pomme")
	assertContains(t, body, `name="listen_artist" value="Zaz"`, `name="listen_artist" value="Pomme"`)
}
