package agenda

import (
	"context"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"concerts/internal/store"
	"concerts/internal/validate"
)

// checkKinds are the data check's findings, in log order: the first three need no guess, glued
// does on an imported row, and a hand-added glued row is the group's to edit (glued_by_hand).
var checkKinds = []string{"same_ticket", "venue_spellings", "tracking", "glued", "glued_by_hand"}

// maxCheckIDs bounds the ids logged per kind; its count stays the full one.
const maxCheckIDs = 10

// findings maps a kind to the ids of the concerts it flags.
type findings map[string][]int64

// checkData logs one « data check » line on the groups' upcoming live concerts: a count and
// concert ids per kind, never their text. A read error is logged, not returned: the sync's
// result stays the venues'.
func checkData(ctx context.Context, st *store.Store, today string, log *slog.Logger) {
	if ctx.Err() != nil {
		return
	}
	groups, err := st.Groups(ctx)
	if err != nil {
		log.ErrorContext(ctx, "data check failed", "err", err)
		return
	}
	all := findings{}
	for _, g := range groups {
		cs, err := st.Concerts(ctx, g.ID)
		if err != nil {
			log.ErrorContext(ctx, "data check failed", "group", g.ID, "err", err)
			return
		}
		for k, ids := range check(slices.DeleteFunc(cs, func(c store.Concert) bool { return c.Date < today })) {
			all[k] = append(all[k], ids...)
		}
	}
	level := slog.LevelInfo
	var attrs []any
	for _, k := range checkKinds {
		ids := all[k]
		if len(ids) > 0 && k != "glued_by_hand" {
			level = slog.LevelWarn
		}
		var s []string
		for _, id := range ids[:min(len(ids), maxCheckIDs)] {
			s = append(s, strconv.FormatInt(id, 10))
		}
		attrs = append(attrs, k, len(ids), k+"_ids", strings.Join(s, ","))
	}
	log.Log(ctx, level, "data check", attrs...)
}

// check finds, in one group's concerts, what a parser or prefill fix should prevent.
func check(cs []store.Concert) findings {
	f := findings{}
	add := func(kind string, id int64) {
		if !slices.Contains(f[kind], id) {
			f[kind] = append(f[kind], id)
		}
	}
	for i, c := range cs {
		for _, o := range cs[i+1:] {
			// A matinee and an evening show may share a link: the same time too.
			if c.TicketURL != "" && c.TicketURL == o.TicketURL && c.Date == o.Date && c.Time == o.Time {
				add("same_ticket", c.ID)
				add("same_ticket", o.ID)
			}
			if c.Venue != o.Venue && validate.KnownVenue(c.Venue, []string{o.Venue}) == o.Venue {
				add("venue_spellings", c.ID)
				add("venue_spellings", o.ID)
			}
		}
		links := []string{c.TicketURL}
		for _, l := range validate.ParseListen(c.Listen) {
			links = append(links, l.URL)
		}
		if slices.ContainsFunc(links, func(u string) bool { return validate.StripTracking(u) != u }) {
			add("tracking", c.ID)
		}
		if glued(c.Description, c.Artist) {
			if c.Source != "" {
				add("glued", c.ID)
			} else {
				add("glued_by_hand", c.ID)
			}
		}
	}
	for _, ids := range f {
		slices.Sort(ids)
	}
	return f
}

// glued reports a word of desc with a capital between lowercase letters (« LiveUne »), as a
// heading glued to its paragraph reads, unless after « Mc » or « Mac » (« McCoy ») or a word of
// artist (« JeanJass »). Capitals elsewhere (« NeS », « DOPPLeR ») are names.
func glued(desc, artist string) bool {
	words := func(s string) []string {
		return strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) })
	}
	for _, w := range words(desc) {
		r := []rune(w)
		for k := 1; k+1 < len(r); k++ {
			if !unicode.IsLower(r[k-1]) || !unicode.IsUpper(r[k]) || !unicode.IsLower(r[k+1]) {
				continue
			}
			if p := string(r[:k]); strings.HasSuffix(p, "Mc") || strings.HasSuffix(p, "Mac") {
				continue
			}
			if !slices.ContainsFunc(words(artist), func(a string) bool { return strings.EqualFold(a, w) }) {
				return true
			}
			break
		}
	}
	return false
}
