package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// MaxSubscriptions bounds one member's push subscriptions, so a leaked link cannot make the
// notifier call endless URLs.
const MaxSubscriptions = 10

const (
	newFor    = 7 * 24 * time.Hour // how long an import is « Nouveau »
	firstSync = 24 * time.Hour     // after a venue's first import, what its first sync brought
)

// NewImports returns the « Nouveau » test over cs, a group's live concerts: an import created
// within newFor of now, and not within firstSync of its venue's first import still in cs, which
// only shows the venue was followed.
func NewImports(cs []Concert, now time.Time) func(Concert) bool {
	first := map[string]time.Time{}
	for _, c := range cs {
		if t, ok := first[c.Source]; c.Source != "" && (!ok || c.CreatedAt.Before(t)) {
			first[c.Source] = c.CreatedAt
		}
	}
	return func(c Concert) bool {
		return c.Source != "" && now.Sub(c.CreatedAt) < newFor && c.CreatedAt.Sub(first[c.Source]) >= firstSync
	}
}

// PushKey returns the VAPID private key, storing candidate first if there is none yet: serve
// and notify may both start on an empty table, and must end up with the same key.
func (s *Store) PushKey(ctx context.Context, candidate []byte) ([]byte, error) {
	if _, err := s.db.ExecContext(ctx, "INSERT INTO push_keys (id, private_key) VALUES (1, ?) ON CONFLICT DO NOTHING", candidate); err != nil {
		return nil, err
	}
	var key []byte
	err := s.db.QueryRowContext(ctx, "SELECT private_key FROM push_keys WHERE id = 1").Scan(&key)
	return key, err
}

// Subscribe records a browser's push subscription for memberID and deviceID (0: none) in the group, replacing that
// endpoint's row in the group, even another member's (the phone changed hands). A new or moved
// row gets no past events. It returns ErrLimit past MaxSubscriptions for the member. With
// existing, it only refreshes a row the group already has, else returns ErrNotFound: a
// browser's subscription for another group, or one turned off here, must not sign it up.
func (s *Store) Subscribe(ctx context.Context, groupID, memberID, deviceID int64, endpoint string, p256dh, auth []byte, existing bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM push_subscriptions WHERE member_id = ? AND NOT (group_id = ? AND endpoint = ?)",
		memberID, groupID, endpoint).Scan(&n); err != nil {
		return err
	}
	if n >= MaxSubscriptions {
		return ErrLimit
	}
	if existing {
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM push_subscriptions WHERE group_id = ? AND endpoint = ?",
			groupID, endpoint).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
	}
	now := s.timestamp()
	if _, err := tx.ExecContext(ctx, `INSERT INTO push_subscriptions (group_id, member_id, endpoint, p256dh, auth, created_at, notified_until, device_id)
		VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?6, nullif(?7, 0))
		ON CONFLICT (group_id, endpoint) DO UPDATE SET p256dh = excluded.p256dh, auth = excluded.auth,
			notified_until = CASE WHEN member_id = excluded.member_id THEN notified_until ELSE excluded.notified_until END,
			member_id = excluded.member_id, device_id = excluded.device_id`,
		groupID, memberID, endpoint, p256dh, auth, now, deviceID); err != nil {
		return err
	}
	return tx.Commit()
}

// Unsubscribe deletes the group's row for endpoint and reports whether there was one; elsewhere
// reports whether another group still uses it, in which case the browser must keep its subscription.
func (s *Store) Unsubscribe(ctx context.Context, groupID int64, endpoint string) (deleted, elsewhere bool, err error) {
	res, err := s.db.ExecContext(ctx, "DELETE FROM push_subscriptions WHERE group_id = ? AND endpoint = ?", groupID, endpoint)
	if err != nil {
		return false, false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, false, err
	}
	err = s.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM push_subscriptions WHERE endpoint = ?)", endpoint).Scan(&elsewhere)
	return n > 0, elsewhere, err
}

// GroupSubscription returns the group's row for endpoint (ID and keys only), or ErrNotFound.
func (s *Store) GroupSubscription(ctx context.Context, groupID int64, endpoint string) (Subscription, error) {
	sub := Subscription{GroupID: groupID, Endpoint: endpoint}
	err := s.db.QueryRowContext(ctx, "SELECT id, p256dh, auth FROM push_subscriptions WHERE group_id = ? AND endpoint = ?",
		groupID, endpoint).Scan(&sub.ID, &sub.P256dh, &sub.Auth)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return sub, err
}

// SetPushKinds replaces memberID's event kinds, which web validates.
func (s *Store) SetPushKinds(ctx context.Context, memberID int64, kinds []string) error {
	res, err := s.db.ExecContext(ctx, "UPDATE members SET push_kinds = ? WHERE id = ?", strings.Join(kinds, " "), memberID)
	if err != nil {
		return err
	}
	return mustAffect(res)
}

