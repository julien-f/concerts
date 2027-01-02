package prefill

import (
	"encoding/json"
	"io/fs"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

var paris = func() *time.Location {
	loc, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		panic(err) // the tests need real zone data, as the app embeds it
	}
	return loc
}()

// now is before every fixture's concert; Fnac's first validFrom (2025) is past, its second (2027) future.
var now = time.Date(2026, 11, 16, 10, 0, 0, 0, paris)

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := fs.ReadFile(os.DirFS("testdata"), name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestParseFixtures(t *testing.T) {
	t.Parallel()
	tests := []struct {
		file, host string
		want       Result
	}{
		// Performer array (blank and repeated names skipped), offset date, no on-sale date, a non-event block beside;
		// genre a string with an entity.
		{"dice.html", "dice.fm", Result{Artist: "Les Hiboux + Nova Test", Date: "2026-11-27", Time: "20:00", Venue: "Salle Exemple", Address: "Paris", Price: "30 €",
			Genre: "Rock & Roll"}},
		// Generic Event, local time without offset, pretty-printed JSON after a WebSite block; genre an array
		// (blank, repeated and non-string items skipped).
		{"olympia.html", "www.olympiahall.com", Result{Artist: "Jeanne Exemple", Date: "2026-12-08", Time: "20:00", Venue: "L'Exemple", Price: "39,90 €",
			Genre: "Chanson, Pop"}},
		// Minutes only, date-only endDate ignored, full PostalAddress (country dropped).
		{"zenith.html", "www.zenith-grenoble.fr", Result{Artist: "Nova Test", Date: "2027-01-24", Time: "20:00", Venue: "Arène Exemple", Address: "12, esplanade Exemple, 38000 Grenoble"}},
		// ComedyEvent, EventVenue, milliseconds; past validFrom skipped, nested future one kept; broken block skipped;
		// AggregateOffer without currency (euros), and the nested offer counted in the price range.
		{"fnac.html", "www.fnacspectacles.com", Result{Artist: "Marc Essai", Date: "2027-11-04", Time: "20:00", Venue: "Théâtre Exemple", OnSaleDate: "2027-02-14", Price: "55–64 €"}},
		// MC2 (The Events Calendar, trimmed from a live page, 2026-12-04): performer the bare type name
		// « Organization », so the event's name; a winter offset (+01:00), an address without fields;
		// a description escaped twice, its markup read as HTML (« &amp;amp; » is « & »), a literal « \n » after it dropped.
		{"mc2.html", "www.mc2grenoble.fr", Result{Artist: "Nova Test – Oratorio Exemple", Date: "2026-12-17", Time: "20:00", Venue: "Auditorium", Price: "60 €",
			Description: "Nova Test & ses amis éblouissent chaque saison\nle public. […]", SoldOut: new(false)}},
		// No JSON-LD: og:title written with name=.
		{"accor.html", "www.accorarena.com", Result{Artist: "Duo Fictif"}},
		// Top-level array, local time without offset, validFrom null, performer object; description with
		// CR LF, an HTML entity and a soft hyphen, its glued heading split where the meta descriptions
		// (cut short, as on the live page) space it; past their cut, unglue only (« album.LivePuis »).
		// Its InStock is not believed (hopHosts).
		{"belle-electrique.html", "billetterie.la-belle-electrique.com", Result{Artist: "Collectif Exemple : Soirée Test", Date: "2027-04-23", Time: "20:00",
			Venue: "La Salle Électrique Exemple", Address: "12, esplanade Exemple, 38000 Grenoble", Price: "26–29 €",
			Description: "Nova Test\nUne soirée, cinq figures du collectif.\nL'une d’elles chante. Elle revient avec un album. LivePuis un bis."}},
		// Venue page: no Event, its billetterie link rebuilt as an agenda one; a look-alike host's
		// skipped, and so is its « Billetterie » text before the date for the artist blocks.
		{"belle-electrique-site.html", "www.la-belle-electrique.com", Result{Artist: "Les Hiboux + Nova Test",
			Date: "2026-11-28", Time: "20:00", Price: "27–32 €", Description: "Les Hiboux\nUne musique hybride.",
			TicketURL: "https://billetterie.la-belle-electrique.com/agenda/747-Les-Hiboux?session=747"}},
		// Sold-out venue page (modelled on a live page, 2026-12-06): Reelax instead of the
		// billetterie, the artist blocks without the organiser's line, credits or social links.
		{"belle-electrique-sold-out.html", "www.la-belle-electrique.com", Result{Artist: "Les Hiboux + Nova Test",
			Date: "2026-12-09", Time: "20:00", Price: "26–31 €",
			Description: "Les Hiboux\nLa musique des Hiboux reflète le réel avec justesse.\n" +
				"Toujours les deux pieds sur le trottoir, le duo avance dans le rap sans détour.\n\n" +
				"Nova Test\nIssue de la scène punk, Nova Test crée en 2018 un projet rap.",
			TicketURL: "https://reelax-tickets.com/e/n/les-hiboux-la-belle-electrique", SoldOut: new(true),
			Listen: []Link{{"https://www.youtube.com/@novatest", false}}}},
		{"belle-electrique-site.html", "example.com", Result{Artist: "Les Hiboux + Nova Test"}},
		// Venue page of an event over two days (trimmed from a live page, 2026-12-04): its date
		// is `date-m` « Du … au … », and the related events' `date-xl` dates after it are not taken;
		// without « Où ? », no description rather than the related events.
		{"belle-electrique-range.html", "www.la-belle-electrique.com", Result{Artist: "Les Hiboux + Nova Test",
			Date: "2027-02-05", Time: "20:00", Price: "22–27 €", SoldOut: new(true)}},
		// No Event in JSON-LD: visible info list; the svg, noscript and script dates, and the related event, are not taken.
		{"lilyade.html", "www.lilyade.fr", Result{Artist: "Les Hiboux + Nova Test", Date: "2026-12-05", Time: "20:00", Venue: "L'Exemple", Address: "Villefictive",
			Price: "20–23 €", Description: "Les Hiboux\nUne musique électronique hybride, le samedi soir."}},
		{"lilyade-noyear.html", "www.lilyade.fr", Result{Artist: "Pop Test", Date: "2027-01-21", Time: "19:30", Venue: "L'ilyade", Address: "Seyssinet-Pariset",
			Price: "8–18 €", Description: "Tel un Jedi, le Nova Syndicate est de retour !\nAvec Pop Test, il s’amuse avec les codes du cinéma."}},
		{"lilyade.html", "example.com", Result{Artist: "Les Hiboux + Nova Test"}},
		// No Event in JSON-LD: « Lieu » and « Horaire » blocks; the all-caps artist is kept as served;
		// price and artist blocks between « Billetterie » and « Lieu », without icon glyph or « Suivre ».
		{"retourdescene.html", "www.retourdescene.net", Result{Artist: "LES HIBOUX + NOVA TEST", Date: "2026-12-05", Time: "20:00",
			Venue: "L’Exemple", Address: "1 Rue de l’Exemple, 38000 Villefictive", Price: "20–23 €",
			Description: "LES HIBOUX\nUne musique électronique hybride, le samedi 12 décembre 2026 en tournée.\n\nNOVA TEST\nUn duo électro venu\nde Grenoble."}},
		// No Event in JSON-LD: « Date de début » with « 20 h 30 min », the hall as venue, the footer address;
		// the « Date de fin » and the description's date are not taken.
		{"lasource.html", "lasource-fontaine.fr", Result{Artist: "Nova Test", Date: "2027-05-12", Time: "20:30",
			Venue: "La Source", Address: "1 avenue de l’Exemple, 38600 Fontaine", Price: "26–28 €",
			TicketURL: "https://billetterie.lasource-fontaine.fr/agenda/1-NOVA-TEST?session=1"}},
		// No Event (trimmed from a live page, 2026-12-04): the h1 as artist (the title starts with the
		// venue), « 18 déc 2026 » and « 23:00 – 04:00 », presale and door prices, the Shotgun event button
		// kept unread (not the header's venue page); the paragraph before them, its date and time not taken.
		{"amperage.html", "www.amperage.fr", Result{Artist: "NOVA TEST #8", Date: "2026-12-18", Time: "23:00",
			Venue: "L'Ampérage", Price: "5–10 €", Description: "Nova Test est un collectif né à Grenoble, le 12 janvier 2027 à 20h.",
			TicketURL: "https://shotgun.live/events/nova-test-8"}},
		// No Event (trimmed from live pages, 2026-12-04): the date block without year, the time after
		// « | » in the first paragraph; « decembre » without accent, a bill holding « 8h » (no time), a /fr/ link.
		{"austrarocks.html", "www.austrarocks.com", Result{Artist: "NOVA TEST Winter Edition", Date: "2026-12-11", Time: "22:00",
			Venue: "Austra Rocks", TicketURL: "https://shotgun.live/events/nova-test-winter-edition-austra-rocks",
			Description: "Après Paris le 3 décembre à 20h, Nova Test pose ses valises à Grenoble."}},
		{"austrarocks-noyear.html", "www.austrarocks.com", Result{Artist: "Les Hiboux + Nova Test + 8h du matin", Date: "2026-12-09",
			Venue: "Austra Rocks", TicketURL: "https://shotgun.live/events/les-hiboux-nova-test", Description: "Rock | Plateau 100 % féminin"}},
		{"austrarocks-tiers.html", "www.austrarocks.com", Result{Artist: "Nova Night #8", Date: "2027-01-15", Time: "20:00", Price: "16,01 €",
			Venue: "Austra Rocks", TicketURL: "https://shotgun.live/events/nova-night-8",
			Description: "Les dernières éditions ont toutes affiché complet, et la Nova Night revient.\nLa Dame reprend les commandes.\n" +
				"À minuit, la fête continue avec Les Hiboux."}},
		{"austrarocks-lines.html", "www.austrarocks.com", Result{Artist: "Test Rave", Date: "2027-01-20", Time: "19:00", Price: "11–15 €",
			Venue: "Austra Rocks", Description: "Et si, pour une fois, tu venais en club en baskets ? 👟"}},
		// Listening links, as the venues serve them (trimmed from live pages, 2026-12-04): the artists'
		// channels, and tarteaucitron's players held until consent; La Source embeds a clip.
		{"belle-electrique-listen.html", "www.la-belle-electrique.com", Result{Artist: "Nova Test live + Les Hiboux",
			Date: "2026-11-28", Time: "20:00", Description: "Nova Test live\nUn live hybride.\n\nLes Hiboux\nUne musique hybride.",
			TicketURL: "https://billetterie.la-belle-electrique.com/agenda/748-Nova-Test?session=748",
			Listen: []Link{{"https://www.youtube.com/@novatest", false}, {"https://www.youtube.com/@LesHibouxOfficiel", false},
				{"https://soundcloud.com/leshiboux", false}, {"https://www.youtube.com/watch?v=tmVUQQjCVeY", true},
				{"https://www.youtube.com/watch?v=6yMCZbOLhLo", true}}}},
		{"lasource-listen.html", "lasource-fontaine.fr", Result{Artist: "Nova Test", Date: "2027-05-12", Time: "20:30",
			Venue: "La Source", Address: "1 avenue de l’Exemple, 38600 Fontaine", Price: "26–28 €",
			TicketURL: "https://billetterie.lasource-fontaine.fr/agenda/1-NOVA-TEST?session=1",
			Listen:    []Link{{"https://www.youtube.com/channel/UCexe3iro9fSnuZLjsX4TNfw", false}, {"https://www.youtube.com/watch?v=TDZJEh6wxd8", true}}}},
		// No JSON-LD (modelled on live pages, 2026-12-06): the h1, « de 14:30 à 18:30 », street, venue,
		// postcode and city (no country), « 12€ et 15€ », the link whose host follows « Billetterie: »
		// (not the map's), « Programmation » without the comments; a full stop after inline markup
		// glued back, the description's date not taken; « Groupes » (a link, plain text) after the h1.
		{"agendatrad.html", "agendatrad.org", Result{Artist: "Bal Exemple : Les Hiboux / Nova Test", Date: "2026-12-06", Time: "14:30",
			Venue: "Salle Exemple", Address: "1 rue de l'Exemple, 38000 Villefictive", Price: "12–15 €",
			Description: "Bal du dimanche\n14h30 > Initiation aux danses avec Les Hiboux. Puis Nova Test : violon, chant.\nLe 13 décembre 2026, un autre bal.",
			TicketURL:   "https://billetterie.example/bal-exemple-ri1.html"}},
		// Over two days at several addresses: the start, no venue, the city alone; a price that is no
		// range kept as served; a HelloAsso link (Unreadable).
		{"agendatrad-range.html", "agendatrad.org", Result{Artist: "Week-end Exemple", Date: "2026-12-05", Time: "10:00",
			Address: "38000 Villefictive", Price: "A partir de 10€", Description: "Stage et bal\nSamedi : ateliers. Dimanche : bal avec Nova Test.",
			TicketURL: "https://www.helloasso.com/associations/exemple/evenements/week-end-exemple"}},
		{"agendatrad.html", "example.com", Result{Artist: "Bal Exemple"}},
	}
	for _, tt := range tests {
		t.Run(tt.file+"@"+tt.host, func(t *testing.T) {
			t.Parallel()
			if got := Parse(strings.NewReader(fixture(t, tt.file)), tt.host, now); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("parse = %+v\nwant    %+v", got, tt.want)
			}
		})
	}
}

