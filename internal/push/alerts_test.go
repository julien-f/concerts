package push

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"concerts/internal/store"
)

// operator makes Léa, her browser subscribed, the operator.
func (e *notifyEnv) operator() {
	e.t.Helper()
	if _, err := e.st.ClaimMember(e.ctx, e.group, e.lea, store.NewAccount); err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.st.SetOperator(e.ctx, e.group, "Léa"); err != nil {
		e.t.Fatal(err)
	}
}

// unsubscribe turns Léa's browser off, as the operator's account.
func (e *notifyEnv) unsubscribe() {
	e.t.Helper()
	m, err := e.st.Member(e.ctx, e.group, e.lea)
	if err != nil {
		e.t.Fatal(err)
	}
	if err := e.st.Unsubscribe(e.ctx, m.AccountID, 0, e.srv.URL+"/lea"); err != nil {
		e.t.Fatal(err)
	}
}

func (e *notifyEnv) source(key, kind string) {
	e.t.Helper()
	if err := e.st.SourceResult(e.ctx, key, kind); err != nil {
		e.t.Fatal(err)
	}
}

func TestNotifyAlerts(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	e.operator()
	e.at("2027-03-01 09:00")
	e.source("belle-electrique", store.SourceDown)
	want(t, "down once", e.run())
	e.at("2027-03-02 09:00")
	e.source("belle-electrique", store.SourceDown)
	e.source("mc2", store.SourceParser)
	want(t, "down twice, a parser", e.run(),
		"[alerte] La Belle Électrique ne répond plus depuis le 01/03. Le programme de MC2 a changé de forme : à corriger → /status")
	want(t, "delivered once", e.run())
	e.source("belle-electrique", "")
	e.source("unknown", store.SourceEventPages)
	want(t, "recovered", e.run(),
		"[alerte] La Belle Électrique : rétabli. Les pages des sorties de unknown n'ont plus de date : à corriger → /status")
}

func TestNotifyAlertRetried(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	e.operator()
	e.source("mc2", store.SourceParser)
	e.mu.Lock()
	e.status = http.StatusTooManyRequests
	e.mu.Unlock()
	if err := Notify(e.ctx, e.st, e.sender, e.now, slog.New(slog.NewTextHandler(e.logs, nil))); err == nil {
		t.Error("the alert's send failed: want an error")
	}
	e.mu.Lock()
	e.status = http.StatusCreated
	e.mu.Unlock()
	want(t, "retried", e.run(), "[alerte] Le programme de MC2 a changé de forme : à corriger → /status")
}

// More alerts than one body holds: those left out wait for the next run, none is lost.
func TestNotifyAlertsPastMaxBody(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	e.operator()
	const n = 40
	for i := range n {
		e.source(fmt.Sprintf("venue-%02d-%s", i, strings.Repeat("x", 60)), store.SourceParser)
	}
	seen := map[string]bool{}
	for run := 1; len(seen) < n && run <= 3; run++ {
		got := e.run()
		if len(got) != 1 {
			t.Fatalf("run %d: %d messages, want 1", run, len(got))
		}
		if strings.Contains(got[0], "…") {
			t.Errorf("run %d: an alert cut: %q", run, got[0])
		}
		for _, line := range strings.Split(strings.TrimSuffix(got[0], " → /status"), ". ") {
			if seen[line] {
				t.Errorf("run %d: %q sent twice", run, line)
			}
			seen[line] = true
		}
	}
	if len(seen) != n {
		t.Errorf("%d alerts delivered in 3 runs, want %d", len(seen), n)
	}
	want(t, "all told", e.run())
}

// A rejection (e.g. a 403 for our own VAPID clock fault) is not delivery: the alert stays pending.
func TestNotifyAlertRejected(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	e.operator()
	e.source("mc2", store.SourceParser)
	e.mu.Lock()
	e.status = http.StatusForbidden
	e.mu.Unlock()
	if err := Notify(e.ctx, e.st, e.sender, e.now, slog.New(slog.NewTextHandler(e.logs, nil))); err == nil {
		t.Error("the alert's only send was rejected: want an error")
	}
	e.mu.Lock()
	e.status = http.StatusCreated
	e.mu.Unlock()
	want(t, "delivered next run", e.run(), "[alerte] Le programme de MC2 a changé de forme"+nnbsp+": à corriger → /status")
}

