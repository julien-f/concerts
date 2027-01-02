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
	e.at("2027-03-01 10:10")
	e.exec("UPDATE push_subscriptions SET daily_on = NULL")
	want(t, "postponed", e.run(), "Demain\u202f: Pomme (La Source\u202f; reporté, vérifie la date). "+
		"Dans 7 jours\u202f: Zaz (La Source\u202f; reporté, vérifie la date). Tu y vas\u202f? → /n/1")
	e.exec("UPDATE concerts SET notice = 'gone'")
	e.exec("UPDATE push_subscriptions SET daily_on = NULL")
	want(t, "gone", e.run(), "Demain\u202f: Pomme (La Source\u202f; la salle ne l'annonce plus, vérifie auprès d'elle). "+
		"Dans 7 jours\u202f: Zaz (La Source\u202f; la salle ne l'annonce plus, vérifie auprès d'elle). Tu y vas\u202f? → /n/1")
	e.exec("UPDATE concerts SET notice_date = '2027-02-01'")
	e.exec("UPDATE push_subscriptions SET daily_on = NULL")
	want(t, "gone from another date", e.run(), "Demain\u202f: Pomme (La Source). Dans 7 jours\u202f: Zaz (La Source). Tu y vas\u202f? → /n/1")
	e.exec("UPDATE concerts SET notice = 'postponed', notice_date = date")
	e.at("2027-03-09 10:05")
	want(t, "postponed, the day after", e.run())
	e.exec("UPDATE concerts SET notice_date = '2027-02-01', date = '2027-03-09' WHERE artist = 'Air'")
	e.at("2027-03-10 10:05")
	want(t, "postponed and dated anew, the day after", e.run(), "Alors, Air hier\u202f? → /c/"+e.token(ids["Air"]))
}

// A venue's notice is told in the daily run, once, a date changed with it included, to those who answered;
// a withdrawal to those told of the cancellation. « Plus annoncé » is only shown.
func TestNotifyNotices(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	air := store.Concert{Artist: "Air", Date: "2027-04-01", Time: "20:00"}
	zaz := store.Concert{Artist: "Zaz", Date: "2027-04-02"}
	oete := store.Concert{Artist: "Oete", Date: "2027-04-03"}
	ids := e.sync(air, zaz, oete)
	e.answer(e.lea, ids["Air"], store.Going)
	e.answer(e.lea, ids["Zaz"], store.Interested)
	link := func(artist string) string { return " → /c/" + e.token(ids[artist]) }
	step := func(name, at string, want_ ...string) {
		t.Helper()
		e.at(at)
		want(t, name, e.run(), want_...)
	}
	cancel := func(c *store.Concert, notice string) { c.VenueNotice = notice }

	e.kinds(KindTodo)
	e.at("2027-03-02 06:30")
	cancel(&air, store.Cancelled)
	cancel(&zaz, store.Cancelled)
	cancel(&oete, store.Cancelled) // unanswered
	e.sync(air, zaz, oete)
	step("at once", "2027-03-02 07:00")
	step("« J'y vais »", "2027-03-02 10:00", "Air est annulé (jeu. 1 avr., 20\u00a0h, La Source)"+link("Air"))
	step("once", "2027-03-03 10:00")

	e.kinds(KindTodo, KindActivity)
	e.at("2027-03-04 06:30")
	cancel(&air, "")
	e.sync(air, zaz)
	step("withdrawn", "2027-03-04 10:00", "Air est finalement maintenu\u202f: jeu. 1 avr. (20\u00a0h, La Source)"+link("Air"))

	e.at("2027-03-05 06:30")
	cancel(&zaz, store.Postponed)
	e.sync(air, zaz)
	step("« Ça m'intéresse », no new date", "2027-03-05 10:00", "Zaz est reporté\u202f: vérifie la date"+link("Zaz"))
	e.at("2027-03-06 06:30")
	zaz.Date = "2027-05-07"
	e.sync(air, zaz)
	step("its date, later", "2027-03-06 10:00", "Changement pour Zaz\u202f: ven. 7 mai (La Source)"+link("Zaz"))

	e.at("2027-03-07 06:30")
	cancel(&air, store.Postponed)
	air.Date = "2027-06-04"
	e.sync(air, zaz)
	step("postponed to a date", "2027-03-07 10:00", "Air est reporté au ven. 4 juin (20\u00a0h, La Source)"+link("Air"))

	// Cancelled and back between two runs: nothing.
	e.at("2027-03-07 18:00")
	cancel(&air, store.Cancelled)
	e.sync(air, zaz)
	e.at("2027-03-08 06:30")
	cancel(&air, "")
	e.sync(air, zaz)
	step("withdrawn before any run", "2027-03-08 10:00")
	e.exec("UPDATE concerts SET notice = 'gone', notice_at = '2027-03-08T12:00:00Z'")
	step("gone", "2027-03-09 10:00")
}
