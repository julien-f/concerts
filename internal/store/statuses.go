package store

import (
	"context"
	"errors"
	"fmt"
)

// Statuses a member can give a concert, in the order buttons show them.
const (
	Interested = "interested"
	Going      = "going"
)

// Ratings a member who went can give a past concert, in the order buttons show them.
const (
	Liked    = "liked"
	Disliked = "disliked"
	Extreme  = "extreme"
)

// ErrNotRateable is returned when a rating targets a concert that is not past or that the
// member did not answer « J'y vais ».
var ErrNotRateable = errors.New("not rateable")

// Status is one member's answer to one concert, and their rating ("" if none).
type Status struct {
	ConcertID int64
	Member    Member
	Status    string
	Rating    string
}

// Statuses returns the answers to the group's live concerts (to one concert if
// concertID is not 0), members in name order.
func (s *Store) Statuses(ctx context.Context, groupID, concertID int64) ([]Status, error) {
	return queryAll(ctx, s.db, func(st *Status) []any {
		return []any{&st.ConcertID, &st.Member.ID, &st.Member.Name, &st.Status, &st.Rating}
	}, `
		SELECT s.concert_id, m.id, m.name, s.status, coalesce(s.rating, '')
		FROM statuses s
		JOIN concerts c ON c.id = s.concert_id
		JOIN members m ON m.id = s.member_id
		WHERE c.group_id = ?1 AND c.deleted_at IS NULL AND (?2 = 0 OR c.id = ?2)
		ORDER BY m.name_key`, groupID, concertID)
}

// SetStatus records memberID's answer to the group's live concert; "" clears it, and a
// changed answer clears the rating.
// It returns ErrNotFound unless both the concert and the member belong to the group.
func (s *Store) SetStatus(ctx context.Context, groupID, concertID, memberID int64, status string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM concerts c, members m
		WHERE c.id = ? AND c.group_id = ? AND c.deleted_at IS NULL AND m.id = ? AND m.group_id = ?`,
		concertID, groupID, memberID, groupID).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	if status == "" {
		_, err = tx.ExecContext(ctx, "DELETE FROM statuses WHERE concert_id = ? AND member_id = ?", concertID, memberID)
	} else {
		_, err = tx.ExecContext(ctx, `INSERT INTO statuses (concert_id, member_id, status) VALUES (?, ?, ?)
			ON CONFLICT DO UPDATE SET status = excluded.status,
				rating = CASE WHEN status = excluded.status THEN rating END`, concertID, memberID, status)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// SetRating records memberID's rating of the group's live concert dated before today; ""
// clears it. It returns ErrNotRateable unless the member answered « J'y vais » to it.
func (s *Store) SetRating(ctx context.Context, groupID, concertID, memberID int64, rating, today string) error {
	switch rating {
	case "", Liked, Disliked, Extreme:
	default:
		return fmt.Errorf("unknown rating %q", rating)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE statuses SET rating = nullif(?5, '')
		WHERE concert_id = ?1 AND member_id = ?2 AND status = 'going' AND EXISTS (
			SELECT 1 FROM concerts c WHERE c.id = statuses.concert_id AND c.group_id = ?3 AND c.deleted_at IS NULL AND c.date < ?4)
		AND EXISTS (SELECT 1 FROM members m WHERE m.id = statuses.member_id AND m.group_id = ?3)`,
		concertID, memberID, groupID, today, rating)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		err = ErrNotRateable
	}
	return err
}
