package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// MaxMembers bounds a group's size, so a leaked link cannot flood the invitation.
const MaxMembers = 100

// Member is a first name within a group.
type Member struct {
	ID        int64
	Name      string
	PushKinds []string // the push event kinds they get here, effective (set by Member only)
	Override  bool     // PushKinds is this group's own setting, not the account's (set by Member only)
	SeenOn    string   // Paris date of their last visit, "" if none recorded (set by Member only)
	FeedToken string   // of their calendar feed, "" if none (set by Member only)
	AccountID int64    // the account that claimed them, 0 if none
	// NewsSeenAt is the UTC RFC 3339 time of the newest event shown to them on « Quoi de neuf », "" if
	// never (set by Member only).
	NewsSeenAt string
}

// DefaultPushKinds are a new account's kinds, which both account inserts set (migration 0035: the column's
// default is unused), and an unclaimed member's.
const DefaultPushKinds = "todo added activity"

// effectiveKinds is a member m's kinds, with a the LEFT JOINed account: ” (none for the group) is not NULL.
const effectiveKinds = "coalesce(m.own_push_kinds, a.push_kinds, '" + DefaultPushKinds + "')"

// membersAccounts is the FROM clause effectiveKinds reads: members m and their account a, if any.
const membersAccounts = " FROM members m LEFT JOIN accounts a ON a.id = m.account_id "

// memberSelect selects a Member from members m and its account a; its WHERE follows.
const memberSelect = "SELECT m.id, m.name, " + effectiveKinds + ", m.own_push_kinds IS NOT NULL, coalesce(m.seen_on, ''), " +
	"coalesce(m.feed_token, ''), coalesce(m.account_id, 0), coalesce(m.news_seen_at, '')" + membersAccounts

// scanMember scans a row of memberSelect; ErrNotFound if none.
func scanMember(row *sql.Row) (Member, error) {
	var m Member
	var kinds string
	err := row.Scan(&m.ID, &m.Name, &kinds, &m.Override, &m.SeenOn, &m.FeedToken, &m.AccountID, &m.NewsSeenAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Member{}, ErrNotFound
	}
	m.PushKinds = strings.Fields(kinds)
	return m, err
}

func nameKey(name string) string { return strings.ToLower(name) }

// Members returns the group's members in alphabetical order.
func (s *Store) Members(ctx context.Context, groupID int64) ([]Member, error) {
	return queryAll(ctx, s.db, func(m *Member) []any { return []any{&m.ID, &m.Name, &m.AccountID} },
		"SELECT id, name, coalesce(account_id, 0) FROM members WHERE group_id = ? ORDER BY name_key", groupID)
}

// CreateMember adds name to the group, claimed by accountID (0: unclaimed; NewAccount: a new
// account). It returns ErrDuplicate with the existing member if the name is taken
// (case-insensitively), ErrHasMember if the account already has a member there, or ErrLimit past
// MaxMembers.
func (s *Store) CreateMember(ctx context.Context, groupID int64, name string, accountID int64) (Member, error) {
	m, _, err := s.createMember(ctx, groupID, name, accountID, "", false)
	return m, err
}

// CreateMemberSignIn creates name as CreateMember does, for a new account with this browser as its
// first device, in one transaction, and returns the device's token. A replay of the join value join signs
// in to the account it made instead (replayJoin), returning its member.
func (s *Store) CreateMemberSignIn(ctx context.Context, groupID int64, name, join string) (Member, string, error) {
	return s.createMember(ctx, groupID, name, NewAccount, join, true)
}

// createMember is CreateMember, adding a device to the account when device is set.
func (s *Store) createMember(ctx context.Context, groupID int64, name string, accountID int64, join string, device bool) (Member, string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Member{}, "", err
	}
	defer func() { _ = tx.Rollback() }()
	m, token, joinHash, err := s.replayJoin(ctx, tx, groupID, join)
	if err != nil {
		return Member{}, "", err
	}
	if token != "" { // a replay
		return m, token, tx.Commit()
	}

	existing := Member{}
	err = tx.QueryRowContext(ctx, "SELECT id, name, coalesce(account_id, 0) FROM members WHERE group_id = ? AND name_key = ?",
		groupID, nameKey(name)).Scan(&existing.ID, &existing.Name, &existing.AccountID)
	if err == nil {
		return existing, "", ErrDuplicate
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Member{}, "", err
	}
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM members WHERE group_id = ?", groupID).Scan(&n); err != nil {
		return Member{}, "", err
	}
	if n >= MaxMembers {
		return Member{}, "", ErrLimit
	}
	if accountID, err = s.account(ctx, tx, groupID, accountID, joinHash); err != nil {
		return Member{}, "", err
	}
	// No kinds of its own, unclaimed included: a later claim or merge must not bring a silent override.
	id, err := s.insertID(ctx, tx, `INSERT INTO members (group_id, name, name_key, created_at, account_id)
		VALUES (?, ?, ?, ?, nullif(?, 0))`,
		groupID, name, nameKey(name), s.timestamp(), accountID)
	if err != nil {
		return Member{}, "", err
	}
	if device {
		if token, err = s.addDevice(ctx, tx, accountID); err != nil {
			return Member{}, "", err
		}
	}
	return Member{ID: id, Name: name, AccountID: accountID}, token, tx.Commit()
}

