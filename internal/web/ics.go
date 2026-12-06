package web

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"concerts/internal/store"
	"concerts/internal/validate"
)

const (
	// concertLength is the assumed length of a timed concert: calendars need an end.
	concertLength = 3 * time.Hour
	icsUTC        = "20060102T150405Z"
)

// icsEscape escapes a TEXT value (RFC 5545 §3.3.11); escaping newlines also stops
// a field from starting a new property line.
var icsEscape = strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\r\n", `\n`, "\n", `\n`, "\r", `\n`)

// icsFold splits a content line into CRLF-terminated lines of at most 75 octets,
// continuation lines starting with a space, never inside a UTF-8 sequence (§3.1).
func icsFold(line string) string {
	var b strings.Builder
	limit := 75
	for len(line) > limit {
		// A rune spans at most 4 octets: step back at most 3, so invalid UTF-8
		// (a run of continuation bytes) cannot stall the loop.
		cut := limit
		for cut > limit-3 && !utf8.RuneStart(line[cut]) {
			cut--
		}
		b.WriteString(line[:cut] + "\r\n ")
		line, limit = line[cut:], 74 // the leading space counts
	}
	b.WriteString(line + "\r\n")
	return b.String()
}

// eventTimes are c's start and end as DTSTART and DTEND write them, and as Google's « dates » takes them: UTC
// with Z for a timed concert, else an all-day event (allDay) whose end is the next day, exclusive.
func eventTimes(c store.Concert) (start, end string, allDay bool) {
	if t, err := time.ParseInLocation(time.DateOnly+" 15:04", c.Date+" "+c.Time, validate.Paris); err == nil {
		return t.UTC().Format(icsUTC), t.Add(concertLength).UTC().Format(icsUTC), false
	}
	day, _ := time.Parse(time.DateOnly, c.Date)
	return day.Format("20060102"), day.AddDate(0, 0, 1).Format("20060102"), true
}

// vevent is c's VEVENT, unfolded. It holds no link to the group: the secret must not reach a calendar
// provider. Times are UTC, so it needs no VTIMEZONE. summaryPrefix starts the SUMMARY; transparent
// marks the event as free time.
func vevent(groupID int64, c store.Concert, stamp time.Time, summaryPrefix string, transparent bool) []string {
	lines := []string{
		"BEGIN:VEVENT",
		// Stable, so importing twice does not duplicate; no host, per RFC 7986 §5.3.
		fmt.Sprintf("UID:concert-%d-%d", groupID, c.ID),
		"DTSTAMP:" + stamp.UTC().Format(icsUTC),
	}
	start, end, allDay := eventTimes(c)
	if allDay {
		lines = append(lines, "DTSTART;VALUE=DATE:"+start, "DTEND;VALUE=DATE:"+end)
	} else {
		lines = append(lines, "DTSTART:"+start, "DTEND:"+end)
	}
	lines = append(lines, "SUMMARY:"+icsEscape.Replace(summaryPrefix+c.Artist), "LOCATION:"+icsEscape.Replace(eventLocation(c)))
	if c.TicketURL != "" {
		lines = append(lines, "DESCRIPTION:"+icsEscape.Replace(eventDetails(c)))
	}
	if transparent {
		lines = append(lines, "TRANSP:TRANSPARENT")
	}
	return append(lines, "END:VEVENT")
}

// eventLocation is the venue, then its address if any.
func eventLocation(c store.Concert) string {
	if c.Address == "" {
		return c.Venue
	}
	return c.Venue + ", " + c.Address
}

// eventDetails is the event's description: its ticket link, "" without one.
func eventDetails(c store.Concert) string {
	if c.TicketURL == "" {
		return ""
	}
	return "Billets : " + c.TicketURL
}

// icsHead starts every calendar.
var icsHead = []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//concerts//FR"}

// icsJoin is lines as a calendar file: each folded and CRLF-terminated.
func icsJoin(lines []string) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(icsFold(l))
	}
	return b.String()
}

// ics is a one-event calendar for c.
func ics(groupID int64, c store.Concert, stamp time.Time) string {
	return icsJoin(slices.Concat(icsHead, vevent(groupID, c, stamp, "", false), []string{"END:VCALENDAR"}))
}

// googleAgenda is Google Agenda's form adding c, filled as the .ics is: Google receives what the
// event holds, never a group link.
func googleAgenda(c store.Concert) string {
	start, end, _ := eventTimes(c)
	v := url.Values{"action": {"TEMPLATE"}, "text": {c.Artist}, "dates": {start + "/" + end}, "location": {eventLocation(c)}}
	if d := eventDetails(c); d != "" {
		v.Set("details", d)
	}
	return "https://calendar.google.com/calendar/render?" + v.Encode()
}

// agenda serves one concert as an .ics download, for « Agenda de l'iPhone, Outlook… »; public, like the card.
func (s *server) agenda(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	groupID, c, ok := s.byToken(w, r)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="concert.ics"`)
	_, _ = w.Write([]byte(ics(groupID, c, s.now())))
}
