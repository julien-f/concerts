package store

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestNewMemberGetsTickets(t *testing.T) {
	t.Parallel()
	s := openTest(t)
	g := mustGroup(t, s, "Potes", "s")
	m, err := s.Member(context.Background(), g.ID, mustMember(t, s, g.ID, "Léa").ID)
	if err != nil || fmt.Sprint(m.PushKinds) != "[added reminders tickets]" {
		t.Fatalf("Member = %+v, %v", m, err)
	}
}

// ticketAt reads the row's ticket_at, "" when NULL.
func ticketAt(t *testing.T, s *Store, concert, member int64) string {
	t.Helper()
	var at string
	if err := s.db.QueryRow("SELECT coalesce(ticket_at, '') FROM statuses WHERE concert_id = ? AND member_id = ?", concert, member).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at
}

func TestTicketAt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	clock := fixedNow()
	s.now = func() time.Time { return clock }
	g := mustGroup(t, s, "Potes", "s")
	lea, tom := mustMember(t, s, g.ID, "Léa"), mustMember(t, s, g.ID, "Tom")
	c := mustConcert(t, s, g.ID, lea.ID, Concert{Artist: "Pomme", Date: testToday, Venue: "V"}, testToday)
	for _, m := range []Member{lea, tom} {
		if err := s.SetStatus(ctx, g.ID, c, m.ID, Going); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetStatus(ctx, g.ID, c, tom.ID, Interested); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		ticket string
		moves  bool
	}{
		{Spare1, true},  // first ticket, from NULL
		{Spare1, false}, // the same re-posted
		{Spare3, true},  // more spare places
		{Spare2, false}, // one given away
		{Seek, true},    // the other kind
		{Spare1, true},  // and back
		{"", false},     // cleared
		{Spare1, true},  // set again after a clear
	} {
		clock = clock.Add(time.Minute)
		before := ticketAt(t, s, c, lea.ID)
		if err := s.SetTicket(ctx, g.ID, c, lea.ID, step.ticket, testToday); err != nil {
			t.Fatal(err)
		}
		if got, moved := ticketAt(t, s, c, lea.ID), ticketAt(t, s, c, lea.ID) != before; moved != step.moves {
			t.Errorf("%q: ticket_at %q → %q, want moved %v", step.ticket, before, got, step.moves)
		}
	}
	// Spare places refused to a member not going leave ticket_at as it was.
	clock = clock.Add(time.Minute)
	if err := s.SetTicket(ctx, g.ID, c, tom.ID, Spare1, testToday); err == nil {
		t.Fatal("spare places accepted without « J'y vais »")
	}
	if at := ticketAt(t, s, c, tom.ID); at != "" {
		t.Errorf("refused ticket set ticket_at %q", at)
	}
}

