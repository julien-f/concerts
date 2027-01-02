package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// memberReserve is the part of MaxConcerts imports never take, so members can still add concerts.
const memberReserve = 100

// maxSourceIDBytes caps a venue's event id: a URL at most, as the venue serves it.
const maxSourceIDBytes = 256

// ErrSourceID is returned for a source id CleanSourceID refuses.
var ErrSourceID = errors.New("invalid source id")

// What a venue says of a concert it announced (Concert.VenueNotice, ADR 0021).
const (
	Cancelled = "cancelled"
	Postponed = "postponed"
	Gone      = "gone" // no longer announced at its date
)

// Event is one concert a venue lists: its editable fields, already cleaned and validated
// (validate.Concert), its VenueNotice (Cancelled, Postponed or ""), and the venue's stable id for it.
type Event struct {
	SourceID string
	Show     string // the show each date's id starts with, then a space and the date (RPO); "" for an id of its own
	Concert
}

// ImportCounts is what ApplyImports did with each event.
type ImportCounts struct {
	Inserted int
	Updated  int // rows the import owns, changed
	Moved    int // of Updated, those whose date changed
	Noticed  int // live rows, edited ones included, whose notice was set, changed or cleared
	// Skipped:
	Past      int // dated before today
	Duplicate int // the group already has it, from another source or added by hand, live or deleted
	Kept      int // a member deleted its row or edited more than its genre
	Full      int // over the imports' share of MaxConcerts
	BadID     int // source id refused by CleanSourceID
	Cancelled int // already cancelled when first listed
	// Unfollowed: every event, when the group stopped following the source after the sync read its followers.
	Unfollowed int
}

// CleanSourceID collapses whitespace runs in id; it reports false unless the result is
// 1 to maxSourceIDBytes bytes of printable UTF-8.
func CleanSourceID(id string) (string, bool) {
	id = strings.Join(strings.Fields(id), " ")
	return id, id != "" && len(id) <= maxSourceIDBytes && utf8.ValidString(id) &&
		!strings.ContainsFunc(id, func(r rune) bool { return !unicode.IsGraphic(r) })
}

// artistSeparators join the artists of a bill: « A + B » is a duplicate of « A ».
var artistSeparators = []string{" + ", " • ", " / ", ", ", " & "}

// SameBill reports whether the artist keys are equal or one is the other followed by a separator.
func SameBill(a, b string) bool {
	a, b = nameKey(a), nameKey(b)
	if len(a) < len(b) {
		a, b = b, a
	}
	rest, ok := strings.CutPrefix(a, b)
	return ok && (rest == "" || slices.ContainsFunc(artistSeparators, func(sep string) bool { return strings.HasPrefix(rest, sep) }))
}

// ApplyImports applies a venue's events to the group in one transaction, none if the group no
// longer follows the venue (Unfollowed): a new event is
// inserted unless the group has the same bill or ticket link that day from elsewhere; a row the import owns
// (live, never edited beyond its genre) is updated in place without a revision; a deleted or edited row is left
// as is, but for the notice of an edited one (setNotice). Inserts and moves into the future stop at MaxConcerts-memberReserve upcoming concerts.
func (s *Store) ApplyImports(ctx context.Context, groupID int64, source string, events []Event, today string) (ImportCounts, error) {
	var n ImportCounts
	if source == "" {
		return n, errors.New("import without a source")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return n, err
	}
	defer func() { _ = tx.Rollback() }()
	var following bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM group_venues WHERE group_id = ? AND venue = ?)",
		groupID, source).Scan(&following); err != nil {
		return n, err
	}
	if !following {
		n.Unfollowed = len(events)
		return n, nil
	}
	var upcoming int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM concerts WHERE group_id = ? AND deleted_at IS NULL AND date >= ?",
		groupID, today).Scan(&upcoming); err != nil {
		return n, err
	}
	now := s.timestamp() // one for all: Changes tells by it a move from the notice set with it
	for _, e := range events {
		id, ok := CleanSourceID(e.SourceID)
		switch {
		case !ok:
			n.BadID++
			continue
		case e.Date < today:
			n.Past++
			continue
		}
		var rowID int64
		var date string
		var deleted, frozen bool
		err := tx.QueryRowContext(ctx, `SELECT id, date, deleted_at IS NOT NULL, `+edited+`
			FROM concerts WHERE group_id = ? AND source = ? AND source_id = ?`,
			groupID, source, id).Scan(&rowID, &date, &deleted, &frozen)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			if e.VenueNotice == Cancelled {
				n.Cancelled++
				continue
			}
			if dup, err := hasBill(ctx, tx, groupID, source, e.Concert); err != nil {
				return n, err
			} else if dup {
				n.Duplicate++
				continue
			}
			if upcoming >= MaxConcerts-memberReserve {
				n.Full++
				continue
			}
			inserted, err := s.insertImport(ctx, tx, groupID, source, id, e.Concert, today)
			if err != nil {
				return n, err
			}
			if inserted != 0 {
				n.Inserted++
				upcoming++
				if _, err := setNotice(ctx, tx, inserted, e, now); err != nil {
					return n, err
				}
			}
		case err != nil:
			return n, err
		case deleted || frozen:
			n.Kept++
			noticed, err := setNotice(ctx, tx, rowID, e, now)
			if err != nil {
				return n, err
			}
			n.Noticed += noticed
		default:
			intoFuture := date < today
			if intoFuture && upcoming >= MaxConcerts-memberReserve {
				n.Full++
				continue
			}
			noticed, err := setNotice(ctx, tx, rowID, e, now) // first: it reads the date before the move
			if err != nil {
				return n, err
			}
			n.Noticed += noticed
			res, err := tx.ExecContext(ctx, "UPDATE concerts SET "+setOthers+", genre = "+importGenre+", "+setMovedBySync+`
				WHERE id = ? AND deleted_at IS NULL AND NOT `+edited+` AND (`+othersDiffer+` OR genre IS NOT `+importGenre+`)`,
				slices.Concat(others(e.Concert), []any{e.Genre, e.Genre}, movedBySync(e.Concert, now), []any{rowID}, others(e.Concert), []any{e.Genre, e.Genre})...)
			if err != nil {
				return n, err
			}
			if changed, err := res.RowsAffected(); err != nil {
				return n, err
			} else if changed > 0 {
				n.Updated++
				if date != e.Date {
					n.Moved++
				}
				if intoFuture {
					upcoming++
				}
			}
		}
	}
	return n, commitWithin(ctx, tx, groupID, today)
}

