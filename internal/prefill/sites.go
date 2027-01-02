package prefill

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// siteRules read a Result from the visible text or links of pages without a schema.org Event, by host without "www.".
var siteRules = map[string]func(page) Result{
	"agendatrad.org":          agendaTrad,
	"amperage.fr":             amperage,
	"austrarocks.com":         austraRocks,
	"la-belle-electrique.com": belleElectrique,
	"lasource-fontaine.fr":    laSource,
	"lilyade.fr":              lilyade,
	"retourdescene.net":       retourDeScene,
	"rpo.net":                 rpo,
}

func hasClass(t text, c string) bool { return slices.Contains(strings.Fields(t.class), c) }

// shotgunEvent is a Shotgun event link, over http on some Austra Rocks pages: optional www and
// language, then the slug; not a venue's or organiser's page.
var shotgunEvent = regexp.MustCompile(`^https?://(?:www\.)?shotgun\.live/(?:[a-z]{2}(?:-[a-z]{2})?/)?events/([a-z0-9-]{1,200})/?(?:[?#].*)?$`)

// shotgunLink is a page's Shotgun event link. Never read (Unreadable): kept as the ticket link.
func shotgunLink(p page) string { return singleLink(p, shotgunEvent, "https://shotgun.live/events/") }

// reelaxEvent is a Reelax event link (« /e/n/<slug> »), the resale and waiting list La Belle
// Électrique links once sold out; not an organiser's page.
var reelaxEvent = regexp.MustCompile(`^https://(?:www\.)?reelax-tickets\.com/e/([a-z0-9-]{1,100}(?:/[a-z0-9-]{1,100}){0,3})/?(?:[?#].*)?$`)

// reelaxLink is a page's Reelax event link. Never read (KeptUnread): kept as the ticket link.
func reelaxLink(p page) string { return singleLink(p, reelaxEvent, "https://reelax-tickets.com/e/") }

// singleLink is the page's link matching re, rebuilt as base and its first group alone; none for
// two distinct ones (another event's link may be among them).
func singleLink(p page, re *regexp.Regexp, base string) string {
	slug := ""
	for _, l := range p.links {
		m := re.FindStringSubmatch(l)
		switch {
		case m == nil:
		case slug == "":
			slug = m[1]
		case m[1] != slug:
			return ""
		}
	}
	if slug == "" {
		return ""
	}
	return base + slug
}

// clockTime is the first « 23:00 » of s, as HH:MM; "" if none.
var clockTime = regexp.MustCompile(`\b([01]\d|2[0-3]):([0-5]\d)\b`)

// euroAmountBefore is an amount written right before « € » (« 5€ », « 12,30 € »).
var euroAmountBefore = regexp.MustCompile(`(\d+(?:[.,]\d\d?)?)[ \x{a0}\x{202f}]?€`)

// tierAmount is an amount of a hand-typed price line, with the lower bound sharing its currency:
// « 18€ », « 29 e », « 20 euros », « de 8 à 12 € », « 10-12 € ».
var tierAmount = regexp.MustCompile(`(?:\b(\d+(?:[.,]\d\d?)?)(?:[ \x{a0}\x{202f}]?à[ \x{a0}\x{202f}]?|[-–]))?(\d+(?:[.,]\d\d?)?)(?:[ \x{a0}\x{202f}]?(?:€|euros?\b)|[ \x{a0}\x{202f}]e\b)`)

// parenthesised is a note in brackets: « (+frais de loc.) », « (+1,50€ de frais) ».
var parenthesised = regexp.MustCompile(`\([^()]*\)`)

// amperagePrice reads « Préventes 5€ Early 7€ Regular (+frais de loc.) / Sur place 10€ »: the
// range of the amounts before « € », without notes in brackets (fees) nor passes over several
// nights (« / Pass 2 soirs 23,30€ », « - Pass 2 soirs 23€ »: from « pass » on, in each part).
func amperagePrice(s string) string {
	var lo, hi float64
	for part := range strings.SplitSeq(parenthesised.ReplaceAllString(s, ""), "/") {
		if i := strings.Index(strings.ToLower(part), "pass"); i >= 0 {
			part = part[:i]
		}
		for _, m := range euroAmountBefore.FindAllStringSubmatch(part, -1) {
			lo, hi = widen(lo, hi, amount(m[1]))
		}
	}
	return formatPrice(lo, hi)
}

// amperageStart is the start of a « 23:00 – 04:00 » or « 11:00 pm – 05:00 » range: the site writes either.
var amperageStart = regexp.MustCompile(`(?i)^(\d{1,2}):([0-5]\d)(?: ?([ap])m\b)?`)

// amperageTime reads a `date-heure` range's start, as HH:MM; "" if none.
func amperageTime(s string) string {
	m := amperageStart.FindStringSubmatch(s)
	if m == nil {
		return ""
	}
	h, _ := strconv.Atoi(m[1])
	switch half := strings.ToLower(m[3]); {
	case half == "p" && h < 12:
		h += 12
	case half == "a" && h == 12:
		h = 0
	}
	if h > 23 {
		return ""
	}
	return fmt.Sprintf("%02d:%s", h, m[2])
}

