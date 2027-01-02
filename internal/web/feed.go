package web

import (
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"concerts/internal/store"
)

// maybePrefix starts the title of a « Ça m'intéresse » concert in the feed, unless cancelled.
const maybePrefix = "Peut-être · "

// parisTimezone makes an empty feed valid iCalendar, which needs one component (RFC 5545 §3.6); events
// are in UTC and do not refer to it.
var parisTimezone = []string{
	"BEGIN:VTIMEZONE", "TZID:Europe/Paris",
	"BEGIN:DAYLIGHT", "TZOFFSETFROM:+0100", "TZOFFSETTO:+0200", "TZNAME:CEST",
	"DTSTART:19700329T020000", "RRULE:FREQ=YEARLY;BYMONTH=3;BYDAY=-1SU", "END:DAYLIGHT",
	"BEGIN:STANDARD", "TZOFFSETFROM:+0200", "TZOFFSETTO:+0100", "TZNAME:CET",
	"DTSTART:19701025T030000", "RRULE:FREQ=YEARLY;BYMONTH=10;BYDAY=-1SU", "END:STANDARD",
	"END:VTIMEZONE",
}

// feedName is the calendar's name in the member's agenda.
func feedName(groupName string) string { return "Sorties · " + groupName }

// feed is a member's calendar: the concerts they go to, and those that interest them marked « Peut-être »
// and free time. No SEQUENCE or LAST-MODIFIED: answers have no timestamp, and a stale one could freeze a
// changed answer in calendars (ADR 0015).
func feed(groupName string, groupID int64, base string, cs []store.FeedConcert, stamp time.Time) string {
	name := icsEscape.Replace(feedName(groupName))
	lines := slices.Concat(icsHead, []string{"METHOD:PUBLISH", "NAME:" + name, "X-WR-CALNAME:" + name,
		// Honoured by Apple and Outlook desktop; Google and outlook.com poll on their own.
		"REFRESH-INTERVAL;VALUE=DURATION:PT6H", "X-PUBLISHED-TTL:PT6H"}, parisTimezone)
	for _, c := range cs {
		if c.Status == store.Interested && c.VenueNotice != store.Cancelled {
			lines = append(lines, vevent(groupID, base, c.Concert, stamp, maybePrefix, true)...)
		} else {
			lines = append(lines, vevent(groupID, base, c.Concert, stamp, "", false)...)
		}
	}
	return icsJoin(append(lines, "END:VCALENDAR"))
}

// agendaFeed serves a member's calendar feed, which their calendar provider fetches: the token opens
// nothing else, and an unknown one gets the 404 of any unknown path.
func (s *server) agendaFeed(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	g, memberID, err := s.store.FeedByToken(r.Context(), r.PathValue("token"))
	if errors.Is(err, store.ErrNotFound) {
		s.notFound(w, r, nil)
		return
	}
	var cs []store.FeedConcert
	if err == nil {
		cs, err = s.store.FeedConcerts(r.Context(), g.ID, memberID)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("Content-Disposition", `inline; filename="concerts.ics"`)
	_, _ = w.Write([]byte(feed(g.Name, g.ID, s.baseURL, cs, s.now()))) //nolint:gosec // G705: text/calendar with nosniff, never HTML
}

// agendaLinks are the ways « Mon agenda » offers to subscribe to a feed.
type agendaLinks struct {
	URL    string       // the feed, to paste into any calendar
	Webcal template.URL // the same as webcal://, which Apple's calendars subscribe to
	// Google subscribes to it, by an undocumented form (Simon Willison's TIL « Providing a subscribe in
	// Google Calendar link for an ics feed »), for https feeds only: "" for an http base URL.
	Google string
}

func (s *server) agendaLinks(token string) *agendaLinks {
	feed := s.abs("/agenda/" + token + "/concerts.ics")
	scheme, rest, _ := strings.Cut(feed, "://")
	// Our base URL and a hex token: html/template would otherwise refuse the webcal scheme.
	a := &agendaLinks{URL: feed, Webcal: template.URL("webcal://" + rest)} //nolint:gosec // G203: see above
	if scheme == "https" {
		a.Google = "https://www.google.com/calendar/render?cid=" + url.QueryEscape(string(a.Webcal))
	}
	return a
}

// newFeed creates my calendar feed, or replaces its address (« Nouvelle adresse »): the old one then answers 404.
func (s *server) newFeed(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	// The secret, not the group's id: a rotation since inGroup leaves no feed behind (ErrNotFound, then 404).
	_, err := s.store.SetFeedToken(r.Context(), r.PathValue("secret"), gr.Me.ID)
	target := gr.Base + "/settings#agenda"
	if gr.Me.FeedToken != "" { // « Nouvelle adresse créée. » only when an address was replaced
		target = gr.Base + "/settings?agenda=new#agenda"
	}
	s.done(w, r, gr, err, target)
}
