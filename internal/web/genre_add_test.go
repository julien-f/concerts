package web

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"concerts/internal/store"
)

// TestAddGenre: the concert page's « Genre » form sets a missing genre alone.
func TestAddGenre(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		date     string // of concert 1, by hand
		genre    string // of concert 1
		deleted  bool
		path     string // under /g/<secret>, default /concerts/1/genre
		anon     bool   // no member chosen
		posted   string
		status   int
		location string // under /g/<secret>, for a 303
	}{
		{name: "valid", posted: "  Jazz ", status: http.StatusSeeOther, location: "/concerts/1?saved=1"},
		{name: "past concert", date: "2026-05-01", posted: "Jazz", status: http.StatusSeeOther, location: "/concerts/1?saved=1"},
		{name: "empty", posted: "", status: http.StatusUnprocessableEntity},
		{name: "blank", posted: " \t ", status: http.StatusUnprocessableEntity},
		{name: "too long", posted: strings.Repeat("é", 61), status: http.StatusUnprocessableEntity},
		{name: "already a genre", genre: "Rock", posted: "Jazz", status: http.StatusSeeOther, location: "/concerts/1"},
		{name: "deleted", deleted: true, posted: "Jazz", status: http.StatusNotFound},
		{name: "another group's concert", path: "/concerts/2/genre", posted: "Jazz", status: http.StatusNotFound},
		{name: "non-numeric id", path: "/concerts/abc/genre", posted: "Jazz", status: http.StatusNotFound},
		{name: "no member chosen", anon: true, posted: "Jazz", status: http.StatusSeeOther, location: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ts := newTestServer(t)
			lea, secret := ts.member(t, "Léa")
			g := "/g/" + secret
			date := "2026-07-01"
			if tt.date != "" {
				date = tt.date
			}
			form := concertValues("A", date, "", "V", "", "")
			form.Set("genre", tt.genre)
			lea.postRedirect(t, g+"/concerts", form)
			if tt.deleted {
				lea.postRedirect(t, g+"/concerts/1/delete", nil)
			}
			other, otherSecret := ts.member(t, "Tom")
			other.postRedirect(t, "/g/"+otherSecret+"/concerts", validConcert())
			b := lea
			if tt.anon {
				b = ts.browser(t)
				b.get(t, g) // the group's cookie, no first name
			}
			path := "/concerts/1/genre"
			if tt.path != "" {
				path = tt.path
			}
			resp, body := b.post(t, g+path, url.Values{"genre": {tt.posted}})
			if resp.StatusCode != tt.status {
				t.Fatalf("status = %d, want %d; body:\n%s", resp.StatusCode, tt.status, body)
			}
			if tt.status == http.StatusSeeOther {
				if got := location(t, resp); got != g+tt.location {
					t.Errorf("Location = %q, want %q", got, g+tt.location)
				}
			}
			if tt.status == http.StatusUnprocessableEntity {
				assertContains(t, body, "Genre invalide", "Indique un genre (60 caractères au plus).")
			}
			want := tt.genre
			if tt.location == "/concerts/1?saved=1" {
				want = "Jazz"
			}
			if want != "" && !tt.deleted {
				_, body = lea.follow(t, g+"/concerts/1")
				assertContains(t, body, "<dt>Genre</dt>\n<dd>"+want+"</dd>")
			}
		})
	}
}

// TestAddGenreTwice: a double tap on « Ajouter » keeps the banner and its « Annuler », which
// only the member who added the genre gets.
func TestAddGenreTwice(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	c1 := g + "/concerts/1"
	lea.postRedirect(t, g+"/concerts", validConcert())
	lea.post(t, c1+"/genre", url.Values{"genre": {"Jazz"}})
	resp, _ := lea.post(t, c1+"/genre", url.Values{"genre": {"Jazz"}})
	if got := location(t, resp); got != c1+"?saved=1" {
		t.Errorf("second tap: Location = %q, want ?saved=1", got)
	}
	tom := ts.browser(t)
	tom.join(t, secret, "Tom")
	resp, _ = tom.post(t, c1+"/genre", url.Values{"genre": {"Rock"}})
	if got := location(t, resp); got != c1 {
		t.Errorf("another member: Location = %q, want the concert page", got)
	}
}

