package store

import (
	"context"
	"time"
)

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
	Here bool // Due and Used are about the group viewed: over as used only from the group it was first shown in
}

// NextTip returns the key of the first of tips to show the account in groupID on today (a Paris date), "" for none,
// and records it as shown. Those shown before that are used, or were shown enough, end; on the day one ends, no
// other shows. One that expired ended on the last day it was shown.
func (s *Store) NextTip(ctx context.Context, accountID, groupID int64, today string, tips []Tip) (string, error) {
	type shown struct {
		tip             string
		days            int
		groupID         int64
		lastOn, endedOn string
	}
	rows, err := queryAll(ctx, s.db, func(r *shown) []any { return []any{&r.tip, &r.days, &r.groupID, &r.lastOn, &r.endedOn} },
		"SELECT tip, days, coalesce(group_id, 0), last_on, coalesce(ended_on, '') FROM tips WHERE account_id = ?", accountID)
	if err != nil {
		return "", err
	}
	byKey := map[string]Tip{}
	for _, t := range tips {
		byKey[t.Key] = t
	}
	ended := map[string]bool{}
	endedToday := false
	for _, r := range rows {
		if r.endedOn == "" {
			outcome := ""
			switch t := byKey[r.tip]; {
			case t.Used && (!t.Here || r.groupID == groupID):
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
		_, err := s.db.ExecContext(ctx, `INSERT INTO tips (account_id, tip, group_id, days, last_on) VALUES (?, ?, ?, 1, ?)
			ON CONFLICT DO UPDATE SET days = days + 1, last_on = excluded.last_on WHERE last_on < excluded.last_on AND ended_on IS NULL`,
			accountID, t.Key, groupID, today)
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

// TipFacts is what an account did already, in all its groups, or for those Here in the group asked about.
type TipFacts struct {
	Since       time.Time // its creation
	Answers     int       // ever
	AnswersHere int
	ImportsHere int  // of those, to outings a venue announced
	GoingHere   int  // « J'y vais » to live outings dated today or later, not cancelled
	FeedHere    bool // a calendar feed
	Added       bool // an outing, ever
}

// TipFacts returns accountID's TipFacts on today (a Paris date), groupID being « here ».
func (s *Store) TipFacts(ctx context.Context, accountID, groupID int64, today string) (TipFacts, error) {
	var f TipFacts
	err := s.db.QueryRowContext(ctx, `SELECT (SELECT created_at FROM accounts WHERE id = ?1),
			count(*), count(*) FILTER (WHERE c.group_id = ?2), count(*) FILTER (WHERE c.group_id = ?2 AND c.source IS NOT NULL),
			count(*) FILTER (WHERE c.group_id = ?2 AND st.status = 'going' AND c.date >= ?3 AND c.deleted_at IS NULL AND c.notice IS NOT 'cancelled'),
			EXISTS (SELECT 1 FROM members WHERE account_id = ?1 AND group_id = ?2 AND feed_token IS NOT NULL),
			EXISTS (SELECT 1 FROM members a JOIN concerts o ON o.created_by = a.id WHERE a.account_id = ?1)
		FROM members m JOIN concerts c ON c.group_id = m.group_id
		JOIN statuses st ON st.concert_id = c.id AND st.member_id = m.id
		WHERE m.account_id = ?1`, accountID, groupID, today).
		Scan(timestampScanner{&f.Since}, &f.Answers, &f.AnswersHere, &f.ImportsHere, &f.GoingHere, &f.FeedHere, &f.Added)
	return f, err
}