// amperage reads L'Ampérage's info column: `date-heure` (« 18 déc 2026 », then amperageTime's),
// `tarif`, the Shotgun button; the artist from the h1, the title being « L'Ampérage — Artist »;
// the description between the h1 and that column.
func amperage(p page) Result {
	var res Result
	about := 0
	for i, t := range p.texts {
		switch {
		case t.heading && res.Artist == "":
			res.Artist, about = t.s, i+1
		case hasClass(t, "date-heure") && res.Date == "":
			res.Date = FrenchDate(t.s)
			if about > 0 && res.Description == "" {
				res.Description = joinBlocks(p.texts[about:i], func(text) bool { return false })
			}
		case hasClass(t, "date-heure") && res.Time == "":
			res.Time = amperageTime(t.s)
		case hasClass(t, "tarif") && res.Price == "":
			res.Price = amperagePrice(t.s)
		}
	}
	if res.Date == "" {
		return Result{} // nothing, so a non-event page gets no venue
	}
	res.Venue, res.TicketURL = "L'Ampérage", shotgunLink(p)
	return res
}

// austraRocks reads the date block (`event-booking`, « Mercredi 9 decembre »), which an event off
// the listing loses, else the line « Date : », both without year (the first paragraph's is missing
// on some pages); the first time of the line « Horaires : », else the one after a « | » in the
// first text after « Partager sur facebook » (« Vendredi 11 décembre 2026 | 22h – 6h | … », never
// in a bill after « – »); the paragraph « Prix : »; the Shotgun button; austraAbout.
func austraRocks(p page) Result {
	texts := p.texts
	day := ""
	if i := slices.IndexFunc(texts, func(t text) bool { return hasClass(t, "event-booking") }); i >= 0 {
		day = texts[i].s
	} else if lines := labelled(texts, "Date"); len(lines) > 0 {
		day = lines[0]
	}
	res := Result{Date: p.dateNear(day), Venue: "Austra Rocks"}
	if res.Date == "" {
		return Result{}
	}
	if lines := labelled(texts, "Horaires"); len(lines) > 0 {
		res.Time = austraTime(lines[0])
	}
	res.Price = austraPrice(labelled(texts, "Prix"))
	if j := slices.IndexFunc(texts, func(t text) bool { return strings.EqualFold(t.s, "Partager sur facebook") }); res.Time == "" && j >= 0 && j+1 < len(texts) {
		if _, after, ok := strings.Cut(texts[j+1].s, "|"); ok {
			res.Time = austraTime(after)
		}
	}
	res.TicketURL, res.Description = shotgunLink(p), austraAbout(texts)
	return res
}

var midnight = regexp.MustCompile(`(?i)\bminuit\b`)

// austraTime reads the start of « 22H – 6H », « Minuit – 6h ».
func austraTime(s string) string {
	if m := midnight.FindStringIndex(s); m != nil && FrenchTime(s[:m[0]]) == "" {
		return "00:00"
	}
	return FrenchTime(s)
}

// austraPractical is the heading of the practical lines (date, place, prices), after the description.
var austraPractical = regexp.MustCompile(`(?i)^info(?:rmation)?s pratiques`)

// austraAbout reads the paragraphs from the date block and the share link (`picto`), in either
// order, to the practical lines, else to the ticket button (`darkwhite`, as the share link is),
// without the first one when it repeats the date: « Vendredi 15 janvier – Nasty Night #8 », then its hours.
func austraAbout(texts []text) string {
	start, end := 0, 0
	for i, t := range texts {
		if hasClass(t, "event-locality") || hasClass(t, "picto") {
			start = i + 1
		} else if start > 0 && (austraPractical.MatchString(t.s) || hasClass(t, "darkwhite")) {
			end = i
			break
		}
	}
	if start >= end {
		return ""
	}
	texts = texts[start:end]
	if day, _, _ := strings.Cut(strings.ToLower(texts[0].s), " "); slices.Contains(frenchDays, day) {
		next := slices.IndexFunc(texts[1:], func(t text) bool { return t.para })
		if next < 0 {
			return ""
		}
		texts = texts[next+1:]
	}
	return joinBlocks(texts, func(text) bool { return false })
}

// joinLines returns texts as one string per line, inline markup (« <strong> ») joined.
func joinLines(texts []text) []string {
	var lines []string
	for _, t := range texts {
		if len(lines) == 0 || t.block {
			lines = append(lines, t.s)
		} else {
			lines[len(lines)-1] += " " + t.s
		}
	}
	return lines
}

