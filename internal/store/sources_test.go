package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// openClocked is openTest with a clock the test moves.
func openClocked(t *testing.T) (*Store, *time.Time) {
	t.Helper()
	now := time.Date(2026, 12, 14, 6, 0, 0, 0, time.UTC)
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "test.db"), func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, &now
}

// pending lists the pending alerts as « key state kind », or « - ».
func pending(t *testing.T, s *Store) string {
	t.Helper()
	as, err := s.PendingAlerts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, a := range as {
		out = append(out, strings.TrimSpace(a.Key+" "+a.State+" "+a.Kind))
	}
	if len(out) == 0 {
		return "-"
	}
	return strings.Join(out, ", ")
}

func TestSourceAlerts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	// Each step: a run's outcome for "v" ("" ok, "-" no run), then notify reading, and marking what it read as told unless "held".
	type step struct{ kind, want string }
	tests := []struct {
		name  string
		steps []step
		held  bool // notify never delivers
	}{
		{"down once then ok: nothing", []step{{SourceDown, "-"}, {"", "-"}}, false},
		{"down twice: one alert, three times: still one, then ok: one recovery", []step{
			{SourceDown, "-"}, {SourceDown, "v failing down"}, {SourceDown, "-"}, {"", "v ok"}, {"", "-"},
		}, false},
		{"fail, fail, ok with no notify between: nothing", []step{{SourceDown, "-"}, {SourceDown, "v failing down"}, {"", "-"}}, true},
		{"parser at once", []step{{SourceParser, "v failing parser"}, {SourceParser, "-"}, {"", "v ok"}}, false},
		{"event pages at once", []step{{SourceEventPages, "v failing event_pages"}}, false},
		{"down then parser: alerts as parser", []step{{SourceDown, "-"}, {SourceParser, "v failing parser"}}, false},
		{"told down, then parser: alerts again, once, then one recovery", []step{
			{SourceDown, "-"}, {SourceDown, "v failing down"}, {SourceParser, "v failing parser"}, {SourceParser, "-"}, {"", "v ok"},
		}, false},
		{"told parser, then event pages: alerts again", []step{
			{SourceParser, "v failing parser"}, {SourceEventPages, "v failing event_pages"},
		}, false},
		{"told parser, then down, then parser: nothing new until the recovery", []step{
			{SourceParser, "v failing parser"}, {SourceDown, "-"}, {SourceDown, "-"}, {SourceParser, "-"}, {"", "v ok"},
		}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s, now := openClocked(t)
			for i, st := range tt.steps {
				*now = now.Add(24 * time.Hour)
				if err := s.SourceResult(ctx, "v", st.kind); err != nil {
					t.Fatal(err)
				}
				as, err := s.PendingAlerts(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if got := pending(t, s); got != st.want {
					t.Errorf("step %d (%q): pending %q, want %q", i+1, st.kind, got, st.want)
				}
				for _, a := range as {
					if !tt.held {
						if err := s.MarkTold(ctx, a); err != nil {
							t.Fatal(err)
						}
					}
				}
			}
		})
	}
}

func TestSourceAlertSince(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, now := openClocked(t)
	start := *now
	for range 3 {
		if err := s.SourceResult(ctx, "v", SourceDown); err != nil {
			t.Fatal(err)
		}
		*now = now.Add(24 * time.Hour)
	}
	as, err := s.PendingAlerts(ctx)
	if err != nil || len(as) != 1 || !as[0].Since.Equal(start) {
		t.Fatalf("alerts = %+v, %v: want one since the first failure, %v", as, err, start)
	}
	srcs, err := s.Sources(ctx)
	if err != nil || fmt.Sprintf("%+v", srcs) != "[{Key:v State:failing Kind:down Since:2026-12-14T06:00:00Z Failures:3 LastOK: Told:ok}]" {
		t.Errorf("Sources = %+v, %v", srcs, err)
	}
}

