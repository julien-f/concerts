// Package validate cleans and checks a concert's fields, whether typed in the form or imported from a venue.
package validate

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // Europe/Paris must not depend on the host's zoneinfo
	"unicode/utf8"

	"concerts/internal/prefill"
	"concerts/internal/store"
)

// Paris is the one time zone of the app (ADR 0005); time/tzdata guarantees it loads.
var Paris = func() *time.Location {
	loc, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		panic(err)
	}
	return loc
}()

// Today is now's date in Paris, comparable with concert dates: a concert is past from the next day.
func Today(now time.Time) string { return now.In(Paris).Format(time.DateOnly) }

const (
	MaxTextRunes        = 100
	MaxURLBytes         = 2000
	MaxPriceRunes       = 30
	MaxGenreRunes       = 60
	MaxDescriptionRunes = 2000
)

// Concert cleans c's editable fields and validates them; errs is keyed by form field name.
func Concert(c store.Concert) (store.Concert, map[string]string) {
	errs := map[string]string{}
	var ok bool
	if c.Artist, ok = Text(c.Artist, MaxTextRunes); !ok {
		errs["artist"] = fmt.Sprintf("Indique ce que c'est (%d caractères au plus).", MaxTextRunes)
	}
	c.Listen = cleanListen(c.Artist, c.Listen, errs)
	if !Date(c.Date) {
		errs["date"] = "Indique une date valide."
	}
	if c.Time != "" {
		// Stored as HH:MM so text order is time order: "9:30" would sort after "20:00".
		if t, err := time.Parse("15:04", c.Time); err != nil {
			errs["time"] = "Heure invalide (ex. 20:30)."
		} else {
			c.Time = t.Format("15:04")
		}
	}
	if c.Venue, ok = Text(c.Venue, MaxTextRunes); !ok {
		errs["venue"] = fmt.Sprintf("Indique où c'est (%d caractères au plus).", MaxTextRunes)
	}
	if strings.TrimSpace(c.Address) == "" {
		c.Address = ""
	} else if c.Address, ok = Text(c.Address, MaxTextRunes); !ok {
		errs["address"] = fmt.Sprintf("Adresse invalide (%d caractères au plus).", MaxTextRunes)
	}
	if c.TicketURL = StripTracking(strings.TrimSpace(c.TicketURL)); c.TicketURL != "" && !TicketURL(c.TicketURL) {
		errs["ticket_url"] = "Lien invalide : il doit commencer par http:// ou https://."
	}
	if c.OnSaleDate != "" && !Date(c.OnSaleDate) {
		errs["on_sale_date"] = "Date de mise en vente invalide."
	}
	if strings.TrimSpace(c.Price) == "" {
		c.Price = ""
	} else if c.Price, ok = Text(c.Price, MaxPriceRunes); !ok {
		errs["price"] = fmt.Sprintf("Prix invalide (%d caractères au plus).", MaxPriceRunes)
	} else {
		c.Price = price(c.Price)
	}
	if strings.TrimSpace(c.Genre) == "" {
		c.Genre = ""
	} else if c.Genre, ok = Text(c.Genre, MaxGenreRunes); !ok {
		errs["genre"] = fmt.Sprintf("Genre invalide (%d caractères au plus).", MaxGenreRunes)
	}
	if strings.TrimSpace(c.Description) == "" {
		c.Description = ""
	} else if c.Description, ok = Paragraphs(c.Description, MaxDescriptionRunes); !ok {
		errs["description"] = fmt.Sprintf("Description invalide (%d caractères au plus).", MaxDescriptionRunes)
	}
	return c, errs
}