// Subscription is a push subscription as the notifier reads it.
type Subscription struct {
	ID            int64
	GroupID       int64
	GroupName     string
	MemberID      int64
	Endpoint      string
	P256dh, Auth  []byte
	NotifiedUntil time.Time
	Kinds         []string
	RemindedOn    string // Paris date of the member's last reminder, "" if none
	AfterOn       string // Paris date of the member's last « Après mes sorties », "" if none
}

// Subscriptions lists every push subscription, by group then member.
func (s *Store) Subscriptions(ctx context.Context) ([]Subscription, error) {
	type row struct {
		Subscription
		until, kinds string
	}
	rows, err := queryAll(ctx, s.db, func(r *row) []any {
		return []any{&r.ID, &r.GroupID, &r.GroupName, &r.MemberID, &r.Endpoint, &r.P256dh, &r.Auth, &r.until, &r.kinds, &r.RemindedOn, &r.AfterOn}
	}, `SELECT p.id, p.group_id, g.name, p.member_id, p.endpoint, p.p256dh, p.auth, p.notified_until, m.push_kinds, coalesce(m.reminded_on, ''),
		coalesce(m.after_on, '')
		FROM push_subscriptions p JOIN groups g ON g.id = p.group_id JOIN members m ON m.id = p.member_id
		ORDER BY p.group_id, p.member_id, p.id`)
	if err != nil {
		return nil, err
	}
	subs := make([]Subscription, len(rows))
	for i, r := range rows {
		subs[i] = r.Subscription
		subs[i].Kinds = strings.Fields(r.kinds)
		if subs[i].NotifiedUntil, err = time.Parse(time.RFC3339, r.until); err != nil {
			return nil, err
		}
	}
	return subs, nil
}

// SetNotified records that sub's events up to until were sent or dropped.
func (s *Store) SetNotified(ctx context.Context, subID int64, until time.Time) error {
	_, err := s.db.ExecContext(ctx, "UPDATE push_subscriptions SET notified_until = ? WHERE id = ?", until.UTC().Format(time.RFC3339), subID)
	return err
}

// DeleteSubscription removes a subscription the push service says is gone.
func (s *Store) DeleteSubscription(ctx context.Context, subID int64) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM push_subscriptions WHERE id = ?", subID)
	return err
}

// SetReminded records the Paris date of memberID's last reminder.
func (s *Store) SetReminded(ctx context.Context, memberID int64, date string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE members SET reminded_on = ? WHERE id = ?", date, memberID)
	return err
}

// SetAfter records the Paris date of memberID's last « Après mes sorties ».
func (s *Store) SetAfter(ctx context.Context, memberID int64, date string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE members SET after_on = ? WHERE id = ?", date, memberID)
	return err
}

// PushEvent is something a member did that others may be told: a concert added (Status ""),
// an answer, or a ticket (Ticket not "").
type PushEvent struct {
	ID            int64  // the concert's; breaks ties between events at the same At
	Token, Artist string // the concert's
	Date, Time    string // the concert's; Time "" when unknown
	Venue         string
	TicketURL     string // "" when none
	SoldOut       bool
	Member        string    // who added or answered
	Status        string    // Going or Interested, "" for an added concert
	Ticket        string    // SpareN for a ticket event, else ""
	At            time.Time // when the concert was added, the answer given or the ticket set
}

// pushEventSelect starts pushEventFields' columns; each query adds the member, the status, the ticket and At.
const pushEventSelect = `SELECT c.id, c.token, c.artist, c.date, coalesce(c.time, ''), c.venue,
	coalesce(c.ticket_url, ''), c.sold_out, `

// Added lists the concerts other members than memberID added to the group in (from, to], live and
// dated today or later, oldest first.
func (s *Store) Added(ctx context.Context, groupID, memberID int64, from, to time.Time, today string) ([]PushEvent, error) {
	return queryAll(ctx, s.db, pushEventFields, pushEventSelect+`m.name, '', '', c.created_at
		FROM concerts c JOIN members m ON m.id = c.created_by
		WHERE c.group_id = ? AND c.source IS NULL AND c.deleted_at IS NULL AND c.date >= ?
			AND c.created_by <> ? AND c.created_at > ? AND c.created_at <= ?
		ORDER BY c.created_at, c.id`, groupID, today, memberID, utc(from), utc(to))
}

