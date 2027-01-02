package store

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// changesEnv is a clocked group with Léa, Tom and Ana; today is the clock's date (UTC, near enough to Paris here).
type changesEnv struct {
	t             *testing.T
	s             *Store
	now           *time.Time
	g             int64
	lea, tom, ana int64
}

const changesToday = "2026-12-14"

func newChangesEnv(t *testing.T) *changesEnv {
	t.Helper()
	s, now := openClocked(t)
	e := &changesEnv{t: t, s: s, now: now, g: mustGroup(t, s, "Potes", "s").ID}
	e.lea, e.tom, e.ana = mustMember(t, s, e.g, "Léa").ID, mustMember(t, s, e.g, "Tom").ID, mustMember(t, s, e.g, "Ana").ID
	return e
}

// tick moves the clock a minute on and returns the new time.
func (e *changesEnv) tick() time.Time {
	*e.now = e.now.Add(time.Minute)
	return *e.now
}

func (e *changesEnv) concert(artist string) int64 {
	e.t.Helper()
	return mustConcert(e.t, e.s, e.g, e.ana, Concert{Artist: artist, Date: "2027-01-10", Venue: "V"}, changesToday)
}

func (e *changesEnv) answer(member, concert int64, status string) {
	e.t.Helper()
	if err := e.s.SetStatus(context.Background(), e.g, concert, member, status); err != nil {
		e.t.Fatal(err)
	}
}

// update replaces concert's fields by member's edit, changing only what edit sets on its current ones.
func (e *changesEnv) update(member, concert int64, edit func(*Concert)) {
	e.t.Helper()
	c, err := e.s.Concert(context.Background(), e.g, concert)
	if err != nil {
		e.t.Fatal(err)
	}
	edit(&c)
	if _, err := e.s.UpdateConcert(context.Background(), e.g, member, concert, c, changesToday); err != nil {
		e.t.Fatal(err)
	}
}

// moved reads concert's moved_at (relative to start, in minutes, "-" if NULL), moved_by (0: NULL) and moved_by_sync.
func (e *changesEnv) moved(concert int64, start time.Time) string {
	e.t.Helper()
	var at string
	var by int64
	var sync bool
	if err := e.s.db.QueryRow("SELECT coalesce(moved_at, ''), coalesce(moved_by, 0), moved_by_sync FROM concerts WHERE id = ?",
		concert).Scan(&at, &by, &sync); err != nil {
		e.t.Fatal(err)
	}
	if at == "" {
		return fmt.Sprintf("- %d %v", by, sync)
	}
	tm, err := time.Parse(time.RFC3339, at)
	if err != nil {
		e.t.Fatal(err)
	}
	return fmt.Sprintf("%v %d %v", tm.Sub(start), by, sync)
}

// changes lists Changes for member over (from, to] as « kind artist status by », by "" for none.
func (e *changesEnv) changes(member int64, from, to time.Time, bySync bool) string {
	e.t.Helper()
	cs, err := e.s.Changes(context.Background(), e.g, member, from, to, changesToday, bySync)
	if err != nil {
		e.t.Fatal(err)
	}
	var out []string
	for _, c := range cs {
		out = append(out, strings.TrimSpace(c.Kind+" "+c.Artist+" "+c.Status+" "+c.Member))
	}
	return strings.Join(out, ", ")
}

// Both account inserts give a new account DefaultPushKinds, not the column's default.
func TestNewAccountKinds(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g := mustGroup(t, s, "Potes", "s")
	mustClaimed(t, s, g.ID, "Léa", NewAccount)
	tom := mustMember(t, s, g.ID, "Tom")
	if _, err := s.MigrateMembers(ctx, []int64{tom.ID}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s, "SELECT count(*) FROM accounts WHERE push_kinds = ?", DefaultPushKinds); n != 2 {
		t.Errorf("%d of 2 new accounts with %q", n, DefaultPushKinds)
	}
}

// Activity: others' answers on concerts I go to or am interested in, not on one I only added.
func TestActivity(t *testing.T) {
	t.Parallel()
	e := newChangesEnv(t)
	going, interested, other := e.concert("Going"), e.concert("Interested"), e.concert("Other")
	added := mustConcert(t, e.s, e.g, e.lea, Concert{Artist: "Added", Date: "2027-01-10", Venue: "V"}, changesToday)
	e.answer(e.lea, going, Going)
	e.answer(e.lea, interested, Interested)
	from := e.tick()
	e.tick()
	for _, c := range []int64{going, interested, other, added} {
		e.answer(e.tom, c, Going)
	}
	evs, err := e.s.Activity(context.Background(), e.g, e.lea, from, e.tick(), changesToday)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, ev := range evs {
		got = append(got, ev.Artist)
	}
	if fmt.Sprint(got) != "[Going Interested]" {
		t.Errorf("Activity = %v, want [Going Interested]", got)
	}
}