// setNotice gives the live row id the notice of e, which its venue lists, in a sync at now: "" clears any. A row
// whose date a member changed is left alone unless e is at that date: it may be right about another one. Changed
// means neither the date the venue last gave (event_pages, replaced after the imports) nor the row's when it got
// its notice. An edited row loses its notice only to an event at its date. It returns the rows changed.
func setNotice(ctx context.Context, tx *sql.Tx, id int64, e Event, now string) (int, error) {
	res, err := tx.ExecContext(ctx, `UPDATE concerts SET
			withdrawn_at = iif(notice = 'cancelled' AND ?1 = '', ?2, withdrawn_at),
			withdrawn_from = iif(notice = 'cancelled' AND ?1 = '', notice_at, withdrawn_from),
			notice = nullif(?1, ''), notice_at = iif(?1 = '', NULL, ?2), notice_date = iif(?1 = '', NULL, date)
		WHERE id = ?3 AND deleted_at IS NULL AND notice IS NOT nullif(?1, '') AND (NOT `+edited+` OR date = ?4 OR ?1 <> '' AND
			(date = notice_date OR date = (SELECT p.date FROM event_pages p WHERE p.source = concerts.source AND p.source_id = concerts.source_id)))`,
		e.VenueNotice, now, id, e.Date)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// importGenre, taking the venue's genre twice, is the genre a sync gives a row it owns: a member's
// genre-only edit wins (the row has a revision, all genre only), and once emptied the venue's applies again.
const importGenre = `CASE WHEN EXISTS (SELECT 1 FROM concert_revisions r WHERE r.concert_id = concerts.id)
	THEN coalesce(genre, nullif(?, '')) ELSE nullif(?, '') END`

// hasBill reports whether the group has a concert on c's date, live or deleted, from another
// source or added by hand, with the same bill or the same ticket link: a source's own rows are
// its other shows that day. A live one cancelled or gone is no such concert: this may be where it moved.
func hasBill(ctx context.Context, tx *sql.Tx, groupID int64, source string, c Concert) (bool, error) {
	cs, err := concertsOn(ctx, tx, groupID, c.Date)
	if err != nil {
		return false, err
	}
	for _, o := range cs {
		off := !o.Deleted && (o.VenueNotice == Cancelled || o.VenueNotice == Gone)
		if o.Source != source && !off && (SameBill(o.Artist, c.Artist) || (c.TicketURL != "" && o.TicketURL == c.TicketURL)) {
			return true, nil
		}
	}
	return false, nil
}

// insertImport adds an imported concert, purging a row at the row cap; it returns its id, 0 if the row already exists.
func (s *Store) insertImport(ctx context.Context, tx *sql.Tx, groupID int64, source, sourceID string, c Concert, today string) (int64, error) {
	if err := purgeIfFull(ctx, tx, groupID, today); err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO concerts
		(group_id, token, `+editableColumns+`, source, source_id, created_at)
		VALUES (?, ?, ?, ?, nullif(?, ''), ?, nullif(?, ''), nullif(?, ''), nullif(?, ''), nullif(?, ''), nullif(?, ''), nullif(?, ''), ?, nullif(?, ''), ?, ?, ?)
		ON CONFLICT (group_id, source, source_id) WHERE source IS NOT NULL DO NOTHING`,
		append(append([]any{groupID, newToken()}, editable(c)...), source, sourceID, s.timestamp())...)
	if err != nil {
		return 0, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return 0, err
	}
	return res.LastInsertId()
}
