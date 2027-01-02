package agenda

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	neturl "net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"

	"concerts/internal/store"
)

// pipeParser reads a test listing: one « id|artist|date|time|page » line per event.
func pipeParser(page *neturl.URL, body []byte, _ string) ([]listed, []*neturl.URL, error) {
	var items []listed
	for line := range strings.Lines(strings.TrimSpace(string(body))) {
		f := strings.Split(strings.TrimSpace(line), "|")
		if len(f) != 5 {
			return nil, nil, fmt.Errorf("bad line %q", line)
		}
		u, err := page.Parse(f[4])
		if err != nil {
			return nil, nil, err
		}
		l := listed{id: f[0], date: f[2], time: f[3], page: u.String()}
		l.artist, l.full, l.notice = cleanTitle(f[1])
		items = append(items, l)
	}
	return items, nil, nil
}

// syncSite serves test listings and event pages, counting the requests to event pages.
type syncSite struct {
	mu       sync.Mutex
	pages    map[string]string   // host+path, else path → body
	status   map[string]int      // host+path → status served instead
	listings map[string]int      // requests per listing path
	events   int                 // requests to /e/…, found or not
	hosts    map[string]int      // requests per host
	before   func(*http.Request) // if set, called first, without the lock
}

func (s *syncSite) handle(w http.ResponseWriter, r *http.Request) {
	if s.before != nil {
		s.before(r)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	body, ok := s.pages[r.Host+r.URL.Path]
	if !ok {
		body, ok = s.pages[r.URL.Path]
	}
	s.hosts[r.Host]++
	if strings.HasPrefix(r.URL.Path, "/e/") {
		s.events++
	} else {
		s.listings[r.URL.Path]++
	}
	if code := s.status[r.Host+r.URL.Path]; code != 0 {
		w.WriteHeader(code)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html")
	_, _ = w.Write([]byte(body))
}

// eventPage is an event page prefill reads: JSON-LD with a start time.
func eventPage(start string) string {
	return `<html><head><script type="application/ld+json">{"@type":"MusicEvent","name":"x","startDate":"` + start + `"}</script></head></html>`
}

func syncVenue(key, listing string, details, promoter bool) Venue {
	return Venue{
		Key: key, Name: strings.ToUpper(key), Listings: []string{"https://www.example.com" + listing}, Format: "text/html",
		Site: []string{"www.example.com"}, MaxPages: 1, Details: details, Promoter: promoter, parse: pipeParser,
	}
}

type syncEnv struct {
	st     *store.Store
	db     string // the store's file, for what its API cannot set
	site   *syncSite
	now    *time.Time                                 // settable between runs
	client *http.Client                               // the sync's, its Transport replaceable before a run
	sleep  func(context.Context, time.Duration) error // the waits between requests; none by default
	sync   func(venues []Venue) (string, error)       // returns the logs
	run    func(ctx context.Context, venues []Venue) (string, error)
	group  func(name string, follows ...string) int64
}

func newSyncEnv(t *testing.T, pages map[string]string) *syncEnv {
	t.Helper()
	ctx := context.Background()
	clock := time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	db := filepath.Join(t.TempDir(), "c.db")
	st, err := store.Open(ctx, db, now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	site := &syncSite{pages: pages, status: map[string]int{}, listings: map[string]int{}, hosts: map[string]int{}}
	client := testSite(t, site.handle)
	e := &syncEnv{now: &clock, st: st, db: db, site: site, client: client, sleep: (&sleeps{}).sleep}
	e.run = func(ctx context.Context, venues []Venue) (string, error) {
		var logs bytes.Buffer
		err := Sync(ctx, st, client, venues, now, e.sleep, slog.New(slog.NewTextHandler(&logs, nil)))
		return logs.String(), err
	}
	e.sync = func(venues []Venue) (string, error) { return e.run(ctx, venues) }
	e.group = func(name string, follows ...string) int64 {
		g, err := st.CreateGroup(ctx, name, "secret-"+name)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range follows {
			if err := st.Follow(ctx, g.ID, v); err != nil {
				t.Fatal(err)
			}
		}
		return g.ID
	}
	return e
}

// concerts lists a group's concerts as « source:artist date time ».
func (e *syncEnv) concerts(t *testing.T, group int64) []string {
	t.Helper()
	cs, err := e.st.Concerts(context.Background(), group)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, c := range cs {
		out = append(out, strings.TrimSpace(c.Source+":"+c.Artist+" "+c.Date+" "+c.Time))
	}
	slices.Sort(out)
	return out
}

func TestSync(t *testing.T) {
	t.Parallel()
	env := newSyncEnv(t, map[string]string{
		"/hall": "h1|COMPLET • Les Hiboux|2026-12-01|20:00|/e/h1\n" +
			"h2|Nova|2026-11-17|20:00|/e/h2\n" + // yesterday
			"h3||2026-12-02|20:00|/e/h3\n", // no artist: invalid
		// The promoter lists the hall's concert too, and one of its own without time.
		"/promo": "p1|LES HIBOUX + Nova|2026-12-01||/e/p1\n" +
			"p2|Ventura|2026-12-05||/e/p2\n" +
			"p3|Lune|2026-12-06||/e/p3\n",
		"/e/p1":  eventPage("2026-12-01T20:00:00+01:00"),
		"/e/p2":  eventPage("2026-12-05T20:30:00+01:00"),
		"/e/p3":  eventPage("2026-12-07T21:00:00+01:00"), // another date: no time taken
		"/other": "o1|Ignored|2026-12-01|20:00|/e/o1\n",
	})
	g1 := env.group("g1", "hall", "promo")
	g2 := env.group("g2", "hall")
	venues := []Venue{
		syncVenue("hall", "/hall", false, false),
		syncVenue("promo", "/promo", true, true),
		syncVenue("other", "/other", false, false), // nobody follows it
	}

	logs, err := env.sync(venues)
	if err != nil {
		t.Fatalf("Sync: %v\n%s", err, logs)
	}
	want1 := []string{"hall:Les Hiboux 2026-12-01 20:00", "promo:Lune 2026-12-06", "promo:Ventura 2026-12-05 20:30"}
	if got := env.concerts(t, g1); !slices.Equal(got, want1) {
		t.Errorf("g1 = %q, want %q", got, want1)
	}
	if got := env.concerts(t, g2); !slices.Equal(got, want1[:1]) {
		t.Errorf("g2 = %q, want %q", got, want1[:1])
	}
	// The second group gets the event as read, sold out and with its time.
	if cs, err := env.st.ConcertsOn(context.Background(), g2, "2026-12-01"); err != nil || len(cs) != 1 ||
		cs[0].Artist != "Les Hiboux" || !cs[0].SoldOut || cs[0].Time != "20:00" {
		t.Errorf("g2's concert = %+v, %v", cs, err)
	}
	// p1 is the hall's concert: its page is read anyway (before the dedup), p2 and p3 too.
	if env.site.events != 3 || env.site.listings["/other"] != 0 || env.site.listings["/hall"] != 1 {
		t.Errorf("requests: %d event pages, listings %v", env.site.events, env.site.listings)
	}
	for _, leak := range []string{"https://", "/hall", "/e/", "Hiboux", "Ventura", "secret"} {
		if strings.Contains(logs, leak) {
			t.Errorf("logs hold %q:\n%s", leak, logs)
		}
	}
	for _, want := range []string{"venue=hall host=www.example.com", "past=1", "invalid=1", "event_pages=3", "duplicate=1"} {
		if !strings.Contains(logs, want) {
			t.Errorf("logs lack %q:\n%s", want, logs)
		}
	}

	// Event pages are read once ever, whatever the groups hold.
	env.group("g3", "promo")
	logs, err = env.sync(venues)
	if err != nil || env.site.events != 3 {
		t.Fatalf("second Sync: %v, %d event page requests in all, want 3\n%s", err, env.site.events, logs)
	}
	if got := env.concerts(t, g1); !slices.Equal(got, want1) {
		t.Errorf("g1 after the second run = %q, want %q", got, want1)
	}
}

// TestSyncGenreStable: a real listing read twice imports genres once, then updates nothing.
func TestSyncGenreStable(t *testing.T) {
	t.Parallel()
	body, err := os.ReadFile("testdata/belle-electrique-2.html")
	if err != nil {
		t.Fatal(err)
	}
	env := newSyncEnv(t, map[string]string{"/fr/programmation": string(body)})
	g := env.group("g", "belle-electrique")
	v := *venue(t, "belle-electrique")
	v.Site = append(v.Site[:0:0], "www.example.com")
	v.Listings, v.MaxPages = []string{"https://www.example.com/fr/programmation"}, 1
	for run, want := range []string{"inserted=3 updated=0", "inserted=0 updated=0"} {
		logs, err := env.sync([]Venue{v})
		if err != nil || !strings.Contains(logs, want) {
			t.Errorf("run %d: %v, logs lack %q:\n%s", run+1, err, want, logs)
		}
	}
	cs, err := env.st.Concerts(context.Background(), g)
	if err != nil || len(cs) != 3 || cs[1].Genre != "Techno, Soirées Electro" {
		t.Errorf("concerts = %+v, %v", cs, err)
	}
}

func TestSyncFailures(t *testing.T) {
	t.Parallel()
	env := newSyncEnv(t, map[string]string{
		"/ok":      "a|Les Hiboux|2026-12-01|20:00|/e/a\n",
		"/empty":   "",                               // no item: the parser broke
		"/undated": "c|Nova||20:00|/e/c\n",           // items, none dated: the date parser broke
		"/invalid": "d||2026-12-01|20:00|/e/d\n",     // upcoming items, none valid
		"/past":    "b|Nova|2026-11-01|20:00|/e/b\n", // only a past item: between seasons, not broken
	})
	g := env.group("g", "ok", "empty", "undated", "invalid", "past", "missing")
	logs, err := env.sync([]Venue{
		syncVenue("missing", "/missing", false, false), // 404
		syncVenue("empty", "/empty", false, false),
		syncVenue("undated", "/undated", false, false),
		syncVenue("invalid", "/invalid", false, false),
		syncVenue("past", "/past", false, false),
		syncVenue("ok", "/ok", false, false),
	})
	if err == nil || !strings.HasSuffix(err.Error(), ": missing, empty, undated, invalid") {
		t.Errorf("Sync = %v, want missing, empty, undated and invalid failed\n%s", err, logs)
	}
	if !strings.Contains(logs, `msg="data check"`) {
		t.Errorf("a failed venue skipped the data check:\n%s", logs)
	}
	if got := env.concerts(t, g); !slices.Equal(got, []string{"ok:Les Hiboux 2026-12-01 20:00"}) {
		t.Errorf("concerts = %q: the venue that worked is still applied", got)
	}
}

func TestSyncCap(t *testing.T) {
	t.Parallel()
	var listing strings.Builder
	for i := range maxEvents + 5 {
		fmt.Fprintf(&listing, "e%d|Artist %d|2027-01-%02d|20:00|/e/%d\n", i, i, i%28+1, i)
	}
	env := newSyncEnv(t, map[string]string{"/big": listing.String()})
	g := env.group("g", "big")
	if _, err := env.sync([]Venue{syncVenue("big", "/big", false, false)}); err != nil {
		t.Fatal(err)
	}
	if got := len(env.concerts(t, g)); got != maxEvents {
		t.Errorf("%d concerts, want %d", got, maxEvents)
	}
}

func TestSyncDetailBudget(t *testing.T) {
	t.Parallel()
	pages := map[string]string{}
	var listing strings.Builder
	for i := range maxDetails + 3 {
		fmt.Fprintf(&listing, "e%d|Artist %d|2027-01-%02d||/e/%d\n", i, i, i%28+1, i)
		pages[fmt.Sprintf("/e/%d", i)] = eventPage(fmt.Sprintf("2027-01-%02dT20:00:00+01:00", i%28+1))
	}
	pages["/l"] = listing.String()
	env := newSyncEnv(t, pages)
	env.group("g", "l")
	v := []Venue{syncVenue("l", "/l", true, false)}
	for run, want := range []int{maxDetails, maxDetails + 3, maxDetails + 3} {
		if _, err := env.sync(v); err != nil || env.site.events != want {
			t.Errorf("run %d: %v, %d event pages read in all, want %d", run+1, err, env.site.events, want)
		}
	}
}

// TestSyncMeasures: each venue and the run log their requests, failed ones included, the bytes
// read and the waits between requests.
func TestSyncMeasures(t *testing.T) {
	t.Parallel()
	listing := "e1|A|2027-01-01||/e/1\ne2|B|2027-01-02||/e/2\n"
	page := eventPage("2027-01-01T20:00:00+01:00")
	env := newSyncEnv(t, map[string]string{"/l": listing, "/e/1": page}) // /e/2: 404
	env.group("g", "l")
	logs, err := env.sync([]Venue{syncVenue("l", "/l", true, false)})
	if err != nil {
		t.Fatalf("Sync: %v\n%s", err, logs)
	}
	stats := fmt.Sprintf("requests=3 bytes=%d compressed=0 wait=6s", len(listing)+len(page)) // minDelay twice
	for _, want := range []string{"took=0s " + stats, "msg=\"sync done\" " + stats + " took=0s failed=0"} {
		if !strings.Contains(logs, want) {
			t.Errorf("logs lack %q:\n%s", want, logs)
		}
	}
}

// TestSyncCancelled: a cancel mid-run keeps what the venues read before it applied.
func TestSyncCancelled(t *testing.T) {
	t.Parallel()
	env := newSyncEnv(t, map[string]string{"/a": "a|A|2026-12-01|20:00|/e/a\n", "/b": "b|B|2026-12-02|20:00|/e/b\n"})
	g := env.group("g", "a", "b")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	env.site.before = func(r *http.Request) {
		if r.URL.Path == "/b" {
			cancel()
		}
	}
	logs, err := env.run(ctx, []Venue{syncVenue("a", "/a", false, false), syncVenue("b", "/b", false, false)})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Sync = %v, want context.Canceled\n%s", err, logs)
	}
	if got := env.concerts(t, g); !slices.Equal(got, []string{"a:A 2026-12-01 20:00"}) {
		t.Errorf("concerts = %q, want a's only", got)
	}
}

// TestSyncVenueTimeout: a venue that hangs fails alone once its deadline passes.
func TestSyncVenueTimeout(t *testing.T) {
	t.Parallel()
	env := newSyncEnv(t, map[string]string{"/slow": "s|S|2026-12-01|20:00|/e/s\n", "/b": "b|B|2026-12-02|20:00|/e/b\n"})
	g := env.group("g", "slow", "b")
	env.site.before = func(r *http.Request) {
		if r.URL.Path == "/slow" {
			<-r.Context().Done()
		}
	}
	slow := syncVenue("slow", "/slow", false, false)
	slow.timeout = time.Millisecond
	logs, err := env.sync([]Venue{slow, syncVenue("b", "/b", false, false)})
	if err == nil || !strings.Contains(err.Error(), "slow") {
		t.Errorf("Sync = %v, want slow failed\n%s", err, logs)
	}
	if got := env.concerts(t, g); !slices.Equal(got, []string{"b:B 2026-12-02 20:00"}) {
		t.Errorf("concerts = %q, want b's", got)
	}
}

// TestSyncPageFields: a listing with times still has its event pages read once, for the price and
// ticket link they give; the listing's own values win.
func TestSyncPageFields(t *testing.T) {
	t.Parallel()
	page, err := os.ReadFile("../prefill/testdata/belle-electrique-site.html") // 28.11.26 / 20h, 27–32 €, billetterie 747
	if err != nil {
		t.Fatal(err)
	}
	env := newSyncEnv(t, map[string]string{
		"/l":   "a|Les Hiboux|2026-11-28|20:00|/e/a\nb|Nova|2026-11-28|21:00|/e/b\n",
		"/e/a": string(page),
		"/e/b": string(page), // the same page, but the listing says 21:00: its time wins
	})
	g := env.group("g", "belle")
	v := syncVenue("belle", "/l", true, false)
	v.Site, v.Ticketing = []string{"www.la-belle-electrique.com"}, []string{"la-belle-electrique.com"}
	v.Listings = []string{"https://www.la-belle-electrique.com/l"}
	for run := range 2 {
		if logs, err := env.sync([]Venue{v}); err != nil || env.site.events != 2 {
			t.Fatalf("run %d: %v, %d event pages read in all, want 2\n%s", run+1, err, env.site.events, logs)
		}
		cs, err := env.st.Concerts(context.Background(), g)
		if err != nil || len(cs) != 2 {
			t.Fatalf("run %d: %d concerts, %v", run+1, len(cs), err)
		}
		// The billetterie is off this venue's site: the hop fails and the event page is the link.
		links := map[string]string{"Les Hiboux": "/e/a", "Nova": "/e/b"}
		for _, c := range cs {
			if c.Price != "27–32 €" || c.TicketURL != "https://www.la-belle-electrique.com"+links[c.Artist] {
				t.Errorf("run %d: %s: price %q, ticket %q", run+1, c.Artist, c.Price, c.TicketURL)
			}
		}
		if got := env.concerts(t, g); !slices.Equal(got, []string{"belle:Les Hiboux 2026-11-28 20:00", "belle:Nova 2026-11-28 21:00"}) {
			t.Errorf("run %d: concerts = %q", run+1, got)
		}
	}
}

// TestSyncShotgunLink: an event page naming its Shotgun event gives that link, kept unread and
// stored with the page's details; a page dated otherwise gives nothing.
func TestSyncShotgunLink(t *testing.T) {
	t.Parallel()
	page, err := os.ReadFile("../prefill/testdata/amperage.html") // 18 déc 2026, 5–10 €, shotgun.live/events/nova-test-8
	if err != nil {
		t.Fatal(err)
	}
	env := newSyncEnv(t, map[string]string{
		"/l":   "a|Nova Test #8|2026-12-18|23:00|/e/a\nb|Les Hiboux|2026-12-19|20:00|/e/b\n",
		"/e/a": string(page),
		"/e/b": string(page), // another date's page
	})
	g := env.group("g", "amperage")
	v := syncVenue("amperage", "/l", true, false)
	v.Site, v.Ticketing = []string{"www.amperage.fr"}, []string{"shotgun.live"}
	v.Listings = []string{"https://www.amperage.fr/l"}
	if logs, err := env.sync([]Venue{v}); err != nil || env.site.hosts["shotgun.live"] != 0 {
		t.Fatalf("Sync = %v, Shotgun requests %d\n%s", err, env.site.hosts["shotgun.live"], logs)
	}
	cs, err := env.st.Concerts(context.Background(), g)
	if err != nil || len(cs) != 2 {
		t.Fatalf("%d concerts, %v", len(cs), err)
	}
	want := map[string][2]string{
		"Nova Test #8": {"5–10 €", "https://shotgun.live/events/nova-test-8"},
		"Les Hiboux":   {"", "https://www.amperage.fr/e/b"},
	}
	for _, c := range cs {
		if got := [2]string{c.Price, c.TicketURL}; got != want[c.Artist] {
			t.Errorf("%s: price, ticket = %q, want %q", c.Artist, got, want[c.Artist])
		}
	}
	if d, err := env.st.EventDetail(context.Background(), "amperage", "a"); err != nil || d.TicketURL != "https://shotgun.live/events/nova-test-8" {
		t.Errorf("stored detail = %+v, %v", d, err)
	}
}

// rpoCard is a card of RPO's agenda, in Grenoble.
func rpoCard(show, artist, date string) string {
	return `<a class="uk-card" href="/spectacles/` + show + `"><img alt="` + artist + `"><h3 class="el-title">Grenoble</h3>` +
		`<div class="el-meta">Ven.<span>,</span> ` + date + `</div></a>`
}

// TestSyncTourPage: RPO's listing gives a town per date; the show's page, read once for its two
// dates, gives each its hall, time and price. A date L'ilyade already announces with a link to that
// page is the same concert.
func TestSyncTourPage(t *testing.T) {
	t.Parallel()
	page, err := os.ReadFile("../prefill/testdata/rpo.html") // 29 Janvier and 21 Octobre 2027 in Grenoble
	if err != nil {
		t.Fatal(err)
	}
	env := newSyncEnv(t, map[string]string{
		"/agenda": rpoCard("nova-test", "NOVA TEST", "29 Janvier 2027") + rpoCard("nova-test", "NOVA TEST", "21 Octobre 2027") +
			rpoCard("hiboux", "LES HIBOUX", "05 Mars 2027"),
		"/spectacles/nova-test": string(page),
		"/spectacles/hiboux":    strings.ReplaceAll(string(page), "21 Octobre", "05 Mars"),
	})
	g := env.group("g", "rpo", "lilyade")
	ctx := context.Background()
	if _, err := env.st.ApplyImports(ctx, g, "lilyade", []store.Event{{SourceID: "1", Concert: store.Concert{
		Artist: "60e Déferlante", Date: "2027-03-05", Venue: "L'ilyade", TicketURL: "https://www.rpo.net/spectacles/hiboux"}}}, "2026-11-18"); err != nil {
		t.Fatal(err)
	}
	v := *venue(t, "rpo")
	v.Listings = []string{"https://www.rpo.net/agenda"}
	if logs, err := env.sync([]Venue{v}); err != nil || env.site.listings["/spectacles/nova-test"] != 1 {
		t.Fatalf("Sync = %v, show page read %d times, want 1\n%s", err, env.site.listings["/spectacles/nova-test"], logs)
	}
	cs, err := env.st.Concerts(ctx, g)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range cs {
		got = append(got, strings.Join([]string{c.Artist, c.Date, c.Time, c.Venue, c.Address, c.Price, c.TicketURL}, "|"))
	}
	want := []string{
		"NOVA TEST|2027-01-29|20:00|Le Summum|Grenoble|À partir de 39 €|https://www.rpo.net/spectacles/nova-test",
		"60e Déferlante|2027-03-05||L'ilyade|||https://www.rpo.net/spectacles/hiboux",
		"NOVA TEST|2027-10-21|19:30|Palais des Sports|Grenoble||https://www.rpo.net/spectacles/nova-test",
	}
	if !slices.Equal(got, want) {
		t.Errorf("concerts:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// Kept: the next run reads no page and changes nothing.
	if logs, err := env.sync([]Venue{v}); err != nil || env.site.listings["/spectacles/nova-test"] != 1 || !strings.Contains(logs, "updated=0") {
		t.Errorf("second Sync = %v\n%s", err, logs)
	}
}

// TestSyncResaleLink: a sold-out event page's Reelax link, allowed by the real venue's Ticketing,
// is kept as the ticket link without a request, with the page's description; a page for another
// date gives neither.
func TestSyncResaleLink(t *testing.T) {
	t.Parallel()
	page, err := os.ReadFile("../prefill/testdata/belle-electrique-sold-out.html") // 09.12.26 / 20h
	if err != nil {
		t.Fatal(err)
	}
	env := newSyncEnv(t, map[string]string{
		"/l":   "a|Les Hiboux + Nova Test|2026-12-09|20:00|/e/a\nb|Les Hiboux|2026-12-10|20:00|/e/b\n",
		"/e/a": string(page),
		"/e/b": string(page), // another date's page
	})
	g := env.group("g", "belle-electrique")
	v := syncVenue("belle-electrique", "/l", true, false)
	i := slices.IndexFunc(Venues, func(v Venue) bool { return v.Key == "belle-electrique" })
	v.Site, v.Ticketing = Venues[i].Site, Venues[i].Ticketing
	v.Listings = []string{"https://www.la-belle-electrique.com/l"}
	const reelax = "https://reelax-tickets.com/e/n/les-hiboux-la-belle-electrique"
	if logs, err := env.sync([]Venue{v}); err != nil || env.site.hosts["reelax-tickets.com"] != 0 || env.site.events != 2 {
		t.Fatalf("Sync = %v, Reelax requests %d, event pages %d\n%s", err, env.site.hosts["reelax-tickets.com"], env.site.events, logs)
	}
	cs, err := env.st.Concerts(context.Background(), g)
	if err != nil || len(cs) != 2 {
		t.Fatalf("%d concerts, %v", len(cs), err)
	}
	for _, c := range cs {
		want := [2]bool{true, true} // the Reelax link, a description
		if c.Artist == "Les Hiboux" {
			want = [2]bool{false, false}
		}
		if got := [2]bool{c.TicketURL == reelax, c.Description != ""}; got != want {
			t.Errorf("%s: ticket %q, description %q", c.Artist, c.TicketURL, c.Description)
		}
	}
	if d, err := env.st.EventDetail(context.Background(), "belle-electrique", "a"); err != nil || d.TicketURL != reelax {
		t.Errorf("stored detail = %+v, %v", d, err)
	}
}

// TestSyncListen: an event page's listening links go to the artists they name, once read; a
// page for another date gives none.
func TestSyncListen(t *testing.T) {
	t.Parallel()
	page, err := os.ReadFile("../prefill/testdata/belle-electrique-listen.html") // 28.11.26 / 20h
	if err != nil {
		t.Fatal(err)
	}
	env := newSyncEnv(t, map[string]string{
		"/l":   "a|Nova Test live + Les Hiboux|2026-11-28|20:00|/e/a\nb|Nova Test live|2026-11-29|20:00|/e/b\n",
		"/e/a": string(page),
		"/e/b": string(page),
	})
	g := env.group("g", "belle")
	v := syncVenue("belle", "/l", true, false)
	v.Site, v.Ticketing = []string{"www.la-belle-electrique.com"}, []string{"la-belle-electrique.com"}
	v.Listings = []string{"https://www.la-belle-electrique.com/l"}
	want := map[string]string{
		"Nova Test live + Les Hiboux": "Nova Test live\thttps://www.youtube.com/@novatest\nLes Hiboux\thttps://www.youtube.com/@LesHibouxOfficiel",
		"Nova Test live":              "",
	}
	for run := range 2 { // the second from what the first kept
		if logs, err := env.sync([]Venue{v}); err != nil {
			t.Fatalf("run %d: %v\n%s", run+1, err, logs)
		}
		cs, err := env.st.Concerts(context.Background(), g)
		if err != nil || len(cs) != 2 {
			t.Fatalf("run %d: %d concerts, %v", run+1, len(cs), err)
		}
		for _, c := range cs {
			if c.Listen != want[c.Artist] {
				t.Errorf("run %d: %s: Listen = %q, want %q", run+1, c.Artist, c.Listen, want[c.Artist])
			}
		}
	}
}

// TestSyncRereadsMarkedPages: a page read before migration 0018 (read_at NULL) is read once
// more, for its links, keeping what it no longer gives.
func TestSyncRereadsMarkedPages(t *testing.T) {
	t.Parallel()
	page, err := os.ReadFile("../prefill/testdata/belle-electrique-listen.html") // 28.11.26 / 20h
	if err != nil {
		t.Fatal(err)
	}
	env := newSyncEnv(t, map[string]string{"/l": "a|Nova Test live + Les Hiboux|2026-11-28||/e/a\n", "/e/a": string(page)})
	g := env.group("g", "belle")
	v := syncVenue("belle", "/l", true, false)
	v.Site, v.Ticketing = []string{"www.la-belle-electrique.com"}, []string{"la-belle-electrique.com"}
	v.Listings = []string{"https://www.la-belle-electrique.com/l"}
	if err := env.st.PutEventDetail(context.Background(), "belle", "a", store.EventDetail{Date: "2026-11-28", Time: "19:30", Price: "9 €", Description: "Ancien texte."}, false); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", env.db)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec("UPDATE event_details SET read_at = NULL"); err != nil { // what migration 0018 does
		t.Fatal(err)
	}
	if logs, err := env.sync([]Venue{v}); err != nil || env.site.events != 1 {
		t.Fatalf("%v, %d event pages read, want 1\n%s", err, env.site.events, logs)
	}
	cs, err := env.st.Concerts(context.Background(), g)
	if err != nil || len(cs) != 1 || cs[0].Listen == "" {
		t.Fatalf("%+v, %v; want the page read again, with its links", cs, err)
	}
	// What the new read gives reaches the row in the same run, not the next one.
	if cs[0].Time != "20:00" || cs[0].Description == "Ancien texte." {
		t.Errorf("concert time %q, description %q; want the new read's", cs[0].Time, cs[0].Description)
	}
	// The page gives no price now: the one read before stays.
	if d, err := env.st.EventDetail(context.Background(), "belle", "a"); err != nil || d.Price != "9 €" || d.Listen == "" || d.ReadAt.IsZero() {
		t.Errorf("EventDetail = %+v, %v; want the old price kept, the links added, read", d, err)
	}
}

// TestSyncDetailDeadline: a venue whose deadline passes while reading event pages applies its
// listing without failing; the pages left wait for the next run.
func TestSyncDetailDeadline(t *testing.T) {
	t.Parallel()
	env := newSyncEnv(t, map[string]string{
		"/l":   "a|A|2026-12-01||/e/a\nb|B|2026-12-02||/e/b\n",
		"/e/a": eventPage("2026-12-01T20:00:00+01:00"),
		"/e/b": eventPage("2026-12-02T20:00:00+01:00"),
	})
	g := env.group("g", "l")
	// In memory and with real waits, in a bubble: its clock moves only while every goroutine waits.
	env.client.Transport = roundTripper(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		env.site.handle(w, r)
		resp := w.Result()
		resp.Request = r
		return resp, nil
	})
	env.sleep = Sleep
	v := syncVenue("l", "/l", true, false)
	v.timeout = minDelay * 3 / 2 // the wait before /e/a ends at 3 s, the one before /e/b would at 6 s
	synctest.Test(t, func(t *testing.T) {
		logs, err := env.sync([]Venue{v})
		if err != nil || !strings.Contains(logs, "event_pages_left=1") {
			t.Fatalf("Sync = %v, want no failure and one page left\n%s", err, logs)
		}
	})
	if got := env.concerts(t, g); !slices.Equal(got, []string{"l:A 2026-12-01 20:00", "l:B 2026-12-02"}) {
		t.Errorf("concerts = %q", got)
	}
}

// TestSyncDetailFailures: an event page without a date is read again next run, and the venue
// fails when none of its pages had one; a page gone (404) is not read again.
func TestSyncDetailFailures(t *testing.T) {
	t.Parallel()
	env := newSyncEnv(t, map[string]string{
		"/l":   "a|A|2026-12-01||/e/a\nb|B|2026-12-02||/e/b\n", // /e/b: 404
		"/e/a": "<html><p>Bientôt</p></html>",
	})
	g := env.group("g", "l")
	v := []Venue{syncVenue("l", "/l", true, false)}
	logs, err := env.sync(v)
	if err == nil || err.Error() != "venues failed: l" {
		t.Errorf("Sync = %v, want l failed: no event page had a date\n%s", err, logs)
	}
	if !strings.Contains(logs, "undated=1") {
		t.Errorf("logs lack undated=1:\n%s", logs)
	}
	if got := env.concerts(t, g); !slices.Equal(got, []string{"l:A 2026-12-01", "l:B 2026-12-02"}) {
		t.Errorf("concerts = %q", got)
	}
	env.site.mu.Lock()
	env.site.pages["/e/a"] = eventPage("2026-12-01T20:00:00+01:00")
	env.site.mu.Unlock()
	if logs, err := env.sync(v); err != nil || env.site.events != 3 {
		t.Errorf("second Sync: %v, %d event page requests in all, want 3 (a again, b gone)\n%s", err, env.site.events, logs)
	}
	if got := env.concerts(t, g); !slices.Equal(got, []string{"l:A 2026-12-01 20:00", "l:B 2026-12-02"}) {
		t.Errorf("concerts after the second run = %q", got)
	}
}

const (
	belleWWW     = "www.la-belle-electrique.com"
	belleTickets = "billetterie.la-belle-electrique.com"
)

// bellePage is a La Belle Électrique event page: date (« 28.11.26 »), 20 h, a price, and a
// share link to billetterie event id, which prefill rebuilds as belleHop(id).
func bellePage(date, price string, id int) string {
	return fmt.Sprintf(`<html><body><p class="date-xl">%s / 20h</p><p>%s</p>
<a href="https://%s/share/event/%d-A">Billetterie</a></body></html>`, date, price, belleTickets, id)
}

func belleHop(id int) string {
	return fmt.Sprintf("https://%s/agenda/%d-A?session=%d", belleTickets, id, id)
}

// ticketPage is a billetterie page: JSON-LD with a start, a 25 € offer on sale from 2026-11-25
// and a description.
func ticketPage(start string) string {
	return `<html><head><script type="application/ld+json">{"@type":"MusicEvent","name":"x","startDate":"` + start +
		`","description":"Une soirée.","offers":{"price":25,"priceCurrency":"EUR","validFrom":"2026-11-25T10:00"}}</script></head></html>`
}

// belleVenue is a venue on La Belle Électrique's hosts, its listing at /l.
func belleVenue() Venue {
	v := syncVenue("belle", "/l", true, false)
	v.Site, v.Ticketing = []string{belleWWW, belleTickets}, []string{"la-belle-electrique.com"}
	v.Listings = []string{"https://" + belleWWW + "/l"}
	return v
}

// TestSyncHop: an event page naming its billetterie is read with it, the billetterie winning;
// a hop failing for good keeps the page's result as read and the event page as the link (as
// prefill.Fetch does), one cut short keeps it to read again.
func TestSyncHop(t *testing.T) {
	t.Parallel()
	const agenda = belleTickets + "/agenda/1-A"
	pageOnly := "20:00 27 € https://" + belleWWW + "/e/a"
	for _, tc := range []struct {
		name   string
		ticket string // the billetterie page, "" for none
		status int    // served by the billetterie instead
		site   bool   // the billetterie is on the venue's site
		before bool   // a row read before the hop existed holds the billetterie link
		want   string // the concert's time, price and link
		unread bool   // the row is to read again
		busy   bool   // the venue fails as busy
	}{
		{"billetterie read", ticketPage("2026-11-28T20:30:00+01:00"), 0, true, false, "20:30 25 € " + belleHop(1), false, false},
		{"billetterie gone", "", http.StatusNotFound, true, false, pageOnly, false, false},
		{"billetterie gone, read before", "", http.StatusNotFound, true, true, pageOnly, false, false},
		{"another date", ticketPage("2026-12-05T20:30:00+01:00"), 0, true, false, pageOnly, false, false},
		{"billetterie failing", ticketPage("2026-11-28T20:30:00+01:00"), http.StatusInternalServerError, true, false, pageOnly, false, false},
		{"billetterie off the site", ticketPage("2026-11-28T20:30:00+01:00"), 0, false, false, pageOnly, false, false},
		{"billetterie busy", ticketPage("2026-11-28T20:30:00+01:00"), http.StatusServiceUnavailable, true, false, "20:00 27 € " + belleHop(1), true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			env := newSyncEnv(t, map[string]string{
				"/l":   "a|A|2026-11-28||/e/a\n",
				"/e/a": bellePage("28.11.26", "27 €", 1),
			})
			if tc.before {
				d := store.EventDetail{Date: "2026-11-28", Time: "20:00", TicketURL: belleHop(1)}
				if err := env.st.PutEventDetail(context.Background(), "belle", "a", d, true); err != nil {
					t.Fatal(err)
				}
			}
			if tc.ticket != "" {
				env.site.pages[agenda] = tc.ticket
			}
			env.site.status[agenda] = tc.status
			g := env.group("g", "belle")
			v := belleVenue()
			if !tc.site {
				v.Site = v.Site[:1]
			}
			logs, err := env.sync([]Venue{v})
			if (err != nil) != tc.busy || tc.busy && !strings.Contains(logs, "site busy") {
				t.Errorf("Sync = %v, want busy %v\n%s", err, tc.busy, logs)
			}
			cs, err := env.st.Concerts(context.Background(), g)
			if err != nil || len(cs) != 1 {
				t.Fatalf("%d concerts, %v", len(cs), err)
			}
			if got := cs[0].Time + " " + cs[0].Price + " " + cs[0].TicketURL; got != tc.want {
				t.Errorf("concert = %q, want %q", got, tc.want)
			}
			if hopped := !tc.unread && tc.want != pageOnly; hopped != (cs[0].Description == "Une soirée." && cs[0].OnSaleDate == "2026-11-25") {
				t.Errorf("description %q, on sale %q; want the billetterie's: %v", cs[0].Description, cs[0].OnSaleDate, hopped)
			}
			d, err := env.st.EventDetail(context.Background(), "belle", "a")
			if err != nil || d.ReadAt.IsZero() != tc.unread {
				t.Errorf("event detail = %+v, %v; want unread %v", d, err, tc.unread)
			}
			if hops := env.site.hosts[belleTickets]; hops != map[bool]int{true: 1, false: 0}[tc.site] {
				t.Errorf("%d billetterie requests", hops)
			}
		})
	}
}

// TestSyncHopBudget: a hop the budget cuts keeps the page's result to read again, and the next
// run reads the page and its billetterie.
func TestSyncHopBudget(t *testing.T) {
	t.Parallel()
	// One page without a billetterie, then pages with one, 2 units each: the budget ends between
	// the last page and its billetterie.
	n := maxDetails / 2
	listing := "e0|E0|2026-11-28||/e/0\n"
	pages := map[string]string{"/e/0": eventPage("2026-11-28T20:00:00+01:00")}
	for i := 1; i <= n; i++ {
		listing += fmt.Sprintf("e%d|E%d|2026-11-28||/e/%d\n", i, i, i)
		pages[fmt.Sprintf("/e/%d", i)] = bellePage("28.11.26", "27 €", i)
		pages[fmt.Sprintf("%s/agenda/%d-A", belleTickets, i)] = ticketPage("2026-11-28T20:30:00+01:00")
	}
	pages["/l"] = listing
	env := newSyncEnv(t, pages)
	env.group("g", "belle")
	v := []Venue{belleVenue()}
	logs, err := env.sync(v)
	if err != nil || env.site.events != n+1 || env.site.hosts[belleTickets] != n-1 || !strings.Contains(logs, "event_pages_left=1") {
		t.Fatalf("Sync = %v: %d event pages, %d billetterie pages; want %d and %d, one left\n%s",
			err, env.site.events, env.site.hosts[belleTickets], n+1, n-1, logs)
	}
	id := fmt.Sprintf("e%d", n)
	if d, err := env.st.EventDetail(context.Background(), "belle", id); err != nil || !d.ReadAt.IsZero() || d.Time != "20:00" {
		t.Fatalf("cut event detail = %+v, %v; want the page's, unread", d, err)
	}
	if _, err := env.sync(v); err != nil || env.site.events != n+2 || env.site.hosts[belleTickets] != n {
		t.Fatalf("second Sync = %v: %d event pages, %d billetterie pages in all; want %d and %d", err, env.site.events, env.site.hosts[belleTickets], n+2, n)
	}
	if d, err := env.st.EventDetail(context.Background(), "belle", id); err != nil || d.ReadAt.IsZero() || d.Time != "20:30" || d.TicketURL != belleHop(n) {
		t.Errorf("event detail after the second run = %+v, %v", d, err)
	}
}

// TestSyncPastOnSale: an on-sale date kept from an earlier read is dropped once past, as prefill
// drops one: it is no longer news.
func TestSyncPastOnSale(t *testing.T) {
	t.Parallel()
	env := newSyncEnv(t, map[string]string{"/l": "a|A|2026-12-01|20:00|/e/a\nb|B|2026-12-02|20:00|/e/b\n"})
	g := env.group("g", "l")
	ctx := context.Background()
	for id, d := range map[string]store.EventDetail{
		"a": {Date: "2026-12-01", OnSaleDate: "2026-11-17"}, // yesterday
		"b": {Date: "2026-12-02", OnSaleDate: "2026-11-18"}, // today
	} {
		if err := env.st.PutEventDetail(ctx, "l", id, d, false); err != nil {
			t.Fatal(err)
		}
	}
	if logs, err := env.sync([]Venue{syncVenue("l", "/l", true, false)}); err != nil {
		t.Fatalf("Sync: %v\n%s", err, logs)
	}
	cs, err := env.st.Concerts(ctx, g)
	if err != nil || len(cs) != 2 || cs[0].OnSaleDate != "" || cs[1].OnSaleDate != "2026-11-18" {
		t.Errorf("concerts = %+v, %v; want a's past on-sale date dropped, b's kept", cs, err)
	}
}

// TestSyncHopOtherDate:an event page for another date than the listing's is not followed to its
// billetterie: what the merge would take from the page (time, price) is not this event's.
func TestSyncHopOtherDate(t *testing.T) {
	t.Parallel()
	env := newSyncEnv(t, map[string]string{
		"/l":   "a|A|2026-11-28||/e/a\n",
		"/e/a": bellePage("29.11.26", "27 €", 1),
		// The listing's date, without a time or price the page would lend.
		belleTickets + "/agenda/1-A": `<html><head><script type="application/ld+json">{"@type":"MusicEvent","name":"x","startDate":"2026-11-28"}</script></head></html>`,
	})
	g := env.group("g", "belle")
	if logs, err := env.sync([]Venue{belleVenue()}); err != nil {
		t.Fatalf("Sync: %v\n%s", err, logs)
	}
	cs, err := env.st.Concerts(context.Background(), g)
	if err != nil || len(cs) != 1 || cs[0].Time != "" || cs[0].Price != "" {
		t.Errorf("concerts = %+v, %v; want neither the page's time nor its price", cs, err)
	}
	if n := env.site.hosts[belleTickets]; n != 0 {
		t.Errorf("%d billetterie requests, want none", n)
	}
}

// TestSyncHopListingLink:a ticket link the listing gives stays the import's when the event
// page's hop to it fails: the listing, read every run, would give it back the next run.
func TestSyncHopListingLink(t *testing.T) {
	t.Parallel()
	env := newSyncEnv(t, map[string]string{
		"/l":   "a|A|2026-11-28||/e/a\n",
		"/e/a": bellePage("28.11.26", "27 €", 1), // its billetterie: 404
	})
	g := env.group("g", "belle")
	v := belleVenue()
	v.parse = func(page *neturl.URL, body []byte, today string) ([]listed, []*neturl.URL, error) {
		items, next, err := pipeParser(page, body, today)
		for i := range items {
			items[i].ticket = belleHop(1)
		}
		return items, next, err
	}
	for run := range 2 {
		if logs, err := env.sync([]Venue{v}); err != nil {
			t.Fatalf("run %d: %v\n%s", run+1, err, logs)
		}
		cs, err := env.st.Concerts(context.Background(), g)
		if err != nil || len(cs) != 1 || cs[0].TicketURL != belleHop(1) {
			t.Errorf("run %d: concerts = %+v, %v; want the listing's link", run+1, cs, err)
		}
	}
}

// headerTimeout is the error of an http.Client timing out (ResponseHeaderTimeout, Timeout): it
// matches context.DeadlineExceeded, as net/http's own does, while the venue's time is not up.
type headerTimeout struct{}

func (headerTimeout) Error() string        { return "net/http: timeout awaiting response headers" }
func (headerTimeout) Is(target error) bool { return target == context.DeadlineExceeded }

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// TestSyncClientTimeout: a page or billetterie the client times out on fails like any other
// error, not as the venue's deadline: the pages after it are still read.
func TestSyncClientTimeout(t *testing.T) {
	t.Parallel()
	env := newSyncEnv(t, map[string]string{
		"/l": "a|A|2026-11-28||/e/a\nb|B|2026-11-28||/e/b\nc|C|2026-11-29||/e/c\n",
		// a's billetterie and b's page time out.
		"/e/a": bellePage("28.11.26", "27 €", 1),
		"/e/c": eventPage("2026-11-29T21:00:00+01:00"),
	})
	tr := env.client.Transport
	env.client.Transport = roundTripper(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == belleTickets || r.URL.Path == "/e/b" {
			return nil, headerTimeout{}
		}
		return tr.RoundTrip(r)
	})
	g := env.group("g", "belle")
	logs, err := env.sync([]Venue{belleVenue()})
	if err != nil || !strings.Contains(logs, "event_pages_left=0") {
		t.Fatalf("Sync = %v, want no failure and no page left\n%s", err, logs)
	}
	want := []string{"belle:A 2026-11-28 20:00", "belle:B 2026-11-28", "belle:C 2026-11-29 21:00"}
	if got := env.concerts(t, g); !slices.Equal(got, want) {
		t.Errorf("concerts = %q, want %q", got, want)
	}
	// a's hop failed for good, as a 500 would: read, the event page as the link.
	if d, err := env.st.EventDetail(context.Background(), "belle", "a"); err != nil || d.ReadAt.IsZero() || d.TicketURL != "" {
		t.Errorf("a's event detail = %+v, %v; want read, without the billetterie link", d, err)
	}
}

