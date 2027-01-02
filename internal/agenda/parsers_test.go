package agenda

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"concerts/internal/prefill"
	"concerts/internal/store"
	"concerts/internal/validate"
)

// fixtureToday is the day the fixtures were downloaded.
const fixtureToday = "2026-11-18"

func venue(t *testing.T, key string) *Venue {
	t.Helper()
	i := slices.IndexFunc(Venues, func(v Venue) bool { return v.Key == key })
	if i < 0 {
		t.Fatalf("no venue %q", key)
	}
	return &Venues[i]
}

// row shows an event on one line, whitespace runs collapsed: id | artist | date time | venue, address | link | price,
// then « | genre <genre> », « | en vente <date> », « | description <text> » if any and « | complet » if sold out.
func row(e store.Event) string {
	s := fmt.Sprintf("%s | %s | %s %s | %s, %s | %s | %s",
		e.SourceID, e.Artist, e.Date, e.Time, e.Venue, e.Address, e.TicketURL, e.Price)
	if e.Genre != "" {
		s += " | genre " + e.Genre
	}
	if e.OnSaleDate != "" {
		s += " | en vente " + e.OnSaleDate
	}
	if e.Description != "" {
		s += " | description " + e.Description
	}
	if e.SoldOut {
		s += " | complet"
	}
	return strings.Join(strings.Fields(s), " ")
}

// parseFixture parses testdata/file as v's listing page at pageURL, then cleans the events
// as Sync does; an event the form would refuse shows as « invalid ».
func parseFixture(t *testing.T, v *Venue, file, pageURL string) (rows, next []string) {
	t.Helper()
	body, err := os.ReadFile("testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	items, nextURLs, err := v.parse(mustURL(t, pageURL), body, fixtureToday)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range items {
		e, ok := v.event(l)
		if !ok {
			rows = append(rows, "invalid: "+l.id)
			continue
		}
		rows = append(rows, row(e))
	}
	for _, u := range nextURLs {
		next = append(next, u.String())
	}
	return rows, next
}

