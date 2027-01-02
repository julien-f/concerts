// Package prefill reads a concert from a ticketing page: Open Graph, JSON-LD and, for a few
// sites, rules on the visible text.
package prefill

import (
	"bytes"
	"cmp"
	"encoding/json"
	"io"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
)

// Result is what a ticketing page tells about a concert; fields are "" when unknown.
// Date, Time and OnSaleDate are Europe/Paris wall clock (YYYY-MM-DD, HH:MM).
// Price is for display (« 29–32 € »); Description keeps line feeds, at any length (the caller caps it).
// TicketURL is the ticketing page a venue page links to, read in its place unless Unreadable (see Fetch).
// Listen holds the page's listening links (Platform) in page order, for validate.AssignListen.
// SoldOut is nil when the page does not tell.
type Result struct {
	Artist, Date, Time, Venue, Address, OnSaleDate, Price, Description, Genre, TicketURL string
	Listen                                                                               []Link
	SoldOut                                                                              *bool
}

// page holds the raw metadata found in a document.
type page struct {
	meta   map[string]string // og:title, twitter:title… (first value wins)
	title  string
	ldJSON [][]byte
	texts  []text   // visible text, only for hosts with a site rule
	links  []string // a[href] values, only for hosts with a site rule
	listen []Link
	now    time.Time // Europe/Paris, for site rules reading dates without a year
	date   string    // the event wanted (YYYY-MM-DD) from a page giving several, "" if unknown
}

// text is a visible text node; class is the innermost open element's, cleared by any end tag.
// block: a block tag (paragraph, line break, heading…) came between it and the previous text;
// para: one other than a line break.
type text struct {
	s, class             string
	heading, block, para bool
}

var blockTags = []string{"p", "br", "div", "li", "h1", "h2", "h3", "h4", "h5", "h6"}

// maxTexts bounds the memory a page of tiny text nodes (or links) can take.
const maxTexts = 5000

