package store

import (
	"context"
	"database/sql"
	"errors"
)

// FeedConcert is a concert of a member's calendar feed, with their answer (Going or Interested).
type FeedConcert struct {
	Concert
	Status string
}

// SetFeedToken gives memberID, a member of the group of secret, a new feed token, replacing any (the
// old feed then answers 404), and returns it; ErrNotFound if no such member. The secret is checked in
// the UPDATE itself, so a request racing RotateSecret cannot create a token that survives it.
func (s *Store) SetFeedToken(ctx context.Context, secret string, memberID int64) (string, error) {
	token := newToken()
	res, err := s.db.ExecContext(ctx, `UPDATE members SET feed_token = ?
		WHERE id = ? AND group_id = (SELECT id FROM groups WHERE secret_hash = ?)`,
		token, memberID, hashSecret(secret))
	if err != nil {
		return "", err
	}
	return token, mustAffect(res)
}

// FeedByToken returns the group and member whose feed token is token, or ErrNotFound.
func (s *Store) FeedByToken(ctx context.Context, token string) (g Group, memberID int64, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT g.id, g.name, m.id FROM members m JOIN groups g ON g.id = m.group_id
		WHERE m.feed_token = ?`, token).Scan(&g.ID, &g.Name, &memberID)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return g, memberID, err
}

// FeedConcerts returns the group's live concerts memberID answered, all dates, in chronological order
// (no time first within a day), as Concerts sorts them.
func (s *Store) FeedConcerts(ctx context.Context, groupID, memberID int64) ([]FeedConcert, error) {
	return queryAll(ctx, s.db, func(f *FeedConcert) []any { return append(concertFields(&f.Concert), &f.Status) },
		"SELECT "+concertColumns+`, s.status
		FROM concerts c LEFT JOIN members m ON m.id = c.created_by
		JOIN statuses s ON s.concert_id = c.id AND s.member_id = ?2
		WHERE c.group_id = ?1 AND c.deleted_at IS NULL
		ORDER BY c.date, c.time, c.id`, groupID, memberID)
}
