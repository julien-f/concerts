package web

import (
	"testing"

	"concerts/internal/store"
)

func TestInitials(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		names []string // ids 1, 2… in this order
		want  []string
	}{
		{"unique", []string{"Léa", "Marc", "Sam"}, []string{"L", "M", "S"}},
		{"Marc and Martin", []string{"Marc", "Martin"}, []string{"MC", "MT"}},
		// Mathilde's first unique letter, T, is Martin's already: her next one.
		{"three sharing M", []string{"Marc", "Martin", "Mathilde"}, []string{"MC", "MT", "MH"}},
		{"accents folded", []string{"Élodie", "Emma"}, []string{"ÉL", "EM"}},
		{"a prefix", []string{"J", "Jo"}, []string{"J1", "JO"}},
		{"nothing differs", []string{"Jo", "Joe", "Jos"}, []string{"J1", "JE", "JS"}},
		{"a digit first", []string{"2Pac", "Zoé"}, []string{"2", "Z"}},
		{"no uppercase", []string{"ßigi", "Sam"}, []string{"ß", "S"}},
		// A digit is never a second letter: « J2 » is the fallback rank of Jô.
		{"a digit second", []string{"Jo", "Jô", "J2x"}, []string{"J1", "J2", "JX"}},
	} {
		var ms []store.Member
		for i, n := range tc.names {
			ms = append(ms, store.Member{ID: int64(i + 1), Name: n})
		}
		got := initials(ms)
		seen := map[string]bool{}
		for _, g := range got {
			if seen[g] {
				t.Errorf("%s: %q given twice", tc.name, g)
			}
			seen[g] = true
		}
		for i, w := range tc.want {
			if g := got[int64(i+1)]; g != w {
				t.Errorf("%s: %q → %q, want %q", tc.name, tc.names[i], g, w)
			}
		}
	}
}

// TestRosterTone: a member's tone is their rank by id in the group, not the name nor the global id
// (ids 3 and 11 would share tone 3 modulo 8); the 9th member wraps around.
func TestRosterTone(t *testing.T) {
	t.Parallel()
	r := newRoster([]store.Member{{ID: 3, Name: "A"}, {ID: 11, Name: "B"}, {ID: 8, Name: "C"}, {ID: 20, Name: "D"},
		{ID: 21, Name: "E"}, {ID: 22, Name: "F"}, {ID: 23, Name: "G"}, {ID: 24, Name: "H"}, {ID: 30, Name: "I"}})
	for id, want := range map[int64]int64{3: 0, 8: 1, 11: 2, 24: 7, 30: 0} {
		if got := r[id].Tone; got != want {
			t.Errorf("member %d: tone %d, want %d", id, got, want)
		}
	}
}
