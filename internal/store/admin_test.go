package store

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

// count runs a count(*) query, failing the test on any error.
func count(t *testing.T, s *Store, query string, args ...any) int {
	t.Helper()
	var n int
	if err := s.db.QueryRowContext(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func mustExec(t *testing.T, s *Store, query string, args ...any) {
	t.Helper()
	if _, err := s.db.ExecContext(context.Background(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func mustSubscribe(t *testing.T, s *Store, groupID, memberID int64, endpoint string) {
	t.Helper()
	if err := s.Subscribe(context.Background(), 0, []PushTarget{{GroupID: groupID, MemberID: memberID}}, endpoint, []byte("key"), []byte("auth")); err != nil {
		t.Fatal(err)
	}
}

func TestRenameGroup(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g := mustGroup(t, s, "Old", "s")
	if err := s.RenameGroup(ctx, g.ID, "New"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GroupBySecret(ctx, "s"); got.Name != "New" {
		t.Errorf("name = %q, want New", got.Name)
	}
	if err := s.RenameGroup(ctx, 999, "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown group: err = %v, want ErrNotFound", err)
	}
}

func TestDeleteGroup(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g := mustGroup(t, s, "Doomed", "s1")
	keep := mustGroup(t, s, "Kept", "s2")
	empty := mustGroup(t, s, "Empty", "s3")
	fill := func(gid int64) {
		m := mustMember(t, s, gid, "Lea")
		mustMember(t, s, gid, "Tom")
		c := mustConcert(t, s, gid, m.ID, Concert{Artist: "A", Date: "2027-01-01", Venue: "V"}, testToday)
		gone := mustConcert(t, s, gid, m.ID, Concert{Artist: "B", Date: "2027-01-02", Venue: "V"}, testToday)
		mustUpdate(t, s, gid, m.ID, c, Concert{Artist: "A2", Date: "2027-01-01", Venue: "V"})
		if err := s.DeleteConcert(ctx, gid, gone); err != nil {
			t.Fatal(err)
		}
		if err := s.SetStatus(ctx, gid, c, m.ID, Going); err != nil {
			t.Fatal(err)
		}
		mustSubscribe(t, s, gid, m.ID, fmt.Sprintf("https://push.example/%d", gid))
		if err := s.Follow(ctx, gid, "mc2"); err != nil {
			t.Fatal(err)
		}
	}
	fill(g.ID)
	fill(keep.ID)

	gs, err := s.Groups(ctx)
	if err != nil || len(gs) != 3 || gs[0].Members != 2 || gs[0].Concerts != 1 || gs[2].Concerts != 0 {
		t.Fatalf("Groups = %+v, %v; want 2 members and 1 live concert in the first", gs, err)
	}

	var mismatch *NameMismatchError
	if _, _, err := s.DeleteGroup(ctx, g.ID, "doomed"); !errors.As(err, &mismatch) || mismatch.Name != "Doomed" {
		t.Fatalf("wrong case: err = %v, want a NameMismatchError naming Doomed", err)
	}
	if _, _, err := s.DeleteGroup(ctx, 999, "Doomed"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown group: err = %v, want ErrNotFound", err)
	}
	members, concerts, err := s.DeleteGroup(ctx, g.ID, "Doomed")
	if err != nil || members != 2 || concerts != 1 {
		t.Fatalf("DeleteGroup = %d members, %d concerts, %v; want 2, 1 (as Groups counts)", members, concerts, err)
	}
	if members, concerts, err := s.DeleteGroup(ctx, empty.ID, "Empty"); err != nil || members != 0 || concerts != 0 {
		t.Fatalf("empty group: %d, %d, %v", members, concerts, err)
	}

	for table, query := range map[string]string{
		"members":            "SELECT count(*) FROM members WHERE group_id = ?",
		"concerts":           "SELECT count(*) FROM concerts WHERE group_id = ?",
		"statuses":           "SELECT count(*) FROM statuses s JOIN members m ON m.id = s.member_id WHERE m.group_id = ?",
		"concert_revisions":  "SELECT count(*) FROM concert_revisions r JOIN concerts c ON c.id = r.concert_id WHERE c.group_id = ?",
		"push_subscriptions": "SELECT count(*) FROM push_subscriptions WHERE group_id = ?",
		"group_venues":       "SELECT count(*) FROM group_venues WHERE group_id = ?",
	} {
		if n := count(t, s, query, g.ID); n != 0 {
			t.Errorf("%s: %d rows left for the deleted group", table, n)
		}
		if n := count(t, s, query, keep.ID); n == 0 {
			t.Errorf("%s: the other group lost its rows", table)
		}
	}
	if n := count(t, s, "SELECT count(*) FROM concerts WHERE group_id = ? AND created_by IS NULL", keep.ID); n != 0 {
		t.Errorf("%d concerts of the other group lost their author", n)
	}
	if n := count(t, s, "SELECT count(*) FROM groups"); n != 1 {
		t.Errorf("%d groups left, want 1", n)
	}
}

func TestMergeMembers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	// setup: group g with Lea (absorbed) and Léa B. (kept), and a concert per date.
	type fixture struct {
		s          *Store
		g          int64
		from, into Member
		concert    func(date string) int64
	}
	setup := func(t *testing.T) fixture {
		s := openTest(t)
		g := mustGroup(t, s, "g", "s")
		f := fixture{s: s, g: g.ID, from: mustMember(t, s, g.ID, "Lea"), into: mustMember(t, s, g.ID, "Léa B.")}
		f.concert = func(date string) int64 {
			return mustConcert(t, s, g.ID, f.into.ID, Concert{Artist: "A " + date, Date: date, Venue: "V"}, testToday)
		}
		return f
	}
	status := func(t *testing.T, f fixture, concert int64, m Member, st string) {
		t.Helper()
		if err := f.s.SetStatus(ctx, f.g, concert, m.ID, st); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("feed token", func(t *testing.T) {
		t.Parallel()
		for _, kept := range []bool{false, true} {
			f := setup(t)
			s := f.s
			fromToken, err := s.SetFeedToken(ctx, "s", f.from.ID)
			if err != nil {
				t.Fatal(err)
			}
			want := fromToken // a kept member without a feed takes the merged one's
			if kept {
				if want, err = s.SetFeedToken(ctx, "s", f.into.ID); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := s.MergeMembers(ctx, f.g, "Lea", "Léa B."); err != nil {
				t.Fatal(err)
			}
			if m, err := s.Member(ctx, f.g, f.into.ID); err != nil || m.FeedToken != want {
				t.Errorf("kept a token %v: FeedToken = %q, %v; want %q", kept, m.FeedToken, err, want)
			}
			if _, _, err := s.FeedByToken(ctx, fromToken); kept != errors.Is(err, ErrNotFound) {
				t.Errorf("kept a token %v: the merged token's lookup err = %v", kept, err)
			}
		}
	})

	t.Run("moves everything", func(t *testing.T) {
		t.Parallel()
		f := setup(t)
		s := f.s
		mine := mustConcert(t, s, f.g, f.from.ID, Concert{Artist: "Mine", Date: "2027-02-01", Venue: "V"}, testToday)
		deletedMine := mustConcert(t, s, f.g, f.from.ID, Concert{Artist: "Gone", Date: "2027-02-02", Venue: "V"}, testToday)
		mustUpdate(t, s, f.g, f.from.ID, deletedMine, Concert{Artist: "Gone2", Date: "2027-02-02", Venue: "V"})
		if err := s.DeleteConcert(ctx, f.g, deletedMine); err != nil {
			t.Fatal(err)
		}
		status(t, f, mine, f.from, Going)
		same := f.concert("2027-03-01") // identical answers: not a conflict
		status(t, f, same, f.from, Interested)
		status(t, f, same, f.into, Interested)
		deleted := f.concert("2027-03-02") // a deleted concert: nothing to fix there
		status(t, f, deleted, f.from, Going)
		status(t, f, deleted, f.into, Interested)
		if err := s.DeleteConcert(ctx, f.g, deleted); err != nil {
			t.Fatal(err)
		}
		mustSubscribe(t, s, f.g, f.from.ID, "https://push.example/1")
		mustExec(t, s, "UPDATE statuses SET answered_at = '2026-05-01T00:00:00Z', ticket = 'spare1', ticket_at = '2026-05-01T00:00:01Z' WHERE member_id = ? AND concert_id = ?", f.from.ID, mine)
		mustExec(t, s, "UPDATE push_subscriptions SET notified_until = '2026-05-01T00:00:02Z' WHERE member_id = ?", f.from.ID)
		mustExec(t, s, "UPDATE members SET seen_on = '2026-05-02', reminded_on = NULL, after_on = '2026-05-04', created_at = '2026-01-01T00:00:00Z' WHERE id = ?", f.from.ID)
		mustExec(t, s, "UPDATE members SET seen_on = NULL, reminded_on = '2026-05-03', after_on = '2026-05-01', own_push_kinds = 'added' WHERE id = ?", f.into.ID)

		got, err := s.MergeMembers(ctx, f.g, "LEA", "léa b.") // names looked up case-insensitively
		if err != nil {
			t.Fatal(err)
		}
		if want := (Merged{Answers: 1, Concerts: 2, Devices: 1, PushKinds: "added"}); got != want {
			t.Errorf("Merged = %+v, want %+v", got, want)
		}
		if _, err := s.Member(ctx, f.g, f.from.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("absorbed member still there: %v", err)
		}
		for what, n := range map[string]int{
			"answer moved, its dates kept":   count(t, s, "SELECT count(*) FROM statuses WHERE member_id = ? AND concert_id = ? AND answered_at = '2026-05-01T00:00:00Z' AND ticket_at = '2026-05-01T00:00:01Z'", f.into.ID, mine),
			"identical answer kept once":     count(t, s, "SELECT count(*) FROM statuses WHERE concert_id = ? AND member_id = ? AND status = 'interested'", same, f.into.ID),
			"kept answer on deleted concert": count(t, s, "SELECT count(*) FROM statuses WHERE concert_id = ? AND member_id = ? AND status = 'interested'", deleted, f.into.ID),
			"concerts added":                 count(t, s, "SELECT count(*) FROM concerts WHERE created_by = ? AND id IN (?, ?)", f.into.ID, mine, deletedMine),
			"edits":                          count(t, s, "SELECT min(count(*), 1) FROM concert_revisions WHERE edited_by = ? AND concert_id = ?", f.into.ID, deletedMine),
			"device, notified_until kept":    count(t, s, "SELECT count(*) FROM push_subscriptions WHERE member_id = ? AND notified_until = '2026-05-01T00:00:02Z'", f.into.ID),
			"earlier join":                   count(t, s, "SELECT count(*) FROM members WHERE id = ? AND created_at = '2026-01-01T00:00:00Z'", f.into.ID),
			"later dates":                    count(t, s, "SELECT count(*) FROM members WHERE id = ? AND seen_on = '2026-05-02' AND reminded_on = '2026-05-03' AND after_on = '2026-05-04'", f.into.ID),
		} {
			if n == 0 {
				t.Errorf("%s: not moved", what)
			}
		}
		if n := count(t, s, "SELECT count(*) FROM statuses"); n != 3 {
			t.Errorf("%d statuses left, want 3 (mine, same, deleted)", n)
		}
	})

	t.Run("conflict changes nothing", func(t *testing.T) {
		t.Parallel()
		f := setup(t)
		past, upcoming := f.concert("2026-01-01"), f.concert("2027-01-01")
		for _, c := range []int64{past, upcoming} {
			status(t, f, c, f.from, Going)
			status(t, f, c, f.into, Interested)
		}
		same := f.concert("2027-03-01")
		status(t, f, same, f.from, Going)
		status(t, f, same, f.into, Going)
		_, err := f.s.MergeMembers(ctx, f.g, "Lea", "Léa B.")
		var conflict *ConflictError
		if !errors.As(err, &conflict) || fmt.Sprint(conflict.Concerts) != "[{A 2026-01-01 2026-01-01} {A 2027-01-01 2027-01-01}]" {
			t.Fatalf("err = %v (%+v), want a conflict on both dates", err, conflict)
		}
		if n := count(t, f.s, "SELECT count(*) FROM statuses WHERE member_id = ?", f.from.ID); n != 3 {
			t.Errorf("absorbed member has %d answers after a refused merge, want 3", n)
		}
		if _, err := f.s.Member(ctx, f.g, f.from.ID); err != nil {
			t.Errorf("absorbed member gone after a refused merge: %v", err)
		}
	})

	t.Run("nothing to move, NULL dates", func(t *testing.T) {
		t.Parallel()
		f := setup(t)
		mustExec(t, f.s, "UPDATE members SET seen_on = '2026-05-02' WHERE id = ?", f.into.ID)
		got, err := f.s.MergeMembers(ctx, f.g, "Lea", "Léa B.")
		if err != nil || got.Answers+got.Concerts+got.Devices != 0 {
			t.Fatalf("Merged = %+v, %v; want nothing moved", got, err)
		}
		if n := count(t, f.s, "SELECT count(*) FROM members WHERE id = ? AND seen_on = '2026-05-02' AND reminded_on IS NULL", f.into.ID); n != 1 {
			t.Error("kept member's dates changed by an absorbed member with none")
		}
	})

	t.Run("refusals", func(t *testing.T) {
		t.Parallel()
		f := setup(t)
		other := mustGroup(t, f.s, "other", "s2")
		mustMember(t, f.s, other.ID, "Zoé")
		for i := range MaxSubscriptions {
			mustSubscribe(t, f.s, f.g, f.into.ID, fmt.Sprintf("https://push.example/%d", i))
		}
		mustSubscribe(t, f.s, f.g, f.from.ID, "https://push.example/x")
		for _, tc := range []struct {
			name, into string
			want       error
		}{
			{"Zoé", "Léa B.", ErrNotFound}, // a member of another group
			{"Lea", "Marc", ErrNotFound},
			{"lea", "LEA", ErrSameMember},
			{"Lea", "Léa B.", ErrLimit},
		} {
			if _, err := f.s.MergeMembers(ctx, f.g, tc.name, tc.into); !errors.Is(err, tc.want) {
				t.Errorf("MergeMembers(%q, %q) err = %v, want %v", tc.name, tc.into, err, tc.want)
			}
		}
		if n := count(t, f.s, "SELECT count(*) FROM push_subscriptions WHERE member_id = ?", f.from.ID); n != 1 {
			t.Error("refused merge moved a device")
		}
	})

	t.Run("accounts", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name                 string
			fromClaimed, claimed bool // claimed: into
			want                 error
		}{
			{"none", false, false, nil},
			{"from only", true, false, nil},
			{"into only", false, true, nil},
			{"both", true, true, ErrBothClaimed},
		} {
			f := setup(t)
			accounts := map[bool]int64{false: 0}
			for _, m := range []struct {
				id      int64
				claimed bool
			}{{f.from.ID, tc.fromClaimed}, {f.into.ID, tc.claimed}} {
				if m.claimed {
					a, err := f.s.ClaimMember(ctx, f.g, m.id, NewAccount)
					if err != nil {
						t.Fatal(err)
					}
					accounts[m.id == f.from.ID] = a
				}
			}
			want := accounts[false] // into keeps its account, else takes from's
			if want == 0 {
				want = accounts[true]
			}
			_, err := f.s.MergeMembers(ctx, f.g, "Lea", "Léa B.")
			if !errors.Is(err, tc.want) {
				t.Errorf("%s: err = %v, want %v", tc.name, err, tc.want)
				continue
			}
			if err != nil {
				if n := count(t, f.s, "SELECT count(*) FROM members WHERE account_id IS NOT NULL"); n != 2 {
					t.Errorf("%s: refused merge left %d claimed members, want 2", tc.name, n)
				}
				continue
			}
			if m, err := f.s.Member(ctx, f.g, f.into.ID); err != nil || m.AccountID != want {
				t.Errorf("%s: kept member = %+v, %v; want account %d", tc.name, m, err, want)
			}
		}
	})
	t.Run("same account twice", func(t *testing.T) {
		t.Parallel()
		f := setup(t)
		a, err := f.s.ClaimMember(ctx, f.g, f.from.ID, NewAccount)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.db.ExecContext(ctx, "UPDATE members SET account_id = ? WHERE id = ?", a, f.into.ID); err == nil {
			t.Error("two members of one account in a group: want the index to refuse it")
		}
	})
}
