package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// TestFeedbackCaps: an account and a group hold so many unanswered messages; an answer, even without text, and a
// deletion free their place; a repeated message takes none.
func TestFeedbackCaps(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g := mustGroup(t, s, "g", "s")
	send := func(account int64, body string) error {
		return s.AddFeedback(ctx, Feedback{AccountID: account, GroupID: g.ID, Kind: FeedbackBug, Body: body})
	}
	var first int64
	for i := range MaxGroupFeedback / MaxAccountFeedback {
		m := mustClaimed(t, s, g.ID, fmt.Sprint("M", i), NewAccount)
		if i == 0 {
			first = m.AccountID
		}
		for j := range MaxAccountFeedback {
			if err := send(m.AccountID, fmt.Sprint("message ", j)); err != nil {
				t.Fatalf("message %d of account %d: %v", j, i, err)
			}
		}
	}
	late := mustClaimed(t, s, g.ID, "Zoé", NewAccount).AccountID
	if err := send(late, "x"); !errors.Is(err, ErrLimit) {
		t.Errorf("past the group's cap: %v, want ErrLimit", err)
	}
	if err := send(first, "message 3"); err != nil {
		t.Errorf("a repeated message: %v, want nil", err)
	}
	if n := count(t, s, "SELECT count(*) FROM feedback"); n != MaxGroupFeedback {
		t.Errorf("%d messages, want %d", n, MaxGroupFeedback)
	}
	// Closed without text: a place for the account, and for the group.
	mustExec(t, s, "UPDATE feedback SET state = 'done', answered_at = '2026-01-01T00:00:00Z' WHERE id = 1")
	if err := s.DeleteFeedback(ctx, g.ID, first, 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleting an answered message: %v, want ErrNotFound", err)
	}
	if err := send(first, "encore"); err != nil {
		t.Errorf("after an answer: %v", err)
	}
	// The account's own cap, the group having room.
	if err := s.DeleteMember(ctx, g.ID, "M1"); err != nil {
		t.Fatal(err)
	}
	if err := send(first, "de trop"); !errors.Is(err, ErrLimit) {
		t.Errorf("past the account's cap: %v, want ErrLimit", err)
	}
	if err := s.DeleteFeedback(ctx, g.ID, first, 2); err != nil {
		t.Fatal(err)
	}
	if err := send(first, "de trop"); err != nil {
		t.Errorf("after a deletion: %v", err)
	}
}

// TestFeedbackSecret: a pasted group link is stored without its secret.
func TestFeedbackSecret(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	const secret = "AbC-_0123456789abcdefg"
	g := mustGroup(t, s, "g", secret)
	lea := mustClaimed(t, s, g.ID, "Léa", NewAccount).AccountID
	for _, tt := range []struct{ body, want string }{
		{"Sur https://x.test/g/" + secret + "/news?a=1, rien.\nVoilà", "Sur https://x.test/g/…/news?a=1, rien.\nVoilà"},
		{"x.test/g/" + secret, "x.test/g/…"},
		{"x.test//g//" + secret + "#c1", "x.test//g//…#c1"},
		{"https://wa.me/?text=https%3A%2F%2Fx.test%2Fg%2F" + secret, "https://wa.me/?text=https%3A%2F%2Fx.test%2Fg%2F…"},
		{"x.test%252Fg%252F" + secret + "%252Fnews", "x.test%252Fg%252F…"},
		{"x.test%25252fg%2F" + secret, "x.test%25252fg%2F…"},
		{"Le prix en €/kg", "Le prix en €/kg"},
	} {
		if err := s.AddFeedback(ctx, Feedback{AccountID: lea, GroupID: g.ID, Kind: FeedbackIdea, Body: tt.body}); err != nil {
			t.Fatal(err)
		}
		fs, err := s.AccountFeedback(ctx, g.ID, lea)
		if err != nil {
			t.Fatal(err)
		}
		if fs[0].Body != tt.want || strings.Contains(fs[0].Body, secret) {
			t.Errorf("%q stored as %q, want %q", tt.body, fs[0].Body, tt.want)
		}
	}
}

// TestFeedbackMemberGone: a deleted member's messages leave with them, in that group only; a released one's stay,
// without name.
func TestFeedbackMemberGone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g, other := mustGroup(t, s, "g", "s"), mustGroup(t, s, "other", "s2")
	lea := mustClaimed(t, s, g.ID, "Léa", NewAccount).AccountID
	mustClaimed(t, s, other.ID, "Léa", lea)
	tom := mustClaimed(t, s, g.ID, "Tom", NewAccount).AccountID
	for _, f := range []Feedback{{AccountID: lea, GroupID: g.ID}, {AccountID: lea, GroupID: other.ID}, {AccountID: tom, GroupID: g.ID}} {
		f.Kind, f.Body = FeedbackBug, "x"
		if err := s.AddFeedback(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	left := func() string {
		t.Helper()
		fs, err := s.OpenFeedback(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, f := range fs {
			out = append(out, fmt.Sprintf("%s in %d", f.Author, f.GroupID))
		}
		return strings.Join(out, ", ")
	}
	if err := s.ReleaseMember(ctx, g.ID, "Tom"); err != nil {
		t.Fatal(err)
	}
	if got, want := left(), fmt.Sprintf("ancien membre in %d, Léa in %d, Léa in %d", g.ID, other.ID, g.ID); got != want {
		t.Errorf("after a release: %s; want %s", got, want)
	}
	if err := s.DeleteMember(ctx, g.ID, "LÉA"); err != nil {
		t.Fatal(err)
	}
	if got, want := left(), fmt.Sprintf("ancien membre in %d, Léa in %d", g.ID, other.ID); got != want {
		t.Errorf("after a deletion: %s; want %s", got, want)
	}
	if err := s.DeleteMember(ctx, g.ID, "Tom"); err != nil { // unclaimed: names no account
		t.Fatal(err)
	}
	if got := left(); !strings.HasPrefix(got, "ancien membre") {
		t.Errorf("deleting an unclaimed member took messages: %s left", got)
	}
}
