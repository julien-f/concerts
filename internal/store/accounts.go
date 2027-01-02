package store

import (
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

var (
	// ErrTaken is returned when a member is already claimed by an account.
	ErrTaken = errors.New("member already claimed")
	// ErrHasMember is returned when the account already has a member in the group.
	ErrHasMember = errors.New("account already in the group")
	// ErrNotClaimed is returned when a member has no account.
	ErrNotClaimed = errors.New("member not claimed")
)

// NewAccount, as an accountID, asks CreateMember or ClaimMember for a new account, created in the
// same transaction as the claim.
const NewAccount int64 = -1

// Device is a browser signed in to an account.
type Device struct {
	ID, AccountID int64
	SeenOn        string // Paris date of the cookie's last refresh, "" if none
}

// randomHex returns n bytes of s.rand in hex.
func (s *Store) randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := io.ReadFull(s.rand, b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// execer is a *sql.DB or a *sql.Tx.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func (s *Store) insertID(ctx context.Context, q execer, query string, args ...any) (int64, error) {
	res, err := q.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// account resolves accountID for a claim in groupID within tx: NewAccount creates one, made by a join
// sending joinHash (nil: none), 0 stays 0 (unclaimed), any other is refused with ErrHasMember if it already
// has a member there.
func (s *Store) account(ctx context.Context, tx *sql.Tx, groupID, accountID int64, joinHash []byte) (int64, error) {
	switch accountID {
	case 0:
		return 0, nil
	case NewAccount:
		return s.insertID(ctx, tx, "INSERT INTO accounts (created_at, join_hash, push_kinds) VALUES (?, ?, ?)", s.timestamp(), joinHash, DefaultPushKinds)
	}
	var has bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM members WHERE group_id = ? AND account_id = ?)",
		groupID, accountID).Scan(&has); err != nil {
		return 0, err
	}
	if has {
		return 0, ErrHasMember
	}
	return accountID, nil
}

// joinReplay is how long a join's value signs in again to the account it made: on a slow network a double
// tap cancels the first join, whose response (the account cookie) is lost while its claim committed.
const joinReplay = 10 * time.Minute

// replayJoin looks within tx for the account a join of groupID sending join (the invitation's one-time value,
// "" if none) already made. Made less than joinReplay ago, it signs this browser in again: its member there
// and a new device's token. Otherwise it returns the hash to store on the new account, nil if none or used.
func (s *Store) replayJoin(ctx context.Context, tx *sql.Tx, groupID int64, join string) (Member, string, []byte, error) {
	if join == "" {
		return Member{}, "", nil, nil
	}
	h := hashSecret(join)
	var m Member
	var fresh bool
	err := tx.QueryRowContext(ctx, `SELECT coalesce(m.id, 0), coalesce(m.name, ''), a.id, a.created_at > ?
		FROM accounts a LEFT JOIN members m ON m.account_id = a.id AND m.group_id = ? WHERE a.join_hash = ?`,
		s.now().Add(-joinReplay).UTC().Format(time.RFC3339), groupID, h).Scan(&m.ID, &m.Name, &m.AccountID, &fresh)
	if errors.Is(err, sql.ErrNoRows) {
		return Member{}, "", h, nil
	}
	if err != nil || !fresh || m.ID == 0 {
		return Member{}, "", nil, err
	}
	token, err := s.addDevice(ctx, tx, m.AccountID)
	return m, token, nil, err
}

// addDevice adds a device to accountID and returns its cookie token, 128 random bits.
func (s *Store) addDevice(ctx context.Context, q execer, accountID int64) (string, error) {
	token, err := s.randomHex(16)
	if err != nil {
		return "", err
	}
	_, err = q.ExecContext(ctx, "INSERT INTO devices (account_id, token_hash, created_at) VALUES (?, ?, ?)",
		accountID, hashSecret(token), s.timestamp())
	return token, err
}

// DeviceAccount returns the device whose cookie token is token, or ErrNotFound.
func (s *Store) DeviceAccount(ctx context.Context, token string) (Device, error) {
	var d Device
	err := s.db.QueryRowContext(ctx, "SELECT id, account_id, coalesce(seen_on, '') FROM devices WHERE token_hash = ?",
		hashSecret(token)).Scan(&d.ID, &d.AccountID, &d.SeenOn)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return d, err
}

// SetDeviceSeen records date (Paris) as the device cookie's last refresh.
func (s *Store) SetDeviceSeen(ctx context.Context, deviceID int64, date string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE devices SET seen_on = ? WHERE id = ?", date, deviceID)
	return err
}

// AccountDevices counts accountID's devices: the last one signing out leaves the account unreachable.
func (s *Store) AccountDevices(ctx context.Context, accountID int64) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM devices WHERE account_id = ?", accountID).Scan(&n)
	return n, err
}

