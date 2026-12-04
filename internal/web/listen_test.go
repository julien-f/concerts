package web

import (
	"net/http"
	"net/url"
	"testing"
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
		`<p id="listen-2-error" class="error">Lien non reconnu`)

	// An artist leaving the line-up takes its link away; the history says so, and going back restores it.
	b.postRedirect(t, g+"/concerts/1", listenForm("Kneecap", "Fontaines D.C.", spotify, "Kneecap", "https://soundcloud.com/kneecap"))
	_, body = b.follow(t, g+"/concerts/1")
	assertContains(t, body, `href="https://soundcloud.com/kneecap" rel="noopener noreferrer"><svg class="icon" aria-hidden="true"><use href="#i-play"/></svg>Écouter <span class="platform"><span class="visually-hidden">sur </span>SoundCloud</span></a>`)
	assertLacks(t, body, spotify)
	_, body = b.get(t, g+"/concerts/1/history")
	assertContains(t, body, "Liens d&#39;écoute", "Fontaines D.C. : "+spotify, "Kneecap : https://soundcloud.com/kneecap")
	b.postRedirect(t, g+"/concerts/1/revisions/1/revert", url.Values{})
	_, body = b.follow(t, g+"/concerts/1")
	assertContains(t, body, want...)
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
