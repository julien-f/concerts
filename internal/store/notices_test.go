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
	if n := sync(ev("owned", "A", later), ev("edited", "B", later)); n.Noticed != 2 {
		t.Errorf("listed again: %+v, want 2 cleared", n)
	}
	wantNotice(t, s, g.ID, "owned", "")
	wantNotice(t, s, g.ID, "edited", "")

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
}
