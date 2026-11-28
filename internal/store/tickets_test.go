package store

import (
	"context"
	"errors"
	"testing"
)

func TestTickets(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g := mustGroup(t, s, "g", "s1")
	other := mustGroup(t, s, "other", "s2")
	lea := mustMember(t, s, g.ID, "Léa")
	marc := mustMember(t, s, g.ID, "Marc")
	zoe := mustMember(t, s, g.ID, "Zoé")
	intrus := mustMember(t, s, other.ID, "Intrus")
	add := func(groupID, memberID int64, date string) int64 {
		t.Helper()
		return mustConcert(t, s, groupID, memberID, Concert{Artist: date, Date: date, Venue: "V"}, "2026-01-01")
	}
	yesterday, today, upcoming := add(g.ID, lea.ID, "2026-05-31"), add(g.ID, lea.ID, testToday), add(g.ID, lea.ID, "2026-07-01")
	deleted, foreign := add(g.ID, lea.ID, "2026-07-02"), add(other.ID, intrus.ID, "2026-07-01")
	set := func(concert, member int64, status string) {
		t.Helper()
		if err := s.SetStatus(ctx, g.ID, concert, member, status); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []int64{yesterday, today, upcoming, deleted} {
		set(c, lea.ID, Going)
	}
	set(upcoming, marc.ID, Interested)
	if err := s.SetStatus(ctx, other.ID, foreign, intrus.ID, Going); err != nil {
		t.Fatal(err)
	}
	// A row no write path makes: a member of another group answering this group's concert.
	if _, err := s.db.ExecContext(ctx, "INSERT INTO statuses (concert_id, member_id, status) VALUES (?, ?, 'going')", upcoming, intrus.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteConcert(ctx, g.ID, deleted); err != nil {
		t.Fatal(err)
	}
	row := func(concert, member int64) Status {
		t.Helper()
		ss, err := s.Statuses(ctx, g.ID, concert)
		if err != nil {
			t.Fatal(err)
		}
		for _, st := range ss {
			if st.Member.ID == member {
				return st
			}
		}
		return Status{Status: "none"}
	}

	for _, tt := range []struct {
		name                   string
		group, concert, member int64
		ticket                 string
		want                   error
	}{
		{"seek, interested", g.ID, upcoming, marc.ID, Seek, nil},
		{"seek, going", g.ID, upcoming, lea.ID, Seek, nil},
		{"spare1, going", g.ID, upcoming, lea.ID, Spare1, nil},
		{"spare4, going", g.ID, upcoming, lea.ID, Spare4, nil},
		{"today", g.ID, today, lea.ID, Spare1, nil},
		{"spare, interested", g.ID, upcoming, marc.ID, Spare1, ErrNoTicket},
		{"spare, no status", g.ID, upcoming, zoe.ID, Spare1, ErrNoTicket},
		{"seek, no status", g.ID, upcoming, zoe.ID, Seek, ErrNoTicket},
		{"yesterday", g.ID, yesterday, lea.ID, Seek, ErrNoTicket},
		{"deleted concert", g.ID, deleted, lea.ID, Seek, ErrNoTicket},
		{"concert of another group", g.ID, foreign, intrus.ID, Seek, ErrNoTicket},
		{"member of another group", g.ID, upcoming, intrus.ID, Seek, ErrNoTicket},
		{"clear, no row", g.ID, upcoming, zoe.ID, "", nil},
	} {
		if err := s.SetTicket(ctx, tt.group, tt.concert, tt.member, tt.ticket, testToday); !errors.Is(err, tt.want) {
			t.Errorf("%s: err = %v, want %v", tt.name, err, tt.want)
		}
	}
	if got := row(upcoming, lea.ID).Ticket; got != Spare4 {
		t.Fatalf("ticket = %q, want spare4", got)
	}
	if got := row(upcoming, marc.ID).Ticket; got != Seek {
		t.Fatalf("Marc's ticket = %q, want seek", got)
	}
	if err := s.SetTicket(ctx, g.ID, upcoming, lea.ID, "spare5", testToday); err == nil || errors.Is(err, ErrNoTicket) {
		t.Errorf("unknown ticket: err = %v, want a validation error", err)
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE statuses SET ticket = 'bogus' WHERE concert_id = ?", upcoming); err == nil {
		t.Errorf("CHECK let an unknown ticket in")
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE statuses SET ticket = 'spare1' WHERE member_id = ?", marc.ID); err == nil {
		t.Errorf("CHECK let an interested member offer places")
	}

	// "" clears, also when nothing is declared.
	for range 2 {
		if err := s.SetTicket(ctx, g.ID, upcoming, lea.ID, "", testToday); err != nil {
			t.Fatal(err)
		}
	}
	if got := row(upcoming, lea.ID).Ticket; got != "" {
		t.Fatalf("after clearing: %q", got)
	}
	if err := s.SetTicket(ctx, g.ID, upcoming, zoe.ID, "", testToday); err != nil {
		t.Errorf("clearing without an answer: %v", err)
	}
	// A clear that cannot apply (the concert moved to the past) is refused, not reported done.
	if _, err := s.db.ExecContext(ctx, "UPDATE statuses SET ticket = 'spare2' WHERE concert_id = ? AND member_id = ?", yesterday, lea.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.SetTicket(ctx, g.ID, yesterday, lea.ID, "", testToday); !errors.Is(err, ErrNoTicket) {
		t.Errorf("clearing on a past concert: %v, want ErrNoTicket", err)
	}

	ticket := func(concert, member int64, tk string) {
		t.Helper()
		if err := s.SetTicket(ctx, g.ID, concert, member, tk, testToday); err != nil {
			t.Fatal(err)
		}
	}
	check := func(what string, member int64, want string) {
		t.Helper()
		if got := row(upcoming, member).Ticket; got != want {
			t.Errorf("%s: ticket = %q, want %q", what, got, want)
		}
	}
	// A status change drops spare places unless still going, and keeps a seek.
	ticket(upcoming, lea.ID, Spare2)
	set(upcoming, lea.ID, Going)
	check("going → going", lea.ID, Spare2)
	set(upcoming, lea.ID, Interested)
	check("going → interested", lea.ID, "")
	set(upcoming, marc.ID, Interested)
	check("interested → interested", marc.ID, Seek)
	set(upcoming, marc.ID, Going)
	check("interested → going", marc.ID, Seek)
	set(upcoming, lea.ID, Going)
	ticket(upcoming, lea.ID, Seek)
	set(upcoming, lea.ID, Interested)
	check("seek, going → interested", lea.ID, Seek)
	set(upcoming, marc.ID, "")
	if got := row(upcoming, marc.ID).Status; got != "none" {
		t.Errorf("status cleared: row %q", got)
	}

	// Ticket and rating don't touch each other.
	set(yesterday, lea.ID, Going)
	if err := s.SetRating(ctx, g.ID, yesterday, lea.ID, Loved, testToday); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE statuses SET ticket = 'spare3' WHERE concert_id = ? AND member_id = ?", yesterday, lea.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.SetRating(ctx, g.ID, yesterday, lea.ID, Liked, testToday); err != nil {
		t.Fatal(err)
	}
	if st := row(yesterday, lea.ID); st.Rating != Liked || st.Ticket != Spare3 {
		t.Errorf("rating write: %+v, want liked and spare3", st)
	}
	set(today, lea.ID, Going)
	if _, err := s.db.ExecContext(ctx, "UPDATE statuses SET rating = 'hated' WHERE concert_id = ? AND member_id = ?", today, lea.ID); err != nil {
		t.Fatal(err)
	}
	ticket(today, lea.ID, Spare1)
	if st := row(today, lea.ID); st.Rating != Hated || st.Ticket != Spare1 {
		t.Errorf("ticket write: %+v, want hated and spare1", st)
	}

	// Kept across delete and restore, and across a move to the past (web hides it there).
	if err := s.DeleteConcert(ctx, g.ID, today); err != nil {
		t.Fatal(err)
	}
	if err := s.RestoreConcert(ctx, g.ID, today, testToday); err != nil {
		t.Fatal(err)
	}
	c, err := s.Concert(ctx, g.ID, today)
	if err != nil {
		t.Fatal(err)
	}
	c.Date = "2026-05-31"
	if _, err := s.UpdateConcert(ctx, g.ID, lea.ID, today, c, testToday); err != nil {
		t.Fatal(err)
	}
	if got := row(today, lea.ID).Ticket; got != Spare1 {
		t.Errorf("after restore and a move to the past: %q, want spare1", got)
	}

	// Deleting the member takes the ticket with the status.
	if err := s.DeleteMember(ctx, g.ID, "Léa"); err != nil {
		t.Fatal(err)
	}
	if got := row(today, lea.ID).Status; got != "none" {
		t.Errorf("after deleting Léa: %q", got)
	}
}