// A member's edit records a move only when the date, time or venue really change.
func TestMovedByMember(t *testing.T) {
	t.Parallel()
	e := newChangesEnv(t)
	start := *e.now
	c := e.concert("Pomme")
	e.tick()
	e.update(e.tom, c, func(c *Concert) { c.Artist = "Pomme et Zaz" })
	if got := e.moved(c, start); got != "- 0 false" {
		t.Errorf("after an artist edit: %s, want no move", got)
	}
	e.tick()
	e.update(e.tom, c, func(c *Concert) { c.Time = "20:00" })
	if got, want := e.moved(c, start), fmt.Sprintf("2m0s %d false", e.tom); got != want {
		t.Errorf("after a time edit: %s, want %s", got, want)
	}
	e.tick()
	e.update(e.lea, c, func(c *Concert) { c.Time = "" })
	if got, want := e.moved(c, start), fmt.Sprintf("3m0s %d false", e.lea); got != want {
		t.Errorf("after the time removed: %s, want %s", got, want)
	}
}

// The sync records a move only when the date, time or venue change, never on a row a member edited; the
// last writer's columns stay.
func TestMovedBySync(t *testing.T) {
	t.Parallel()
	e := newChangesEnv(t)
	start := *e.now
	a := ev("a", "A", "2027-01-10")
	mustApply(t, e.s, e.g, "src", changesToday, a)
	id := importedID(t, e.s, e.g, "src", "a")
	e.tick()
	a.TicketURL = "https://tickets.example/a"
	if n := mustApply(t, e.s, e.g, "src", changesToday, a); n.Updated != 1 {
		t.Fatalf("link change: %+v", n)
	}
	if got := e.moved(id, start); got != "- 0 false" {
		t.Errorf("after a link change: %s, want no move", got)
	}
	e.tick()
	a.Date = "2027-01-11"
	mustApply(t, e.s, e.g, "src", changesToday, a)
	if got := e.moved(id, start); got != "2m0s 0 true" {
		t.Errorf("after a sync move: %s, want 2m0s 0 true", got)
	}

	// Then a member's move: theirs.
	e.tick()
	e.update(e.tom, id, func(c *Concert) { c.Venue = "W" })
	if got, want := e.moved(id, start), fmt.Sprintf("3m0s %d false", e.tom); got != want {
		t.Errorf("sync then member: %s, want %s", got, want)
	}
	// The edited row is the group's: the sync skips it.
	e.tick()
	a.Date = "2027-01-12"
	if n := mustApply(t, e.s, e.g, "src", changesToday, a); n.Kept != 1 {
		t.Errorf("sync of an edited row: %+v, want kept", n)
	}
	if got, want := e.moved(id, start), fmt.Sprintf("3m0s %d false", e.tom); got != want {
		t.Errorf("after a skipped sync: %s, want %s", got, want)
	}
	// Member then sync: only reachable once the member's revisions are gone, the row the venue's again.
	mustExec(t, e.s, "DELETE FROM concert_revisions WHERE concert_id = ?", id)
	e.tick()
	mustApply(t, e.s, e.g, "src", changesToday, a)
	if got := e.moved(id, start); got != "5m0s 0 true" {
		t.Errorf("member then sync: %s, want 5m0s 0 true", got)
	}
}

func TestChanges(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newChangesEnv(t)
	going, interested, nobody, past, mine := e.concert("Going"), e.concert("Interested"), e.concert("Nobody"), e.concert("Past"), e.concert("Mine")
	e.answer(e.lea, going, Going)
	e.answer(e.lea, interested, Interested)
	e.answer(e.lea, past, Going)
	e.answer(e.lea, mine, Going)
	from := e.tick()
	e.tick()
	later := func(c *Concert) { c.Date = "2027-01-20" }
	e.update(e.tom, going, later)
	e.update(e.tom, interested, later)
	e.update(e.tom, nobody, later)
	e.update(e.tom, past, func(c *Concert) { c.Date = "2026-12-01" })
	e.update(e.lea, mine, later)
	to := e.tick()
	if got, want := e.changes(e.lea, from, to, false), "moved Going going Tom, moved Interested interested Tom"; got != want {
		t.Errorf("moves:\n got %s\nwant %s", got, want)
	}
	if got := e.changes(e.lea, from, to, true); got != "" {
		t.Errorf("the sync's moves: %s, want none", got)
	}
	if got := e.changes(e.tom, from, to, false); got != "" {
		t.Errorf("the author's: %s, want none", got)
	}

	// Moved then deleted: the deletion only, while it stays deleted.
	if err := e.s.DeleteConcert(ctx, e.g, e.tom, going); err != nil {
		t.Fatal(err)
	}
	deletedAt := e.tick()
	if got, want := e.changes(e.lea, from, deletedAt, false), "moved Interested interested Tom, deleted Going going Tom"; got != want {
		t.Errorf("after a deletion:\n got %s\nwant %s", got, want)
	}
	// Restored before any run: nothing either way.
	if err := e.s.RestoreConcert(ctx, e.g, e.ana, going, changesToday); err != nil {
		t.Fatal(err)
	}
	restoredAt := e.tick()
	if got, want := e.changes(e.lea, from, restoredAt, false), "moved Going going Tom, moved Interested interested Tom"; got != want {
		t.Errorf("deleted then restored in one window:\n got %s\nwant %s", got, want)
	}
	if n := count(t, e.s, "SELECT count(*) FROM concerts WHERE id = ? AND restored_from = ? AND restored_by = ?",
		going, utc(deletedAt.Add(-time.Minute)), e.ana); n != 1 {
		t.Error("restored_from or restored_by not recorded")
	}
	// A deletion told, then restored: the restore.
	if err := e.s.DeleteConcert(ctx, e.g, e.tom, interested); err != nil {
		t.Fatal(err)
	}
	told := e.tick()
	e.tick()
	if err := e.s.RestoreConcert(ctx, e.g, e.ana, interested, changesToday); err != nil {
		t.Fatal(err)
	}
	if got, want := e.changes(e.lea, told, e.tick(), false), "restored Interested interested Ana"; got != want {
		t.Errorf("a told deletion restored:\n got %s\nwant %s", got, want)
	}
}