// A recovery between notify's read and its mark: the alert was delivered, so the recovery is due.
func TestSourceRecoveredBeforeMark(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openClocked(t)
	if err := s.SourceResult(ctx, "v", SourceParser); err != nil {
		t.Fatal(err)
	}
	as, err := s.PendingAlerts(ctx)
	if err != nil || len(as) != 1 {
		t.Fatalf("alerts = %+v, %v", as, err)
	}
	if err := s.SourceResult(ctx, "v", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkTold(ctx, as[0]); err != nil {
		t.Fatal(err)
	}
	if got := pending(t, s); got != "v ok" {
		t.Errorf("pending %q, want the recovery", got)
	}
}

// Stale applies to SyncSource and BackupSource alike, each alone in the database.
func TestSourceStale(t *testing.T) {
	t.Parallel()
	for _, key := range []string{SyncSource, BackupSource} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			s, now := openClocked(t)
			*now = now.Add(100 * time.Hour)
			if got := pending(t, s); got != "-" {
				t.Errorf("no run ever: pending %q", got)
			}
			start := *now
			if err := s.SourceResult(ctx, key, ""); err != nil {
				t.Fatal(err)
			}
			*now = now.Add(staleAfter)
			if got := pending(t, s); got != "-" {
				t.Errorf("at staleAfter: pending %q", got)
			}
			*now = now.Add(time.Second)
			as, err := s.PendingAlerts(ctx)
			if err != nil || len(as) != 1 || as[0].Key != key || as[0].Kind != SourceStale || !as[0].Since.Equal(start) {
				t.Fatalf("past staleAfter: %+v, %v, want stale since the last run", as, err)
			}
			if err := s.MarkTold(ctx, as[0]); err != nil {
				t.Fatal(err)
			}
			*now = now.Add(time.Hour)
			if got := pending(t, s); got != "-" {
				t.Errorf("told: pending %q", got)
			}
			if err := s.SourceResult(ctx, key, ""); err != nil {
				t.Fatal(err)
			}
			if got := pending(t, s); got != key+" ok" {
				t.Errorf("after a run: pending %q, want the recovery", got)
			}
		})
	}
}

func TestBackupFailed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, now := openClocked(t)
	step := func(kind, want string) {
		t.Helper()
		*now = now.Add(24 * time.Hour)
		if err := s.SourceResult(ctx, BackupSource, kind); err != nil {
			t.Fatal(err)
		}
		as, err := s.PendingAlerts(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if got := pending(t, s); got != want {
			t.Errorf("after %q: pending %q, want %q", kind, got, want)
		}
		for _, a := range as {
			if err := s.MarkTold(ctx, a); err != nil {
				t.Fatal(err)
			}
		}
	}
	step(SourceFailed, "backup failing failed") // the first nightly ever: at once, with no last_ok
	step(SourceFailed, "-")                     // told once
	// A failing backup never turns stale, whatever its age: failed and stale never both fire.
	*now = now.Add(10 * staleAfter)
	if got := pending(t, s); got != "-" {
		t.Errorf("failing long: pending %q", got)
	}
	srcs, err := s.Sources(ctx)
	if err != nil || len(srcs) != 1 || srcs[0].Kind != SourceFailed || srcs[0].LastOK != "" {
		t.Errorf("Sources = %+v, %v: want still failed, with no last_ok", srcs, err)
	} else if s.Stale(srcs[0]) {
		t.Error("failing long with no last_ok: Stale, want not")
	}
	step("", "backup ok")
}

// No code path writes an ok row without last_ok (SourceResult sets it with every ok), but Stale's
// guard keeps the page agreeing with PendingAlerts' SQL, where a NULL last_ok is never stale.
func TestStaleNeedsLastOK(t *testing.T) {
	t.Parallel()
	s, now := openClocked(t)
	*now = now.Add(10 * staleAfter)
	for _, key := range []string{SyncSource, BackupSource} {
		if s.Stale(Source{Key: key, State: "ok"}) {
			t.Errorf("%s ok with no last_ok: Stale, want not", key)
		}
	}
}

