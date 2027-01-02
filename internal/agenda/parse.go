package agenda

import (
	"cmp"
	neturl "net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"concerts/internal/prefill"
	"concerts/internal/store"
	"concerts/internal/validate"
)

// all returns the elements under n, n included, that match, in document order, without descending into a match.
func all(n *html.Node, match func(*html.Node) bool) []*html.Node {
	var out []*html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && match(n) {
			out = append(out, n)
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return out
}

// first returns the first element under n, n included, that matches, or nil.
func first(n *html.Node, match func(*html.Node) bool) *html.Node {
	if n.Type == html.ElementNode && match(n) {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if f := first(c, match); f != nil {
			return f
		}
	}
	return nil
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func classes(n *html.Node) []string { return strings.Fields(attr(n, "class")) }

// class matches the elements whose class attribute holds c.
func class(c string) func(*html.Node) bool {
	return func(n *html.Node) bool { return slices.Contains(classes(n), c) }
}

// tag matches the elements of one of the tags.
func tag(tags ...atom.Atom) func(*html.Node) bool {
	return func(n *html.Node) bool { return slices.Contains(tags, n.DataAtom) }
}

// classPrefix returns the rest of n's first class starting with prefix (« post-12 » → « 12 »), or "".
func classPrefix(n *html.Node, prefix string) string {
	for _, c := range classes(n) {
		if rest, ok := strings.CutPrefix(c, prefix); ok && rest != "" {
			return rest
		}
	}
	return ""
}

// text is n's text, whitespace runs collapsed; a <br> counts as a space. "" for a nil n.
func text(n *html.Node) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		switch {
		case n.Type == html.TextNode:
			b.WriteString(n.Data)
		case n.DataAtom == atom.Br:
			b.WriteString(" ")
		case n.DataAtom == atom.Script || n.DataAtom == atom.Style || n.DataAtom == atom.Svg:
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

// link resolves the href of n (nil allowed) against page; "" if absent or invalid.
func link(page *neturl.URL, n *html.Node) string {
	if n == nil || attr(n, "href") == "" {
		return ""
	}
	u, err := page.Parse(strings.TrimSpace(attr(n, "href")))
	if err != nil {
		return ""
	}
	return u.String()
}

var (
	// A status opens or closes a title: « COMPLET • X », « X (COMPLET) », « X \ COMPLET / », « X / Complet ».
	statusPrefix = regexp.MustCompile(`(?i)^(complet|annul[ée]e?|report[ée]e?)\s*[•·:|–-]\s*`)
	statusSuffix = regexp.MustCompile(`(?i)\s*(?:\(\s*(complet|annul[ée]e?|report[ée]e?)\s*\)|\\\s*(complet|annul[ée]e?|report[ée]e?)\s*/|/\s*(complet|annul[ée]e?|report[ée]e?))$`)
	// Mentions that are not artists, which « Écouter » would search: « X + 1ère partie »,
	// « X + Guest », « Avaland (Release Party) + Lionsoul ».
	notArtist = regexp.MustCompile(`(?i)\s*\+\s*(?:1(?:è|e)?re\s+partie|guests?)$|\s*\(\s*release\s+party\s*\)`)
)

// cleanTitle strips status words from a listing's title, reporting « complet » and the
// notice (store.Cancelled before store.Postponed), then mentions
// that are not artists and trailing separators (« Suite Habana – »). Entities are decoded already.
func cleanTitle(s string) (title string, full bool, notice string) {
	s = strings.Join(strings.Fields(s), " ")
	for {
		m := statusPrefix.FindStringSubmatch(s)
		if m == nil {
			m = statusSuffix.FindStringSubmatch(s)
		}
		if m == nil {
			break
		}
		switch status := strings.ToLower(m[0]); {
		case strings.Contains(status, "complet"):
			full = true
		case strings.Contains(status, "annul"):
			notice = store.Cancelled
		default:
			notice = cmp.Or(notice, store.Postponed)
		}
		s = strings.Replace(s, m[0], "", 1)
	}
	return strings.TrimRight(notArtist.ReplaceAllString(s, ""), " •·|–-"), full, notice
}

// listingDate reads a French date (prefill.FrenchDateNear), or a range « Du … au … » whose start counts.
func listingDate(s, today string) string {
	s = strings.Join(strings.Fields(s), " ")
	if rest, ok := strings.CutPrefix(strings.ToLower(s), "du "); ok {
		s, _, _ = strings.Cut(rest, " au ")
	}
	return prefill.FrenchDateNear(s, today)
}

// accents restores the accents of genre words that listings write in capitals without them.
var accents = map[string]string{
	"cine": "ciné", "electro": "électro", "electronique": "électronique", "electroniques": "électroniques",
	"experimental": "expérimental", "experimentale": "expérimentale", "francaise": "française",
	"metal": "métal", "opera": "opéra", "scene": "scène", "theatre": "théâtre",
}

var word = regexp.MustCompile(`\pL+`)

// genre joins a listing's genre labels with « , », each split at « / » and « , », in order,
// duplicates dropped, so an unchanged listing never counts as updated. A label in capitals is lowercased, with accents back from the table;
// mixed case is kept (« DJ set »); each starts with a capital.
func genre(labels ...string) string {
	var parts, keys []string
	for _, l := range labels {
		for p := range strings.SplitSeq(strings.ReplaceAll(l, ",", "/"), "/") {
			p = strings.Join(strings.Fields(p), " ")
			if p == "" {
				continue
			}
			// Capitals: no ASCII lowercase letter, as « SCèNE » keeps its accented one.
			if !strings.ContainsFunc(p, func(r rune) bool { return r >= 'a' && r <= 'z' }) {
				p = word.ReplaceAllStringFunc(strings.ToLower(p), func(w string) string { return cmp.Or(accents[w], w) })
			}
			r, n := utf8.DecodeRuneInString(p)
			p = string(unicode.ToUpper(r)) + p[n:]
			if !slices.Contains(keys, strings.ToLower(p)) {
				parts, keys = append(parts, p), append(keys, strings.ToLower(p))
			}
		}
	}
	return strings.Join(parts, ", ")
}

// event cleans and validates what a listing gave through validate.Lenient, as the form's
// prefill does; false without an artist, a date or an id the store accepts.
func (v *Venue) event(l listed) (store.Event, bool) {
	venue, address := l.venue, l.address
	// At the venue's own hall, as the form compares venues: its name as compiled, and its address.
	if v.Address != "" && !l.elsewhere && (l.venue == "" || validate.KnownVenue(l.venue, []string{v.Name}) == v.Name) {
		venue, address = v.Name, v.Address
	}
	c := validate.Lenient(store.Concert{
		Artist:      l.artist,
		Date:        l.date,
		Time:        l.time,
		Venue:       cmp.Or(venue, v.Name),
		Address:     address,
		TicketURL:   v.ticketLink(l),
		OnSaleDate:  l.onSale,
		Price:       l.price,
		Description: l.description,
		Genre:       l.genre,
		Listen:      l.listen,
		SoldOut:     l.full,
	})
	if c.Venue == "" { // another hall Lenient refused: the venue's own, the hall's address with it
		c.Venue, c.Address = v.Name, ""
	}
	c.VenueNotice = l.notice
	id, ok := store.CleanSourceID(l.id)
	return store.Event{SourceID: id, Show: l.show, Concert: c}, ok && c.Artist != "" && c.Date != ""
}

// ticketLink is the listing's ticket link if it points to the venue or a ticketing site it
// names, else the event's page: a compromised venue site cannot send members anywhere.
func (v *Venue) ticketLink(l listed) string {
	for _, s := range []string{l.ticket, l.page} {
		if u, err := neturl.Parse(s); err == nil && s != "" && v.ticketing(u) && validate.TicketURL(s) {
			return s
		}
	}
	return ""
}
