package store

import (
	"context"
	"testing"
)

func noticed(id, artist, date, notice string) Event {
	e := ev(id, artist, date)
	e.VenueNotice = notice
	return e
}

// wantNotice checks the notice of the group's row for source "src"'s event id, and returns the row.
func wantNotice(t *testing.T, s *Store, g int64, id, want string) Concert {
	t.Helper()
	c, err := s.Concert(context.Background(), g, importedID(t, s, g, "src", id))
	if err != nil || c.VenueNotice != want {
		t.Errorf("%s: notice %q, %v, want %q", id, c.VenueNotice, err, want)
	}
	return c
}

// A wrong notice sends people away from a real concert: what sets one, on which rows, and what clears it.
func TestImportNotices(t *testing.T) {
	t.Parallel()
	s := openTest(t)
	g := mustGroup(t, s, "g", "s")
	m := mustMember(t, s, g.ID, "Léa").ID
	sync := func(events ...Event) ImportCounts { return mustApply(t, s, g.ID, "src", testToday, events...) }
	row := func(id string) int64 { return importedID(t, s, g.ID, "src", id) }

	sync(ev("owned", "A", later), ev("edited", "B", later), ev("redated", "C", later), ev("deleted", "D", later))
	mustUpdate(t, s, g.ID, m, row("edited"), Concert{Artist: "Mine", Date: later, Venue: "W"})
	mustUpdate(t, s, g.ID, m, row("redated"), Concert{Artist: "C", Date: "2026-07-03", Venue: "V"})
	if err := s.DeleteConcert(context.Background(), g.ID, m, row("deleted")); err != nil {
		t.Fatal(err)
	}

	cancelled := []Event{noticed("owned", "A", later, Cancelled), noticed("edited", "B", later, Cancelled),
		noticed("redated", "C", later, Cancelled), noticed("deleted", "D", later, Cancelled), noticed("first", "E", later, Cancelled)}
	if n, want := sync(cancelled...), (ImportCounts{Noticed: 2, Kept: 3, Cancelled: 1}); n != want {
		t.Errorf("cancelled: %+v, want %+v", n, want)
	}
	wantNotice(t, s, g.ID, "owned", Cancelled)
	if c := wantNotice(t, s, g.ID, "edited", Cancelled); c.Artist != "Mine" || c.Venue != "W" {
		t.Errorf("edited row's fields: %+v, want the member's", c)
	}
	wantNotice(t, s, g.ID, "redated", "")
	wantNotice(t, s, g.ID, "deleted", "")
	if row("first") != 0 {
		t.Error("an event first listed cancelled was inserted")
	}
	if n := sync(cancelled...); n.Noticed != 0 {
		t.Errorf("same notices again: %+v, want none changed", n)
	}

	sync() // delisted: still cancelled
	wantNotice(t, s, g.ID, "owned", Cancelled)
	if n := sync(ev("edited", "B", "2026-08-15")); n.Noticed != 0 { // moved: nothing takes place at the row's date
		t.Errorf("an edited row, listed again at another date: %+v, want its notice kept", n)
	}
	if n := sync(ev("owned", "A", later), ev("edited", "B", later)); n.Noticed != 2 {
		t.Errorf("listed again: %+v, want 2 cleared", n)
	}
	wantNotice(t, s, g.ID, "owned", "")
	wantNotice(t, s, g.ID, "edited", "")

	// A date the member left as the venue gave it: postponed to another in one run, then cancelled there.
	listed := func(date string) {
		t.Helper()
		if err := s.PutEventPages(context.Background(), "src", []EventPage{{"edited", date, "/b"}, {"redated", date, "/c"}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, notice := range []string{Postponed, Cancelled} {
		listed(map[string]string{Postponed: later, Cancelled: "2026-08-20"}[notice]) // the run before
		sync(noticed("edited", "B", "2026-08-20", notice), noticed("redated", "C", "2026-08-20", notice))
		wantNotice(t, s, g.ID, "edited", notice)
		wantNotice(t, s, g.ID, "redated", "")
	}

	// Postponed: without a new date, then with one; in one run with its new date, rescheduled at once.
	if sync(noticed("owned", "A", later, Postponed)); wantNotice(t, s, g.ID, "owned", Postponed).Rescheduled {
		t.Error("postponed at its old date: rescheduled")
	}
	if sync(noticed("owned", "A", "2026-08-01", Postponed)); !wantNotice(t, s, g.ID, "owned", Postponed).Rescheduled {
		t.Error("postponed, then dated otherwise: not rescheduled")
	}
	sync(ev("owned", "A", later))
	if sync(noticed("owned", "A", "2026-08-01", Postponed)); !wantNotice(t, s, g.ID, "owned", Postponed).Rescheduled {
		t.Error("postponed to another date in one run: not rescheduled")
	}
	sync(noticed("new", "F", later, Postponed))
	wantNotice(t, s, g.ID, "new", Postponed)

	// Moved to another hall the same day, the first one saying so: no duplicate there; one a member deleted still is.
	sync(ev("t1", "P", later), ev("t2", "Q", later), ev("t3", "R", later), ev("t4", "S", later))
	sync(noticed("t1", "P", later, Cancelled), noticed("t3", "R", later, Postponed), noticed("t4", "S", later, Cancelled))
	if n, err := s.EventChecked(context.Background(), "src", EventPage{SourceID: "t2", Date: later}, true, testToday); err != nil || n != 1 {
		t.Fatalf("gone: %d, %v", n, err)
	}
	if err := s.DeleteConcert(context.Background(), g.ID, m, row("t4")); err != nil {
		t.Fatal(err)
	}
	got := mustApply(t, s, g.ID, "other", testToday, ev("1", "P", later), ev("2", "Q", later), ev("3", "R", later), ev("4", "S", later))
	if want := (ImportCounts{Inserted: 2, Duplicate: 2}); got != want {
		t.Errorf("at the other hall: %+v, want %+v", got, want)
	}
}

// An event back under another id keeps its row, so its answers; any doubt leaves both alone.
func TestRenameImports(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tour := func(date string) Event {
		e := ev("12-tour "+date, "Lavilliers", date)
		e.Show = "12-tour"
		return e
	}
	for _, tt := range []struct {
		name          string
		before, after []Event
		delete        bool // a member deleted the first row
		edit          bool // a member gave it a price, before
		want          int
		date          string // the first row's, after the sync
		rows          int    // live ones
	}{
		{"a new slug", []Event{ev("a", "A", later), ev("b", "B", later)}, []Event{ev("a-2", "A + C", later), ev("b", "B", later)}, false, false, 1, later, 2},
		{"a deleted row stays so", []Event{ev("a", "A", later)}, []Event{ev("a-2", "A", later)}, true, false, 1, later, 0},
		{"another day is another concert", []Event{ev("a", "A", later)}, []Event{ev("a-2", "A", "2026-07-02")}, false, false, 0, later, 2},
		{"two missing rows", []Event{ev("a", "A", later), ev("b", "A", later)}, []Event{ev("c", "A", later)}, false, false, 0, later, 3},
		{"two new events", []Event{ev("a", "A", later)}, []Event{ev("b", "A", later), ev("c", "A", later)}, false, false, 0, later, 3},
		{"a tour's moved date", []Event{tour(later), tour("2026-09-01")}, []Event{tour("2026-07-09"), tour("2026-09-01")}, false, false, 1, "2026-07-09", 2},
		{"an edited row, its date kept", []Event{tour(later)}, []Event{tour("2026-07-09")}, false, true, 0, later, 2},
		{"an edited row, its doubt kept", []Event{tour(later), tour("2026-08-01")}, []Event{tour("2026-07-09")}, false, true, 0, later, 3},
		{"an edited row, the same day", []Event{ev("a", "A", later)}, []Event{ev("a-2", "A", later)}, false, true, 1, later, 1},
		{"an edited row, deleted", []Event{tour(later)}, []Event{tour("2026-07-09")}, true, true, 1, later, 0},
		{"another show", []Event{tour(later)}, []Event{{SourceID: "13-x " + later, Show: "13-x", Concert: ev("", "Lavilliers", later).Concert}}, false, false, 0, later, 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := openTest(t)
			g := mustGroup(t, s, "g", "s").ID
			m := mustMember(t, s, g, "Léa").ID
			mustApply(t, s, g, "src", testToday, tt.before...)
			id := importedID(t, s, g, "src", tt.before[0].SourceID)
			if err := s.SetStatus(ctx, g, id, m, Going); err != nil {
				t.Fatal(err)
			}
			if tt.edit {
				c := tt.before[0].Concert
				c.Price = "10 €"
				mustUpdate(t, s, g, m, id, c)
			}
			if tt.delete {
				if err := s.DeleteConcert(ctx, g, m, id); err != nil {
					t.Fatal(err)
				}
			}
			var listed []string
			for _, e := range tt.after {
				listed = append(listed, e.SourceID)
			}
			if n, err := s.RenameImports(ctx, g, "src", tt.after, listed, testToday); err != nil || n != tt.want {
				t.Errorf("renamed %d, %v, want %d", n, err, tt.want)
			}
			mustApply(t, s, g, "src", testToday, tt.after...)
			c, err := s.Concert(ctx, g, id)
			if err != nil || c.Date != tt.date || c.Deleted != tt.delete {
				t.Errorf("row = %+v, %v, want date %s", c, err, tt.date)
			}
			if cs, _ := s.Concerts(ctx, g); len(cs) != tt.rows {
				t.Errorf("%d live rows, want %d", len(cs), tt.rows)
			}
			if n := count(t, s, "SELECT count(*) FROM statuses WHERE concert_id = ?", id); n != 1 {
				t.Errorf("%d answers on the row, want 1", n)
			}
		})
	}
}
