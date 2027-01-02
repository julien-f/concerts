package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Follow makes the group import venue's agenda; following it again changes nothing.
// ErrNotFound if there is no such group.
func (s *Store) Follow(ctx context.Context, groupID int64, venue string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM groups WHERE id = ?", groupID).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO group_venues (group_id, venue) VALUES (?, ?) ON CONFLICT DO NOTHING",
		groupID, venue); err != nil {
		return err
	}
	return tx.Commit()
}

// Unfollow stops the group importing venue's agenda and deletes, past ones included, the
// venue's live rows nobody answered or edited (a genre-only edit is no edit); it returns how
// many. Tombstones and the other rows stay. ErrNotFound if the group does not follow venue.
func (s *Store) Unfollow(ctx context.Context, groupID int64, venue string) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, "DELETE FROM group_venues WHERE group_id = ? AND venue = ?", groupID, venue)
	if err != nil {
		return 0, err
	}
	if err := mustAffect(res); err != nil {
		return 0, err
	}
	res, err = tx.ExecContext(ctx, `DELETE FROM concerts WHERE group_id = ? AND source = ? AND deleted_at IS NULL
		AND NOT EXISTS (SELECT 1 FROM statuses s WHERE s.concert_id = concerts.id)
		AND NOT `+edited, groupID, venue)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	return n, tx.Commit()
}

// Followers returns the ids of the groups following venue, in id order.
func (s *Store) Followers(ctx context.Context, venue string) ([]int64, error) {
	return queryAll(ctx, s.db, func(id *int64) []any { return []any{id} },
		"SELECT group_id FROM group_venues WHERE venue = ? ORDER BY group_id", venue)
}

// Followed returns the keys of the venues the group follows, sorted.
func (s *Store) Followed(ctx context.Context, groupID int64) ([]string, error) {
	return queryAll(ctx, s.db, func(v *string) []any { return []any{v} },
		"SELECT venue FROM group_venues WHERE group_id = ? ORDER BY venue", groupID)
}

// HasAffiche reports whether the group's « À l'affiche » has anything: a followed venue, or an upcoming
// live import (some are kept after an unfollow).
func (s *Store) HasAffiche(ctx context.Context, groupID int64, today string) (bool, error) {
	var has bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM group_venues WHERE group_id = ?1)
		OR EXISTS (SELECT 1 FROM concerts WHERE group_id = ?1 AND date >= ?2 AND source IS NOT NULL AND deleted_at IS NULL)`,
		groupID, today).Scan(&has)
	return has, err
}

// Venues returns the venues of the group's live concerts, past ones included, most used first, then by name.
func (s *Store) Venues(ctx context.Context, groupID int64) ([]string, error) {
	return queryAll(ctx, s.db, func(v *string) []any { return []any{v} },
		`SELECT venue FROM concerts WHERE group_id = ? AND deleted_at IS NULL
		GROUP BY venue ORDER BY count(*) DESC, venue`, groupID)
}

// EventDetail is what an event's page (and the ticketing page it links to) gave, "" for what
// it had none of; ReadAt is when it was read, zero for a row to read again: read before
// migration 0019, or its ticketing page not reached (migration 0014's meaning is superseded).
type EventDetail struct {
	Date, Time, Price, TicketURL, Address, Description, OnSaleDate string
	Venue                                                          string // the hall, for a listing that gives the town only
	Listen                                                         string // as store.Concert's
	ReadAt                                                         time.Time
}

// EventDetail returns what was kept of the page of source's event sourceID, or ErrNotFound.
func (s *Store) EventDetail(ctx context.Context, source, sourceID string) (EventDetail, error) {
	id, ok := CleanSourceID(sourceID)
	if !ok {
		return EventDetail{}, ErrSourceID
	}
	var d EventDetail
	var readAt sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT date, coalesce(time, ''), coalesce(price, ''), coalesce(ticket_url, ''),
		coalesce(address, ''), coalesce(description, ''), coalesce(on_sale_date, ''), coalesce(listen, ''),
		coalesce(venue, ''), read_at FROM event_details WHERE source = ? AND source_id = ?`,
		source, id).Scan(&d.Date, &d.Time, &d.Price, &d.TicketURL, &d.Address, &d.Description, &d.OnSaleDate, &d.Listen, &d.Venue, &readAt)
	if errors.Is(err, sql.ErrNoRows) {
		return EventDetail{}, ErrNotFound
	}
	if err == nil && readAt.Valid {
		d.ReadAt, err = time.Parse(time.RFC3339, readAt.String)
	}
	return d, err
}

// PutEventDetail keeps what the page of source's event sourceID gave, replacing what was kept:
// read now, or with unread to read again (d.ReadAt is ignored).
func (s *Store) PutEventDetail(ctx context.Context, source, sourceID string, d EventDetail, unread bool) error {
	id, ok := CleanSourceID(sourceID)
	if !ok {
		return ErrSourceID
	}
	var readAt any = s.timestamp()
	if unread {
		readAt = nil
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO event_details
		(source, source_id, date, time, price, ticket_url, address, description, on_sale_date, listen, venue, read_at)
		VALUES (?, ?, ?, nullif(?, ''), nullif(?, ''), nullif(?, ''), nullif(?, ''), nullif(?, ''), nullif(?, ''), nullif(?, ''), nullif(?, ''), ?)
		ON CONFLICT DO UPDATE SET date = excluded.date, time = excluded.time, price = excluded.price,
			ticket_url = excluded.ticket_url, address = excluded.address, description = excluded.description,
			on_sale_date = excluded.on_sale_date, listen = excluded.listen, venue = excluded.venue, read_at = excluded.read_at`,
		source, id, d.Date, d.Time, d.Price, d.TicketURL, d.Address, d.Description, d.OnSaleDate, d.Listen, d.Venue, readAt)
	return err
}

// PruneEventDetails deletes what was kept of events dated before today, their pages' addresses included; it
// returns how many details.
func (s *Store) PruneEventDetails(ctx context.Context, today string) (int64, error) {
	if _, err := s.db.ExecContext(ctx, "DELETE FROM event_pages WHERE date < ?", today); err != nil {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx, "DELETE FROM event_details WHERE date < ?", today)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