// TestParsers: the fixtures are listings trimmed to a few items, keeping the cases each venue
// shows (filtered categories, status words, series names, dates without year or ranges).
func TestParsers(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		venue, file, page string
		want, next        []string
	}{
		{
			// « L'Ange du foyer » (théâtre), La Bouche (cabaret) and Dedienne (humour) left out;
			// Stephan Eicher (théâtre and musique): one show, one id per date. Its halls are the house's.
			venue: "mc2", file: "mc2.json", page: "https://www.mc2grenoble.fr/wp-json/tribe/events/v1/events?categories=musique&per_page=50",
			want: []string{
				"61600 | Raphaël – Karaoké | 2026-11-19 20:00 | MC2, 4 rue Paul Claudel, 38100 Grenoble | https://www.mc2grenoble.fr/spectacle/raphael-cyril-teste-karaoke/ | 42 €",
				"61424 | Último helecho | 2026-11-19 20:00 | MC2, 4 rue Paul Claudel, 38100 Grenoble | https://www.mc2grenoble.fr/spectacle/ultimo-helecho/ | 34 € | genre Danse",
				"61602 | Jouer la lumière | 2026-12-06 11:00 | MC2, 4 rue Paul Claudel, 38100 Grenoble | https://www.mc2grenoble.fr/spectacle/jouer-la-lumiere/ | 13 €",
				"61604 | Symphonie africaine | 2026-12-19 20:00 | MC2, 4 rue Paul Claudel, 38100 Grenoble | https://www.mc2grenoble.fr/spectacle/symphonie-africaine/ | 45 € | genre Jazz",
				"10026980 | Stephan Eicher – Seul en scène | 2027-01-20 20:00 | MC2, 4 rue Paul Claudel, 38100 Grenoble | https://www.mc2grenoble.fr/spectacle/stephan-eicher-seul-en-scene/2027-01-20/ | 46 € | genre Musique, Théâtre | description Dans ce seul en scène musical mis en scène par François Gremaud, Stephan Eicher se raconte autrement.",
				"10026981 | Stephan Eicher – Seul en scène | 2027-01-21 20:00 | MC2, 4 rue Paul Claudel, 38100 Grenoble | https://www.mc2grenoble.fr/spectacle/stephan-eicher-seul-en-scene/2027-01-21/ | 46 € | genre Musique, Théâtre",
				// Edited in: a venue of `[]` (as a tour gives), no venue key, a venue of a wrong
				// field type: kept, without the compiled address.
				"10030001 | Nova Test en tournée | 2027-02-01 20:00 | MC2, | https://www.mc2grenoble.fr/spectacle/tournee-en-isere/ | 20 € | description L’ensemble Nova Test joue « Tirol ». Puis une tournée.",
				"10030002 | Les Hiboux | 2027-02-02 20:00 | MC2, | https://www.mc2grenoble.fr/spectacle/les-hiboux/ | 20 €",
				"10030003 | Faith in Test | 2027-02-03 20:00 | MC2, | https://www.mc2grenoble.fr/spectacle/faith-in-test/ | 20 €",
				// Edited in, outside halls: named, with an entity; without street; marked up, without
				// address; without a name (elsewhere).
				"10030004 | Nova Test | 2027-02-04 20:00 | L’Odyssée, Eybens, 89 avenue Jean Jaurès, 38320 Eybens | https://www.mc2grenoble.fr/spectacle/nova-test-odyssee/ | 20 €",
				"10030005 | Les Hiboux à Meylan | 2027-02-05 20:00 | L’Hexagone, Meylan, 38240 Meylan | https://www.mc2grenoble.fr/spectacle/les-hiboux-hexagone/ | 20 €",
				"10030006 | Les Hiboux en tournée | 2027-02-06 20:00 | Tournée en Isère Création itinérante, | https://www.mc2grenoble.fr/spectacle/tournee-hiboux/ | 20 €",
				"10030007 | Faith in Test au musée | 2027-02-07 20:00 | MC2, | https://www.mc2grenoble.fr/spectacle/sans-nom/ | 20 €",
				// Markup inside a word: no space added.
				"10030008 | Nova Test encore | 2027-02-08 20:00 | L’Odyssée, Eybens, | https://www.mc2grenoble.fr/spectacle/nova-test-odyssee-2/ | 20 €",
			},
		},
		{
			// Visit and training left out; « COMPLET • », « REPORTÉ • » and series names stripped.
			// La Face B is the venue's second hall, with its own address.
			venue: "belle-electrique", file: "belle-electrique.html", page: "https://www.la-belle-electrique.com/fr/programmation",
			want: []string{
				"the-inspector-cluzo | The Inspector Cluzo + Grant Haua | 2026-11-18 20:00 | La Belle Électrique, 12 esplanade Andry Farcy, 38000 Grenoble | https://www.la-belle-electrique.com/fr/agenda/the-inspector-cluzo | | genre Rock",
				"sniper | Sniper + Kenz | 2026-11-19 20:00 | La Belle Électrique, 12 esplanade Andry Farcy, 38000 Grenoble | https://www.la-belle-electrique.com/fr/agenda/sniper | | genre Rap | complet",
				"face-b-live-milena | Milena | 2026-11-19 20:30 | La Face B, 42 boulevard Clemenceau, 38100 Grenoble | https://www.la-belle-electrique.com/fr/agenda/face-b-live-milena | | genre Pop, Folk",
				"les-femmes-sen-melent-jasmine-not-jafar-op16-goupile-2026 | Jasmine Not Jafar + Goupile + OP.16 | 2026-11-21 20:00 | La Belle Électrique, 12 esplanade Andry Farcy, 38000 Grenoble | https://www.la-belle-electrique.com/fr/agenda/les-femmes-sen-melent-jasmine-not-jafar-op16-goupile-2026 | | genre Électro",
				"aperomix-non-binary-beats | Non-Binary Beats + Pat'Soucis | 2026-11-24 20:00 | La Face B, 42 boulevard Clemenceau, 38100 Grenoble | https://www.la-belle-electrique.com/fr/agenda/aperomix-non-binary-beats | | genre Reggaeton, Shatta, Tekno, DJ sets",
				"face-b-festival-dolce-cinema | Soirée d'ouverture - Festival Dolce Cinema | 2026-11-26 20:30 | La Face B, 42 boulevard Clemenceau, 38100 Grenoble | https://www.la-belle-electrique.com/fr/agenda/face-b-festival-dolce-cinema | | genre Récit polyphonique méditerranéen",
				"kadavar | Kadavar + Scott Hepple and the Sun Band | 2026-12-01 20:00 | La Belle Électrique, 12 esplanade Andry Farcy, 38000 Grenoble | https://www.la-belle-electrique.com/fr/agenda/kadavar | | genre Rock",
				// No genre line: the h4 holds the hall only.
				"lou-sonata-3 | Lou ! Sonata 3 - Concert Dessiné | 2027-05-14 20:00 | La Belle Électrique, 12 esplanade Andry Farcy, 38000 Grenoble | https://www.la-belle-electrique.com/fr/agenda/lou-sonata-3 |",
				// 2027-01-02: title parts naming no artist, « Jour 1 » kept with its title, « LA FACE B ».
				"aperomix-maldito-latino | Maldito Latino | 2027-01-05 20:00 | La Face B, 42 boulevard Clemenceau, 38100 Grenoble | https://www.la-belle-electrique.com/fr/agenda/aperomix-maldito-latino | | genre Reggaeton, Cumbia, Funk, DJ sets",
				"inauguration-salle-de-concert-la-face-b-jour-1 | Inauguration salle de concert La Face B • Jour 1 | 2027-01-08 19:00 | La Face B, 42 boulevard Clemenceau, 38100 Grenoble | https://www.la-belle-electrique.com/fr/agenda/inauguration-salle-de-concert-la-face-b-jour-1 | | genre Électro, Punk, Cumbia, Musiques du monde",
				"la-face-b-holy-bones | Holy Bones | 2027-03-05 20:00 | La Face B, 42 boulevard Clemenceau, 38100 Grenoble | https://www.la-belle-electrique.com/fr/agenda/la-face-b-holy-bones | | genre Rock",
				"la-face-b-mac-gyver-shp | MAC GYVER SHP + MARIUS + JOLIE PERSPECTIVE | 2027-02-06 20:00 | La Face B, 42 boulevard Clemenceau, 38100 Grenoble | https://www.la-belle-electrique.com/fr/agenda/la-face-b-mac-gyver-shp | | genre Dub, Électro",
			},
			next: []string{"https://www.la-belle-electrique.com/fr/programmation?from=2027-02"},
		},
		{
			// Ranges « Du … au … » start on their first day; a tour name after « | » dropped.
			// Its « Suivant » was edited to point back to the first page.
			venue: "belle-electrique", file: "belle-electrique-2.html", page: "https://www.la-belle-electrique.com/fr/programmation?from=2027-02",
			want: []string{
				"acid-arab-live | Acid Arab live + Kasbah + Kbira | 2027-02-05 20:00 | La Belle Électrique, 12 esplanade Andry Farcy, 38000 Grenoble | https://www.la-belle-electrique.com/fr/agenda/acid-arab-live | | genre Électro",
				"eczodia-nkn-rouge | ECZODIA + NKN + ROÜGE | 2027-02-20 23:55 | La Belle Électrique, 12 esplanade Andry Farcy, 38000 Grenoble | https://www.la-belle-electrique.com/fr/agenda/eczodia-nkn-rouge | | genre Techno, Soirées Electro",
				"skip-the-use | Skip The Use + SUPREME NIGHTCLUB | 2027-03-13 20:00 | La Belle Électrique, 12 esplanade Andry Farcy, 38000 Grenoble | https://www.la-belle-electrique.com/fr/agenda/skip-the-use | | genre Rock | complet",
			},
			next: []string{"https://www.la-belle-electrique.com/fr/programmation"},
		},
		{
			// Music only; dates without year (Eloïz's edited to yesterday: a past item still
			// listed, which Sync skips); another hall; ticket links on ticketing sites.
			venue: "lilyade", file: "lilyade.html", page: "https://www.lilyade.fr/programmation/",
			want: []string{
				"6194 | Rakoon + Sumac Dub + Bladi Sound System | 2026-11-21 20:00 | L'ilyade, 32 rue de la Fauconnière, 38170 Seyssinet-Pariset | https://www.retourdescene.net/agenda/#billetterie |",
				"6029 | Eloïz | 2026-11-17 20:30 | L'ilyade, 32 rue de la Fauconnière, 38170 Seyssinet-Pariset | https://www.rpo.net/spectacles/eloiz |",
				"6228 | 60e Déferlante / One Shot Festival | 2026-12-05 20:00 | L'ilyade, 32 rue de la Fauconnière, 38170 Seyssinet-Pariset | https://www.helloasso.com/associations/music-5/evenements/60e-deferlants |",
				"6583 | Joey Gluten + Krav Boca + Tedaak + Ponderale | 2026-12-18 20:00 | L'ilyade, 32 rue de la Fauconnière, 38170 Seyssinet-Pariset | https://www.billetweb.fr/joey-gluten-krav-boca-tedeak-ponderale |",
				"6134 | Pop Corn | 2027-01-21 19:30 | L'ilyade, 32 rue de la Fauconnière, 38170 Seyssinet-Pariset | https://billetterie-lilyade.mapado.com/event/740002-big-ukulele-syndicate-pop-corn |",
				"6175 | Balade Musicale | 2027-05-23 10:30 | Centre de Loisirs Jean-Moulin, Seyssinet-Pariset | https://billetterie-lilyade.mapado.com/event/742347-balade-musicale-verdee |",
				"5919 | Bernard Minet Metal Band | 2027-05-29 19:30 | L'ilyade, 32 rue de la Fauconnière, 38170 Seyssinet-Pariset | https://my.weezevent.com/bernard-minet-metal-band-grenoble-lilyade-seyssinet-pariset |",
			},
			next: []string{"https://www.lilyade.fr/programmation/2/"},
		},
		{
			// The talk left out; the year from the month block; « 00h00 – 06h00 » starts at midnight.
			venue: "amperage", file: "amperage.html", page: "https://www.amperage.fr/la-programmation/",
			want: []string{
				"930 | Mon Corps Sait ! Du corset au corps qui sait. | 2026-11-18 19:30 | L'Ampérage, 163 cours Berriat, 38000 Grenoble | https://www.amperage.fr/evenements/mon-corps-sait-du-corset-au-corps-qui-sait/ | | genre Show, Seule en scène",
				"892 | Doomsday | 2026-11-20 00:00 | L'Ampérage, 163 cours Berriat, 38000 Grenoble | https://www.amperage.fr/evenements/doomsday/ | | genre Techno, Club",
				"752 | MDNS | 2026-11-26 20:00 | L'Ampérage, 163 cours Berriat, 38000 Grenoble | https://www.amperage.fr/evenements/mdns/ | | genre Pop, Rock",
				"834 | Desire and Johnny Jewel | 2026-12-01 20:00 | L'Ampérage, 163 cours Berriat, 38000 Grenoble | https://www.amperage.fr/evenements/desire-and-johnny-jewel/ | | genre Synth pop",
				"937 | Lenaïg | 2027-02-10 20:00 | L'Ampérage, 163 cours Berriat, 38000 Grenoble | https://www.amperage.fr/evenements/lenaig/ | | genre Dark pop, Pop rock",
			},
		},
		{
			// Young audience and stand-up left out; « \ COMPLET / » and a trailing « – » stripped.
			venue: "la-source", file: "la-source.html", page: "https://lasource-fontaine.fr/programme/",
			want: []string{
				"aitawa-captain-xxi | Aïtawa + Captain XXI | 2026-11-19 | La Source, 38 avenue Lénine, 38600 Fontaine | https://lasource-fontaine.fr/event/aitawa-captain-xxi/ | | genre Latin, Psychédélique",
				"6331 | Harold Lopez-Nussa – Suite Habana | 2026-11-25 | La Source, 38 avenue Lénine, 38600 Fontaine | https://lasource-fontaine.fr/event/6331/ | | genre Ciné-concert, Jazz, Latin",
				"le-truc | Le TRUC | 2027-01-15 | La Source, 38 avenue Lénine, 38600 Fontaine | https://lasource-fontaine.fr/event/le-truc/ | | genre Animation, Chanson | complet",
				"manon-lisa | Manon Lisa | 2027-05-12 | La Source, 38 avenue Lénine, 38600 Fontaine | https://lasource-fontaine.fr/event/manon-lisa/ | | genre Chanson, Pop",
			},
		},
		{
			// Training left out; « (COMPLET) » stripped; halls with and without their town.
			venue: "retour-de-scene", file: "retour-de-scene.html", page: "https://www.retourdescene.net/agenda/",
			want: []string{
				"390755 | Ada Unn | 2026-11-19 | Bibliothèque Centre Ville, | https://www.retourdescene.net/microlive-ada-unn/ | | genre Micro-live",
				"389827 | RAKOON + SUMAC DUB + BLADI SOUND SYSTEM | 2026-11-21 | Ilyade, Seyssinet-Pariset | https://www.retourdescene.net/rakoon-sumac-dub-bladi-sound-system/ |",
				"390570 | BONNE NUIT + LOREN 6 | 2026-12-03 | L'Aquarium, | https://www.retourdescene.net/bonne-nuit/ |",
				"390401 | BEN PLG | 2026-12-09 | La Belle Electrique, Grenoble | https://www.retourdescene.net/ben-plg/ | | complet",
				"390873 | HK | 2027-05-15 | La Belle Electrique, | https://www.retourdescene.net/hk/ |",
			},
		},
		{
			// The comedy night and the gallery's image slides left out; dates without year, one
			// without accent; the past (`close`) one dated before today, not next year.
			venue: "austra-rocks", file: "austrarocks.html", page: "https://www.austrarocks.com/villes/grenoble/",
			want: []string{
				"nova-test-winter-edition | NOVA TEST Winter Edition | 2026-12-11 | Austra Rocks, Pôle de loisirs Neyrpic – Belledonne, 38400 Saint-Martin-d'Hères | https://www.austrarocks.com/evenements/nova-test-winter-edition/ |",
				"les-hiboux-nova-test | Les Hiboux + Nova Test + Faith in Test | 2026-12-09 | Austra Rocks, Pôle de loisirs Neyrpic – Belledonne, 38400 Saint-Martin-d'Hères | https://www.austrarocks.com/evenements/les-hiboux-nova-test/ |",
				"les-hiboux-birthday | LES HIBOUX BIRTHDAY | 2026-11-14 | Austra Rocks, Pôle de loisirs Neyrpic – Belledonne, 38400 Saint-Martin-d'Hères | https://www.austrarocks.com/evenements/les-hiboux-birthday/ |",
			},
		},
		{
			// Grenoble-area towns only: Annecy, Lyon / Décines-Charpieu and Voiron left out, and
			// Ambre's card without a page.
			venue: "rpo", file: "rpo.html", page: "https://www.rpo.net/agenda/advanced-search/24023",
			want: []string{
				"goldmen 2026-12-04 | GOLDMEN | 2026-12-04 | Grenoble, | https://www.rpo.net/spectacles/goldmen |",
				"christophe-mae 2026-12-05 | CHRISTOPHE MAÉ | 2026-12-05 | Grenoble, | https://www.rpo.net/spectacles/christophe-mae |",
				"marine 2026-12-05 | MARINE | 2026-12-05 | Grenoble, | https://www.rpo.net/spectacles/marine |",
				"leon-phal 2027-01-21 | LÉON PHAL | 2027-01-21 | Fontaine, | https://www.rpo.net/spectacles/leon-phal |",
				"motocultor-festival 2027-01-28 | MOTOCULTOR FESTIVAL | 2027-01-28 | Seyssinet-Pariset, | https://www.rpo.net/spectacles/motocultor-festival |",
				"vaudou-game 2027-02-11 | VAUDOU GAME | 2027-02-11 | Saint-Martin-d'Hères, | https://www.rpo.net/spectacles/vaudou-game |",
				"soiree-stoner-metal 2027-03-20 | SOIRÉE STONER METAL | 2027-03-20 | Saint-Martin-d'Hères, | https://www.rpo.net/spectacles/soiree-stoner-metal |",
				"uuhai 2027-04-04 | UUHAI | 2027-04-04 | Saint-Martin-d'Hères, | https://www.rpo.net/spectacles/uuhai |",
			},
		},
	} {
		t.Run(tc.file, func(t *testing.T) {
			t.Parallel()
			rows, next := parseFixture(t, venue(t, tc.venue), tc.file, tc.page)
			if !slices.Equal(rows, tc.want) || !slices.Equal(next, tc.next) {
				t.Errorf("got\n%s\nnext %q\nwant\n%s\nnext %q", strings.Join(rows, "\n"), next, strings.Join(tc.want, "\n"), tc.next)
			}
		})
	}
}

