package web

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"concerts/internal/store"
)

// genreGroup is a member's group with genres on every kind of card: by hand, 1 Rock (going) and 2
// Jazz, past (going); from salle-a, 3 Techno, 4 without genre, 5 Pop rock, then a day later 6 Rap,
// new; from salle-b, 7 Jazz, its first sync so not new.
func genreGroup(t *testing.T, ts *testServer) (*browser, string) {
	t.Helper()
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	for _, c := range [][3]string{{"Rocker", "2026-07-01", "Rock"}, {"Vieux jazz", "2026-05-01", "Jazz"}} {
		v := concertValues(c[0], c[1], "", "V", "", "")
		v.Set("genre", c[2])
		b.postRedirect(t, g+"/concerts", v)
	}
	for _, id := range []string{"1", "2"} {
		b.postRedirect(t, g+"/concerts/"+id+"/status", url.Values{"status": {"going"}})
	}
	ts.importInto(t, secret, "salle-a",
		store.Concert{Artist: "Techno A", Date: "2026-07-02", Venue: "Salle A", Genre: "Techno"},
		store.Concert{Artist: "Sans genre A", Date: "2026-07-03", Venue: "Salle A"},
		store.Concert{Artist: "Pop rock A", Date: "2026-07-04", Venue: "Salle A", Genre: "Pop rock"})
	ts.clock.Advance(24 * time.Hour)
	ts.importInto(t, secret, "salle-a", store.Concert{Artist: "Neuf rap A", Date: "2026-07-05", Venue: "Salle A", Genre: "Rap"})
	ts.importInto(t, secret, "salle-b", store.Concert{Artist: "Jazz B", Date: "2026-07-06", Venue: "Salle B", Genre: "Jazz"})
	return b, secret
}

// cardIDs lists the cards' ids in page order.
func cardIDs(body string) string {
	var ids []string
	for _, m := range regexp.MustCompile(`<article class="card" id="c(\d+)"`).FindAllStringSubmatch(body, -1) {
		ids = append(ids, m[1])
	}
	return strings.Join(ids, ",")
}

// pickerNav is the selector named label, "" without it.
func pickerNav(body, label string) string {
	return regexp.MustCompile(`(?s)<nav class="picker-filter" aria-label="` + regexp.QuoteMeta(label) + `">.*?</nav>`).FindString(body)
}

// genreChips lists the genre selector's families, the selected one starred, « Tous » left out; "" without the selector.
func genreChips(body string) string {
	var chips []string
	for _, m := range regexp.MustCompile(`<a href="[^"]*"( aria-current="true")?><span class="swatch fam-[a-z0-9-]+" aria-hidden="true"></span>([^<]*)`).FindAllStringSubmatch(pickerNav(body, "Genre"), -1) {
		chips = append(chips, strings.ReplaceAll(m[2], "&amp;", "&")+map[bool]string{true: "*"}[m[1] != ""])
	}
	return strings.Join(chips, "|")
}

// pickerSummary is the button text of the selector named label, "" without it.
func pickerSummary(body, label string) string {
	m := regexp.MustCompile(`<button class="picker" type="button" popovertarget="[^"]*">([^<]*)</button>`).FindStringSubmatch(pickerNav(body, label))
	if m == nil {
		return ""
	}
	return strings.ReplaceAll(m[1], "&amp;", "&")
}

// chipsSummary is the « Genre » button text expected beside chips (genreChips): the starred family, else « tous »; "" without chips.
func chipsSummary(chips string) string {
	if chips == "" {
		return ""
	}
	for c := range strings.SplitSeq(chips, "|") {
		if l, ok := strings.CutSuffix(c, "*"); ok {
			return "Genre\u202f: " + l
		}
	}
	return "Genre\u202f: tous"
}

