package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
)

// SyncSource is the source standing for the sync's run itself: ok at the end of every completed
// run, stale when none completed for staleAfter.
const SyncSource = "sync"

// BackupSource is the source standing for the nightly snapshot (concerts nightly-backup): ok or
// SourceFailed after each, stale when none succeeded for staleAfter. Manual snapshots record nothing.
const BackupSource = "backup"

// Why a source fails (ADR 0018).
const (
	SourceDown       = "down"        // a fetch failed: network, timeout, an HTTP error, 429 or 503
	SourceParser     = "parser"      // the listing no longer parses, or lists no dated item
	SourceEventPages = "event_pages" // the event pages read this run had no date
	SourceShrunk     = "shrunk"      // the listing gives under half the upcoming events of the last good one (ListingSize)
	SourceStale      = "stale"       // SyncSource or BackupSource: no good run for staleAfter
	SourceFailed     = "failed"      // BackupSource: the nightly snapshot failed
)

const (
	// downAfter is the runs in a row a SourceDown source fails before it alerts: one failure is usually transient.
	downAfter = 2
	// staleAfter without a completed sync alerts: the daily run missed once and a half.
	staleAfter = 36 * time.Hour
	// shrinkFrom is the upcoming events from which a listing down to under half is SourceShrunk, for shrinkDays:
	// a smaller one halves as a season ends, and a level that lasts is the new one.
	shrinkFrom = 10
	shrinkDays = 7
)

// Source is a source's alert state.
type Source struct {
	Key      string
	State    string // "ok" or "failing"
	Kind     string // why it fails, "" when ok
	Since    string // when it entered State, "" if never
	Failures int    // runs failed in a row
	LastOK   string // its last good read, "" if none
	Told     string // the state the operator was last told, and its kind: « failing parser »
}

// Alert is a source whose state the operator is to be told: its start (State "failing") or its
// recovery (State "ok").
type Alert struct {
	Key, State, Kind string
	Since            time.Time
}

// SourceResult records a run's outcome for the source key: kind is why it failed, "" when it
// read well. A failing source keeps the start of its failure, whatever the kinds that follow.
func (s *Store) SourceResult(ctx context.Context, key, kind string) error {
	// SET expressions read the row as it was: state and since are the old ones.
	_, err := s.db.ExecContext(ctx, `INSERT INTO sources (key, state, kind, since, failures, last_ok)
		VALUES (?1, iif(?2 = '', 'ok', 'failing'), nullif(?2, ''), ?3, iif(?2 = '', 0, 1), iif(?2 = '', ?3, NULL))
		ON CONFLICT (key) DO UPDATE SET
			since = iif(excluded.state = state, since, excluded.since),
			failures = iif(excluded.state = 'ok', 0, failures + 1),
			last_ok = coalesce(excluded.last_ok, last_ok),
			kind = excluded.kind,
			state = excluded.state`, key, kind, s.timestamp())
	return err
}

