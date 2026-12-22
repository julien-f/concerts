package store

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestFollow(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g := mustGroup(t, s, "g", "s1")
	other := mustGroup(t, s, "other", "s2")
	for _, f := range []struct {
		group int64
		venue string
	}{{other.ID, "mc2"}, {g.ID, "mc2"}, {g.ID, "la-source"}, {g.ID, "mc2"}} {
		if err := s.Follow(ctx, f.group, f.venue); err != nil {
			t.Fatalf("Follow(%d, %s): %v", f.group, f.venue, err)
		}
	}
	if err := s.Follow(ctx, 999, "mc2"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Follow(unknown group): err = %v, want ErrNotFound", err)
	}
	if vs, err := s.Followed(ctx, g.ID); err != nil || fmt.Sprint(vs) != "[la-source mc2]" {
		t.Errorf("Followed = %v, %v", vs, err)
	}
	if ids, err := s.Followers(ctx, "mc2"); err != nil || fmt.Sprint(ids) != fmt.Sprint([]int64{g.ID, other.ID}) {
		t.Errorf("Followers = %v, %v", ids, err)
	}
	if ids, err := s.Followers(ctx, "none"); err != nil || len(ids) != 0 {
		t.Errorf("Followers(none) = %v, %v", ids, err)
	}
}

