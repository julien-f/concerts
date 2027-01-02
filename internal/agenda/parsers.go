package agenda

import (
	"bytes"
	"encoding/json"
	neturl "net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"concerts/internal/prefill"
	"concerts/internal/validate"
)

// euroGlued is « 42€ »: written « 42 € » as the form shows prices.
var euroGlued = regexp.MustCompile(`(\d)\s*€`)

// mc2Halls are the slugs of MC2's own halls in its venue list (/wp-json/tribe/events/v1/venues,
// checked 2026-12-07): its house, at the compiled address. Another slug is an outside hall.
var mc2Halls = []string{"auditorium", "audi", "salle-georges-lavaudant", "sgl", "salle-rene-rizzardo", "crea2",
	"petit-theatre", "ptth", "grand-studio", "petit-studio", "stud", "stud2", "mc2", "mc2-2", "hall-mc2", "bar",
	"espace-convivialite", "la-cantine", "extension-cantine", "salle-de-repetition", "srep", "salle-multimedia",
	"parvis-de-la-mc2", "jardin-des-dragons-et-des-coquelicots"}

// mc2Venue is an event's hall; the API gives `[]` for none. Its texts are HTML: escaped like the
// title, some names marked up (« <strong>Tournée en Isère</strong> <br> »).
type mc2Venue struct {
	Slug                      string `json:"slug"`
	Venue, Address, Zip, City string
}

// place is an outside hall's name and its address, « address, zip city » from the parts given;
// elsewhere without a name.
func (h mc2Venue) place() (name, address string, elsewhere bool) {
	if name = fragmentText(h.Venue); name == "" {
		return "", "", true
	}
	var parts []string
	for _, p := range []string{fragmentText(h.Address), strings.TrimSpace(fragmentText(h.Zip) + " " + fragmentText(h.City))} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return name, strings.Join(parts, ", "), false
}

// fragmentText is the text of an HTML fragment, entities decoded, tags dropped, a <br> a space.
func fragmentText(s string) string {
	div := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := html.ParseFragment(strings.NewReader(s), div)
	if err != nil {
		return ""
	}
	for _, n := range nodes {
		div.AppendChild(n)
	}
	return text(div)
}

type mc2Category struct {
	Name string `json:"name"` // HTML-escaped, like the title
	Slug string `json:"slug"`
}

// mc2 reads The Events Calendar's REST listing. A show on several dates has one event per
// date: its id, not its URL, identifies the concert.
func mc2(page *neturl.URL, body []byte, _ string) ([]listed, []*neturl.URL, error) {
	var p struct {
		Events []struct {
			ID         int64           `json:"id"`
			URL        string          `json:"url"`
			Title      string          `json:"title"`
			StartDate  string          `json:"start_date"` // local wall clock, « 2026-11-19 20:00:00 »
			AllDay     bool            `json:"all_day"`
			Cost       string          `json:"cost"`
			About      string          `json:"description"` // HTML: paragraphs, a teaser's player
			Categories []mc2Category   `json:"categories"`
			Venue      json.RawMessage `json:"venue"`
		} `json:"events"`
		Next string `json:"next_rest_url"`
	}
	if err := json.Unmarshal(body, &p); err != nil {
		return nil, nil, err
	}
	var items []listed
	for _, e := range p.Events {
		has := func(slug string) bool {
			return slices.ContainsFunc(e.Categories, func(c mc2Category) bool { return c.Slug == slug })
		}
		// Comedy and cabaret shows carry « Musique » too; « Théâtre » alone would also drop concerts.
		if e.ID <= 0 || !has("musique") || has("humour") || has("cabaret") {
			continue
		}
		// « Musique » tells nothing more, except beside « Théâtre », which alone reads as a play.
		var labels []string
		for _, c := range e.Categories {
			if c.Slug != "musique" || has("theatre") {
				labels = append(labels, html.UnescapeString(c.Name))
			}
		}
		l := listed{id: strconv.FormatInt(e.ID, 10), page: e.URL}
		var hms string
		l.date, hms, _ = strings.Cut(e.StartDate, " ")
		if !e.AllDay && len(hms) >= 5 {
			l.time = hms[:5]
		}
		l.artist, l.full, l.notice = cleanTitle(html.UnescapeString(e.Title))
		l.price = euroGlued.ReplaceAllString(html.UnescapeString(e.Cost), "$1 €")
		l.description = validate.FitParagraphs(prefill.Prose(html.UnescapeString(e.About)), validate.MaxDescriptionRunes)
		l.genre = genre(labels...)
		// One odd venue must not fail the page: elsewhere, without the compiled address.
		var hall mc2Venue
		switch {
		case !bytes.HasPrefix(bytes.TrimSpace(e.Venue), []byte("{")) || json.Unmarshal(e.Venue, &hall) != nil:
			l.elsewhere = true
		case !slices.Contains(mc2Halls, hall.Slug):
			l.venue, l.address, l.elsewhere = hall.place()
		}
		items = append(items, l)
	}
	var next []*neturl.URL
	if p.Next != "" {
		u, err := page.Parse(p.Next)
		if err != nil {
			return nil, nil, withoutURL(err)
		}
		next = append(next, u)
	}
	return items, next, nil
}