// TestSyncDescription: a description over the form's limit is kept cut, in event_details and on
// the concert; an import a member edited is left alone when its page gains one.
func TestSyncDescription(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("Une phrase de vingt-neuf car. ", 70)
	page := func(date, desc string) string {
		return `<html><head><script type="application/ld+json">{"@type":"MusicEvent","name":"x","startDate":"` + date + `T20:00:00+01:00","description":"` +
			desc + `"}</script></head></html>`
	}
	env := newSyncEnv(t, map[string]string{
		"/l":   "a|A|2026-12-01||/e/a\nb|B|2026-12-02||/e/b\n",
		"/e/a": page("2026-12-01", long),
		"/e/b": eventPage("2026-12-02T20:00:00+01:00"),
	})
	ctx := context.Background()
	g := env.group("g", "l")
	v := []Venue{syncVenue("l", "/l", true, false)}
	if logs, err := env.sync(v); err != nil {
		t.Fatalf("Sync: %v\n%s", err, logs)
	}
	want := strings.Repeat("Une phrase de vingt-neuf car. ", 65) + "Une phrase de vingt-neuf car.…"
	if d, err := env.st.EventDetail(ctx, "l", "a"); err != nil || d.Description != want {
		t.Errorf("event detail: %d runes, %v; want %d", utf8.RuneCountInString(d.Description), err, utf8.RuneCountInString(want))
	}
	cs, err := env.st.Concerts(ctx, g)
	if err != nil || len(cs) != 2 || cs[0].Description != want {
		t.Fatalf("concerts = %d, %v; want a's description cut", len(cs), err)
	}
	// b is edited by a member, then its page gains a description, read again.
	m, err := env.st.CreateMember(ctx, g, "Léa", 0)
	if err != nil {
		t.Fatal(err)
	}
	b := cs[1]
	b.Price = "10 €"
	if _, err := env.st.UpdateConcert(ctx, g, m.ID, b.ID, b, "2026-11-18"); err != nil {
		t.Fatal(err)
	}
	env.site.mu.Lock()
	env.site.pages["/e/b"] = page("2026-12-02", "Nouveau texte.")
	env.site.mu.Unlock()
	if err := env.st.PutEventDetail(ctx, "l", "b", store.EventDetail{Date: "2026-12-02", Time: "20:00"}, true); err != nil {
		t.Fatal(err)
	}
	logs, err := env.sync(v)
	if err != nil || !strings.Contains(logs, "kept=1") {
		t.Errorf("second Sync = %v, want b kept\n%s", err, logs)
	}
	if d, err := env.st.EventDetail(ctx, "l", "b"); err != nil || d.Description != "Nouveau texte." {
		t.Errorf("b's page not read again: %+v, %v", d, err)
	}
	if c, err := env.st.Concert(ctx, g, b.ID); err != nil || c.Description != "" || c.Price != "10 €" {
		t.Errorf("edited import = %+v, %v; want it unchanged", c, err)
	}
}

