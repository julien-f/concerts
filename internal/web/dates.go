package web

import (
	"strconv"
	"time"

	"concerts/internal/store"
	"concerts/internal/validate"
)

var (
	weekdays = [...]string{"dim.", "lun.", "mar.", "mer.", "jeu.", "ven.", "sam."}
	months   = [...]string{"janv.", "févr.", "mars", "avr.", "mai", "juin", "juil.", "août", "sept.", "oct.", "nov.", "déc."}
	// fullMonths name the month headings of the list.
	// fullWeekdays name a recent outing's day: « Alors, Pomme samedi ? ».
	fullWeekdays = [...]string{"dimanche", "lundi", "mardi", "mercredi", "jeudi", "vendredi", "samedi"}
	fullMonths   = [...]string{"janvier", "février", "mars", "avril", "mai", "juin", "juillet", "août", "septembre", "octobre", "novembre", "décembre"}
)

// monthOf is the heading of a YYYY-MM-DD date's month: « mars 2027 ».
func monthOf(date string) string {
	d, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return date
	}
	return fullMonths[d.Month()-1] + " " + strconv.Itoa(d.Year())
}

// today is the clock's date in Paris (validate.Today).
func (s *server) today() string { return validate.Today(s.now()) }

func (s *server) upcoming(c store.Concert) bool { return c.Date >= s.today() }

// daysBefore is the YYYY-MM-DD date n days before date.
func daysBefore(date string, n int) string {
	d, _ := time.Parse(time.DateOnly, date)
	return d.AddDate(0, 0, -n).Format(time.DateOnly)
}

// askDay names a date a few days before today, as the rating ask says it: « hier », else its weekday.
func askDay(date, today string) string {
	if date == daysBefore(today, 1) {
		return "hier"
	}
	d, _ := time.Parse(time.DateOnly, date)
	return fullWeekdays[d.Weekday()]
}

// stub is a YYYY-MM-DD date split for the ticket stub: « sam. », « 14 », « mars »; the concert page
// adds Year and Time (ticketDate), the card shows them elsewhere.
type stub struct{ Weekday, Day, Month, Year, Time string }

func stubOf(date string) stub {
	d, _ := time.Parse(time.DateOnly, date)
	return stub{Weekday: weekdays[d.Weekday()], Day: strconv.Itoa(d.Day()), Month: months[d.Month()-1]}
}

// otherYear is d's year when it is not now's, else "".
func (s *server) otherYear(d time.Time) string {
	if d.Year() != s.now().In(validate.Paris).Year() {
		return strconv.Itoa(d.Year())
	}
	return ""
}

// frDate formats a YYYY-MM-DD date as « sam. 14 mars », adding the year when it is not now's.
func (s *server) frDate(date string) string {
	d, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return date
	}
	st := stubOf(date)
	out := st.Weekday + " " + st.Day + " " + st.Month
	if y := s.otherYear(d); y != "" {
		out += " " + y
	}
	return out
}

// when is a concert's date and optional time: « sam. 14 mars · 20 h ».
func (s *server) when(c store.Concert) string {
	out := s.frDate(c.Date)
	if c.Time != "" {
		out += " · " + validate.FrTime(c.Time)
	}
	return out
}

// ticketDate is the concert page's stub: the card's, plus the time and the year when it is not now's.
func (s *server) ticketDate(c store.Concert) stub {
	t := stubOf(c.Date)
	if c.Time != "" {
		t.Time = validate.FrTime(c.Time)
	}
	if d, err := time.Parse(time.DateOnly, c.Date); err == nil {
		t.Year = s.otherYear(d)
	}
	return t
}

// datetime is the machine-readable value of a concert's <time> element.
func datetime(c store.Concert) string {
	if c.Time == "" {
		return c.Date
	}
	return c.Date + "T" + c.Time
}