// belleKeep: the music event types of La Belle Électrique (« Concert », « DJ sets », « Soirées
// Electro »…, « Gratuit » for a free concert), not « Formation », « Visite », « Stand-up »…
func belleKeep(kind string) bool {
	kind = strings.ToLower(kind)
	return slices.ContainsFunc([]string{"concert", "dj", "soirée", "festival", "gratuit"}, func(k string) bool {
		return strings.Contains(kind, k)
	})
}

// belle reads La Belle Électrique's month pages, « Suivant » leading to the next.
func belle(page *neturl.URL, body []byte, _ string) ([]listed, []*neturl.URL, error) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	var items []listed
	for _, card := range all(doc, class("event-card")) {
		kind := text(first(card, class("tag")))
		if !belleKeep(kind) {
			continue
		}
		l := listed{page: link(page, first(card, tag(atom.A)))}
		if u, err := neturl.Parse(l.page); err == nil {
			l.id, _ = strings.CutPrefix(u.Path, "/fr/agenda/")
		}
		l.artist, l.full, l.notice = cleanTitle(text(first(card, tag(atom.H2, atom.H3))))
		l.artist, _, _ = strings.Cut(belleArtist(l.artist), " | ") // « Skip The Use | Love & Anxiety Tour »
		// « 19.11.26 / 20h », or « Du 05.02.27 / 20h au 06.02.27 / 1h »: the start.
		when := strings.TrimPrefix(text(first(card, func(n *html.Node) bool {
			return slices.ContainsFunc(classes(n), func(c string) bool { return strings.HasPrefix(c, "date-") })
		})), "Du ")
		when, _, _ = strings.Cut(when, " au ")
		day, hour, _ := strings.Cut(when, " / ")
		if d, err := time.Parse("02.01.06", day); err == nil {
			l.date = d.Format(time.DateOnly)
		}
		l.time = prefill.FrenchTime(hour)
		// « Rock<br>Grande Salle • Concert »: the genre line, then the hall; no <br>, the hall only.
		var line, hall string
		if h4 := first(card, class("h4")); h4 != nil {
			after := first(h4, tag(atom.Br)) == nil
			for c := h4.FirstChild; c != nil; c = c.NextSibling {
				switch {
				case c.DataAtom == atom.Br:
					after = true
				case after:
					hall += " " + text(c)
				default:
					line += " " + text(c)
				}
			}
		}
		// Its second hall is named; another than the house's (La Correspondance, 2026-12-07) is
		// elsewhere, the event page's address if any.
		name, _, _ := strings.Cut(strings.ReplaceAll(hall, "·", "•"), "•")
		name = strings.TrimSpace(name)
		if strings.EqualFold(name, prefill.FaceB) {
			l.venue, l.address = prefill.FaceB, prefill.FaceBAddress
		}
		l.elsewhere = name != "" && l.venue == "" && !strings.EqualFold(name, "Grande Salle")
		if k := strings.ToLower(kind); k == "concert" || k == "gratuit" {
			kind = ""
		}
		l.genre = genre(line, kind)
		items = append(items, l)
	}
	var next []*neturl.URL
	if a := first(doc, func(n *html.Node) bool { return n.DataAtom == atom.A && text(n) == "Suivant" }); a != nil {
		if u, err := neturl.Parse(link(page, a)); err == nil {
			next = append(next, u)
		}
	}
	return items, next, nil
}