// Member returns the group's member id, or ErrNotFound.
func (s *Store) Member(ctx context.Context, groupID, id int64) (Member, error) {
	return scanMember(s.db.QueryRowContext(ctx,
		memberSelect+"WHERE m.id = ? AND m.group_id = ?", id, groupID))
}

// MemberNamed returns the group's member called name (case-insensitively), or ErrNotFound.
func (s *Store) MemberNamed(ctx context.Context, groupID int64, name string) (Member, error) {
	return scanMember(s.db.QueryRowContext(ctx,
		memberSelect+"WHERE m.group_id = ? AND m.name_key = ?", groupID, nameKey(name)))
}

// SetSeen records date (Paris) as memberID's last visit.
func (s *Store) SetSeen(ctx context.Context, memberID int64, date string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE members SET seen_on = ? WHERE id = ?", date, memberID)
	return err
}

// SetNewsSeen records that the member was shown « Quoi de neuf » up to at (UTC RFC 3339, whole seconds,
// compared as strings), never moving it back: two devices may race. An unknown member changes nothing.
func (s *Store) SetNewsSeen(ctx context.Context, memberID int64, at string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE members SET news_seen_at = ?2
		WHERE id = ?1 AND (news_seen_at IS NULL OR news_seen_at < ?2)`, memberID, at)
	return err
}

// MemberSummary is a member as list-members shows them.
type MemberSummary struct {
	Name      string
	CreatedAt string // RFC 3339, UTC
	SeenOn    string // Paris date, "" if never seen since slice 27
	Answers   int    // statuses on live concerts
	Added     int    // live concerts they added
	Devices   int    // push subscriptions
	PushKinds string // space-separated, effective
	Claimed   bool   // by an account
}

// MemberSummaries returns the group's members in alphabetical order, with their activity.
func (s *Store) MemberSummaries(ctx context.Context, groupID int64) ([]MemberSummary, error) {
	return queryAll(ctx, s.db, func(m *MemberSummary) []any {
		return []any{&m.Name, &m.CreatedAt, &m.SeenOn, &m.Answers, &m.Added, &m.Devices, &m.PushKinds, &m.Claimed}
	}, `
		SELECT m.name, m.created_at, coalesce(m.seen_on, ''),
			(SELECT count(*) FROM statuses st JOIN concerts c ON c.id = st.concert_id
				WHERE st.member_id = m.id AND c.deleted_at IS NULL),
			(SELECT count(*) FROM concerts c WHERE c.created_by = m.id AND c.deleted_at IS NULL),
			(SELECT count(*) FROM push_subscriptions p WHERE p.member_id = m.id),
			`+effectiveKinds+`, m.account_id IS NOT NULL`+membersAccounts+`WHERE m.group_id = ? ORDER BY m.name_key`, groupID)
}

// Progress is how far a member uses the features « Comment ça marche » explains.
type Progress struct {
	Answers     int // their answers to live concerts dated today or later
	Unrated     int // live past concerts they answered « J'y vais » and haven't rated
	PushDevices int // devices with a push subscription for them; one from before accounts counts alone
	Devices     int // their account's devices
}

// MemberProgress returns memberID's Progress on today (Paris date); ErrNotFound if no such member.
func (s *Store) MemberProgress(ctx context.Context, memberID int64, today string) (Progress, error) {
	var p Progress
	err := s.db.QueryRowContext(ctx, `SELECT
			(SELECT count(*) FROM statuses st JOIN concerts c ON c.id = st.concert_id
				WHERE st.member_id = m.id AND c.deleted_at IS NULL AND c.date >= ?2),
			(SELECT count(*) FROM statuses st JOIN concerts c ON c.id = st.concert_id
				WHERE st.member_id = m.id AND c.deleted_at IS NULL AND c.date < ?2 AND st.status = 'going' AND st.rating IS NULL),
			(SELECT count(DISTINCT coalesce(p.device_id, -p.id)) FROM push_subscriptions p WHERE p.member_id = m.id),
			(SELECT count(*) FROM devices d WHERE d.account_id = m.account_id)
		FROM members m WHERE m.id = ?1`, memberID, today).Scan(&p.Answers, &p.Unrated, &p.PushDevices, &p.Devices)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return p, err
}

// GroupMember is a member with its group, as find-member lists them.
type GroupMember struct {
	Group   Group
	Name    string
	Claimed bool // by an account
}

// AllMembers returns every group's members, by group, then name.
func (s *Store) AllMembers(ctx context.Context) ([]GroupMember, error) {
	return queryAll(ctx, s.db, func(m *GroupMember) []any { return []any{&m.Group.ID, &m.Group.Name, &m.Name, &m.Claimed} },
		`SELECT g.id, g.name, m.name, m.account_id IS NOT NULL
		FROM members m JOIN groups g ON g.id = m.group_id ORDER BY g.id, m.name_key`)
}

// DeleteMember removes the group's member called name (case-insensitively), with the messages their account
// sent from the group (an intruder's leave with them), or returns ErrNotFound.
func (s *Store) DeleteMember(ctx context.Context, groupID int64, name string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// First: the member names the account.
	if _, err := tx.ExecContext(ctx, `DELETE FROM feedback WHERE group_id = ?1 AND account_id =
		(SELECT account_id FROM members WHERE group_id = ?1 AND name_key = ?2)`, groupID, nameKey(name)); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, "DELETE FROM members WHERE group_id = ? AND name_key = ?", groupID, nameKey(name))
	if err != nil {
		return err
	}
	if err := mustAffect(res); err != nil {
		return err
	}
	return tx.Commit()
}

// RenameMember renames the group's member called name (case-insensitively) to newName, keeping
// their answers. It returns ErrNotFound, or ErrDuplicate if another member already has newName.
func (s *Store) RenameMember(ctx context.Context, groupID int64, name, newName string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var n int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM members WHERE group_id = ? AND name_key = ? AND name_key <> ?",
		groupID, nameKey(newName), nameKey(name)).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrDuplicate
	}
	res, err := tx.ExecContext(ctx, "UPDATE members SET name = ?, name_key = ? WHERE group_id = ? AND name_key = ?",
		newName, nameKey(newName), groupID, nameKey(name))
	if err != nil {
		return err
	}
	if err := mustAffect(res); err != nil {
		return err
	}
	return tx.Commit()
}

// Merged is what MergeMembers moved to the kept member, and the notification kinds now applying
// to the moved devices (effective).
type Merged struct {
	Answers, Concerts, Devices int
	PushKinds                  string
}

// Answered is a concert, by artist and date.
type Answered struct{ Artist, Date string }

// ConflictError refuses a merge: both members answered these concerts differently.
type ConflictError struct{ Concerts []Answered }

func (e *ConflictError) Error() string {
	return fmt.Sprintf("both names answered %d concerts differently", len(e.Concerts))
}

var (
	// ErrSameMember is MergeMembers given two spellings of one member.
	ErrSameMember = errors.New("the same member")
	// ErrBothClaimed refuses a merge of two members claimed by different accounts: one would lose theirs.
	ErrBothClaimed = errors.New("both names are claimed by different accounts")
)

// MergeMembers moves the group's member called name (case-insensitively) into the one called into:
// their answers, the concerts and edits they made, their push devices, their calendar feed and account
// if into has none; then deletes them. The kept member's own kinds stay, or none if it follows its
// account: the merged one's are dropped. Their answer to a concert into also answered is dropped when
// identical or the concert is deleted; any other such concert makes it a *ConflictError, changing
// nothing. ErrBothClaimed if both have an account, ErrLimit if into would hold more than
// MaxSubscriptions devices; ErrNotFound naming the missing name.
func (s *Store) MergeMembers(ctx context.Context, groupID int64, name, into string) (Merged, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Merged{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var from, to, fromAccount, toAccount int64
	var m Merged
	for _, x := range []struct {
		name    string
		id      *int64
		account *int64
	}{{name, &from, &fromAccount}, {into, &to, &toAccount}} {
		err := tx.QueryRowContext(ctx, "SELECT id, coalesce(account_id, 0) FROM members WHERE group_id = ? AND name_key = ?",
			groupID, nameKey(x.name)).Scan(x.id, x.account)
		if errors.Is(err, sql.ErrNoRows) {
			return Merged{}, fmt.Errorf("%q: %w", x.name, ErrNotFound)
		}
		if err != nil {
			return Merged{}, err
		}
	}
	if from == to {
		return Merged{}, ErrSameMember
	}
	if fromAccount != 0 && toAccount != 0 {
		return Merged{}, ErrBothClaimed
	}

	if _, err := tx.ExecContext(ctx, `
		DELETE FROM statuses AS f WHERE f.member_id = ?1 AND EXISTS (
			SELECT 1 FROM statuses t JOIN concerts c ON c.id = t.concert_id
			WHERE t.member_id = ?2 AND t.concert_id = f.concert_id AND (c.deleted_at IS NOT NULL OR
				(t.status IS f.status AND t.rating IS f.rating AND t.ticket IS f.ticket)))`, from, to); err != nil {
		return Merged{}, err
	}
	conflicts, err := queryAll(ctx, tx, func(a *Answered) []any { return []any{&a.Artist, &a.Date} }, `
		SELECT c.artist, c.date FROM statuses f
		JOIN statuses t ON t.concert_id = f.concert_id AND t.member_id = ?2
		JOIN concerts c ON c.id = f.concert_id
		WHERE f.member_id = ?1 ORDER BY c.date, c.artist`, from, to)
	if err != nil {
		return Merged{}, err
	}
	if len(conflicts) > 0 {
		return Merged{}, &ConflictError{Concerts: conflicts}
	}
	var devices int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM push_subscriptions WHERE member_id IN (?, ?)",
		from, to).Scan(&devices); err != nil {
		return Merged{}, err
	}
	if devices > MaxSubscriptions {
		return Merged{}, fmt.Errorf("%w: %d devices together, at most %d", ErrLimit, devices, MaxSubscriptions)
	}

	// UPDATE, not re-insert: row ids and answered_at, ticket_at, notified_until stay, so nothing is sent again.
	for _, x := range []struct {
		query string
		n     *int
	}{
		{"UPDATE statuses SET member_id = ?2 WHERE member_id = ?1", &m.Answers},
		{"UPDATE concerts SET created_by = ?2 WHERE created_by = ?1", &m.Concerts},
		// Its author is never told of its own move, deletion or restore.
		{"UPDATE concerts SET moved_by = ?2 WHERE moved_by = ?1", nil},
		{"UPDATE concerts SET deleted_by = ?2 WHERE deleted_by = ?1", nil},
		{"UPDATE concerts SET restored_by = ?2 WHERE restored_by = ?1", nil},
		{"UPDATE concert_revisions SET edited_by = ?2 WHERE edited_by = ?1", nil},
		{"UPDATE push_subscriptions SET member_id = ?2 WHERE member_id = ?1", &m.Devices},
		// max() with a NULL is NULL: '' stands for none, every date sorts after it.
		{`UPDATE members SET
			seen_on = nullif(max(coalesce(seen_on, ''), coalesce((SELECT seen_on FROM members WHERE id = ?1), '')), ''),
			created_at = min(created_at, (SELECT created_at FROM members WHERE id = ?1))
			WHERE id = ?2`, nil},
	} {
		res, err := tx.ExecContext(ctx, x.query, from, to)
		if err != nil {
			return Merged{}, err
		}
		if x.n != nil {
			n, err := res.RowsAffected()
			if err != nil {
				return Merged{}, err
			}
			*x.n = int(n)
		}
	}
	// The kept member's feed stays; without one, they take the merged one's, whose calendars keep updating.
	// Cleared from the merged member first: the token is unique.
	var token sql.NullString
	if err := tx.QueryRowContext(ctx, "SELECT feed_token FROM members WHERE id = ?", from).Scan(&token); err != nil {
		return Merged{}, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE members SET feed_token = NULL WHERE id = ?", from); err != nil {
		return Merged{}, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE members SET feed_token = ? WHERE id = ? AND feed_token IS NULL", token, to); err != nil {
		return Merged{}, err
	}
	// The kept member takes the merged one's account if it has none; cleared first: one member per
	// account per group.
	if _, err := tx.ExecContext(ctx, "UPDATE members SET account_id = NULL WHERE id = ?", from); err != nil {
		return Merged{}, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE members SET account_id = nullif(?, 0) WHERE id = ? AND account_id IS NULL", fromAccount, to); err != nil {
		return Merged{}, err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM members WHERE id = ?", from); err != nil {
		return Merged{}, err
	}
	if err := tx.QueryRowContext(ctx, "SELECT "+effectiveKinds+membersAccounts+"WHERE m.id = ?",
		to).Scan(&m.PushKinds); err != nil {
		return Merged{}, err
	}
	return m, tx.Commit()
}
