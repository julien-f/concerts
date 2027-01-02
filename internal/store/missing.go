package store

import (
	"context"
	"encoding/json"
	"strings"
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

// followed holds for a row of concerts whose group follows its venue: no sync would clear a notice on another's.
const followed = "EXISTS (SELECT 1 FROM group_venues v WHERE v.group_id = concerts.group_id AND v.venue = concerts.source)"

// MissingEvents lists the source's events after today (a site may drop the day's show), live in some group
// following it and without a notice, whose id is not in listed, the least recently checked first: the date the
// source last gave, not the row's, which a member may have corrected (a row so edited alone is left out), and the
// page. A row older than event_pages gives its own date and ticket link, unless edited; once none is left (they
// are upcoming since before 2027-02), drop that fallback.
func (s *Store) MissingEvents(ctx context.Context, source string, listed []string, today string) ([]EventPage, error) {
	ids, err := json.Marshal(append([]string{}, listed...)) // nil would be JSON null
	if err != nil {
		return nil, err
	}
	return queryAll(ctx, s.db, func(e *EventPage) []any { return []any{&e.SourceID, &e.Date, &e.Page} },
		`SELECT concerts.source_id, coalesce(p.date, concerts.date), coalesce(p.page, concerts.ticket_url, '')
		FROM concerts LEFT JOIN event_pages p ON p.source = concerts.source AND p.source_id = concerts.source_id
		WHERE concerts.source = ?1 AND concerts.deleted_at IS NULL AND concerts.notice IS NULL AND `+followed+`
			AND concerts.date > ?2 AND coalesce(p.date, concerts.date) > ?2
			AND (concerts.date IS p.date OR NOT `+edited+`)
			AND concerts.source_id NOT IN (SELECT value FROM json_each(?3))
		GROUP BY concerts.source_id
		ORDER BY p.checked_at IS NOT NULL, p.checked_at, 2, 1`, source, today, string(ids))
}

// EventChecked records that e's page, missing from source's listing, was read or tried; gone gives the notice Gone
// to its live rows after today without one, in the groups following source, but one a member edited and dated
// otherwise than e. It returns how many.
func (s *Store) EventChecked(ctx context.Context, source string, e EventPage, gone bool, today string) (int64, error) {
	now := s.timestamp()
	if _, err := s.db.ExecContext(ctx, `INSERT INTO event_pages (source, source_id, date, page, checked_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT DO UPDATE SET checked_at = excluded.checked_at`, source, e.SourceID, e.Date, e.Page, now); err != nil || !gone {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE concerts SET notice = 'gone', notice_at = ?, notice_date = date
		WHERE source = ? AND source_id = ? AND deleted_at IS NULL AND notice IS NULL AND `+followed+`
			AND date > ? AND (date = ? OR NOT `+edited+`)`,
		now, source, e.SourceID, today, e.Date)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// RenameImports gives the group's upcoming rows of source, tombstones included, missing from listed, its whole
// listing's ids, the id of the event they are back under: the same bill that day, or the same Show whatever the
// day. Only when one row and one event without a row match each other alone: else which is which is a guess.
// A live row a member edited keeps its id if the event is at another date, which the sync would not give it: the
// event is inserted, and the row called gone. ApplyImports then updates them, so answers stay and a new date is a move. It returns how many.
func (s *Store) RenameImports(ctx context.Context, groupID int64, source string, events []Event, listed []string, today string) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	type row struct {
		id                     int64
		sourceID, artist, date string
		keepsDate              bool
	}
	rows, err := queryAll(ctx, tx, func(r *row) []any { return []any{&r.id, &r.sourceID, &r.artist, &r.date, &r.keepsDate} },
		"SELECT id, source_id, artist, date, deleted_at IS NULL AND "+edited+" FROM concerts WHERE group_id = ? AND source = ?", groupID, source)
	if err != nil {
		return 0, err
	}
	known, still := map[string]bool{}, map[string]bool{}
	for _, r := range rows {
		known[r.sourceID] = true
	}
	for _, id := range listed {
		still[id] = true
	}
	matches := map[int][]Event{} // by index in rows, the events it may be, their ids clean
	taken := map[string]int{}    // by event id, the rows it may be
	for _, e := range events {
		id, ok := CleanSourceID(e.SourceID)
		if !ok || known[id] || e.Date < today {
			continue
		}
		for i, r := range rows {
			if still[r.sourceID] || r.date < today {
				continue
			}
			if e.Show != "" && strings.HasPrefix(r.sourceID, e.Show+" ") || e.Show == "" && r.date == e.Date && SameBill(r.artist, e.Artist) {
				e.SourceID = id
				matches[i] = append(matches[i], e)
				taken[id]++
			}
		}
	}
	n := 0
	for i, es := range matches {
		if len(es) != 1 || taken[es[0].SourceID] != 1 || rows[i].keepsDate && rows[i].date != es[0].Date {
			continue
		}
		if _, err := tx.ExecContext(ctx, "UPDATE concerts SET source_id = ? WHERE id = ?", es[0].SourceID, rows[i].id); err != nil {
			return 0, err
		}
		n++
	}
	return n, tx.Commit()
}