// belleNotArtist are the title parts of La Belle Électrique that name no artist.
var belleNotArtist = regexp.MustCompile(`(?i)^(?:la face b|apéromix|release party)$`)

// belleDay is a last title part that means nothing alone: « Inauguration … La Face B • Jour 1 ».
var belleDay = regexp.MustCompile(`(?i)^jour \d+$`)

// belleArtist is the artist of a title of parts joined by « • »: the last one (« Face B Live •
// Milena »), without those naming none (« Release Party • Holy Bones • La Face B »); the whole
// title when it ends with a day's number or nothing is left.
func belleArtist(title string) string {
	artist := title
	for p := range strings.SplitSeq(title, " • ") {
		if !belleNotArtist.MatchString(p) {
			artist = p
		}
	}
	if belleDay.MatchString(artist) {
		return title
	}
	return artist
}

// lilyade reads L'ilyade's Elementor loop: music items only, info items date (often
// without year), time, then « Hall, » and its town; data-next-page leads to the next page.
func lilyade(page *neturl.URL, body []byte, today string) ([]listed, []*neturl.URL, error) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	var items []listed
	for _, it := range all(doc, class("e-loop-item")) {
		if !slices.Contains(classes(it), "genre-musique") {
			continue
		}
		title := first(it, tag(atom.H3))
		if title == nil {
			continue
		}
		l := listed{id: classPrefix(it, "post-"), page: link(page, first(title, tag(atom.A))),
			ticket: link(page, first(it, class("elementor-button")))}
		l.artist, l.full, l.notice = cleanTitle(text(title))
		infos := all(it, class("elementor-icon-list-text"))
		for i, n := range infos {
			s := text(n)
			switch {
			case l.date == "":
				l.date = prefill.FrenchDateNear(s, today)
			case l.time == "" && l.venue == "":
				l.time = prefill.FrenchTime(s)
			}
			if l.date != "" && l.venue == "" && strings.HasSuffix(s, ",") {
				l.venue = strings.TrimRight(s, ", ")
				if i+1 < len(infos) {
					l.address = text(infos[i+1])
				}
			}
		}
		items = append(items, l)
	}
	// The last page still names a next one: data-page reaches data-max-page there.
	if n := first(doc, func(n *html.Node) bool { return attr(n, "data-next-page") != "" }); n != nil {
		at, err1 := strconv.Atoi(attr(n, "data-page"))
		last, err2 := strconv.Atoi(attr(n, "data-max-page"))
		if u, err := page.Parse(attr(n, "data-next-page")); err == nil && err1 == nil && err2 == nil && at < last {
			return items, []*neturl.URL{u}, nil
		}
	}
	return items, nil, nil
}

