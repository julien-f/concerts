package agenda

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"concerts/internal/store"
)

// notices maps the artists of the group's concerts to their notice, those without one left out.
func (e *syncEnv) notices(t *testing.T, group int64) map[string]string {
	t.Helper()
	cs, err := e.st.Concerts(context.Background(), group)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, c := range cs {
		if c.VenueNotice != "" {
			out[c.Artist] = c.VenueNotice
		}
	}
	return out
}

// A wrong « plus annoncé » sends people away from a real concert: only an event missing from a listing read
// whole, whose own page is gone or gives other dates, gets it.
func TestSyncMissing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	stays := "s|Stays|2026-12-20|20:00|/e/s\n"
	listing := stays + "404|Page404|2026-12-01|20:00|/e/404\n" +
		"two|TwoDates|2026-12-02|20:00|/e/two\n" +
		"other|OtherDate|2026-12-03|20:00|/e/other\n" +
		"same|SameDate|2026-12-04|20:00|/e/same\n" +
		"fixed|Corrected|2026-12-05|20:00|/e/fixed\n" +
		"del|Deleted|2026-12-06|20:00|/e/del\n" +
		"today|Today|2026-11-18|20:00|/e/today\n" // a 404 too, but a site may drop the day's show
	env := newSyncEnv(t, map[string]string{"/l": listing,
		"/e/two":   eventPage("2026-11-30T20:00:00+01:00") + "<p>et aussi mercredi 2 décembre 2026 à 20 h</p>",
		"/e/other": eventPage("2026-12-13T20:00:00+01:00"),
		"/e/same":  eventPage("2026-12-04T20:00:00+01:00"),
		"/e/fixed": eventPage("2026-12-05T20:00:00+01:00"),
	})
	g, left := env.group("g", "l"), env.group("left", "l")
	m, err := env.st.CreateMember(ctx, g, "Léa", 0)
	if err != nil {
		t.Fatal(err)
	}
	v := []Venue{syncVenue("l", "/l", false, false)}
	sync := func() string {
		t.Helper()
		logs, err := env.sync(v)
		if err != nil {
			t.Fatalf("Sync: %v\n%s", err, logs)
		}
		return logs
	}
	sync()
	// A member's corrected date is not the one the page is read for.
	cs, err := env.st.ConcertsOn(ctx, g, "2026-12-05")
	if err != nil || len(cs) != 1 {
		t.Fatalf("Corrected: %d rows, %v", len(cs), err)
	}
	fixed := cs[0]
	fixed.Date = "2026-12-06"
	if _, err := env.st.UpdateConcert(ctx, g, m.ID, fixed.ID, fixed, "2026-11-18"); err != nil {
		t.Fatal(err)
	}

	// A group that no longer follows the venue: no sync would clear a notice on the rows it keeps.
	tom, err := env.st.CreateMember(ctx, left, "Tom", 0)
	if err != nil {
		t.Fatal(err)
	}
	kept, err := env.st.Concerts(ctx, left)
	if err != nil || len(kept) != 8 {
		t.Fatalf("the other group: %d rows, %v", len(kept), err)
	}
	for _, c := range kept {
		if err := env.st.SetStatus(ctx, left, c.ID, tom.ID, store.Going); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := env.st.Unfollow(ctx, left, "l"); err != nil {
		t.Fatal(err)
	}
	// Then the only group with Deleted live.
	if cs, err = env.st.ConcertsOn(ctx, g, "2026-12-06"); err != nil || len(cs) != 2 {
		t.Fatalf("Deleted: %d rows, %v", len(cs), err)
	}
	for _, c := range cs {
		if c.Artist == "Deleted" {
			if err := env.st.DeleteConcert(ctx, g, m.ID, c.ID); err != nil {
				t.Fatal(err)
			}
		}
	}

	// A listing in error, then one over the cap: nobody is missing.
	env.site.pages["/l"] = stays
	env.site.status["www.example.com/l"] = http.StatusInternalServerError
	if _, err := env.sync(v); err == nil {
		t.Fatal("listing in error: no error")
	}
	env.site.status["www.example.com/l"] = 0
	long := stays
	for i := range maxEvents {
		long += fmt.Sprintf("x%d||2026-12-20|20:00|/e/x\n", i) // no artist: none is imported
	}
	env.site.pages["/l"] = long
	sync()
	if got := env.notices(t, g); len(got) != 0 || env.site.events != 0 {
		t.Fatalf("after a partial listing: notices %v, %d pages read, want none", got, env.site.events)
	}

	env.site.pages["/l"] = stays
	logs := sync()
	want := map[string]string{"Page404": store.Gone, "OtherDate": store.Gone}
	if got := env.notices(t, g); !maps.Equal(got, want) || !strings.Contains(logs, "missing=4 checked=4 gone=2") {
		t.Errorf("notices %v, want %v\n%s", got, want, logs)
	}
	if got := env.notices(t, left); len(got) != 0 {
		t.Errorf("notices of the group that left: %v, want none", got)
	}
	// Those gone are not read again; the others are; listed again, the notice goes.
	env.site.pages["/l"] = listing
	sync()
	if got := env.notices(t, g); len(got) != 0 || env.site.events != 4 {
		t.Errorf("listed again: notices %v, %d pages read, want none and 4", got, env.site.events)
	}
	// Postponed to another date in one run: told on a row whose date no member changed, edited or not.
	if cs, err = env.st.ConcertsOn(ctx, g, "2026-12-04"); err != nil || len(cs) != 1 {
		t.Fatalf("SameDate: %d rows, %v", len(cs), err)
	}
	cs[0].Price = "10 €"
	if _, err := env.st.UpdateConcert(ctx, g, m.ID, cs[0].ID, cs[0], "2026-11-18"); err != nil {
		t.Fatal(err)
	}
	env.site.pages["/l"] = strings.NewReplacer("SameDate|2026-12-04", "REPORTÉ • SameDate|2026-12-14",
		"Corrected|2026-12-05", "REPORTÉ • Corrected|2026-12-15").Replace(listing)
	sync()
	if got, want := env.notices(t, g), map[string]string{"SameDate": store.Postponed}; !maps.Equal(got, want) {
		t.Errorf("postponed in one run: notices %v, want %v", got, want)
	}
}

