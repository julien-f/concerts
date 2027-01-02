package push

import (
	"net/http"
	"strings"
	"testing"

	"concerts/internal/store"
)

// message sends a message from the account of Léa, or of Tom, who gets one on his first.
func (e *notifyEnv) message(member int64, body string) {
	e.t.Helper()
	m, err := e.st.Member(e.ctx, e.group, member)
	if err != nil {
		e.t.Fatal(err)
	}
	if m.AccountID == 0 {
		if m.AccountID, err = e.st.ClaimMember(e.ctx, e.group, member, store.NewAccount); err != nil {
			e.t.Fatal(err)
		}
	}
	if err := e.st.AddFeedback(e.ctx, store.Feedback{AccountID: m.AccountID, GroupID: e.group, Kind: store.FeedbackBug, Body: body}); err != nil {
		e.t.Fatal(err)
	}
}

// sendHook calls before, once, ahead of a request: what it does comes while Notify sends.
type sendHook struct {
	http.RoundTripper
	before func()
}

func (h *sendHook) RoundTrip(r *http.Request) (*http.Response, error) {
	if h.before != nil {
		h.before()
		h.before = nil
	}
	return h.RoundTripper.RoundTrip(r)
}

// TestNotifyFeedback: the operator is told each unanswered message once, apart from the alerts and their
// recorded attempts; after a refusal, or sent while the notification leaves, the next run tells it.
func TestNotifyFeedback(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	e.message(e.tom, "Rien\n\nne marche")
	want(t, "no operator", e.run())
	if !strings.Contains(e.logs.String(), "messages pending") {
		t.Errorf("logs lack the messages waiting:\n%s", e.logs)
	}
	e.operator()
	e.setStatus(http.StatusForbidden)
	e.runFailing()
	if got := e.attempt(); got != "no ask -" {
		t.Errorf("a message's refusal recorded as an alert's attempt: %s", got)
	}
	e.setStatus(http.StatusCreated)

	e.sender.Client.Transport = &sendHook{e.sender.Client.Transport, func() { e.message(e.tom, strings.Repeat("é", 300)) }}
	want(t, "retried", e.run(), "[message] Tom"+nnbsp+": Rien ne marche → /status#messages")
	want(t, "sent meanwhile", e.run(), "[message] Tom"+nnbsp+": "+strings.Repeat("é", 98)+"… → /status#messages")
	want(t, "told once", e.run())

	e.message(e.tom, "Un")
	e.message(e.lea, "Deux")
	e.message(e.tom, "Trois")
	e.source("mc2", store.SourceParser)
	want(t, "several, beside an alert", e.run(), "[alerte] Le programme de MC2 a changé de forme"+nnbsp+": à corriger → /status",
		"[message] 3 messages"+nnbsp+": Tom, Léa → /status#messages")
}
