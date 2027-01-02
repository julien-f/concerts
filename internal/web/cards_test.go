package web

import (
	"context"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"concerts/internal/store"
)

// « Billets » on a card: upcoming concerts with a ticket link, in every list, sold out included,
// beside the price; never on a past card or the concert page.
func TestCardTicketLink(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t) // 2026-06-01
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	soldOut := concertValues("Complet", "2026-07-01", "", "V", "https://t.example/2", "")
	soldOut.Set("sold_out", "1")
	for _, c := range []url.Values{
		concertValues("Ce soir", "2026-06-01", "", "V", "https://t.example/1", ""), // 1, today
		soldOut, // 2
		concertValues("Sans", "2026-07-02", "", "V", "", ""),                     // 3
		concertValues("Passé", "2026-05-01", "", "V", "https://t.example/4", ""), // 4
	} {
		b.postRedirect(t, g+"/concerts", c)
	}
	ts.importInto(t, secret, "salle-a", store.Concert{Artist: "Importé", Date: "2026-07-03", Venue: "Salle A", TicketURL: "https://t.example/5"})
	link := func(n, artist string) string {
		return `<a class="tickets" href="https://t.example/` + n + `" rel="noopener noreferrer">Billets<span class="visually-hidden"> pour ` + artist + `</span>`
	}
	b.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {"going"}})

	for _, tc := range []struct {
		name, path string
		links      int // « Billets » links on the page
		want       []string
	}{
		{"all: today and sold out, not without a link nor past", g, 2, []string{link("1", "Ce soir"), link("2", "Complet")}},
		{"mine", g + "/mine", 1, []string{link("1", "Ce soir")}},
		{"affiche: every upcoming one", g + "/listings", 3, []string{link("1", "Ce soir"), link("2", "Complet"), link("5", "Importé")}},
		{"concert page", g + "/concerts/2", 0, nil},
	} {
		_, body := b.follow(t, tc.path)
		if n := strings.Count(body, `class="tickets"`); n != tc.links {
			t.Errorf("%s: %d ticket links, want %d", tc.name, n, tc.links)
		}
		assertContains(t, body, tc.want...)
	}

	req := b.postRequest(t, g+"/concerts/2/status", url.Values{"status": {"interested"}, "back": {"list"}})
	req.Header.Set("HX-Request", "true")
	_, body := b.do(t, req)
	// The link sits in the meta line, which an answer's swap leaves alone.
	assertContains(t, body, `<div class="strip">`)
	assertLacks(t, body, `class="tickets"`)
}

// Every filter shares one list: each keeps its own empty message, and only « À l'affiche » lacks the past section.
func TestListEmptyMessages(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t) // 2026-06-01
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	screens := ` <a href="` + g + `/help#screens">À quoi sert chaque écran</a>`
	_, body := b.get(t, g)
	assertContains(t, body, "Aucune sortie pour l'instant. Ajoute la première\u202f!"+screens)
	b.postRedirect(t, g+"/concerts", concertValues("Passé", "2026-05-01", "", "V", "", ""))
	ts.importInto(t, secret, "salle-a", store.Concert{Artist: "Ancien", Date: "2026-05-02", Venue: "Salle A"})
	for _, tc := range []struct{ query, want string }{
		{"", "Aucune sortie à venir. Ajoute la prochaine\u202f!" + screens},
		{"/mine", "Touche « J'y vais » ou « Ça m'intéresse » sur une sortie : elle apparaîtra ici. <a href=\"" + g + "/help\">Comment ça marche</a>"},
		{"/listings", "Rien à l'affiche pour l'instant."},
		{"/listings?new=1", "Rien de nouveau cette semaine."},
		{"/listings?venue=salle-a", "Rien à l'affiche pour salle-a."},
	} {
		_, body := b.get(t, g+tc.query)
		assertContains(t, body, `<p class="empty">`+tc.want+`</p>`)
		switch tc.query {
		case "":
			assertContains(t, body, "Passées (1)")
		case "/mine": // the past is filtered too
		default:
			assertLacks(t, body, "Passés")
		}
	}
	b.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {"going"}})
	_, body = b.get(t, g+"/mine")
	assertContains(t, body, `<p class="empty">Aucune sortie à venir parmi les tiennes.</p>`)
}