// labelled returns what follows « <label> : » to its paragraph's end, one string per line; nil if none.
func labelled(texts []text, label string) []string {
	for i, t := range texts {
		if _, ok := strings.CutPrefix(t.s, label); !ok {
			continue
		}
		end := slices.IndexFunc(texts[i+1:], func(t text) bool { return t.para })
		if end < 0 {
			end = len(texts) - i - 1
		}
		lines := joinLines(texts[i : i+1+end])
		if first, ok := strings.CutPrefix(strings.TrimSpace(lines[0][len(label):]), ":"); ok {
			lines[0] = strings.TrimSpace(first)
			return lines
		}
	}
	return nil
}

// soldOutTier marks the amount before it as no longer on sale: « Early 10 € (complet) ».
var soldOutTier = regexp.MustCompile(`(?i)^ *\(complet\)`)

// feesNote is a note after an amount: « + frais », « (+ frais de loc.) », « (+1,50 € de frais) ».
var feesNote = regexp.MustCompile(`(?i)\([^()]*frais[^()]*\)|\+[ \x{a0}\x{202f}]?frais`)

// notEntry names an amount that is not one person's entry: with a drink (« Entrée + 1 Soft »), a
// pass for several people, the cloakroom.
var notEntry = regexp.MustCompile(`(?i)\+|pass|vestiaire`)

// austraPrice is the range of the amounts of « Early 8 € – Regular 10 € », one or several per
// line, each named by what precedes it, a feesNote aside: neither sold out nor notEntry.
func austraPrice(lines []string) string {
	var lo, hi float64
	for _, l := range lines {
		l = feesNote.ReplaceAllString(l, "")
		end := 0
		for _, m := range tierAmount.FindAllStringSubmatchIndex(l, -1) {
			name := l[end:m[0]]
			end = m[1]
			if !soldOutTier.MatchString(l[end:]) && !notEntry.MatchString(name) {
				lo, hi = widen(lo, hi, amount(l[max(m[2], 0):max(m[3], 0)])) // the lower bound, if any
				lo, hi = widen(lo, hi, amount(l[m[4]:m[5]]))
			}
		}
	}
	return formatPrice(lo, hi)
}

// laSourceTarif is the price band before the amounts: « Tarif D : », « Tarif E ».
var laSourceTarif = regexp.MustCompile(`^Tarif [A-Z][ \x{a0}\x{202f}]*:?[ \x{a0}\x{202f}]*`)

// laSource reads « Date de début » (« 12 mai 2027 20 h 30 min »), « Tarif » and the billetterie
// link; the hall is the venue, its footer address the address. Its « Salle » item is the room (« Grande Salle »).
func laSource(p page) Result {
	texts := p.texts
	i := slices.IndexFunc(texts, func(t text) bool { return strings.EqualFold(t.s, "Date de début") })
	if i < 0 || i+1 == len(texts) {
		return Result{} // nothing, so a non-event page gets no venue
	}
	f := strings.Fields(texts[i+1].s)
	if len(f) < 3 {
		return Result{}
	}
	res := Result{Date: FrenchDate(strings.Join(f[:3], " ")), Time: FrenchTime(strings.Join(f[3:], " ")), Venue: "La Source"}
	if res.Date == "" {
		return Result{}
	}
	if j := slices.IndexFunc(texts, func(t text) bool { return strings.EqualFold(t.s, "Tarif") }); j >= 0 && j+1 < len(texts) {
		res.Price = textPrice(laSourceTarif.ReplaceAllString(texts[j+1].s, ""))
	}
	res.TicketURL = ticketLink(p)
	for _, t := range texts {
		if slices.Contains(strings.Fields(t.class), "ls-ico-pin") {
			res.Address = t.s
			if at := postcode.FindStringIndex(t.s); at != nil && at[0] > 0 { // « 38 avenue Lénine 38600 Fontaine »
				res.Address = strings.TrimRight(t.s[:at[0]], ", ") + ", " + t.s[at[0]:]
			}
			break
		}
	}
	return res
}

// siteRule returns the rule for an exact host, case and trailing dot aside.
func siteRule(host string) func(page) Result {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	return siteRules[strings.TrimPrefix(host, "www.")]
}

// hopHosts are the billetteries venue pages name (the same software at La Belle Électrique and La
// Source): the only hosts Fetch hops to, so a page anyone can publish (AgendaTrad) sends no request elsewhere.
var hopHosts = []string{"billetterie.la-belle-electrique.com", "billetterie.lasource-fontaine.fr"}

// billetterieLink is a share or agenda link on a hopHosts host: host, id, then slug. Not anchored
// at the end: an accented slug is cut short, harmless since the billetterie only reads the id.
var billetterieLink = regexp.MustCompile(`^https://(` + strings.ReplaceAll(strings.Join(hopHosts, "|"), ".", `\.`) +
	`)/(?:share/event|agenda)/(\d{1,9})-([A-Za-z0-9-]{0,200})`)

// ticketLink finds a venue page's billetterie link (a share link, whose page only meta-refreshes
// to the agenda one, which carries the Event) and rebuilds the agenda URL from its id and slug
// alone. With links to two ids, none: a sold-out page links its resale site, and must not pick
// another concert.
func ticketLink(p page) string {
	var host, id, slug string
	for _, l := range p.links {
		m := billetterieLink.FindStringSubmatch(l)
		switch {
		case m == nil:
		case id == "":
			host, id, slug = m[1], m[2], m[3]
		case m[1] != host || m[2] != id:
			return ""
		}
	}
	if id == "" {
		return ""
	}
	return "https://" + host + "/agenda/" + id + "-" + slug + "?session=" + id
}