func TestGenreFilter(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := genreGroup(t, ts)
	g := "/g/" + secret
	const all = "Rock & métal|Pop & chanson|Électro|Rap & RnB|Jazz & monde|Autres"
	for _, tc := range []struct {
		name, query, cards, chips string
		want, lack                []string
	}{
		{"list", "", "1,2", "Rock & métal|Jazz & monde", []string{
			`<li><a href="` + g + `" aria-current="true">Tous</a></li>`,
			`<a href="` + g + `?genre=rock"><span class="swatch fam-rock" aria-hidden="true"></span>Rock &amp; métal</a>`}, []string{`class="picker-clear"`}},
		{"list, past only", "?genre=jazz", "2", "Rock & métal|Jazz & monde*", []string{
			"Aucune sortie à venir dans «\u202fJazz &amp; monde\u202f».", `<h2 class="month">Passées (1)</h2>`,
			`<a class="picker-clear" href="` + g + `"><span aria-hidden="true">×</span><span class="visually-hidden">Jazz &amp; monde, retirer ce filtre</span></a>`},
			[]string{`<li><a href="` + g + `" aria-current="true">Tous</a>`}},
		{"list, upcoming only", "?genre=rock", "1", "Rock & métal*|Jazz & monde", nil, []string{"Passés"}},
		{"list, past open", "?past=all", "1,2", "Rock & métal|Jazz & monde", []string{
			`<a href="` + g + `?genre=rock&amp;past=all">`}, nil},
		{"mine", "?mine=1&genre=rock", "1", "Rock & métal*|Jazz & monde", []string{
			`<a class="picker-clear" href="` + g + `?mine=1">`, `<li><a href="` + g + `?mine=1">Tous</a></li>`, `<a href="` + g + `?genre=jazz&amp;mine=1">`}, nil},
		{"a banner opens the past, not the chips", "?restored=2", "1,2", "Rock & métal|Jazz & monde", nil, []string{"past=all"}},
		{"unknown genre", "?genre=inconnu", "1,2", "Rock & métal|Jazz & monde", []string{`<li><a href="` + g + `" aria-current="true">Tous</a></li>`},
			[]string{`aria-current="true"><span class="swatch`, `class="picker-clear"`}},
		{"affiche", "?affiche=1", "1,3,4,5,6,7", all, nil, nil},
		{"affiche, two families", "?affiche=1&genre=rock", "1,5", strings.Replace(all, "Rock & métal", "Rock & métal*", 1), []string{
			`<a class="picker-clear" href="` + g + `?affiche=1">`, `<a href="` + g + `?affiche=1&amp;genre=rock" aria-current="true">`}, []string{`class="filter accent`}},
		{"affiche, no genre", "?affiche=1&genre=autres", "4", strings.Replace(all, "Autres", "Autres*", 1), nil, nil},
		{"affiche, new count within the genre", "?affiche=1&genre=rap", "6", strings.Replace(all, "Rap & RnB", "Rap & RnB*", 1), []string{
			`<a class="filter accent" href="` + g + `?affiche=1&amp;genre=rap&amp;nouveau=1">1 nouvelle sortie cette semaine</a>`}, nil},
		{"nouveau: one family, no filter", "?affiche=1&nouveau=1", "6", "", nil, []string{`aria-label="Genre"`}},
		{"nouveau, empty genre", "?affiche=1&nouveau=1&genre=jazz", "", "Rap & RnB|Jazz & monde*", []string{
			"Rien de nouveau cette semaine dans «\u202fJazz &amp; monde\u202f».",
			`<a href="` + g + `?affiche=1&amp;genre=rap&amp;nouveau=1"><span class="swatch fam-rap" aria-hidden="true"></span>Rap &amp; RnB</a>`}, nil},
		{"venue and genre", "?affiche=1&salle=salle-a&genre=rock", "5", "Rock & métal*|Pop & chanson|Électro|Rap & RnB|Autres", []string{
			`<a href="` + g + `?affiche=1&amp;genre=pop&amp;salle=salle-a"><span class="swatch fam-pop" aria-hidden="true"></span>Pop &amp; chanson</a>`,
			`<a class="picker-clear" href="` + g + `?affiche=1&amp;salle=salle-a">`,
			`<a class="tab" href="` + g + `?affiche=1" aria-current="page">À l'affiche</a>`, // the main filters drop the genre
			`<a class="tab" href="` + g + `?mine=1">Mes sorties</a>`}, nil},
		{"venue, empty genre", "?affiche=1&salle=salle-b&genre=electro", "", "Électro*|Jazz & monde", []string{
			"Rien à l'affiche pour salle-b dans «\u202fÉlectro\u202f»."}, nil},
	} {
		_, body := b.get(t, g+tc.query)
		if got := cardIDs(body); got != tc.cards {
			t.Errorf("%s: cards %q, want %q", tc.name, got, tc.cards)
		}
		if got := genreChips(body); got != tc.chips {
			t.Errorf("%s: chips %q, want %q", tc.name, got, tc.chips)
		}
		// The button names the selected family, kept when no card is left under it.
		if got, want := pickerSummary(body, "Genre"), chipsSummary(tc.chips); got != want {
			t.Errorf("%s: summary %q, want %q", tc.name, got, want)
		}
		assertContains(t, body, tc.want...)
		assertLacks(t, body, tc.lack...)
	}
}