// TestParseDate: an RPO show page gives the wanted date's own line, and nothing but its title when
// none is told among several.
func TestParseDate(t *testing.T) {
	t.Parallel()
	const about = "Nova Test retrouve la scène en 2027 !\nAvec Rite Exemple, son nouvel album, il poursuit l'aventure."
	for date, want := range map[string]Result{
		"2027-01-29": {Artist: "NOVA TEST", Date: "2027-01-29", Time: "20:00", Venue: "Le Summum", Address: "Grenoble", Price: "À partir de 39 €", Description: about},
		"2027-06-04": {Artist: "NOVA TEST", Date: "2027-06-04", Time: "20:30", Venue: "L'Arcadium", Address: "Annecy", Price: "45 €", Description: about},
		"2027-10-21": {Artist: "NOVA TEST", Date: "2027-10-21", Time: "19:30", Venue: "Palais des Sports", Address: "Grenoble", Description: about},
		"":           {Artist: "NOVA TEST"},
	} {
		if got := ParseDate(strings.NewReader(fixture(t, "rpo.html")), "www.rpo.net", now, date); !reflect.DeepEqual(got, want) {
			t.Errorf("ParseDate(%q) = %+v\nwant %+v", date, got, want)
		}
	}
	if got := ParseDate(strings.NewReader(fixture(t, "rpo.html")), "www.rpo.net", now, "2027-12-24"); got.Date == "" || got.Date == "2027-12-24" {
		t.Errorf("a date not on the page: %+v, want another one", got)
	}
	page := strings.ReplaceAll(fixture(t, "rpo.html"), "Et aussi", "À voir") // no end to the description: none
	want := Result{Artist: "NOVA TEST", Date: "2027-01-29", Time: "20:00", Venue: "Le Summum", Address: "Grenoble", Price: "À partir de 39 €"}
	if got := ParseDate(strings.NewReader(page), "www.rpo.net", now, want.Date); !reflect.DeepEqual(got, want) {
		t.Errorf("without « Et aussi »: %+v\nwant %+v", got, want)
	}
	// « Jeudi 21 janvier », without year: the one wanted, though more than 10 months ahead of the clock.
	for date, want := range map[string]string{"": "2027-01-21", "2028-01-21": "2028-01-21", "2028-01-22": "2027-01-21"} {
		if got := ParseDate(strings.NewReader(fixture(t, "lilyade-noyear.html")), "www.lilyade.fr", now, date); got.Date != want {
			t.Errorf("no year, %q wanted: %q, want %q", date, got.Date, want)
		}
	}
}