func TestDropSources(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openClocked(t)
	for _, k := range []string{"a", "b", SyncSource, BackupSource} {
		if err := s.SourceResult(ctx, k, SourceParser); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DropSources(ctx, []string{"a"}); err != nil {
		t.Fatal(err)
	}
	if got := pending(t, s); got != "a failing parser, backup failing parser, sync failing parser" {
		t.Errorf("pending %q: b dropped, sync and backup kept", got)
	}
	if err := s.DropSources(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if got := pending(t, s); got != "backup failing parser, sync failing parser" {
		t.Errorf("pending %q", got)
	}
}

func TestOperator(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g1, g2 := mustGroup(t, s, "Potes", "s1"), mustGroup(t, s, "Collègues", "s2")
	free := mustMember(t, s, g1.ID, "Tom")
	lea, err := s.CreateMember(ctx, g2.ID, "Léa", NewAccount)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateMember(ctx, g1.ID, "Léa", lea.AccountID); err != nil {
		t.Fatal(err)
	}

	if _, err := s.OperatorSubscriptions(ctx); !errors.Is(err, ErrNotFound) {
		t.Errorf("no operator: %v, want ErrNotFound", err)
	}
	if _, err := s.SetOperator(ctx, g1.ID, free.Name); !errors.Is(err, ErrNotClaimed) {
		t.Errorf("unclaimed member: %v, want ErrNotClaimed", err)
	}
	if _, err := s.SetOperator(ctx, g1.ID, "Nobody"); !errors.Is(err, ErrNotFound) {
		t.Errorf("no such member: %v, want ErrNotFound", err)
	}
	if id, err := s.SetOperator(ctx, g2.ID, "léa"); err != nil || id != lea.AccountID {
		t.Fatalf("SetOperator = %d, %v, want account %d", id, err, lea.AccountID)
	}

	// The same phone in both groups: one subscription.
	m1, _ := s.AccountMember(ctx, g1.ID, lea.AccountID)
	const ep = "https://push.example/a"
	if err := s.Subscribe(ctx, 0, []PushTarget{{GroupID: g1.ID, MemberID: m1.ID}, {GroupID: g2.ID, MemberID: lea.ID}}, ep, []byte("k"), []byte("a")); err != nil {
		t.Fatal(err)
	}
	if err := s.Subscribe(ctx, 0, []PushTarget{{GroupID: g1.ID, MemberID: free.ID}}, "https://push.example/tom", []byte("k"), []byte("a")); err != nil {
		t.Fatal(err)
	}
	subs, err := s.OperatorSubscriptions(ctx)
	if err != nil || len(subs) != 1 || subs[0].Endpoint != ep || len(subs[0].IDs) != 2 {
		t.Errorf("OperatorSubscriptions = %+v, %v: want one", subs, err)
	}

	// Holding no member: no browser, and no error.
	for _, g := range []int64{g1.ID, g2.ID} {
		if err := s.ReleaseMember(ctx, g, "Léa"); err != nil {
			t.Fatal(err)
		}
	}
	if subs, err := s.OperatorSubscriptions(ctx); err != nil || len(subs) != 0 {
		t.Errorf("operator holding no member: %+v, %v, want none", subs, err)
	}

	if err := s.ClearOperator(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Operator(ctx); !errors.Is(err, ErrNotFound) {
		t.Errorf("after ClearOperator: %v, want ErrNotFound", err)
	}
}

func TestOperatorDelivery(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, now := openClocked(t)
	g := mustGroup(t, s, "Potes", "s1")
	for _, name := range []string{"Léa", "Tom"} {
		if _, err := s.CreateMember(ctx, g.ID, name, NewAccount); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AskTestAlert(ctx); !errors.Is(err, ErrNotFound) {
		t.Errorf("ask without operator: %v, want ErrNotFound", err)
	}
	if _, err := s.OperatorDelivery(ctx); !errors.Is(err, ErrNotFound) {
		t.Errorf("delivery without operator: %v, want ErrNotFound", err)
	}
	lea, err := s.SetOperator(ctx, g.ID, "Léa")
	if err != nil {
		t.Fatal(err)
	}
	delivery := func() Delivery {
		t.Helper()
		d, err := s.OperatorDelivery(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	if d := delivery(); d != (Delivery{Account: lea}) {
		t.Errorf("fresh operator: %+v", d)
	}

	first := utc(*now)
	for range 2 {
		if err := s.AskTestAlert(ctx); err != nil {
			t.Fatal(err)
		}
		*now = now.Add(time.Minute)
	}
	if d := delivery(); d.TestAsked != first {
		t.Errorf("asked twice: %q, want the first time %q", d.TestAsked, first)
	}

	// Refused everywhere: the ask stays. Another ask's time: kept. Then taken: cleared.
	steps := []struct {
		name         string
		account      int64
		sent, failed int
		asked        string
		want         Delivery
	}{
		{"refused", lea, 0, 2, first, Delivery{Account: lea, TestAsked: first, Sent: 0, Failed: 2, Test: true}},
		{"no ask sent", lea, 1, 0, "", Delivery{Account: lea, TestAsked: first, Sent: 1}},
		{"another ask's time", lea, 1, 0, "2026-12-14T05:00:00Z", Delivery{Account: lea, TestAsked: first, Sent: 1, Test: true}},
		{"another account", lea + 1, 3, 0, first, Delivery{Account: lea, TestAsked: first, Sent: 1, Test: true}},
		{"taken by one, refused by one", lea, 1, 1, first, Delivery{Account: lea, Sent: 1, Failed: 1, Test: true}},
	}
	for _, st := range steps {
		*now = now.Add(time.Minute)
		if err := s.RecordAttempt(ctx, st.account, st.sent, st.failed, st.asked); err != nil {
			t.Fatal(err)
		}
		want := st.want
		want.Tried = utc(*now)
		if st.name == "another account" {
			want.Tried = utc(now.Add(-time.Minute))
		}
		if d := delivery(); d != want {
			t.Errorf("%s: %+v, want %+v", st.name, d, want)
		}
	}

	if err := s.AskTestAlert(ctx); err != nil {
		t.Fatal(err)
	}
	before := delivery()
	if _, err := s.SetOperator(ctx, g.ID, "Léa"); err != nil {
		t.Fatal(err)
	}
	if d := delivery(); d != before {
		t.Errorf("same operator set again: %+v, want %+v kept", d, before)
	}
	tom, err := s.SetOperator(ctx, g.ID, "Tom")
	if err != nil {
		t.Fatal(err)
	}
	if d := delivery(); d != (Delivery{Account: tom}) {
		t.Errorf("another operator: %+v, want nothing of Léa's", d)
	}
}

// DueAlerts reads what PendingAlerts returns, but never marks a source stale.
func TestDueAlerts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, now := openClocked(t)
	due := func() string {
		t.Helper()
		as, err := s.DueAlerts(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, a := range as {
			out = append(out, strings.TrimSpace(a.Key+" "+a.State+" "+a.Kind))
		}
		if len(out) == 0 {
			return "-"
		}
		return strings.Join(out, ", ")
	}
	if got := due(); got != "-" {
		t.Errorf("no source: %q", got)
	}
	for _, r := range []struct{ key, kind string }{{"a", SourceDown}, {"b", SourceParser}, {SyncSource, ""}} {
		if err := s.SourceResult(ctx, r.key, r.kind); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SourceResult(ctx, "a", SourceDown); err != nil {
		t.Fatal(err)
	}
	if got := due(); got != "a failing down, b failing parser" {
		t.Errorf("due %q", got)
	}
	if got, p := due(), pending(t, s); got != p {
		t.Errorf("due %q, pending %q", got, p)
	}

	*now = now.Add(37 * time.Hour)
	if got := due(); got != "a failing down, b failing parser" {
		t.Errorf("sync past 36 h: due %q, want it left to PendingAlerts", got)
	}
	srcs, err := s.Sources(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range srcs {
		if x.Key == SyncSource && x.State != "ok" {
			t.Errorf("DueAlerts marked the sync %s", x.State)
		}
	}
}

func TestPushRuns(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, now := openClocked(t)
	if _, err := s.LastPushRun(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatalf("none yet: %v, want ErrNotFound", err)
	}
	last := func() PushRun {
		t.Helper()
		r, err := s.LastPushRun(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if err := s.RecordPushRun(ctx, 0, 1, 2); err != nil {
		t.Fatal(err)
	}
	if r := last(); r != (PushRun{At: "2026-12-14T06:00:00Z", Gone: 1, Failed: 2}) {
		t.Errorf("first, none sent: %+v", r)
	}
	*now = now.Add(time.Hour)
	if err := s.RecordPushRun(ctx, 3, 0, 1); err != nil {
		t.Fatal(err)
	}
	if r := last(); r != (PushRun{At: "2026-12-14T07:00:00Z", Sent: 3, Failed: 1, LastSent: "2026-12-14T07:00:00Z"}) {
		t.Errorf("sent: %+v", r)
	}
	*now = now.Add(time.Hour)
	if err := s.RecordPushRun(ctx, 0, 0, 0); err != nil {
		t.Fatal(err)
	}
	if r := last(); r != (PushRun{At: "2026-12-14T08:00:00Z", LastSent: "2026-12-14T07:00:00Z"}) {
		t.Errorf("overwritten with zeros, last sent kept: %+v", r)
	}
}