// Answers lists the answers other members than memberID gave in (from, to] to the group's live
// concerts dated today or later, oldest first; an answer cleared since is gone with its row.
func (s *Store) Answers(ctx context.Context, groupID, memberID int64, from, to time.Time, today string) ([]PushEvent, error) {
	return s.answers(ctx, "", groupID, memberID, from, to, today)
}

// FirstAnswers is Answers limited to the first answer to an import, the one bringing it into
// « Notre liste »: no other member's answer to it is older (one without answered_at predates them all).
func (s *Store) FirstAnswers(ctx context.Context, groupID, memberID int64, from, to time.Time, today string) ([]PushEvent, error) {
	return s.answers(ctx, `AND c.source IS NOT NULL AND NOT EXISTS (SELECT 1 FROM statuses o
		WHERE o.concert_id = s.concert_id AND o.member_id <> s.member_id AND (o.answered_at IS NULL
			OR o.answered_at < s.answered_at OR (o.answered_at = s.answered_at AND o.member_id < s.member_id)))`,
		groupID, memberID, from, to, today)
}

// Joins is Answers limited to concerts memberID added or answers « J'y vais »: someone joins them.
func (s *Store) Joins(ctx context.Context, groupID, memberID int64, from, to time.Time, today string) ([]PushEvent, error) {
	return s.answers(ctx, `AND (c.created_by = ?3 OR EXISTS (SELECT 1 FROM statuses me
		WHERE me.concert_id = s.concert_id AND me.member_id = ?3 AND me.status = 'going'))`,
		groupID, memberID, from, to, today)
}

// answers is Answers with the extra condition where on s, the statuses row, and c, its concert;
// where can name ?1 the group, ?2 today, ?3 the member, ?4 from and ?5 to.
func (s *Store) answers(ctx context.Context, where string, groupID, memberID int64, from, to time.Time, today string) ([]PushEvent, error) {
	return queryAll(ctx, s.db, pushEventFields, pushEventSelect+`m.name, s.status, '', s.answered_at FROM statuses s
		JOIN concerts c ON c.id = s.concert_id JOIN members m ON m.id = s.member_id
		WHERE c.group_id = ?1 AND c.deleted_at IS NULL AND c.date >= ?2
			AND s.member_id <> ?3 AND s.answered_at > ?4 AND s.answered_at <= ?5 `+where+`
		ORDER BY s.answered_at, c.id`, groupID, today, memberID, utc(from), utc(to))
}

// Answered lists the group's live concerts dated from to to (Paris dates, both included) that
// memberID answered status, by date then time; with unrated, only those memberID hasn't rated.
func (s *Store) Answered(ctx context.Context, groupID, memberID int64, from, to, status string, unrated bool) ([]PushEvent, error) {
	return queryAll(ctx, s.db, pushEventFields, pushEventSelect+`'', s.status, '', coalesce(s.answered_at, c.created_at)
		FROM statuses s JOIN concerts c ON c.id = s.concert_id
		WHERE c.group_id = ? AND c.deleted_at IS NULL AND c.date >= ? AND c.date <= ? AND s.member_id = ? AND s.status = ?
			AND (NOT ? OR s.rating IS NULL)
		ORDER BY c.date, c.time IS NOT NULL, c.time, c.id`, groupID, from, to, memberID, status, unrated)
}

// Tickets lists the spare places other members than memberID offered in (from, to] on the group's
// live concerts dated today or later, oldest first. With concerned, only on concerts memberID
// answers « Ça m'intéresse » today.
func (s *Store) Tickets(ctx context.Context, groupID, memberID int64, from, to time.Time, today string, concerned bool) ([]PushEvent, error) {
	return queryAll(ctx, s.db, pushEventFields, pushEventSelect+`m.name, s.status, s.ticket, s.ticket_at FROM statuses s
		JOIN concerts c ON c.id = s.concert_id JOIN members m ON m.id = s.member_id
		WHERE c.group_id = ?1 AND c.deleted_at IS NULL AND c.date >= ?2
			AND s.member_id <> ?3 AND s.ticket LIKE 'spare_' AND s.ticket_at > ?4 AND s.ticket_at <= ?5
			AND (NOT ?6 OR EXISTS (SELECT 1 FROM statuses me WHERE me.concert_id = s.concert_id AND me.member_id = ?3
				AND me.status = 'interested'))
		ORDER BY s.ticket_at, c.id, s.member_id`, groupID, today, memberID, utc(from), utc(to), concerned)
}

func pushEventFields(e *PushEvent) []any {
	return []any{&e.ID, &e.Token, &e.Artist, &e.Date, &e.Time, &e.Venue, &e.TicketURL, &e.SoldOut, &e.Member, &e.Status, &e.Ticket, timestampScanner{&e.At}}
}

func utc(t time.Time) string { return t.UTC().Format(time.RFC3339) }