// Two devices, one failing: told once the other got it, and not sent again.
func TestNotifyAlertTwoDevices(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	e.operator()
	if err := e.st.Subscribe(e.ctx, 0, []store.PushTarget{{GroupID: e.group, MemberID: e.lea}}, e.srv.URL+"/busy", e.sub.p256dh(), e.sub.auth); err != nil {
		t.Fatal(err)
	}
	e.source("mc2", store.SourceParser)
	want(t, "one device", e.run(), "[alerte] Le programme de MC2 a changé de forme : à corriger → /status")
	e.mu.Lock()
	e.ok = true
	e.mu.Unlock()
	want(t, "not resent", e.run())
}

func TestNotifyAlertNight(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	e.operator()
	e.at("2027-03-01 23:00")
	e.source("mc2", store.SourceParser)
	want(t, "sent at night", e.run(), "[alerte] Le programme de MC2 a changé de forme : à corriger → /status")
}

// Without an operator, or a browser of theirs, alerts wait, logged once per run.
func TestNotifyAlertNobody(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	e.source("mc2", store.SourceParser)
	want(t, "no operator", e.run())
	e.operator()
	if err := e.st.ClearOperator(e.ctx); err != nil {
		t.Fatal(err)
	}
	want(t, "operator unset", e.run())
	if n := strings.Count(e.logs.String(), "no operator"); n != 2 {
		t.Errorf("%d « no operator » lines in 2 runs, want 2:\n%s", n, e.logs)
	}
	if _, err := e.st.SetOperator(e.ctx, e.group, "Léa"); err != nil {
		t.Fatal(err)
	}
	want(t, "operator set again", e.run(), "[alerte] Le programme de MC2 a changé de forme : à corriger → /status")

	e.source("mc2", "")
	if err := e.st.ReleaseMember(e.ctx, e.group, "Léa"); err != nil {
		t.Fatal(err)
	}
	if err := e.st.Subscribe(e.ctx, 0, []store.PushTarget{{GroupID: e.group, MemberID: e.lea}}, e.srv.URL+"/lea", e.sub.p256dh(), e.sub.auth); err != nil {
		t.Fatal(err)
	}
	want(t, "operator's member released", e.run())
	if !strings.Contains(e.logs.String(), "the operator has no push subscription") {
		t.Errorf("logs lack the missing subscription:\n%s", e.logs)
	}
}

// An operator whose member has no browser subscribed: nothing sent, logged once per run.
func TestNotifyAlertOperatorUnsubscribed(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	e.operator()
	e.unsubscribe()
	e.source("mc2", store.SourceParser)
	want(t, "first run", e.run())
	want(t, "second run", e.run())
	if n := strings.Count(e.logs.String(), "the operator has no push subscription"); n != 2 {
		t.Errorf("%d « no push subscription » lines in 2 runs, want 2:\n%s", n, e.logs)
	}
}

func TestNotifyAlertStale(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	e.operator()
	e.source(store.SyncSource, "")
	e.now = e.now.Add(36 * time.Hour)
	want(t, "36 h", e.run())
	e.now = e.now.Add(15 * time.Minute)
	want(t, "stale", e.run(), "[alerte] La synchro n'a pas tourné depuis le 01/03 → /status")
	want(t, "sent once", e.run())
	e.source(store.SyncSource, "")
	want(t, "recovered", e.run(), "[alerte] La synchro tourne de nouveau → /status")
}

func (e *notifyEnv) ask() {
	e.t.Helper()
	if err := e.st.AskTestAlert(e.ctx); err != nil {
		e.t.Fatal(err)
	}
}

func (e *notifyEnv) setStatus(code int) {
	e.mu.Lock()
	e.status = code
	e.mu.Unlock()
}