// Lenient is Concert for what a page or a venue's listing gave: the form's prefill and the sync
// share it, so the same page gives the same concert. An artist, venue, address or genre too long
// is cut with « … », a description cut by FitParagraphs; any other field Concert refuses is
// dropped (a listening link alone, not the line-up's others), required ones too (callers decide
// what a missing one means), and so is an on-sale date after a valid concert date.
func Lenient(c store.Concert) store.Concert {
	c.Artist, c.Venue, c.Address = clip(c.Artist, MaxTextRunes), clip(c.Venue, MaxTextRunes), clip(c.Address, MaxTextRunes)
	c.Genre = clip(c.Genre, MaxGenreRunes)
	c.Description = FitParagraphs(c.Description, MaxDescriptionRunes)
	c, errs := Concert(c)
	lineup := Lineup(c.Artist) // what listen-N counts in, before the artist may go
	for name := range errs {
		if !drop(&c, name, lineup) {
			return store.Concert{} // a field drop does not know: nothing rather than an invalid value (TestLenientKnowsEveryField)
		}
	}
	if c.Date != "" && c.OnSaleDate > c.Date {
		c.OnSaleDate = ""
	}
	return c
}

// drop empties the field of c that Concert's error key name refuses: for listen-N, the link of
// the line-up's Nth artist alone. It reports false for a key it does not know.
func drop(c *store.Concert, name string, lineup []string) bool {
	switch name {
	case "artist":
		c.Artist = ""
	case "date":
		c.Date = ""
	case "time":
		c.Time = ""
	case "venue":
		c.Venue = ""
	case "address":
		c.Address = ""
	case "ticket_url":
		c.TicketURL = ""
	case "on_sale_date":
		c.OnSaleDate = ""
	case "price":
		c.Price = ""
	case "genre":
		c.Genre = ""
	case "description":
		c.Description = ""
	default:
		n, ok := strings.CutPrefix(name, "listen-")
		i, err := strconv.Atoi(n)
		if !ok || err != nil || i < 1 || i > len(lineup) {
			return false
		}
		c.Listen = JoinListen(slices.DeleteFunc(ParseListen(c.Listen), func(l Listen) bool { return l.Artist == lineup[i-1] }))
	}
	return true
}

// clip collapses s's whitespace and cuts it to n runes, ending with « … » when cut.
func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

// Date reports whether s is a YYYY-MM-DD date of this century.
func Date(s string) bool {
	d, err := time.Parse(time.DateOnly, s)
	return err == nil && d.Year() >= 2000 && d.Year() < 2100
}