// TestSyncVenueAddress: a compiled address reaches the rows the import owns on the next run, and
// only once; a member's edit keeps the row's own, a genre-only edit does not.
func TestSyncVenueAddress(t *testing.T) {
	t.Parallel()
	env := newSyncEnv(t, map[string]string{"/l": "a|A|2026-12-01|20:00|/e/a\nb|B|2026-12-02|20:00|/e/b\nc|C|2026-12-03|20:00|/e/c\n"})
	ctx := context.Background()
	g := env.group("g", "l")
	v := syncVenue("l", "/l", false, false)
	if logs, err := env.sync([]Venue{v}); err != nil || !strings.Contains(logs, "inserted=3") {
		t.Fatalf("first Sync = %v\n%s", err, logs)
	}
	cs, err := env.st.Concerts(ctx, g)
	if err != nil || len(cs) != 3 || cs[0].Address != "" {
		t.Fatalf("concerts = %+v, %v; want 3 without address", cs, err)
	}
	m, err := env.st.CreateMember(ctx, g, "Léa", 0)
	if err != nil {
		t.Fatal(err)
	}
	b := cs[1]
	b.Address = "Chez Léa"
	if _, err := env.st.UpdateConcert(ctx, g, m.ID, b.ID, b, "2026-11-18"); err != nil {
		t.Fatal(err)
	}
	if _, err := env.st.SetGenre(ctx, g, m.ID, cs[2].ID, "Jazz"); err != nil {
		t.Fatal(err)
	}
	v.Address = "1 rue Exemple, 38000 Grenoble"
	for run, want := range []string{"updated=2 moved=0 duplicate=0 kept=1", "updated=0 moved=0 duplicate=0 kept=1"} {
		if logs, err := env.sync([]Venue{v}); err != nil || !strings.Contains(logs, want) {
			t.Errorf("run %d: %v, logs lack %q:\n%s", run+2, err, want, logs)
		}
	}
	cs, err = env.st.Concerts(ctx, g)
	if err != nil || len(cs) != 3 {
		t.Fatalf("concerts = %+v, %v", cs, err)
	}
	for i, want := range []string{v.Address, "Chez Léa", v.Address} {
		if cs[i].Address != want {
			t.Errorf("%s: address %q, want %q", cs[i].Artist, cs[i].Address, want)
		}
	}
	if cs[2].Genre != "Jazz" {
		t.Errorf("genre-only edit lost: %q", cs[2].Genre)
	}
}

