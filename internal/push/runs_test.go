package push

import (
	"errors"
	"log/slog"
	"net/http"
	"testing"

	"concerts/internal/store"
)

// lastRun is the members' run notify last recorded, or a zero PushRun with ok false.
func (e *notifyEnv) lastRun() (r store.PushRun, ok bool) {
	e.t.Helper()
	r, err := e.st.LastPushRun(e.ctx)
	if errors.Is(err, store.ErrNotFound) {
		return r, false
	}
	if err != nil {
		e.t.Fatal(err)
	}
	return r, true
}

// Only runs that tried a member's browser are recorded, their counts the members' alone.
func TestNotifyRecordsMembersRun(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	e.run()
	if r, ok := e.lastRun(); ok {
		t.Errorf("nothing to send, recorded %+v", r)
	}
	pomme := e.concert(e.tom, "Pomme", "2027-04-01")
	e.at("2027-03-01 09:15")
	want(t, "Léa told", e.run(), "Tom a ajouté Pomme → /c/"+e.token(pomme))
	if r, _ := e.lastRun(); r.Sent != 1 || r.Gone != 0 || r.Failed != 0 || r.LastSent == "" {
		t.Errorf("one sent: %+v", r)
	}

	// Gone only: recorded, nothing sent, the last send kept.
	e.concert(e.tom, "Yael", "2027-04-03")
	e.setStatus(http.StatusGone)
	e.at("2027-03-01 09:30")
	e.run()
	if r, _ := e.lastRun(); r.Sent != 0 || r.Gone != 1 || r.Failed != 0 || r.LastSent == "" || r.LastSent == r.At {
		t.Errorf("gone only: %+v", r)
	}
}

// The operator's alert counts apart: an alert alone records nothing, and an alert sent with a member's
// message refused is no error (« every push failed » counts both), the member's refusal recorded.
func TestNotifyRecordsMembersApart(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	e.operator()
	e.source("mc2", store.SourceParser)
	want(t, "alert alone", e.run(), "[alerte] Le programme de MC2 a changé de forme"+nnbsp+": à corriger → /status")
	if r, ok := e.lastRun(); ok {
		t.Errorf("alert alone, recorded %+v", r)
	}

	if err := e.st.Subscribe(e.ctx, 0, []store.PushTarget{{GroupID: e.group, MemberID: e.tom}}, e.srv.URL+"/busy", e.sub.p256dh(), e.sub.auth); err != nil {
		t.Fatal(err)
	}
	e.at("2027-03-01 09:05")
	e.concert(e.lea, "Pomme", "2027-04-01") // Tom's news, refused by his push service (503)
	e.source("belle-electrique", store.SourceParser)
	e.at("2027-03-01 09:15")
	if err := Notify(e.ctx, e.st, e.sender, e.now, slog.New(slog.NewTextHandler(e.logs, nil))); err != nil {
		t.Errorf("alert sent, member refused: %v, want no error", err)
	}
	if r, _ := e.lastRun(); r.Sent != 0 || r.Gone != 0 || r.Failed != 1 || r.LastSent != "" {
		t.Errorf("member refused: %+v", r)
	}
}
