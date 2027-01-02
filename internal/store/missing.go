package store

import (
	"context"
	"encoding/json"
)

// EventPage is an event as its source last listed it: its date and its page on the venue's site.
type EventPage struct{ SourceID, Date, Page string }

// PutEventPages keeps the date and page of events source lists, by clean source id, replacing what was kept.
func (s *Store) PutEventPages(ctx context.Context, source string, events []EventPage) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, e := range events {
		if _, err := tx.ExecContext(ctx, `INSERT INTO event_pages (source, source_id, date, page) VALUES (?, ?, ?, ?)
			ON CONFLICT DO UPDATE SET date = excluded.date, page = excluded.page`, source, e.SourceID, e.Date, e.Page); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// MissingEvents lists the source's upcoming events, live in some group and without a notice, whose id is not in
// listed, the least recently checked first: the date the source last gave, not the row's, which a member may have
// corrected (a row so edited alone is left out), and the page. A row older than event_pages gives its own date and
// ticket link, unless edited; once none is left (they are upcoming since before 2027-02), drop that fallback.
func (s *Store) MissingEvents(ctx context.Context, source string, listed []string, today string) ([]EventPage, error) {
	ids, err := json.Marshal(append([]string{}, listed...)) // nil would be JSON null
	if err != nil {
		return nil, err
	}
	return queryAll(ctx, s.db, func(e *EventPage) []any { return []any{&e.SourceID, &e.Date, &e.Page} },
		`SELECT concerts.source_id, coalesce(p.date, concerts.date), coalesce(p.page, concerts.ticket_url, '')
		FROM concerts LEFT JOIN event_pages p ON p.source = concerts.source AND p.source_id = concerts.source_id
		WHERE concerts.source = ?1 AND concerts.deleted_at IS NULL AND concerts.notice IS NULL
			AND concerts.date >= ?2 AND coalesce(p.date, concerts.date) >= ?2
			AND (concerts.date IS p.date OR NOT `+edited+`)
			AND concerts.source_id NOT IN (SELECT value FROM json_each(?3))
		GROUP BY concerts.source_id
		ORDER BY p.checked_at IS NOT NULL, p.checked_at, 2, 1`, source, today, string(ids))
}

// EventChecked records that e's page, missing from source's listing, was read or tried; gone gives its live
// upcoming rows without a notice the notice Gone, but one a member edited and dated otherwise than e. It
// returns how many.
func (s *Store) EventChecked(ctx context.Context, source string, e EventPage, gone bool, today string) (int64, error) {
	now := s.timestamp()
	if _, err := s.db.ExecContext(ctx, `INSERT INTO event_pages (source, source_id, date, page, checked_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT DO UPDATE SET checked_at = excluded.checked_at`, source, e.SourceID, e.Date, e.Page, now); err != nil || !gone {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE concerts SET notice = 'gone', notice_at = ?, notice_date = date
		WHERE source = ? AND source_id = ? AND deleted_at IS NULL AND notice IS NULL AND date >= ? AND (date = ? OR NOT `+edited+`)`,
		now, source, e.SourceID, today, e.Date)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
