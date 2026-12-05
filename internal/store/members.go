package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// MaxMembers bounds a group's size, so a leaked link cannot flood the picker.
const MaxMembers = 100

// Member is a first name within a group.
type Member struct {
	ID        int64
	Name      string
	PushKinds []string // the push event kinds they want (set by Member only)
	SeenOn    string   // Paris date of their last visit, "" if none recorded (set by Member only)
}

func nameKey(name string) string { return strings.ToLower(name) }

// Members returns the group's members in alphabetical order.
func (s *Store) Members(ctx context.Context, groupID int64) ([]Member, error) {
	return queryAll(ctx, s.db, func(m *Member) []any { return []any{&m.ID, &m.Name} },
		"SELECT id, name FROM members WHERE group_id = ? ORDER BY name_key", groupID)
}

// CreateMember adds name to the group. It returns ErrDuplicate with the existing
// member if the name is taken (case-insensitively), or ErrLimit past MaxMembers.
func (s *Store) CreateMember(ctx context.Context, groupID int64, name string) (Member, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Member{}, err
	}
	defer func() { _ = tx.Rollback() }()

	existing := Member{}
	err = tx.QueryRowContext(ctx, "SELECT id, name FROM members WHERE group_id = ? AND name_key = ?",
		groupID, nameKey(name)).Scan(&existing.ID, &existing.Name)
	if err == nil {
		return existing, ErrDuplicate
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Member{}, err
	}
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM members WHERE group_id = ?", groupID).Scan(&n); err != nil {
		return Member{}, err
	}
	if n >= MaxMembers {
		return Member{}, ErrLimit
	}
	res, err := tx.ExecContext(ctx,
		"INSERT INTO members (group_id, name, name_key, created_at, push_kinds) VALUES (?, ?, ?, ?, 'added reminders tickets')",
		groupID, name, nameKey(name), s.timestamp())
	if err != nil {
		return Member{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Member{}, err
	}
	return Member{ID: id, Name: name}, tx.Commit()
}

// Member returns the group's member id, or ErrNotFound.
func (s *Store) Member(ctx context.Context, groupID, id int64) (Member, error) {
	m := Member{ID: id}
	var kinds string
	err := s.db.QueryRowContext(ctx,
		"SELECT name, push_kinds, coalesce(seen_on, '') FROM members WHERE id = ? AND group_id = ?", id, groupID).
		Scan(&m.Name, &kinds, &m.SeenOn)
	if errors.Is(err, sql.ErrNoRows) {
		return Member{}, ErrNotFound
	}
	m.PushKinds = strings.Fields(kinds)
	return m, err
}

// SetSeen records date (Paris) as memberID's last visit.
func (s *Store) SetSeen(ctx context.Context, memberID int64, date string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE members SET seen_on = ? WHERE id = ?", date, memberID)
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
	PushKinds string // space-separated
}

// MemberSummaries returns the group's members in alphabetical order, with their activity.
func (s *Store) MemberSummaries(ctx context.Context, groupID int64) ([]MemberSummary, error) {
	return queryAll(ctx, s.db, func(m *MemberSummary) []any {
		return []any{&m.Name, &m.CreatedAt, &m.SeenOn, &m.Answers, &m.Added, &m.Devices, &m.PushKinds}
	}, `
		SELECT m.name, m.created_at, coalesce(m.seen_on, ''),
			(SELECT count(*) FROM statuses st JOIN concerts c ON c.id = st.concert_id
				WHERE st.member_id = m.id AND c.deleted_at IS NULL),
			(SELECT count(*) FROM concerts c WHERE c.created_by = m.id AND c.deleted_at IS NULL),
			(SELECT count(*) FROM push_subscriptions p WHERE p.member_id = m.id),
			m.push_kinds
		FROM members m WHERE m.group_id = ? ORDER BY m.name_key`, groupID)
}

// DeleteMember removes the group's member called name (case-insensitively), or returns ErrNotFound.
func (s *Store) DeleteMember(ctx context.Context, groupID int64, name string) error {
	res, err := s.db.ExecContext(ctx,
		"DELETE FROM members WHERE group_id = ? AND name_key = ?", groupID, nameKey(name))
	if err != nil {
		return err
	}
	return mustAffect(res)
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
