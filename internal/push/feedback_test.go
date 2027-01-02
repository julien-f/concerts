package push

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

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
// recorded attempts, at a URL no page opened before has; after a refusal, or sent while the notification leaves, the
// next run tells it.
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
	want(t, "retried", e.run(), "[message] Tom"+nnbsp+": Rien ne marche → /status?message=1#messages")
	want(t, "sent meanwhile", e.run(), "[message] Tom"+nnbsp+": "+strings.Repeat("é", 98)+"… → /status?message=2#messages")
	want(t, "told once", e.run())

	e.message(e.tom, "Un")
	e.message(e.lea, "Deux")
	e.message(e.tom, "Trois")
	e.source("mc2", store.SourceParser)
	want(t, "several, beside an alert", e.run(), "[alerte] Le programme de MC2 a changé de forme"+nnbsp+": à corriger → /status",
		"[message] 3 messages"+nnbsp+": Tom, Léa → /status?message=5#messages")
}

// TestNotifyReplies: the operator's answer joins its author's next notification, alone or merged, once per device of
// theirs, in the group the message was sent from, but under « Rien pour ce groupe » or once seen.
func TestNotifyReplies(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	e.message(e.lea, "Un")
	e.message(e.lea, "Deux")
	e.message(e.tom, "Trois")
	targets := func(member int64) []store.PushTarget { return []store.PushTarget{{GroupID: e.group, MemberID: member}} }
	m, err := e.st.Member(e.ctx, e.group, e.lea)
	if err != nil {
		t.Fatal(err)
	}
	other, err := e.st.CreateGroup(e.ctx, "Chorale", "other")
	if err != nil {
		t.Fatal(err)
	}
	there, err := e.st.CreateMember(e.ctx, other.ID, "Léa", m.AccountID)
	if err != nil {
		t.Fatal(err)
	}
	// Tom's browser and Léa's in her other group answer like hers: run would show what they get.
	for path, to := range map[string][]store.PushTarget{"/tom": targets(e.tom), "/other": {{GroupID: other.ID, MemberID: there.ID}}} {
		if err := e.st.Subscribe(e.ctx, 0, to, e.srv.URL+path, e.sub.p256dh(), e.sub.auth); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.st.SetPushKinds(e.ctx, e.tom, []string{KindTodo}, true); err != nil { // no news
		t.Fatal(err)
	}
	reply := func(at string, id int64, state, text string) {
		t.Helper()
		e.at(at)
		if err := e.st.AnswerFeedback(e.ctx, id, state, text); err != nil {
			t.Fatal(err)
		}
		e.now = e.now.Add(2 * lag)
	}
	const start = "Réponse à ton message" + nnbsp + ": "
	page := fmt.Sprintf(" → /n/%d", e.group)

	reply("2027-03-01 09:10", 1, store.FeedbackNew, "Sur quel\n\ntéléphone ?")
	want(t, "alone", e.run(), start+"Sur quel téléphone ?"+page+"/feedback")
	want(t, "once", e.run())
	reply("2027-03-01 09:20", 1, store.FeedbackDone, "")
	want(t, "without text", e.run(), start+"Fait"+page+"/feedback")
	e.at("2027-03-01 09:25")
	if err := e.st.AnswerFeedback(e.ctx, 2, store.FeedbackDeclined, ""); err != nil {
		t.Fatal(err)
	}
	reply("2027-03-01 09:26", 1, store.FeedbackDone, "Corrigé")
	want(t, "two", e.run(), "2 réponses à tes messages"+page+"/feedback")

	// Merged: a reminder before it, a news after, the address theirs.
	id := e.concert(e.lea, "Pomme", "2027-03-02")
	e.answer(e.lea, id, store.Going)
	reply("2027-03-01 10:10", 1, store.FeedbackDone, strings.Repeat("é", 300)+" fin.")
	want(t, "with a reminder", e.run(), "Demain"+nnbsp+": Pomme (La Source). "+start+"Fait. "+strings.Repeat("é", 50)+"… → /c/"+e.token(id))
	e.concert(e.tom, "Zaz", "2027-04-02")
	e.concert(e.tom, "Air", "2027-04-03")
	reply("2027-03-01 10:20", 1, store.FeedbackDone, "C'est corrigé.")
	want(t, "with news", e.run(), start+"Fait. C'est corrigé. Tom a ajouté Zaz et Air"+page+News)

	reply("2027-03-01 10:30", 1, store.FeedbackDone, "Vu")
	fs, err := e.st.AccountFeedback(e.ctx, e.group, m.AccountID)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.MarkAnswersSeen(e.ctx, fs); err != nil {
		t.Fatal(err)
	}
	want(t, "seen", e.run())

	if err := e.st.Subscribe(e.ctx, 0, targets(e.lea), e.srv.URL+"/lea2", e.sub.p256dh(), e.sub.auth); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(time.Minute)
	reply("2027-03-01 10:40", 1, store.FeedbackDone, "Encore")
	// The new one's first daily run brings the reminder too.
	want(t, "both devices", e.run(), start+"Fait. Encore"+page+"/feedback", "Demain"+nnbsp+": Pomme (La Source). "+start+"Fait. Encore → /c/"+e.token(id))

	e.kinds()
	reply("2027-03-01 10:50", 1, store.FeedbackDone, "Rien")
	want(t, "« Rien pour ce groupe »", e.run())
}
