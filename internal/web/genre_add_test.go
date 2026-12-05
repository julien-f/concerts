package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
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
				assertContains(t, body, "Genre invalide")
			}
			want := tt.genre
			if tt.location == "/concerts/1?saved=1" {
				want = "Jazz"
			}
			if want != "" && !tt.deleted {
				_, body = lea.follow(t, g+"/concerts/1")
				assertContains(t, body, `<p class="meta genre">`+want+`</p>`)
			}
		})
	}
}

// TestAddGenreBanner: the banner after adding a genre names its families, and offers to undo it.
func TestAddGenreBanner(t *testing.T) {
	t.Parallel()
	for genre, want := range map[string]string{
		"Jazz":     "Genre ajouté, rangé dans « Jazz &amp; monde ».",
		"Pop rock": "Genre ajouté, rangé dans « Rock &amp; métal » et « Pop &amp; chanson ».",
		"Tremplin": "Genre ajouté. Il reste dans « Autres » : aucune famille ne le reconnaît.",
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
}

// TestAddGenreForm: the form shows to a member while the genre is empty, never on the public card.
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