// sources lists the sources' states as « key state kind failures ».
func (e *syncEnv) sources(t *testing.T) string {
	t.Helper()
	srcs, err := e.st.Sources(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, s := range srcs {
		out = append(out, strings.TrimSpace(fmt.Sprintf("%s %s %s %d", s.Key, s.State, s.Kind, s.Failures)))
	}
	return strings.Join(out, ", ")
}

// TestSyncSources: each venue read records its outcome, the kind of a failure by precedence, and
// the run marks itself ok, failed venues or not.
func TestSyncSources(t *testing.T) {
	t.Parallel()
	const undated = "<html><p>Bientôt</p></html>"
	tests := []struct {
		name     string
		listings []string
		pages    map[string]string
		want     string
	}{
		{"ok", []string{"/l"}, map[string]string{"/l": "a|A|2026-12-01|20:00|/e/a\n"}, "v ok  0"},
		{"down", []string{"/l"}, nil, "v failing down 1"},
		{"no dated item", []string{"/l"}, map[string]string{"/l": "a|A||20:00|/e/a\n"}, "v failing parser 1"},
		{"listing unparsed", []string{"/l"}, map[string]string{"/l": "a broken line\n"}, "v failing parser 1"},
		{"event pages undated", []string{"/l"}, map[string]string{"/l": "a|A|2026-12-01||/e/a\n", "/e/a": undated},
			"v failing event_pages 1"},
		{"a listing down, event pages undated", []string{"/l", "/gone"},
			map[string]string{"/l": "a|A|2026-12-01||/e/a\n", "/e/a": undated}, "v failing event_pages 1"},
		{"a listing unparsed, event pages undated", []string{"/l", "/bad"},
			map[string]string{"/l": "a|A|2026-12-01||/e/a\n", "/bad": "broken\n", "/e/a": undated}, "v failing parser 1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := newSyncEnv(t, tt.pages)
			env.group("g", "v")
			v := syncVenue("v", tt.listings[0], true, false)
			v.Listings = nil
			for _, l := range tt.listings {
				v.Listings = append(v.Listings, "https://www.example.com"+l)
			}
			v.MaxPages = len(tt.listings)
			logs, _ := env.sync([]Venue{v})
			if got := env.sources(t); got != "sync ok  0, "+tt.want {
				t.Errorf("sources = %q, want sync ok, %q\n%s", got, tt.want, logs)
			}
		})
	}
}

