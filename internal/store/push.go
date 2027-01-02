package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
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

// PushTarget is a member to subscribe, in their group.
type PushTarget struct{ GroupID, MemberID int64 }

// LimitError is Subscribe's ErrLimit: the member in GroupID already has MaxSubscriptions other rows.
type LimitError struct{ GroupID int64 }

func (e *LimitError) Error() string { return fmt.Sprintf("group %d: %v", e.GroupID, ErrLimit) }
func (e *LimitError) Unwrap() error { return ErrLimit }

// Subscribe records a browser's push subscription from deviceID (0: none) for each target, all or
// nothing: past MaxSubscriptions for one target's member, it returns a *LimitError (an ErrLimit) and
// changes nothing. Each replaces that endpoint's row in the target's group, even another member's
// (the phone changed hands); a new or moved row gets no past events.
func (s *Store) Subscribe(ctx context.Context, deviceID int64, targets []PushTarget, endpoint string, p256dh, auth []byte) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, t := range targets {
		if err := s.subscribe(ctx, tx, deviceID, t, endpoint, p256dh, auth); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Refresh is a page load's re-post of the browser's subscription: it subscribes t, accountID's member,
// from deviceID as Subscribe does, only if the endpoint already has a row from deviceID, or one without
// device (from before accounts) of accountID's members, whose rows of this endpoint then get deviceID.
// Else ErrNotFound: a browser turned off, or only another account's or device's, must not sign up. A
// group joined later thus follows a subscribed device.
func (s *Store) Refresh(ctx context.Context, accountID, deviceID int64, t PushTarget, endpoint string, p256dh, auth []byte) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	const legacy = "device_id IS NULL AND member_id IN (SELECT id FROM members WHERE account_id = ?3)"
	var on bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM push_subscriptions WHERE endpoint = ?1 AND (device_id = ?2 OR "+legacy+"))",
		endpoint, deviceID, accountID).Scan(&on); err != nil {
		return err
	}
	if !on {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, "UPDATE push_subscriptions SET device_id = nullif(?2, 0) WHERE endpoint = ?1 AND "+legacy,
		endpoint, deviceID, accountID); err != nil {
		return err
	}
	if err := s.subscribe(ctx, tx, deviceID, t, endpoint, p256dh, auth); err != nil {
		return err
	}
	return tx.Commit()
}

// subscribe is Subscribe for one target, within tx.
func (s *Store) subscribe(ctx context.Context, tx *sql.Tx, deviceID int64, t PushTarget, endpoint string, p256dh, auth []byte) error {
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM push_subscriptions WHERE member_id = ? AND NOT (group_id = ? AND endpoint = ?)",
		t.MemberID, t.GroupID, endpoint).Scan(&n); err != nil {
		return err
	}
	if n >= MaxSubscriptions {
		return &LimitError{GroupID: t.GroupID}
	}
	now := s.timestamp()
	_, err := tx.ExecContext(ctx, `INSERT INTO push_subscriptions (group_id, member_id, endpoint, p256dh, auth, created_at, notified_until, device_id)
		VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?6, nullif(?7, 0))
		ON CONFLICT (group_id, endpoint) DO UPDATE SET p256dh = excluded.p256dh, auth = excluded.auth,
			notified_until = CASE WHEN member_id = excluded.member_id THEN notified_until ELSE excluded.notified_until END,
			daily_on = CASE WHEN member_id = excluded.member_id THEN daily_on END,
			member_id = excluded.member_id, device_id = excluded.device_id`,
		t.GroupID, t.MemberID, endpoint, p256dh, auth, now, deviceID)
	return err
}

