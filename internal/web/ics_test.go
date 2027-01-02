package web

import (
	"net/http"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"concerts/internal/store"
)

var stamp = time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)

// testBase is the site URL events link under.
const testBase = "https://sorties.example"

func TestICSGolden(t *testing.T) {
	t.Parallel()
	tests := map[string]store.Concert{
		// Winter time: 20:30 in Paris is 19:30 UTC.
		"timed.ics": {ID: 3, Token: "t3", Artist: "Zaz", Date: "2027-03-12", Time: "20:30", Venue: "L’Olympia", Address: "28 bd des Capucines; Paris",
			TicketURL: "https://tickets.example/zaz?a=1&b=2"},
		// No time: an all-day event whose exclusive end crosses the year.
		"allday.ics": {ID: 4, Token: "t4", Artist: "Les Négresses Vertes 🎸", Date: "2027-12-31", Venue: "Plein air"},
	}
	for name, c := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			want, err := os.ReadFile("testdata/" + name)
			if err != nil {
				t.Fatal(err)
			}
			if got := ics(7, testBase, c, stamp); got != string(want) {
				t.Fatalf("ics =\n%q\nwant\n%q", got, want)
			}
		})
	}
}

// TestICSWording: an event's SUMMARY and DESCRIPTION, plain or « Peut-être », never say « concert »:
// the group shares outings of every kind.
func TestICSWording(t *testing.T) {
	t.Parallel()
	c := store.Concert{ID: 3, Artist: "Rando du Vercors", Date: "2027-03-12", Venue: "Villard", TicketURL: "https://example.com"}
	for _, prefix := range []string{"", maybePrefix} {
		for _, l := range vevent(7, testBase, c, stamp, prefix, prefix != "") {
			if strings.HasPrefix(l, "SUMMARY:") || strings.HasPrefix(l, "DESCRIPTION:") {
				if concertWord.MatchString(l) {
					t.Errorf("%q says concert", l)
				}
			}
		}
	}
}

// TestICSNotice: calendars show no tag, so the title says it; a cancelled outing takes no time nor sells tickets.
func TestICSNotice(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		notice, going, interested string // the SUMMARY in the feed, by answer
		free, tickets             bool
	}{
		{store.Cancelled, "Annulé · Zaz", "Annulé · Zaz", true, false},
		{store.Postponed, "Reporté · Zaz", "Peut-être · Reporté · Zaz", false, true},
		{store.Gone, "Plus annoncé par la salle · Zaz", "Peut-être · Plus annoncé par la salle · Zaz", false, true},
	} {
		c := store.Concert{ID: 3, Token: "t3", Artist: "Zaz", Date: "2027-03-12", Venue: "V", TicketURL: "https://tickets.example/zaz", VenueNotice: tc.notice}
		u, err := url.Parse(googleAgenda(testBase, c))
		if err != nil {
			t.Fatal(err)
		}
		if got := u.Query().Get("text"); got != tc.going {
			t.Errorf("Google: title %q, want %q", got, tc.going)
		}
		for name, v := range map[string]struct{ body, title string }{
			"file":             {ics(7, testBase, c, stamp), tc.going},
			"feed":             {feed("g", 7, testBase, []store.FeedConcert{{Concert: c, Status: store.Going}}, stamp), tc.going},
			"feed, interested": {feed("g", 7, testBase, []store.FeedConcert{{Concert: c, Status: store.Interested}}, stamp), tc.interested},
		} {
			if !strings.Contains(v.body, "SUMMARY:"+v.title+"\r\n") ||
				strings.Contains(v.body, "TRANSP:TRANSPARENT") != (tc.free || name == "feed, interested") ||
				strings.Contains(v.body, "Billets") != tc.tickets {
				t.Errorf("%s, %s:\n%s", tc.notice, name, v.body)
			}
		}
	}
}

func TestICSSummerTime(t *testing.T) {
	t.Parallel()
	got := ics(1, testBase, store.Concert{ID: 1, Artist: "A", Date: "2027-07-04", Time: "21:00", Venue: "V"}, stamp)
	if !strings.Contains(got, "DTSTART:20270704T190000Z\r\nDTEND:20270704T220000Z\r\n") {
		t.Fatalf("summer time (UTC+2) not applied:\n%s", got)
	}
}

