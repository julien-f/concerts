package store

import (
	"context"
	"fmt"
	"testing"
)

// TestNextTip: a tip shows until followed, closed, used or shown MaxTipDays days; the next one waits for the day after.
func TestNextTip(t *testing.T) {
	t.Parallel()
	both := []Tip{{Key: "a", Due: true}, {Key: "b", Due: true}}
	usedA := []Tip{{Key: "a", Due: true, Used: true}, {Key: "b", Due: true}}
	for _, tc := range []struct {
		name string
		days []int // visits, as days of January; the last but one ends « a »
		last []Tip // what applies on the last but one
		end  string
		want string // the outcome of « a »
		then string // shown on the last but one
	}{
		{"followed", []int{1, 1, 2, 3}, both, TipFollowed, TipFollowed, ""},
		{"closed", []int{1, 2}, both, TipClosed, TipClosed, ""},
		{"used", []int{1, 2, 3}, usedA, "", TipUsed, ""},
		{"expired", []int{1, 1, 3, 4, 20, 21, 21, 22, 23}, both, "", TipExpired, "b"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			s := openTest(t)
			g := mustGroup(t, s, "g", "s").ID
			id := mustClaimed(t, s, g, "Léa", NewAccount).AccountID
			show := func(day int, tips []Tip, want string) {
				t.Helper()
				got, err := s.NextTip(ctx, id, g, fmt.Sprintf("2027-01-%02d", day), tips)
				if err != nil {
					t.Fatal(err)
				}
				if got != want {
					t.Errorf("on the %d: tip %q, want %q", day, got, want)
				}
			}
			n := len(tc.days)
			for _, d := range tc.days[:n-2] {
				show(d, both, "a")
			}
			day := tc.days[n-2]
			if tc.end != "" {
				show(day, both, "a")
				// A second tap changes nothing.
				for _, outcome := range []string{tc.end, TipExpired} {
					if err := s.EndTip(ctx, id, "a", outcome, fmt.Sprintf("2027-01-%02d", day)); err != nil {
						t.Fatal(err)
					}
				}
			}
			show(day, tc.last, tc.then)
			show(tc.days[n-1], tc.last, "b")
			if count(t, s, "SELECT count(*) FROM tips WHERE tip = 'a' AND outcome = ?", tc.want) != 1 {
				t.Errorf("« a » did not end as %s", tc.want)
			}
		})
	}
	t.Run("used before it showed", func(t *testing.T) {
		t.Parallel()
		s := openTest(t)
		g := mustGroup(t, s, "g", "s").ID
		id := mustClaimed(t, s, g, "Léa", NewAccount).AccountID
		if got, err := s.NextTip(context.Background(), id, g, "2027-01-01", usedA); err != nil || got != "b" {
			t.Errorf("tip %q, %v, want b", got, err)
		}
	})
}