// amperage reads L'Ampérage's month blocks (class month-YYYY-MM, which gives the year of
// « MER. 18 NOVEMBRE »): concerts and club nights, not talks.
func amperage(page *neturl.URL, body []byte, _ string) ([]listed, []*neturl.URL, error) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	var items []listed
	for _, month := range all(doc, func(n *html.Node) bool {
		return slices.Contains(classes(n), "strate") && classPrefix(n, "month-") != ""
	}) {
		year, _, _ := strings.Cut(classPrefix(month, "month-"), "-")
		for _, it := range all(month, func(n *html.Node) bool { return attr(n, "data-event-id") != "" }) {
			kind := strings.ToLower(text(first(it, class("type"))))
			if kind != "concert" && kind != "club" {
				continue
			}
			l := listed{id: attr(it, "data-event-id"), page: link(page, first(it, class("btn-link")))}
			l.artist, l.full, l.notice = cleanTitle(text(first(it, class("artistes"))))
			if f := strings.Fields(text(first(it, class("date")))); len(f) == 3 {
				l.date = prefill.FrenchDate(f[1] + " " + f[2] + " " + year)
			}
			l.time = prefill.FrenchTime(text(first(it, class("heure")))) // « 19h30 – 23h30 »: the start
			if kind == "concert" {
				kind = ""
			}
			l.genre = genre(text(first(it, class("style"))), kind)
			items = append(items, l)
		}
	}
	return items, nil, nil
}

// austraEvent is an Austra Rocks event page; its slug is the event's id.
var austraEvent = regexp.MustCompile(`^https://www\.austrarocks\.com/evenements/([a-z0-9-]{1,200})/?$`)

// austraSkip are title words of shows other than concerts or club nights: the listing has no type.
var austraSkip = []string{"comedy", "humour", "stand-up", "stand up"}

// austraRocks reads the Grenoble page's slides (image slides, without an event link, skipped):
// title, date without year. A past event stays listed, marked `close`: dated before today, so
// it neither comes back as next year's nor leaves the listing without a dated item.
func austraRocks(page *neturl.URL, body []byte, today string) ([]listed, []*neturl.URL, error) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	var items []listed
	for _, it := range all(doc, class("splide__slide")) {
		l := listed{page: link(page, first(it, tag(atom.A)))}
		m := austraEvent.FindStringSubmatch(l.page)
		if m == nil {
			continue
		}
		title := text(first(it, tag(atom.H3)))
		if slices.ContainsFunc(austraSkip, func(w string) bool { return strings.Contains(strings.ToLower(title), w) }) {
			continue
		}
		l.id = m[1]
		l.artist, l.full, l.notice = cleanTitle(title)
		if day := text(first(it, class("event-booking"))); slices.Contains(classes(it), "close") {
			l.date = prefill.PastFrenchDate(day, today)
		} else {
			l.date = prefill.FrenchDateNear(day, today)
		}
		items = append(items, l)
	}
	return items, nil, nil
}

// laSourceSkip are La Source's tags for shows other than concerts.
var laSourceSkip = []string{"jeune public", "humour", "stand up"}

// laSource reads La Source's programme cards; times are on the event pages only.
func laSource(page *neturl.URL, body []byte, today string) ([]listed, []*neturl.URL, error) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	var items []listed
	for _, card := range all(doc, class("ls-event-card")) {
		var tags []string
		for _, n := range all(card, class("ls-tag")) {
			tags = append(tags, text(n))
		}
		if slices.ContainsFunc(tags, func(t string) bool { return slices.Contains(laSourceSkip, strings.ToLower(t)) }) {
			continue
		}
		title := first(card, class("ls-event-title"))
		if title == nil {
			continue
		}
		l := listed{page: link(page, first(title, tag(atom.A)))}
		if u, err := neturl.Parse(l.page); err == nil {
			p, _ := strings.CutPrefix(u.Path, "/event/")
			l.id = strings.Trim(p, "/")
		}
		l.artist, l.full, l.notice = cleanTitle(text(title))
		l.genre = genre(tags...)
		if lines := all(card, class("ls-ev-line")); len(lines) > 0 {
			l.date = prefill.FrenchDateNear(text(lines[0]), today)
		}
		items = append(items, l)
	}
	return items, nil, nil
}

// microPrefix opens Retour de Scène's micro-live titles: « Micro’live – Ada Unn ».
var microPrefix = regexp.MustCompile(`(?i)^micro\s*['’]?\s*-?live\s*[–-]\s*`)