func TestICSEscapingAndFolding(t *testing.T) {
	t.Parallel()
	artist := `a\b;c,d` + "\nURL:https://evil.example\r\n" + strings.Repeat("é", 60) + "🎸"
	got := ics(1, testBase, store.Concert{ID: 1, Artist: artist, Date: "2027-01-01", Venue: "V"}, stamp)

	if !strings.HasSuffix(got, "END:VCALENDAR\r\n") || strings.Contains(strings.ReplaceAll(got, "\r\n", ""), "\n") {
		t.Fatalf("not CRLF throughout:\n%q", got)
	}
	var unfolded []string
	for _, l := range strings.Split(strings.TrimSuffix(got, "\r\n"), "\r\n") {
		if len(l) > 75 || !utf8.ValidString(l) {
			t.Errorf("line of %d octets or cut inside a rune: %q", len(l), l)
		}
		if strings.HasPrefix(l, "URL:https://evil") {
			t.Errorf("a field started a property line: %q", l)
		}
		if rest, ok := strings.CutPrefix(l, " "); ok {
			unfolded[len(unfolded)-1] += rest
		} else {
			unfolded = append(unfolded, l)
		}
	}
	want := `SUMMARY:a\\b\;c\,d\nURL:https://evil.example\n` + strings.Repeat("é", 60) + "🎸"
	found := false
	for _, l := range unfolded {
		found = found || l == want
	}
	if !found {
		t.Fatalf("unfolded lines lack %q:\n%q", want, unfolded)
	}
}

// TestICSFoldInvalidUTF8: stray continuation bytes must not stall folding (they once looped
// forever: go test's -timeout then reports the hang).
func TestICSFoldInvalidUTF8(t *testing.T) {
	t.Parallel()
	got := icsFold("DESCRIPTION:" + strings.Repeat("\x80", 200))
	for _, l := range strings.Split(strings.TrimSuffix(got, "\r\n"), "\r\n") {
		if len(l) > 75 {
			t.Errorf("line of %d octets", len(l))
		}
	}
}

func TestAgendaRoute(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	b.postRedirect(t, g+"/concerts", concertValues("Zaz", "2026-07-01", "20:30", "Olympia", "https://tickets.example/z", ""))
	b.postRedirect(t, g+"/concerts", validConcert())
	b.postRedirect(t, g+"/concerts/2/delete", nil)

	c := ts.concertURL(t, secret, 1)
	_, page := b.follow(t, g+"/concerts/1")
	assertContains(t, page, `href="`+c+`/agenda.ics"><svg class="icon" aria-hidden="true"><use href="#i-calendar"/></svg>Agenda de l'iPhone, Outlook…`)

	// Public, like the card: it shows nothing more.
	resp, body := ts.browser(t).get(t, c+"/agenda.ics")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	for k, want := range map[string]string{
		"Content-Type":        "text/calendar; charset=utf-8",
		"Content-Disposition": `attachment; filename="concert.ics"`,
		"Cache-Control":       "private, no-store",
	} {
		if got := resp.Header.Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	unfolded := strings.ReplaceAll(body, "\r\n ", "")
	assertContains(t, unfolded, "SUMMARY:Zaz", "DTSTART:20260701T183000Z", "URL:http://example.test"+c+"\r\n",
		"Sur le site : http://example.test"+c+`\nBillets : https://tickets.example/z`)
	if strings.Contains(body, secret) || strings.Contains(body, "/g/") {
		t.Errorf("the calendar holds the group link:\n%s", body)
	}

	for _, path := range []string{ts.concertURL(t, secret, 2) + "/agenda.ics", "/c/unknown/agenda.ics"} {
		if resp, _ := b.get(t, path); resp.StatusCode != http.StatusNotFound {
			t.Errorf("GET %s: status = %d, want 404", path, resp.StatusCode)
		}
	}
}

// TestGoogleAgenda: Google's form gets the times the .ics writes, so the two agree.
func TestGoogleAgenda(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		c    store.Concert
		want url.Values
	}{
		// timed.ics's concert: DTSTART:20270312T193000Z, DTEND:20270312T223000Z.
		{"winter", store.Concert{Token: "t3", Artist: "Zaz", Date: "2027-03-12", Time: "20:30", Venue: "L’Olympia", Address: "28 bd des Capucines; Paris",
			TicketURL: "https://tickets.example/zaz?a=1&b=2"},
			url.Values{"action": {"TEMPLATE"}, "text": {"Zaz"}, "dates": {"20270312T193000Z/20270312T223000Z"},
				"location": {"L’Olympia, 28 bd des Capucines; Paris"}, "details": {"Sur le site : https://sorties.example/c/t3\nBillets : https://tickets.example/zaz?a=1&b=2"}}},
		// allday.ics's: DTSTART;VALUE=DATE:20271231, DTEND;VALUE=DATE:20280101; no ticket link, only the page.
		{"all day", store.Concert{Token: "t4", Artist: "Les Négresses Vertes 🎸", Date: "2027-12-31", Venue: "Plein air"},
			url.Values{"action": {"TEMPLATE"}, "text": {"Les Négresses Vertes 🎸"}, "dates": {"20271231/20280101"}, "location": {"Plein air"},
				"details": {"Sur le site : https://sorties.example/c/t4"}}},
		// As TestICSSummerTime: UTC+2.
		{"summer", store.Concert{Token: "t1", Artist: "A & B", Date: "2027-07-04", Time: "21:00", Venue: "V"},
			url.Values{"action": {"TEMPLATE"}, "text": {"A & B"}, "dates": {"20270704T190000Z/20270704T220000Z"}, "location": {"V"},
				"details": {"Sur le site : https://sorties.example/c/t1"}}},
		// 00:30 in Paris is the day before in UTC.
		{"near midnight", store.Concert{Token: "t2", Artist: "Nuit", Date: "2027-01-02", Time: "00:30", Venue: "V"},
			url.Values{"action": {"TEMPLATE"}, "text": {"Nuit"}, "dates": {"20270101T233000Z/20270102T023000Z"}, "location": {"V"},
				"details": {"Sur le site : https://sorties.example/c/t2"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			u, err := url.Parse(googleAgenda(testBase, tc.c))
			if err != nil {
				t.Fatal(err)
			}
			if got := u.Scheme + "://" + u.Host + u.Path; got != "https://calendar.google.com/calendar/render" {
				t.Errorf("URL = %s", got)
			}
			if got := u.Query(); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("query = %v, want %v", got, tc.want)
			}
			// The same times as the .ics.
			start, end, _ := strings.Cut(u.Query().Get("dates"), "/")
			ics := ics(1, testBase, tc.c, stamp)
			if !strings.Contains(ics, ":"+start+"\r\n") || !strings.Contains(ics, ":"+end+"\r\n") {
				t.Errorf("dates %s/%s differ from the .ics:\n%s", start, end, ics)
			}
		})
	}
}

