package push

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"strings"

	"concerts/internal/store"
)

// FeedbackTitle titles the notification of members' messages, apart from the source alerts'.
const FeedbackTitle = "Sorties" + nnbsp + ": un message"

// FeedbackPage is where the operator reads and answers the messages, on StatusPage.
const FeedbackPage = StatusPage + "#messages"

// maxExcerpt bounds a message's start in a notification, in bytes.
const maxExcerpt = 200

// tellFeedback tells the operator's browsers, in one message, the members' messages neither answered nor told
// yet, and marks them told once a browser got it. Apart from alertOperator, whose recorded attempts mean the
// alerts' alone. Without an operator, or a browser of theirs, the messages wait, logged once per run.
func tellFeedback(ctx context.Context, st *store.Store, s *Sender, down map[string]bool, log *slog.Logger,
) (sent, gone, failed int, err error) {
	fs, err := st.UntoldFeedback(ctx)
	if err != nil || len(fs) == 0 {
		return 0, 0, 0, err
	}
	subs, err := st.OperatorSubscriptions(ctx) // read again after the alerts, which delete the gone ones
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return 0, 0, 0, err
	}
	if len(subs) == 0 {
		log.WarnContext(ctx, "members' messages pending, no operator (set-operator) or no push subscription of theirs", "messages", len(fs))
		return 0, 0, 0, nil
	}
	sent, gone, failed, err = sendOperator(ctx, st, s, subs, Payload{Title: FeedbackTitle, Body: describeFeedback(fs), URL: FeedbackPage}, down, log)
	if err != nil || sent == 0 {
		return sent, gone, failed, err
	}
	ids := make([]int64, len(fs))
	for i, f := range fs {
		ids[i] = f.ID
	}
	return sent, gone, failed, st.MarkFeedbackTold(ctx, ids)
}

// describeFeedback is « Léa : » and the message's start, or « 3 messages : Léa, Tom ».
func describeFeedback(fs []store.Feedback) string {
	if len(fs) == 1 {
		return fs[0].Author + nnbsp + ": " + cut(strings.Join(strings.Fields(fs[0].Body), " "), maxExcerpt)
	}
	var names []string
	for _, f := range fs {
		if !slices.Contains(names, f.Author) {
			names = append(names, f.Author)
		}
	}
	return cut(strconv.Itoa(len(fs))+" messages"+nnbsp+": "+strings.Join(names, ", "), maxBody)
}

// FeedbackState is a message's state in the app's words, the pages' too.
func FeedbackState(state string) string {
	switch state {
	case store.FeedbackDone:
		return "Fait"
	case store.FeedbackDeclined:
		return "Pas retenu"
	}
	return "Reçu"
}