// TestVenuePicker: « Annoncé par » on « À l'affiche » is a selector of the followed venues, keeping the other filters.
func TestVenuePicker(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := genreGroup(t, ts)
	g := "/g/" + secret
	for _, tc := range []struct {
		name, query, summary, current, clear string
		links                                []string // « Toutes », salle-a, salle-b
	}{
		{"none", "?affiche=1", "toutes", "Toutes", "",
			[]string{g + "?affiche=1", g + "?affiche=1&amp;salle=salle-a", g + "?affiche=1&amp;salle=salle-b"}},
		{"one", "?affiche=1&salle=salle-b", "salle-b", "salle-b", g + "?affiche=1",
			[]string{g + "?affiche=1", g + "?affiche=1&amp;salle=salle-a", g + "?affiche=1&amp;salle=salle-b"}},
		{"genre and nouveau kept", "?affiche=1&salle=salle-a&genre=rap&nouveau=1", "salle-a", "salle-a", g + "?affiche=1&amp;genre=rap&amp;nouveau=1",
			[]string{g + "?affiche=1&amp;genre=rap&amp;nouveau=1", g + "?affiche=1&amp;genre=rap&amp;nouveau=1&amp;salle=salle-a",
				g + "?affiche=1&amp;genre=rap&amp;nouveau=1&amp;salle=salle-b"}},
		{"unknown venue", "?affiche=1&salle=inconnue", "toutes", "Toutes", "",
			[]string{g + "?affiche=1", g + "?affiche=1&amp;salle=salle-a", g + "?affiche=1&amp;salle=salle-b"}},
	} {
		_, body := b.get(t, g+tc.query)
		nav := pickerNav(body, "Annoncé par")
		if got, want := pickerSummary(body, "Annoncé par"), "Annoncé par\u202f: "+tc.summary; got != want {
			t.Errorf("%s: summary %q, want %q", tc.name, got, want)
		}
		var links []string
		for _, m := range regexp.MustCompile(`<li><a href="([^"]*)"`).FindAllStringSubmatch(nav, -1) {
			links = append(links, m[1])
		}
		if !slices.Equal(links, tc.links) {
			t.Errorf("%s: links %q, want %q", tc.name, links, tc.links)
		}
		current := regexp.MustCompile(`aria-current="true">([^<]*)</a>`).FindAllStringSubmatch(nav, -1)
		if len(current) != 1 || current[0][1] != tc.current {
			t.Errorf("%s: current %q, want %q only", tc.name, current, tc.current)
		}
		// The clear link names its venue: beside the genre's, two links to tell apart.
		clear := regexp.MustCompile(`<a class="picker-clear" href="([^"]*)">.*?<span class="visually-hidden">([^<]*)</span>`).FindStringSubmatch(nav)
		got := ""
		if clear != nil {
			got = clear[1]
			if want := tc.current + ", retirer ce filtre"; clear[2] != want {
				t.Errorf("%s: clear link named %q, want %q", tc.name, clear[2], want)
			}
		}
		if got != tc.clear {
			t.Errorf("%s: clear link %q, want %q", tc.name, got, tc.clear)
		}
		// Order in the sub-filters: « nouveaux », genre (when shown), venue.
		n, i, j := strings.Index(body, `class="filter accent"`), strings.Index(body, `aria-label="Genre"`), strings.Index(body, `aria-label="Annoncé par"`)
		if i >= 0 && j < i || n >= 0 && (n > j || i >= 0 && n > i) {
			t.Errorf("%s: sub-filters out of order: « nouveaux » at %d, genre at %d, venue at %d", tc.name, n, i, j)
		}
	}
}