// TestConcertAgendaLinks: the member page and the public card offer Google's form and the .ics; the member page
// also the feed, and once I have one, a hint that my answered concerts are already in it.
func TestConcertAgendaLinks(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	tom := ts.browser(t)
	tom.join(t, secret, "Tom")
	lea.postRedirect(t, g+"/concerts", concertValues("Zaz", "2026-07-01", "20:30", "Olympia", "", ""))
	lea.postRedirect(t, g+"/concerts", concertValues("Passé", "2026-06-02", "", "V", "", ""))
	lea.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {"interested"}, "back": {"list"}})
	ts.feedToken(t, secret, "Léa")
	ts.clock.Advance(3 * 24 * time.Hour) // concert 2 is past: its links stay

	google := `href="https://calendar.google.com/calendar/render?action=TEMPLATE&amp;dates=`
	hint := "<p class=\"hint\">Tes sorties «\u202fJ'y vais\u202f» et «\u202fÇa m'intéresse\u202f» sont déjà dans ton agenda abonné.</p>"
	feedLink := `<a href="` + g + `/settings#agenda">Toutes mes sorties dans mon agenda</a>`
	for _, tc := range []struct {
		name string
		b    *browser
		id   int64
		want []string
		lack []string
	}{
		{"answered, with a feed", lea, 1, []string{google, hint, feedLink, "/agenda.ics"}, nil},
		{"not answered, with a feed", lea, 2, []string{google, hint, feedLink, "/agenda.ics"}, nil},
		{"another member, without a feed", tom, 1, []string{google, feedLink}, []string{"agenda abonné"}},
		{"public card", ts.browser(t), 1, []string{google, "/agenda.ics", "<svg class=\"icon\" aria-hidden=\"true\"><use href=\"#i-external\"/></svg></a>"},
			[]string{"agenda abonné", "/settings#agenda", "Tous mes concerts"}},
		{"public card, past", ts.browser(t), 2, []string{google, "/agenda.ics"}, []string{"Tous mes concerts"}},
	} {
		_, body := tc.b.get(t, ts.concertURL(t, secret, tc.id))
		_, row, _ := strings.Cut(body, "<dt>Agenda</dt>")
		row, _, _ = strings.Cut(row, "</dd>")
		for _, w := range tc.want {
			if !strings.Contains(row, w) {
				t.Errorf("%s: the Agenda row lacks %q:\n%s", tc.name, w, row)
			}
		}
		for _, w := range tc.lack {
			if strings.Contains(row, w) {
				t.Errorf("%s: the Agenda row has %q:\n%s", tc.name, w, row)
			}
		}
	}
}
