package web

import (
	"fmt"
	"net/http"

	"concerts/internal/store"
	"concerts/internal/validate"
)

// valueGroup is a heading of /catalog's named values; Kind picks the sample drawn beside each name
// (catalogue.css): "colour", "bar" (a length), "text", "radius" or "line".
type valueGroup struct {
	Title, Kind string
	Names       []string // without their leading "--"
}

// catalogueValues lists style.css's :root names; TestCatalogue checks none is missing.
var catalogueValues = []valueGroup{
	{"Couleurs", "colour", []string{"bg", "paper", "ink", "muted", "accent", "on-accent", "line", "error", "strip", "header-bg", "pressed-bg", "pressed-fg", "hover", "press", "accent-hover", "danger-hover"}},
	{"Familles", "colour", []string{"fam-rock-bg", "fam-pop-bg", "fam-electro-bg", "fam-rap-bg", "fam-jazz-bg", "fam-classique-bg", "fam-scene-bg", "fam-cinema-bg", "fam-fg",
		"fam-k0-bg", "fam-k1-bg", "fam-k2-bg", "fam-k3-bg"}},
	{"Tons", "colour", []string{"tone-0", "tone-1", "tone-2", "tone-3", "tone-4", "tone-5", "tone-6", "tone-7", "on-tone"}},
	{"Espacements", "bar", []string{"space-1", "space-2", "space-3", "space-4", "space-5", "space-6"}},
	{"Texte", "text", []string{"text-xs", "text-sm", "text-md", "text-lg", "text-xl", "text-2xl", "font-mono", "tracking", "tracking-caps"}},
	{"Rayons", "radius", []string{"radius-sm", "radius-md", "radius-lg", "radius-pill"}},
	{"Tailles", "bar", []string{"target", "target-fine", "target-min", "band", "tabbar", "stub", "stub-head", "block", "page", "page-wide"}},
	{"Traits", "line", []string{"focus", "rule"}},
}

// cataloguePage is /catalog, served by the demo only: every named value and component in each of its
// states, built from fake data through the same code as the real pages. Its forms post nowhere (405).
type cataloguePage struct {
	*groupRequest
	Values  []valueGroup
	Cards   []card      // upcoming, one per state
	Past    []card      // past: my rating pressed; « Autres », on the neutral tile
	Sending card        // upcoming, an answer on its way (htmx-request)
	Long    card        // long names
	Band    card        // drawn in a narrow box, where the stub becomes a band
	Ticket  ticketCut   // a concert page's ticket
	Pickers []picker    // genre closed with nothing selected; venue open, a long name selected
	Soon    newsBlock   // « Quoi de neuf »: « Bientôt », my answers
	Ask     statusBlock // « Alors, Feu! Chatterton hier ? », atop the list
	Week    newsBlock   // « Cette semaine », its status lines
	Diff    []change    // an edit: a value changed, one filled, one emptied
}

// ticketCut is the top of a concert page's ticket: its head, my answer and spare places, then a past
// concert's worded ratings.
type ticketCut struct {
	concertFacts
	Statuses, Rating statusBlock
}