// voidTags never get an end tag, so they must not replace the open element's class.
var voidTags = []string{"area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "source", "track", "wbr"}

// scan collects meta tags, <title>, JSON-LD blocks and, withTexts, visible text and links, with the tokenizer: no tree, no scripts run.
func scan(r io.Reader, withTexts bool) page {
	p := page{meta: map[string]string{}}
	z := html.NewTokenizer(r)
	var class string
	var block, para bool
	boundary := func(tag string) {
		if slices.Contains(blockTags, tag) {
			block, para = true, para || tag != "br"
		}
	}
	var headings, hidden int // open h1–h6; open svg or template, whose text and title are not the page's
	depth := func(tag string) *int {
		switch tag {
		case "h1", "h2", "h3", "h4", "h5", "h6":
			return &headings
		case "svg", "template":
			return &hidden
		}
		return nil
	}
	for {
		switch tt := z.Next(); tt {
		case html.ErrorToken:
			return p
		case html.TextToken:
			if !withTexts || hidden > 0 || len(p.texts) >= maxTexts {
				continue
			}
			if s := clean(string(z.Text())); s != "" {
				p.texts = append(p.texts, text{s: s, class: class, heading: headings > 0, block: block, para: para})
				block, para = false, false
			}
		case html.EndTagToken:
			class = ""
			name, _ := z.TagName()
			boundary(string(name))
			if d := depth(string(name)); d != nil {
				*d = max(*d-1, 0)
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			t := z.Token()
			boundary(t.Data)
			if !slices.Contains(voidTags, t.Data) { // HTML ignores the slash of <span/>: it opens the element
				class = ""
				for _, a := range t.Attr {
					if a.Key == "class" {
						class = a.Val
					}
				}
				if d := depth(t.Data); d != nil && tt == html.StartTagToken { // <svg/> does close itself
					*d++
				}
			}
			p.listen = consentPlayer(p.listen, t)
			switch t.Data {
			case "a":
				for _, a := range t.Attr {
					if a.Key == "href" && withTexts && len(p.links) < maxTexts {
						p.links = append(p.links, a.Val)
					}
					if a.Key == "href" {
						p.listen = addLink(p.listen, a.Val, false)
					}
				}
			case "meta":
				var key, content string
				for _, a := range t.Attr {
					switch a.Key {
					case "property", "name": // Accor Arena writes og:title with name=
						key = strings.ToLower(a.Val)
					case "content":
						content = a.Val
					}
				}
				if _, seen := p.meta[key]; key != "" && !seen {
					p.meta[key] = content
				}
			case "title":
				if hidden == 0 && z.Next() == html.TextToken && p.title == "" { // not an svg's
					p.title = string(z.Text())
				}
			case "script":
				ld := slices.ContainsFunc(t.Attr, func(a html.Attribute) bool {
					return a.Key == "type" && strings.EqualFold(strings.TrimSpace(a.Val), "application/ld+json")
				})
				if z.Next() == html.TextToken && ld {
					p.ldJSON = append(p.ldJSON, bytes.Clone(z.Text()))
				}
				class = "" // the token read may have been the end tag
			case "style", "noscript", "textarea", "iframe", "noembed", "noframes", "xmp":
				for _, a := range t.Attr {
					if a.Key == "src" && t.Data == "iframe" {
						p.listen = addLink(p.listen, a.Val, true)
					}
				}
				z.Next() // raw text: the tokenizer returns the content, markup included, as one text token
				class = ""
			}
		}
	}
}

// Parse extracts a Result from a page of host; now is in Europe/Paris and drops past on-sale dates.
func Parse(r io.Reader, host string, now time.Time) Result { return ParseDate(r, host, now, "") }

// ParseDate is Parse for the event of date (YYYY-MM-DD), on a page that may give several (RPO's).
func ParseDate(r io.Reader, host string, now time.Time, date string) Result {
	rule := siteRule(host)
	p := scan(r, rule != nil)
	p.now, p.date = now, date
	var res Result
	if ev := findEvent(p.ldJSON); ev != nil {
		res = fromEvent(ev, now, clean(p.meta["description"]), clean(p.meta["og:description"]))
		if onHosts("https://"+host, hopHosts) && res.SoldOut != nil && !*res.SoldOut {
			res.SoldOut = nil // these billetteries say InStock even once sold out: see apiSoldOut
		}
	}
	// A date from JSON-LD means an event was found: do not mix in another source.
	if rule != nil && res.Date == "" {
		site := rule(p)
		res.Artist = cmp.Or(res.Artist, site.Artist) // before the title's
		res.Date, res.Time = site.Date, site.Time    // JSON-LD sets a time only with a date
		res.Venue, res.Address = cmp.Or(res.Venue, site.Venue), cmp.Or(res.Address, site.Address)
		res.Price, res.Description = cmp.Or(res.Price, site.Price), cmp.Or(res.Description, site.Description)
		res.TicketURL, res.SoldOut = site.TicketURL, cmp.Or(res.SoldOut, site.SoldOut)
	}
	if res.Artist == "" {
		res.Artist = titleArtist(p)
	}
	res.Listen = p.listen
	return res
}

// walk calls fn on every object of a JSON value, parents first, keys in sorted
// order so the first match is the same on every run.
func walk(v any, fn func(map[string]any)) {
	switch v := v.(type) {
	case []any:
		for _, e := range v {
			walk(e, fn)
		}
	case map[string]any:
		fn(v)
		for _, k := range slices.Sorted(maps.Keys(v)) {
			walk(v[k], fn)
		}
	}
}

// findEvent returns the first schema.org event (MusicEvent preferred) in the
// JSON-LD blocks, wherever it sits: top level, array, @graph, ItemList…
func findEvent(blocks [][]byte) map[string]any {
	var music, event map[string]any
	for _, b := range blocks {
		var v any
		if json.Unmarshal(b, &v) != nil {
			continue // one broken block must not hide the others
		}
		walk(v, func(n map[string]any) {
			ts := types(n)
			if music == nil && slices.Contains(ts, "MusicEvent") {
				music = n
			}
			if event == nil && slices.ContainsFunc(ts, func(t string) bool { return strings.HasSuffix(t, "Event") || t == "Festival" }) {
				event = n
			}
		})
	}
	if music != nil {
		return music
	}
	return event
}

func types(n map[string]any) []string {
	switch t := n["@type"].(type) {
	case string:
		return []string{t}
	case []any:
		var out []string
		for _, e := range t {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// fromEvent reads a schema.org event; summaries are the page's meta descriptions, which may
// space what the JSON-LD description glued.
func fromEvent(ev map[string]any, now time.Time, summaries ...string) Result {
	var res Result
	res.Artist = performers(ev["performer"])
	if name := clean(str(ev["name"])); res.Artist == "" {
		res.Artist = name
	}
	res.Date, res.Time = wallClock(str(ev["startDate"]), now.Location())
	switch loc := first(ev["location"]).(type) {
	case string:
		res.Venue = clean(str(loc))
	case map[string]any:
		res.Venue = clean(str(loc["name"]))
		if a := address(first(loc["address"])); a != res.Venue { // some pages repeat the venue
			res.Address = a
		}
	}
	res.OnSaleDate = onSale(ev["offers"], now)
	res.Price = price(ev["offers"])
	res.SoldOut = soldOut(ev["offers"])
	res.Genre = genre(ev["genre"])
	desc := Prose(str(ev["description"]))
	for _, s := range summaries {
		desc = breaksFrom(desc, s)
	}
	res.Description = unglue(desc)
	return res
}

// breaksFrom puts a line break in desc where summary, the same text cut short (a page's meta
// description), has whitespace before a capital or digit that desc glued to the previous word
// (« LiveUne » for « Live Une »). It stops at the first other difference, so a summary that is
// not desc's text changes nothing; desc's own whitespace is kept.
func breaksFrom(desc, summary string) string {
	d, s := []rune(desc), []rune(summary)
	space := unicode.IsSpace
	ends := func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune(".!?»)", r)
	}
	var b strings.Builder
	i, j := 0, 0
walk:
	for i < len(d) && j < len(s) {
		switch {
		case space(d[i]) && space(s[j]):
			for ; i < len(d) && space(d[i]); i++ {
				b.WriteRune(d[i])
			}
			for j < len(s) && space(s[j]) {
				j++
			}
		case d[i] == s[j]:
			b.WriteRune(d[i])
			i, j = i+1, j+1
		case space(s[j]):
			k := j
			for k < len(s) && space(s[k]) {
				k++
			}
			// A no-break space dropped before « : ! » » is not a heading's end: capitals and digits only.
			if i == 0 || !ends(d[i-1]) || !unicode.IsUpper(d[i]) && !unicode.IsDigit(d[i]) || k == len(s) || s[k] != d[i] {
				break walk
			}
			b.WriteByte('\n')
			j = k
		default:
			break walk
		}
	}
	b.WriteString(string(d[i:]))
	return b.String()
}

// unglue separates words that a site glued by stripping the markup between them: a capitalised
// word after a run of capitals goes on its own line (« SNIPERGroupe »), and so does such a heading
// after a sentence end (« énergie.KENZOriginaire »); another sentence start gets a space
// (« détermination.En », « 2027.KENZ revient », « D.C.Le »). Initials (« U.S.A. ») and names
// like « McCartney » are left alone. A title-case heading glued to a paragraph opening with the
// same word goes on its own line too (« LémanLéman sait »).
func unglue(s string) string {
	r := []rune(s)
	is := func(i int, f func(rune) bool) bool { return i >= 0 && i < len(r) && f(r[i]) }
	upper := func(i int) bool { return is(i, unicode.IsUpper) }
	lower := func(i int) bool { return is(i, unicode.IsLower) }
	word := func(i int) bool { return is(i, unicode.IsLetter) || is(i, unicode.IsDigit) }
	// gluedHeading: a run of capitals from i glued to a capitalised word.
	gluedHeading := func(i int) bool {
		j := i
		for upper(j) {
			j++
		}
		return j-i >= 3 && lower(j)
	}
	// repeated: the word ending at i-1 starts again at i, as a whole word (« Léman|Léman sait »).
	repeated := func(i int) bool {
		start := i
		for is(start-1, unicode.IsLetter) {
			start--
		}
		n := i - start
		return n >= 2 && upper(start) && i+n <= len(r) && string(r[start:i]) == string(r[i:i+n]) && !is(i+n, unicode.IsLetter)
	}
	var b strings.Builder
	for i, c := range r {
		switch {
		case upper(i) && lower(i+1) && upper(i-1) && upper(i-2), upper(i) && lower(i-1) && repeated(i):
			b.WriteByte('\n')
		case upper(i) && is(i-1, func(p rune) bool { return strings.ContainsRune(".!?", p) }) && word(i-2) && (word(i-3) || lower(i+1)):
			if gluedHeading(i) {
				b.WriteByte('\n')
			} else {
				b.WriteByte(' ')
			}
		}
		b.WriteRune(c)
	}
	return b.String()
}

// Prose makes a description (JSON-LD's, MC2's API's) plain text: markup read as HTML, line feeds for CR, then clean.
func Prose(s string) string {
	return clean(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(markupText(s)))
}

var tag = regexp.MustCompile(`</?[A-Za-z][^<>]*>`)

// markupText reads a description that is HTML once str decoded it (MC2 escapes it twice:
// « &lt;p&gt; »): its text, entities decoded, a line feed per block tag. A description without
// tags is returned as is, so a text « &amp; » stays (its entities are str's job).
func markupText(s string) string {
	if !tag.MatchString(s) {
		return s
	}
	var b strings.Builder
	z := html.NewTokenizer(strings.NewReader(s))
	for {
		switch tt := z.Next(); tt {
		case html.ErrorToken:
			return b.String()
		case html.TextToken:
			if t := z.Text(); string(t) != `\n` { // MC2's JSON escapes its line feed twice too
				b.Write(t)
			}
		case html.StartTagToken, html.EndTagToken, html.SelfClosingTagToken:
			name, _ := z.TagName()
			if slices.Contains(blockTags, string(name)) {
				b.WriteByte('\n')
			}
			if tt == html.StartTagToken && (string(name) == "style" || string(name) == "script") {
				z.Next() // its content, one text token, or its end tag
			}
		}
	}
}

// plain keeps a value's words apart and acceptable to the form, which would reject it
// whole: line feeds kept, other blanks (tabs, braille blank…) as spaces, other
// Invisible characters (soft hyphens, zero-width spaces…) dropped.
func plain(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return r
		case unicode.IsSpace(r) || r == '\u2800':
			return ' '
		case Invisible(r):
			return -1
		}
		return r
	}, s)
}

// Invisible reports control, format, variation selector, default-ignorable and braille blank
// characters: the form rejects them, and plain drops them from every prefilled value.
func Invisible(r rune) bool {
	return r == '\u2800' || unicode.In(r, unicode.Cc, unicode.Cf, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point)
}

// price formats the range of euro amounts among offers, however nested; a priceCurrency
// applies to the offers within, and none means euros. "" when there is none.
func price(offers any) string {
	var lo, hi float64
	var visit func(v any, currency string)
	visit = func(v any, currency string) {
		switch v := v.(type) {
		case []any:
			for _, e := range v {
				visit(e, currency)
			}
		case map[string]any:
			currency = cmp.Or(clean(str(v["priceCurrency"])), currency)
			if strings.EqualFold(cmp.Or(currency, "EUR"), "EUR") {
				for _, k := range []string{"price", "lowPrice", "highPrice"} {
					lo, hi = widen(lo, hi, amount(v[k]))
				}
			}
			for _, k := range slices.Sorted(maps.Keys(v)) {
				visit(v[k], currency)
			}
		}
	}
	visit(offers, "")
	return formatPrice(lo, hi)
}

// amount reads a schema.org price, a number or a string with a dot or comma, rounded to the cent;
// 0 when missing, not positive or implausible (≥ 10,000: a placeholder, not a ticket).
func amount(v any) float64 {
	var p float64
	switch v := v.(type) {
	case float64:
		p = v
	case string:
		p, _ = strconv.ParseFloat(strings.Replace(clean(v), ",", ".", 1), 64)
	}
	if p <= 0 || p >= 10000 || math.IsNaN(p) {
		return 0
	}
	return math.Round(p*100) / 100
}

// widen extends the price range lo–hi (0–0 when empty) to p, unless p is not positive.
func widen(lo, hi, p float64) (float64, float64) {
	if p <= 0 {
		return lo, hi
	}
	return cmp.Or(min(lo, p), p), max(hi, p)
}

// formatPrice writes « 32 € » or « 29–32 € », with cents only when there are some (« 39,90 € »); "" for no price.
func formatPrice(lo, hi float64) string {
	euros := func(p float64) string {
		if p == math.Trunc(p) {
			return strconv.FormatFloat(p, 'f', 0, 64)
		}
		return strings.Replace(strconv.FormatFloat(p, 'f', 2, 64), ".", ",", 1)
	}
	switch {
	case hi == 0:
		return ""
	case lo == hi:
		return euros(lo) + " €"
	}
	return euros(lo) + "–" + euros(hi) + " €"
}

// address formats a schema.org address: a string, or a PostalAddress as
// "street, postcode locality" (the country is left out: the app is French).
func address(v any) string {
	m, ok := v.(map[string]any)
	if !ok {
		return clean(str(v))
	}
	street := clean(str(m["streetAddress"]))
	postal, city := clean(str(m["postalCode"])), cityCase(clean(str(m["addressLocality"])))
	// Some sites put the whole address in streetAddress: do not repeat the city.
	if lower := strings.ToLower(street); (postal != "" && strings.Contains(lower, strings.ToLower(postal))) ||
		(city != "" && strings.Contains(lower, strings.ToLower(city))) {
		postal, city = "", ""
	}
	var parts []string
	for _, s := range []string{street, clean(postal + " " + city)} {
		if s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, ", ")
}

var (
	// cityParticles stay lower case after a city's first word: « Aix-en-Provence », « Saint-Martin-d'Hères ».
	cityParticles = []string{"à", "au", "aux", "d", "de", "des", "du", "en", "et", "l", "la", "le", "les", "lès", "lez", "sous", "sur"}
	cityWord      = regexp.MustCompile(`[\pL\pN]+`)
)

// cityCase writes an all-caps city as a name (« GRENOBLE » → « Grenoble »); others are left as served.
func cityCase(s string) string {
	if strings.ToUpper(s) != s || strings.ToLower(s) == s {
		return s
	}
	s = strings.ToLower(s)
	i := 0
	return cityWord.ReplaceAllStringFunc(s, func(w string) string {
		if i++; i > 1 && slices.Contains(cityParticles, w) {
			return w
		}
		r, n := utf8.DecodeRuneInString(w)
		return string(unicode.ToUpper(r)) + w[n:]
	})
}

// first returns v, or its first element if it is an array.
func first(v any) any {
	if a, ok := v.([]any); ok && len(a) > 0 {
		return a[0]
	}
	return v
}

// performerTypes are schema.org types some sites write as the performer's name: The Events
// Calendar (MC2) writes « "performer":"Organization" » for an event without one.
var performerTypes = []string{"Organization", "Person", "PerformingGroup", "MusicGroup"}

// performers joins the performers' names with « + », a separator the concert page splits on.
func performers(v any) string {
	a, ok := v.([]any)
	if !ok {
		a = []any{v}
	}
	var names []string
	for _, p := range a {
		if n := clean(nameOf(p)); n != "" && !slices.Contains(performerTypes, n) && !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	return strings.Join(names, " + ")
}

// genre joins schema.org genres, a string or an array of them, with « , ».
func genre(v any) string {
	a, ok := v.([]any)
	if !ok {
		a = []any{v}
	}
	var gs []string
	for _, g := range a {
		if s := clean(str(g)); s != "" && !slices.Contains(gs, s) {
			gs = append(gs, s)
		}
	}
	return strings.Join(gs, ", ")
}

// str is a JSON-LD string with HTML entities decoded: WordPress encodes them (« &#8217; », « &amp; »).
// Only whole entities closed by « ; »: html.UnescapeString alone reads « Salle&regie » and
// « Salle&regie; » as « Salle®ie… », decoding the longest entity name a word starts with.
func str(v any) string {
	s, _ := v.(string)
	return entity.ReplaceAllStringFunc(s, func(e string) string {
		if d := html.UnescapeString(e); d == ";" || !strings.HasSuffix(d, ";") {
			return d
		}
		return e
	})
}

var entity = regexp.MustCompile(`&(?:#[0-9]+|#[xX][0-9a-fA-F]+|[A-Za-z][A-Za-z0-9]*);`)

func nameOf(v any) string {
	if m, ok := v.(map[string]any); ok {
		return str(m["name"])
	}
	return str(v)
}

// clean makes text valid UTF-8 and plain, then trims spaces (no-break ones too).
func clean(s string) string {
	return strings.TrimFunc(plain(strings.ToValidUTF8(s, "")), unicode.IsSpace)
}

var dateLayouts = []string{time.RFC3339Nano, "2006-01-02T15:04Z07:00", "2006-01-02T15:04:05Z0700", "2006-01-02T15:04Z0700", "2006-01-02T15:04:05Z07", "2006-01-02T15:04Z07", "2006-01-02T15:04:05", "2006-01-02T15:04", time.DateOnly}

// wallClock turns a schema.org date into a date and time in loc ("" for a date alone).
// A time without offset is already loc's wall clock; one with an offset is converted.
func wallClock(s string, loc *time.Location) (date, hm string) {
	s = clean(s)
	for _, layout := range dateLayouts {
		t, err := time.ParseInLocation(layout, s, loc)
		if err != nil {
			continue
		}
		t = t.In(loc)
		if layout == time.DateOnly {
			return t.Format(time.DateOnly), ""
		}
		return t.Format(time.DateOnly), t.Format("15:04")
	}
	return "", ""
}

// onSale finds the earliest validFrom or availabilityStarts among the offers,
// however nested, from today on: an earlier one is a listing date, not news.
func onSale(offers any, now time.Time) string {
	today, best := now.Format(time.DateOnly), ""
	walk(offers, func(n map[string]any) {
		for _, k := range []string{"validFrom", "availabilityStarts"} {
			if d, _ := wallClock(str(n[k]), now.Location()); d >= today && (best == "" || d < best) {
				best = d
			}
		}
	})
	return best
}

// soldOut reads the offers' schema.org availability, however nested: sold out when some offer
// is SoldOut or OutOfStock and none is on sale, not when one is on sale, nil when none tells either.
func soldOut(offers any) *bool {
	var sold, onSale bool
	walk(offers, func(n map[string]any) {
		a := str(n["availability"])
		switch strings.ToLower(a[strings.LastIndex(a, "/")+1:]) { // a full URL or the bare name
		case "soldout", "outofstock": // not Discontinued: an offer withdrawn, not every seat taken
			sold = true
		case "instock", "limitedavailability", "onlineonly", "instoreonly", "preorder", "presale":
			onSale = true
		}
	})
	switch {
	case onSale:
		return new(false)
	case sold:
		return new(true)
	}
	return nil
}

// titleSeparators end the artist part of a page title, e.g. "Artist - Venue | Site".
var titleSeparators = []string{" | ", "｜", " - ", " – ", " @ ", " Tickets", " Billets"}

// titleStatus is an event status before the artist: « COMPLET • Pomme », « REPORTÉ · X ».
var titleStatus = regexp.MustCompile(`(?i)^(?:complet|annulé|reporté) [•·] `)

// titleArtist guesses the artist from og:title, twitter:title or <title>. Never a date:
// title formats differ too much ("27 Nov", "mer., 28/10/2026"). Kept as served, all caps
// included (Retour de Scène): converting would mangle acronyms.
func titleArtist(p page) string {
	for _, s := range []string{p.meta["og:title"], p.meta["twitter:title"], p.title} {
		s = clean(s)
		if s == "" || s == "null" {
			continue
		}
		s = titleStatus.ReplaceAllString(s, "")
		cut := len(s)
		for _, sep := range titleSeparators {
			if i := strings.Index(s, sep); i > 0 && i < cut {
				cut = i
			}
		}
		return clean(s[:cut])
	}
	return ""
}