// agendaTradPrice is the price line: « Tarif d'accès : 12€ et 15€ ».
var agendaTradPrice = regexp.MustCompile(`^Tarif d['’]accès[ \x{a0}\x{202f}]*:[ \x{a0}\x{202f}]*(.+)$`)

// agendaTradPostcode is the address block's postcode line, Belgian and Swiss ones included.
var agendaTradPostcode = regexp.MustCompile(`^\d{4,5}$`)

// agendaTrad reads an AgendaTrad event (bals, festivals): the h1 as what, the heading's first date
// and time (« du samedi 05 décembre 2026 10:00 au … », « le dimanche 06 décembre 2026 de 14:30 à
// 18:30 »), the address block after it (street, venue, postcode, city, country), the price line,
// the link after « Billetterie: » (its text is the link's host), « Programmation » up to
// « Commentaire » and the « Groupes » list after the h1. The billetterie link is kept, never read
// in its place: anyone publishes there.
func agendaTrad(p page) Result {
	texts := p.texts
	var res Result
	i := slices.IndexFunc(texts, func(t text) bool {
		if t.heading && res.Artist == "" {
			res.Artist = t.s
		}
		res.Date = dateIn(t.s)
		return t.heading && res.Date != ""
	})
	if i < 0 {
		return Result{}
	}
	if m := clockTime.FindStringSubmatch(texts[i].s); m != nil {
		res.Time = m[1] + ":" + m[2]
	}
	rest := texts[i+1:]
	if j := slices.IndexFunc(rest, func(t text) bool { return !t.heading }); j >= 0 {
		rest = rest[j:]
	}
	if k := slices.IndexFunc(rest, func(t text) bool { return agendaTradPostcode.MatchString(t.s) }); k >= 0 && k <= 2 && k+1 < len(rest) {
		res.Address = rest[k].s + " " + rest[k+1].s
		switch lines := rest[:k]; {
		case len(lines) == 2:
			res.Address, res.Venue = lines[0].s+", "+res.Address, lines[1].s
		case len(lines) == 1 && strings.ContainsFunc(lines[0].s, unicode.IsDigit):
			res.Address = lines[0].s + ", " + res.Address
		case len(lines) == 1 && !strings.Contains(lines[0].s, "plusieurs adresses"): // « L événement se déroule à plusieurs adresses à Lyon »
			res.Venue = lines[0].s
		}
	}
	for j, t := range texts {
		if m := agendaTradPrice.FindStringSubmatch(t.s); m != nil && res.Price == "" {
			res.Price = cmp.Or(textPrice(strings.ReplaceAll(m[1], " et ", " / ")), m[1]) // validate drops one too long
		}
		if strings.EqualFold(strings.Join(strings.Fields(t.s), ""), "Billetterie:") && j+1 < len(texts) && res.TicketURL == "" {
			host := strings.ToLower(texts[j+1].s)
			if k := slices.IndexFunc(p.links, func(l string) bool { return strings.ToLower(hostname(l)) == host }); k >= 0 {
				res.TicketURL = p.links[k]
			}
		}
	}
	if s := slices.IndexFunc(texts, func(t text) bool { return hasClass(t, "event_program_title") }); s >= 0 {
		about := texts[s+1:]
		if e := slices.IndexFunc(about, func(t text) bool { return t.heading && t.s == "Commentaire" }); e >= 0 {
			res.Description = joinBlocks(about[:e], func(text) bool { return false })
		}
	}
	if groups := agendaTradGroups(texts); len(groups) > 0 {
		res.Artist += " : " + strings.Join(groups, " / ") // « Event : A / B », each its own « Écouter » (validate.Lineup)
	}
	return res
}

// agendaTradGroups is the side list « Groupes », one name per item, in the page's order.
func agendaTradGroups(texts []text) []string {
	s := slices.IndexFunc(texts, func(t text) bool { return t.heading && t.s == "Groupes" })
	if s < 0 {
		return nil
	}
	var names []string
	for _, t := range texts[s+1:] {
		switch {
		case t.heading:
			return names
		case t.block || len(names) == 0:
			names = append(names, t.s)
		default: // a name split by inline markup
			names[len(names)-1] += " " + t.s
		}
	}
	return names
}

// dateIn finds the first « [weekday] D month YYYY » in s (FrenchDate), as YYYY-MM-DD; "" if none.
func dateIn(s string) string {
	f := strings.Fields(s)
	for i := 0; i+3 <= len(f); i++ {
		if d := FrenchDate(strings.Join(f[i:i+3], " ")); d != "" {
			return d
		}
	}
	return ""
}

