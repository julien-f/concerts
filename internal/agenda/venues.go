// Package agenda imports the upcoming concerts of the venues groups follow: a list of venues
// compiled in, one parser per venue, a polite fetcher and Sync.
package agenda

import (
	neturl "net/url"
	"time"
)

// Venue is a hall, or a promoter, whose agenda the sync reads.
type Venue struct {
	Key, Name string
	// Address is the hall's street address as the form stores it (« street, postcode Town »),
	// copied into the rows the import owns on every run; "" for a promoter.
	Address   string
	Listings  []string // first listing pages; the parser finds the next ones
	Format    string   // media type of the listing pages
	Site      []string // hosts requested, redirects included
	Ticketing []string // further domains a ticket link may point to, subdomains included
	Delay     time.Duration
	MaxPages  int  // listing pages per run
	Details   bool // each event's page is read once, with prefill and the ticketing page it names, for what the listing lacks (time, price, ticket link…)
	TownOnly  bool // the listing gives an event's town, its page the hall
	Promoter  bool // lists other halls' concerts, so syncs after them: their copy wins the dedup
	parse     parser
	timeout   time.Duration // 0: venueTimeout
}

// Name is the display name of the venue key, or "" if none is compiled in.
func Name(key string) string {
	for _, v := range Venues {
		if v.Key == key {
			return v.Name
		}
	}
	return ""
}