// genreImport is a member's group with one import, concert 1, without a genre, dated date.
func genreImport(t *testing.T, ts *testServer, date string) (*browser, string) {
	t.Helper()
	lea, secret := ts.member(t, "Léa")
	ts.importInto(t, secret, "src", store.Concert{Artist: "A", Date: date, Venue: "V"})
	return lea, secret
}

// TestRevertGenre: going back before a genre-only revision restores the genre alone, the
// venue's later updates kept and still coming; after a full edit, a revert works as any other.
func TestRevertGenre(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := genreImport(t, ts, "2026-07-01")
	g := "/g/" + secret
	c1 := g + "/concerts/1"
	revert := func(rev string) string { return c1 + "/revisions/" + rev + "/revert" }
	lea.postRedirect(t, c1+"/genre", url.Values{"genre": {"Jazz"}})
	ts.importInto(t, secret, "src", store.Concert{Artist: "A", Date: "2026-07-02", Venue: "V"})

	resp, _ := lea.post(t, revert("1"), nil)
	if got := location(t, resp); got != c1+"?reverted=2" {
		t.Fatalf("after « Annuler »: Location = %q, want ?reverted=2", got)
	}
	if rev, err := ts.store.Revision(t.Context(), 1, 1, 2); err != nil || !rev.GenreOnly {
		t.Errorf("« Annuler »'s revision = %+v, %v; want genre only", rev, err)
	}
	_, body := lea.follow(t, c1+"?reverted=2")
	assertContains(t, body, "Version rétablie.", `<time datetime="2026-07-02">`, `id="genre-new"`)
	assertLacks(t, body, "<dt>Genre</dt>")
	ts.importInto(t, secret, "src", store.Concert{Artist: "A", Date: "2026-07-03", Venue: "V"})
	_, body = lea.follow(t, c1)
	assertContains(t, body, `<time datetime="2026-07-03">`)

	_, body = lea.postRedirect(t, revert("2"), nil)
	assertContains(t, body, "Version rétablie.", `<time datetime="2026-07-03">`, "<dt>Genre</dt>\n<dd>Jazz</dd>")
	ts.importInto(t, secret, "src", store.Concert{Artist: "A", Date: "2026-07-04", Venue: "V"})
	_, body = lea.follow(t, c1)
	assertContains(t, body, `<time datetime="2026-07-04">`, "<dt>Genre</dt>\n<dd>Jazz</dd>")

	// A full edit after it: going back before the genre is an ordinary revert, and the row stays the group's.
	form := concertValues("A", "2026-07-04", "20:00", "V", "", "")
	form.Set("genre", "Jazz")
	lea.postRedirect(t, c1, form)
	_, body = lea.postRedirect(t, revert("3"), nil) // its values, as before it: 3 July, no genre
	assertContains(t, body, "Version rétablie.", `<time datetime="2026-07-03">`)
	assertLacks(t, body, "20 h", "<dt>Genre</dt>")
	ts.importInto(t, secret, "src", store.Concert{Artist: "A", Date: "2026-07-05", Venue: "V"})
	_, body = lea.follow(t, c1)
	assertContains(t, body, `<time datetime="2026-07-03">`)
}