// attempt is the operator's delivery as « asked sent/failed test », the last attempt « - » if none.
func (e *notifyEnv) attempt() string {
	e.t.Helper()
	d, err := e.st.OperatorDelivery(e.ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	asked := "no ask"
	if d.TestAsked != "" {
		asked = "asked"
	}
	if d.Tried == "" {
		return asked + " -"
	}
	return fmt.Sprintf("%s %d/%d test=%v", asked, d.Sent, d.Failed, d.Test)
}

// runFailing runs Notify, which fails when every send failed.
func (e *notifyEnv) runFailing() {
	e.t.Helper()
	if err := Notify(e.ctx, e.st, e.sender, e.now, slog.New(slog.NewTextHandler(e.logs, nil))); err == nil {
		e.t.Error("every send failed: want an error")
	}
}

func TestNotifyTestAlert(t *testing.T) {
	t.Parallel()
	const test = "[alerte] " + TestAlert
	const mc2 = "Le programme de MC2 a changé de forme" + nnbsp + ": à corriger → /status"
	t.Run("alone", func(t *testing.T) {
		t.Parallel()
		e := newNotifyEnv(t)
		e.operator()
		want(t, "nothing asked", e.run())
		if got := e.attempt(); got != "no ask -" {
			t.Errorf("nothing sent: %s", got)
		}
		e.ask()
		want(t, "asked", e.run(), test+" → /status")
		if got := e.attempt(); got != "no ask 1/0 test=true" {
			t.Errorf("after the test: %s", got)
		}
		want(t, "sent once", e.run())
	})
	t.Run("with an alert", func(t *testing.T) {
		t.Parallel()
		e := newNotifyEnv(t)
		e.operator()
		e.ask()
		e.source("mc2", store.SourceParser)
		want(t, "both", e.run(), test+". "+mc2)
		want(t, "both told", e.run())
	})
	t.Run("refused", func(t *testing.T) {
		t.Parallel()
		e := newNotifyEnv(t)
		e.operator()
		e.ask()
		e.source("mc2", store.SourceParser)
		e.setStatus(http.StatusForbidden)
		e.runFailing()
		if got := e.attempt(); got != "asked 0/1 test=true" {
			t.Errorf("refused: %s", got)
		}
		e.setStatus(http.StatusCreated)
		want(t, "sent next run", e.run(), test+". "+mc2)
		if got := e.attempt(); got != "no ask 1/0 test=true" {
			t.Errorf("then taken: %s", got)
		}
	})
	t.Run("one device of two refuses", func(t *testing.T) {
		t.Parallel()
		e := newNotifyEnv(t)
		e.operator()
		if err := e.st.Subscribe(e.ctx, 0, []store.PushTarget{{GroupID: e.group, MemberID: e.lea}}, e.srv.URL+"/busy", e.sub.p256dh(), e.sub.auth); err != nil {
			t.Fatal(err)
		}
		e.ask()
		e.source("mc2", store.SourceParser)
		want(t, "one device", e.run(), test+". "+mc2)
		if got := e.attempt(); got != "no ask 1/1 test=true" {
			t.Errorf("mixed: %s", got)
		}
		want(t, "both told", e.run())
	})
	t.Run("only gone", func(t *testing.T) {
		t.Parallel()
		e := newNotifyEnv(t)
		e.operator()
		e.ask()
		e.setStatus(http.StatusGone)
		e.run()
		if got := e.attempt(); got != "asked -" {
			t.Errorf("gone: %s, want nothing recorded", got)
		}
		if subs, err := e.st.OperatorSubscriptions(e.ctx); err != nil || len(subs) != 0 {
			t.Errorf("gone subscription kept: %+v, %v", subs, err)
		}
	})
	t.Run("no subscription", func(t *testing.T) {
		t.Parallel()
		e := newNotifyEnv(t)
		e.operator()
		e.unsubscribe()
		e.ask()
		want(t, "none", e.run())
		if got := e.attempt(); got != "asked -" {
			t.Errorf("no subscription: %s", got)
		}
		if !strings.Contains(e.logs.String(), "test=true") {
			t.Errorf("the waiting test is not logged:\n%s", e.logs)
		}
	})
	t.Run("cancelled", func(t *testing.T) {
		t.Parallel()
		e := newNotifyEnv(t)
		e.operator()
		e.unsubscribe()
		if err := e.st.Subscribe(e.ctx, 0, []store.PushTarget{{GroupID: e.group, MemberID: e.lea}}, e.srv.URL+"/hang", e.sub.p256dh(), e.sub.auth); err != nil {
			t.Fatal(err)
		}
		e.ask()
		ctx, cancel := context.WithCancel(e.ctx)
		defer cancel()
		e.mu.Lock()
		e.onHang = cancel
		e.mu.Unlock()
		if err := Notify(ctx, e.st, e.sender, e.now, slog.New(slog.NewTextHandler(e.logs, nil))); err == nil {
			t.Error("cancelled run: want an error")
		}
		if got := e.attempt(); got != "asked -" {
			t.Errorf("cancelled: %s, want the ask kept, nothing recorded", got)
		}
	})
	t.Run("past max body", func(t *testing.T) {
		t.Parallel()
		e := newNotifyEnv(t)
		e.operator()
		e.ask()
		const n = 40
		for i := range n {
			e.source(fmt.Sprintf("venue-%02d-%s", i, strings.Repeat("x", 60)), store.SourceParser)
		}
		got := e.run()
		if len(got) != 1 || !strings.HasPrefix(got[0], test+". ") || strings.Contains(got[0], "…") {
			t.Fatalf("first run: %q, want the test first and whole alerts", got)
		}
		parts := strings.Split(strings.TrimSuffix(got[0], " → /status"), ". ")
		last := parts[len(parts)-1]
		if !strings.HasSuffix(last, "à corriger") {
			t.Errorf("last alert cut: %q", last)
		}
		left := fmt.Sprintf("venue-%02d-", len(parts)-1) // parts[0] is the test
		next := e.run()
		if len(next) != 1 || !strings.Contains(strings.Split(next[0], ". ")[0], left) {
			t.Errorf("second run: %q, want the first left out, %s…, first", next, left)
		}
	})
}

func TestDescribeAlert(t *testing.T) {
	t.Parallel()
	since := time.Date(2027, 3, 1, 23, 30, 0, 0, time.UTC) // 2 March in Paris
	for _, tc := range []struct{ key, state, kind, want string }{
		{"belle-electrique", "failing", store.SourceDown, "La Belle Électrique ne répond plus depuis le 02/03"},
		{"mc2", "failing", store.SourceParser, "Le programme de MC2 a changé de forme" + nnbsp + ": à corriger"},
		{"mc2", "failing", store.SourceShrunk, "Le programme de MC2 a perdu plus de la moitié de ses sorties" + nnbsp + ": à vérifier"},
		{"unknown", "failing", store.SourceEventPages, "Les pages des sorties de unknown n'ont plus de date" + nnbsp + ": à corriger"},
		{"mc2", "failing", "new", "MC2" + nnbsp + ": en échec (new) depuis le 02/03"},
		{"mc2", "ok", "", "MC2" + nnbsp + ": rétabli"},
		{store.SyncSource, "failing", store.SourceStale, "La synchro n'a pas tourné depuis le 02/03"},
		{store.SyncSource, "ok", "", "La synchro tourne de nouveau"},
		{store.BackupSource, "failing", store.SourceFailed, "La sauvegarde a échoué le 02/03"},
		{store.BackupSource, "failing", store.SourceStale, "Pas de sauvegarde depuis le 02/03"},
		{store.BackupSource, "ok", "", "La sauvegarde fonctionne de nouveau"},
	} {
		if got := describeAlert(store.Alert{Key: tc.key, State: tc.state, Kind: tc.kind, Since: since}); got != tc.want {
			t.Errorf("%s %s %s: %q, want %q", tc.key, tc.state, tc.kind, got, tc.want)
		}
	}
}