// Venues are the venues groups can follow, probed 2026-11-18: robots.txt checked by hand and
// noted beside each, no bot challenge. A key is stored in imported rows: never rename one.
// An address reaches the rows the import owns on the next sync.
var Venues = []Venue{
	{
		Key: "mc2", Name: "MC2",
		// Address: its venue API's « sur le parvis de la MC2 » (the footer's Cedex one is postal), checked 2026-12-07.
		Address: "4 rue Paul Claudel, 38100 Grenoble",
		// The iCal feed stops at 30 events; robots.txt allows all.
		Listings: []string{"https://www.mc2grenoble.fr/wp-json/tribe/events/v1/events?categories=musique&per_page=50"},
		Format:   "application/json", Site: []string{"www.mc2grenoble.fr"}, MaxPages: 3, parse: mc2,
	},
	{
		Key: "belle-electrique", Name: "La Belle Électrique",
		// Address: /fr/infos-pratiques, checked 2026-12-07.
		Address: "12 esplanade Andry Farcy, 38000 Grenoble",
		// robots.txt: Crawl-delay: 10, the billetterie's too (/agenda/ allowed, checked 2026-12-04).
		// Prices and ticket links are on the event pages only, descriptions on the billetterie: the
		// 8 listing pages take 80 s, the timeout leaves about 10 event pages a run. A sold-out
		// event page links Reelax, the resale, instead: kept as the ticket link, never read.
		Listings: []string{"https://www.la-belle-electrique.com/fr/programmation"},
		Format:   "text/html", Site: []string{"www.la-belle-electrique.com", "billetterie.la-belle-electrique.com"},
		Ticketing: []string{"la-belle-electrique.com", "reelax-tickets.com"},
		Delay:     10 * time.Second, MaxPages: 8, Details: true, timeout: 3 * time.Minute, parse: belle,
	},
	{
		Key: "lilyade", Name: "L'ilyade",
		// Address: the programme's footer, checked 2026-12-07.
		Address: "32 rue de la Fauconnière, 38170 Seyssinet-Pariset",
		// robots.txt allows all. Prices and descriptions are on the event pages only: venueTimeout
		// leaves room for 4 listing pages and 14 event pages.
		Listings: []string{"https://www.lilyade.fr/programmation/"},
		Format:   "text/html", Site: []string{"www.lilyade.fr"}, MaxPages: 8, Details: true, parse: lilyade,
		Ticketing: []string{"billetweb.fr", "helloasso.com", "mapado.com", "retourdescene.net", "rpo.net",
			"seetickets.com", "tickandlive.com", "weezevent.com"},
	},
	{
		Key: "amperage", Name: "L'Ampérage",
		// Address: /infos-pratiques/, checked 2026-12-07.
		Address: "163 cours Berriat, 38000 Grenoble",
		// robots.txt: /wp-admin/ only. Sells through Shotgun: its event pages name the event's
		// link, kept unread (prefill.Unreadable), and give the price.
		Listings: []string{"https://www.amperage.fr/la-programmation/"},
		Format:   "text/html", Site: []string{"www.amperage.fr"}, Ticketing: []string{"shotgun.live"},
		MaxPages: 1, Details: true, parse: amperage,
	},
	{
		Key: "la-source", Name: "La Source",
		// Address: /contact/, checked 2026-12-07.
		Address: "38 avenue Lénine, 38600 Fontaine",
		// robots.txt allows all; its billetterie's: Crawl-delay: 10, /agenda/ allowed (checked
		// 2026-12-04), so the delay, one for all its hosts.
		Listings: []string{"https://lasource-fontaine.fr/programme/"},
		Format:   "text/html", Site: []string{"lasource-fontaine.fr", "billetterie.lasource-fontaine.fr"},
		Ticketing: []string{"lasource-fontaine.fr"},
		Delay:     10 * time.Second, MaxPages: 1, Details: true, parse: laSource,
	},
	{
		Key: "austra-rocks", Name: "Austra Rocks",
		// Address: its Grenoble page; no street number there or in its legal notice, checked 2026-12-07.
		Address: "Pôle de loisirs Neyrpic – Belledonne, 38400 Saint-Martin-d'Hères",
		// The Neyrpic bar-club's Grenoble page; robots.txt: /wp-admin/ only (checked 2026-12-04).
		// Sells through Shotgun, linked from the event pages only (kept unread); a few events
		// listed, so a minute is enough: pages cut by it wait for the next run.
		Listings: []string{"https://www.austrarocks.com/villes/grenoble/"},
		Format:   "text/html", Site: []string{"www.austrarocks.com"}, Ticketing: []string{"shotgun.live"},
		MaxPages: 1, Details: true, timeout: time.Minute, parse: austraRocks,
	},
	{
		Key: "retour-de-scene", Name: "Retour de Scène",
		// robots.txt: /feed and /wp-admin/ disallowed, neither used.
		Listings: []string{"https://www.retourdescene.net/agenda/"},
		Format:   "text/html", Site: []string{"www.retourdescene.net"}, MaxPages: 1, Details: true, Promoter: true,
		parse: retourDeScene,
	},
	{
		Key: "rpo", Name: "RPO",
		// robots.txt (2026-12-04): Joomla's system paths only. The agenda's own filter, genre
		// « Concerts » (39), all on one page; it redirects to a result page cached per filter.
		// The show pages give the hall, time and price; each stays the ticket link, as L'ilyade links
		// it too (hasBill). 75 s, about 20 of them a run, keep the sync unit's margin (TestVenues).
		Listings: []string{"https://www.rpo.net/agenda?option=com_zoo&task=search&controller=zoofilter&type=representation" +
			"&app_id=1&elements%5B_itemcategory-0%5D%5B%5D=39&Itemid=247&items_per_page=1200&search_limit=1000"},
		Format: "text/html", Site: []string{"www.rpo.net"}, MaxPages: 1, Details: true, TownOnly: true, Promoter: true,
		timeout: 75 * time.Second, parse: rpo,
	},
}

// parser reads a listing page: its events, and the next listing pages it links to.
type parser func(page *neturl.URL, body []byte, today string) ([]listed, []*neturl.URL, error)

// listed is an event as a listing gives it; Sync cleans and validates it.
type listed struct {
	id, show              string // show: store.Event.Show
	artist                string // cleanTitle'd
	date, time            string // YYYY-MM-DD; HH:MM or ""
	venue, address, price string // venue "" for the venue itself
	elsewhere             bool   // off the venue's premises, or nowhere: no compiled address
	page, ticket          string // the event's page on the venue's site; a ticket link or ""
	full                  bool   // « Complet »
	notice                string // store.Cancelled, store.Postponed or ""
	genre                 string // genre(…) of the listing's labels
	listen                string // store.Concert.Listen, from the event's page
	description, onSale   string // cut to fit, a YYYY-MM-DD date
}