// With every venue unfollowed, a new import kept by an edit still gets its « nouveaux » chip,
// without « Annoncé par » before no venue.
func TestAfficheNouveauWithoutVenues(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	ts.importInto(t, secret, "salle-a", store.Concert{Artist: "Premier", Date: "2026-07-01", Venue: "Salle A"})
	ts.clock.Advance(24 * time.Hour)
	ts.importInto(t, secret, "salle-a", store.Concert{Artist: "Neuf", Date: "2026-07-02", Venue: "Salle A"})
	// Both edited, so the unfollow keeps them, the first one dating the venue's first sync.
	b.postRedirect(t, g+"/concerts/1", concertValues("Premier", "2026-07-01", "21:00", "Salle A", "", ""))
	b.postRedirect(t, g+"/concerts/2", concertValues("Neuf", "2026-07-02", "21:00", "Salle A", "", ""))
	gr, err := ts.store.GroupBySecret(ctx, secret)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ts.store.Unfollow(ctx, gr.ID, "salle-a"); err != nil {
		t.Fatal(err)
	}
	_, body := b.get(t, g+"/listings")
	assertContains(t, body, `<a class="filter accent" href="`+g+`/listings?new=1">1 nouvelle sortie cette semaine</a>`)
	assertLacks(t, body, "Annoncé par")
}

// A card's rating buttons show their icon only: the label stays in the button, and a mouse
// gets it as a tooltip; the concert page keeps its labelled buttons, without tooltips.
func TestCardRatingTooltip(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ratingGroup(t, ts)
	g := "/g/" + secret
	_, body := lea.get(t, g+"?past=all")
	assertContains(t, body, `id="c1-loved" name="rating" value="loved" aria-pressed="false" title="J&#39;ai adoré"><svg class="icon" aria-hidden="true"><use href="#i-loved"/></svg><span class="label">J&#39;ai adoré</span><span class="visually-hidden"> pour A</span></button>`)
	assertLacks(t, body, `id="c1-going" name="status" value="" aria-pressed="true" title=`)
	_, body = lea.follow(t, g+"/concerts/1")
	assertContains(t, body, `<span class="label">J&#39;ai adoré</span>`)
	assertLacks(t, body, `title="`)
}

// A card's stub takes its genre family's class: the first family in the genre's order, the filter's
// when the genre has it, none for « Autres »; past cards keep it (the stylesheet fills their stub).
func TestCardStubFamily(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t) // 2026-06-01
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	for _, c := range [][3]string{
		{"Rocker", "2026-07-01", "Rock"},         // 1
		{"Mixte", "2026-07-02", "Pop, Électro"},  // 2
		{"Sans", "2026-07-03", ""},               // 3
		{"Ancien", "2026-05-01", "Jazz, Techno"}, // 4, past
	} {
		v := concertValues(c[0], c[1], "", "V", "", "")
		v.Set("genre", c[2])
		b.postRedirect(t, g+"/concerts", v)
	}
	stub := func(id, class string) string {
		return `<article class="card" id="c` + id + `">` + "\n" + `<div class="stub` + class + `" aria-hidden="true">`
	}
	for _, tc := range []struct {
		name, query string
		want        []string
	}{
		{"family", "", []string{stub("1", " fam-rock"), stub("2", " fam-pop"), stub("4", " fam-jazz")}},
		{"filtered", "?genre=electro", []string{stub("2", " fam-electro"), stub("4", " fam-electro")}},
		{"autres", "?genre=autres", []string{stub("3", "")}},
	} {
		_, body := b.get(t, g+tc.query)
		assertContains(t, body, tc.want...)
	}
}

// « Notre liste » and « À l'affiche » share the card's who row: same discs, names and line.
func TestCardPeopleSameRow(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	ts.importInto(t, secret, "salle-a", store.Concert{Artist: "Importé", Date: "2026-07-03", Venue: "Salle A"})
	marc := ts.browser(t)
	marc.join(t, secret, "Marc")
	marc.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {"going"}})
	lea.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {"going"}})
	row := regexp.MustCompile(`(?s)<div class="who-list">.*?</div>`)
	_, list := lea.get(t, g)
	_, affiche := lea.get(t, g+"/listings")
	got, want := row.FindString(affiche), row.FindString(list)
	if want == "" || got != want {
		t.Errorf("« À l'affiche » row %q, « Notre liste » row %q", got, want)
	}
	assertContains(t, want, `Y vont`+"\u202f"+`: Marc, toi`, `<span class="disc tone-0 disc-me">L</span>`)
}