// At most maxChecks pages per run, the least recently checked first, and none off the venue's site.
func TestSyncMissingTurns(t *testing.T) {
	t.Parallel()
	stays := "s|Stays|2026-12-20|20:00|/e/s\n"
	listing, pages := stays+"off|Off|2026-12-01|20:00|https://elsewhere.example/off\n", map[string]string{}
	for i := range maxChecks + 2 {
		listing += fmt.Sprintf("m%d|M%d|2026-12-0%d|20:00|/e/m%d\n", i, i, i+1, i)
		pages[fmt.Sprintf("/e/m%d", i)] = eventPage(fmt.Sprintf("2026-12-0%dT20:00:00+01:00", i+1))
	}
	pages["/l"] = listing
	env := newSyncEnv(t, pages)
	env.group("g", "l")
	var read []string
	env.site.before = func(r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/e/") {
			read = append(read, r.URL.Path)
		}
	}
	v := []Venue{syncVenue("l", "/l", false, false)}
	for run, want := range []int{0, maxChecks, 2 * maxChecks} {
		if logs, err := env.sync(v); err != nil || len(read) != want {
			t.Fatalf("run %d: %v, %d pages read in all, want %d\n%s", run+1, err, len(read), want, logs)
		}
		env.site.pages["/l"] = stays
		*env.now = env.now.Add(time.Hour)
	}
	if !slices.Equal(read[maxChecks:maxChecks+2], []string{"/e/m5", "/e/m6"}) {
		t.Errorf("read %q: the second run must start with those the first left", read)
	}

	// One answering 503 is the last request of its run, after the event pages, and counts as checked; the venue is not down.
	v[0].Details = true
	env.site.pages["/l"] += "n|New|2026-12-21||/e/n\n"
	env.site.pages["/e/n"] = eventPage("2026-12-21T19:30:00+01:00")
	env.site.status["www.example.com/e/m3"] = http.StatusServiceUnavailable
	for run, want := range [][]string{{"/e/n", "/e/s", "/e/m3"}, {"/e/m4", "/e/m0", "/e/m1", "/e/m2", "/e/m5"}} {
		read = nil
		if logs, err := env.sync(v); err != nil || !slices.Equal(read, want) {
			t.Errorf("busy page, run %d: %v, read %q, want %q\n%s", run+1, err, read, want, logs)
		}
		*env.now = env.now.Add(time.Hour)
	}
}

