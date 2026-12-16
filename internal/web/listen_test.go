package web

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"concerts/internal/store"
	"concerts/internal/validate"
)

// listenForm is a concert form with links for the artists of artist, in order ("" for none).
func listenForm(artist string, pairs ...string) url.Values {
	f := concertValues(artist, "2026-06-13", "", "Zénith", "", "")
	for i := 0; i+1 < len(pairs); i += 2 {
		f.Add("listen_artist", pairs[i])
		f.Add("listen", pairs[i+1])
	}
	return f
}

func TestListenLinks(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	spotify := "https://open.spotify.com/artist/5S5ZoCXCnLQGvVxLeUMXgi"

	b.postRedirect(t, g+"/concerts", listenForm("Fontaines D.C. + Kneecap", "Fontaines D.C.", " "+spotify+" ", "Kneecap", ""))
	pill := `<svg class="icon" aria-hidden="true"><use href="#i-play"/></svg><span class="visually-hidden">Écouter </span>`
	want := []string{
		`href="` + spotify + `" rel="noopener noreferrer">` + pill + `Fontaines D.C. <span class="platform"><span class="visually-hidden">sur </span>Spotify</span></a>`,
		`href="https://www.youtube.com/results?search_query=Kneecap" rel="noopener noreferrer">` + pill + `Kneecap <span class="platform"><span class="visually-hidden">sur </span>YouTube</span></a>`,
	}
	_, body := b.follow(t, g+"/concerts/1")
	assertContains(t, body, want...)
	// The public card shows the same pills.
	_, body = ts.get(t, ts.concertURL(t, secret, 1))
	assertContains(t, body, want...)

	// The edit form: one input per artist, beside its name.
	_, body = b.get(t, g+"/concerts/1/edit")
	assertContains(t, body,
		`<div id="listen-fields">`,
		`<input type="hidden" name="listen_artist" value="Fontaines D.C.">
<label for="listen-1">Fontaines D.C.</label>
<input id="listen-1" name="listen" type="url" value="`+spotify+`" maxlength="2000" inputmode="url">`,
		`<input id="listen-2" name="listen" type="url" value="" maxlength="2000" inputmode="url">`,
		`data-hx-get="`+g+`/concerts/listen" data-hx-trigger="change" data-hx-include="#listen-fields"`)

	// A link to no listening site: 422, the error by its input, focused, everything kept.
	bad := listenForm("Fontaines D.C. + Kneecap", "Fontaines D.C.", spotify, "Kneecap", "https://example.com/kneecap")
	resp, body := b.post(t, g+"/concerts/1", bad)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("invalid link: status = %d, want 422", resp.StatusCode)
	}
	assertContains(t, body,
		`value="`+spotify+`"`,
		`<input id="listen-2" name="listen" type="url" value="https://example.com/kneecap" maxlength="2000" inputmode="url" aria-invalid="true" aria-describedby="listen-2-error" autofocus>`,
		`<p id="listen-2-error" class="error">Lien non reconnu`, "Vimeo ou Dailymotion.")

	// An artist leaving the line-up takes its link away; the history says so, and going back restores it.
	b.postRedirect(t, g+"/concerts/1", listenForm("Kneecap", "Fontaines D.C.", spotify, "Kneecap", "https://soundcloud.com/kneecap"))
	_, body = b.follow(t, g+"/concerts/1")
	assertContains(t, body, `href="https://soundcloud.com/kneecap" rel="noopener noreferrer"><svg class="icon" aria-hidden="true"><use href="#i-play"/></svg>Écouter <span class="platform"><span class="visually-hidden">sur </span>SoundCloud</span></a>`)
	assertLacks(t, body, spotify)
	_, body = b.get(t, g+"/concerts/1/history")
	assertContains(t, body, "Liens d&#39;écoute ou vidéo", "Fontaines D.C. : "+spotify, "Kneecap : https://soundcloud.com/kneecap")
	b.postRedirect(t, g+"/concerts/1/revisions/1/revert", url.Values{})
	_, body = b.follow(t, g+"/concerts/1")
	assertContains(t, body, want...)
}