// belleDate is the venue page's « 18.11.26 / 20h », or « Du 05.02.27 / 20h au 06.02.27 / 1h »
// for an event over two days: the start.
var belleDate = regexp.MustCompile(`^(?:Du )?(\d\d\.\d\d\.\d\d) / (.+)$`)

// FaceB is La Belle Électrique's second hall, and FaceBAddress its address as the form stores it
// (its event pages' « Où ? », checked 2027-01-02).
const (
	FaceB        = "La Face B"
	FaceBAddress = "42 boulevard Clemenceau, 38100 Grenoble"
)

// belleNotArtist are the title parts of La Belle Électrique that name no artist.
var belleNotArtist = regexp.MustCompile(`(?i)^(?:la face b|apéromix|release party)$`)

// belleDay is a last title part that means nothing alone: « Inauguration … La Face B • Jour 1 ».
var belleDay = regexp.MustCompile(`(?i)^jour \d+$`)

// BelleArtist is the artist of a title of parts joined by « • »: the last one (« Face B Live •
// Milena »), without those naming none (« Release Party • Holy Bones • La Face B »); the whole
// title when it ends with a day's number or nothing is left.
func BelleArtist(title string) string {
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

// belleElectrique reads the first date and time (`date-xl`, or `date-m` for an event over two
// days; related events after it have both), the price between it and « Billetterie » (not the
// hero tag before it, nor related events after), the artist blocks after « Billetterie »,
// the billetterie link, else, sold out, the Reelax one, the title's BelleArtist, and the hall when it is FaceB.
func belleElectrique(p page) Result {
	res := Result{Artist: BelleArtist(titleArtist(p)), TicketURL: cmp.Or(ticketLink(p), reelaxLink(p))}
	texts := p.texts
	var m []string
	i := slices.IndexFunc(texts, func(t text) bool {
		f := strings.Fields(t.class)
		if !slices.Contains(f, "date-xl") && !slices.Contains(f, "date-m") {
			return false
		}
		m = belleDate.FindStringSubmatch(t.s) // a month heading (« février 2027 ») is `date-m` too
		return m != nil
	})
	if i < 0 {
		return res
	}
	d, err := time.Parse("02.01.06", m[1])
	if err != nil {
		return res
	}
	res.Date, res.Time = d.Format(time.DateOnly), FrenchTime(m[2])
	// The event's own title, before its date: related events' titles after it say « COMPLET » too.
	if slices.ContainsFunc(texts[:i], func(t text) bool { return t.heading && soldOutTitle.MatchString(t.s) }) {
		res.SoldOut = new(true)
	}
	for _, t := range texts[i+1:] {
		if t.heading || strings.EqualFold(t.s, "Billetterie") {
			break
		}
		if res.Price = textPrice(t.s); res.Price != "" {
			break
		}
	}
	res.Description = belleAbout(texts[i+1:])
	if w := belleWhere(texts); w >= 0 && w+1 < len(texts) && strings.EqualFold(texts[w+1].s, FaceB) {
		res.Venue, res.Address = FaceB, FaceBAddress
	}
	return res
}

// soldOutTitle is La Belle Électrique's title of a sold-out event: « COMPLET • Pomme ».
var soldOutTitle = regexp.MustCompile(`(?i)^complet[ \x{a0}\x{202f}]*[•·]`)

// belleWhere is the index of the heading « Où ? », which the hall follows; -1 if none.
func belleWhere(texts []text) int {
	return slices.IndexFunc(texts, func(t text) bool { return t.heading && strings.Join(strings.Fields(t.s), "") == "Où?" })
}

// belleAbout reads the artist blocks (heading, paragraphs) from the first heading after
// « Billetterie » (not the organiser's line before it) to « Où ? », without photo credits or
// social links; none without « Où ? », rather than related events.
func belleAbout(texts []text) string {
	b := slices.IndexFunc(texts, func(t text) bool { return !t.heading && strings.EqualFold(t.s, "Billetterie") })
	if b < 0 {
		return ""
	}
	texts = texts[b+1:]
	start := slices.IndexFunc(texts, func(t text) bool { return t.heading })
	end := belleWhere(texts)
	if start < 0 || end < start {
		return ""
	}
	skip := func(t text) bool {
		return strings.HasPrefix(t.s, "©") ||
			slices.ContainsFunc(strings.Fields(t.class), func(c string) bool { return strings.HasPrefix(c, "social") })
	}
	if !slices.ContainsFunc(texts[start:end], func(t text) bool { return !t.heading && !skip(t) && wordy(t.s) }) {
		return "" // artists' names alone: no description
	}
	return joinBlocks(texts[start:end], skip)
}

// lilyade reads the info items date (often without year), time, venue, city (the footer address is
// the hall's, not the event's), the amounts under « Tarifs » but a subscriber's, and lilyadeAbout.
func lilyade(p page) Result {
	var items []string
	for _, t := range p.texts {
		if t.heading && strings.EqualFold(t.s, "À découvrir également") || strings.HasPrefix(t.s, "Suivez notre parcours") {
			// Other events follow, with their own dates. If this heading is reworded and the main
			// date is missing, a related event's date is read: accepted, the user checks the form.
			break
		}
		if slices.Contains(strings.Fields(t.class), "elementor-post-info__item--type-custom") {
			items = append(items, t.s)
		}
	}
	isDate := func(s string) bool { return p.dateNear(s) != "" }
	i := slices.IndexFunc(items, isDate)
	if i < 0 {
		return Result{}
	}
	res := Result{Date: p.dateNear(items[i]), Description: lilyadeAbout(p.texts)}
	var lo, hi float64
	for _, l := range joinLines(section(p.texts, "Tarifs")) {
		for tier := range strings.SplitSeq(lilyadeTier.ReplaceAllString(l, "\n$1"), "\n") {
			if strings.Contains(strings.ToLower(tier), "abonn") {
				continue
			}
			for _, m := range tierAmount.FindAllStringSubmatch(tier, -1) {
				lo, hi = widen(lo, hi, amount(m[1]))
				lo, hi = widen(lo, hi, amount(m[2]))
			}
		}
	}
	res.Price = formatPrice(lo, hi)
	block := items[i+1:]
	if j := slices.IndexFunc(block, isDate); j >= 0 {
		block = block[:j] // the next date starts the desktop copy of the same items
	}
	if len(block) > 0 {
		res.Time = FrenchTime(block[0])
	}
	if res.Time != "" && len(block) > 1 {
		res.Venue = strings.TrimRight(block[1], ", ") // related events write « L'ilyade, »
	}
	if res.Time != "" && len(block) > 2 {
		res.Address = block[2]
	}
	return res
}

// lilyadeTier separates the tiers of a line: « 20€ (réduit) / 15€ (abonné) », « Plein 18€ - Abonné 12€ ».
var lilyadeTier = regexp.MustCompile(`/|;|,\s|\s[-–]\s+(\pL)`)

// lilyadeAbout reads what follows the first info item, the kind (« Musique »), up to the folded
// details (« Distribution »), a button or the date, without the page's headings: the subtitle comes twice.
func lilyadeAbout(texts []text) string {
	item := func(t text) bool { return hasClass(t, "elementor-post-info__item--type-custom") }
	start := slices.IndexFunc(texts, item)
	if start < 0 {
		return ""
	}
	texts = texts[start+1:]
	end := slices.IndexFunc(texts, func(t text) bool {
		return item(t) || hasClass(t, "e-n-accordion-item-title-text") || hasClass(t, "elementor-button-text")
	})
	if end < 0 {
		return ""
	}
	return joinBlocks(texts[:end], func(t text) bool { return hasClass(t, "elementor-heading-title") })
}

var (
	postcode = regexp.MustCompile(`\b\d{5}\b`)
	// rdsCity is the city line of a Retour de Scène venue: « Seyssinet-Pariset, Isère 38170 France ».
	rdsCity = regexp.MustCompile(`^(.+?), .+ (\d{5}) France$`)
)

// retourDeScene reads the « Lieu » (venue, street, city line) and « Horaire » (date, then times) blocks.
func retourDeScene(p page) Result {
	texts := p.texts
	var res Result
	if lieu := section(texts, "Lieu"); len(lieu) > 0 {
		res.Venue = lieu[0].s
		for i := 1; i < len(lieu); i++ {
			if !postcode.MatchString(lieu[i].s) {
				continue
			}
			res.Address = lieu[i].s
			if m := rdsCity.FindStringSubmatch(lieu[i].s); m != nil {
				res.Address = m[2] + " " + m[1]
			}
			if i == 2 { // one line between venue and city: the street
				res.Address = strings.TrimRight(lieu[1].s, ", ") + ", " + res.Address // some streets end with « , »
			}
			break
		}
	}
	horaire := section(texts, "Horaire")
	for i, t := range horaire {
		if res.Date = FrenchDate(t.s); res.Date != "" {
			if i+1 < len(horaire) {
				res.Time = FrenchTime(horaire[i+1].s) // « 20h > 01h (portes 20h, début de concert 20h30) »: the first
			}
			break
		}
	}
	res.Price, res.Description = retourDeSceneAbout(texts)
	return res
}

// rpoButton is a date's button: its class is lost, its icon closing before the text.
var rpoButton = regexp.MustCompile(`(?i)^(?:réservez|complet)\b`)

// rpo reads a show's page, which lists every date of its tour: « Vendredi 29 Janvier 2027 à 20:00 »
// (`el-meta`), « Grenoble – Le Summum », then the button « Réservez à partir de 39 € » (or
// « Réservez »), and last the description they share, up to « Et aussi… ». The date wanted (page.date)
// is read, else the first when it is the only one: a pasted link does not tell which. The town is
// the address. The booking link is left out: the sync does not keep one off the venue's site.
func rpo(p page) Result {
	date := func(t text) string {
		if !hasClass(t, "el-meta") {
			return ""
		}
		return dateIn(t.s)
	}
	texts := p.texts
	end := slices.IndexFunc(texts, func(t text) bool { return strings.HasPrefix(t.s, "Et aussi") })
	if end >= 0 {
		texts = texts[:end]
	}
	var dates []int
	at := -1
	for i, t := range texts {
		if d := date(t); d != "" {
			if at < 0 && d == p.date {
				at = len(dates)
			}
			dates = append(dates, i)
		}
	}
	if len(dates) == 0 || at < 0 && p.date == "" && len(dates) > 1 {
		return Result{}
	}
	at = max(at, 0) // not on the page: another date, which the caller sees
	day := texts[dates[at]]
	res := Result{Date: date(day)}
	if m := clockTime.FindStringSubmatch(day.s); m != nil {
		res.Time = m[1] + ":" + m[2]
	}
	line := texts[dates[at]+1:]
	if at+1 < len(dates) {
		line = texts[dates[at]+1 : dates[at+1]]
	}
	if len(line) > 0 && line[0].heading {
		res.Address, res.Venue, _ = strings.Cut(line[0].s, " – ")
	}
	if len(line) > 1 {
		if price, ok := strings.CutPrefix(line[1].s, "Réservez "); ok && strings.HasSuffix(price, "€") {
			res.Price = strings.Replace(price, "à partir", "À partir", 1)
		}
	}
	if end >= 0 { // else its end is unknown: other shows follow
		res.Description = joinBlocks(texts[dates[len(dates)-1]+1:], func(t text) bool { return t.heading || rpoButton.MatchString(t.s) })
	}
	return res
}

var (
	// priceText is a text of euro amounts only: « 20€/23€ », « 24 € - 27 € », « 6 à 12 € ».
	priceText  = regexp.MustCompile(`^\d+(?:[.,]\d\d?)?(?:[ \x{a0}\x{202f}]?€)?(?:[ \x{a0}\x{202f}]*(?:/|-|–|à)[ \x{a0}\x{202f}]*\d+(?:[.,]\d\d?)?(?:[ \x{a0}\x{202f}]?€)?)*$`)
	euroAmount = regexp.MustCompile(`\d+(?:[.,]\d\d?)?`)
)

// textPrice reads a venue page's price text: « Gratuit » for one starting so (« GRATUIT – sur
// réservation »), the range of its amounts for euro amounts only (« 24–29 € »), else "".
func textPrice(s string) string {
	if strings.HasPrefix(strings.ToLower(s), "gratuit") {
		return "Gratuit"
	}
	if !strings.HasSuffix(s, "€") || !priceText.MatchString(s) {
		return ""
	}
	var lo, hi float64
	for _, a := range euroAmount.FindAllString(s, -1) {
		lo, hi = widen(lo, hi, amount(a))
	}
	return formatPrice(lo, hi)
}

// retourDeSceneAbout reads what follows the « Billetterie » button (or, on a page without one,
// as micro-lives, the « 19 novembre 2026 – 18h30 » line) up to « Lieu »: the price, then the
// artist blocks (heading, paragraphs), without « Suivre » links or icon glyphs.
func retourDeSceneAbout(texts []text) (price, description string) {
	start := slices.IndexFunc(texts, func(t text) bool { return !t.heading && strings.EqualFold(t.s, "Billetterie") })
	if start < 0 {
		start = slices.IndexFunc(texts, func(t text) bool {
			d, _, ok := strings.Cut(t.s, " – ")
			return ok && FrenchDate(d) != ""
		})
	}
	if start < 0 {
		return "", ""
	}
	texts = texts[start+1:]
	if end := slices.IndexFunc(texts, func(t text) bool { return t.heading && strings.EqualFold(t.s, "Lieu") }); end >= 0 {
		texts = texts[:end]
	}
	skip := func(t text) bool { return t.s == "Suivre" }
	if j := slices.IndexFunc(texts, func(t text) bool { return !skip(t) && wordy(t.s) }); j >= 0 {
		if price = textPrice(texts[j].s); price != "" {
			texts = texts[j+1:]
		}
	}
	return price, joinBlocks(texts, skip)
}

// wordy reports whether s has a letter or a digit: not an icon glyph alone.
func wordy(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return unicode.In(r, unicode.L, unicode.N) })
}

