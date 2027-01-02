package push

import (
	"database/sql"
	"testing"

	"concerts/internal/store"
	"concerts/internal/validate"
)

// sync applies salle-a's events, ids being the artists, and returns the rows' ids by artist.
func (e *notifyEnv) sync(events ...store.Concert) map[string]int64 {
	e.t.Helper()
	if err := e.st.Follow(e.ctx, e.group, "salle-a"); err != nil {
		e.t.Fatal(err)
	}
	var es []store.Event
	for _, c := range events {
		c.Venue = "La Source"
		es = append(es, store.Event{SourceID: c.Artist, Concert: c})
	}
	if _, err := e.st.ApplyImports(e.ctx, e.group, "salle-a", es, validate.Today(e.now)); err != nil {
		e.t.Fatal(err)
	}
	return e.imported()
}

// exec runs SQL on the database, for a state only time or an old version leaves.
func (e *notifyEnv) exec(query string) {
	e.t.Helper()
	db, err := sql.Open("sqlite", e.dbPath)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(e.ctx, query); err != nil {
		e.t.Fatal(err)
	}
}

// The reminders and the day after: none of a cancelled outing, no « Alors, … hier ? » of one postponed
// without a new date.
func TestNotifyNoticeReminders(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	e.kinds(KindTodo)
	events := func(notice string) []store.Concert {
		return []store.Concert{{Artist: "Pomme", Date: "2027-03-02", VenueNotice: notice}, {Artist: "Zaz", Date: "2027-03-08", VenueNotice: notice},
			{Artist: "Air", Date: "2027-03-08", VenueNotice: notice}}
	}
	ids := e.sync(events("")...)
	e.answer(e.lea, ids["Pomme"], store.Going)
	e.answer(e.lea, ids["Zaz"], store.Interested)
	e.answer(e.lea, ids["Air"], store.Going)
	e.sync(events(store.Cancelled)...)
	e.exec("UPDATE concerts SET notice_at = '2027-01-01T00:00:00Z'") // told long ago
	e.at("2027-03-01 10:05")
	want(t, "cancelled, the eve and 7 days before", e.run())
	e.at("2027-03-03 10:05")
	want(t, "cancelled, the day after", e.run())
	e.exec("UPDATE concerts SET notice = 'postponed', moved_at = NULL")
	e.at("2027-03-09 10:05")
	want(t, "postponed, the day after", e.run())
	e.exec("UPDATE concerts SET notice_date = '2027-02-01', date = '2027-03-09' WHERE artist = 'Air'")
	e.at("2027-03-10 10:05")
	want(t, "postponed and dated anew, the day after", e.run(), "Alors, Air hier\u202f? → /c/"+e.token(ids["Air"]))
}