// Unsubscribe deletes endpoint's rows of deviceID and of accountID's members (from before accounts
// included), in every group: notifications are turned off per browser. Another account's rows stay, so
// knowing an endpoint cannot turn someone off elsewhere.
func (s *Store) Unsubscribe(ctx context.Context, accountID, deviceID int64, endpoint string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM push_subscriptions WHERE endpoint = ?1
		AND (device_id = ?2 OR member_id IN (SELECT id FROM members WHERE account_id = ?3))`, endpoint, deviceID, accountID)
	return err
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

// SetPushKinds sets the event kinds memberID gets, which web validates: with own, as their group's own
// setting (none: « Rien pour ce groupe »); else as their account's, which the member then follows,
// ErrNotClaimed if they have none. ErrNotFound if no such member.
func (s *Store) SetPushKinds(ctx context.Context, memberID int64, kinds []string, own bool) error {
	joined := strings.Join(kinds, " ")
	if own {
		res, err := s.db.ExecContext(ctx, "UPDATE members SET own_push_kinds = ? WHERE id = ?", joined, memberID)
		if err != nil {
			return err
		}
		return mustAffect(res)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var account sql.NullInt64
	err = tx.QueryRowContext(ctx, "SELECT account_id FROM members WHERE id = ?", memberID).Scan(&account)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return ErrNotFound
	case err != nil:
		return err
	case !account.Valid:
		return ErrNotClaimed
	}
	if _, err := tx.ExecContext(ctx, "UPDATE accounts SET push_kinds = ? WHERE id = ?", joined, account.Int64); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE members SET own_push_kinds = NULL WHERE id = ?", memberID); err != nil {
		return err
	}
	return tx.Commit()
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
	DailyOn       string // Paris date of its last daily run, "" if none
}

// Subscriptions lists every push subscription, by group then member.
func (s *Store) Subscriptions(ctx context.Context) ([]Subscription, error) {
	type row struct {
		Subscription
		until, kinds string
	}
	rows, err := queryAll(ctx, s.db, func(r *row) []any {
		return []any{&r.ID, &r.GroupID, &r.GroupName, &r.MemberID, &r.Endpoint, &r.P256dh, &r.Auth, &r.until, &r.kinds, &r.DailyOn}
	}, `SELECT p.id, p.group_id, g.name, p.member_id, p.endpoint, p.p256dh, p.auth, p.notified_until, `+effectiveKinds+`,
		coalesce(p.daily_on, '')
		FROM push_subscriptions p JOIN groups g ON g.id = p.group_id JOIN members m ON m.id = p.member_id
		LEFT JOIN accounts a ON a.id = m.account_id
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

// SetDaily records date (Paris) as the day sub's daily run went through.
func (s *Store) SetDaily(ctx context.Context, subID int64, date string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE push_subscriptions SET daily_on = ? WHERE id = ?", date, subID)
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
	VenueNotice   string    // the concert's, as Concert.VenueNotice
	Rescheduled   bool      // as Concert.Rescheduled
	Member        string    // who added or answered
	Status        string    // Going or Interested, "" for an added concert
	Ticket        string    // SpareN for a ticket event, else ""
	At            time.Time // when the concert was added, the answer given or the ticket set
}

// pushEventSelect starts pushEventFields' columns; each query adds the member, the status, the ticket and At.
const pushEventSelect = `SELECT c.id, c.token, c.artist, c.date, coalesce(c.time, ''), c.venue,
	coalesce(c.ticket_url, ''), c.sold_out, ` + noticeColumns + ", "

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

// Activity is Answers limited to concerts memberID answered, « J'y vais » or « Ça m'intéresse ».
func (s *Store) Activity(ctx context.Context, groupID, memberID int64, from, to time.Time, today string) ([]PushEvent, error) {
	return s.answers(ctx, `AND EXISTS (SELECT 1 FROM statuses me WHERE me.concert_id = s.concert_id AND me.member_id = ?3)`,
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
// memberID answered status, by date then time, none cancelled; with unrated, only those memberID hasn't
// rated, none postponed without a new date: it did not take place then.
func (s *Store) Answered(ctx context.Context, groupID, memberID int64, from, to, status string, unrated bool) ([]PushEvent, error) {
	return queryAll(ctx, s.db, pushEventFields, pushEventSelect+`'', s.status, '', coalesce(s.answered_at, c.created_at)
		FROM statuses s JOIN concerts c ON c.id = s.concert_id
		WHERE c.group_id = ? AND c.deleted_at IS NULL AND c.date >= ? AND c.date <= ? AND s.member_id = ? AND s.status = ?
			AND c.notice IS NOT 'cancelled' AND (NOT ? OR s.rating IS NULL AND NOT `+stillPostponed+`)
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

// Change kinds: what happened to a concert a member answered.
const (
	Moved    = "moved"    // its date, time or venue changed
	Deleted  = "deleted"  // and is still deleted
	Restored = "restored" // a deletion undone
	// Cancelled and Postponed: its venue says so.
	Withdrawn = "withdrawn" // its venue no longer says it is cancelled
)

// Change is a concert's move, deletion, restore or its venue's notice that a member who answered it may be told: Member is
// its author, "" for the sync or a deleted member; Status the recipient's answer; At when it happened.
type Change struct {
	PushEvent
	Kind string
}

// Changes lists what others did in (from, to] to the group's concerts dated today or later that memberID
// answered, oldest first: with bySync, the sync's moves and the venue's notices, once for both from
// one sync, and withdrawals of a cancellation up to from; else members' moves, deletions of concerts still
// deleted, and restores of a deletion up to from, which a member was thus told. Unlike its neighbours, it
// reads deleted rows; a concert moved then deleted is listed as deleted only.
func (s *Store) Changes(ctx context.Context, groupID, memberID int64, from, to time.Time, today string, bySync bool) ([]Change, error) {
	sel := func(at, kind, by string) string {
		return pushEventSelect + `coalesce(a.name, ''), me.status, '', ` + at + `, ` + kind + `
			FROM concerts c JOIN statuses me ON me.concert_id = c.id AND me.member_id = ?3 LEFT JOIN members a ON a.id = ` + by + `
			WHERE c.group_id = ?1 AND c.date >= ?2 AND ` + at + ` > ?4 AND ` + at + ` <= ?5 AND ` + by + ` IS NOT ?3 `
	}
	q := sel("c.moved_at", "'"+Moved+"'", "c.moved_by") + "AND c.deleted_at IS NULL AND c.moved_by_sync = ?6"
	if bySync {
		const (
			noticed   = "c.notice IN ('cancelled', 'postponed')"
			withdrawn = "c.notice IS NULL AND c.withdrawn_from <= ?4"
		)
		// The notice's words give the date set by the same sync (ApplyImports): not told as a move too.
		q += " AND NOT coalesce(" + noticed + " AND c.notice_at = c.moved_at, 0)" +
			" AND NOT coalesce(" + withdrawn + " AND c.withdrawn_at = c.moved_at, 0)" +
			" UNION ALL " + sel("c.notice_at", "c.notice", "NULL") + "AND c.deleted_at IS NULL AND " + noticed +
			" UNION ALL " + sel("c.withdrawn_at", "'"+Withdrawn+"'", "NULL") + "AND c.deleted_at IS NULL AND " + withdrawn
	} else { // imports never delete nor restore
		q += " UNION ALL " + sel("c.deleted_at", "'"+Deleted+"'", "c.deleted_by") +
			" UNION ALL " + sel("c.restored_at", "'"+Restored+"'", "c.restored_by") +
			"AND c.deleted_at IS NULL AND c.restored_from <= ?4 AND c.deleted_by IS NOT ?3"
	}
	return queryAll(ctx, s.db, func(c *Change) []any { return append(pushEventFields(&c.PushEvent), &c.Kind) },
		q+" ORDER BY 14, 1", groupID, today, memberID, utc(from), utc(to), bySync)
}

func pushEventFields(e *PushEvent) []any {
	return []any{&e.ID, &e.Token, &e.Artist, &e.Date, &e.Time, &e.Venue, &e.TicketURL, &e.SoldOut, &e.VenueNotice, &e.Rescheduled, &e.Member, &e.Status, &e.Ticket, timestampScanner{&e.At}}
}

func utc(t time.Time) string { return t.UTC().Format(time.RFC3339) }
