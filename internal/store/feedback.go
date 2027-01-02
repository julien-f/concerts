package store

import (
	"context"
	"encoding/json"
	"regexp"
)

// MaxAccountFeedback and MaxGroupFeedback bound the unanswered messages, so a leaked link cannot flood the
// operator.
const (
	MaxAccountFeedback = 10
	MaxGroupFeedback   = 50
)

// A Feedback's Kind.
const (
	FeedbackBug  = "bug"
	FeedbackIdea = "idea"
)

// A Feedback's State.
const (
	FeedbackNew      = "new"
	FeedbackDone     = "done"
	FeedbackDeclined = "declined"
)

// Feedback is a member's message to the operator, with the context it was sent in and its answer. An
// unknown context value is "" or 0.
type Feedback struct {
	ID        int64
	AccountID int64
	GroupID   int64
	Author    string // their name in the group, « ancien membre » once they left it
	Kind      string // FeedbackBug or FeedbackIdea
	Body      string

	Route     string // the page they came from, a name of the web package's feedbackPages
	ConcertID int64
	Error     string // the last server error their browser met: « <RFC 3339> <route pattern> »
	UserAgent string
	Display   string // the installed app or the browser, and the window's size
	Version   string // the running commit

	CreatedAt  string // UTC RFC 3339
	State      string
	Answer     string
	AnsweredAt string // UTC RFC 3339, "" while unanswered
}

// feedbackSelect selects a Feedback, scanned by feedbackFields; its WHERE follows.
const feedbackSelect = `SELECT f.id, f.account_id, f.group_id, coalesce(m.name, 'ancien membre'), f.kind, f.body,
		coalesce(f.route, ''), coalesce(f.concert_id, 0), coalesce(f.error, ''), coalesce(f.user_agent, ''),
		coalesce(f.display, ''), coalesce(f.version, ''), f.created_at, f.state, coalesce(f.answer, ''), coalesce(f.answered_at, '')
	FROM feedback f LEFT JOIN members m ON m.group_id = f.group_id AND m.account_id = f.account_id `

func feedbackFields(f *Feedback) []any {
	return []any{&f.ID, &f.AccountID, &f.GroupID, &f.Author, &f.Kind, &f.Body, &f.Route, &f.ConcertID, &f.Error, &f.UserAgent,
		&f.Display, &f.Version, &f.CreatedAt, &f.State, &f.Answer, &f.AnsweredAt}
}

// groupLink matches a group link up to its secret, also percent-encoded inside another link (wa.me's).
var groupLink = regexp.MustCompile(`(?i)((?:/|%2f)g(?:/|%2f)+)[^\s/?#]+`)

// scrubSecrets replaces the secret of every group link in text with « … »: the database only ever holds
// secrets' hashes.
func scrubSecrets(text string) string { return groupLink.ReplaceAllString(text, "${1}…") }

// AddFeedback stores f as its account's new message, its group links without their secret; only Kind, Body,
// the ids and the context are read. The same message still unanswered is not stored twice. ErrLimit past
// MaxAccountFeedback or MaxGroupFeedback.
func (s *Store) AddFeedback(ctx context.Context, f Feedback) error {
	f.Body = scrubSecrets(f.Body)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var same, account, group int
	if err := tx.QueryRowContext(ctx, `SELECT
			count(*) FILTER (WHERE account_id = ?1 AND group_id = ?2 AND kind = ?3 AND body = ?4),
			count(*) FILTER (WHERE account_id = ?1), count(*) FILTER (WHERE group_id = ?2)
		FROM feedback WHERE answered_at IS NULL`, f.AccountID, f.GroupID, f.Kind, f.Body).Scan(&same, &account, &group); err != nil {
		return err
	}
	if same > 0 {
		return nil
	}
	if account >= MaxAccountFeedback || group >= MaxGroupFeedback {
		return ErrLimit
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO feedback (account_id, group_id, kind, body, route, concert_id, error, user_agent, display, version, created_at)
		VALUES (?, ?, ?, ?, nullif(?, ''), nullif(?, 0), nullif(?, ''), nullif(?, ''), nullif(?, ''), nullif(?, ''), ?)`,
		f.AccountID, f.GroupID, f.Kind, f.Body, f.Route, f.ConcertID, f.Error, f.UserAgent, f.Display, f.Version, s.timestamp()); err != nil {
		return err
	}
	return tx.Commit()
}

// AccountFeedback returns the messages the account sent from the group, newest first.
func (s *Store) AccountFeedback(ctx context.Context, groupID, accountID int64) ([]Feedback, error) {
	return queryAll(ctx, s.db, feedbackFields, feedbackSelect+"WHERE f.group_id = ? AND f.account_id = ? ORDER BY f.id DESC", groupID, accountID)
}

// OpenFeedback returns every group's messages in state FeedbackNew, newest first.
func (s *Store) OpenFeedback(ctx context.Context) ([]Feedback, error) {
	return queryAll(ctx, s.db, feedbackFields, feedbackSelect+"WHERE f.state = ? ORDER BY f.id DESC", FeedbackNew)
}

// UntoldFeedback returns every group's unanswered messages the operator was not notified of, oldest first.
func (s *Store) UntoldFeedback(ctx context.Context) ([]Feedback, error) {
	return queryAll(ctx, s.db, feedbackFields, feedbackSelect+"WHERE f.answered_at IS NULL AND f.told_at IS NULL ORDER BY f.id")
}

// MarkFeedbackTold records that the operator was notified of the messages ids.
func (s *Store) MarkFeedbackTold(ctx context.Context, ids []int64) error {
	list, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "UPDATE feedback SET told_at = ? WHERE id IN (SELECT value FROM json_each(?))", s.timestamp(), string(list))
	return err
}

// DeleteFeedback deletes a message the account sent from the group while it is unanswered, else ErrNotFound.
func (s *Store) DeleteFeedback(ctx context.Context, groupID, accountID, id int64) error {
	res, err := s.db.ExecContext(ctx,
		"DELETE FROM feedback WHERE id = ? AND group_id = ? AND account_id = ? AND answered_at IS NULL", id, groupID, accountID)
	if err != nil {
		return err
	}
	return mustAffect(res)
}