// A merge moves a change's author: still excluded.
func TestChangesAfterMerge(t *testing.T) {
	t.Parallel()
	e := newChangesEnv(t)
	c := e.concert("Pomme")
	e.answer(e.tom, c, Going)
	from := e.tick()
	e.tick()
	e.update(e.lea, c, func(c *Concert) { c.Venue = "W" })
	to := e.tick()
	if got := e.changes(e.tom, from, to, false); got != "moved Pomme going Léa" {
		t.Fatalf("before the merge: %q", got)
	}
	if _, err := e.s.MergeMembers(context.Background(), e.g, "Léa", "Tom"); err != nil {
		t.Fatal(err)
	}
	if got := e.changes(e.tom, from, to, false); got != "" {
		t.Errorf("after merging the author in: %q, want none", got)
	}
}

// What the sync fills in is no move, or everyone who answered would be told: a time the venue now
// gives, a town replaced by its hall. Another hall or time is one.
func TestSyncFillIsNoMove(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		edit func(*Event)
		want bool
	}{
		{"time filled", func(e *Event) { e.Time = "20:00" }, false},
		{"town replaced by its hall, time filled", func(e *Event) { e.Venue, e.Address, e.Time = "Le Summum", "Grenoble", "20:00" }, false},
		{"hall replaced by another", func(e *Event) { e.Venue, e.Address = "La Face B", "42 boulevard Clemenceau, 38100 Grenoble" }, true},
		{"time filled, another date", func(e *Event) { e.Date, e.Time = "2027-01-11", "20:00" }, true},
	} {
		e := newChangesEnv(t)
		a := ev("a", "A", "2027-01-10")
		a.Venue = "Grenoble"
		mustApply(t, e.s, e.g, "src", changesToday, a)
		e.tick()
		tt.edit(&a)
		if n := mustApply(t, e.s, e.g, "src", changesToday, a); n.Updated != 1 {
			t.Fatalf("%s: %+v, want an update", tt.name, n)
		}
		if got := e.moved(importedID(t, e.s, e.g, "src", "a"), *e.now) != "- 0 false"; got != tt.want {
			t.Errorf("%s: a move: %v, want %v", tt.name, got, tt.want)
		}
	}
}

// The sync's moves, apart: Member "" for the venue.
func TestChangesBySync(t *testing.T) {
	t.Parallel()
	e := newChangesEnv(t)
	a := ev("a", "A", "2027-01-10")
	a.Time = "20:00"
	mustApply(t, e.s, e.g, "src", changesToday, a)
	id := importedID(t, e.s, e.g, "src", "a")
	e.answer(e.lea, id, Interested)
	from := e.tick()
	e.tick()
	a.Time = "21:00"
	mustApply(t, e.s, e.g, "src", changesToday, a)
	to := e.tick()
	if got := e.changes(e.lea, from, to, true); got != "moved A interested" {
		t.Errorf("by sync: %q, want moved A interested", got)
	}
	if got := e.changes(e.lea, from, to, false); got != "" {
		t.Errorf("by members: %q, want none", got)
	}
}

// A page load's Refresh by the same member keeps daily_on; the phone changing hands clears it.
func TestSubscribeDailyOn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAccountPush(t)
	const ep = "https://push.example/a"
	mustSubscribeDevice(t, f.s, f.g1, f.a1.ID, f.d1.ID, ep)
	mustExec(t, f.s, "UPDATE push_subscriptions SET daily_on = '2026-12-17'")
	dailyOn := func() string {
		t.Helper()
		var d string
		if err := f.s.db.QueryRow("SELECT coalesce(daily_on, 'NULL') FROM push_subscriptions WHERE endpoint = ?", ep).Scan(&d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	if err := f.s.Refresh(ctx, f.accountA, f.d1.ID, PushTarget{f.g1, f.a1.ID}, ep, f.key, f.auth); err != nil {
		t.Fatal(err)
	}
	if got := dailyOn(); got != "2026-12-17" {
		t.Errorf("after a Refresh: %s, want kept", got)
	}
	zoe := mustMember(t, f.s, f.g1, "Zoé")
	mustSubscribe(t, f.s, f.g1, zoe.ID, ep)
	if got := dailyOn(); got != "NULL" {
		t.Errorf("after another member's subscribe: %s, want NULL", got)
	}
}