// DeleteDevice signs the device out, with its push subscriptions (cascade); ErrNotFound if none.
func (s *Store) DeleteDevice(ctx context.Context, deviceID int64) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM devices WHERE id = ?", deviceID)
	if err != nil {
		return err
	}
	return mustAffect(res)
}

// ClaimMember gives the group's unclaimed member memberID to accountID (NewAccount: a new one) and
// returns the account. ErrNotFound if no such member, ErrHasMember if the account already has a
// member in the group, ErrTaken if the member is claimed.
func (s *Store) ClaimMember(ctx context.Context, groupID, memberID, accountID int64) (int64, error) {
	if accountID == 0 {
		return 0, errors.New("store: ClaimMember without an account")
	}
	a, _, err := s.claimMember(ctx, groupID, memberID, accountID, "", false)
	return a, err
}

// ClaimMemberSignIn claims memberID as ClaimMember does, for a new account with this browser as its
// first device, in one transaction, and returns the device's token. A replay of the join value join signs
// in to the account it made instead (replayJoin).
func (s *Store) ClaimMemberSignIn(ctx context.Context, groupID, memberID int64, join string) (string, error) {
	_, token, err := s.claimMember(ctx, groupID, memberID, NewAccount, join, true)
	return token, err
}

// claimMember is ClaimMember, adding a device to the account when device is set.
func (s *Store) claimMember(ctx context.Context, groupID, memberID, accountID int64, join string, device bool) (int64, string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = tx.Rollback() }()
	m, token, joinHash, err := s.replayJoin(ctx, tx, groupID, join)
	if err != nil {
		return 0, "", err
	}
	if token != "" { // a replay
		return m.AccountID, token, tx.Commit()
	}
	var exists bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM members WHERE id = ? AND group_id = ?)",
		memberID, groupID).Scan(&exists); err != nil {
		return 0, "", err
	}
	if !exists {
		return 0, "", ErrNotFound
	}
	if accountID, err = s.account(ctx, tx, groupID, accountID, joinHash); err != nil {
		return 0, "", err
	}
	res, err := tx.ExecContext(ctx, "UPDATE members SET account_id = ? WHERE id = ? AND account_id IS NULL", accountID, memberID)
	if err != nil {
		return 0, "", err
	}
	if err := mustAffect(res); err != nil {
		if errors.Is(err, ErrNotFound) {
			err = ErrTaken
		}
		return 0, "", err
	}
	if device {
		if token, err = s.addDevice(ctx, tx, accountID); err != nil {
			return 0, "", err
		}
	}
	return accountID, token, tx.Commit()
}

// MigrateMembers claims, for a new account with a new device, the members among memberIDs that are
// still unclaimed (the first per group), and returns the device's token; "" and no account when none is
// left. Claimed members are skipped: an old cookie naming one may be forged.
func (s *Store) MigrateMembers(ctx context.Context, memberIDs []int64) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()
	var free []int64
	groups := map[int64]bool{}
	for _, id := range memberIDs {
		var g int64
		err := tx.QueryRowContext(ctx, "SELECT group_id FROM members WHERE id = ? AND account_id IS NULL", id).Scan(&g)
		if errors.Is(err, sql.ErrNoRows) || groups[g] {
			continue
		}
		if err != nil {
			return "", err
		}
		groups[g] = true
		free = append(free, id)
	}
	if len(free) == 0 {
		return "", nil
	}
	accountID, err := s.insertID(ctx, tx, "INSERT INTO accounts (created_at, push_kinds) VALUES (?, ?)", s.timestamp(), DefaultPushKinds)
	if err != nil {
		return "", err
	}
	for _, id := range free {
		if _, err := tx.ExecContext(ctx, "UPDATE members SET account_id = ? WHERE id = ?", accountID, id); err != nil {
			return "", err
		}
	}
	token, err := s.addDevice(ctx, tx, accountID)
	if err != nil {
		return "", err
	}
	return token, tx.Commit()
}

// renewFeeds gives a new token to each feed of the members where cond holds: whoever read the old
// address loses it.
func renewFeeds(ctx context.Context, tx *sql.Tx, cond string, args ...any) error {
	ids, err := queryAll(ctx, tx, func(id *int64) []any { return []any{id} },
		"SELECT id FROM members WHERE feed_token IS NOT NULL AND "+cond, args...)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, "UPDATE members SET feed_token = ? WHERE id = ?", newToken(), id); err != nil {
			return err
		}
	}
	return nil
}

