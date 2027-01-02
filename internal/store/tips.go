package store

import "context"

// MaxTipDays is how many days a tip is shown before it ends by itself.
const MaxTipDays = 5

// How a tip ended.
const (
	TipFollowed = "followed" // its button tapped
	TipClosed   = "closed"
	TipUsed     = "used"    // its feature found used
	TipExpired  = "expired" // shown MaxTipDays days
)

// Tip is a tip as it applies to an account now.
type Tip struct {
	Key  string
	Due  bool // worth showing
	Used bool // its feature is used: never shown, and over if it was
}

// NextTip returns the key of the first of tips to show the account on today (a Paris date), "" for none, and
// records it as shown. Those shown before that are used, or were shown enough, end; on the day one ends, no
// other shows. One that expired ended on the last day it was shown.
func (s *Store) NextTip(ctx context.Context, accountID int64, today string, tips []Tip) (string, error) {
	type shown struct {
		tip             string
		days            int
		lastOn, endedOn string
	}
	rows, err := queryAll(ctx, s.db, func(r *shown) []any { return []any{&r.tip, &r.days, &r.lastOn, &r.endedOn} },
		"SELECT tip, days, last_on, coalesce(ended_on, '') FROM tips WHERE account_id = ?", accountID)
	if err != nil {
		return "", err
	}
	used := map[string]bool{}
	for _, t := range tips {
		used[t.Key] = t.Used
	}
	ended := map[string]bool{}
	endedToday := false
	for _, r := range rows {
		if r.endedOn == "" {
			outcome := ""
			switch {
			case used[r.tip]:
				outcome, r.endedOn = TipUsed, today
			case r.days >= MaxTipDays && r.lastOn < today:
				outcome, r.endedOn = TipExpired, r.lastOn
			default:
				continue
			}
			if err := s.EndTip(ctx, accountID, r.tip, outcome, r.endedOn); err != nil {
				return "", err
			}
		}
		ended[r.tip] = true
		endedToday = endedToday || r.endedOn == today
	}
	if endedToday {
		return "", nil
	}
	for _, t := range tips {
		if !t.Due || t.Used || ended[t.Key] {
			continue
		}
		_, err := s.db.ExecContext(ctx, `INSERT INTO tips (account_id, tip, days, last_on) VALUES (?, ?, 1, ?)
			ON CONFLICT DO UPDATE SET days = days + 1, last_on = excluded.last_on WHERE last_on < excluded.last_on AND ended_on IS NULL`,
			accountID, t.Key, today)
		return t.Key, err
	}
	return "", nil
}

// EndTip records how and on which date a tip the account was shown ended; one over already, or never shown, stays so.
func (s *Store) EndTip(ctx context.Context, accountID int64, tip, outcome, on string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE tips SET ended_on = ?, outcome = ? WHERE account_id = ? AND tip = ? AND ended_on IS NULL",
		on, outcome, accountID, tip)
	return err
}
