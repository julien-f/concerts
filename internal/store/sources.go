package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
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
	SourceStale      = "stale"       // SyncSource or BackupSource: no good run for staleAfter
	SourceFailed     = "failed"      // BackupSource: the nightly snapshot failed
)

const (
	// downAfter is the runs in a row a SourceDown source fails before it alerts: one failure is usually transient.
	downAfter = 2
	// staleAfter without a completed sync alerts: the daily run missed once and a half.
	staleAfter = 36 * time.Hour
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
func (s *Store) SetOperator(ctx context.Context, groupID int64, name string) (int64, error) {
	m, err := s.MemberNamed(ctx, groupID, name)
	if err != nil {
		return 0, err
	}
	if m.AccountID == 0 {
		return 0, ErrNotClaimed
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO operator (id, account_id) VALUES (1, ?)
		ON CONFLICT (id) DO UPDATE SET account_id = excluded.account_id`, m.AccountID)
	return m.AccountID, err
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
	P256dh, Auth []byte   // its newest row's
	Kinds        []string // its rows' members' kinds, together
}

// OperatorSubscriptions returns the browsers of the operator's members, one per endpoint, and the
// operator's oldest group (0 when they have no member); ErrNotFound if no operator is set.
func (s *Store) OperatorSubscriptions(ctx context.Context) ([]OperatorSubscription, int64, error) {
	account, err := s.Operator(ctx)
	if err != nil {
		return nil, 0, err
	}
	groups, err := s.AccountGroups(ctx, account)
	if err != nil || len(groups) == 0 {
		return nil, 0, err
	}
	type row struct {
		id              int64
		endpoint, kinds string
		p256dh, auth    []byte
	}
	rows, err := queryAll(ctx, s.db, func(r *row) []any { return []any{&r.id, &r.endpoint, &r.p256dh, &r.auth, &r.kinds} },
		`SELECT p.id, p.endpoint, p.p256dh, p.auth, m.push_kinds FROM push_subscriptions p JOIN members m ON m.id = p.member_id
		WHERE m.account_id = ? ORDER BY p.id`, account)
	if err != nil {
		return nil, 0, err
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
		for _, k := range strings.Fields(r.kinds) {
			if !slices.Contains(sub.Kinds, k) {
				sub.Kinds = append(sub.Kinds, k)
			}
		}
	}
	return subs, groups[0].ID, nil
}