// ListingSize reports whether source key's listing, read without error today with n upcoming events, shrank
// (SourceShrunk): under half of the last one that had not, was, kept while it lasts. shrinkDays after the first
// such listing, n is the new level, accepted without a recovery told. Call it before SourceResult.
func (s *Store) ListingSize(ctx context.Context, key string, n int, today string) (was int, shrunk bool, err error) {
	var waiting bool // less than shrinkDays since the first shrunken listing, this one if none
	err = s.db.QueryRowContext(ctx, `SELECT coalesce(upcoming, 0), date(coalesce(shrunk_on, ?1), ?2) > ?1 FROM sources WHERE key = ?3`,
		today, fmt.Sprintf("+%d days", shrinkDays), key).Scan(&was, &waiting)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, false, err
	}
	under := was >= shrinkFrom && 2*n < was
	if under && waiting {
		_, err = s.db.ExecContext(ctx, "UPDATE sources SET shrunk_on = coalesce(shrunk_on, ?) WHERE key = ?", today, key)
		return was, err == nil, err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO sources (key, state, since, upcoming) VALUES (?1, 'ok', ?2, ?3)
		ON CONFLICT (key) DO UPDATE SET upcoming = excluded.upcoming, shrunk_on = NULL,
			told = iif(?4 AND told_kind = 'shrunk', 'ok', told), told_kind = iif(?4 AND told_kind = 'shrunk', NULL, told_kind)`,
		key, s.timestamp(), n, under)
	return was, false, err
}

// PendingAlerts marks SyncSource and BackupSource stale when they had no good run for staleAfter
// (never one with no good run yet, nor one already failing), then returns the alerts the operator is yet to be told, by key: a failure
// past its threshold (downAfter runs for SourceDown, at once for the others), or the recovery of
// one they were told. One that failed and recovered before they were told is never told. A told
// failure turning into another kind but SourceDown is told again: it now needs a fix.
func (s *Store) PendingAlerts(ctx context.Context) ([]Alert, error) {
	if _, err := s.db.ExecContext(ctx, `UPDATE sources SET state = 'failing', kind = ?, since = last_ok, failures = 1
		WHERE key IN (?, ?) AND state = 'ok' AND last_ok < ?`,
		SourceStale, SyncSource, BackupSource, utc(s.now().Add(-staleAfter))); err != nil {
		return nil, err
	}
	return s.DueAlerts(ctx)
}

// DueAlerts returns the alerts the operator is yet to be told, as PendingAlerts does, without
// marking stale sources first: it only reads, for the status page.
func (s *Store) DueAlerts(ctx context.Context) ([]Alert, error) {
	return queryAll(ctx, s.db, func(a *Alert) []any { return []any{&a.Key, &a.State, &a.Kind, timestampScanner{&a.Since}} },
		`SELECT key, state, coalesce(kind, ''), since FROM sources
		WHERE state <> told AND (state = 'ok' OR kind <> ?1 OR failures >= ?2)
			OR state = 'failing' AND told = 'failing' AND kind <> ?1 AND kind IS NOT told_kind
		ORDER BY key`, SourceDown, downAfter)
}

// Stale reports whether x, as Sources read it, is one PendingAlerts would mark stale now: the status
// page shows it before notify runs.
func (s *Store) Stale(x Source) bool {
	return (x.Key == SyncSource || x.Key == BackupSource) && x.State == "ok" && x.LastOK != "" &&
		x.LastOK < utc(s.now().Add(-staleAfter))
}

// MarkTold records that the operator was told a. Set whatever the source did since it was read,
// with no compare-and-set: told an alert for a source recovered since, they are still due its
// recovery; only two syncs within one notify run could hide a change, and the sync runs daily.
func (s *Store) MarkTold(ctx context.Context, a Alert) error {
	_, err := s.db.ExecContext(ctx, "UPDATE sources SET told = ?, told_kind = nullif(?, '') WHERE key = ?", a.State, a.Kind, a.Key)
	return err
}

// DropSources deletes the sources not in keep but SyncSource and BackupSource: a venue no longer read never recovers.
func (s *Store) DropSources(ctx context.Context, keep []string) error {
	keys, err := json.Marshal(append([]string{}, keep...)) // nil would be JSON null: NOT IN (NULL) keeps every row
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "DELETE FROM sources WHERE key NOT IN (?, ?) AND key NOT IN (SELECT value FROM json_each(?))",
		SyncSource, BackupSource, string(keys))
	return err
}

// Sources lists every source's state, by key.
func (s *Store) Sources(ctx context.Context) ([]Source, error) {
	return queryAll(ctx, s.db, func(x *Source) []any {
		return []any{&x.Key, &x.State, &x.Kind, &x.Since, &x.Failures, &x.LastOK, &x.Told}
	}, `SELECT key, state, coalesce(kind, ''), coalesce(since, ''), failures, coalesce(last_ok, ''),
		told || coalesce(' ' || told_kind, '') FROM sources ORDER BY key`)
}

// SetOperator makes the account holding the group's member called name the operator, who gets
// the alerts; ErrNotFound if no such member, ErrNotClaimed if it has no account. It returns the account.
// Another account than the current operator's starts with no test asked nor attempt: other devices.
func (s *Store) SetOperator(ctx context.Context, groupID int64, name string) (int64, error) {
	m, err := s.MemberNamed(ctx, groupID, name)
	if err != nil {
		return 0, err
	}
	if m.AccountID == 0 {
		return 0, ErrNotClaimed
	}
	// SET expressions read the row as it was: account_id is the old one until the last.
	_, err = s.db.ExecContext(ctx, `INSERT INTO operator (id, account_id) VALUES (1, ?)
		ON CONFLICT (id) DO UPDATE SET
			test_asked = iif(excluded.account_id = account_id, test_asked, NULL),
			tried = iif(excluded.account_id = account_id, tried, NULL),
			tried_sent = iif(excluded.account_id = account_id, tried_sent, 0),
			tried_failed = iif(excluded.account_id = account_id, tried_failed, 0),
			tried_test = iif(excluded.account_id = account_id, tried_test, 0),
			account_id = excluded.account_id`, m.AccountID)
	return m.AccountID, err
}

// Delivery is the operator's test alert ask and notify's last attempt to send them alerts.
type Delivery struct {
	Account      int64
	TestAsked    string // when the operator asked a test alert, "" if none waits
	Tried        string // notify's last attempt that reached a push service, "" if none
	Sent, Failed int    // browsers whose push service took it, that refused it or failed
	Test         bool   // the test alert was in it
}

// OperatorDelivery returns the operator's Delivery, or ErrNotFound without an operator.
func (s *Store) OperatorDelivery(ctx context.Context) (Delivery, error) {
	var d Delivery
	err := s.db.QueryRowContext(ctx, `SELECT account_id, coalesce(test_asked, ''), coalesce(tried, ''),
		tried_sent, tried_failed, tried_test FROM operator`).Scan(&d.Account, &d.TestAsked, &d.Tried, &d.Sent, &d.Failed, &d.Test)
	if errors.Is(err, sql.ErrNoRows) {
		return d, ErrNotFound
	}
	return d, err
}

// AskTestAlert asks notify to send the operator a test alert; asked again while one waits, it keeps
// the first time. ErrNotFound without an operator.
func (s *Store) AskTestAlert(ctx context.Context) error {
	res, err := s.db.ExecContext(ctx, "UPDATE operator SET test_asked = coalesce(test_asked, ?)", s.timestamp())
	if err != nil {
		return err
	}
	return mustAffect(res)
}

// RecordAttempt records notify's attempt to send account, the operator when it read their
// subscriptions, its alerts and the test asked at asked ("" if none): sent browsers took it,
// failed refused it or failed. A test some browser took is no longer asked, unless asked again
// since. Nothing is written once another account is the operator.
func (s *Store) RecordAttempt(ctx context.Context, account int64, sent, failed int, asked string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE operator SET tried = ?, tried_sent = ?, tried_failed = ?, tried_test = ?,
			test_asked = iif(? > 0 AND test_asked = ?, NULL, test_asked)
		WHERE account_id = ?`, s.timestamp(), sent, failed, asked != "", sent, asked, account)
	return err
}