// TestHasAffiche: a followed venue, or an upcoming live import kept after an unfollow; not a past one.
func TestHasAffiche(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	has := func(g Group) bool {
		t.Helper()
		ok, err := s.HasAffiche(ctx, g.ID, testToday)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	// keep follows venue, imports one event on date, answers it, then unfollows: the answered import stays.
	keep := func(g Group, date string) {
		t.Helper()
		m := mustMember(t, s, g.ID, "Léa")
		mustApply(t, s, g.ID, "src", min(date, testToday), ev("a", "A", date))
		if err := s.SetStatus(ctx, g.ID, importedID(t, s, g.ID, "src", "a"), m.ID, Going); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Unfollow(ctx, g.ID, "src"); err != nil {
			t.Fatal(err)
		}
	}

	none := mustGroup(t, s, "none", "s1")
	// A member's own concert is not « À l'affiche ».
	if _, err := s.CreateConcert(ctx, none.ID, mustMember(t, s, none.ID, "Tom").ID, Concert{Artist: "A", Date: later, Venue: "V"}, testToday); err != nil {
		t.Fatal(err)
	}
	followed := mustGroup(t, s, "followed", "s2")
	if err := s.Follow(ctx, followed.ID, "src"); err != nil {
		t.Fatal(err)
	}
	upcoming := mustGroup(t, s, "upcoming", "s3")
	keep(upcoming, later)
	past := mustGroup(t, s, "past", "s4")
	keep(past, "2026-05-31")
	for g, want := range map[Group]bool{none: false, followed: true, upcoming: true, past: false} {
		if got := has(g); got != want {
			t.Errorf("%s: HasAffiche = %v, want %v", g.Name, got, want)
		}
	}
}

// TestVenues: the group's live venues, most used first, then by name; deleted rows and other groups' left out.
func TestVenues(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g := mustGroup(t, s, "g", "s1")
	other := mustGroup(t, s, "other", "s2")
	m := mustMember(t, s, g.ID, "Léa").ID
	for _, v := range []string{"MC2", "La Source", "La Source", "Ailleurs"} {
		mustConcert(t, s, g.ID, m, Concert{Artist: "A", Date: later, Venue: v}, testToday)
	}
	gone := mustConcert(t, s, g.ID, m, Concert{Artist: "A", Date: later, Venue: "Supprimée"}, testToday)
	if err := s.DeleteConcert(ctx, g.ID, 0, gone); err != nil {
		t.Fatal(err)
	}
	mustConcert(t, s, other.ID, mustMember(t, s, other.ID, "Léa").ID, Concert{Artist: "A", Date: later, Venue: "Autre"}, testToday)
	if vs, err := s.Venues(ctx, g.ID); err != nil || fmt.Sprint(vs) != "[La Source Ailleurs MC2]" {
		t.Errorf("Venues = %v, %v", vs, err)
	}
}

// TestUnfollow: the venue's live rows nobody answered or edited go, past ones included, and so do
// those whose genre alone was edited; the others, its tombstones, other venues' rows and other
// groups' rows stay.
func TestUnfollow(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g := mustGroup(t, s, "g", "s1")
	other := mustGroup(t, s, "other", "s2")
	m := mustMember(t, s, g.ID, "Léa")
	for _, gr := range []int64{g.ID, other.ID} {
		if err := s.Follow(ctx, gr, "src"); err != nil {
			t.Fatal(err)
		}
	}
	mustApply(t, s, g.ID, "src", "2026-05-01", ev("past", "P", "2026-05-31"))
	mustApply(t, s, g.ID, "src", testToday, ev("a", "A", later), ev("answered", "B", later), ev("edited", "C", later), ev("deleted", "D", later),
		ev("genre", "E", later))
	mustApply(t, s, g.ID, "venue2", testToday, ev("x", "X", later))
	mustApply(t, s, other.ID, "src", testToday, ev("a", "A", later))
	id := func(source, sourceID string) int64 { return importedID(t, s, g.ID, source, sourceID) }
	if err := s.SetStatus(ctx, g.ID, id("src", "answered"), m.ID, Going); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateConcert(ctx, g.ID, m.ID, id("src", "edited"), Concert{Artist: "C2", Date: later, Venue: "V"}, testToday); err != nil {
		t.Fatal(err)
	}
	mustUpdate(t, s, g.ID, m.ID, id("src", "genre"), Concert{Artist: "E", Date: later, Venue: "V", Genre: "Jazz"})
	if err := s.DeleteConcert(ctx, g.ID, 0, id("src", "deleted")); err != nil {
		t.Fatal(err)
	}

	if n, err := s.Unfollow(ctx, g.ID, "src"); err != nil || n != 3 {
		t.Fatalf("Unfollow = %d, %v; want 3 rows deleted", n, err)
	}
	for sourceID, kept := range map[string]bool{"past": false, "a": false, "answered": true, "edited": true, "deleted": true, "genre": false} {
		if got := id("src", sourceID) != 0; got != kept {
			t.Errorf("%s: kept = %v, want %v", sourceID, got, kept)
		}
	}
	if id("venue2", "x") == 0 || importedID(t, s, other.ID, "src", "a") == 0 {
		t.Error("another venue's or group's row deleted")
	}
	if vs, _ := s.Followed(ctx, g.ID); fmt.Sprint(vs) != "[venue2]" {
		t.Errorf("following %v, want [venue2]", vs)
	}
	if ids, _ := s.Followers(ctx, "src"); fmt.Sprint(ids) != fmt.Sprint([]int64{other.ID}) {
		t.Errorf("Followers = %v", ids)
	}
	if _, err := s.Unfollow(ctx, g.ID, "src"); !errors.Is(err, ErrNotFound) {
		t.Errorf("second Unfollow: err = %v, want ErrNotFound", err)
	}
}

func TestEventDetails(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	put := func(source, id string, d EventDetail) {
		t.Helper()
		if err := s.PutEventDetail(ctx, source, id, d, false); err != nil {
			t.Fatal(err)
		}
	}
	put("src", "old", EventDetail{Date: "2026-05-31", Time: "20:00"})
	put("src", "a", EventDetail{Date: later})
	put("src", " a ", EventDetail{Date: later, Time: "20:30"}) // same id once cleaned: replaced
	put("other", "a", EventDetail{Date: testToday, Time: "19:00"})
	put("src", "full", EventDetail{Date: later, Price: "6–12 €", TicketURL: "https://t.example/1", Address: "1 rue X, 38000 Y", Listen: "A\thttps://youtu.be/x"})
	put("src", "full2", EventDetail{Date: later, Price: "5 €", ReadAt: time.Unix(1, 0)}) // ReadAt ignored
	put("src", "full2", EventDetail{Date: later})                                        // replaced: fields cleared
	put("src", "more", EventDetail{Date: later, Description: "Un.\nDeux.", OnSaleDate: "2026-06-15"})
	// The ticketing page not reached: kept, but to read again.
	if err := s.PutEventDetail(ctx, "src", "cut", EventDetail{Date: later, Time: "21:00", ReadAt: time.Unix(1, 0)}, true); err != nil {
		t.Fatal(err)
	}
	read := fixedNow()

	for _, tt := range []struct {
		source, id string
		want       EventDetail
		err        error
	}{
		{"src", "a", EventDetail{Date: later, Time: "20:30", ReadAt: read}, nil},
		{"other", "a", EventDetail{Date: testToday, Time: "19:00", ReadAt: read}, nil},
		{"src", "full", EventDetail{Date: later, Price: "6–12 €", TicketURL: "https://t.example/1", Address: "1 rue X, 38000 Y", Listen: "A\thttps://youtu.be/x", ReadAt: read}, nil},
		{"src", "full2", EventDetail{Date: later, ReadAt: read}, nil},
		{"src", "more", EventDetail{Date: later, Description: "Un.\nDeux.", OnSaleDate: "2026-06-15", ReadAt: read}, nil},
		{"src", "cut", EventDetail{Date: later, Time: "21:00"}, nil},
		{"src", "unknown", EventDetail{}, ErrNotFound},
		{"src", "", EventDetail{}, ErrSourceID},
	} {
		if got, err := s.EventDetail(ctx, tt.source, tt.id); got != tt.want || !errors.Is(err, tt.err) {
			t.Errorf("EventDetail(%s, %q) = %+v, %v; want %+v, %v", tt.source, tt.id, got, err, tt.want, tt.err)
		}
	}
	if err := s.PutEventDetail(ctx, "src", "\x01", EventDetail{Date: later}, false); !errors.Is(err, ErrSourceID) {
		t.Errorf("PutEventDetail(bad id): err = %v, want ErrSourceID", err)
	}
	if n, err := s.PruneEventDetails(ctx, testToday); err != nil || n != 1 {
		t.Fatalf("PruneEventDetails = %d, %v; want 1", n, err)
	}
	if _, err := s.EventDetail(ctx, "src", "old"); !errors.Is(err, ErrNotFound) {
		t.Errorf("pruned detail: err = %v", err)
	}
	if _, err := s.EventDetail(ctx, "other", "a"); err != nil {
		t.Errorf("detail dated today pruned: %v", err)
	}
}