// SignOut signs every device of accountID out (their push subscriptions go with them), deletes its
// live code and its members' subscriptions without device (from before accounts), and renews their
// feeds. ErrNotFound if no such account.
func (s *Store) SignOut(ctx context.Context, accountID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var exists bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM accounts WHERE id = ?)", accountID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	for _, q := range []string{
		"DELETE FROM devices WHERE account_id = ?",
		"DELETE FROM device_codes WHERE account_id = ?",
		"DELETE FROM push_subscriptions WHERE device_id IS NULL AND member_id IN (SELECT id FROM members WHERE account_id = ?)",
	} {
		if _, err := tx.ExecContext(ctx, q, accountID); err != nil {
			return err
		}
	}
	if err := renewFeeds(ctx, tx, "account_id = ?", accountID); err != nil {
		return err
	}
	return tx.Commit()
}

// ReleaseMember unclaims the group's member called name (case-insensitively), taken by the wrong
// person: their push subscriptions are deleted (all come from that account's devices or from before
// accounts) and their feed renewed. ErrNotFound, or ErrNotClaimed if the member has no account.
func (s *Store) ReleaseMember(ctx context.Context, groupID int64, name string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var id, accountID int64
	err = tx.QueryRowContext(ctx, "SELECT id, coalesce(account_id, 0) FROM members WHERE group_id = ? AND name_key = ?",
		groupID, nameKey(name)).Scan(&id, &accountID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if accountID == 0 {
		return ErrNotClaimed
	}
	for _, q := range []string{
		"DELETE FROM push_subscriptions WHERE member_id = ?",
		// own_push_kinds was the released account's choice: whoever claims the name next follows their own.
		"UPDATE members SET account_id = NULL, own_push_kinds = NULL WHERE id = ?",
	} {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			return err
		}
	}
	if err := renewFeeds(ctx, tx, "id = ?", id); err != nil {
		return err
	}
	return tx.Commit()
}

// AccountMember returns accountID's member in the group, or ErrNotFound.
func (s *Store) AccountMember(ctx context.Context, groupID, accountID int64) (Member, error) {
	return scanMember(s.db.QueryRowContext(ctx,
		memberSelect+"WHERE m.group_id = ? AND m.account_id = ?", groupID, accountID))
}

// AccountGroups returns the groups where accountID has a member, oldest first.
func (s *Store) AccountGroups(ctx context.Context, accountID int64) ([]Group, error) {
	return queryAll(ctx, s.db, func(g *Group) []any { return []any{&g.ID, &g.Name} },
		"SELECT g.id, g.name FROM groups g JOIN members m ON m.group_id = g.id WHERE m.account_id = ? ORDER BY g.id", accountID)
}

// Membership is an account's member in one group.
type Membership struct {
	Group    Group
	ID       int64 // the member's; set by AccountMembers only
	Name     string
	Override bool // the member has kinds of their own, not the account's; set by AccountMembers only
}

// AccountMembers returns accountID's members, oldest group first: the operator sees whose account a code
// opens, « Activer » subscribes them, and the settings name those following the account's kinds.
func (s *Store) AccountMembers(ctx context.Context, accountID int64) ([]Membership, error) {
	return queryAll(ctx, s.db, func(m *Membership) []any { return []any{&m.Group.ID, &m.Group.Name, &m.ID, &m.Name, &m.Override} },
		"SELECT g.id, g.name, m.id, m.name, m.own_push_kinds IS NOT NULL FROM groups g JOIN members m ON m.group_id = g.id "+
			"WHERE m.account_id = ? ORDER BY g.id",
		accountID)
}

// AccountAnswer is an account's answer to a concert of one of its groups.
type AccountAnswer struct {
	Group                     Group
	ConcertID                 int64
	Token, Artist, Date, Time string // Time "" if none
	Status                    string
}

// AccountAnswers returns accountID's answers, in all its groups, to the live concerts dated today or
// later and not cancelled, in date then time order (no time first).
func (s *Store) AccountAnswers(ctx context.Context, accountID int64, today string) ([]AccountAnswer, error) {
	return queryAll(ctx, s.db, func(a *AccountAnswer) []any {
		return []any{&a.Group.ID, &a.Group.Name, &a.ConcertID, &a.Token, &a.Artist, &a.Date, &a.Time, &a.Status}
	}, `SELECT g.id, g.name, c.id, c.token, c.artist, c.date, coalesce(c.time, ''), s.status
		FROM members m
		JOIN groups g ON g.id = m.group_id
		JOIN concerts c ON c.group_id = m.group_id
		JOIN statuses s ON s.concert_id = c.id AND s.member_id = m.id
		WHERE m.account_id = ? AND c.date >= ? AND c.deleted_at IS NULL AND c.notice IS NOT 'cancelled'
		ORDER BY c.date, c.time, c.id`, accountID, today)
}