// RPO's ids are a show's path, then the date, and its page lists the whole tour: a date replaced by another is
// that concert moved, one dropped while the tour goes on is gone.
func TestSyncTourDates(t *testing.T) {
	t.Parallel()
	show, err := os.ReadFile("../prefill/testdata/rpo.html") // 29 January, 21 October 2027 in Grenoble
	if err != nil {
		t.Fatal(err)
	}
	lavilliers := func(date string) string { return rpoCard("1-lavilliers", "Lavilliers", date) }
	ninho := rpoCard("2-ninho", "Ninho", "12 Février 2027")
	dropped := rpoCard("1-lavilliers", "Lavilliers + Nova", "20 Mars 2027") // not on the page
	env := newSyncEnv(t, map[string]string{"/agenda": dropped + ninho + lavilliers("29 Janvier 2027") + lavilliers("20 Octobre 2027"),
		"/spectacles/1-lavilliers": string(show)})
	g := env.group("g", "rpo")
	v := *venue(t, "rpo")
	v.Site, v.Listings, v.Details = []string{"www.example.com"}, []string{"https://www.example.com/agenda"}, false
	for _, step := range []struct {
		listing string
		want    []string
		gone    map[string]string
	}{
		{"", []string{"rpo:Lavilliers + Nova 2027-03-20", "rpo:Lavilliers 2027-01-29", "rpo:Lavilliers 2027-10-20", "rpo:Ninho 2027-02-12"}, map[string]string{}},
		{dropped + ninho + lavilliers("29 Janvier 2027") + lavilliers("21 Octobre 2027"),
			[]string{"rpo:Lavilliers + Nova 2027-03-20", "rpo:Lavilliers 2027-01-29", "rpo:Lavilliers 2027-10-21", "rpo:Ninho 2027-02-12"}, map[string]string{}},
		// Off the agenda, but still on the show's page; Ninho's page is a 404.
		{lavilliers("29 Janvier 2027"),
			[]string{"rpo:Lavilliers + Nova 2027-03-20", "rpo:Lavilliers 2027-01-29", "rpo:Lavilliers 2027-10-21", "rpo:Ninho 2027-02-12"}, map[string]string{"Ninho": store.Gone, "Lavilliers + Nova": store.Gone}},
	} {
		if step.listing != "" {
			env.site.pages["/agenda"] = step.listing
		}
		logs, err := env.sync([]Venue{v})
		if err != nil {
			t.Fatalf("Sync: %v\n%s", err, logs)
		}
		if got := env.concerts(t, g); !slices.Equal(got, step.want) {
			t.Errorf("concerts %q, want %q\n%s", got, step.want, logs)
		}
		if got := env.notices(t, g); !maps.Equal(got, step.gone) {
			t.Errorf("notices %v, want %v", got, step.gone)
		}
	}
}

// A listing down to under half of its events is a broken parser until someone looked: told at once, no event
// called gone for it, then the new level after a week, without « rétabli ».
func TestSyncShrunk(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tt := range []struct {
		name string
		runs []int  // the listing's events, a run a day; -1: the site is down
		want string // the alerts told, a run each
	}{
		{"81 to 20, back", []int{81, 20, 20, 81}, "ok, shrunk, -, recovered"},
		{"81 to 60", []int{81, 60, 29, 30}, "ok, -, shrunk, recovered"},
		{"8 to 3", []int{8, 3}, "ok, -"},
		{"20 to 10", []int{20, 10}, "ok, -"},
		{"for good", []int{81, 20, 20, 20, 20, -1, 20, 20, 20, 20, 9}, "ok, shrunk, -, -, -, -, -, -, -, -, shrunk"},
		{"after an outage", []int{81, -1, -1, -1, -1, -1, -1, -1, -1, 20, 20, 81}, "ok, -, down, -, -, -, -, -, -, shrunk, -, recovered"},
		{"twice", []int{81, 20, 81, 81, 81, 81, 81, 81, 81, 20}, "ok, shrunk, recovered, -, -, -, -, -, -, shrunk"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := newSyncEnv(t, map[string]string{})
			env.group("g", "l")
			var got []string
			for _, n := range tt.runs {
				env.site.pages["/l"] = ""
				if n < 0 {
					delete(env.site.pages, "/l")
				}
				for i := range n {
					env.site.pages["/l"] += fmt.Sprintf("m%d|M%d|2026-12-%02d|20:00|/e/m%d\n", i, i, i%28+1, i)
				}
				before := env.site.events
				logs, _ := env.sync([]Venue{syncVenue("l", "/l", false, false)})
				as, err := env.st.PendingAlerts(ctx)
				if err != nil {
					t.Fatal(err)
				}
				told := "-"
				for _, a := range as {
					if told = a.Kind; a.State == "ok" {
						told = "recovered"
					}
					if err := env.st.MarkTold(ctx, a); err != nil {
						t.Fatal(err)
					}
				}
				if len(got) == 0 {
					told = "ok"
				}
				got = append(got, told)
				if told == store.SourceShrunk && env.site.events != before {
					t.Errorf("run %d: %d event pages read, want none\n%s", len(got), env.site.events-before, logs)
				}
				*env.now = env.now.AddDate(0, 0, 1)
			}
			if got := strings.Join(got, ", "); got != tt.want {
				t.Errorf("alerts %q, want %q", got, tt.want)
			}
		})
	}
}
