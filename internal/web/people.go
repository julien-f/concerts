package web

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"concerts/internal/store"
)

// tones is the count of .tone-N classes in style.css: a member's disc colour is tone-<rank % tones>,
// their rank by id in the group: stable across renames and as members join, distinct for the first
// 8 members (global ids have gaps, so ID % tones could repeat a tone).
const tones = 8

// maxDiscs bounds the discs of a status line; « +N » counts the rest.
const maxDiscs = 5

// person is how a member's disc shows them: initials and tone.
type person struct {
	Initials string
	Tone     int64
}

// disc is a person on a status line; Me marks mine.
type disc struct {
	person
	Me bool
}

// roster is the group's members as discs, read once per request by every caller of newStatusBlock.
func (s *server) roster(ctx context.Context, groupID int64) (map[int64]person, error) {
	ms, err := s.store.Members(ctx, groupID)
	if err != nil {
		return nil, err
	}
	return newRoster(ms), nil
}

// newRoster gives each member their initials and tone.
func newRoster(ms []store.Member) map[int64]person {
	ids := make([]int64, len(ms))
	for i, m := range ms {
		ids[i] = m.ID
	}
	slices.Sort(ids)
	in := initials(ms)
	r := map[int64]person{}
	for rank, id := range ids {
		r[id] = person{Initials: in[id], Tone: int64(rank % tones)}
	}
	return r
}

// foldRune lowers r and strips its accent, so « É » and « e » compare equal.
func foldRune(r rune) rune {
	f := []rune(unaccent.Replace(string(unicode.ToLower(r))))
	return f[0]
}

// initials is each member's first letter, uppercased; members sharing it (accents folded) get a
// second letter, the first letter (never a digit) where their name differs from the others at the
// same place and not already taken among them (Marc and Martin: « MC », « MT »); with none, their
// rank among them by id (« J1 »), stable as members join.
func initials(ms []store.Member) map[int64]string {
	type entry struct {
		id           int64
		name, folded []rune
	}
	ms = slices.Clone(ms)
	slices.SortFunc(ms, func(a, b store.Member) int { return cmp.Compare(a.ID, b.ID) })
	groups := map[rune][]entry{}
	var firsts []rune // groups' keys in id order, for a deterministic loop
	out := map[int64]string{}
	for _, m := range ms {
		name := []rune(strings.TrimSpace(m.Name))
		if len(name) == 0 {
			out[m.ID] = "?"
			continue
		}
		folded := make([]rune, len(name))
		for i, r := range name {
			folded[i] = foldRune(r)
		}
		if _, ok := groups[folded[0]]; !ok {
			firsts = append(firsts, folded[0])
		}
		groups[folded[0]] = append(groups[folded[0]], entry{m.ID, name, folded})
	}
	for _, f := range firsts {
		g := groups[f]
		taken := map[rune]bool{}
	members:
		for rank, e := range g {
			first := string(unicode.ToUpper(e.name[0]))
			if len(g) == 1 {
				out[e.id] = first
				continue
			}
			for i := 1; i < len(e.name); i++ {
				r := e.folded[i]
				if taken[r] || !unicode.IsLetter(r) { // a digit could repeat a rank (« J2x », « J2 »)
					continue
				}
				if !slices.ContainsFunc(g, func(o entry) bool { return o.id != e.id && i < len(o.folded) && o.folded[i] == r }) {
					taken[r] = true
					out[e.id] = first + string(unicode.ToUpper(e.name[i]))
					continue members
				}
			}
			out[e.id] = first + strconv.Itoa(rank+1)
		}
	}
	return out
}