// joinBlocks joins texts as a description: a heading after a blank line, a block on its own
// line, else a space, none before a full stop, comma or bracket; texts skip refuses, or without
// a letter or digit (that punctuation aside), are left out.
func joinBlocks(texts []text, skip func(text) bool) string {
	var b strings.Builder
	newLine := false // a skipped text's block break still separates its neighbours
	for _, t := range texts {
		newLine = newLine || t.block
		glued := !newLine && !t.heading && b.Len() > 0 && strings.IndexAny(t.s, ".,)") == 0 // « <strong>X</strong>. »
		if skip(t) || !wordy(t.s) && !glued {
			continue
		}
		switch {
		case b.Len() == 0:
		case t.heading:
			b.WriteString("\n\n")
		case newLine:
			b.WriteString("\n")
		case glued:
		default:
			b.WriteString(" ")
		}
		b.WriteString(t.s)
		newLine = false
	}
	return plain(b.String())
}

// section returns the texts between the heading named name and the next heading.
func section(texts []text, name string) []text {
	var out []text
	in := false
	for _, t := range texts {
		if t.heading {
			if in {
				break
			}
			in = strings.EqualFold(t.s, name)
		} else if in {
			out = append(out, t)
		}
	}
	return out
}

var (
	frenchDays   = []string{"lundi", "mardi", "mercredi", "jeudi", "vendredi", "samedi", "dimanche"}
	frenchMonths = map[string]time.Month{
		"janvier": 1, "février": 2, "fevrier": 2, "mars": 3, "avril": 4, "mai": 5, "juin": 6, "juillet": 7,
		"août": 8, "aout": 8, "septembre": 9, "octobre": 10, "novembre": 11, "décembre": 12, "decembre": 12,
		// Abbreviations (« 18 déc 2026 », « 16 jan 2027 », « 3 sept. 2027 »), the dot trimmed before the lookup.
		"janv": 1, "jan": 1, "févr": 2, "fevr": 2, "fév": 2, "fev": 2, "mar": 3, "avr": 4, "juil": 7, "juill": 7, "aoû": 8, "aou": 8, "sept": 9, "sep": 9,
		"oct": 10, "nov": 11, "déc": 12, "dec": 12,
	}
)

