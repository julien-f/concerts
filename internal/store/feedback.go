package store

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"time"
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
	Seen       bool   // its author was shown this answer
}

// OperatorFeedback is a Feedback as the operator reads it.
type OperatorFeedback struct {
	Feedback
	GroupName            string
	Concert              Concert // ConcertID's artist, date and time only
	Previous, PreviousAt string  // the body and time of its author's message before it, in any group
}

// feedbackColumns are a Feedback's, scanned by feedbackFields, with feedbackFrom's f and m.
const feedbackColumns = `f.id, f.account_id, f.group_id, coalesce(m.name, 'ancien membre'), f.kind, f.body,
		coalesce(f.route, ''), coalesce(f.concert_id, 0), coalesce(f.error, ''), coalesce(f.user_agent, ''),
		coalesce(f.display, ''), coalesce(f.version, ''), f.created_at, f.state, coalesce(f.answer, ''), coalesce(f.answered_at, ''),
		f.seen_at IS NOT NULL`

const feedbackFrom = ` FROM feedback f LEFT JOIN members m ON m.group_id = f.group_id AND m.account_id = f.account_id `

// feedbackSelect selects a Feedback; its WHERE follows.
const feedbackSelect = "SELECT " + feedbackColumns + feedbackFrom

func feedbackFields(f *Feedback) []any {
	return []any{&f.ID, &f.AccountID, &f.GroupID, &f.Author, &f.Kind, &f.Body, &f.Route, &f.ConcertID, &f.Error, &f.UserAgent,
		&f.Display, &f.Version, &f.CreatedAt, &f.State, &f.Answer, &f.AnsweredAt, &f.Seen}
}

// groupLink matches a group link up to its secret, also percent-encoded inside another link (wa.me's), any number of
// times: %2F, %252F…
var groupLink = regexp.MustCompile(`(?i)((?:/|%(?:25)*2f)g(?:/|%(?:25)*2f)+)[^\s/?#]+`)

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
func (s *Store) OpenFeedback(ctx context.Context) ([]OperatorFeedback, error) {
	return s.operatorFeedback(ctx, "f.state = ? ORDER BY f.id DESC", FeedbackNew)
}

// ClosedFeedback returns every group's n last closed messages (neither state is FeedbackNew), last closed first.
func (s *Store) ClosedFeedback(ctx context.Context, n int) ([]OperatorFeedback, error) {
	return s.operatorFeedback(ctx, "f.state <> ? ORDER BY f.answered_at DESC, f.id DESC LIMIT ?", FeedbackNew, n)
}

func (s *Store) operatorFeedback(ctx context.Context, where string, args ...any) ([]OperatorFeedback, error) {
	return queryAll(ctx, s.db, func(f *OperatorFeedback) []any {
		return append(feedbackFields(&f.Feedback), &f.GroupName, &f.Concert.Artist, &f.Concert.Date, &f.Concert.Time, &f.Previous, &f.PreviousAt)
	}, "SELECT "+feedbackColumns+`, g.name, coalesce(c.artist, ''), coalesce(c.date, ''), coalesce(c.time, ''),
		coalesce(p.body, ''), coalesce(p.created_at, '')`+feedbackFrom+`JOIN groups g ON g.id = f.group_id
		LEFT JOIN concerts c ON c.id = f.concert_id
		LEFT JOIN feedback p ON p.id = (SELECT max(id) FROM feedback WHERE account_id = f.account_id AND id < f.id)
		WHERE `+where, args...)
}

// AnswerFeedback sets the message's state and answer ("" for none), its group links without their secret, to be
// shown to its author as new; the same ones again change nothing. Closed, it loses what only served the
// diagnosis: the browser, its display and the error. ErrNotFound if its author deleted it.
func (s *Store) AnswerFeedback(ctx context.Context, id int64, state, answer string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE feedback SET state = ?1, answer = nullif(?2, ''), answered_at = ?3, seen_at = NULL,
			user_agent = CASE ?1 WHEN ?4 THEN user_agent END, display = CASE ?1 WHEN ?4 THEN display END, error = CASE ?1 WHEN ?4 THEN error END
		WHERE id = ?5 AND (answered_at IS NULL OR state <> ?1 OR coalesce(answer, '') <> ?2)`,
		state, scrubSecrets(answer), s.timestamp(), FeedbackNew, id)
	if err != nil {
		return err
	}
	if err := mustAffect(res); !errors.Is(err, ErrNotFound) {
		return err
	}
	var same bool
	if err := s.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM feedback WHERE id = ?)", id).Scan(&same); err != nil || same {
		return err
	}
	return ErrNotFound
}

// UnseenAnswers returns the messages the member sent from the group whose answer, given in (from, to], they have not
// been shown, oldest answer first.
func (s *Store) UnseenAnswers(ctx context.Context, groupID, memberID int64, from, to time.Time) ([]Feedback, error) {
	return queryAll(ctx, s.db, feedbackFields, feedbackSelect+`WHERE f.group_id = ? AND m.id = ? AND f.seen_at IS NULL
		AND f.answered_at > ? AND f.answered_at <= ? ORDER BY f.answered_at, f.id`, groupID, memberID, utc(from), utc(to))
}

// MarkAnswersSeen records that their author was shown the answers of fs, each unless another came since.
func (s *Store) MarkAnswersSeen(ctx context.Context, fs []Feedback) error {
	for _, f := range fs {
		if f.AnsweredAt == "" || f.Seen {
			continue
		}
		if _, err := s.db.ExecContext(ctx, "UPDATE feedback SET seen_at = ? WHERE id = ? AND answered_at = ?", s.timestamp(), f.ID, f.AnsweredAt); err != nil {
			return err
		}
	}
	return nil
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
