package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestFeedConcerts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g := mustGroup(t, s, "g", "s1")
	lea := mustMember(t, s, g.ID, "Léa")
	tom := mustMember(t, s, g.ID, "Tom")
	add := func(artist, date, tm string) int64 {
		t.Helper()
		return mustConcert(t, s, g.ID, tom.ID, Concert{Artist: artist, Date: date, Time: tm, Venue: "V"}, testToday)
	}
	answer := func(m Member, id int64, status string) {
		t.Helper()
		if err := s.SetStatus(ctx, g.ID, id, m.ID, status); err != nil {
			t.Fatal(err)
		}
	}
	feed := func(m Member) string {
		t.Helper()
		fs, err := s.FeedConcerts(ctx, g.ID, m.ID)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, f := range fs {
			got = append(got, f.Artist+":"+f.Status)
		}
		return strings.Join(got, " ")
	}

	if got := feed(lea); got != "" {
		t.Fatalf("no answer: feed = %q, want empty", got)
	}
	late := add("Late", "2026-07-01", "21:00")
	early := add("Early", "2026-07-01", "19:00")
	allDay := add("AllDay", "2026-07-01", "")
	past := add("Past", "2026-05-01", "") // all dates: a past concert stays in calendars
	deleted := add("Deleted", "2026-07-02", "")
	restored := add("Restored", "2026-07-03", "")
	others := add("Tom's", "2026-07-04", "")
	add("Unanswered", "2026-07-05", "")
	for _, id := range []int64{late, allDay, deleted, restored} {
		answer(lea, id, Going)
	}
	answer(lea, early, Interested)
	answer(lea, past, Interested)
	answer(tom, others, Going)
	for _, id := range []int64{deleted, restored} {
		if err := s.DeleteConcert(ctx, g.ID, 0, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.RestoreConcert(ctx, g.ID, 0, restored, testToday); err != nil {
		t.Fatal(err)
	}

	if got, want := feed(lea), "Past:interested AllDay:going Early:interested Late:going Restored:going"; got != want {
		t.Errorf("feed = %q, want %q", got, want)
	}
	if got, want := feed(tom), "Tom's:going"; got != want {
		t.Errorf("another member's feed = %q, want %q", got, want)
	}
	answer(lea, late, "") // a cleared answer leaves the feed
	if got := feed(lea); strings.Contains(got, "Late") {
		t.Errorf("after clearing: feed = %q", got)
	}
}

func TestFeedToken(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g := mustGroup(t, s, "g", "s1")
	other := mustGroup(t, s, "other", "s2")
	lea := mustMember(t, s, g.ID, "Léa")
	tom := mustMember(t, s, g.ID, "Tom")
	elsewhere := mustMember(t, s, other.ID, "Zoé")

	known := func(token string) error {
		t.Helper()
		_, _, err := s.FeedByToken(ctx, token)
		return err
	}
	// Tom has none: his NULL matches no token, "" included.
	if err := known(""); !errors.Is(err, ErrNotFound) {
		t.Fatalf(`FeedByToken("") err = %v, want ErrNotFound`, err)
	}
	if m, err := s.Member(ctx, g.ID, tom.ID); err != nil || m.FeedToken != "" {
		t.Fatalf("Member = %+v, %v; want no FeedToken", m, err)
	}
	if _, err := s.SetFeedToken(ctx, "s1", elsewhere.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("SetFeedToken of another group's member: err = %v, want ErrNotFound", err)
	}

	first, err := s.SetFeedToken(ctx, "s1", lea.ID)
	if err != nil || len(first) != 24 {
		t.Fatalf("SetFeedToken = %q, %v", first, err)
	}
	if got, id, err := s.FeedByToken(ctx, first); err != nil || got != g || id != lea.ID {
		t.Fatalf("FeedByToken = %+v, %d, %v", got, id, err)
	}
	second, err := s.SetFeedToken(ctx, "s1", lea.ID)
	if err != nil || second == first {
		t.Fatalf("rotation: SetFeedToken = %q, %v", second, err)
	}
	if err := known(first); !errors.Is(err, ErrNotFound) {
		t.Errorf("rotated token: err = %v, want ErrNotFound", err)
	}
	if m, err := s.Member(ctx, g.ID, lea.ID); err != nil || m.FeedToken != second {
		t.Errorf("Member = %+v, %v; want FeedToken %q", m, err, second)
	}

	if err := s.RenameMember(ctx, g.ID, "Léa", "Lea"); err != nil {
		t.Fatal(err)
	}
	if err := known(second); err != nil {
		t.Errorf("after RenameMember: err = %v", err)
	}
	tomToken, err := s.SetFeedToken(ctx, "s1", tom.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteMember(ctx, g.ID, "Lea"); err != nil {
		t.Fatal(err)
	}
	if err := known(second); !errors.Is(err, ErrNotFound) {
		t.Errorf("after DeleteMember: err = %v, want ErrNotFound", err)
	}
	if _, _, err := s.DeleteGroup(ctx, g.ID, "g"); err != nil {
		t.Fatal(err)
	}
	if err := known(tomToken); !errors.Is(err, ErrNotFound) {
		t.Errorf("after DeleteGroup: err = %v, want ErrNotFound", err)
	}
}

// TestFeedTokenUnique: two members cannot share a token, whatever newToken draws.
func TestFeedTokenUnique(t *testing.T) {
	t.Parallel()
	s := openTest(t)
	g := mustGroup(t, s, "g", "s1")
	lea := mustMember(t, s, g.ID, "Léa")
	tom := mustMember(t, s, g.ID, "Tom")
	mustExec(t, s, "UPDATE members SET feed_token = 'x' WHERE id = ?", lea.ID)
	_, err := s.db.ExecContext(context.Background(), "UPDATE members SET feed_token = 'x' WHERE id = ?", tom.ID)
	if err == nil || !strings.Contains(fmt.Sprint(err), "UNIQUE") {
		t.Fatalf("duplicate token: err = %v, want a UNIQUE constraint error", err)
	}
}