// FrenchDate parses a whole text « [weekday] D[er] month YYYY » into YYYY-MM-DD, "" otherwise.
func FrenchDate(s string) string {
	f := strings.Fields(strings.ToLower(s))
	if len(f) == 4 && slices.Contains(frenchDays, f[0]) {
		f = f[1:]
	}
	if len(f) != 3 || len(f[2]) != 4 {
		return ""
	}
	month, ok := frenchMonths[strings.TrimSuffix(f[1], ".")]
	day, errDay := strconv.Atoi(strings.TrimSuffix(f[0], "er"))
	year, errYear := strconv.Atoi(f[2])
	if !ok || errDay != nil || errYear != nil {
		return ""
	}
	t := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	if t.Day() != day || t.Month() != month { // « 31 février » rolls over
		return ""
	}
	return t.Format(time.DateOnly)
}

// FrenchDateNear reads « [weekday] D month [YYYY] » (FrenchDate). Without a year it is the next
// such day from today (YYYY-MM-DD), unless that is more than 10 months ahead: a past item still
// listed, so the year before. A range « Du … au … » gives its start. The weekday is not checked:
// venues get it wrong (L'ilyade's « Samedi 18 décembre » 2026, a Friday).
func FrenchDateNear(s, today string) string {
	if rest, ok := strings.CutPrefix(strings.Join(strings.Fields(strings.ToLower(s)), " "), "du "); ok {
		s, _, _ = strings.Cut(rest, " au ")
	}
	if d := FrenchDate(s); d != "" {
		return d
	}
	t, err := time.Parse(time.DateOnly, today)
	if err != nil {
		return ""
	}
	for _, y := range []int{t.Year(), t.Year() + 1} {
		d := FrenchDate(s + " " + strconv.Itoa(y))
		switch {
		case d == "" || d < today: // no such day that year (29 February), or past
			continue
		case d > t.AddDate(0, 10, 0).Format(time.DateOnly):
			return FrenchDate(s + " " + strconv.Itoa(y-1))
		}
		return d
	}
	return ""
}