// TestGenreHistory: a genre-only revision lists the genre alone, the venue's later updates
// being no member's edit; a full edit after it lists what it changed.
func TestGenreHistory(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := genreImport(t, ts, "2026-07-01")
	c1 := "/g/" + secret + "/concerts/1"
	lea.postRedirect(t, c1+"/genre", url.Values{"genre": {"Jazz"}})
	ts.importInto(t, secret, "src", store.Concert{Artist: "A", Date: "2026-07-02", Venue: "V"})
	_, body := lea.follow(t, c1+"/history")
	assertContains(t, body, "Léa · ", diffLine("Genre", "", "Jazz"))
	assertLacks(t, body, "Date :")

	form := concertValues("A", "2026-07-02", "20:00", "V", "", "")
	form.Set("genre", "Jazz")
	lea.postRedirect(t, c1, form)
	_, body = lea.follow(t, c1+"/history")
	assertOrder(t, body, diffLine("Heure", "", "20 h"), diffLine("Genre", "", "Jazz"))
	assertLacks(t, body, "Date :")
}

// TestAddGenreBanner: the banner after adding a genre names its families, and offers to undo it.
func TestAddGenreBanner(t *testing.T) {
	t.Parallel()
	for genre, want := range map[string]string{
		"Jazz":     "Genre ajouté, rangé dans « Jazz &amp; monde ».",
		"Pop rock": "Genre ajouté, rangé dans « Rock &amp; métal » et « Pop &amp; chanson ».",
		// A member's concert: a new kind of outing makes its own family.
		"Randonnée": "Genre ajouté, rangé dans « Randonnée ».",
		"???":       "Genre ajouté. Il reste dans « Autres » : aucune famille ne le reconnaît.",
	} {
		t.Run(genre, func(t *testing.T) {
			t.Parallel()
			ts := newTestServer(t)
			lea, secret := ts.member(t, "Léa")
			g := "/g/" + secret
			lea.postRedirect(t, g+"/concerts", validConcert())
			_, body := lea.postRedirect(t, g+"/concerts/1/genre", url.Values{"genre": {genre}})
			assertContains(t, body, "<title>Genre ajouté – ", want, `action="`+g+`/concerts/1/revisions/1/revert"`)
			assertLacks(t, body, "Modifications enregistrées.", `id="genre-new"`)
		})
	}
	// An older « randonnée »: the banner names the kind as the group labels it.
	t.Run("group label", func(t *testing.T) {
		t.Parallel()
		ts := newTestServer(t)
		lea, secret := ts.member(t, "Léa")
		g := "/g/" + secret
		older := concertValues("Rando", "2026-07-01", "", "V", "", "")
		older.Set("genre", "randonnée")
		lea.postRedirect(t, g+"/concerts", older)
		lea.postRedirect(t, g+"/concerts", validConcert())
		_, body := lea.postRedirect(t, g+"/concerts/2/genre", url.Values{"genre": {"Randonnée"}})
		assertContains(t, body, "Genre ajouté, rangé dans « randonnée ».")
	})
}

// TestEditGenreBanner: « Modifier » changing only an import's genre gets the « Genre ajouté »
// banner too, still once a sync moved the date after the save.
func TestEditGenreBanner(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := genreImport(t, ts, "2026-07-01")
	c1 := "/g/" + secret + "/concerts/1"
	form := concertValues("A", "2026-07-01", "", "V", "", "")
	form.Set("genre", "Jazz")
	resp, _ := lea.post(t, c1, form)
	if got := location(t, resp); got != c1+"?saved=1" {
		t.Fatalf("Location = %q, want ?saved=1", got)
	}
	want := "Genre ajouté, rangé dans « Jazz &amp; monde »."
	_, body := lea.follow(t, c1+"?saved=1")
	assertContains(t, body, want, `action="`+c1+`/revisions/1/revert"`)
	assertLacks(t, body, "Modifications enregistrées.")

	ts.importInto(t, secret, "src", store.Concert{Artist: "A", Date: "2026-07-02", Venue: "V"})
	_, body = lea.follow(t, c1+"?saved=1")
	assertContains(t, body, `<time datetime="2026-07-02">`, want, `action="`+c1+`/revisions/1/revert"`)
	assertLacks(t, body, "Modifications enregistrées.")
}