// TestListenLabels: a pill is worded by the genre's family, a music family winning, and searches
// the title with what fits a film or a show.
func TestListenLabels(t *testing.T) {
	t.Parallel()
	yt := "https://www.youtube.com/results?search_query="
	vimeo := validate.JoinListen([]validate.Listen{{Artist: "Anatomie d'une chute", URL: "https://vimeo.com/1"}})
	for _, tc := range []struct {
		name                 string
		c                    store.Concert
		label, names, search string // names and searches of the pills, joined by "|"
	}{
		{"no genre", store.Concert{Artist: "Zaz"}, "Écouter", "", yt + "Zaz"},
		{"rock", store.Concert{Artist: "Zaz", Genre: "Rock"}, "Écouter", "", yt + "Zaz"},
		{"import's odd token", store.Concert{Artist: "Zaz", Genre: "Musique", Source: "salle"}, "Écouter", "", yt + "Zaz"},
		{"film", store.Concert{Artist: "Anatomie d'une chute", Genre: "Cinéma"}, "Bande-annonce", "",
			yt + "Anatomie+d%27une+chute+bande-annonce"},
		{"play", store.Concert{Artist: "Le Misanthrope", Genre: "Théâtre"}, "Voir un extrait", "", yt + "Le+Misanthrope+extrait"},
		{"music wins over a show", store.Concert{Artist: "Zaz", Genre: "Jazz, Théâtre"}, "Écouter", "", yt + "Zaz"},
		{"cinema wins over a show", store.Concert{Artist: "Nosferatu", Genre: "Cinéma, Théâtre"}, "Bande-annonce", "",
			yt + "Nosferatu+bande-annonce"},
		{"own link on a film", store.Concert{Artist: "Anatomie d'une chute", Genre: "Cinéma", Listen: vimeo}, "Bande-annonce", "",
			"https://vimeo.com/1"},
		{"split title", store.Concert{Artist: "Roméo + Juliette", Genre: "Film"}, "Bande-annonce", "Roméo|Juliette",
			yt + "Rom%C3%A9o+bande-annonce|" + yt + "Juliette+bande-annonce"},
		{"accents and ampersand", store.Concert{Artist: "Été & co", Genre: "Théâtre"}, "Voir un extrait", "",
			yt + "%C3%89t%C3%A9+%26+co+extrait"},
		// A show whose genre names music is a concert: production imports « Musique, Théâtre », « Ciné Concert ».
		{"musical show", store.Concert{Artist: "Zaz", Genre: "Musique, Théâtre", Source: "salle"}, "Écouter", "", yt + "Zaz"},
		{"ciné-concert", store.Concert{Artist: "Zaz", Genre: "Ciné Concert", Source: "salle"}, "Écouter", "", yt + "Zaz"},
		{"récit-concert", store.Concert{Artist: "Zaz", Genre: "Récit-concert"}, "Écouter", "", yt + "Zaz"},
		{"cabaret musical", store.Concert{Artist: "Zaz", Genre: "Cabaret musical drag", Source: "salle"}, "Écouter", "", yt + "Zaz"},
		{"film scores", store.Concert{Artist: "Zaz", Genre: "Musiques de films"}, "Écouter", "", yt + "Zaz"},
		{"member's kind", store.Concert{Artist: "Tour du Moucherotte", Genre: "Randonnée"}, "Écouter", "",
			yt + "Tour+du+Moucherotte"},
		{"member's bal folk", store.Concert{Artist: "Bal de la Bobine", Genre: "Bal folk"}, "Écouter", "", yt + "Bal+de+la+Bobine"},
	} {
		var labels, names, urls []string
		for _, l := range listenLinks(tc.c) {
			labels, names, urls = append(labels, l.Label), append(names, l.Name), append(urls, l.URL)
		}
		if got := strings.Join(slices.Compact(labels), "|"); got != tc.label {
			t.Errorf("%s: label %q, want %q", tc.name, got, tc.label)
		}
		if got := strings.Join(names, "|"); got != tc.names {
			t.Errorf("%s: names %q, want %q", tc.name, got, tc.names)
		}
		if got := strings.Join(urls, "|"); got != tc.search {
			t.Errorf("%s: links %q, want %q", tc.name, got, tc.search)
		}
	}
}