// TestProse: a JSON-LD description comes out as text the form accepts, words kept apart.
func TestProse(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, want string }{
		{"Un\r\ndeux\rtrois", "Un\ndeux\ntrois"}, // entities are str's job: decoding them here too would decode twice
		{"Ex\u00ademple\u200b", "Exemple"},
		{"Un\tduo\u00a0ici", "Un duo ici"},
		{"Un duo\u2800ici", "Un duo ici"},
		{"R&amp;B <3, sans balise", "R&amp;B <3, sans balise"},     // no markup: an entity left is text
		{"<p>R&amp;B</p><p>Soul<br>Funk</p>", "R&B\n\nSoul\nFunk"}, // markup: HTML, entities decoded
		{"<style>p { color: red }</style><script></script>Un <b>duo</b><script>x()</script>", "Un duo"},
	}
	for _, tt := range tests {
		if got := Prose(tt.in); got != tt.want {
			t.Errorf("Prose(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

// TestUnglue: sites that strip markup from JSON-LD descriptions glue the words around it.
func TestUnglue(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, want string }{
		// La Belle Électrique, Sniper + Kenz: an artist heading glued to its paragraph, and to the previous one.
		{"SNIPERGroupe fondateur du rap", "SNIPER\nGroupe fondateur du rap"},
		{"et l’énergie.KENZOriginaire de Grenoble", "et l’énergie.\nKENZ\nOriginaire de Grenoble"},
		{"de détermination.En 2024, elle", "de détermination. En 2024, elle"},
		{"prévue pour 2027.KENZ revient sur scène", "prévue pour 2027. KENZ revient sur scène"},
		{"Fontaines D.C.Le groupe", "Fontaines D.C. Le groupe"},
		{"Quoi?Rien!Enfin", "Quoi? Rien! Enfin"},
		// Léman + Bouki: a heading in title case glued to a paragraph opening with the same name.
		{"LémanLéman sait instaurer un climat.\nBoukiBouki ne cherche pas", "Léman\nLéman sait instaurer un climat.\nBouki\nBouki ne cherche pas"},
		{"Rodrigo y Gabriela revient avec OurHome, BonBonbon", "Rodrigo y Gabriela revient avec OurHome, BonBonbon"},
		// Left alone: initials, acronyms, names with an inner capital, spaced text.
		{"U.S.A. et R.E.M.", "U.S.A. et R.E.M."},
		{"Paul McCartney et LeBron", "Paul McCartney et LeBron"},
		{"Le DJ Boudj. Puis AC/DC", "Le DJ Boudj. Puis AC/DC"},
	}
	for _, tt := range tests {
		if got := unglue(tt.in); got != tt.want {
			t.Errorf("unglue(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

// TestBreaksFrom: La Belle Électrique's JSON-LD glues a heading to its paragraph; its meta
// descriptions, cut at about 300 characters, keep the space (production rows, 2026-12-07).
func TestBreaksFrom(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, desc string
		summaries  []string // cleaned as Parse does, applied in turn
		want       string
	}{
		{"heading glued", "Independent Music LiveUne soirée, cinq figures.", []string{"Independent Music Live Une soirée, cin…"},
			"Independent Music Live\nUne soirée, cinq figures."},
		{"repeated name", "Aloïse SauvageAloïse Sauvage est de retour.", []string{"Aloïse Sauvage Aloïse Sauvage est"},
			"Aloïse Sauvage\nAloïse Sauvage est de retour."},
		{"sentence end", "Deux heures de show.Avec eux", []string{"Deux heures de show. Avec eux"}, "Deux heures de show.\nAvec eux"},
		{"glued in the summary too", "avec OurHome, BonBonbon", []string{"avec OurHome, BonBonbon"}, "avec OurHome, BonBonbon"},
		{"summary diverges", "un foo-barTest", []string{"un foo bar Test"}, "un foo-barTest"},
		{"summary cut mid-word", "LiveUne soirée", []string{"Live Une soi"}, "Live\nUne soirée"},
		{"empty summary", "LiveUne", []string{""}, "LiveUne"},
		{"no-break space in the summary", "Live Une\nsoirée", []string{"Live\u00a0Une soirée"}, "Live Une\nsoirée"},
		{"summary starting with whitespace", "LiveUne", []string{" \nLive Une"}, "Live\nUne"},
		{"soft hyphen in the summary", "chanteuse.Une", []string{"chan\u00adteuse. Une"}, "chanteuse.\nUne"},
		{"no-break space dropped before a colon", "Live:Une", []string{"Live : Une"}, "Live:Une"},
		{"lowercase after the space", "LiveUne", []string{"Live une"}, "LiveUne"},
		{"desc shorter than the summary", "LiveUne", []string{"Live Une soirée"}, "Live\nUne"},
		{"whitespace in desc only: stops", "Live Une SoiréeTest", []string{"LiveUne Soirée Test"}, "Live Une SoiréeTest"},
		{"site-wide tagline", "LiveUne", []string{"La salle de musiques actuelles"}, "LiveUne"},
		{"empty desc", "", []string{"Live Une"}, ""},
		{"generic description, real og:description", "LiveUne soirée", []string{"Salle de concerts à Grenoble", "Live Une soirée"},
			"Live\nUne soirée"},
	}
	for _, tt := range tests {
		got := tt.desc
		for _, s := range tt.summaries {
			got = breaksFrom(got, clean(s))
		}
		if got != tt.want {
			t.Errorf("%s: breaksFrom(%q, %q) = %q, want %q", tt.name, tt.desc, tt.summaries, got, tt.want)
		}
	}
}

func TestPrice(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, offers, want string }{
		{"one tier", `{"price":32,"priceCurrency":"EUR"}`, "32 €"},
		{"equal tiers", `[{"price":32},{"price":"32.00"}]`, "32 €"},
		{"range, cents with comma or dot", `[{"price":"29,50"},{"price":"32.5"}]`, "29,50–32,50 €"},
		{"aggregate low and high", `{"@type":"AggregateOffer","lowPrice":20,"highPrice":45}`, "20–45 €"},
		{"other currency skipped", `[{"price":10,"priceCurrency":"USD"},{"price":25}]`, "25 €"},
		{"currency inherited", `{"priceCurrency":"GBP","lowPrice":10,"offers":[{"price":12}]}`, ""},
		{"free and junk amounts skipped", `[{"price":0},{"price":"gratuit"},{"price":12000},{"price":-5},{"price":18}]`, "18 €"},
		{"none", `{"url":"https://x.example"}`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var v any
			if err := json.Unmarshal([]byte(tt.offers), &v); err != nil {
				t.Fatal(err)
			}
			if got := price(v); got != tt.want {
				t.Errorf("price(%s) = %q, want %q", tt.offers, got, tt.want)
			}
		})
	}
}

func TestBelleArtist(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"Pomme":                     "Pomme",
		"Face B Live • Milena":      "Milena",
		"Apéromix • Maldito Latino": "Maldito Latino",
		"Release Party • Holy Bones • La Face B":       "Holy Bones",
		"RELEASE PARTY • Lwanbe • LA FACE B":           "Lwanbe",
		"Inauguration … La Face B • Jour 1":            "Inauguration … La Face B • Jour 1",
		"La Face B • Release Party":                    "La Face B • Release Party", // nothing left
		"La Face B • Lowland Brothers + Alice Russell": "Lowland Brothers + Alice Russell",
	} {
		if got := BelleArtist(in); got != want {
			t.Errorf("BelleArtist(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseSiteRules(t *testing.T) {
	t.Parallel()
	lilyade := func(t *testing.T, old, repl string) string {
		return strings.ReplaceAll(fixture(t, "lilyade.html"), old, repl)
	}
	const ld = `<script type="application/ld+json">{"@type":"MusicEvent","name":"Ld","startDate":"2027-01-09T21:00"}</script>`
	const lilyadeAbout = "Les Hiboux\nUne musique électronique hybride, le samedi soir."
	const span = `<span class="elementor-post-info__item--type-custom">`
	tests := []struct {
		name, host string
		html       func(t *testing.T) string
		want       Result
	}{
		{"main date missing: the related event's is not taken", "www.lilyade.fr",
			func(t *testing.T) string { return lilyade(t, "Samedi 5 décembre 2026", "Bientôt") },
			Result{Artist: "Les Hiboux + Nova Test"}},
		{"time missing: venue not shifted into it", "www.lilyade.fr",
			func(t *testing.T) string { return lilyade(t, "20h00", "Horaire à venir") },
			Result{Artist: "Les Hiboux + Nova Test", Date: "2026-12-05", Price: "20–23 €", Description: lilyadeAbout}},
		{"a JSON-LD date wins: no mixing of sources", "www.lilyade.fr",
			func(*testing.T) string {
				return ld + span + "Samedi 5 décembre 2026</span>" + span + "20h00</span>" + span + "X</span>" + span + "Y</span>"
			},
			Result{Artist: "Ld", Date: "2027-01-09", Time: "21:00"}},
		{"JSON-LD without date: the rule fills the empty fields only", "lilyade.fr",
			func(*testing.T) string {
				return `<script type="application/ld+json">{"@type":"MusicEvent","name":"Ld","location":"Salle Ld"}</script>` +
					span + "Samedi 5 décembre 2026</span>" + span + "20h00</span>" + span + "X</span>" + span + "Y</span>"
			},
			Result{Artist: "Ld", Date: "2026-12-05", Time: "20:00", Venue: "Salle Ld", Address: "Y"}},
		{"city missing: the next block's date is not taken as the address", "www.lilyade.fr",
			func(t *testing.T) string { return lilyade(t, "Villefictive", "") },
			Result{Artist: "Les Hiboux + Nova Test", Date: "2026-12-05", Time: "20:00", Venue: "L'Exemple", Price: "20–23 €", Description: lilyadeAbout}},
		{"venue's trailing separator trimmed", "www.lilyade.fr",
			func(*testing.T) string {
				return span + "Samedi 5 décembre 2026</span>" + span + "20h00</span>" + span + "L'Exemple,</span>" + span + "Ville</span>"
			},
			Result{Date: "2026-12-05", Time: "20:00", Venue: "L'Exemple", Address: "Ville"}},
		{"a self-closing non-void tag opens an element (HTML ignores the slash)", "www.lilyade.fr",
			func(*testing.T) string { return span + `<i class="icon"/>Samedi 5 décembre 2026</span>` },
			Result{}},
		{"class cleared by an end tag", "www.lilyade.fr",
			func(*testing.T) string { return "<p>" + span + "x</span>Samedi 5 décembre 2026</p>" },
			Result{}},
		{"class cleared by an empty script's end tag", "www.lilyade.fr",
			func(*testing.T) string { return span + "x<script></script>Samedi 5 décembre 2026</span>" },
			Result{}},
		{"class kept across <br>", "www.lilyade.fr",
			func(*testing.T) string { return span + "Bientôt<br>Samedi 5 décembre 2026</span>" },
			Result{Date: "2026-12-05"}},
		{"Lieu without street, 1er", "www.retourdescene.net",
			func(*testing.T) string {
				return `<h3>Lieu</h3><p>Salle<br>Ville, Isère 38000 France</p><h3>Horaire</h3><p>1er mars 2027<br>21h</p>`
			},
			Result{Date: "2027-03-01", Time: "21:00", Venue: "Salle", Address: "38000 Ville"}},
		{"street ending with a comma, bare city line, zero-padded day", "www.retourdescene.net",
			func(*testing.T) string {
				return `<h3>Lieu</h3><p>Salle<br>1 All. X, <br>38400 Ville</p><h3>Horaire</h3><p>Jeudi 03 décembre 2026<br>20h &gt; 00h</p>`
			},
			Result{Date: "2026-12-03", Time: "20:00", Venue: "Salle", Address: "1 All. X, 38400 Ville"}},
		{"Lieu without postcode: no address", "www.retourdescene.net",
			func(*testing.T) string {
				return `<h3>Lieu</h3><p>Salle<br>Rue X<br>Lyon</p><h3>Horaire</h3><p>Le soir</p>`
			},
			Result{Venue: "Salle"}},
		{"no price: the description is still read, a free text price kept in it", "www.retourdescene.net",
			func(*testing.T) string {
				return `<a>Billetterie</a><p>Prix libre</p><h1>X</h1><p>Un  <a>Suivre</a>  duo.</p><h3>Lieu</h3>`
			},
			Result{Description: "Prix libre\n\nX\nUn duo."}},
		{"invisible characters dropped from the description, as from JSON-LD's", "www.retourdescene.net",
			func(*testing.T) string { return "<a>Billetterie</a><p>Ex\u00ademple\u200b\tici</p><h3>Lieu</h3>" },
			Result{Description: "Exemple ici"}},
		{"price with spaces and cents", "www.retourdescene.net",
			func(*testing.T) string { return "<a>Billetterie</a><p>12,50 € / 15 €</p><h3>Lieu</h3>" },
			Result{Price: "12,50–15 €"}},
		{"free, sold out", "www.retourdescene.net",
			func(*testing.T) string { return "<a>Billetterie</a><p>GRATUIT – sur réservation</p><h3>Lieu</h3>" },
			Result{Price: "Gratuit"}},
		{"micro-live: no « Billetterie », the price follows the date line", "www.retourdescene.net",
			func(*testing.T) string {
				return "<p>Bibliothèque</p><p>19 novembre 2026 – 18h30</p><p>Gratuit</p><h2>Ada</h2><p>Le jeudi.</p><h3>Lieu</h3>"
			},
			Result{Price: "Gratuit", Description: "Ada\nLe jeudi."}},
		{"La Source « Tarif D : »", "lasource-fontaine.fr",
			func(*testing.T) string {
				return "<strong>Date de début</strong><span>3 juin 2027</span><strong>Tarif</strong><span>Tarif D : 6 à 12 €</span>" +
					`<a href="https://billetterie.lasource-fontaine.fr/share/event/452-Aitawa">Réserver</a>`
			},
			Result{Date: "2027-06-03", Venue: "La Source", Price: "6–12 €", TicketURL: "https://billetterie.lasource-fontaine.fr/agenda/452-Aitawa?session=452"}},
		{"La Belle Électrique free, sold out: two ids, date and price kept", "www.la-belle-electrique.com",
			func(*testing.T) string {
				return `<p class="date-xl">21.11.26 / 20h</p><p>Grande Salle • Concert</p><p>Gratuit sur réservation</p>` +
					`<a href="https://billetterie.la-belle-electrique.com/share/event/7-A">Billetterie</a>` +
					`<a href="https://billetterie.la-belle-electrique.com/share/event/8-B">Revente</a>`
			},
			Result{Date: "2026-11-21", Time: "20:00", Price: "Gratuit"}},
		{"La Belle Électrique: the tag before the date and texts after « Billetterie » are no price", "www.la-belle-electrique.com",
			func(*testing.T) string {
				return `<span class="tag">Gratuit</span><p class="date-xl">05.12.26 / 23h30</p><p>Club</p><a>Billetterie</a><p>12 €</p>`
			},
			Result{Date: "2026-12-05", Time: "23:30"}},
		{"La Belle Électrique: « Où ? » right after « Billetterie », no description", "www.la-belle-electrique.com",
			func(*testing.T) string {
				return `<p class="date-xl">05.12.26 / 20h</p><a>Billetterie</a><h2>Où&nbsp;?</h2><p>Grande Salle</p>`
			},
			Result{Date: "2026-12-05", Time: "20:00"}},
		{"La Belle Électrique: credits and social links only, no description", "www.la-belle-electrique.com",
			func(*testing.T) string {
				return `<p class="date-xl">05.12.26 / 20h</p><a>Billetterie</a><h2>Ada</h2>` +
					`<p>©Photo</p><a class="social">YouTube</a><h2>Où ?</h2>`
			},
			Result{Date: "2026-12-05", Time: "20:00"}},
		{"La Belle Électrique: no « Billetterie », no description", "www.la-belle-electrique.com",
			func(*testing.T) string {
				return `<p class="date-xl">05.12.26 / 20h</p><h2>Ada</h2><p>Une voix.</p><h2>Où ?</h2>`
			},
			Result{Date: "2026-12-05", Time: "20:00"}},
		{"La Belle Électrique: a credit glued after a sentence is kept", "www.la-belle-electrique.com",
			func(*testing.T) string {
				return `<p class="date-xl">05.12.26 / 20h</p><a>Billetterie</a><h2>Ada</h2><p>Une voix. ©Photo</p><h2>Où ?</h2>`
			},
			Result{Date: "2026-12-05", Time: "20:00", Description: "Ada\nUne voix. ©Photo"}},
		{"La Belle Électrique: impossible date", "www.la-belle-electrique.com",
			func(*testing.T) string { return `<p class="date-xl">31.02.27 / 20h</p><p>12 €</p>` },
			Result{}},
		{"La Source without time or footer", "lasource-fontaine.fr",
			func(*testing.T) string { return "<strong>Date de début</strong><span>3 juin 2027</span>" },
			Result{Date: "2027-06-03", Venue: "La Source"}},
		{"La Source page without start date: not an event, no venue", "lasource-fontaine.fr",
			func(*testing.T) string {
				return `<strong>Date de début</strong><span>Bientôt</span><p class="ls-ico ls-ico-pin">1 rue X 38600 Fontaine</p>`
			},
			Result{}},
		{"rule of another host not applied", "www.retourdescene.net",
			func(t *testing.T) string { return fixture(t, "lilyade.html") },
			Result{Artist: "Les Hiboux + Nova Test"}},
		{"La Belle Électrique: a related event « COMPLET » says nothing of this one", "www.la-belle-electrique.com",
			func(*testing.T) string {
				return `<h1>Ada</h1><p class="date-xl">05.12.26 / 20h</p><h2>Nos autres concerts</h2><h3>COMPLET • Pomme</h3>`
			},
			Result{Date: "2026-12-05", Time: "20:00"}},
		{"La Belle Électrique: « COMPLET » with a no-break space", "www.la-belle-electrique.com",
			func(*testing.T) string { return `<h1>COMPLET&nbsp;• Ada</h1><p class="date-xl">05.12.26 / 20h</p>` },
			Result{Date: "2026-12-05", Time: "20:00", SoldOut: new(true)}},
		{"JSON-LD sold out without a date: kept beside the rule's date", "www.la-belle-electrique.com",
			func(*testing.T) string {
				return `<script type="application/ld+json">{"@type":"MusicEvent","name":"Ld","offers":{"availability":"https://schema.org/SoldOut"}}</script>` +
					`<p class="date-xl">05.12.26 / 20h</p>`
			},
			Result{Artist: "Ld", Date: "2026-12-05", Time: "20:00", SoldOut: new(true)}},
		{"a JSON-LD date: no billetterie link either", "www.la-belle-electrique.com",
			func(*testing.T) string {
				return ld + `<a href="https://billetterie.la-belle-electrique.com/share/event/7-A">B</a>`
			},
			Result{Artist: "Ld", Date: "2027-01-09", Time: "21:00"}},
	}
	// La Belle Électrique: the venue page's billetterie link, rebuilt from its id and slug only.
	const belle = "https://billetterie.la-belle-electrique.com"
	for _, tt := range []struct{ name, hrefs, want string }{
		{"share link", belle + "/share/event/747-Les-Hiboux", belle + "/agenda/747-Les-Hiboux?session=747"},
		{"agenda link, repeated", belle + "/agenda/699-X?session=699 " + belle + "/share/event/699-X", belle + "/agenda/699-X?session=699"},
		{"entities decoded before matching", belle + "/share/event/7-A&amp;B", belle + "/agenda/7-A?session=7"},
		{"query, fragment and accents dropped", belle + "/share/event/7-Caf%C3%A9?session=1&x=y#z", belle + "/agenda/7-Caf?session=7"},
		{"two ids: another concert's link may be among them", "https://reelax-tickets.example/e " + belle + "/share/event/7-A " + belle + "/share/event/8-B", ""},
		{"Reelax only, sold out", "https://reelax-tickets.com/e/n/x", "https://reelax-tickets.com/e/n/x"},
		{"Reelax repeated, www, slash and query dropped", "https://www.reelax-tickets.com/e/n/x/?utm=1 https://reelax-tickets.com/e/n/x#a", "https://reelax-tickets.com/e/n/x"},
		{"billetterie and Reelax: the billetterie", "https://reelax-tickets.com/e/n/x " + belle + "/share/event/7-A", belle + "/agenda/7-A?session=7"},
		{"two ids and Reelax: Reelax", belle + "/share/event/7-A https://reelax-tickets.com/e/n/x " + belle + "/share/event/8-B", "https://reelax-tickets.com/e/n/x"},
		{"two Reelax links", "https://reelax-tickets.com/e/n/x https://reelax-tickets.com/e/n/y", ""},
		{"neither", "mailto:accueil.billetterie@la-belle-electrique.com https://www.la-belle-electrique.com/fr/agenda/x", ""},
		{"Reelax over http", "http://reelax-tickets.com/e/n/x", ""},
		{"Reelax look-alike host", "https://reelax-tickets.com.evil.example/e/n/x", ""},
		{"Reelax userinfo", "https://reelax-tickets.com@evil.example/e/n/x", ""},
		{"Reelax port", "https://reelax-tickets.com:8443/e/n/x", ""},
		{"Reelax organiser page", "https://reelax-tickets.com/o/la-belle-electrique", ""},
		{"no id", belle + "/share/event/X", ""},
		{"id too long", belle + "/share/event/1234567890-X", ""},
		{"http", "http://billetterie.la-belle-electrique.com/share/event/7-A", ""},
		{"protocol-relative", "//billetterie.la-belle-electrique.com/share/event/7-A", ""},
		{"look-alike host", "https://billetterie.la-belle-electrique.com.evil.example/share/event/7-A", ""},
		{"userinfo", "https://billetterie.la-belle-electrique.com@evil.example/agenda/7-A", ""},
		{"port", "https://billetterie.la-belle-electrique.com:8443/agenda/7-A", ""},
		{"uppercase host", "https://BILLETTERIE.la-belle-electrique.com/agenda/7-A", ""},
	} {
		tests = append(tests, struct {
			name, host string
			html       func(t *testing.T) string
			want       Result
		}{"La Belle Électrique: " + tt.name, "www.la-belle-electrique.com", func(*testing.T) string {
			var b strings.Builder
			for h := range strings.FieldsSeq(tt.hrefs) {
				b.WriteString(`<a href="` + h + `">Billetterie</a>`)
			}
			return b.String()
		}, Result{TicketURL: tt.want}})
	}
	amperage := func(old, repl string) func(*testing.T) string {
		return func(t *testing.T) string { return strings.ReplaceAll(fixture(t, "amperage.html"), old, repl) }
	}
	austra := func(old, repl string) func(*testing.T) string {
		return func(t *testing.T) string { return strings.ReplaceAll(fixture(t, "austrarocks.html"), old, repl) }
	}
	const amperageAbout = "Nova Test est un collectif né à Grenoble, le 12 janvier 2027 à 20h."
	const amperageFull = "https://shotgun.live/events/nova-test-8"
	tests = append(tests, []struct {
		name, host string
		html       func(t *testing.T) string
		want       Result
	}{
		{"L'Ampérage: no price text", "www.amperage.fr", amperage("Préventes 5€ Early 7€ Regular  (+frais de loc.) / Sur place 10€", ""),
			Result{Artist: "NOVA TEST #8", Date: "2026-12-18", Time: "23:00", Venue: "L'Ampérage", Description: amperageAbout, TicketURL: amperageFull}},
		{"L'Ampérage: a pass over several nights left out", "www.amperage.fr",
			amperage("Préventes 5€ Early 7€ Regular  (+frais de loc.) / Sur place 10€", "Préventes 12,30€ /Pass 2 soirs 23,30€ / Pass 3 soirs 28,30€(+frais de loc.) / Sur place 15€"),
			Result{Artist: "NOVA TEST #8", Date: "2026-12-18", Time: "23:00", Venue: "L'Ampérage", Description: amperageAbout, Price: "12,30–15 €", TicketURL: amperageFull}},
		{"L'Ampérage: presale and door prices", "www.amperage.fr",
			amperage("Préventes 5€ Early 7€ Regular  (+frais de loc.) / Sur place 10€", "Préventes 17€ (+frais de loc.) / Sur place 20€"),
			Result{Artist: "NOVA TEST #8", Date: "2026-12-18", Time: "23:00", Venue: "L'Ampérage", Description: amperageAbout, Price: "17–20 €", TicketURL: amperageFull}},
		{"L'Ampérage: fees in brackets and a pass without a slash left out", "www.amperage.fr",
			amperage("Préventes 5€ Early 7€ Regular  (+frais de loc.) / Sur place 10€", "Préventes 12€ (+1,50€ de frais) - Pass 2 soirs 23€ / Sur place 15€"),
			Result{Artist: "NOVA TEST #8", Date: "2026-12-18", Time: "23:00", Venue: "L'Ampérage", Description: amperageAbout, Price: "12–15 €", TicketURL: amperageFull}},
		{"L'Ampérage: no Shotgun button (door sales)", "www.amperage.fr", amperage(`<a class="btn-bill" href="https://shotgun.live/events/nova-test-8" target="_blank">acheter votre billet</a>`, ""),
			Result{Artist: "NOVA TEST #8", Date: "2026-12-18", Time: "23:00", Venue: "L'Ampérage", Description: amperageAbout, Price: "5–10 €"}},
		{"L'Ampérage: no date, nothing but the title as artist", "www.amperage.fr", amperage("18 déc 2026", "Bientôt"),
			Result{Artist: "L'Ampérage — NOVA TEST #8"}},
		{"L'Ampérage: a JSON-LD artist wins over the h1", "www.amperage.fr",
			amperage("</head>", `<script type="application/ld+json">{"@type":"MusicEvent","name":"Ld"}</script></head>`),
			Result{Artist: "Ld", Date: "2026-12-18", Time: "23:00", Venue: "L'Ampérage", Description: amperageAbout, Price: "5–10 €", TicketURL: amperageFull}},
		{"L'Ampérage: an evening start in 12 h", "www.amperage.fr", amperage("23:00 – 04:00", "7:30 pm – 23:30"),
			Result{Artist: "NOVA TEST #8", Date: "2026-12-18", Time: "19:30", Venue: "L'Ampérage", Description: amperageAbout, Price: "5–10 €", TicketURL: amperageFull}},
		{"L'Ampérage: a night start in 12 h", "www.amperage.fr", amperage("23:00 – 04:00", "11:00 pm – 05:00"),
			Result{Artist: "NOVA TEST #8", Date: "2026-12-18", Time: "23:00", Venue: "L'Ampérage", Description: amperageAbout, Price: "5–10 €", TicketURL: amperageFull}},
		{"L'Ampérage: midnight in 12 h", "www.amperage.fr", amperage("23:00 – 04:00", "12:00 am – 06:00"),
			Result{Artist: "NOVA TEST #8", Date: "2026-12-18", Time: "00:00", Venue: "L'Ampérage", Description: amperageAbout, Price: "5–10 €", TicketURL: amperageFull}},
		{"Austra Rocks: no date block", "www.austrarocks.com", austra(`class="event-booking"`, `class="other"`),
			Result{Artist: "NOVA TEST Winter Edition"}},
		{"Austra Rocks: from midnight", "www.austrarocks.com",
			func(*testing.T) string {
				return `<div class="event-booking">Vendredi 11 décembre</div><p>Horaires : Minuit – 6h</p>`
			},
			Result{Date: "2026-12-11", Time: "00:00", Venue: "Austra Rocks"}},
		{"Austra Rocks: until midnight", "www.austrarocks.com",
			func(*testing.T) string {
				return `<div class="event-booking">Vendredi 11 décembre</div><p>Horaires : 19h – minuit</p>`
			},
			Result{Date: "2026-12-11", Time: "19:00", Venue: "Austra Rocks"}},
		{"Austra Rocks: not a date", "www.austrarocks.com", austra("Vendredi 11 Décembre", "Bientôt"),
			Result{Artist: "NOVA TEST Winter Edition"}},
	}...)
	for _, tt := range []struct{ host, prices, want string }{
		{"www.lilyade.fr", "de 8 à 12 €", "8–12 €"},
		{"www.lilyade.fr", "20€ (réduit) / 23€ (plein) / 15€ (abonné)", "20–23 €"},
		{"www.lilyade.fr", "Plein : 18€ - Abonné 12€<br><strong>Abonnement :</strong> de 7€ à 14€", "18 €"},
		{"www.austrarocks.com", "Early 10-12 € – Sur place 15 €", "10–15 €"},
		{"www.austrarocks.com", "Early 8 € + frais – Regular 10 € (+ frais de loc.) – Late 12 €<br>Vestiaire : 2 €", "8–12 €"},
		{"www.austrarocks.com", "Early 8 € (+ 1,50 € de frais) (complet) – Regular 10 € – Entrée + 1 soft 14 €", "10 €"},
	} {
		page, want := `<div class="event-booking">Vendredi 11 décembre</div><p>Prix : `+tt.prices, Result{Date: "2026-12-11", Venue: "Austra Rocks", Price: tt.want}
		if tt.host == "www.lilyade.fr" {
			page, want = span+"Vendredi 11 décembre</span><h5>Tarifs</h5><p>"+tt.prices, Result{Date: "2026-12-11", Price: tt.want}
		}
		tests = append(tests, struct {
			name, host string
			html       func(t *testing.T) string
			want       Result
		}{"prices: " + tt.prices, tt.host, func(*testing.T) string { return page }, want})
	}
	for _, tt := range []struct{ name, hrefs, want string }{
		{"with and without a language: one event", "https://shotgun.live/fr/events/x-1 https://shotgun.live/events/x-1", "https://shotgun.live/events/x-1"},
		{"query and fragment dropped, www", "https://www.shotgun.live/events/x-1?utm_source=a#b", "https://shotgun.live/events/x-1"},
		{"trailing slash", "https://shotgun.live/pt-br/events/x-1/", "https://shotgun.live/events/x-1"},
		{"two events", "https://shotgun.live/events/x-1 https://shotgun.live/events/x-2", ""},
		{"venue page only", "https://shotgun.live/fr/venues/l-amperage-le-stud", ""},
		{"relative link ignored", "/events/x-1", ""},
		{"look-alike host", "https://shotgun.live.evil.example/events/x-1", ""},
		{"http, stored as https", "http://shotgun.live/events/x-1", "https://shotgun.live/events/x-1"},
	} {
		tests = append(tests, struct {
			name, host string
			html       func(t *testing.T) string
			want       Result
		}{"Shotgun link: " + tt.name, "www.austrarocks.com", func(*testing.T) string {
			var b strings.Builder
			b.WriteString(`<div class="event-booking">Vendredi 11 décembre</div>`)
			for h := range strings.FieldsSeq(tt.hrefs) {
				b.WriteString(`<a href="` + h + `">Billetterie</a>`)
			}
			return b.String()
		}, Result{Date: "2026-12-11", Venue: "Austra Rocks", TicketURL: tt.want}})
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := Parse(strings.NewReader(tt.html(t)), tt.host, now); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("parse = %+v\nwant    %+v", got, tt.want)
			}
		})
	}
}

func TestSiteRule(t *testing.T) {
	t.Parallel()
	for host, ok := range map[string]bool{
		"www.lilyade.fr": true, "lilyade.fr": true, "WWW.LILYADE.FR": true, "www.lilyade.fr.": true, "www.retourdescene.net": true, "lasource-fontaine.fr": true,
		"www.la-belle-electrique.com": true, "billetterie.la-belle-electrique.com": false, // no rule there: one hop at most
		"lilyade.fr.evil.com": false, "evil-lilyade.fr": false, "www.www.lilyade.fr": false, "lilyade.fr:443": false, "": false,
	} {
		if got := siteRule(host) != nil; got != ok {
			t.Errorf("siteRule(%q) found = %v, want %v", host, got, ok)
		}
	}
}

func TestCityCase(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"GRENOBLE": "Grenoble", "SAINT-MARTIN-D'HÈRES": "Saint-Martin-d'Hères", "AIX-EN-PROVENCE": "Aix-en-Provence",
		"LE PONT-DE-CLAIX": "Le Pont-de-Claix", "L’ISLE-D’ABEAU": "L’Isle-d’Abeau", "PARIS 11E": "Paris 11e",
		"ÉCHIROLLES": "Échirolles", "Grenoble": "Grenoble", "La Tronche": "La Tronche", "38": "38", "": "",
	} {
		if got := cityCase(in); got != want {
			t.Errorf("cityCase(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFrenchDate(t *testing.T) {
	t.Parallel()
	for s, want := range map[string]string{
		"Samedi 21 novembre 2026": "2026-11-21", "21 novembre 2026": "2026-11-21", "1er mars 2027": "2027-03-01",
		"lundi 1er FÉVRIER 2027": "2027-02-01", "5 decembre 2026": "2026-12-05", "15 aout 2027": "2027-08-15",
		"Samedi 21 novembre 2026": "2026-11-21", " jeudi 3 juin 2027 ": "2027-06-03",
		"31 février 2027": "", "21 novembre": "", "le 21 novembre 2026": "", "Samedi 21 novembre 2026 – 20h": "",
		"21 brumaire 2026": "", "samedi 2026": "", "": "",
		// Abbreviations, dot optional (L'Ampérage: « 18 déc 2026 », « 16 jan 2027 »).
		"18 déc 2026": "2026-12-18", "3 sept. 2027": "2027-09-03", "1 juill. 2027": "2027-07-01", "1 juil 2027": "2027-07-01",
		"2 janv. 2027": "2027-01-02", "16 jan 2027": "2027-01-16", "3 mar 2027": "2027-03-03", "9 aoû 2027": "2027-08-09", "9 sep 2027": "2027-09-09", "14 févr. 2027": "2027-02-14", "14 fév 2027": "2027-02-14", "dé 2026": "", "18 dé 2026": "",
	} {
		if got := FrenchDate(s); got != want {
			t.Errorf("FrenchDate(%q) = %q, want %q", s, got, want)
		}
	}
}

func TestFrenchDateNear(t *testing.T) {
	t.Parallel()
	const today = "2026-11-18" // a Wednesday
	for s, want := range map[string]string{
		"Jeudi 19 novembre 2026": "2026-11-19",
		"19 novembre 2026":       "2026-11-19",
		"Mercredi 18 novembre":   "2026-11-18", // today
		"Mardi 17 novembre":      "2026-11-17", // yesterday, still listed: past, not next year
		"16 décembre":            "2026-12-16",
		"Mercredi 9 decembre":    "2026-12-09", // no accent (Austra Rocks)
		"Jeudi 21 janvier":       "2027-01-21",
		"Jeudi 1er avril":        "2027-04-01",
		"18 septembre":           "2027-09-18", // 10 months ahead
		"19 septembre":           "2026-09-19", // more: a past item
		"Samedi 18 décembre":     "2026-12-18", // a Friday: venues get weekdays wrong, the date wins
		"31 février":             "",
		"bientôt":                "",
		// A range: its start.
		"Du 18 novembre au 09 décembre":  "2026-11-18",
		"Du 13 mai 2027 au 02 juin 2027": "2027-05-13",
		"du  21 janvier au 3 février":    "2027-01-21",
	} {
		if got := FrenchDateNear(s, today); got != want {
			t.Errorf("FrenchDateNear(%q) = %q, want %q", s, got, want)
		}
	}
	if got := FrenchDateNear("29 février", "2027-11-18"); got != "2028-02-29" { // no 29th in 2027: the next leap year
		t.Errorf("FrenchDateNear(29 février) in 2027 = %q, want 2028-02-29", got)
	}
}

func TestPastFrenchDate(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ s, today, want string }{
		{"Samedi 21 novembre", "2026-12-04", "2026-11-21"},
		{"Samedi 21 novembre", "2027-09-20", "2026-11-21"},  // still listed ten months on: not next year's
		{"Mercredi 4 décembre", "2026-12-04", "2025-12-04"}, // today is not past
		{"29 février", "2027-03-01", ""},                    // none in 2027 nor 2026
		{"bientôt", "2026-12-04", ""},
	} {
		if got := PastFrenchDate(tt.s, tt.today); got != tt.want {
			t.Errorf("PastFrenchDate(%q, %s) = %q, want %q", tt.s, tt.today, got, tt.want)
		}
	}
}

func TestFrenchTime(t *testing.T) {
	t.Parallel()
	for s, want := range map[string]string{
		"20h00": "20:00", "20h": "20:00", "20 h 30": "20:30", "9h": "09:00", "20h > 01h (portes 20h, début 20h30)": "20:00",
		"portes 19H30": "19:30", "20 h": "20:00", "20 h 30": "20:30", "24h": "", "120h": "", "20h75": "", "20:00": "", "": "",
	} {
		if got := FrenchTime(s); got != want {
			t.Errorf("FrenchTime(%q) = %q, want %q", s, got, want)
		}
	}
}

func TestParseEdgeCases(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, html string
		want       Result
	}{
		{"UTC offset converted to Paris", `<script type="application/ld+json">{"@type":"MusicEvent","name":"A","startDate":"2027-07-04T19:00:00Z"}</script>`,
			Result{Artist: "A", Date: "2027-07-04", Time: "21:00"}},
		{"offset without seconds, as ISO 8601 allows", `<script type="application/ld+json">{"@type":"MusicEvent","name":"A","startDate":"2027-07-04T19:00+02:00"}</script>`,
			Result{Artist: "A", Date: "2027-07-04", Time: "19:00"}},
		{"offset without a colon, as ISO 8601's basic format writes it", `<script type="application/ld+json">{"@type":"MusicEvent","name":"A","startDate":"2027-07-04T19:00:00+0200"}</script>`,
			Result{Artist: "A", Date: "2027-07-04", Time: "19:00"}},
		{"entities decoded in every JSON-LD text, as WordPress encodes them", `<script type="application/ld+json">{"@type":"MusicEvent","performer":{"name":"Lilly Wood &amp; The Prick"},"location":{"name":"L&#8217;Ilyade","address":"1 rue d&#039;Ici"}}</script>`,
			Result{Artist: "Lilly Wood & The Prick", Venue: "L\u2019Ilyade", Address: "1 rue d'Ici"}},
		{"a bare-string location decoded too; « & » without « ; » left alone", `<script type="application/ld+json">{"@type":"MusicEvent","name":"Salle&regie &amp; Ben&notre; &semi;","location":"L&#8217;Ilyade"}</script>`,
			Result{Artist: "Salle&regie & Ben&notre; ;", Venue: "L\u2019Ilyade"}},
		{"offset in hours only", `<script type="application/ld+json">{"@type":"MusicEvent","name":"A","startDate":"2027-07-04T19:00:00+02"}</script>`,
			Result{Artist: "A", Date: "2027-07-04", Time: "19:00"}},
		{"invisible characters dropped from one-line fields", `<script type="application/ld+json">{"@type":"MusicEvent","name":"Fon\u00adtaines","location":{"name":"Salle\u200b\tX"}}</script>`,
			Result{Artist: "Fontaines", Venue: "Salle X"}},
		{"date only, no time", `<script type="application/ld+json">{"@type":"Festival","name":"F","startDate":"2027-07-04","location":"Plein air"}</script>`,
			Result{Artist: "F", Date: "2027-07-04", Venue: "Plein air"}},
		{"MusicEvent preferred, in @graph", `<script type="APPLICATION/LD+JSON" id="x">{"@graph":[{"@type":"Event","name":"Other"},{"@type":["Thing","MusicEvent"],"name":"Music"}]}</script>`,
			Result{Artist: "Music"}},
		{"ItemList of events", `<script type="application/ld+json">{"@type":"ItemList","itemListElement":[{"item":{"@type":"MusicEvent","name":"Listed"}}]}</script>`,
			Result{Artist: "Listed"}},
		{"title fallback, cut at the first separator", `<title>Artiste &amp; Co - Salle | Site</title>`, Result{Artist: "Artiste & Co"}},
		{"an icon's svg title is not the page's", `<svg><title>Icône</title></svg><title>Artiste - Salle</title>`, Result{Artist: "Artiste"}},
		{"og:title 'null' skipped", `<meta property="og:title" content="null"><meta name="twitter:title" content="Tw @ Venue">`, Result{Artist: "Tw"}},
		// La Belle Électrique prefixes sold-out and postponed events' titles.
		{"status prefix dropped", `<meta property="og:title" content="COMPLET • Luiza + Nagä">`, Result{Artist: "Luiza + Nagä"}},
		{"status prefix dropped, other dot and case", `<title>Reporté · La Fièvre - Salle</title>`, Result{Artist: "La Fièvre"}},
		{"a word without separator is the artist's", `<title>Complet Ensemble</title>`, Result{Artist: "Complet Ensemble"}},
		{"address as a string", `<script type="application/ld+json">{"@type":"MusicEvent","name":"A","location":{"name":"S","address":" 1 rue X, Lyon "}}</script>`,
			Result{Artist: "A", Venue: "S", Address: "1 rue X, Lyon"}},
		{"address array, no venue name", `<script type="application/ld+json">{"@type":"MusicEvent","name":"A","location":{"address":[{"streetAddress":"1 rue X","postalCode":"69001"}]}}</script>`,
			Result{Artist: "A", Address: "1 rue X, 69001"}},
		{"city not repeated when the street holds it", `<script type="application/ld+json">{"@type":"MusicEvent","name":"A","location":{"address":{"streetAddress":"1 rue X, 75001 Paris","postalCode":"75001","addressLocality":"PARIS"}}}</script>`,
			Result{Artist: "A", Address: "1 rue X, 75001 Paris"}},
		{"address equal to the venue dropped", `<script type="application/ld+json">{"@type":"MusicEvent","name":"A","location":{"name":"S","address":"S"}}</script>`,
			Result{Artist: "A", Venue: "S"}},
		{"sold out", `<script type="application/ld+json">{"@type":"MusicEvent","name":"A","offers":{"availability":"https://schema.org/SoldOut"}}</script>`,
			Result{Artist: "A", SoldOut: new(true)}},
		{"out of stock: sold out", `<script type="application/ld+json">{"@type":"MusicEvent","name":"A","offers":{"availability":"https://schema.org/OutOfStock"}}</script>`,
			Result{Artist: "A", SoldOut: new(true)}},
		{"discontinued: not told", `<script type="application/ld+json">{"@type":"MusicEvent","name":"A","offers":{"availability":"https://schema.org/Discontinued"}}</script>`,
			Result{Artist: "A"}},
		{"in stock, bare and lower case", `<script type="application/ld+json">{"@type":"MusicEvent","name":"A","offers":{"availability":"inStock"}}</script>`,
			Result{Artist: "A", SoldOut: new(false)}},
		{"no availability", `<script type="application/ld+json">{"@type":"MusicEvent","name":"A","offers":{"price":"10"}}</script>`,
			Result{Artist: "A", Price: "10 €"}},
		{"offers mixing sold out and in stock: not sold out", `<script type="application/ld+json">{"@type":"MusicEvent","name":"A","offers":[{"availability":"http://schema.org/SoldOut"},{"availability":"https://schema.org/InStock"}]}</script>`,
			Result{Artist: "A", SoldOut: new(false)}},
		{"garbage date ignored", `<script type="application/ld+json">{"@type":"MusicEvent","name":"A","startDate":"bientôt"}</script>`, Result{Artist: "A"}},
		{"nothing", `<p>Just a moment...</p>`, Result{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := Parse(strings.NewReader(tt.html), "", now); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("parse = %+v, want %+v", got, tt.want)
			}
		})
	}
}
