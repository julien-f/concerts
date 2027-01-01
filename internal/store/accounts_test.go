package store

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// TestMigrateAccounts: migration 0030 adds accounts without rewriting a row; existing members are
// unclaimed and existing push rows have no device.
func TestMigrateAccounts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ms, err := migrations()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(ms, func(m migration) bool { return m.name == "0030_accounts.sql" })
	if i < 0 {
		t.Fatal("no migration 0030_accounts.sql")
	}
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "old.db")+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrate(ctx, db, ms[:i]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO groups (id, name, secret_hash, created_at) VALUES (1, 'Potes', x'00', '2026-01-01T00:00:00Z');
		INSERT INTO members (id, group_id, name, name_key, created_at) VALUES
			(1, 1, 'Léa', 'léa', '2026-01-01T00:00:00Z'), (2, 1, 'Tom', 'tom', '2026-01-01T00:00:00Z');
		INSERT INTO push_subscriptions (group_id, member_id, endpoint, p256dh, auth, created_at, notified_until)
			VALUES (1, 1, 'https://push.example/1', x'01', x'02', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z');`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, db, ms[:i+1]); err != nil {
		t.Fatal(err)
	}
	var members, claimed, subs, devices int
	if err := db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM members), (SELECT count(account_id) FROM members),
		(SELECT count(*) FROM push_subscriptions), (SELECT count(device_id) FROM push_subscriptions)`).
		Scan(&members, &claimed, &subs, &devices); err != nil {
		t.Fatal(err)
	}
	if members != 2 || claimed != 0 || subs != 1 || devices != 0 {
		t.Errorf("%d members (%d claimed), %d subscriptions (%d with a device); want 2 (0), 1 (0)", members, claimed, subs, devices)
	}
}

// mustClaimed creates name in the group, claimed by accountID (NewAccount: a new one).
func mustClaimed(t *testing.T, s *Store, groupID int64, name string, accountID int64) Member {
	t.Helper()
	m, err := s.CreateMember(context.Background(), groupID, name, accountID)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func mustDevice(t *testing.T, s *Store, accountID int64) Device {
	t.Helper()
	token, err := s.addDevice(context.Background(), s.db, accountID)
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.DeviceAccount(context.Background(), token)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func mustSubscribeDevice(t *testing.T, s *Store, groupID, memberID, deviceID int64, endpoint string) {
	t.Helper()
	if err := s.Subscribe(context.Background(), deviceID, []PushTarget{{GroupID: groupID, MemberID: memberID}}, endpoint, []byte("key"), []byte("auth")); err != nil {
		t.Fatal(err)
	}
}

// endpoints lists the push rows' endpoints, sorted.
func endpoints(t *testing.T, s *Store) []string {
	t.Helper()
	eps, err := queryAll(context.Background(), s.db, func(e *string) []any { return []any{e} },
		"SELECT endpoint FROM push_subscriptions ORDER BY endpoint")
	if err != nil {
		t.Fatal(err)
	}
	return eps
}

func TestCreateMemberClaims(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g, other := mustGroup(t, s, "g", "s1"), mustGroup(t, s, "other", "s2")

	lea := mustClaimed(t, s, g.ID, "Léa", NewAccount)
	if lea.AccountID <= 0 {
		t.Fatalf("CreateMember(NewAccount) = %+v, want an account", lea)
	}
	if m, err := s.Member(ctx, g.ID, lea.ID); err != nil || m.AccountID != lea.AccountID {
		t.Errorf("Member = %+v, %v; want account %d", m, err, lea.AccountID)
	}
	if free := mustMember(t, s, g.ID, "Tom"); free.AccountID != 0 {
		t.Errorf("CreateMember(0) = %+v, want unclaimed", free)
	}
	// One member per account per group; another group is fine.
	if _, err := s.CreateMember(ctx, g.ID, "Léa bis", lea.AccountID); !errors.Is(err, ErrHasMember) {
		t.Errorf("second member of the account: err = %v, want ErrHasMember", err)
	}
	lea2 := mustClaimed(t, s, other.ID, "Léa", lea.AccountID)
	if gs, err := s.AccountGroups(ctx, lea.AccountID); err != nil || len(gs) != 2 || gs[0] != g || gs[1] != other {
		t.Errorf("AccountGroups = %v, %v; want [%v %v]", gs, err, g, other)
	}
	if m, err := s.AccountMember(ctx, other.ID, lea.AccountID); err != nil || m.ID != lea2.ID || m.Name != "Léa" {
		t.Errorf("AccountMember = %+v, %v; want %+v", m, err, lea2)
	}
	if _, err := s.AccountMember(ctx, g.ID, lea.AccountID+1); !errors.Is(err, ErrNotFound) {
		t.Errorf("AccountMember of an account without a member: err = %v, want ErrNotFound", err)
	}
	// A refused claim creates no account.
	before := count(t, s, "SELECT count(*) FROM accounts")
	// The existing member comes with its account, so the invitation can tell a claimed name.
	if m, err := s.CreateMember(ctx, g.ID, "léa", NewAccount); !errors.Is(err, ErrDuplicate) || m.AccountID != lea.AccountID {
		t.Errorf("duplicate name: %+v, %v; want ErrDuplicate with account %d", m, err, lea.AccountID)
	}
	if n := count(t, s, "SELECT count(*) FROM accounts"); n != before {
		t.Errorf("%d accounts after a refused claim, want %d", n, before)
	}
}

func TestClaimMember(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		// claim is called on a group with the claimed Léa and the unclaimed Tom.
		claim func(s *Store, g, other int64, lea, tom Member) (int64, error)
		want  error
	}{
		{"unclaimed, new account", func(s *Store, g, _ int64, _, tom Member) (int64, error) {
			return s.ClaimMember(ctx, g, tom.ID, NewAccount)
		}, nil},
		{"unclaimed, account of another group", func(s *Store, g, other int64, _, tom Member) (int64, error) {
			m, err := s.CreateMember(ctx, other, "Tom", NewAccount)
			if err != nil {
				return 0, err
			}
			return s.ClaimMember(ctx, g, tom.ID, m.AccountID)
		}, nil},
		{"claimed", func(s *Store, g, _ int64, lea, _ Member) (int64, error) {
			return s.ClaimMember(ctx, g, lea.ID, NewAccount)
		}, ErrTaken},
		{"account already in the group", func(s *Store, g, _ int64, lea, tom Member) (int64, error) {
			return s.ClaimMember(ctx, g, tom.ID, lea.AccountID)
		}, ErrHasMember},
		{"replayed claim", func(s *Store, g, _ int64, lea, _ Member) (int64, error) {
			return s.ClaimMember(ctx, g, lea.ID, lea.AccountID)
		}, ErrHasMember},
		{"member of another group", func(s *Store, _, other int64, _, tom Member) (int64, error) {
			return s.ClaimMember(ctx, other, tom.ID, NewAccount)
		}, ErrNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := openTest(t)
			g, other := mustGroup(t, s, "g", "s1"), mustGroup(t, s, "other", "s2")
			lea, tom := mustClaimed(t, s, g.ID, "Léa", NewAccount), mustMember(t, s, g.ID, "Tom")
			accounts := count(t, s, "SELECT count(*) FROM accounts")
			a, err := tc.claim(s, g.ID, other.ID, lea, tom)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if err != nil {
				if n := count(t, s, "SELECT count(*) FROM accounts"); n != accounts {
					t.Errorf("%d accounts after a refused claim, want %d", n, accounts)
				}
				return
			}
			if m, err := s.AccountMember(ctx, g.ID, a); err != nil || m.ID != tom.ID {
				t.Errorf("AccountMember = %+v, %v; want Tom", m, err)
			}
		})
	}
}

func TestClaimMemberConcurrent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g := mustGroup(t, s, "g", "s")
	tom := mustMember(t, s, g.ID, "Tom")
	errs := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := s.ClaimMember(ctx, g.ID, tom.ID, NewAccount)
			errs <- err
		}()
	}
	var won, taken int
	for range 2 {
		switch err := <-errs; {
		case err == nil:
			won++
		case errors.Is(err, ErrTaken):
			taken++
		default:
			t.Fatal(err)
		}
	}
	if won != 1 || taken != 1 {
		t.Errorf("%d won, %d taken; want 1, 1", won, taken)
	}
}

func TestDevices(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g := mustGroup(t, s, "g", "s")
	lea := mustClaimed(t, s, g.ID, "Léa", NewAccount)

	token, err := s.addDevice(ctx, s.db, lea.AccountID)
	if err != nil {
		t.Fatal(err)
	}
	if len(token) != 32 {
		t.Errorf("token %q: want 128 bits in hex", token)
	}
	d, err := s.DeviceAccount(ctx, token)
	if err != nil || d.AccountID != lea.AccountID || d.SeenOn != "" {
		t.Fatalf("DeviceAccount = %+v, %v", d, err)
	}
	if n := count(t, s, "SELECT count(*) FROM devices WHERE token_hash = ?", token); n != 0 {
		t.Error("the token is stored in clear")
	}
	if err := s.SetDeviceSeen(ctx, d.ID, "2026-01-03"); err != nil {
		t.Fatal(err)
	}
	if d, err := s.DeviceAccount(ctx, token); err != nil || d.SeenOn != "2026-01-03" {
		t.Errorf("after SetDeviceSeen: %+v, %v", d, err)
	}
	other := mustDevice(t, s, lea.AccountID)
	if n, err := s.AccountDevices(ctx, lea.AccountID); err != nil || n != 2 {
		t.Errorf("AccountDevices = %d, %v; want 2", n, err)
	}

	// A re-post fills the device of a row from before accounts, and keeps the member.
	mustSubscribeDevice(t, s, g.ID, lea.ID, 0, "https://push.example/1")
	mustSubscribeDevice(t, s, g.ID, lea.ID, d.ID, "https://push.example/1")
	mustSubscribeDevice(t, s, g.ID, lea.ID, other.ID, "https://push.example/2")
	if n := count(t, s, "SELECT count(*) FROM push_subscriptions WHERE endpoint = ? AND device_id = ? AND member_id = ?",
		"https://push.example/1", d.ID, lea.ID); n != 1 {
		t.Errorf("after a re-post: %d rows with the device, want 1", n)
	}

	// Deleting a device takes its push rows; the account's other device stays.
	if err := s.DeleteDevice(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeviceAccount(ctx, token); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted device: err = %v, want ErrNotFound", err)
	}
	if err := s.DeleteDevice(ctx, d.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted twice: err = %v, want ErrNotFound", err)
	}
	if n, err := s.AccountDevices(ctx, lea.AccountID); err != nil || n != 1 {
		t.Errorf("after DeleteDevice: AccountDevices = %d, %v; want 1", n, err)
	}
	if got := endpoints(t, s); !slices.Equal(got, []string{"https://push.example/2"}) {
		t.Errorf("push rows = %v, want the other device's", got)
	}
	if _, err := s.DeviceAccount(ctx, "unknown"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown token: err = %v, want ErrNotFound", err)
	}
}

func TestMigrateMembers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g1, g2, g3 := mustGroup(t, s, "g1", "s1"), mustGroup(t, s, "g2", "s2"), mustGroup(t, s, "g3", "s3")
	lea1, lea2 := mustMember(t, s, g1.ID, "Léa"), mustMember(t, s, g2.ID, "Léa")
	taken := mustClaimed(t, s, g3.ID, "Léa", NewAccount)
	tom1 := mustMember(t, s, g1.ID, "Tom")

	// Two unclaimed and one claimed: an account of two; a second member of g1 is skipped.
	token, err := s.MigrateMembers(ctx, []int64{lea1.ID, taken.ID, tom1.ID, lea2.ID, 999})
	if err != nil || token == "" {
		t.Fatalf("MigrateMembers = %q, %v", token, err)
	}
	d, err := s.DeviceAccount(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	gs, err := s.AccountGroups(ctx, d.AccountID)
	if err != nil || len(gs) != 2 || gs[0] != g1 || gs[1] != g2 {
		t.Errorf("AccountGroups = %v, %v; want [g1 g2]", gs, err)
	}
	if m, err := s.AccountMember(ctx, g1.ID, d.AccountID); err != nil || m.ID != lea1.ID {
		t.Errorf("AccountMember(g1) = %+v, %v; want Léa", m, err)
	}
	if m, err := s.Member(ctx, g3.ID, taken.ID); err != nil || m.AccountID != taken.AccountID {
		t.Errorf("claimed member = %+v, %v; want kept by its account", m, err)
	}

	// The same cookies again: nothing left, no account.
	accounts := count(t, s, "SELECT count(*) FROM accounts")
	if token, err := s.MigrateMembers(ctx, []int64{lea1.ID, taken.ID, lea2.ID}); err != nil || token != "" {
		t.Errorf("second MigrateMembers = %q, %v; want none", token, err)
	}
	if n := count(t, s, "SELECT count(*) FROM accounts"); n != accounts {
		t.Errorf("%d accounts, want %d", n, accounts)
	}
}

// codeBytes is what the random source gives for the code n.
func codeBytes(n uint64) []byte { return binary.BigEndian.AppendUint64(nil, n) }

func TestDeviceCodes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	now := fixedNow()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "test.db"), func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	g, other := mustGroup(t, s, "g", "s1"), mustGroup(t, s, "other", "s2")
	lea := mustClaimed(t, s, g.ID, "Léa", NewAccount)
	tom := mustClaimed(t, s, g.ID, "Tom", NewAccount)
	ana := mustClaimed(t, s, other.ID, "Ana", NewAccount)

	code, expires, err := s.NewDeviceCode(ctx, lea.AccountID, 10*time.Minute)
	if err != nil || len(code) != 6 || !expires.Equal(fixedNow().Add(10*time.Minute)) {
		t.Fatalf("NewDeviceCode = %q, %v, %v", code, expires, err)
	}
	if n := count(t, s, "SELECT count(*) FROM device_codes WHERE code_hash = ?", code); n != 0 {
		t.Error("the code is stored in clear")
	}
	// Another group's code is refused there, and stays usable.
	if _, _, err := s.UseDeviceCode(ctx, code, other.ID, 0); !errors.Is(err, ErrNotFound) {
		t.Errorf("code of another group: err = %v, want ErrNotFound", err)
	}
	// Valid up to the second before its expiry, once.
	now = expires.Add(-time.Second)
	if a, _, err := s.UseDeviceCode(ctx, code, g.ID, 0); err != nil || a != lea.AccountID {
		t.Errorf("UseDeviceCode = %d, %v; want %d", a, err, lea.AccountID)
	}
	if _, _, err := s.UseDeviceCode(ctx, code, g.ID, 0); !errors.Is(err, ErrNotFound) {
		t.Errorf("reused: err = %v, want ErrNotFound", err)
	}
	now = fixedNow()
	code, expires, err = s.NewDeviceCode(ctx, lea.AccountID, 10*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	now = expires
	if _, _, err := s.UseDeviceCode(ctx, code, g.ID, 0); !errors.Is(err, ErrNotFound) {
		t.Errorf("at expiry: err = %v, want ErrNotFound", err)
	}
	// Making a code deletes the expired ones; a second code replaces the first.
	if _, _, err := s.NewDeviceCode(ctx, ana.AccountID, time.Hour); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s, "SELECT count(*) FROM device_codes WHERE account_id = ?", lea.AccountID); n != 0 {
		t.Errorf("%d expired codes left, want 0", n)
	}
	first, _, err := s.NewDeviceCode(ctx, tom.AccountID, 10*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	second, _, err := s.NewDeviceCode(ctx, tom.AccountID, 10*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		if _, _, err := s.UseDeviceCode(ctx, first, g.ID, 0); !errors.Is(err, ErrNotFound) {
			t.Errorf("replaced code: err = %v, want ErrNotFound", err)
		}
	}
	if a, _, err := s.UseDeviceCode(ctx, second, g.ID, 0); err != nil || a != tom.AccountID {
		t.Errorf("second code: %d, %v; want %d", a, err, tom.AccountID)
	}

	// A collision draws again.
	s.rand = bytes.NewReader(codeBytes(123456))
	if code, _, err := s.NewDeviceCode(ctx, lea.AccountID, 10*time.Minute); err != nil || code != "123456" {
		t.Fatalf("NewDeviceCode = %q, %v; want 123456", code, err)
	}
	s.rand = bytes.NewReader(append(codeBytes(1_123_456), codeBytes(42)...))
	if code, _, err := s.NewDeviceCode(ctx, tom.AccountID, 10*time.Minute); err != nil || code != "000042" {
		t.Fatalf("after a collision: NewDeviceCode = %q, %v; want 000042", code, err)
	}
	s.rand = rand.Reader
	if a, _, err := s.UseDeviceCode(ctx, "123456", g.ID, 0); err != nil || a != lea.AccountID {
		t.Errorf("the first code: %d, %v; want %d", a, err, lea.AccountID)
	}
}

// failingReader makes the device token's draw fail, after a sign-in's other writes.
type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("no randomness") }

// TestSignInAtomic: a sign-in that cannot add its device leaves nothing behind: no claimed or created member,
// no account, the code unspent and the browser's previous device kept.
func TestSignInAtomic(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g := mustGroup(t, s, "g", "s")
	lea := mustClaimed(t, s, g.ID, "Léa", NewAccount)
	tom := mustMember(t, s, g.ID, "Tom")
	old := mustDevice(t, s, mustClaimed(t, s, mustGroup(t, s, "other", "s2").ID, "Ana", NewAccount).AccountID)
	code, _, err := s.NewDeviceCode(ctx, lea.AccountID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	accounts := count(t, s, "SELECT count(*) FROM accounts")

	s.rand = failingReader{}
	if _, err := s.ClaimMemberSignIn(ctx, g.ID, tom.ID, ""); err == nil {
		t.Error("ClaimMemberSignIn: no error")
	}
	if _, _, err := s.CreateMemberSignIn(ctx, g.ID, "Zoé", ""); err == nil {
		t.Error("CreateMemberSignIn: no error")
	}
	if _, _, err := s.UseDeviceCode(ctx, code, g.ID, old.ID); err == nil {
		t.Error("UseDeviceCode: no error")
	}
	if m, err := s.Member(ctx, g.ID, tom.ID); err != nil || m.AccountID != 0 {
		t.Errorf("Tom = %+v, %v; want unclaimed", m, err)
	}
	if _, err := s.MemberNamed(ctx, g.ID, "Zoé"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Zoé: err = %v, want ErrNotFound", err)
	}
	if n := count(t, s, "SELECT count(*) FROM accounts"); n != accounts {
		t.Errorf("%d accounts, want %d", n, accounts)
	}
	if n := count(t, s, "SELECT count(*) FROM devices WHERE account_id = ?", old.AccountID); n != 1 {
		t.Error("the previous device was deleted")
	}

	s.rand = rand.Reader
	a, token, err := s.UseDeviceCode(ctx, code, g.ID, old.ID)
	if err != nil || a != lea.AccountID {
		t.Fatalf("the code afterwards: %d, %v; want %d", a, err, lea.AccountID)
	}
	if d, err := s.DeviceAccount(ctx, token); err != nil || d.AccountID != lea.AccountID {
		t.Errorf("new device = %+v, %v; want on Léa's account", d, err)
	}
	if n := count(t, s, "SELECT count(*) FROM devices WHERE account_id = ?", old.AccountID); n != 0 {
		t.Error("the previous device was kept")
	}
	token, err = s.ClaimMemberSignIn(ctx, g.ID, tom.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if d, err := s.DeviceAccount(ctx, token); err != nil {
		t.Error(err)
	} else if m, err := s.AccountMember(ctx, g.ID, d.AccountID); err != nil || m.ID != tom.ID {
		t.Errorf("claim's device: member %+v, %v; want Tom", m, err)
	}
	m, token, err := s.CreateMemberSignIn(ctx, g.ID, "Zoé", "")
	if err != nil {
		t.Fatal(err)
	}
	if d, err := s.DeviceAccount(ctx, token); err != nil || d.AccountID != m.AccountID || m.AccountID == 0 {
		t.Errorf("create's device = %+v, %v; want on Zoé's new account %d", d, err, m.AccountID)
	}
}

func TestSignOut(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g1, g2 := mustGroup(t, s, "g1", "s1"), mustGroup(t, s, "g2", "s2")
	lea1 := mustClaimed(t, s, g1.ID, "Léa", NewAccount)
	lea2 := mustClaimed(t, s, g2.ID, "Léa", lea1.AccountID)
	tom := mustClaimed(t, s, g1.ID, "Tom", NewAccount)
	d1, d2 := mustDevice(t, s, lea1.AccountID), mustDevice(t, s, lea1.AccountID)
	tomDevice := mustDevice(t, s, tom.AccountID)
	mustSubscribeDevice(t, s, g1.ID, lea1.ID, d1.ID, "https://push.example/lea1")
	mustSubscribeDevice(t, s, g2.ID, lea2.ID, d2.ID, "https://push.example/lea2")
	mustSubscribeDevice(t, s, g2.ID, lea2.ID, 0, "https://push.example/lea-old")
	mustSubscribeDevice(t, s, g1.ID, tom.ID, tomDevice.ID, "https://push.example/tom")
	mustSubscribeDevice(t, s, g1.ID, tom.ID, 0, "https://push.example/tom-old")
	if _, _, err := s.NewDeviceCode(ctx, lea1.AccountID, time.Hour); err != nil {
		t.Fatal(err)
	}
	feeds := map[int64]string{}
	for _, m := range []struct {
		secret string
		id     int64
	}{{"s1", lea1.ID}, {"s2", lea2.ID}, {"s1", tom.ID}} {
		token, err := s.SetFeedToken(ctx, m.secret, m.id)
		if err != nil {
			t.Fatal(err)
		}
		feeds[m.id] = token
	}

	if err := s.SignOut(ctx, lea1.AccountID); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s, "SELECT count(*) FROM devices WHERE account_id = ?", lea1.AccountID); n != 0 {
		t.Errorf("%d devices left, want 0", n)
	}
	if n := count(t, s, "SELECT count(*) FROM device_codes"); n != 0 {
		t.Errorf("%d codes left, want 0", n)
	}
	if got, want := endpoints(t, s), []string{"https://push.example/tom", "https://push.example/tom-old"}; !slices.Equal(got, want) {
		t.Errorf("push rows = %v, want %v", got, want)
	}
	for _, m := range []struct {
		g, id   int64
		renewed bool
	}{{g1.ID, lea1.ID, true}, {g2.ID, lea2.ID, true}, {g1.ID, tom.ID, false}} {
		got, err := s.Member(ctx, m.g, m.id)
		if err != nil {
			t.Fatal(err)
		}
		if got.FeedToken == "" || (got.FeedToken != feeds[m.id]) != m.renewed {
			t.Errorf("member %d: feed %q (was %q), want renewed %v", m.id, got.FeedToken, feeds[m.id], m.renewed)
		}
	}
	// The members stay claimed: the operator then makes a code.
	if m, err := s.AccountMember(ctx, g1.ID, lea1.AccountID); err != nil || m.ID != lea1.ID {
		t.Errorf("AccountMember = %+v, %v", m, err)
	}
	if err := s.SignOut(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown account: err = %v, want ErrNotFound", err)
	}
}

func TestReleaseMember(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g := mustGroup(t, s, "g", "s")
	lea := mustClaimed(t, s, g.ID, "Léa", NewAccount)
	tom := mustClaimed(t, s, g.ID, "Tom", NewAccount)
	free := mustMember(t, s, g.ID, "Zoé")
	d := mustDevice(t, s, lea.AccountID)
	mustSubscribeDevice(t, s, g.ID, lea.ID, d.ID, "https://push.example/lea")
	mustSubscribeDevice(t, s, g.ID, lea.ID, 0, "https://push.example/lea-old")
	mustSubscribeDevice(t, s, g.ID, tom.ID, 0, "https://push.example/tom-old")
	feed, err := s.SetFeedToken(ctx, "s", lea.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetPushKinds(ctx, lea.ID, nil, true); err != nil { // « Rien pour ce groupe »
		t.Fatal(err)
	}

	if err := s.ReleaseMember(ctx, g.ID, "LÉA"); err != nil {
		t.Fatal(err)
	}
	m, err := s.Member(ctx, g.ID, lea.ID)
	if err != nil || m.AccountID != 0 || m.FeedToken == "" || m.FeedToken == feed {
		t.Errorf("released member = %+v, %v; want unclaimed with a new feed", m, err)
	}
	if got := endpoints(t, s); !slices.Equal(got, []string{"https://push.example/tom-old"}) {
		t.Errorf("push rows = %v, want Tom's only", got)
	}
	// The account keeps its device; the member is claimable again.
	if _, err := s.ClaimMember(ctx, g.ID, lea.ID, NewAccount); err != nil {
		t.Errorf("claim after release: %v", err)
	}
	// The new owner follows their account, not the previous owner's setting for the group.
	if m, err := s.Member(ctx, g.ID, lea.ID); err != nil || m.Override || !slices.Equal(m.PushKinds, []string{"todo", "added", "activity"}) {
		t.Errorf("reclaimed member = %+v, %v; want the account's kinds", m, err)
	}
	if n := count(t, s, "SELECT count(*) FROM devices WHERE id = ?", d.ID); n != 1 {
		t.Errorf("%d devices, want the old account's kept", n)
	}
	for name, want := range map[string]error{free.Name: ErrNotClaimed, "Nobody": ErrNotFound} {
		if err := s.ReleaseMember(ctx, g.ID, name); !errors.Is(err, want) {
			t.Errorf("ReleaseMember(%q) = %v, want %v", name, err, want)
		}
	}
}

// TestAccountWithoutMember: deleting an account's last member, or its group, leaves the account and
// its devices, harmless.
func TestAccountWithoutMember(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g1, g2 := mustGroup(t, s, "g1", "s1"), mustGroup(t, s, "g2", "s2")
	lea := mustClaimed(t, s, g1.ID, "Léa", NewAccount)
	mustClaimed(t, s, g2.ID, "Léa", lea.AccountID)
	d := mustDevice(t, s, lea.AccountID)

	if err := s.DeleteMember(ctx, g1.ID, "Léa"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.DeleteGroup(ctx, g2.ID, "g2"); err != nil {
		t.Fatal(err)
	}
	if gs, err := s.AccountGroups(ctx, lea.AccountID); err != nil || len(gs) != 0 {
		t.Errorf("AccountGroups = %v, %v; want none", gs, err)
	}
	if n := count(t, s, "SELECT count(*) FROM devices WHERE id = ?", d.ID); n != 1 {
		t.Errorf("%d devices, want 1", n)
	}
}

// TestJoinValueReused: a join value already used, past its replay window or for another group, makes a new
// account without one rather than failing on the unique index.
func TestJoinValueReused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	clock := fixedNow()
	s.now = func() time.Time { return clock }
	g, other := mustGroup(t, s, "g", "s"), mustGroup(t, s, "other", "s2")
	lea, _, err := s.CreateMemberSignIn(ctx, g.ID, "Léa", "v")
	if err != nil {
		t.Fatal(err)
	}
	ana, _, err := s.CreateMemberSignIn(ctx, other.ID, "Ana", "v")
	if err != nil || ana.AccountID == lea.AccountID {
		t.Errorf("another group: %+v, %v; want a new account", ana, err)
	}
	clock = clock.Add(joinReplay)
	tom := mustMember(t, s, g.ID, "Tom")
	if _, err := s.ClaimMemberSignIn(ctx, g.ID, tom.ID, "v"); err != nil {
		t.Errorf("after the window: %v", err)
	}
	if n := count(t, s, "SELECT count(*) FROM accounts WHERE join_hash IS NOT NULL"); n != 1 {
		t.Errorf("%d accounts with a join value, want 1", n)
	}
}

// TestAccountAnswers: the account's own answers in each of its groups, never another account's.
func TestAccountAnswers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	var groups []Group
	var lea, tom []Member
	account, tomAccount := NewAccount, NewAccount
	for i, name := range []string{"Les copains", "Les collègues"} {
		g, err := s.CreateGroup(ctx, name, fmt.Sprint("secret", i))
		if err != nil {
			t.Fatal(err)
		}
		l, err := s.CreateMember(ctx, g.ID, "Léa", account)
		if err != nil {
			t.Fatal(err)
		}
		m, err := s.CreateMember(ctx, g.ID, "Tom", tomAccount)
		if err != nil {
			t.Fatal(err)
		}
		account, tomAccount = l.AccountID, m.AccountID
		groups, lea, tom = append(groups, g), append(lea, l), append(tom, m)
	}
	answer := func(i int, m Member, artist, date, status string) int64 {
		t.Helper()
		id, err := s.CreateConcert(ctx, groups[i].ID, m.ID, Concert{Artist: artist, Date: date, Venue: "V"}, "2000-01-01")
		if err == nil {
			err = s.SetStatus(ctx, groups[i].ID, id, m.ID, status)
		}
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	answer(1, lea[1], "B", testToday, Going)
	answer(0, lea[0], "A", "2999-01-01", Interested)
	answer(0, lea[0], "Past", "2001-01-01", Going)
	answer(0, tom[0], "Tom's", testToday, Going)
	gone := answer(0, lea[0], "Deleted", testToday, Going)
	if err := s.DeleteConcert(ctx, groups[0].ID, lea[0].ID, gone); err != nil {
		t.Fatal(err)
	}
	as, err := s.AccountAnswers(ctx, account, testToday)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, a := range as {
		got = append(got, a.Group.Name+" "+a.Artist+" "+a.Status)
	}
	if want := []string{"Les collègues B going", "Les copains A interested"}; !slices.Equal(got, want) {
		t.Errorf("AccountAnswers = %q, want %q", got, want)
	}
}