// dateNear is FrenchDateNear from today, or the wanted date when the text can be it: the same day
// more than 10 months ahead would be read as a past one.
func (p page) dateNear(s string) string {
	if p.date != "" && FrenchDateNear(s, p.date) == p.date {
		return p.date
	}
	return FrenchDateNear(s, p.now.Format(time.DateOnly))
}

// PastFrenchDate reads « [weekday] D month » of an item its page marks as past: the last such
// day before today.
func PastFrenchDate(s, today string) string {
	t, err := time.Parse(time.DateOnly, today)
	if err != nil {
		return ""
	}
	for _, y := range []int{t.Year(), t.Year() - 1} {
		if d := FrenchDate(s + " " + strconv.Itoa(y)); d != "" && d < today {
			return d
		}
	}
	return ""
}

// RE2's \s is ASCII only: French typography puts U+00A0 or U+202F around « h ».
var frenchTimeRE = regexp.MustCompile(`(?i)\b([01]?\d|2[0-3])[ \x{a0}\x{202f}]?h[ \x{a0}\x{202f}]?([0-5]\d)?\b`)

// FrenchTime finds the first « 20h », « 20h30 » or « 20 h 30 » in s, as HH:MM; "" if none.
func FrenchTime(s string) string {
	m := frenchTimeRE.FindStringSubmatch(s)
	if m == nil {
		return ""
	}
	h, _ := strconv.Atoi(m[1])
	return fmt.Sprintf("%02d:%s", h, cmp.Or(m[2], "00"))
}
