package store

import (
	"context"
	"errors"
)

// Statuses a member can give a concert, in the order buttons show them.
const (
	Interested = "interested"
	Going      = "going"
)

// Ratings a member who went can give a past concert, in the order buttons show them.
const (
	Loved    = "loved"
	Liked    = "liked"
	Disliked = "disliked"
	Hated    = "hated"
)

// Tickets a member can declare on an upcoming concert: looking for one, or 1 to 4 spare
// places (« J'y vais » only).
const (
	Seek   = "seek"
	Spare1 = "spare1"
	Spare2 = "spare2"
	Spare3 = "spare3"
	Spare4 = "spare4"
)

// ErrNotRateable is returned when a rating targets a concert that is not past or that the
// member did not answer « J'y vais ».
var ErrNotRateable = errors.New("not rateable")

// ErrNoTicket is returned when a ticket targets a concert that is not upcoming, that the
// member did not answer, or, for spare places, did not answer « J'y vais ».
var ErrNoTicket = errors.New("no ticket")

// Status is one member's answer to one concert, their rating and ticket ("" if none).
type Status struct {
	ConcertID int64
	Member    Member
	Status    string
	Rating    string
	Ticket    string
}

// Statuses returns the answers to the group's live concerts (to one concert if
// concertID is not 0), members in name order.
func (s *Store) Statuses(ctx context.Context, groupID, concertID int64) ([]Status, error) {
	return queryAll(ctx, s.db, func(st *Status) []any {
		return []any{&st.ConcertID, &st.Member.ID, &st.Member.Name, &st.Status, &st.Rating, &st.Ticket}
	}, `
		SELECT s.concert_id, m.id, m.name, s.status, coalesce(s.rating, ''), coalesce(s.ticket, '')
		FROM statuses s
		JOIN concerts c ON c.id = s.concert_id
		JOIN members m ON m.id = s.member_id
		WHERE c.group_id = ?1 AND c.deleted_at IS NULL AND (?2 = 0 OR c.id = ?2)
		ORDER BY m.name_key`, groupID, concertID)
}

// SetStatus records memberID's answer to the group's live concert; "" clears it, a
// changed answer clears the rating, and an answer other than « J'y vais » the spare places.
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
		// answered_at moves only when the answer does: it is what « Toutes les réponses » notifies.
		_, err = tx.ExecContext(ctx, `INSERT INTO statuses (concert_id, member_id, status, answered_at) VALUES (?, ?, ?, ?)
			ON CONFLICT DO UPDATE SET status = excluded.status,
				rating = CASE WHEN status = excluded.status THEN rating END,
				ticket = CASE WHEN excluded.status = 'going' OR ticket = 'seek' THEN ticket END,
				answered_at = CASE WHEN status = excluded.status THEN answered_at ELSE excluded.answered_at END`,
			concertID, memberID, status, s.timestamp())
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// SetRating records memberID's rating of the group's live concert dated before today; ""
// clears it. It returns ErrNotRateable unless the member answered « J'y vais » to it; the
// schema's CHECK refuses an unknown rating, which web validates first, as for statuses.
func (s *Store) SetRating(ctx context.Context, groupID, concertID, memberID int64, rating, today string) error {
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

// SetTicket records memberID's ticket for the group's live concert dated today or later;
// "" clears it. It returns ErrNoTicket unless the member answered it (« J'y vais » for spare
// places), except when clearing without an answer, as there is nothing to clear. The schema's
// CHECK refuses an unknown ticket, which web validates first.
func (s *Store) SetTicket(ctx context.Context, groupID, concertID, memberID int64, ticket, today string) error {
	// ticket_at moves only when the ticket is news for others (Tickets): one where there was
	// none, the other kind, or more spare places; spareN compare as text. SET reads the old ticket.
	res, err := s.db.ExecContext(ctx, `UPDATE statuses SET ticket = nullif(?5, ''),
			ticket_at = CASE WHEN ?5 <> '' AND (ticket IS NULL OR ticket <> ?5 AND (ticket = 'seek' OR ?5 = 'seek' OR ?5 > ticket))
				THEN ?6 ELSE ticket_at END
		WHERE concert_id = ?1 AND member_id = ?2 AND (?5 IN ('seek', '') OR status = 'going') AND EXISTS (
			SELECT 1 FROM concerts c WHERE c.id = statuses.concert_id AND c.group_id = ?3 AND c.deleted_at IS NULL AND c.date >= ?4)
		AND EXISTS (SELECT 1 FROM members m WHERE m.id = statuses.member_id AND m.group_id = ?3)`,
		concertID, memberID, groupID, today, ticket, s.timestamp())
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil || n > 0 {
		return err
	}
	if ticket == "" {
		// A clear that matched nothing is done only if there is no answer at all; else the
		// concert is past or not the group's, and a hidden ticket would stay.
		var answered bool
		if err := s.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM statuses WHERE concert_id = ? AND member_id = ?)",
			concertID, memberID).Scan(&answered); err != nil || !answered {
			return err
		}
	}
	return ErrNoTicket
}
