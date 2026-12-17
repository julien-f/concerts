package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
)

// TestMigrateAccountPush: migration 0034 gives each account its members' most frequent kinds, compared
// as sets, keeps the others as their group's own, and loses no answer nor push row.
func TestMigrateAccountPush(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, apply := migrateBefore(t, "0034_account_push.sql")
	const at = "'2026-01-01T00:00:00Z'"
	if _, err := db.ExecContext(ctx, `
		INSERT INTO groups (id, name, secret_hash, created_at) VALUES (1, 'A', x'01', `+at+`), (2, 'B', x'02', `+at+`), (3, 'C', x'03', `+at+`);
		INSERT INTO accounts (id, created_at) VALUES (1, `+at+`), (2, `+at+`), (3, `+at+`), (4, `+at+`), (5, `+at+`), (6, `+at+`);
		INSERT INTO members (id, group_id, name, name_key, created_at, account_id, push_kinds) VALUES
			-- equal sets in another order
			(1, 1, 'a1', 'a1', `+at+`, 1, 'added reminders tickets'), (2, 2, 'a1', 'a1', `+at+`, 1, 'added tickets reminders'),
			-- the most frequent set wins; one without « tickets » keeps its own
			(3, 1, 'a2', 'a2', `+at+`, 2, 'added reminders'), (4, 2, 'a2', 'a2', `+at+`, 2, 'added reminders tickets'),
			(5, 3, 'a2', 'a2', `+at+`, 2, 'reminders tickets added'),
			-- never none while a member has some
			(6, 1, 'a3', 'a3', `+at+`, 3, ''), (7, 2, 'a3', 'a3', `+at+`, 3, 'answers'),
			-- one member
			(8, 1, 'a4', 'a4', `+at+`, 4, 'after night'),
			-- a tie: the lowest member id
			(10, 1, 'a6', 'a6', `+at+`, 6, 'answers'), (11, 2, 'a6', 'a6', `+at+`, 6, 'joins'),
			-- unclaimed
			(9, 2, 'u', 'u', `+at+`, NULL, 'answers');
		INSERT INTO concerts (id, group_id, token, artist, date, venue, created_by, created_at)
			VALUES (1, 1, '0123456789abcdef01234567', 'A', '2026-03-14', 'V', 1, `+at+`);
		INSERT INTO statuses (concert_id, member_id, status) VALUES (1, 1, 'going'), (1, 3, 'interested');
		INSERT INTO push_subscriptions (group_id, member_id, endpoint, p256dh, auth, created_at, notified_until)
			VALUES (1, 3, 'https://push.example/1', x'01', x'02', `+at+`, `+at+`), (2, 9, 'https://push.example/2', x'01', x'02', `+at+`, `+at+`);`); err != nil {
		t.Fatal(err)
	}
	apply()
	rows := func(query string) string {
		t.Helper()
		xs, err := queryAll(ctx, db, func(s *string) []any { return []any{s} }, query)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%q", xs)
	}
	if got, want := rows("SELECT id || ':' || push_kinds FROM accounts ORDER BY id"),
		`["1:added reminders tickets" "2:added reminders tickets" "3:answers" "4:after night" "5:added reminders tickets" "6:answers"]`; got != want {
		t.Errorf("accounts:\n got %s\nwant %s", got, want)
	}
	if got, want := rows("SELECT id || ':' || coalesce(own_push_kinds, 'NULL') FROM members ORDER BY id"),
		`["1:NULL" "2:NULL" "3:added reminders" "4:NULL" "5:NULL" "6:" "7:NULL" "8:NULL" "9:NULL" "10:NULL" "11:joins"]`; got != want {
		t.Errorf("members' own kinds:\n got %s\nwant %s", got, want)
	}
	if got := rows("SELECT (SELECT count(*) FROM statuses) || ' ' || (SELECT count(*) FROM push_subscriptions)"); got != `["2 2"]` {
		t.Errorf("statuses and push rows: %s, want 2 2", got)
	}
}

