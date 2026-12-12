package store

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"
)

func TestSubscriptions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g1, g2 := mustGroup(t, s, "Potes", "s1"), mustGroup(t, s, "Collègues", "s2")
	lea, tom := mustMember(t, s, g1.ID, "Léa"), mustMember(t, s, g1.ID, "Tom")
	lea2 := mustMember(t, s, g2.ID, "Léa")
	const ep = "https://fcm.googleapis.com/fcm/send/abc"
	key, auth := []byte("key"), []byte("auth")

	list := func() []Subscription {
		t.Helper()
		subs, err := s.Subscriptions(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return subs
	}

	// Upsert: subscribing twice keeps one row, with the new keys.
	if err := s.Subscribe(ctx, g1.ID, lea.ID, 0, ep, key, auth, false); err != nil {
		t.Fatal(err)
	}
	if err := s.Subscribe(ctx, g1.ID, lea.ID, 0, ep, []byte("key2"), auth, false); err != nil {
		t.Fatal(err)
	}
	subs := list()
	if len(subs) != 1 || subs[0].MemberID != lea.ID || !bytes.Equal(subs[0].P256dh, []byte("key2")) ||
		subs[0].GroupName != "Potes" || fmt.Sprint(subs[0].Kinds) != "[added reminders tickets]" || !subs[0].NotifiedUntil.Equal(fixedNow()) {
		t.Fatalf("after upsert: %+v", subs)
	}

	// Moved within the group: the phone changed hands.
	if err := s.Subscribe(ctx, g1.ID, tom.ID, 0, ep, key, auth, false); err != nil {
		t.Fatal(err)
	}
	if subs := list(); len(subs) != 1 || subs[0].MemberID != tom.ID {
		t.Fatalf("after move: %+v", subs)
	}

	// A refresh only updates a row the group has.
	if err := s.Subscribe(ctx, g2.ID, lea2.ID, 0, ep, key, auth, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("refresh without a row: %v, want ErrNotFound", err)
	}
	if err := s.Subscribe(ctx, g1.ID, lea.ID, 0, ep, key, auth, true); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if subs := list(); len(subs) != 1 || subs[0].MemberID != lea.ID {
		t.Fatalf("after refresh: %+v", subs)
	}
	if err := s.Subscribe(ctx, g1.ID, tom.ID, 0, ep, key, auth, false); err != nil {
		t.Fatal(err)
	}

	// The same endpoint in another group is another row.
	if err := s.Subscribe(ctx, g2.ID, lea2.ID, 0, ep, key, auth, false); err != nil {
		t.Fatal(err)
	}
	if subs := list(); len(subs) != 2 {
		t.Fatalf("two groups: %+v", subs)
	}
	deleted, elsewhere, err := s.Unsubscribe(ctx, g1.ID, ep)
	if err != nil || !deleted || !elsewhere {
		t.Fatalf("Unsubscribe g1 = %v, %v, %v; want true, true (g2 still uses it)", deleted, elsewhere, err)
	}
	deleted, elsewhere, err = s.Unsubscribe(ctx, g2.ID, ep)
	if err != nil || !deleted || elsewhere {
		t.Fatalf("Unsubscribe g2 = %v, %v, %v; want true, false", deleted, elsewhere, err)
	}
	deleted, _, err = s.Unsubscribe(ctx, g2.ID, ep)
	if err != nil || deleted {
		t.Fatalf("Unsubscribe g2 again = %v, %v; want false", deleted, err)
	}

	// Deleting a member deletes their subscriptions.
	if err := s.Subscribe(ctx, g1.ID, lea.ID, 0, ep, key, auth, false); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteMember(ctx, g1.ID, "léa"); err != nil {
		t.Fatal(err)
	}
	if subs := list(); len(subs) != 0 {
		t.Fatalf("after delete-member: %+v", subs)
	}

	// At most MaxSubscriptions per member; re-subscribing an existing one still works.
	for i := range MaxSubscriptions {
		if err := s.Subscribe(ctx, g1.ID, tom.ID, 0, fmt.Sprint(ep, i), key, auth, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Subscribe(ctx, g1.ID, tom.ID, 0, ep+"x", key, auth, false); !errors.Is(err, ErrLimit) {
		t.Fatalf("subscription %d: %v, want ErrLimit", MaxSubscriptions+1, err)
	}
	if err := s.Subscribe(ctx, g1.ID, tom.ID, 0, ep+"0", key, auth, false); err != nil {
		t.Fatalf("re-subscribing at the limit: %v", err)
	}
}

func TestPushKinds(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g := mustGroup(t, s, "Potes", "s")
	m := mustMember(t, s, g.ID, "Léa")
	if err := s.SetPushKinds(ctx, m.ID, []string{"answers", "affiche"}); err != nil {
		t.Fatal(err)
	}
	if m, err := s.Member(ctx, g.ID, m.ID); err != nil || fmt.Sprint(m.PushKinds) != "[answers affiche]" {
		t.Fatalf("Member = %+v, %v", m, err)
	}
	if err := s.SetPushKinds(ctx, m.ID+1, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown member: %v", err)
	}
}

// serve and notify may create the key at the same time: both must end up with the same one.
func TestPushKeyConcurrent(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "test.db")
	stores := make([]*Store, 4)
	for i := range stores {
		s, err := Open(context.Background(), path, time.Now)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		stores[i] = s
	}
	keys := make([][]byte, len(stores))
	var wg sync.WaitGroup
	for i, s := range stores {
		wg.Go(func() {
			k, err := s.PushKey(context.Background(), []byte(strconv.Itoa(i)))
			if err != nil {
				t.Error(err)
			}
			keys[i] = k
		})
	}
	wg.Wait()
	for _, k := range keys[1:] {
		if !bytes.Equal(k, keys[0]) || len(k) != 1 {
			t.Fatalf("keys differ: %v", keys)
		}
	}
}

func TestAnswered(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g := mustGroup(t, s, "Potes", "s")
	lea, tom := mustMember(t, s, g.ID, "Léa"), mustMember(t, s, g.ID, "Tom")
	const today = "2026-01-02"
	answer := func(artist, date, time string, m Member, status string) int64 {
		t.Helper()
		id := mustConcert(t, s, g.ID, tom.ID, Concert{Artist: artist, Date: date, Time: time, Venue: "La Cigale", TicketURL: "https://t.example/"}, today)
		if err := s.SetStatus(ctx, g.ID, id, m.ID, status); err != nil {
			t.Fatal(err)
		}
		return id
	}
	answer("Avant", "2026-01-02", "", lea, Interested)
	answer("Soir", "2026-01-03", "21:00", lea, Interested)
	answer("Sans heure", "2026-01-03", "", lea, Interested)
	answer("Tôt", "2026-01-03", "19:00", lea, Interested)
	answer("Dernier", "2026-01-09", "", lea, Interested)
	answer("Après", "2026-01-10", "", lea, Interested)
	answer("Autre", "2026-01-04", "", tom, Interested)
	answer("J'y vais", "2026-01-04", "", lea, Going)
	gone := answer("Supprimé", "2026-01-04", "", lea, Interested)
	if err := s.DeleteConcert(ctx, g.ID, gone); err != nil {
		t.Fatal(err)
	}
	// Answers from before migration 0021 have no answered_at: the concert's creation stands in.
	old := answer("Ancien", "2026-01-05", "", lea, Interested)
	if _, err := s.db.ExecContext(ctx, "UPDATE statuses SET answered_at = NULL WHERE concert_id = ?", old); err != nil {
		t.Fatal(err)
	}

	es, err := s.Answered(ctx, g.ID, lea.ID, "2026-01-03", "2026-01-09", Interested, false)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range es {
		got = append(got, e.Artist)
		if !e.At.Equal(fixedNow()) || e.ID == 0 || e.Date == "" || e.TicketURL == "" || e.Status != Interested {
			t.Errorf("event %+v", e)
		}
	}
	if want := "[Sans heure Tôt Soir Ancien Dernier]"; fmt.Sprint(got) != want {
		t.Fatalf("Answered = %v, want %v", got, want)
	}
}

// TestAnsweredUnrated: « Après mes sorties » reads yesterday's « J'y vais » not rated yet.
func TestAnsweredUnrated(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g, g2 := mustGroup(t, s, "Potes", "s"), mustGroup(t, s, "Autres", "s2")
	lea, tom := mustMember(t, s, g.ID, "Léa"), mustMember(t, s, g.ID, "Tom")
	nina := mustMember(t, s, g2.ID, "Nina")
	const yesterday, today = "2026-01-04", "2026-01-05"
	answer := func(gid int64, artist, date string, m Member, status string) int64 {
		t.Helper()
		id := mustConcert(t, s, gid, m.ID, Concert{Artist: artist, Date: date, Venue: "La Cigale"}, "2026-01-01")
		if err := s.SetStatus(ctx, gid, id, m.ID, status); err != nil {
			t.Fatal(err)
		}
		return id
	}
	answer(g.ID, "Hier", yesterday, lea, Going)
	answer(g.ID, "Autre membre", yesterday, tom, Going)
	answer(g2.ID, "Autre groupe", yesterday, nina, Going)
	rated := answer(g.ID, "Noté", yesterday, lea, Going)
	if err := s.SetRating(ctx, g.ID, rated, lea.ID, Liked, today); err != nil {
		t.Fatal(err)
	}
	answer(g.ID, "Intéressée", yesterday, lea, Interested)
	if err := s.DeleteConcert(ctx, g.ID, answer(g.ID, "Supprimé", yesterday, lea, Going)); err != nil {
		t.Fatal(err)
	}
	answer(g.ID, "Avant-hier", "2026-01-03", lea, Going)
	answer(g.ID, "Aujourd'hui", today, lea, Going)

	for _, tc := range []struct {
		name    string
		group   int64
		member  Member
		unrated bool
		want    string
	}{
		{"unrated", g.ID, lea, true, "[Hier]"},
		{"rated too", g.ID, lea, false, "[Hier Noté]"},
		{"another group", g2.ID, lea, true, "[]"},
		{"none", g.ID, mustMember(t, s, g.ID, "Ana"), true, "[]"},
	} {
		es, err := s.Answered(ctx, tc.group, tc.member.ID, yesterday, yesterday, Going, tc.unrated)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, e := range es {
			got = append(got, e.Artist)
		}
		if fmt.Sprint(got) != tc.want {
			t.Errorf("%s: Answered = %v, want %v", tc.name, got, tc.want)
		}
	}
}