// TestListenLabelPages: the member and public pages show a film's label as text, and a two-title
// play's before each name for screen readers only.
func TestListenLabelPages(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	icon := `<svg class="icon" aria-hidden="true"><use href="#i-play"/></svg>`
	for i, tc := range []struct{ artist, genre, want string }{
		{"Anatomie d'une chute", "Cinéma", icon + `Bande-annonce <span class="platform">`},
		{"Roméo + Juliette", "Théâtre", icon + `<span class="visually-hidden">Voir un extrait </span>Juliette <span class="platform">`},
	} {
		f := listenForm(tc.artist)
		f.Set("genre", tc.genre)
		b.postRedirect(t, g+"/concerts", f)
		id := int64(i + 1)
		_, body := b.follow(t, fmt.Sprintf("%s/concerts/%d", g, id))
		assertContains(t, body, tc.want)
		_, body = ts.get(t, ts.concertURL(t, secret, id))
		assertContains(t, body, tc.want)
	}
}

func TestListenFieldsSwap(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	// Repeated spaces, as typed: the links are still found by name.
	q := url.Values{"artist": {"Zaz  +  Kneecap"}, "listen_artist": {"Fontaines D.C.", "kneecap"},
		"listen": {"https://youtu.be/f", "https://youtu.be/k"}}
	resp, body := b.get(t, "/g/"+secret+"/concerts/listen?"+q.Encode())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	// Inputs follow the new line-up, links kept by name, ignoring case.
	assertContains(t, body,
		`<legend>Liens d'écoute ou vidéo <span class="hint">(facultatif)</span></legend>`,
		`<p class="hint">Spotify, YouTube, SoundCloud, Bandcamp, Deezer, Apple Music, Vimeo, Dailymotion. Sans lien`+nnbsp+`: une recherche YouTube.</p>`,
		`<label for="listen-1">Zaz</label>
<input id="listen-1" name="listen" type="url" value="" maxlength="2000" inputmode="url">`,
		`<label for="listen-2">Kneecap</label>
<input id="listen-2" name="listen" type="url" value="https://youtu.be/k" maxlength="2000" inputmode="url">`)
	assertLacks(t, body, "youtu.be/f")

	// No line-up, no fieldset, but the div htmx swaps stays.
	_, body = b.get(t, "/g/"+secret+"/concerts/listen?artist=")
	assertContains(t, body, `<div id="listen-fields"></div>`)
	assertLacks(t, body, "<fieldset")
}

func TestListenAddedAnyway(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	b.postRedirect(t, g+"/concerts", listenForm("Zaz"))
	// The duplicate warning keeps the link typed, and « Ajouter quand même » saves it.
	f := listenForm("Zaz", "Zaz", "https://youtu.be/z")
	resp, body := b.post(t, g+"/concerts", f)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("duplicate: status = %d, want 422", resp.StatusCode)
	}
	assertContains(t, body, `<input id="listen-1" name="listen" type="url" value="https://youtu.be/z"`)
	f.Set("anyway", "1")
	b.postRedirect(t, g+"/concerts", f)
	_, body = b.follow(t, g+"/concerts/2")
	assertContains(t, body, `href="https://youtu.be/z"`)
}

// listenRefresh is the form of a concert matching /listen's page, its link left empty.
func listenRefresh(page string) url.Values { return listenTyped(page, "") }

// useArtist is « Utiliser » on Artiste, offering another line-up.
func useArtist() url.Values {
	f := concertValues("Mine", "2027-01-25", "", "V", "https://example.com/x", "")
	f.Add("listen_artist", "Mine")
	f.Add("listen", "https://youtu.be/mine")
	f.Set("use", "artist")
	f.Set("source_artist", "Nova Test + Les Hiboux")
	return f
}

// listenTyped is listenRefresh with link typed.
func listenTyped(page, link string) url.Values {
	f := concertValues("Kneecap", "2027-02-01", "20:00", "V", page, "")
	f.Add("listen_artist", "Kneecap")
	f.Add("listen", link)
	return f
}