// TestMigrateNotifyTodoInfo: migration 0035 rewrites every kinds list to todo plus the « Pour info » words,
// fills push_subscriptions.daily_on from the member's last reminder, and loses no answer nor push row.
func TestMigrateNotifyTodoInfo(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, apply := migrateBefore(t, "0035_notify_todo_info.sql")
	const at = "'2026-01-01T00:00:00Z'"
	lists := []string{"added reminders tickets", "added answers reminders tickets night", "answers joins", "joins", "affiche",
		"reminders", "night", "after", "tickets affiche night added answers", ""}
	if _, err := db.ExecContext(ctx, `INSERT INTO groups (id, name, secret_hash, created_at) VALUES (1, 'A', x'01', `+at+`)`); err != nil {
		t.Fatal(err)
	}
	for i, k := range lists {
		if _, err := db.ExecContext(ctx, `INSERT INTO accounts (id, created_at, push_kinds) VALUES (?1, `+at+`, ?2);
			INSERT INTO members (id, group_id, name, name_key, created_at, account_id, own_push_kinds) VALUES (?1, 1, ?3, ?3, `+at+`, ?1, ?2);`,
			i+1, k, fmt.Sprint("m", i)); err != nil {
			t.Fatal(err)
		}
	}
	seed := `
		-- following the account; with reminded_on today and two devices; with after_on only
		INSERT INTO members (id, group_id, name, name_key, created_at, own_push_kinds, reminded_on, after_on) VALUES
			(20, 1, 'n', 'n', ` + at + `, NULL, '2026-12-17', '2026-12-16'), (21, 1, 'o', 'o', ` + at + `, NULL, NULL, '2026-12-15');
		INSERT INTO concerts (id, group_id, token, artist, date, venue, created_by, created_at)
			VALUES (1, 1, '0123456789abcdef01234567', 'A', '2026-03-14', 'V', 20, ` + at + `);
		INSERT INTO statuses (concert_id, member_id, status) VALUES (1, 20, 'going'), (1, 21, 'interested');
		INSERT INTO push_subscriptions (id, group_id, member_id, endpoint, p256dh, auth, created_at, notified_until) VALUES
			(1, 1, 20, 'https://push.example/1', x'01', x'02', ` + at + `, ` + at + `),
			(2, 1, 20, 'https://push.example/2', x'01', x'02', ` + at + `, ` + at + `),
			(3, 1, 21, 'https://push.example/3', x'01', x'02', ` + at + `, ` + at + `),
			(4, 1, 1, 'https://push.example/4', x'01', x'02', ` + at + `, ` + at + `);`
	if _, err := db.ExecContext(ctx, seed); err != nil {
		t.Fatal(err)
	}
	apply()
	rows := func(query string) string {
		t.Helper()
		xs, err := queryAll(ctx, db, func(s *string) []any { return []any{s} }, query)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%q", xs)
	}
	const want = `["todo added" "todo added activity" "todo activity" "todo activity" "todo affiche" "todo" "todo" "todo" "todo added activity affiche" ""]`
	if got := rows("SELECT push_kinds FROM accounts ORDER BY id"); got != want {
		t.Errorf("accounts:\n got %s\nwant %s", got, want)
	}
	if got := rows("SELECT own_push_kinds FROM members WHERE id < 20 ORDER BY id"); got != want {
		t.Errorf("members' own kinds:\n got %s\nwant %s", got, want)
	}
	if got := rows("SELECT coalesce(own_push_kinds, 'NULL') FROM members WHERE id >= 20 ORDER BY id"); got != `["NULL" "NULL"]` {
		t.Errorf("members following their account: %s", got)
	}
	if got, want := rows("SELECT id || ':' || coalesce(daily_on, 'NULL') FROM push_subscriptions ORDER BY id"),
		`["1:2026-12-17" "2:2026-12-17" "3:2026-12-15" "4:NULL"]`; got != want {
		t.Errorf("daily_on:\n got %s\nwant %s", got, want)
	}
	if got := rows("SELECT (SELECT count(*) FROM statuses) || ' ' || (SELECT count(*) FROM push_subscriptions)"); got != `["2 4"]` {
		t.Errorf("statuses and push rows: %s, want 2 4", got)
	}
	if got := rows("SELECT \"table\" FROM pragma_foreign_key_check"); got != "[]" {
		t.Errorf("foreign key violations: %s", got)
	}
	if got := rows("SELECT name FROM pragma_table_info('members') WHERE name IN ('reminded_on', 'after_on')"); got != "[]" {
		t.Errorf("members still has %s", got)
	}
}