// AccountPushKinds returns the kinds accountID's members follow unless they have their own, or ErrNotFound.
func (s *Store) AccountPushKinds(ctx context.Context, accountID int64) ([]string, error) {
	var kinds string
	err := s.db.QueryRowContext(ctx, "SELECT push_kinds FROM accounts WHERE id = ?", accountID).Scan(&kinds)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return strings.Fields(kinds), err
}

// AccountSummary is an account as list-accounts shows it.
type AccountSummary struct {
	ID      int64
	Devices int          // signed-in browsers
	SeenOn  string       // latest Paris date a device was refreshed, "" if none
	Members []Membership // oldest group first; none after a release or deletion
}

// Accounts returns every account, oldest first, with its devices and members.
func (s *Store) Accounts(ctx context.Context) ([]AccountSummary, error) {
	type row struct {
		a AccountSummary
		m Membership
	}
	// One row per member, grouped below: group_concat's order is unspecified.
	rows, err := queryAll(ctx, s.db, func(r *row) []any {
		return []any{&r.a.ID, &r.a.Devices, &r.a.SeenOn, &r.m.Group.ID, &r.m.Group.Name, &r.m.Name}
	}, `
		SELECT a.id, (SELECT count(*) FROM devices d WHERE d.account_id = a.id),
			coalesce((SELECT max(seen_on) FROM devices d WHERE d.account_id = a.id), ''),
			coalesce(g.id, 0), coalesce(g.name, ''), coalesce(m.name, '')
		FROM accounts a LEFT JOIN members m ON m.account_id = a.id LEFT JOIN groups g ON g.id = m.group_id
		ORDER BY a.id, g.id`)
	if err != nil {
		return nil, err
	}
	var out []AccountSummary
	for _, r := range rows {
		if len(out) == 0 || out[len(out)-1].ID != r.a.ID {
			out = append(out, r.a)
		}
		if r.m.Group.ID != 0 {
			last := &out[len(out)-1]
			last.Members = append(last.Members, r.m)
		}
	}
	return out, nil
}

// codeAttempts bounds NewDeviceCode's draws when codes collide.
const codeAttempts = 10

// NewDeviceCode makes accountID's code for adding a device, 6 digits valid for ttl, replacing any
// live one, and returns it with its expiry. Expired codes of every account are deleted.
func (s *Store) NewDeviceCode(ctx context.Context, accountID int64, ttl time.Duration) (string, time.Time, error) {
	now := s.now().UTC().Truncate(time.Second)
	expires := now.Add(ttl)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", time.Time{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, "DELETE FROM device_codes WHERE account_id = ? OR expires_at <= ?",
		accountID, now.Format(time.RFC3339)); err != nil {
		return "", time.Time{}, err
	}
	for range codeAttempts {
		var b [8]byte
		if _, err := io.ReadFull(s.rand, b[:]); err != nil {
			return "", time.Time{}, err
		}
		// A 64-bit draw makes the modulo's bias negligible.
		code := fmt.Sprintf("%06d", binary.BigEndian.Uint64(b[:])%1_000_000)
		var taken bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM device_codes WHERE code_hash = ?)",
			hashSecret(code)).Scan(&taken); err != nil {
			return "", time.Time{}, err
		}
		if taken {
			continue
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO device_codes (account_id, code_hash, expires_at) VALUES (?, ?, ?)",
			accountID, hashSecret(code), expires.Format(time.RFC3339)); err != nil {
			return "", time.Time{}, err
		}
		return code, expires, tx.Commit()
	}
	return "", time.Time{}, errors.New("store: no free device code")
}

// UseDeviceCode spends code, typed in the group's invitation, deletes the browser's previous device
// oldDevice (0: none) and adds its new device on the code's account, in one transaction; it returns the
// account and the device's token. ErrNotFound if the code is unknown, expired or belongs to an account
// without a member in the group; such a code stays as it was.
func (s *Store) UseDeviceCode(ctx context.Context, code string, groupID, oldDevice int64) (int64, string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = tx.Rollback() }()
	var accountID int64
	err = tx.QueryRowContext(ctx, `SELECT account_id FROM device_codes d WHERE code_hash = ? AND expires_at > ?
		AND EXISTS (SELECT 1 FROM members m WHERE m.group_id = ? AND m.account_id = d.account_id)`,
		hashSecret(code), s.timestamp(), groupID).Scan(&accountID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", ErrNotFound
	}
	if err != nil {
		return 0, "", err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM device_codes WHERE account_id = ?", accountID); err != nil {
		return 0, "", err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM devices WHERE id = ?", oldDevice); err != nil {
		return 0, "", err
	}
	token, err := s.addDevice(ctx, tx, accountID)
	if err != nil {
		return 0, "", err
	}
	return accountID, token, tx.Commit()
}
