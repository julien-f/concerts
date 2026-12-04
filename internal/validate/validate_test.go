package validate

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"concerts/internal/store"
)

func TestConcert(t *testing.T) {
	t.Parallel()
	ok := store.Concert{Artist: "Zaz", Date: "2027-03-14", Venue: "La Source"}
	tests := []struct {
		name string
		in   store.Concert
		want store.Concert
		errs []string // failing fields
	}{
		{"minimal", ok, ok, nil},
		{"cleaned", store.Concert{Artist: "  Zaz \t live ", Date: "2027-03-14", Time: "9:05", Venue: " La  Source ",
			Address: "  ", TicketURL: " https://example.com/x ", Price: " 29 € ", Genre: " Jazz,  Soul ", Description: "Un\r\n\n\nDeux"},
			store.Concert{Artist: "Zaz live", Date: "2027-03-14", Time: "09:05", Venue: "La Source",
				TicketURL: "https://example.com/x", Price: "29 €", Genre: "Jazz, Soul", Description: "Un\n\nDeux"}, nil},
		{"ticket link without tracking", store.Concert{Artist: "Zaz", Date: "2027-03-14", Venue: "La Source",
			TicketURL: "https://t.example/a?session=863&fbclid=Iw&UTM_Source=x#top"},
			store.Concert{Artist: "Zaz", Date: "2027-03-14", Venue: "La Source", TicketURL: "https://t.example/a?session=863#top"}, nil},
		{"bare price in euros", store.Concert{Artist: "Zaz", Date: "2027-03-14", Venue: "La Source", Price: "12,50"},
			store.Concert{Artist: "Zaz", Date: "2027-03-14", Venue: "La Source", Price: "12,50 €"}, nil},
		{"invalid", store.Concert{Artist: " ", Date: "14/03/2027", Time: "25:00", Venue: strings.Repeat("a", 101),
			TicketURL: "javascript:alert(1)", OnSaleDate: "1999-12-31", Price: strings.Repeat("€", 31), Genre: strings.Repeat("é", 61)},
			store.Concert{Date: "14/03/2027", Time: "25:00", Venue: strings.Repeat("a", 101),
				TicketURL: "javascript:alert(1)", OnSaleDate: "1999-12-31", Price: strings.Repeat("€", 31), Genre: strings.Repeat("é", 61)},
			[]string{"artist", "date", "genre", "on_sale_date", "price", "ticket_url", "time", "venue"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, errs := Concert(tt.in)
			if got != tt.want {
				t.Errorf("Concert() = %+v, want %+v", got, tt.want)
			}
			if fields := slices.Sorted(maps.Keys(errs)); !slices.Equal(fields, tt.errs) {
				t.Errorf("errors on %v, want %v", fields, tt.errs)
			}
		})
	}
}