// TestSyncSourceTooManyPages: listing pages past MaxPages are the parser's fault, not the site's.
func TestSyncSourceTooManyPages(t *testing.T) {
	t.Parallel()
	env := newSyncEnv(t, map[string]string{"/l": "a|A|2026-12-01|20:00|/e/a\n", "/m": "b|B|2026-12-02|20:00|/e/b\n"})
	env.group("g", "v")
	v := syncVenue("v", "/l", false, false)
	v.Listings = append(v.Listings, "https://www.example.com/m")
	logs, _ := env.sync([]Venue{v})
	if !strings.Contains(logs, "more than 1 listing pages") {
		t.Errorf("logs lack the page cap:\n%s", logs)
	}
	if got := env.sources(t); got != "sync ok  0, v failing parser 1" {
		t.Errorf("sources = %q, want v failing parser", got)
	}
}

// TestSyncSourceRuns: a venue down two runs in a row, then back; another unfollowed while failing
// loses its source; every event page already read is no event pages failure.
func TestSyncSourceRuns(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := newSyncEnv(t, map[string]string{
		"/a": "a|A|2026-12-01||/e/a\n", "/e/a": eventPage("2026-12-01T20:00:00+01:00"),
		"/b": "b|B|2026-12-02|20:00|/e/b\n",
	})
	g := env.group("g", "a", "b")
	venues := []Venue{syncVenue("a", "/a", true, false), syncVenue("b", "/b", false, false)}
	env.site.status["www.example.com/b"] = http.StatusInternalServerError
	for run, want := range []string{"a ok  0, b failing down 1, sync ok  0", "a ok  0, b failing down 2, sync ok  0"} {
		if _, err := env.sync(venues); err == nil {
			t.Errorf("run %d: Sync = nil, want b failed", run+1)
		}
		if got := env.sources(t); got != want {
			t.Errorf("run %d: sources = %q, want %q", run+1, got, want)
		}
	}
	if env.site.events != 1 {
		t.Errorf("%d event page requests, want 1: a's page read once", env.site.events)
	}
	env.site.mu.Lock()
	delete(env.site.status, "www.example.com/b")
	env.site.mu.Unlock()
	if _, err := env.sync(venues); err != nil {
		t.Fatal(err)
	}
	if got := env.sources(t); got != "a ok  0, b ok  0, sync ok  0" {
		t.Errorf("recovered: sources = %q", got)
	}

	env.site.status["www.example.com/b"] = http.StatusInternalServerError
	if _, err := env.sync(venues); err == nil {
		t.Error("Sync = nil, want b failed")
	}
	if _, err := env.st.Unfollow(ctx, g, "b"); err != nil {
		t.Fatal(err)
	}
	if _, err := env.sync(venues); err != nil {
		t.Fatal(err)
	}
	if got := env.sources(t); got != "a ok  0, sync ok  0" {
		t.Errorf("b unfollowed: sources = %q", got)
	}
}

// TestSyncSourceCancelled: a run cancelled while it reads a venue, or just after, records the venues before, not itself.
func TestSyncSourceCancelled(t *testing.T) {
	t.Parallel()
	for _, read := range []bool{false, true} {
		env := newSyncEnv(t, map[string]string{"/a": "a|A|2026-12-01|20:00|/e/a\n", "/b": "b|B|2026-12-02|20:00|/e/b\n"})
		env.group("g", "a", "b")
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		b := syncVenue("b", "/b", false, false)
		b.parse = func(page *neturl.URL, body []byte, today string) ([]listed, []*neturl.URL, error) {
			cancel()
			return pipeParser(page, body, today)
		}
		if !read {
			env.site.before = func(r *http.Request) {
				if r.URL.Path == "/b" {
					cancel()
				}
			}
		}
		if _, err := env.run(ctx, []Venue{syncVenue("a", "/a", false, false), b}); !errors.Is(err, context.Canceled) {
			t.Errorf("listing read %v: Sync = %v, want context.Canceled", read, err)
		}
		if got := env.sources(t); got != "a ok  0" {
			t.Errorf("listing read %v: sources = %q, want a's only", read, got)
		}
	}
}