// TestAddGenreForm:the form shows to a member while the genre is empty, never on the public card.
func TestAddGenreForm(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	lea.postRedirect(t, g+"/concerts", validConcert())
	_, body := lea.follow(t, g+"/concerts/1")
	assertContains(t, body, `<form method="post" action="`+g+`/concerts/1/genre" id="genre-new"`,
		`list="genres" required maxlength="60" autocomplete="off" aria-describedby="genre-hint"`,
		`<p id="genre-hint" class="hint">Pour le filtre par genre</p>`, `<option value="Musiques du monde">`)
	assertOrder(t, body, `<div class="facts">`, `id="genre-new"`, `<div class="side">`)

	public := ts.concertURL(t, secret, 1)
	_, body = ts.browser(t).get(t, public)
	assertLacks(t, body, "genre-new")
	noName := ts.browser(t)
	noName.get(t, g)
	_, body = noName.get(t, public)
	assertContains(t, body, "Choisis ton nom pour répondre")
	assertLacks(t, body, "genre-new")

	// A plain edit keeps its banner.
	form := validConcert()
	form.Set("genre", "Jazz")
	form.Set("time", "20:00")
	_, body = lea.postRedirect(t, g+"/concerts/1", form)
	assertContains(t, body, "Modifications enregistrées.")
	assertLacks(t, body, "Genre ajouté", "genre-new")
}

// TestGenreChoices: the add and edit forms and the concert page's « Genre » offer the suggestions,
// then the group's new kinds of outings, each once, a deleted concert's left out.
func TestGenreChoices(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	// 1 without genre, then 2 Randonnée, 3 randonnée, 4 Théâtre, 5 Rock and Pique-nique, 6 Zumba (deleted).
	lea.postRedirect(t, g+"/concerts", validConcert())
	for i, genre := range []string{"Randonnée", "randonnée", "Théâtre", "Rock, Pique-nique", "Zumba"} {
		v := concertValues(fmt.Sprint("Sortie ", i), fmt.Sprintf("2026-07-%02d", 2+i), "", "V", "", "")
		v.Set("genre", genre)
		lea.postRedirect(t, g+"/concerts", v)
	}
	lea.postRedirect(t, g+"/concerts/6/delete", nil)
	// 7, an import: its genre never makes a kind, so it is offered none.
	ts.importInto(t, secret, "src", store.Concert{Artist: "Imp", Date: "2026-07-20", Venue: "V"})
	genres := func(body string) []string {
		list := regexp.MustCompile(`(?s)<datalist id="genres">.*?</datalist>`).FindString(body)
		var got []string
		for _, m := range regexp.MustCompile(`<option value="([^"]*)">`).FindAllStringSubmatch(list, -1) {
			got = append(got, m[1])
		}
		return got
	}
	for _, path := range []string{"/concerts/new", "/concerts/1/edit", "/concerts/1", "/concerts/7/edit", "/concerts/7"} {
		_, body := lea.follow(t, g+path)
		want := slices.Concat(genreSuggestions, []string{"Randonnée"})
		if strings.HasPrefix(path, "/concerts/7") {
			want = genreSuggestions
		}
		if got := genres(body); !slices.Equal(got, want) {
			t.Errorf("%s: genres %q, want %q", path, got, want)
		}
	}
	// The import's edit form back with an error, and after « Relire la billetterie ».
	bad := concertValues("Imp", "", "", "V", "", "")
	if _, body := lea.post(t, g+"/concerts/7", bad); !slices.Equal(genres(body), genreSuggestions) {
		t.Errorf("import's edit with an error: genres %q", genres(body))
	}
	bad.Set("ticket_url", "javascript:alert(1)")
	if _, body := lea.post(t, g+"/concerts/7/refresh", bad); !slices.Equal(genres(body), genreSuggestions) {
		t.Errorf("import's refresh: genres %q", genres(body))
	}
	// The browser's own history would hide the group's list.
	_, body := lea.follow(t, g+"/concerts/new")
	assertContains(t, body, `id="genre" name="genre" type="text" value="" maxlength="60" autocomplete="off" list="genres"`)
}
