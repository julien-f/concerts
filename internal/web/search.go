package web

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"concerts/internal/store"
	"concerts/internal/validate"
)

type searchPage struct {
	*groupRequest
	Query    string
	Max      int     // the field's maxlength
	Asked    bool    // Query has a word to look for
	Count    int     // outings found, past ones not shown included
	Months   []month // upcoming, chronological, then « Passées (N) », the pastShown newest first
	PastMore bool    // older past ones are not shown
}

// search is « Chercher une sortie » (/g/{secret}/search?q=): the upcoming outings, announced ones included, and
// the list's past ones whose name or venue matches q. The same page for htmx, which selects from it.
func (s *server) search(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	q := cleanQuery(r.URL.Query().Get("q"))
	words := foldedWords(q, validate.Unaccent)
	p := &searchPage{groupRequest: gr, Query: q, Max: validate.MaxTextRunes, Asked: len(words) > 0}
	if !p.Asked {
		s.render(w, r, http.StatusOK, "search", p)
		return
	}
	cs, statuses, roster, err := s.outings(r.Context(), gr.Group.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	today := s.today() // once, so every card of the page agrees
	newCard := func(c store.Concert) card {
		cd := card{Concert: c, Upcoming: c.Date >= today}
		cd.Statuses = newStatusBlock(gr, roster, c, statuses[c.ID], "search", cd.Upcoming)
		cd.Statuses.Query = q
		return cd
	}
	var upcoming []card
	var past []store.Concert
	for _, c := range cs {
		switch {
		case !matches(c, words):
		case c.Date >= today:
			upcoming = append(upcoming, newCard(c))
		case visible(c, statuses[c.ID]):
			past = append(past, c)
		}
	}
	p.Months, p.PastMore, p.Count = byMonth(upcoming), len(past) > pastShown, len(upcoming)+len(past)
	if len(past) > 0 {
		m := month{Label: fmt.Sprintf("Passées (%d)", len(past))}
		slices.Reverse(past) // newest first
		for _, c := range past[:min(len(past), pastShown)] {
			m.Cards = append(m.Cards, newCard(c))
		}
		p.Months = append(p.Months, m)
	}
	s.render(w, r, http.StatusOK, "search", p)
}

// cleanQuery is a searched text as the page shows and repeats it: valid UTF-8, no longer than a name.
func cleanQuery(v string) string {
	rs := []rune(strings.TrimSpace(strings.ToValidUTF8(v, "")))
	return strings.TrimSpace(string(rs[:min(len(rs), validate.MaxTextRunes)]))
}

// matches reports whether each of words, a query's foldedWords, starts at a word of c's name or venue, or
// all of them joined do. What follows that word is read without spaces, so « dc » finds « Fontaines D.C. ».
func matches(c store.Concert, words []string) bool {
	fields := [][]string{foldedWords(c.Artist, validate.Unaccent), foldedWords(c.Venue, validate.Unaccent)}
	starts := func(q string) bool {
		for _, f := range fields {
			for i := range f {
				if strings.HasPrefix(strings.Join(f[i:], ""), q) {
					return true
				}
			}
		}
		return false
	}
	return starts(strings.Join(words, "")) || !slices.ContainsFunc(words, func(q string) bool { return !starts(q) })
}

// searchURL is the results of q, at concert id.
func searchURL(gr *groupRequest, q string, id int64) string {
	return fmt.Sprintf("%s/search?q=%s#c%d", gr.Base, url.QueryEscape(cleanQuery(q)), id)
}
