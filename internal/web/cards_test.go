package web

import (
	"net/url"
	"strings"
	"testing"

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

	_, body := b.get(t, g)
	assertContains(t, body, link("1", "Ce soir"), link("2", "Complet"))
	assertLacks(t, body, "https://t.example/4", "https://t.example/5")
	if n := strings.Count(body, `class="tickets"`); n != 2 {
		t.Errorf("%d ticket links on « Tous », want 2 (none for « Sans »)", n)
	}
	_, body = b.get(t, g+"?mine=1")
	assertContains(t, body, link("1", "Ce soir"))
	_, body = b.get(t, g+"?affiche=1")
	assertContains(t, body, link("5", "Importé"))
	_, body = b.follow(t, g+"/concerts/2")
	assertLacks(t, body, `class="tickets"`)

	req := b.postRequest(t, g+"/concerts/2/status", url.Values{"status": {"interested"}, "back": {"list"}})
	req.Header.Set("HX-Request", "true")
	_, body = b.do(t, req)
	// The link sits in the meta line, which an answer's swap leaves alone.
	assertContains(t, body, `<div class="strip">`)
	assertLacks(t, body, `class="tickets"`)
}

// A card's rating buttons show their icon only: the label stays in the button, and a mouse
// gets it as a tooltip; the concert page keeps its labelled buttons, without tooltips.
func TestCardRatingTooltip(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ratingGroup(t, ts)
	g := "/g/" + secret
	_, body := lea.get(t, g+"?past=all")
	assertContains(t, body, `id="c1-loved" name="rating" value="loved" aria-pressed="false" title="J&#39;ai adoré"><svg class="icon" aria-hidden="true"><use href="#i-loved"/></svg><span class="label">J&#39;ai adoré</span></button>`)
	assertLacks(t, body, `id="c1-going" name="status" value="" aria-pressed="true" title=`)
	_, body = lea.follow(t, g+"/concerts/1")
	assertContains(t, body, `<span class="label">J&#39;ai adoré</span>`)
	assertLacks(t, body, `title="`)
}