// TicketURL keeps javascript:, data: and look-alike links (« fnac.com@evil.example », non-ASCII hosts) off pages.
func TicketURL(s string) bool {
	if len(s) > MaxURLBytes || !utf8.ValidString(s) || strings.ContainsFunc(s, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && HTTPURL(u) && !strings.ContainsFunc(u.Host, func(r rune) bool { return r > '~' })
}

// bareAmount is a price typed as a number alone: « 12 », « 12,50 ».
var bareAmount = regexp.MustCompile(`^[0-9]{1,4}([.,][0-9]{1,2})?$`)

// price writes a bare amount in euros, as the venues' prices read (« 12 € »); any other text stays.
func price(s string) string {
	if bareAmount.MatchString(s) {
		return s + " €"
	}
	return s
}

// StripTracking drops from s's query the parameters that only tell a site where a click came
// from (utm_*, fbclid…), keeping the others as written; s is returned as is without any.
func StripTracking(s string) string {
	rest, frag, hasFrag := strings.Cut(s, "#")
	base, query, ok := strings.Cut(rest, "?")
	if !ok {
		return s
	}
	params := strings.Split(query, "&")
	kept := slices.DeleteFunc(slices.Clone(params), func(p string) bool {
		name, _, _ := strings.Cut(p, "=")
		name = strings.ToLower(name)
		return strings.HasPrefix(name, "utm_") || slices.Contains([]string{"fbclid", "gclid", "igshid", "mc_cid", "mc_eid"}, name)
	})
	if len(kept) == len(params) {
		return s
	}
	if len(kept) > 0 {
		base += "?" + strings.Join(kept, "&")
	}
	if hasFrag {
		base += "#" + frag
	}
	return base
}

// HTTPURL: absolute http(s), a host name, no user part; the rule base URLs and ticket links share.
func HTTPURL(u *url.URL) bool {
	return (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil
}

// Text trims v and collapses whitespace runs; it reports false unless the
// result is valid UTF-8 of 1 to maxRunes runes without prefill.Invisible characters.
// The result is returned either way, so a form sent back keeps what was typed.
func Text(v string, maxRunes int) (string, bool) {
	return valid(strings.Join(strings.Fields(v), " "), maxRunes)
}

// Paragraphs is Text for multi-line text: it keeps line feeds, folds runs of
// blank lines into one and trims the whole.
func Paragraphs(v string, maxRunes int) (string, bool) {
	return valid(FoldParagraphs(v), maxRunes)
}

// FoldParagraphs collapses whitespace within each line (dropping CR) and keeps one blank line at most between lines.
func FoldParagraphs(v string) string {
	var lines []string
	for l := range strings.SplitSeq(v, "\n") {
		l = strings.Join(strings.Fields(l), " ")
		if l != "" || (len(lines) > 0 && lines[len(lines)-1] != "") {
			lines = append(lines, l)
		}
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

// valid returns v and whether it is valid UTF-8 of 1 to maxRunes runes without
// prefill.Invisible characters other than line feeds.
func valid(v string, maxRunes int) (string, bool) {
	return v, utf8.ValidString(v) && v != "" && utf8.RuneCountInString(v) <= maxRunes &&
		!strings.ContainsFunc(v, func(r rune) bool { return r != '\n' && prefill.Invisible(r) })
}

// FitParagraphs normalizes v as Paragraphs does and, if longer than maxRunes, cuts it
// at the last line or sentence end, else word end, in the second half of what fits (else at the limit), with « … ».
func FitParagraphs(v string, maxRunes int) string {
	v = FoldParagraphs(v)
	if utf8.RuneCountInString(v) <= maxRunes {
		return v
	}
	rs := []rune(v)
	win := string(rs[:maxRunes]) // one rune past the cut, telling whether the cut ends a line, sentence or word
	cut := win[:len(win)-utf8.RuneLen(rs[maxRunes-1])]
	late := func(i int) bool { return i > 0 && utf8.RuneCountInString(win[:i]) > maxRunes/2 } // in the second half
	if i := max(strings.LastIndex(win, "\n"), strings.LastIndex(win, ". ")+1); late(i) {
		cut = win[:i]
	} else if i := strings.LastIndexAny(win, " \n"); late(i) {
		cut = win[:i]
	}
	return strings.TrimSpace(cut) + "…"
}

// KnownVenue is the first of known that reads as v, ignoring case, accents, spaces and
// punctuation (« la belle electrique » is « La Belle Électrique »), else v.
func KnownVenue(v string, known []string) string {
	if k := letters(v); k != "" {
		for _, n := range known {
			if letters(n) == k {
				return n
			}
		}
	}
	return v
}

// Weekdays and Months are their French abbreviations, from Sunday and January.
var (
	Weekdays = [...]string{"dim.", "lun.", "mar.", "mer.", "jeu.", "ven.", "sam."}
	Months   = [...]string{"janv.", "févr.", "mars", "avr.", "mai", "juin", "juil.", "août", "sept.", "oct.", "nov.", "déc."}
)

// FrDate formats a YYYY-MM-DD date as « jeu. 8 janv. ».
func FrDate(date string) string {
	d, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return date
	}
	return Weekdays[d.Weekday()] + " " + strconv.Itoa(d.Day()) + " " + Months[d.Month()-1]
}

// FrTime formats HH:MM as « 20 h » or « 20 h 30 », with no-break spaces.
func FrTime(hm string) string {
	t, err := time.Parse("15:04", hm)
	if err != nil {
		return hm
	}
	if t.Minute() == 0 {
		return fmt.Sprintf("%d h", t.Hour())
	}
	return fmt.Sprintf("%d h %02d", t.Hour(), t.Minute())
}
