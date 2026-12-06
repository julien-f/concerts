package web

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"
)

// factRows lists the facts list's rows as « Label: text », tags dropped and spaces collapsed; "" without one.
func factRows(body string) string {
	dl := regexp.MustCompile(`(?s)<dl class="facts-list">.*?</dl>`).FindString(body)
	var rows []string
	for _, m := range regexp.MustCompile(`(?s)<dt>([^<]*)</dt>\s*<dd[^>]*>(.*?)</dd>`).FindAllStringSubmatch(dl, -1) {
		text := regexp.MustCompile(`<[^>]*>`).ReplaceAllString(m[2], " ")
		rows = append(rows, m[1]+": "+strings.Join(strings.Fields(text), " "))
	}
	return strings.Join(rows, " | ")
}

// TestConcertFacts: the concert page and the public card show a labelled row per fact with a value, in one order.
func TestConcertFacts(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	const (
		salle  = "Salle: L&#39;Olympia"
		addr   = "Salle: L&#39;Olympia 28 bd des Capucines, Paris Voir sur la carte OpenStreetMap"
		agenda = "Agenda: Ajouter à Google Agenda Agenda de l'iPhone, Outlook…"
		// The member's page only: the public card knows no member.
		mine = " Tous mes concerts dans mon agenda"
	)
	long := strings.Repeat("Boulevarddescapucines", 4) + " 75009 Paris"
	for i, tc := range []struct {
		name, address, price, genre, onSale string
		soldOut                             bool
		want                                string
	}{
		{"every row", "28 bd des Capucines, Paris", "29 €", "Jazz", "2026-06-05", true,
			addr + " | Prix: 29 € Complet | Genre: Jazz | Mise en vente: ven. 5 juin | " + agenda},
		{"no address", "", "29 €", "Jazz", "2026-06-05", false,
			salle + " | Prix: 29 € | Genre: Jazz | Mise en vente: ven. 5 juin | " + agenda},
		{"no price", "28 bd des Capucines, Paris", "", "Jazz", "2026-06-05", false,
			addr + " | Genre: Jazz | Mise en vente: ven. 5 juin | " + agenda},
		{"sold out without a price", "", "", "", "", true, salle + " | Prix: Complet | " + agenda},
		{"no genre", "", "29 €", "", "2026-06-05", false, salle + " | Prix: 29 € | Mise en vente: ven. 5 juin | " + agenda},
		{"no on-sale date", "", "29 €", "Jazz", "", false, salle + " | Prix: 29 € | Genre: Jazz | " + agenda},
		{"venue alone", "", "", "", "", false, salle + " | " + agenda},
		{"long address", long, "", "", "", false, "Salle: L&#39;Olympia " + long + " Voir sur la carte OpenStreetMap | " + agenda},
	} {
		v := concertValues(fmt.Sprint("Zaz ", i), "2026-06-13", "", "L'Olympia", "", tc.onSale)
		v.Set("address", tc.address)
		v.Set("price", tc.price)
		v.Set("genre", tc.genre)
		if tc.soldOut {
			v.Set("sold_out", "1")
		}
		b.postRedirect(t, g+"/concerts", v)
		_, body := b.follow(t, fmt.Sprint(g, "/concerts/", i+1))
		if got := factRows(body); got != tc.want+mine {
			t.Errorf("%s: page rows %q, want %q", tc.name, got, tc.want+mine)
		}
		// The address sits under the venue, in the muted meta style.
		if tc.address != "" {
			assertContains(t, body, `<p class="meta">`+tc.address+`</p>`)
		}
		_, public := ts.browser(t).get(t, ts.concertURL(t, secret, int64(i+1)))
		if got := factRows(public); got != tc.want {
			t.Errorf("%s: public rows %q, want %q", tc.name, got, tc.want)
		}
		assertLacks(t, public, "Léa")
	}
}

// TestSoldOutTicket: « Billetterie » is the filled main button unless sold out, when it turns secondary under a
// line saying why it stays (upcoming only); no ticket link, neither. On the concert page and the public card.
func TestSoldOutTicket(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	const hint = `<p class="hint">Complet` + "\u202f" + `: des places reviennent parfois en revente sur la billetterie.</p>`
	type page struct{ member, public string }
	var pages []page
	cases := []struct {
		name, ticket string
		soldOut      bool
		button       string // « Billetterie »'s class, "" for no button
	}{
		{"on sale", "https://tickets.example/a", false, "button"},
		{"sold out", "https://tickets.example/b", true, "button secondary"},
		{"sold out, no link", "", true, ""},
		{"no link", "", false, ""},
	}
	for i, tc := range cases {
		v := concertValues(fmt.Sprint("Zaz ", i), "2026-06-13", "", "V", tc.ticket, "")
		if tc.soldOut {
			v.Set("sold_out", "1")
		}
		b.postRedirect(t, g+"/concerts", v)
		pages = append(pages, page{fmt.Sprint(g, "/concerts/", i+1), ts.concertURL(t, secret, int64(i+1))})
	}
	check := func(when string) {
		for i, tc := range cases {
			for _, p := range []string{pages[i].member, pages[i].public} {
				var body string
				if p == pages[i].member {
					_, body = b.follow(t, p)
				} else {
					_, body = ts.browser(t).get(t, p)
				}
				got := regexp.MustCompile(`<a class="([^"]*)" href="[^"]*" rel="noopener noreferrer">Billetterie</a>`).FindStringSubmatch(body)
				class := ""
				if got != nil {
					class = got[1]
				}
				if class != tc.button {
					t.Errorf("%s, %s, %s: « Billetterie » class %q, want %q", tc.name, when, p, class, tc.button)
				}
				soldOut := tc.button == "button secondary"
				// No resale once it is over: the line goes, the button stays secondary.
				if shown := strings.Contains(body, hint); shown != (soldOut && when == "upcoming") {
					t.Errorf("%s, %s, %s: sold-out line shown = %v", tc.name, when, p, shown)
				}
				if soldOut && when == "upcoming" {
					assertOrder(t, body, hint, ">Billetterie</a>")
				}
			}
		}
	}
	check("upcoming")
	ts.clock.Advance(60 * 24 * time.Hour)
	check("past")
}
