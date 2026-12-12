package agenda

import (
	"bytes"
	"context"
	"log/slog"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"concerts/internal/store"
)

// TestGlued: the words of production descriptions (2026-12-07).
func TestGlued(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		desc, artist string
		want         bool
	}{
		{"Independent Music LiveUne soirée", "", true},
		{"LémanLéman sait instaurer un climat", "Léman", true},
		{"Aloïse SauvageAloïse Sauvage est", "Aloïse Sauvage", true},
		{"revient avec OurHome, son album", "Rodrigo y Gabriela", true}, // a false positive, accepted
		{"Paul McCoy et Bob McAnuff, Mary MacLeod", "", false},
		{"NeS, LeR et DOPPLeR", "", false},
		{"JeanJass revient", "JeanJass", false},
		{"Le duo jeanjass revient", "JEANJASS & Caballero", false},
		{"", "", false},
	} {
		if got := glued(tc.desc, tc.artist); got != tc.want {
			t.Errorf("glued(%q, %q) = %v, want %v", tc.desc, tc.artist, got, tc.want)
		}
	}
}

func TestCheck(t *testing.T) {
	t.Parallel()
	c := func(id int64, edit func(*store.Concert)) store.Concert {
		c := store.Concert{ID: id, Artist: "A" + strconv.FormatInt(id, 10), Date: "2026-12-01", Time: "20:00", Venue: "La Salle", Source: "v"}
		edit(&c)
		return c
	}
	type row = func(*store.Concert)
	const ticket = "https://billetterie.example/1"
	for _, tc := range []struct {
		name string
		rows []row
		want findings
	}{
		{"clean", []row{func(*store.Concert) {}, func(*store.Concert) {}}, findings{}},
		{"same ticket, day and time", []row{
			func(c *store.Concert) { c.TicketURL = ticket },
			func(c *store.Concert) { c.TicketURL = ticket },
			func(c *store.Concert) { c.TicketURL = "https://billetterie.example/2" },
		}, findings{"same_ticket": {1, 2}}},
		{"same ticket, another day or time", []row{
			func(c *store.Concert) { c.TicketURL = ticket },
			func(c *store.Concert) { c.TicketURL, c.Date = ticket, "2026-12-02" },
			func(c *store.Concert) { c.TicketURL, c.Time = ticket, "15:00" },
		}, findings{}},
		{"venue spellings", []row{
			func(c *store.Concert) { c.Venue = "La Belle Electrique" },
			func(c *store.Concert) { c.Venue = "La Belle Électrique" },
			func(c *store.Concert) { c.Venue = "La Belle Électrique" },
			func(c *store.Concert) { c.Venue = "Ilyade" },
			func(c *store.Concert) { c.Venue = "L'ilyade" },
		}, findings{"venue_spellings": {1, 2, 3}}},
		{"tracking", []row{
			func(c *store.Concert) { c.TicketURL = ticket + "?utm_source=x" },
			func(c *store.Concert) { c.Listen = "A\thttps://a.example/?fbclid=1" },
			func(c *store.Concert) { c.TicketURL = ticket + "?session=1" },
		}, findings{"tracking": {1, 2}}},
		{"glued, imported or by hand", []row{
			func(c *store.Concert) { c.Description = "LiveUne soirée" },
			func(c *store.Concert) { c.Description, c.Source = "LiveUne soirée", "" },
			func(c *store.Concert) { c.Description = "Live\nUne soirée" },
		}, findings{"glued": {1}, "glued_by_hand": {2}}},
	} {
		var cs []store.Concert
		for i, r := range tc.rows {
			cs = append(cs, c(int64(i+1), r))
		}
		if got := check(cs); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: check = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestSyncDataCheck: the sync logs one data check line, at WARN only for a finding to fix.
func TestSyncDataCheck(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const today = "2026-11-18"
	seed := func(t *testing.T, env *syncEnv, g int64, byHand []store.Concert, imported []store.Concert) []int64 {
		t.Helper()
		m, err := env.st.CreateMember(ctx, g, "Léa", 0)
		if err != nil {
			t.Fatal(err)
		}
		var ids []int64
		for _, c := range byHand {
			id, err := env.st.CreateConcert(ctx, g, m.ID, c, today)
			if err != nil {
				t.Fatal(err)
			}
			ids = append(ids, id)
		}
		var events []store.Event
		for i, c := range imported {
			events = append(events, store.Event{SourceID: "e" + strconv.Itoa(i), Concert: c})
		}
		if _, err := env.st.ApplyImports(ctx, g, "v", events, today); err != nil {
			t.Fatal(err)
		}
		return ids
	}
	concert := func(artist, venue, ticket, desc string) store.Concert {
		return store.Concert{Artist: artist, Date: "2026-12-01", Time: "20:00", Venue: venue, TicketURL: ticket, Description: desc}
	}

	t.Run("findings", func(t *testing.T) {
		t.Parallel()
		env := newSyncEnv(t, nil)
		g := env.group("g", "v", "w")
		ids := seed(t, env, g, []store.Concert{
			concert("Les Hiboux", "La Belle Electrique", "https://b.example/1?utm_source=x", ""),
			concert("Nova", "La Belle Électrique", "https://b.example/1?utm_source=x", ""),
		}, []store.Concert{concert("Faith", "Salle", "", "LiveUne soirée")})
		logs, err := env.sync(nil)
		if err != nil {
			t.Fatal(err)
		}
		pair := strconv.FormatInt(ids[0], 10) + "," + strconv.FormatInt(ids[1], 10)
		for _, want := range []string{`level=WARN msg="data check" same_ticket=2 same_ticket_ids=` + pair,
			"venue_spellings=2 venue_spellings_ids=" + pair, "tracking=2 tracking_ids=" + pair, "glued=1 glued_ids=3 ",
			"glued_by_hand=0 glued_by_hand_ids=\"\""} {
			if !strings.Contains(logs, want) {
				t.Errorf("logs lack %q:\n%s", want, logs)
			}
		}
		for _, leak := range []string{"Hiboux", "Belle", "b.example", "LiveUne", "Faith"} {
			if strings.Contains(logs, leak) {
				t.Errorf("logs hold %q:\n%s", leak, logs)
			}
		}
	})
	t.Run("glued by hand alone", func(t *testing.T) {
		t.Parallel()
		env := newSyncEnv(t, nil)
		g := env.group("g", "v", "w")
		ids := seed(t, env, g, []store.Concert{concert("A", "Salle", "", "LiveUne soirée")}, nil)
		logs, _ := env.sync(nil)
		if want := `level=INFO msg="data check" same_ticket=0`; !strings.Contains(logs, want) ||
			!strings.Contains(logs, "glued=0 glued_ids=\"\" glued_by_hand=1 glued_by_hand_ids="+strconv.FormatInt(ids[0], 10)) {
			t.Errorf("logs lack an INFO line with glued_by_hand=1:\n%s", logs)
		}
	})
	t.Run("clean group, past rows, no group", func(t *testing.T) {
		t.Parallel()
		zeros := `level=INFO msg="data check" same_ticket=0 same_ticket_ids="" venue_spellings=0 venue_spellings_ids="" ` +
			`tracking=0 tracking_ids="" glued=0 glued_ids="" glued_by_hand=0 glued_by_hand_ids=""`
		env := newSyncEnv(t, nil)
		if logs, _ := env.sync(nil); !strings.Contains(logs, zeros) {
			t.Errorf("no group: logs lack %q:\n%s", zeros, logs)
		}
		g := env.group("g", "v", "w")
		past := concert("A", "Salle", "", "LiveUne")
		past.Date = "2026-11-17"
		seed(t, env, g, []store.Concert{concert("A", "Salle", "", "Une soirée")}, nil)
		if _, err := env.st.ApplyImports(ctx, g, "w", []store.Event{{SourceID: "p", Concert: past}}, "2026-11-01"); err != nil {
			t.Fatal(err)
		}
		if logs, _ := env.sync(nil); !strings.Contains(logs, zeros) {
			t.Errorf("clean group: logs lack %q:\n%s", zeros, logs)
		}
	})
	t.Run("ids capped", func(t *testing.T) {
		t.Parallel()
		env := newSyncEnv(t, nil)
		g := env.group("g", "v", "w")
		var cs []store.Concert
		for i := range 11 {
			cs = append(cs, concert("A"+strconv.Itoa(i), "Salle", "", "LiveUne"))
		}
		seed(t, env, g, nil, cs)
		logs, _ := env.sync(nil)
		if !strings.Contains(logs, "glued=11 glued_ids=1,2,3,4,5,6,7,8,9,10 ") {
			t.Errorf("logs lack 11 glued with 10 ids:\n%s", logs)
		}
	})
}

// TestCheckDataSkipped: a cancelled sync checks nothing; a read error is logged.
func TestCheckDataSkipped(t *testing.T) {
	t.Parallel()
	now := func() time.Time { return time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC) }
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "c.db"), now)
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if checkData(ctx, st, "2026-11-18", log); logs.Len() != 0 {
		t.Errorf("cancelled: logs = %s", logs.String())
	}
	_ = st.Close()
	if checkData(context.Background(), st, "2026-11-18", log); !strings.Contains(logs.String(), `level=ERROR msg="data check failed"`) {
		t.Errorf("closed store: logs = %s", logs.String())
	}
}