// TestGenreFilterPastMore: past cards beyond the first rendered ones open under the genre.
func TestGenreFilterPastMore(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	for i := range pastShown + 2 {
		v := concertValues("Rocker", time.Date(2026, 4, 1+i, 0, 0, 0, 0, time.UTC).Format(time.DateOnly), "", "V", "", "")
		v.Set("genre", "Rock")
		b.postRedirect(t, g+"/concerts", v)
	}
	v := concertValues("Jazzman", "2026-03-01", "", "V", "", "")
	v.Set("genre", "Jazz")
	b.postRedirect(t, g+"/concerts", v)
	_, body := b.get(t, g+"?genre=rock")
	assertContains(t, body, `?past=all&amp;genre=rock#c2">Afficher les 32 sorties passées</a>`)
	_, body = b.get(t, g+"?genre=rock&past=all")
	if got := strings.Count(body, `<article class="card"`); got != pastShown+2 {
		t.Errorf("%d cards, want %d", got, pastShown+2)
	}
}

// TestGenreFilterUnion: every card of « À l'affiche » is under some family, none under one it lacks.
func TestGenreFilterUnion(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := genreGroup(t, ts)
	g := "/g/" + secret
	_, body := b.get(t, g+"?affiche=1")
	var union []string
	for _, f := range families {
		_, body := b.get(t, g+"?affiche=1&genre="+f.Key)
		if ids := cardIDs(body); ids != "" {
			union = append(union, strings.Split(ids, ",")...)
		}
	}
	slices.Sort(union)
	if got := strings.Join(slices.Compact(union), ","); got != cardIDs(body) {
		t.Errorf("union of the families: %q, want %q", got, cardIDs(body))
	}
}

// TestGenreFilterWithoutVenue: an import kept after an unfollow (edited) still gets the genre filter.
func TestGenreFilterWithoutVenue(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := genreGroup(t, ts)
	g := "/g/" + secret
	v := concertValues("Pop rock A", "2026-07-04", "21:00", "Salle A", "", "")
	v.Set("genre", "Pop rock")
	b.postRedirect(t, g+"/concerts/5", v)
	gr, err := ts.store.GroupBySecret(t.Context(), secret)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"salle-a", "salle-b"} {
		if _, err := ts.store.Unfollow(t.Context(), gr.ID, v); err != nil {
			t.Fatal(err)
		}
	}
	_, body := b.get(t, g+"?affiche=1&genre=pop")
	assertLacks(t, body, `aria-label="Annoncé par"`)
	if got, want := cardIDs(body), "5"; got != want {
		t.Errorf("cards %q, want %q", got, want)
	}
	if got, want := genreChips(body), "Rock & métal|Pop & chanson*"; got != want {
		t.Errorf("chips %q, want %q", got, want)
	}
}