// retourDeScene reads the promoter's agenda grid: concerts and micro-lives at various halls
// (« Ilyade - Seyssinet-Pariset »), not trainings; times are on the event pages only.
func retourDeScene(page *neturl.URL, body []byte, _ string) ([]listed, []*neturl.URL, error) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	var items []listed
	for _, it := range all(doc, class("dp-dfg-item")) {
		micro := slices.Contains(classes(it), "category-micro-live")
		if !micro && !slices.Contains(classes(it), "category-concert") {
			continue
		}
		l := listed{id: classPrefix(it, "post-"), page: link(page, first(it, tag(atom.A)))}
		if micro {
			l.genre = "Micro-live"
		}
		l.artist, l.full, l.notice = cleanTitle(text(first(it, class("entry-title"))))
		if micro {
			l.artist = microPrefix.ReplaceAllString(l.artist, "") // the genre says it
		}
		if d, err := time.Parse("02/01/2006", text(first(it, class("dp-dfg-cf-date")))); err == nil {
			l.date = d.Format(time.DateOnly)
		}
		l.venue, l.address, _ = strings.Cut(text(first(it, class("dp-dfg-cf-lieu"))), " - ")
		items = append(items, l)
	}
	return items, nil, nil
}

// grenobleArea is the towns of Grenoble-Alpes Métropole, lowercased: RPO tours the whole
// region, and its own « Grenoble » location takes in Voiron.
var grenobleArea = map[string]bool{
	"bresson": true, "brié-et-angonnes": true, "champagnier": true, "champ-sur-drac": true, "claix": true,
	"corenc": true, "domène": true, "échirolles": true, "eybens": true, "fontaine": true,
	"fontanil-cornillon": true, "gières": true, "grenoble": true, "herbeys": true, "jarrie": true,
	"la tronche": true, "le gua": true, "le pont-de-claix": true, "le sappey-en-chartreuse": true,
	"meylan": true, "miribel-lanchâtre": true, "mont-saint-martin": true, "montchaboud": true,
	"murianette": true, "notre-dame-de-commiers": true, "notre-dame-de-mésage": true, "noyarey": true,
	"poisat": true, "proveysieux": true, "quaix-en-chartreuse": true, "saint-barthélemy-de-séchilienne": true,
	"saint-égrève": true, "saint-georges-de-commiers": true, "saint-martin-d'hères": true,
	"saint-martin-le-vinoux": true, "saint-paul-de-varces": true, "saint-pierre-de-mésage": true,
	"sarcenas": true, "sassenage": true, "séchilienne": true, "seyssinet-pariset": true, "seyssins": true,
	"varces-allières-et-risset": true, "vaulnaveys-le-bas": true, "vaulnaveys-le-haut": true, "venon": true,
	"veurey-voroize": true, "vif": true, "vizille": true,
}

// rpo reads the promoter's concert cards, in the Grenoble area only. A card gives the artist,
// town and date, neither hall nor time: the town stands for the hall until the show's page is read. Its link is the show's
// page, shared by every date of a tour, so the date joins it in the id; a card without one
// (no page yet) is left for a later run.
func rpo(page *neturl.URL, body []byte, today string) ([]listed, []*neturl.URL, error) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	var items []listed
	for _, card := range all(doc, func(n *html.Node) bool { return n.DataAtom == atom.A && class("uk-card")(n) }) {
		town := text(first(card, class("el-title")))
		show, ok := strings.CutPrefix(attr(card, "href"), "/spectacles/")
		if !ok || !grenobleArea[strings.ToLower(strings.ReplaceAll(town, "’", "'"))] {
			continue
		}
		l := listed{page: link(page, card), venue: town}
		// « Dim.<span>,</span> 04 Avril 2027 »: FrenchDate knows no abbreviated weekday.
		_, d, _ := strings.Cut(text(first(card, class("el-meta"))), ",")
		l.date = prefill.FrenchDateNear(d, today)
		l.id, l.show = show+" "+l.date, show
		l.artist, l.full, l.notice = cleanTitle(attr(first(card, tag(atom.Img)), "alt"))
		items = append(items, l)
	}
	return items, nil, nil
}