// TestLenient: a field Concert refuses is dropped alone, the rest kept; long text is cut.
func TestStripTracking(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"https://t.example/a": "https://t.example/a",
		"https://t.example/a?utm_source=ig&utm_medium=social": "https://t.example/a",
		"https://t.example/a?b=1&gclid=x&c=%20d":              "https://t.example/a?b=1&c=%20d",
		"https://t.example/a?fbclid=x#f":                      "https://t.example/a#f",
		"https://t.example/a?utm=1&clid=2":                    "https://t.example/a?utm=1&clid=2",
		"https://t.example/a#x?fbclid=y":                      "https://t.example/a#x?fbclid=y",
	} {
		if got := StripTracking(in); got != want {
			t.Errorf("StripTracking(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestKnownVenue(t *testing.T) {
	t.Parallel()
	known := []string{"La Belle Électrique", "L'ilyade", "La Belle electrique", "?"}
	for in, want := range map[string]string{
		"La Belle électrique": "La Belle Électrique", "la belle electrique": "La Belle Électrique",
		"L’Ilyade": "L'ilyade", "L Ilyade": "L'ilyade", "Austra Rocks": "Austra Rocks", "!": "!",
	} {
		if got := KnownVenue(in, known); got != want {
			t.Errorf("KnownVenue(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPrice(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"12": "12 €", "12.5": "12.5 €", "12,50": "12,50 €", "12 €": "12 €", "12€": "12€",
		"Gratuit": "Gratuit", "26–31 €": "26–31 €", "1234567": "1234567",
	} {
		if got := price(in); got != want {
			t.Errorf("price(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLenient(t *testing.T) {
	t.Parallel()
	full := store.Concert{Artist: "Zaz", Date: "2027-03-14", Time: "20:00", Venue: "La Source", Address: "1 rue X",
		TicketURL: "https://example.com/x", OnSaleDate: "2027-01-01", Price: "29 €", Genre: "Jazz", Description: "Un.",
		Listen: "Zaz\thttps://zaz.bandcamp.com", SoldOut: true}
	with := func(edit func(*store.Concert)) store.Concert {
		c := full
		edit(&c)
		return c
	}
	for _, tt := range []struct {
		name     string
		in, want store.Concert
	}{
		{"all valid", full, full},
		{"artist refused", with(func(c *store.Concert) { c.Artist = "Z\x07az" }), with(func(c *store.Concert) { c.Artist, c.Listen = "", "" })},
		{"artist too long: cut", with(func(c *store.Concert) { c.Artist = strings.Repeat("a", 120) }),
			with(func(c *store.Concert) { c.Artist, c.Listen = strings.Repeat("a", 99)+"…", "" })},
		{"venue too long: cut", with(func(c *store.Concert) { c.Venue = strings.Repeat("v ", 60) }),
			with(func(c *store.Concert) { c.Venue = strings.TrimSpace(strings.Repeat("v ", 50)) + "…" })},
		{"address too long: cut", with(func(c *store.Concert) { c.Address = strings.Repeat("a", 101) }),
			with(func(c *store.Concert) { c.Address = strings.Repeat("a", 99) + "…" })},
		{"genre too long: cut", with(func(c *store.Concert) { c.Genre = strings.Repeat("g", 61) }),
			with(func(c *store.Concert) { c.Genre = strings.Repeat("g", 59) + "…" })},
		{"description too long: cut", with(func(c *store.Concert) { c.Description = strings.Repeat("Un mot. ", 300) }),
			with(func(c *store.Concert) {
				c.Description = FitParagraphs(strings.Repeat("Un mot. ", 300), MaxDescriptionRunes)
			})},
		{"invalid date dropped, on-sale date kept", with(func(c *store.Concert) { c.Date = "2027-13-01" }),
			with(func(c *store.Concert) { c.Date = "" })},
		{"no date: on-sale date kept", with(func(c *store.Concert) { c.Date = "" }), with(func(c *store.Concert) { c.Date = "" })},
		{"time refused", with(func(c *store.Concert) { c.Time = "25:00" }), with(func(c *store.Concert) { c.Time = "" })},
		{"venue refused", with(func(c *store.Concert) { c.Venue = "\x07" }), with(func(c *store.Concert) { c.Venue = "" })},
		{"address refused", with(func(c *store.Concert) { c.Address = "1 \x07" }), with(func(c *store.Concert) { c.Address = "" })},
		{"ticket link refused", with(func(c *store.Concert) { c.TicketURL = "javascript:alert(1)" }), with(func(c *store.Concert) { c.TicketURL = "" })},
		{"on-sale date refused", with(func(c *store.Concert) { c.OnSaleDate = "1999-12-31" }), with(func(c *store.Concert) { c.OnSaleDate = "" })},
		{"on-sale date on the concert's kept", with(func(c *store.Concert) { c.OnSaleDate = c.Date }), with(func(c *store.Concert) { c.OnSaleDate = c.Date })},
		{"on-sale date after the concert dropped", with(func(c *store.Concert) { c.OnSaleDate = "2027-03-15" }), with(func(c *store.Concert) { c.OnSaleDate = "" })},
		{"price too long: dropped", with(func(c *store.Concert) { c.Price = strings.Repeat("€", 31) }), with(func(c *store.Concert) { c.Price = "" })},
		{"genre refused", with(func(c *store.Concert) { c.Genre = "J\x07azz" }), with(func(c *store.Concert) { c.Genre = "" })},
		{"description refused", with(func(c *store.Concert) { c.Description = "Un\x07." }), with(func(c *store.Concert) { c.Description = "" })},
		{"listening link refused", with(func(c *store.Concert) { c.Listen = "Zaz\tjavascript:alert(1)" }), with(func(c *store.Concert) { c.Listen = "" })},
		{"one listening link refused: the others kept", with(func(c *store.Concert) {
			c.Artist, c.Listen = "Zaz + Nova + Lune", "Zaz\thttps://zaz.bandcamp.com\nNova\tjavascript:alert(1)\nLune\thttps://lune.bandcamp.com"
		}), with(func(c *store.Concert) {
			c.Artist, c.Listen = "Zaz + Nova + Lune", "Zaz\thttps://zaz.bandcamp.com\nLune\thttps://lune.bandcamp.com"
		})},
	} {
		if got := Lenient(tt.in); got != tt.want {
			t.Errorf("%s: Lenient = %+v\nwant %+v", tt.name, got, tt.want)
		}
	}
}

// TestLenientKnowsEveryField: every field Concert can refuse is one Lenient drops; one it did
// not know would empty the whole concert.
func TestLenientKnowsEveryField(t *testing.T) {
	t.Parallel()
	for _, in := range []store.Concert{
		{Artist: "\x07", Date: "x", Time: "x", Venue: "\x07", Address: "\x07", TicketURL: "x", OnSaleDate: "x", Price: "\x07",
			Genre: "\x07", Description: "\x07"},
		{Artist: "Zaz", Listen: "Zaz\tx"},
	} {
		c, errs := Concert(in)
		lineup := Lineup(c.Artist)
		for name := range errs {
			if !drop(&c, name, lineup) {
				t.Errorf("Lenient does not know field %q", name)
			}
		}
	}
}

func TestParagraphs(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, in, want string
		ok             bool
	}{
		{"one line", "  Un   deux  ", "Un deux", true},
		{"CR LF and lone CR", "Un\r\nDeux\rTrois", "Un\nDeux Trois", true},
		{"blank lines folded", "\n\nUn\n \n\t\n\nDeux\n\n", "Un\n\nDeux", true},
		{"only spaces", " \n \r\n ", "", false},
		{"soft hyphen", "Ex\u00ademple", "Ex\u00ademple", false},
		{"control character", "Un\x07", "Un\x07", false},
		{"at the limit", strings.Repeat("é", 2000), strings.Repeat("é", 2000), true},
		{"over the limit", strings.Repeat("é", 2001), strings.Repeat("é", 2001), false},
		{"limit counts kept line feeds", strings.Repeat("a", 1000) + "\n\n" + strings.Repeat("b", 999),
			strings.Repeat("a", 1000) + "\n\n" + strings.Repeat("b", 999), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, ok := Paragraphs(tt.in, 2000)
			if got != tt.want || ok != tt.ok {
				t.Errorf("Paragraphs(%q) = %q, %v; want %q, %v", tt.in, got, ok, tt.want, tt.ok)
			}
		})
	}
}

// TestFitParagraphsCut: a long description is cut at a line or sentence end, else between words,
// either in the second half of what fits; else at the limit.
func TestFitParagraphsCut(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		in, want string
		max      int
	}{
		{strings.Repeat("motus ", 400), strings.Repeat("motus ", 332) + "motus…", 2000},                  // the cut falls inside a word
		{strings.Repeat("mot ", 600), strings.Repeat("mot ", 499) + "mot…", 2000},                        // the cut ends a word: kept
		{"aaaa bbbb\ncc", "aaaa bbbb…", 10},                                                              // ended by a line feed too
		{"Un. Deux trois quatre\nfin", "Un. Deux trois quatre…", 22},                                     // a whole line, not the sentence before it
		{"Concert\n" + strings.Repeat("mot ", 30), "Concert\n" + strings.Repeat("mot ", 7) + "mot…", 40}, // a line end too early: between words
		{"Concert\n" + strings.Repeat("x", 60), "Concert\n" + strings.Repeat("x", 31) + "…", 40},         // nothing in the second half: at the limit
		{strings.Repeat("a", 22) + "\n" + strings.Repeat("é ", 20), strings.Repeat("a", 22) + "…", 40},   // past half in runes, not in bytes
	} {
		if got := FitParagraphs(tt.in, tt.max); got != tt.want {
			tail := func(s string) string { r := []rune(s); return string(r[max(0, len(r)-8):]) }
			t.Errorf("FitParagraphs: %d runes ending %q, want %d ending %q", utf8.RuneCountInString(got), tail(got), utf8.RuneCountInString(tt.want), tail(tt.want))
		}
	}
}
