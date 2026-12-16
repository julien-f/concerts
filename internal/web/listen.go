package web

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"concerts/internal/store"
	"concerts/internal/validate"
)

// listenLink is a pill worded by listenLabel (« Écouter », « Bande-annonce »…): the artist's own
// link, else a YouTube search; Name is "" when the concert has a single artist.
type listenLink struct{ Label, Name, URL, Platform string }

// listenLinks gives one link per artist (or title) of the line-up (validate.Lineup).
func listenLinks(c store.Concert) []listenLink {
	label, search := listenLabel(c)
	own := listenByArtist(c.Listen)
	var links []listenLink
	for _, a := range validate.Lineup(c.Artist) {
		l := listenLink{label, a, own[strings.ToLower(a)], ""}
		if l.Platform = validate.Platform(l.URL); l.Platform == "" {
			l.URL, l.Platform = "https://www.youtube.com/results?search_query="+url.QueryEscape(a+search), "YouTube"
		}
		links = append(links, l)
	}
	if len(links) == 1 {
		links[0].Name = ""
	}
	return links
}

// musicWords name music in a genre no musical family matches: imports' « Musique, Théâtre »,
// « Ciné Concert », « Cabaret musical ».
var musicWords = foldKeywords([]family{{keywords: []string{"concert", "concerts", "musique", "musiques",
	"musical", "musicale", "musicaux", "musicales"}}})[0]

// listenLabel words c's pills by its genre's families, with what its YouTube search adds to the
// title: a musical family or a genre naming music (« Musique, Théâtre », « Ciné-concert ») wins,
// so a concert is never downgraded, then cinema, then a show; no genre, « Autres » or a member's
// kind alone (« Bal folk ») keep « Écouter ».
func listenLabel(c store.Concert) (label, search string) {
	fams := genreFamilies(c.Genre, c.Source == "")
	has := func(key string) bool { return slices.ContainsFunc(fams, func(f family) bool { return f.Key == key }) }
	music := slices.ContainsFunc(fams, func(f family) bool {
		return !f.Dynamic && f.Key != otherFamily && f.Key != "cinema" && f.Key != "scene"
	}) || musicWords.matches([]string{genreWords(c.Genre)})
	switch {
	case music:
	case has("cinema"):
		return "Bande-annonce", " bande-annonce"
	case has("scene"):
		return "Voir un extrait", " extrait"
	}
	return "Écouter", ""
}

// listenByArtist maps lowercased artist names to their link in store.Concert.Listen.
func listenByArtist(listen string) map[string]string {
	m := map[string]string{}
	for _, l := range validate.ParseListen(listen) {
		m[strings.ToLower(l.Artist)] = l.URL
	}
	return m
}

// listenInput is one artist's link in the form's « Liens d'écoute ».
type listenInput struct {
	N             int // the artist's place in the line-up, from 1
	Artist, Value string
	Error         string
	Autofocus     bool
	DescribedBy   string // the prefill outcome
}

// listenInputs gives one input per artist of c's line-up, with its link and its error in errs.
func listenInputs(c store.Concert, errs map[string]string) []listenInput {
	own := listenByArtist(c.Listen)
	var in []listenInput
	for i, a := range validate.Lineup(c.Artist) {
		n := i + 1
		in = append(in, listenInput{N: n, Artist: strings.ToValidUTF8(a, "\uFFFD"), Value: strings.ToValidUTF8(own[strings.ToLower(a)], "\uFFFD"),
			Error: errs[fmt.Sprintf("listen-%d", n)]})
	}
	return in
}

// fillListen gives the form's artists left without a link their link in src (as
// store.Concert.Listen); it returns the first input filled, -1 if none.
func fillListen(f *concertForm, src string) int {
	theirs := listenByArtist(src)
	first := -1
	for i := range f.Listen {
		if l := &f.Listen[i]; l.Value == "" && theirs[strings.ToLower(l.Artist)] != "" {
			l.Value = theirs[strings.ToLower(l.Artist)]
			if first < 0 {
				first = i
			}
		}
	}
	return first
}

// formListen reads the form's « Liens d'écoute » as store.Concert.Listen, empty links left out.
// Whitespace is dropped from links, as browsers do in url inputs: a tab or line feed would break the lines.
func formListen(f url.Values) string {
	artists, links := f["listen_artist"], f["listen"]
	var ls []validate.Listen
	for i := range min(len(artists), len(links)) {
		if u := strings.Join(strings.Fields(links[i]), ""); u != "" {
			ls = append(ls, validate.Listen{Artist: strings.Join(strings.Fields(artists[i]), " "), URL: u})
		}
	}
	return validate.JoinListen(ls)
}

// listenText is store.Concert.Listen as the history shows it.
func listenText(listen string) string {
	var parts []string
	for _, l := range validate.ParseListen(listen) {
		parts = append(parts, l.Artist+" : "+l.URL)
	}
	return strings.Join(parts, " ; ")
}

// listenFields is the add and edit form as it would be with ?artist=, whose « Liens d'écoute »
// htmx swaps in when « Quoi » changes: one input per artist, the links typed kept by name.
func (s *server) listenFields(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	q := r.URL.Query()
	// Whitespace collapsed as formListen does, so links are found by name.
	artist := strings.Join(strings.Fields(q.Get("artist")), " ")
	s.render(w, r, http.StatusOK, "form", newConcertForm(gr, store.Concert{Artist: artist, Listen: formListen(q)}, nil))
}