func (s *server) catalogue(w http.ResponseWriter, r *http.Request) {
	members := []store.Member{{ID: 1, Name: "Léa"}, {ID: 2, Name: "Inès"}, {ID: 3, Name: "Marc"}, {ID: 4, Name: "Martin"},
		{ID: 5, Name: "Nina"}, {ID: 6, Name: "Sam"}, {ID: 7, Name: "Tom"}, {ID: 8, Name: "Zoé"}}
	gr := &groupRequest{Group: store.Group{Name: "Catalogue"}, Base: "/catalog", Me: &members[0]}
	roster := newRoster(members)
	year := s.now().In(validate.Paris).Year()
	concert := func(id int64, artist, genre string, month, day int) store.Concert {
		return store.Concert{ID: id, Token: fmt.Sprint("demo", id), Artist: artist, Genre: genre, Venue: "La Cigale",
			Date: fmt.Sprintf("%d-%02d-%02d", year, month, day), Time: "20:00"}
	}
	// answers gives member i (members[i]) status, and rating or ticket when not "".
	answers := func(id int64, rows ...[3]string) []store.Status {
		var sts []store.Status
		for i, row := range rows {
			if row != [3]string{} {
				sts = append(sts, store.Status{ConcertID: id, Member: members[i], Status: row[0], Rating: row[1], Ticket: row[2]})
			}
		}
		return sts
	}
	going, interested := [3]string{store.Going}, [3]string{store.Interested}
	newCard := func(c store.Concert, upcoming bool, sts []store.Status) card {
		return card{Concert: c, Upcoming: upcoming, Statuses: newStatusBlock(gr, roster, c, sts, "list", upcoming)}
	}

	rock := concert(1, "Fontaines D.C.", "Post-punk, Rock", 12, 15)
	rock.Price, rock.TicketURL = "39,90–52 €", "https://example.com/billets"
	pop := concert(2, "Pomme", "Chanson", 12, 16)
	pop.SoldOut, pop.TicketURL = true, "https://example.com/billets"
	electro := concert(3, "Yuksek", "Électro", 12, 17)
	electro.Source = "la-source" // genre and source share a line
	other := concert(4, "Sortie sans genre", "", 12, 18)
	other.Source = "mc2" // a source alone, with no separator before it
	cards := []card{
		newCard(rock, true, answers(1, going, going, going, interested)),
		newCard(pop, true, answers(2, interested, going, going, going, going, going, going, going)),
		newCard(electro, true, answers(3, [3]string{}, interested)),
		newCard(other, true, nil),
	}
	cards[0].Statuses.SameDay = []sameDay{{"demo2", "Karaoké", ", 21\u00a0h (Les collègues), tu y vas"}, {"demo3", "Soirée jeux", ", ça t'intéresse"}}
	cards[1].New, cards[2].Added = true, true

	jazz := concert(5, "Thomas de Pourquery", "Jazz", 1, 20)
	long := concert(6, "Orchestre national de jazz et ses invités venus de toute l'Europe", "Classique", 12, 19)
	long.Venue = "Philharmonie de Paris – Grande salle Pierre Boulez"
	band := concert(7, "Zaho de Sagazan", "Théâtre", 12, 20)

	head := concert(8, "Kneecap", "Rap", 12, 21)
	head.Listen = "Kneecap\thttps://example.com/kneecap"
	// Every fact row, an address with a word longer than the column, which must break.
	head.Address, head.Price, head.SoldOut = "Boulevard-de-Rochechouart-entrée-rue-Dancourt, 120, 75018 Paris", "35 €", true
	head.OnSaleDate = "2026-10-02"
	rated := concert(9, "Massive Attack", "Trip hop", 1, 21)
	p := &cataloguePage{
		groupRequest: gr,
		Values:       catalogueValues,
		Cards:        cards,
		Past: []card{newCard(jazz, false, answers(5, [3]string{store.Going, store.Loved}, going)),
			newCard(concert(13, "Sortie passée sans genre", "", 1, 22), false, answers(13, going))},
		Sending: newCard(concert(14, "Kneecap", "Rap", 12, 24), true, answers(14, going)),
		Long:    newCard(long, true, answers(6, interested)),
		Band:    newCard(band, true, answers(7, going)),
		Ticket: ticketCut{
			concertFacts: s.facts(head),
			Statuses:     newStatusBlock(gr, roster, head, answers(8, [3]string{store.Going, "", store.Spare2}), "concert", true),
			Rating:       newStatusBlock(gr, roster, rated, answers(9, [3]string{store.Going, store.Liked}), "concert", false),
		},
	}
	event := func(c store.Concert) store.PushEvent {
		return store.PushEvent{ID: c.ID, Token: c.Token, Artist: c.Artist, Date: c.Date, Time: c.Time, Venue: c.Venue, TicketURL: c.TicketURL, SoldOut: c.SoldOut}
	}
	zaz := concert(10, "Zaz", "", 12, 22)
	zaz.TicketURL = "https://example.com/billets"
	p.Soon = s.newsBlock(event(zaz))
	p.Soon.Statuses = newStatusBlock(gr, nil, zaz, answers(10, interested), "news", true)
	feu := concert(12, "Feu! Chatterton", "", 1, 1)
	feu.Date = daysBefore(s.today(), 1)
	p.Ask = askBlock(gr, feu, store.Status{Status: store.Going}, "list", s.today())
	tempest := concert(11, "Kae Tempest", "", 12, 23)
	tempest.SoldOut = true
	p.Week = s.newsBlock(event(tempest))
	p.Week.Href = "/c/" + tempest.Token
	p.Week.New = true
	p.Week.Why = "modifiée par Léa · ajoutée par Tom · Nina, Inès ont répondu · hier"
	p.Week.Lines = statusLines(roster, answers(11, going, interested, [3]string{}, [3]string{}, going, [3]string{}, [3]string{store.Going, "", store.Spare2}), gr.Me.ID, true)
	p.Diff = []change{{"Où", "La Cigale", "Le Trianon"}, {"Heure", "", "20\u00a0h\u00a030"}, {"Prix", "39,90 €", ""}}
	// Labels unique per page (axe landmark-unique): the venue sample shows the open and selected states.
	longName := venueLink{"long", "Le Théâtre municipal de la Ville de Paris, grande salle"}
	venue := (&homePage{groupRequest: gr, Affiche: true, Venues: []venueLink{{"cigale", "La Cigale"}, longName}, Salle: longName.Key}).VenuePicker()
	venue.Open = true
	// Its links would lead to /catalog/listings, which the demo doesn't serve: the catalogue's tabs do the same.
	for i := range venue.Choices {
		venue.Choices[i].URL = "#"
	}
	venue.Clear = "#"
	// Members' new kinds of outings, one per kind tone (family.Class).
	ks := kinds{}
	for _, g := range []string{"Randonnée", "Pique-nique", "Musée", "Visite"} {
		f := genreFamilies(g, true)[0]
		ks[f.Key] = f
	}
	genres := viewFamilies(ks, func(family) bool { return true })
	p.Pickers = []picker{(&homePage{groupRequest: gr, Genres: genres}).GenrePicker(), venue}
	s.render(w, r, http.StatusOK, "catalogue", p)
}
