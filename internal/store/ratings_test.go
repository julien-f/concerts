package store

import (
	"context"
	"errors"
	"testing"
)

func TestRatings(t *testing.T) {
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
	deleted, foreign := add(g.ID, lea.ID, "2026-05-30"), add(other.ID, intrus.ID, "2026-05-31")
	set := func(concert, member int64, status string) {
		t.Helper()
		if err := s.SetStatus(ctx, g.ID, concert, member, status); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []int64{yesterday, today, upcoming, deleted} {
		set(c, lea.ID, Going)
	}
	set(yesterday, marc.ID, Interested)
	if err := s.SetStatus(ctx, other.ID, foreign, intrus.ID, Going); err != nil {
		t.Fatal(err)
	}
	// A row no write path makes: a member of another group answering this group's concert.
	if _, err := s.db.ExecContext(ctx, "INSERT INTO statuses (concert_id, member_id, status) VALUES (?, ?, 'going')", yesterday, intrus.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteConcert(ctx, g.ID, 0, deleted); err != nil {
		t.Fatal(err)
	}
	rating := func(concert, member int64) string {
		t.Helper()
		ss, err := s.Statuses(ctx, g.ID, concert)
		if err != nil {
			t.Fatal(err)
		}
		for _, st := range ss {
			if st.Member.ID == member {
				return st.Rating
			}
		}
		return "none"
	}

	for _, tt := range []struct {
		name                   string
		group, concert, member int64
		rating                 string
		want                   error
	}{
		{"yesterday, going", g.ID, yesterday, lea.ID, Liked, nil},
		{"same rating twice", g.ID, yesterday, lea.ID, Liked, nil},
		{"today", g.ID, today, lea.ID, Liked, ErrNotRateable},
		{"upcoming", g.ID, upcoming, lea.ID, Liked, ErrNotRateable},
		{"interested", g.ID, yesterday, marc.ID, Liked, ErrNotRateable},
		{"no status", g.ID, yesterday, zoe.ID, Liked, ErrNotRateable},
		{"deleted concert", g.ID, deleted, lea.ID, Liked, ErrNotRateable},
		{"concert of another group", g.ID, foreign, intrus.ID, Liked, ErrNotRateable},
		{"member of another group", g.ID, yesterday, intrus.ID, Liked, ErrNotRateable},
	} {
		if err := s.SetRating(ctx, tt.group, tt.concert, tt.member, tt.rating, testToday); !errors.Is(err, tt.want) {
			t.Errorf("%s: err = %v, want %v", tt.name, err, tt.want)
		}
	}
	if got := rating(yesterday, lea.ID); got != Liked {
		t.Fatalf("rating = %q, want liked", got)
	}
	if err := s.SetRating(ctx, g.ID, yesterday, lea.ID, "king", testToday); err == nil || errors.Is(err, ErrNotRateable) {
		t.Errorf("unknown rating: err = %v, want a validation error", err)
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE statuses SET rating = 'king' WHERE concert_id = ?", yesterday); err == nil {
		t.Errorf("CHECK let an unknown rating in")
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE statuses SET rating = 'liked' WHERE member_id = ?", marc.ID); err == nil {
		t.Errorf("CHECK let an interested member rate")
	}

	// "" clears, also when nothing is rated (the member still went).
	for range 2 {
		if err := s.SetRating(ctx, g.ID, yesterday, lea.ID, "", testToday); err != nil {
			t.Fatal(err)
		}
	}
	if got := rating(yesterday, lea.ID); got != "" {
		t.Fatalf("after clearing: %q", got)
	}

	// A repeated « J'y vais » keeps the rating; any other change drops it for good.
	rate := func(r string) {
		t.Helper()
		if err := s.SetRating(ctx, g.ID, yesterday, lea.ID, r, testToday); err != nil {
			t.Fatal(err)
		}
	}
	rate(Hated)
	set(yesterday, lea.ID, Going)
	if got := rating(yesterday, lea.ID); got != Hated {
		t.Errorf("going again: %q, want hated", got)
	}
	set(yesterday, lea.ID, Interested)
	set(yesterday, lea.ID, Going)
	if got := rating(yesterday, lea.ID); got != "" {
		t.Errorf("going → interested → going: %q, want none", got)
	}
	rate(Disliked)
	set(yesterday, lea.ID, "")
	set(yesterday, lea.ID, Going)
	if got := rating(yesterday, lea.ID); got != "" {
		t.Errorf("going → cleared → going: %q, want none", got)
	}

	// Kept across delete and restore, and across a move to the future (web hides it there).
	rate(Liked)
	if err := s.DeleteConcert(ctx, g.ID, 0, yesterday); err != nil {
		t.Fatal(err)
	}
	if err := s.RestoreConcert(ctx, g.ID, 0, yesterday, testToday); err != nil {
		t.Fatal(err)
	}
	c, err := s.Concert(ctx, g.ID, yesterday)
	if err != nil {
		t.Fatal(err)
	}
	c.Date = "2026-08-01"
	if _, err := s.UpdateConcert(ctx, g.ID, lea.ID, yesterday, c, testToday); err != nil {
		t.Fatal(err)
	}
	if got := rating(yesterday, lea.ID); got != Liked {
		t.Errorf("after restore and a move to the future: %q, want liked", got)
	}

	// Deleting the member takes the rating with the status.
	if err := s.DeleteMember(ctx, g.ID, "Léa"); err != nil {
		t.Fatal(err)
	}
	if got := rating(yesterday, lea.ID); got != "none" {
		t.Errorf("after deleting Léa: %q", got)
	}
}