// TestGenreFilterAnswers: a no-JS answer or rating returns to the view under its genre, a well-formed key only.
func TestGenreFilterAnswers(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := genreGroup(t, ts)
	g := "/g/" + secret
	_, body := b.get(t, g+"?genre=rock")
	assertContains(t, body, `<input type="hidden" name="genre" value="rock">`)
	for _, tc := range []struct {
		name, path, field, value, back, salle, genre, want string
	}{
		{"list", "1/status", "status", "interested", "list", "", "rock", g + "?genre=rock#c1"},
		{"mine", "1/status", "status", "going", "mine", "", "rock", g + "?mine=1&genre=rock#c1"},
		{"affiche, venue", "5/status", "status", "interested", "affiche", "salle-a", "rock", g + "?affiche=1&salle=salle-a&genre=rock#c5"},
		{"affiche, genre", "7/status", "status", "interested", "affiche", "", "jazz", g + "?affiche=1&genre=jazz#c7"},
		{"affiche, no genre", "3/status", "status", "interested", "affiche", "", "", g + "?affiche=1#c3"},
		{"malformed genre", "4/status", "status", "interested", "affiche", "", "Inconnu!", g + "?affiche=1#c4"},
		// Any well-formed key round-trips: the list ignores one the group has no family for.
		{"unknown genre", "4/status", "status", "interested", "affiche", "", "inconnu", g + "?affiche=1&genre=inconnu#c4"},
		// 60 « œ », the longest genre, give a 120-character key; one more is not a key.
		{"120-character key", "4/status", "status", "interested", "affiche", "", strings.Repeat("oe", 60), g + "?affiche=1&genre=" + strings.Repeat("oe", 60) + "#c4"},
		{"121-character key", "4/status", "status", "interested", "affiche", "", strings.Repeat("oe", 60) + "x", g + "?affiche=1#c4"},
		// Its only answer cleared, the import leaves the list: followed to « À l'affiche », under the genre.
		{"leaving the list", "5/status", "status", "", "list", "", "rock", g + "?affiche=1&genre=rock#c5"},
		{"rating, list", "2/rating", "rating", "liked", "list", "", "jazz", g + "?past=all&genre=jazz#c2"},
		{"rating, mine", "2/rating", "rating", "loved", "mine", "", "jazz", g + "?mine=1&past=all&genre=jazz#c2"},
		{"rating, concert page", "2/rating", "rating", "liked", "concert", "", "jazz", g + "/concerts/2"},
	} {
		resp, _ := b.post(t, g+"/concerts/"+tc.path, url.Values{tc.field: {tc.value}, "back": {tc.back}, "salle": {tc.salle}, "genre": {tc.genre}})
		if loc := location(t, resp); loc != tc.want {
			t.Errorf("%s: Location = %q, want %q", tc.name, loc, tc.want)
		}
	}
	// Under htmx, the swapped block keeps the genre for the next answer or rating.
	for _, tc := range [][3]string{{"1/status", "status", "going"}, {"2/rating", "rating", "liked"}} {
		body := htmxPost(t, b, g+"/concerts/"+tc[0], url.Values{tc[1]: {tc[2]}, "back": {"list"}, "genre": {"rock"}})
		assertContains(t, body, `<input type="hidden" name="genre" value="rock">`)
	}
}