func TestTicketEvents(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	clock := fixedNow()
	s.now = func() time.Time { return clock }
	g := mustGroup(t, s, "Potes", "s")
	member := func(name string) int64 { return mustMember(t, s, g.ID, name).ID }
	me, seller, buyer, gone := member("Moi"), member("Vend"), member("Cherche"), member("Parti")
	concert := func(artist, date string) int64 {
		return mustConcert(t, s, g.ID, me, Concert{Artist: artist, Date: date, Venue: "V"}, "2026-01-01")
	}
	set := func(c, m int64, status, ticket string) {
		t.Helper()
		if err := s.SetStatus(ctx, g.ID, c, m, status); err != nil {
			t.Fatal(err)
		}
		if ticket != "" {
			if err := s.SetTicket(ctx, g.ID, c, m, ticket, testToday); err != nil {
				t.Fatal(err)
			}
		}
	}
	from := clock
	clock = clock.Add(time.Minute)

	// I'm interested: spare places concern me, a ticket sought doesn't.
	interested := concert("Intéressé", "2026-07-01")
	set(interested, me, Interested, "")
	set(interested, seller, Going, Spare2)
	set(interested, buyer, Interested, Seek)
	// I seek a ticket: spare places concern me.
	seeking := concert("Je cherche", "2026-07-01")
	set(seeking, me, Going, Seek)
	set(seeking, seller, Going, Spare1)
	// I have spare places: a ticket sought concerns me.
	selling := concert("Je vends", testToday) // dated today: still upcoming
	set(selling, me, Going, Spare1)
	set(selling, buyer, Interested, Seek)
	// Going without spare places: nothing concerns me.
	going := concert("J'y vais", "2026-07-01")
	set(going, me, Going, "")
	set(going, seller, Going, Spare1)
	set(going, buyer, Going, Seek)
	// Not answered: nothing concerns me.
	unanswered := concert("Pas répondu", "2026-07-01")
	set(unanswered, seller, Going, Spare1)
	// My own ticket is never told.
	own := concert("Le mien", "2026-07-01")
	set(own, me, Going, Spare1)
	// Past, deleted, cleared, dropped by a changed answer, or from a removed member: gone.
	past := concert("Passé", "2026-05-31")
	if _, err := s.db.ExecContext(ctx, "INSERT INTO statuses (concert_id, member_id, status, ticket, ticket_at) VALUES (?, ?, 'going', 'spare1', ?), (?, ?, 'interested', NULL, NULL)",
		past, seller, s.timestamp(), past, me); err != nil {
		t.Fatal(err)
	}
	deleted := concert("Supprimé", "2026-07-01")
	set(deleted, me, Interested, "")
	set(deleted, seller, Going, Spare1)
	if err := s.DeleteConcert(ctx, g.ID, deleted); err != nil {
		t.Fatal(err)
	}
	cleared := concert("Effacé", "2026-07-01")
	set(cleared, me, Interested, "")
	set(cleared, seller, Going, Spare1)
	if err := s.SetTicket(ctx, g.ID, cleared, seller, "", testToday); err != nil {
		t.Fatal(err)
	}
	dropped := concert("Plus d'intérêt", "2026-07-01")
	set(dropped, me, Interested, "")
	set(dropped, seller, Going, Spare1)
	set(dropped, seller, Interested, "") // spare places go with « J'y vais »; ticket_at stays
	removed := concert("Parti", "2026-07-01")
	set(removed, me, Interested, "")
	set(removed, gone, Going, Spare1)
	if err := s.DeleteMember(ctx, g.ID, "Parti"); err != nil {
		t.Fatal(err)
	}
	// A ticket from before migration 0022 has no ticket_at.
	old := concert("Ancien", "2026-07-01")
	set(old, me, Interested, "")
	set(old, seller, Going, Spare1)
	if _, err := s.db.ExecContext(ctx, "UPDATE statuses SET ticket_at = NULL WHERE concert_id = ?", old); err != nil {
		t.Fatal(err)
	}
	// Window bounds: at from excluded, at to included, after to not yet.
	atFrom, atTo, after := concert("À from", "2026-07-01"), concert("À to", "2026-07-01"), concert("Après", "2026-07-01")
	for _, c := range []int64{atFrom, atTo, after} {
		set(c, me, Interested, "")
	}
	to := clock.Add(time.Minute)
	for _, x := range []struct {
		c  int64
		at time.Time
	}{{atFrom, from}, {atTo, to}, {after, to.Add(time.Second)}} {
		clock = x.at
		set(x.c, seller, Going, Spare1)
	}

	names := func(concerned bool) string {
		t.Helper()
		es, err := s.Tickets(ctx, g.ID, me, from, to, testToday, concerned)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, e := range es {
			if e.Token == "" || e.Status == "" || e.At.IsZero() {
				t.Errorf("event %+v", e)
			}
			got = append(got, e.Artist+":"+e.Member+":"+e.Ticket)
		}
		return fmt.Sprint(got)
	}
	// Oldest first, then by concert and member.
	if got, want := names(true), "[Intéressé:Vend:spare2 Je cherche:Vend:spare1 Je vends:Cherche:seek À to:Vend:spare1]"; got != want {
		t.Errorf("concerned = %v\nwant %v", got, want)
	}
	if got, want := names(false), "[Intéressé:Vend:spare2 Intéressé:Cherche:seek Je cherche:Vend:spare1 Je vends:Cherche:seek J'y vais:Vend:spare1 J'y vais:Cherche:seek Pas répondu:Vend:spare1 À to:Vend:spare1]"; got != want {
		t.Errorf("all = %v\nwant %v", got, want)
	}
}