// migrateBefore returns a database migrated up to the migration name, excluded, and apply, which runs it.
func migrateBefore(t *testing.T, name string) (db *sql.DB, apply func()) {
	t.Helper()
	ctx := context.Background()
	ms, err := migrations()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(ms, func(m migration) bool { return m.name == name })
	if i < 0 {
		t.Fatal("no migration " + name)
	}
	db, err = sql.Open("sqlite", filepath.Join(t.TempDir(), "old.db")+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrate(ctx, db, ms[:i]); err != nil {
		t.Fatal(err)
	}
	return db, func() {
		t.Helper()
		if err := migrate(ctx, db, ms[:i+1]); err != nil {
			t.Fatal(err)
		}
	}
}

// accountPushFixture: account A with members a1 in g1 and a2 in g2 and devices d1, d2; account B with b2 in g2 and device db.
type accountPushFixture struct {
	s              *Store
	g1, g2         int64
	a1, a2, b2     Member
	d1, d2, db     Device
	key, auth      []byte
	accountA, accB int64
}

func newAccountPush(t *testing.T) accountPushFixture {
	t.Helper()
	s := openTest(t)
	f := accountPushFixture{s: s, g1: mustGroup(t, s, "Potes", "s1").ID, g2: mustGroup(t, s, "Collègues", "s2").ID,
		key: []byte("key"), auth: []byte("auth")}
	f.a1 = mustClaimed(t, s, f.g1, "Léa", NewAccount)
	f.accountA = f.a1.AccountID
	f.a2 = mustClaimed(t, s, f.g2, "Léa", f.accountA)
	f.b2 = mustClaimed(t, s, f.g2, "Tom", NewAccount)
	f.accB = f.b2.AccountID
	f.d1, f.d2, f.db = mustDevice(t, s, f.accountA), mustDevice(t, s, f.accountA), mustDevice(t, s, f.accB)
	return f
}

// devices lists endpoint's rows as "group:device", device 0 for none, by group.
func (f accountPushFixture) devices(t *testing.T, endpoint string) string {
	t.Helper()
	xs, err := queryAll(context.Background(), f.s.db, func(s *string) []any { return []any{s} },
		"SELECT group_id || ':' || coalesce(device_id, 0) FROM push_subscriptions WHERE endpoint = ? ORDER BY group_id", endpoint)
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprint(xs)
}

func TestSubscribeGroups(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAccountPush(t)
	both := []PushTarget{{f.g1, f.a1.ID}, {f.g2, f.a2.ID}}
	if err := f.s.Subscribe(ctx, f.d1.ID, both, "https://push.example/a", f.key, f.auth); err != nil {
		t.Fatal(err)
	}
	if got, want := f.devices(t, "https://push.example/a"), fmt.Sprintf("[%d:%d %d:%d]", f.g1, f.d1.ID, f.g2, f.d1.ID); got != want {
		t.Errorf("rows %s, want %s", got, want)
	}

	// The 11th device of a2 refuses the whole tap, naming g2.
	for i := range MaxSubscriptions - 1 {
		mustSubscribeDevice(t, f.s, f.g2, f.a2.ID, 0, fmt.Sprint("https://push.example/", i))
	}
	err := f.s.Subscribe(ctx, f.d2.ID, both, "https://push.example/b", f.key, f.auth)
	var limit *LimitError
	if !errors.As(err, &limit) || limit.GroupID != f.g2 || !errors.Is(err, ErrLimit) {
		t.Fatalf("Subscribe at the limit = %v, want a LimitError for group %d", err, f.g2)
	}
	if got := f.devices(t, "https://push.example/b"); got != "[]" {
		t.Errorf("rows after a refused tap: %s, want none", got)
	}
}

func TestRefresh(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAccountPush(t)
	s := f.s
	refresh := func(device Device, endpoint string) error {
		return s.Refresh(ctx, f.accountA, device.ID, PushTarget{f.g2, f.a2.ID}, endpoint, f.key, f.auth)
	}

	// A group joined later follows this device's subscription.
	mustSubscribeDevice(t, s, f.g1, f.a1.ID, f.d1.ID, "https://push.example/mine")
	if err := refresh(f.d1, "https://push.example/mine"); err != nil {
		t.Fatal(err)
	}
	if got, want := f.devices(t, "https://push.example/mine"), fmt.Sprintf("[%d:%d %d:%d]", f.g1, f.d1.ID, f.g2, f.d1.ID); got != want {
		t.Errorf("after refresh: %s, want %s", got, want)
	}

	// Not from rows of another device of the account, nor only another account's, nor none.
	mustSubscribeDevice(t, s, f.g1, f.a1.ID, f.d1.ID, "https://push.example/d1")
	mustSubscribeDevice(t, s, f.g2, f.b2.ID, f.db.ID, "https://push.example/tom")
	for _, ep := range []string{"https://push.example/d1", "https://push.example/tom", "https://push.example/none"} {
		if err := refresh(f.d2, ep); !errors.Is(err, ErrNotFound) {
			t.Errorf("refresh of %s from d2: %v, want ErrNotFound", ep, err)
		}
	}
	if got, want := f.devices(t, "https://push.example/tom"), fmt.Sprintf("[%d:%d]", f.g2, f.db.ID); got != want {
		t.Errorf("another account's row after a refused refresh: %s, want %s", got, want)
	}

	// A row from before accounts, of the account's member, is this device's: it gets its id, and no other
	// endpoint's such row does.
	mustSubscribeDevice(t, s, f.g1, f.a1.ID, 0, "https://push.example/old")
	mustSubscribeDevice(t, s, f.g1, f.a1.ID, 0, "https://push.example/other")
	if err := refresh(f.d2, "https://push.example/old"); err != nil {
		t.Fatal(err)
	}
	if got, want := f.devices(t, "https://push.example/old"), fmt.Sprintf("[%d:%d %d:%d]", f.g1, f.d2.ID, f.g2, f.d2.ID); got != want {
		t.Errorf("legacy row after refresh: %s, want %s", got, want)
	}
	if got, want := f.devices(t, "https://push.example/other"), fmt.Sprintf("[%d:0]", f.g1); got != want {
		t.Errorf("another endpoint's legacy row: %s, want %s", got, want)
	}
	// Another account's row from before accounts does not count.
	mustSubscribeDevice(t, s, f.g2, f.b2.ID, 0, "https://push.example/tom-old")
	if err := refresh(f.d1, "https://push.example/tom-old"); !errors.Is(err, ErrNotFound) {
		t.Errorf("refresh of another account's legacy row: %v, want ErrNotFound", err)
	}

	// Turning off deletes the endpoint's rows of this device and of the account's members, none included,
	// never another account's: knowing an endpoint must not cut someone off elsewhere.
	g3, g4 := mustGroup(t, s, "Voisins", "s3").ID, mustGroup(t, s, "Famille", "s4").ID
	tom3, tom4 := mustClaimed(t, s, g3, "Tom", f.accB), mustClaimed(t, s, g4, "Tom", f.accB)
	mustSubscribeDevice(t, s, f.g1, f.a1.ID, f.d1.ID, "https://push.example/mixed")
	mustSubscribeDevice(t, s, f.g2, f.a2.ID, 0, "https://push.example/mixed")
	mustSubscribeDevice(t, s, g3, tom3.ID, f.db.ID, "https://push.example/mixed")
	mustSubscribeDevice(t, s, g4, tom4.ID, 0, "https://push.example/mixed")
	if err := s.Unsubscribe(ctx, f.accountA, f.d1.ID, "https://push.example/mixed"); err != nil {
		t.Fatal(err)
	}
	if got, want := f.devices(t, "https://push.example/mixed"), fmt.Sprintf("[%d:%d %d:0]", g3, f.db.ID, g4); got != want {
		t.Errorf("after Unsubscribe: %s, want %s, the other account's", got, want)
	}
}

func TestPushKinds(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAccountPush(t)
	s := f.s
	u := mustMember(t, s, f.g1, "Zoé")
	kinds := func(groupID int64, m Member) string {
		t.Helper()
		got, err := s.Member(ctx, groupID, m.ID)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprint(got.PushKinds, got.Override)
	}
	set := func(m Member, own bool, ks ...string) {
		t.Helper()
		if err := s.SetPushKinds(ctx, m.ID, ks, own); err != nil {
			t.Fatal(err)
		}
	}
	for _, step := range []struct {
		do     func()
		a1, a2 string
	}{
		{func() {}, "[added reminders tickets] false", "[added reminders tickets] false"},
		{func() { set(f.a1, false, "answers") }, "[answers] false", "[answers] false"},
		{func() { set(f.a2, true) }, "[answers] false", "[] true"}, // « Rien pour ce groupe », not the account's
		{func() { set(f.a1, false, "added") }, "[added] false", "[] true"},
		{func() { set(f.a2, true, "after") }, "[added] false", "[after] true"},
		{func() { set(f.a2, false, "joins") }, "[joins] false", "[joins] false"}, // back to the account's
	} {
		step.do()
		if got1, got2 := kinds(f.g1, f.a1), kinds(f.g2, f.a2); got1 != step.a1 || got2 != step.a2 {
			t.Errorf("a1 %s, a2 %s; want %s, %s", got1, got2, step.a1, step.a2)
		}
	}
	if got := kinds(f.g1, u); got != "[added reminders tickets] false" {
		t.Errorf("unclaimed: %s, want the default", got)
	}
	if err := s.SetPushKinds(ctx, u.ID, []string{"answers"}, false); !errors.Is(err, ErrNotClaimed) {
		t.Errorf("account's kinds of an unclaimed member: %v, want ErrNotClaimed", err)
	}
	set(u, true, "answers")
	if got := kinds(f.g1, u); got != "[answers] true" {
		t.Errorf("unclaimed with its own: %s", got)
	}
	for _, own := range []bool{true, false} {
		if err := s.SetPushKinds(ctx, u.ID+100, nil, own); !errors.Is(err, ErrNotFound) {
			t.Errorf("unknown member (own %v): %v, want ErrNotFound", own, err)
		}
	}

	// The notifier and list-members read the same.
	set(f.a2, true)
	mustSubscribeDevice(t, s, f.g2, f.a2.ID, f.d1.ID, "https://push.example/a2")
	mustSubscribeDevice(t, s, f.g2, f.b2.ID, f.db.ID, "https://push.example/b2")
	subs, err := s.Subscriptions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, sub := range subs {
		got = append(got, fmt.Sprint(sub.MemberID, sub.Kinds))
	}
	if want := []string{fmt.Sprint(f.a2.ID, " []"), fmt.Sprint(f.b2.ID, " [added reminders tickets]")}; !slices.Equal(got, want) {
		t.Errorf("Subscriptions' kinds %q, want %q", got, want)
	}
	sums, err := s.MemberSummaries(ctx, f.g1)
	if err != nil {
		t.Fatal(err)
	}
	if len(sums) != 2 || sums[0].PushKinds != "joins" || sums[1].PushKinds != "answers" {
		t.Errorf("MemberSummaries = %+v, want joins (Léa, the account's), answers (Zoé's own)", sums)
	}
}

// A merge keeps the kept member's own kinds, or its following the account; the merged one's own kinds go.
func TestMergeKinds(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tc := range []struct {
		name          string
		fromOwn, into string // into's own kinds, "" for NULL
		want          string // the kept member's effective kinds
		override      bool
	}{
		{"kept override", "", "added", "added", true},
		{"merged override dropped", "answers", "", "after", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := openTest(t)
			g := mustGroup(t, s, "Potes", "s").ID
			from := mustClaimed(t, s, g, "Lea", NewAccount)
			into := mustMember(t, s, g, "Léa B.")
			mustExec(t, s, "UPDATE accounts SET push_kinds = 'after' WHERE id = ?", from.AccountID)
			mustExec(t, s, "UPDATE members SET own_push_kinds = nullif(?, '') WHERE id = ?", tc.fromOwn, from.ID)
			mustExec(t, s, "UPDATE members SET own_push_kinds = nullif(?, '') WHERE id = ?", tc.into, into.ID)
			merged, err := s.MergeMembers(ctx, g, "Lea", "Léa B.")
			if err != nil {
				t.Fatal(err)
			}
			m, err := s.Member(ctx, g, into.ID)
			if err != nil || merged.PushKinds != tc.want || fmt.Sprint(m.PushKinds) != "["+tc.want+"]" || m.Override != tc.override {
				t.Errorf("Merged %q, Member %+v, %v; want %q, override %v", merged.PushKinds, m, err, tc.want, tc.override)
			}
		})
	}
}