// TestGenreFilterKinds: a member's genre that no family matches makes its own filter, labelled
// as on the group's oldest concert with that key, gone with its last concert.
func TestGenreFilterKinds(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	// 1 « randonnée » (older), 2 Jazz, 3 « Randonnée » (earlier date), 4 Rock, mixed with a hike.
	for _, c := range [][3]string{{"Rando 1", "2026-07-10", "randonnée"}, {"Jazzman", "2026-07-02", "Jazz"},
		{"Rando 2", "2026-07-01", "Randonnée"}, {"Rocker", "2026-07-03", "Rock, Randonnée"}} {
		v := concertValues(c[0], c[1], "", "V", "", "")
		v.Set("genre", c[2])
		b.postRedirect(t, g+"/concerts", v)
	}
	ts.importInto(t, secret, "salle-a", store.Concert{Artist: "Musique A", Date: "2026-07-04", Venue: "Salle A", Genre: "Musique"})
	b.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {"going"}})
	b.postRedirect(t, g+"/concerts/2/status", url.Values{"status": {"going"}})
	kind := regexp.MustCompile(`<a href="` + regexp.QuoteMeta(g) + `\?genre=randonnee"><span class="swatch (fam-k[0-3])" aria-hidden="true"></span>randonnée</a>`)
	for _, tc := range []struct{ name, query, cards, chips string }{
		{"list", "", "3,2,4,1", "Rock & métal|Jazz & monde|randonnée"},
		{"the kind", "?genre=randonnee", "3,1", "Rock & métal|Jazz & monde|randonnée*"},
		{"mine", "?mine=1", "2,1", "Jazz & monde|randonnée"},
		{"mine, the kind", "?mine=1&genre=randonnee", "1", "Jazz & monde|randonnée*"},
		// Imports make no chip: « Musique » stays « Autres ».
		{"affiche", "?affiche=1&genre=autres", "5", "Rock & métal|Jazz & monde|randonnée|Autres*"},
	} {
		_, body := b.get(t, g+tc.query)
		if got := cardIDs(body); got != tc.cards {
			t.Errorf("%s: cards %q, want %q", tc.name, got, tc.cards)
		}
		if got := genreChips(body); got != tc.chips {
			t.Errorf("%s: chips %q, want %q", tc.name, got, tc.chips)
		}
		if got, want := pickerSummary(body, "Genre"), chipsSummary(tc.chips); got != want {
			t.Errorf("%s: summary %q, want %q", tc.name, got, want)
		}
		if tc.query == "" {
			m := kind.FindStringSubmatch(body)
			if m == nil {
				t.Fatalf("%s: no chip for the kind in:\n%s", tc.name, pickerNav(body, "Genre"))
			}
			// The hikes' stubs share the chip's tone; the mixed one stays rock.
			assertContains(t, body, `<article class="card" id="c3">`+"\n"+`<div class="stub `+m[1]+`"`,
				`<article class="card" id="c4">`+"\n"+`<div class="stub fam-rock"`)
		}
	}

	// An answer keeps the kind, htmx or not; clearing the only hike of « Mes sorties » keeps it selected.
	body := htmxPost(t, b, g+"/concerts/3/status", url.Values{"status": {"interested"}, "back": {"list"}, "genre": {"randonnee"}})
	assertContains(t, body, `<input type="hidden" name="genre" value="randonnee">`)
	resp, _ := b.post(t, g+"/concerts/1/status", url.Values{"status": {""}, "back": {"mine"}, "genre": {"randonnee"}})
	if got, want := location(t, resp), g+"?mine=1&genre=randonnee#c1"; got != want {
		t.Fatalf("Location = %q, want %q", got, want)
	}
	_, body = b.get(t, g+"?mine=1&genre=randonnee")
	if got, want := genreChips(body), "Jazz & monde|randonnée*"; got != want {
		t.Errorf("mine after the clear: chips %q, want %q", got, want)
	}
	if got := pickerSummary(body, "Genre"); got != "Genre\u202f: randonnée" {
		t.Errorf("mine after the clear: summary %q", got)
	}

	// Gone with its last concert (the mixed one never made it): the key is then ignored.
	for _, id := range []string{"1", "3"} {
		b.postRedirect(t, g+"/concerts/"+id+"/delete", nil)
	}
	_, body = b.get(t, g+"?genre=randonnee")
	if got, want := genreChips(body), "Rock & métal|Jazz & monde"; got != want {
		t.Errorf("after the deletes: chips %q, want %q", got, want)
	}
	if got, want := cardIDs(body), "2,4"; got != want {
		t.Errorf("after the deletes: cards %q, want %q", got, want)
	}
	if got := pickerSummary(body, "Genre"); got != "Genre\u202f: tous" {
		t.Errorf("after the deletes: summary %q", got)
	}
}