// TestBellePages: the fetcher follows « Suivant » once, though the second page links back to the first.
func TestBellePages(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var requests []string
	client := testSite(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests = append(requests, r.URL.RequestURI())
		mu.Unlock()
		file := map[string]string{"/fr/programmation": "belle-electrique.html", "/fr/programmation?from=2027-02": "belle-electrique-2.html"}[r.URL.RequestURI()]
		body, err := os.ReadFile("testdata/" + file)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=UTF-8")
		_, _ = w.Write(body)
	})
	v := *venue(t, "belle-electrique")
	v.Site = append(v.Site[:0:0], "www.example.com")
	v.Listings = []string{"https://www.example.com/fr/programmation"}
	s := &sleeps{}
	items, pages, err := newFetcher(client, s).listing(context.Background(), &v, fixtureToday)
	if err != nil || pages != 2 || len(items) != 15 || len(requests) != 2 || !slices.Equal(s.d, []time.Duration{v.Delay}) {
		t.Errorf("listing = %d items, %d pages, %v; requests %v, sleeps %v", len(items), pages, err, requests, s.d)
	}
}

func TestCleanTitle(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]struct {
		s    string
		full bool
	}{
		"COMPLET • Sniper + Kenz":                             {"Sniper + Kenz", true},
		"Complet · Sniper":                                    {"Sniper", true},
		"REPORTÉ • Izïa":                                      {"Izïa", false},
		"ANNULÉ - Izïa":                                       {"Izïa", false},
		"BEN PLG (COMPLET)":                                   {"BEN PLG", true},
		"Le TRUC  \\  COMPLET /":                              {"Le TRUC", true},
		"Le TRUC / Complet":                                   {"Le TRUC", true},
		"REPORTÉ • X (COMPLET)":                               {"X", true},
		"Suite Habana –":                                      {"Suite Habana", false},
		"Completement Fou":                                    {"Completement Fou", false},
		"  The   Inspector Cluzo ":                            {"The Inspector Cluzo", false},
		"Les Complets du Rock • Live":                         {"Les Complets du Rock • Live", false},
		"Report (annulé)":                                     {"Report", false},
		"Raphaël – Karaoké":                                   {"Raphaël – Karaoké", false},
		"AC/DC Tribute":                                       {"AC/DC Tribute", false},
		"COMPLET • REPORTÉ • Les Ogres":                       {"Les Ogres", true},
		"Elmer Food Beat + 1ère partie":                       {"Elmer Food Beat", false},
		"X + 1re Partie (COMPLET)":                            {"X", true},
		"MØL + Guest":                                         {"MØL", false},
		"Y + guests \\ COMPLET /":                             {"Y", true},
		"Avaland (Release Party) + Lionsoul + Scale Of Alkan": {"Avaland + Lionsoul + Scale Of Alkan", false},
		"Guest + Partie":                                      {"Guest + Partie", false},
	} {
		s, full, _ := cleanTitle(in)
		if s != want.s || full != want.full {
			t.Errorf("cleanTitle(%q) = %q, %v; want %q, %v", in, s, full, want.s, want.full)
		}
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
		if got := belleArtist(in); got != want {
			t.Errorf("belleArtist(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCleanTitleNotice(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"REPORTÉ · Zaoui + Nava": store.Postponed, // La Belle Électrique, 2027-01-02
		"X (REPORTE)":            store.Postponed,
		"ANNULÉ • COMPLET • X":   store.Cancelled,
		"ANNULÉE - X":            store.Cancelled,
		"REPORTÉ • X (ANNULÉ)":   store.Cancelled,
		"COMPLET • X":            "",
		"Les Reportés":           "",
	} {
		if _, _, got := cleanTitle(in); got != want {
			t.Errorf("cleanTitle(%q): notice %q, want %q", in, got, want)
		}
	}
}

func TestListingDate(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"Jeudi 19 novembre 2026":         "2026-11-19",
		"19 novembre 2026":               "2026-11-19",
		"Mercredi 18 novembre":           "2026-11-18", // today
		"Mardi 17 novembre":              "2026-11-17", // yesterday, still listed: past, not next year
		"Du 18 novembre au 09 décembre":  "2026-11-18",
		"Du 13 mai 2027 au 02 juin 2027": "2027-05-13",
		"du  21 janvier au 3 février":    "2027-01-21",
		"bientôt":                        "",
	} {
		if got := listingDate(in, fixtureToday); got != want {
			t.Errorf("listingDate(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEvent(t *testing.T) {
	t.Parallel()
	v := &Venue{Name: "La Salle", Site: []string{"www.example.com"}, Ticketing: []string{"billetweb.fr"}}
	base := listed{id: "x", artist: "Les Hiboux", date: "2026-12-01", page: "https://www.example.com/e/x"}
	long := strings.Repeat("a", 120)
	for _, tc := range []struct {
		name string
		edit func(*listed)
		want string // row, or "invalid"
	}{
		{"plain", func(*listed) {}, "x | Les Hiboux | 2026-12-01 | La Salle, | https://www.example.com/e/x |"},
		{"ticketing site", func(l *listed) { l.ticket = "https://www.billetweb.fr/hiboux" },
			"x | Les Hiboux | 2026-12-01 | La Salle, | https://www.billetweb.fr/hiboux |"},
		{"ticket elsewhere: the event page", func(l *listed) { l.ticket = "https://evil.example/pay" },
			"x | Les Hiboux | 2026-12-01 | La Salle, | https://www.example.com/e/x |"},
		{"page elsewhere: no link", func(l *listed) { l.page = "https://evil.example/e" }, "x | Les Hiboux | 2026-12-01 | La Salle, | |"},
		{"full: a flag, the price kept whole", func(l *listed) { l.price, l.full = "De 12 € à 35 € selon tarif", true },
			"x | Les Hiboux | 2026-12-01 | La Salle, | https://www.example.com/e/x | De 12 € à 35 € selon tarif | complet"},
		{"full without a price", func(l *listed) { l.full = true },
			"x | Les Hiboux | 2026-12-01 | La Salle, | https://www.example.com/e/x | | complet"},
		{"price over 30 runes dropped", func(l *listed) { l.price = long },
			"x | Les Hiboux | 2026-12-01 | La Salle, | https://www.example.com/e/x |"},
		{"genre clipped", func(l *listed) { l.genre = long },
			"x | Les Hiboux | 2026-12-01 | La Salle, | https://www.example.com/e/x | | genre " + strings.Repeat("a", 59) + "…"},
		{"invalid genre dropped, the event kept", func(l *listed) { l.genre = "Ro\x07ck" },
			"x | Les Hiboux | 2026-12-01 | La Salle, | https://www.example.com/e/x |"},
		// Event pages fill these too: a bad one is dropped, never the event.
		{"invalid price dropped, the event kept", func(l *listed) { l.price = "1\x07 €" },
			"x | Les Hiboux | 2026-12-01 | La Salle, | https://www.example.com/e/x |"},
		{"invalid address dropped, the event kept", func(l *listed) { l.venue, l.address = "L'Aquarium", "Gre\x07noble" },
			"x | Les Hiboux | 2026-12-01 | L'Aquarium, | https://www.example.com/e/x |"},
		{"on-sale date and description", func(l *listed) { l.onSale, l.description = "2026-11-25", "Un.\nDeux." },
			"x | Les Hiboux | 2026-12-01 | La Salle, | https://www.example.com/e/x | | en vente 2026-11-25 | description Un. Deux."},
		{"on-sale date after the concert dropped", func(l *listed) { l.onSale = "2026-12-02" },
			"x | Les Hiboux | 2026-12-01 | La Salle, | https://www.example.com/e/x |"},
		{"malformed on-sale date dropped", func(l *listed) { l.onSale = "2026-13-01" },
			"x | Les Hiboux | 2026-12-01 | La Salle, | https://www.example.com/e/x |"},
		{"invalid description dropped, the event kept", func(l *listed) { l.description = "Un\x07." },
			"x | Les Hiboux | 2026-12-01 | La Salle, | https://www.example.com/e/x |"},
		{"artist clipped", func(l *listed) { l.artist = long },
			"x | " + strings.Repeat("a", 99) + "… | 2026-12-01 | La Salle, | https://www.example.com/e/x |"},
		{"another hall", func(l *listed) { l.venue, l.address = "L'Aquarium", "Grenoble" },
			"x | Les Hiboux | 2026-12-01 | L'Aquarium, Grenoble | https://www.example.com/e/x |"},
		{"invalid hall: the venue's own, without the hall's address", func(l *listed) { l.venue, l.address = "L'Aqua\x07rium", "Grenoble" },
			"x | Les Hiboux | 2026-12-01 | La Salle, | https://www.example.com/e/x |"},
		{"no artist", func(l *listed) { l.artist = " " }, "invalid"},
		{"no date", func(l *listed) { l.date = "" }, "invalid"},
		{"no id", func(l *listed) { l.id = "" }, "invalid"},
		{"id too long", func(l *listed) { l.id = strings.Repeat("i", 257) }, "invalid"},
	} {
		l := base
		tc.edit(&l)
		e, ok := v.event(l)
		got := "invalid"
		if ok {
			got = row(e)
		}
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
	// A hall with a compiled address: its own events take it, other halls keep the listing's.
	own := &Venue{Name: "L'ilyade", Address: "32 rue de la Fauconnière, 38170 Seyssinet-Pariset", Site: []string{"www.example.com"}}
	for _, tc := range []struct {
		name string
		v    *Venue
		edit func(*listed)
		want string // venue, address
	}{
		{"own event", own, func(*listed) {}, "L'ilyade, 32 rue de la Fauconnière, 38170 Seyssinet-Pariset"},
		{"the listing names the hall, another case, with a town", own, func(l *listed) { l.venue, l.address = "L'ILYADE", "Seyssinet-Pariset" },
			"L'ilyade, 32 rue de la Fauconnière, 38170 Seyssinet-Pariset"},
		{"another hall", own, func(l *listed) { l.venue, l.address = "Église Saint-Martin", "Seyssinet-Pariset" },
			"Église Saint-Martin, Seyssinet-Pariset"},
		{"elsewhere", own, func(l *listed) { l.elsewhere = true }, "L'ilyade,"},
		{"invalid hall", own, func(l *listed) { l.venue, l.address = "Égli\x07se", "Seyssinet-Pariset" }, "L'ilyade,"},
		{"promoter", &Venue{Name: "RPO", Site: []string{"www.example.com"}, Promoter: true},
			func(l *listed) { l.venue, l.address = "Grenoble", "" }, "Grenoble,"},
	} {
		l := base
		tc.edit(&l)
		e, ok := tc.v.event(l)
		if got := strings.TrimSpace(e.Venue + ", " + e.Address); !ok || got != tc.want {
			t.Errorf("%s: got %q (%v), want %q", tc.name, got, ok, tc.want)
		}
	}
}

// TestFill: an event page's address fills another hall's or an event elsewhere, never the
// venue's own (Venue.Address).
func TestFill(t *testing.T) {
	t.Parallel()
	d := store.EventDetail{Address: "42 boulevard Exemple, 38100 Grenoble"}
	for _, tc := range []struct {
		name string
		l    listed
		want string
	}{
		{"own hall", listed{}, ""},
		{"another hall", listed{venue: "L'Aquarium"}, d.Address},
		{"elsewhere", listed{elsewhere: true}, d.Address},
		{"the listing's wins", listed{venue: "L'Aquarium", address: "Grenoble"}, "Grenoble"},
	} {
		fill(&tc.l, d)
		if tc.l.address != tc.want {
			t.Errorf("%s: address %q, want %q", tc.name, tc.l.address, tc.want)
		}
	}
}

// TestGenre: listing labels joined in order, duplicates dropped; all-caps ones lowercased then
// capitalised, with their accents back; mixed case kept.
func TestGenre(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		in   []string
		want string
	}{
		{[]string{"ELECTRO CUIVRé"}, "Électro cuivré"},
		{[]string{"ELECTRO / CINE-CONCERT", "club"}, "Électro, Ciné-concert, Club"},
		{[]string{"MUSIQUE ELECTRONIQUE EXPERIMENTALE"}, "Musique électronique expérimentale"},
		{[]string{"DJ set", "ciné-concert"}, "DJ set, Ciné-concert"},
		{[]string{"Pop / Folk", " pop ", "FOLK", ""}, "Pop, Folk"},
		{[]string{"HOUSE, TECHNO, FULL-ON, PSYTRANCE", "club"}, "House, Techno, Full-on, Psytrance, Club"},
		{[]string{"Reggaeton, Shatta", "SHATTA,"}, "Reggaeton, Shatta"},
		{[]string{" / ", "  "}, ""},
		{nil, ""},
	} {
		if got := genre(tc.in...); got != tc.want {
			t.Errorf("genre(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestMC2Next(t *testing.T) {
	t.Parallel()
	page := mustURL(t, "https://www.mc2grenoble.fr/wp-json/tribe/events/v1/events?per_page=50")
	_, next, err := mc2(page, []byte(`{"events":[],"next_rest_url":"https://www.mc2grenoble.fr/wp-json/tribe/events/v1/events?page=2"}`), fixtureToday)
	if err != nil || len(next) != 1 || next[0].Query().Get("page") != "2" {
		t.Errorf("next = %v, %v", next, err)
	}
	// A bad next link fails the listing, without the venue-supplied URL in the error.
	_, _, err = mc2(page, []byte(`{"events":[],"next_rest_url":"https://www.mc2grenoble.fr/private\u0001"}`), fixtureToday)
	if err == nil || strings.Contains(err.Error(), "mc2grenoble") || strings.Contains(err.Error(), "private") {
		t.Errorf("bad next link: err = %v, want one without the URL", err)
	}
}

// TestVenues: the compiled-in list is usable as is.
func TestVenues(t *testing.T) {
	t.Parallel()
	keys := map[string]bool{}
	promoter := false
	for _, v := range Venues {
		if keys[v.Key] || v.Name == "" || v.parse == nil || len(v.Listings) == 0 || v.MaxPages < len(v.Listings) || len(v.Site) == 0 {
			t.Errorf("venue %q: duplicate key or missing field", v.Key)
		}
		keys[v.Key] = true
		if a, ok := validate.Text(v.Address, validate.MaxTextRunes); (v.Address == "") != v.Promoter || v.Address != "" && (!ok || a != v.Address) {
			t.Errorf("venue %q: address %q: a hall's valid, none for a promoter", v.Key, v.Address)
		}
		for _, l := range v.Listings {
			if !v.site(mustURL(t, l)) {
				t.Errorf("venue %q: listing off its site", v.Key)
			}
		}
		if promoter && !v.Promoter {
			t.Errorf("venue %q listed after a promoter", v.Key)
		}
		promoter = promoter || v.Promoter
	}
	// The sync reads the ticketing page an event page names only on the venue's site: each event
	// page fixture of a Details venue gives a link Site covers, if any.
	eventPages := map[string]string{"belle-electrique": "belle-electrique-site.html", "la-source": "lasource.html",
		"retour-de-scene": "retourdescene.html", "amperage": "amperage.html", "austra-rocks": "austrarocks.html", "lilyade": "lilyade-noyear.html", "rpo": "rpo.html"}
	for _, v := range Venues {
		if !v.Details {
			continue
		}
		body, err := os.ReadFile("../prefill/testdata/" + eventPages[v.Key])
		if err != nil {
			t.Errorf("venue %q: no event page fixture: %v", v.Key, err)
			continue
		}
		res := prefill.Parse(bytes.NewReader(body), v.Site[0], time.Date(2026, 11, 18, 9, 0, 0, 0, validate.Paris))
		u := mustURL(t, cmp.Or(res.TicketURL, v.Listings[0]))
		// A KeptUnread link is kept, not read: one of its Ticketing domains then.
		if !v.site(u) && (!prefill.KeptUnread(res.TicketURL) || !v.ticketing(u)) {
			t.Errorf("venue %q: ticketing host of %s off its site", v.Key, res.TicketURL)
		}
	}
	unit, err := os.ReadFile("../../deploy/concerts-sync.service")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^TimeoutStartSec=(\d+)min$`).FindSubmatch(unit)
	if m == nil {
		t.Fatal("no TimeoutStartSec=<n>min in the sync unit")
	}
	var total time.Duration
	for _, v := range Venues {
		total += cmp.Or(v.timeout, venueTimeout)
	}
	if limit, _ := strconv.Atoi(string(m[1])); total > time.Duration(limit)*time.Minute*9/10 {
		t.Errorf("the venues' timeouts (%v in all) leave no margin in the sync unit's TimeoutStartSec", total)
	}
	if got := Name("belle-electrique"); got != "La Belle Électrique" {
		t.Errorf("Name(belle-electrique) = %q", got)
	}
	if got := Name("gone"); got != "" {
		t.Errorf("Name(gone) = %q, want empty", got)
	}
}