// ClearOperator leaves the alerts without anyone to go to: they wait until an operator is set.
func (s *Store) ClearOperator(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM operator")
	return err
}

// Operator returns the operator's account, or ErrNotFound.
func (s *Store) Operator(ctx context.Context) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, "SELECT account_id FROM operator").Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

// OperatorSubscription is a browser of the operator, which has one row per group it opened.
type OperatorSubscription struct {
	IDs          []int64 // its rows
	Endpoint     string
	P256dh, Auth []byte // its newest row's
}

// OperatorSubscriptions returns the browsers of the operator's members, one per endpoint;
// ErrNotFound if no operator is set.
func (s *Store) OperatorSubscriptions(ctx context.Context) ([]OperatorSubscription, error) {
	account, err := s.Operator(ctx)
	if err != nil {
		return nil, err
	}
	type row struct {
		id           int64
		endpoint     string
		p256dh, auth []byte
	}
	rows, err := queryAll(ctx, s.db, func(r *row) []any { return []any{&r.id, &r.endpoint, &r.p256dh, &r.auth} },
		`SELECT p.id, p.endpoint, p.p256dh, p.auth FROM push_subscriptions p JOIN members m ON m.id = p.member_id
		WHERE m.account_id = ? ORDER BY p.id`, account)
	if err != nil {
		return nil, err
	}
	var subs []OperatorSubscription
	for _, r := range rows {
		i := slices.IndexFunc(subs, func(x OperatorSubscription) bool { return x.Endpoint == r.endpoint })
		if i < 0 {
			i = len(subs)
			subs = append(subs, OperatorSubscription{Endpoint: r.endpoint})
		}
		sub := &subs[i]
		sub.IDs = append(sub.IDs, r.id)
		sub.P256dh, sub.Auth = r.p256dh, r.auth
	}
	return subs, nil
}

// PushRun is notify's last run that tried members' browsers (the operator's alerts apart).
type PushRun struct {
	At                 string // UTC RFC 3339
	Sent, Gone, Failed int    // browsers that took it, subscriptions gone, browsers that refused or failed
	LastSent           string // the last run some browser took, "" if none yet
}

// RecordPushRun records a run that tried members' browsers, replacing the last one; LastSent moves
// only when sent > 0.
func (s *Store) RecordPushRun(ctx context.Context, sent, gone, failed int) error {
	at := s.timestamp()
	_, err := s.db.ExecContext(ctx, `INSERT INTO push_runs (id, at, sent, gone, failed, last_sent)
		VALUES (1, ?1, ?2, ?3, ?4, iif(?2 > 0, ?1, NULL))
		ON CONFLICT (id) DO UPDATE SET at = excluded.at, sent = excluded.sent, gone = excluded.gone,
			failed = excluded.failed, last_sent = coalesce(excluded.last_sent, last_sent)`, at, sent, gone, failed)
	return err
}

// LastPushRun returns the last run RecordPushRun recorded, or ErrNotFound.
func (s *Store) LastPushRun(ctx context.Context) (PushRun, error) {
	var r PushRun
	err := s.db.QueryRowContext(ctx, "SELECT at, sent, gone, failed, coalesce(last_sent, '') FROM push_runs").
		Scan(&r.At, &r.Sent, &r.Gone, &r.Failed, &r.LastSent)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}
