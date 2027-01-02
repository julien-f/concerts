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
		"fixed|Corrected|2026-12-05|20:00|/e/fixed\n"
	env := newSyncEnv(t, map[string]string{"/l": listing,
		"/e/two":   eventPage("2026-11-30T20:00:00+01:00") + "<p>et aussi mercredi 2 décembre 2026 à 20 h</p>",
		"/e/other": eventPage("2026-12-13T20:00:00+01:00"),
		"/e/same":  eventPage("2026-12-04T20:00:00+01:00"),
		"/e/fixed": eventPage("2026-12-05T20:00:00+01:00"),
	})
	g := env.group("g", "l")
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
	// Those gone are not read again; the others are; listed again, the notice goes.
	env.site.pages["/l"] = listing
	sync()
	if got := env.notices(t, g); len(got) != 0 || env.site.events != 4 {
		t.Errorf("listed again: notices %v, %d pages read, want none and 4", got, env.site.events)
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
	}
	if !slices.Equal(read[maxChecks:maxChecks+2], []string{"/e/m5", "/e/m6"}) {
		t.Errorf("read %q: the second run must start with those the first left", read)
	}
}

// RPO's ids are a show's path, then the date, and its page lists the whole tour: a date replaced by another is
// that concert moved, one dropped while the tour goes on is gone.
func TestSyncTourDates(t *testing.T) {
	t.Parallel()
	show, err := os.ReadFile("../prefill/testdata/rpo-dates.html") // 29 January, 21 October 2027 in Grenoble
	if err != nil {
		t.Fatal(err)
	}
	card := func(show, artist, date string) string {
		return `<a class="uk-card" href="/spectacles/` + show + `"><img alt="` + artist + `"><h3 class="el-title">Grenoble</h3>` +
			`<div class="el-meta">Ven.<span>,</span> ` + date + `</div></a>`
	}
	lavilliers := func(date string) string { return card("1-lavilliers", "Lavilliers", date) }
	ninho := card("2-ninho", "Ninho", "12 Février 2027")
	dropped := card("1-lavilliers", "Lavilliers + Nova", "20 Mars 2027") // not on the page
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
