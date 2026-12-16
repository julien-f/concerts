package push

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"concerts/internal/store"
	"concerts/internal/validate"
)

// notifyEnv is a group with Léa, subscribed, and Tom, on a temp DB with a settable clock;
// the push service records what Léa's browser decrypts and answers status.
type notifyEnv struct {
	t        *testing.T
	ctx      context.Context
	st       *store.Store
	dbPath   string
	now      time.Time
	sender   *Sender
	group    int64
	lea, tom int64
	srv      *httptest.Server
	logs     *bytes.Buffer
	sub      subscriber // Léa's browser

	mu       sync.Mutex
	status   int
	received []Payload
	hung     int    // requests to /hang…, which never get an answer
	onHang   func() // called by each request to /hang…, if set
	ok       bool   // /busy answers like the others, instead of 503
}

func newNotifyEnv(t *testing.T) *notifyEnv {
	t.Helper()
	e := &notifyEnv{t: t, ctx: context.Background(), status: http.StatusCreated, logs: &bytes.Buffer{},
		now: paris(t, "2027-03-01 08:55")}
	e.dbPath = filepath.Join(t.TempDir(), "test.db")
	st, err := store.Open(e.ctx, e.dbPath, func() time.Time { return e.now })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e.st = st
	g, err := st.CreateGroup(e.ctx, "Potes", "secret")
	if err != nil {
		t.Fatal(err)
	}
	e.group = g.ID
	lea, _ := st.CreateMember(e.ctx, g.ID, "Léa", 0)
	tom, _ := st.CreateMember(e.ctx, g.ID, "Tom", 0)
	e.lea, e.tom = lea.ID, tom.ID

	sub := newSubscriber(t)
	e.sub = sub
	e.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/hang"):
			e.mu.Lock()
			e.hung++
			if e.onHang != nil {
				e.onHang()
			}
			e.mu.Unlock()
			_, _ = io.Copy(io.Discard, r.Body) // the server notices the client leaving only once the body is read
			<-r.Context().Done()
			return
		case r.URL.Path == "/busy" && !e.isOK():
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		b, _ := io.ReadAll(r.Body)
		plain, err := sub.decrypt(b)
		if err != nil {
			t.Error(err)
		}
		var p Payload
		if err := json.Unmarshal(plain, &p); err != nil {
			t.Error(err)
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.status == http.StatusCreated {
			e.received = append(e.received, p)
		}
		w.WriteHeader(e.status)
	}))
	t.Cleanup(e.srv.Close)
	e.sender = testSender(t, e.srv.Client())
	if err := st.Subscribe(e.ctx, 0, []store.PushTarget{{GroupID: g.ID, MemberID: lea.ID}}, e.srv.URL+"/lea", sub.p256dh(), sub.auth); err != nil {
		t.Fatal(err)
	}
	e.at("2027-03-01 09:00") // so what the test does next comes after the subscription
	return e
}

func (e *notifyEnv) isOK() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.ok
}

func paris(t *testing.T, s string) time.Time {
	t.Helper()
	tm, err := time.ParseInLocation("2006-01-02 15:04", s, validate.Paris)
	if err != nil {
		t.Fatal(err)
	}
	return tm
}

func (e *notifyEnv) at(s string) { e.now = paris(e.t, s) }

// As the pages' check (internal/web/wording_test.go): no « concert », no masculine leftover.
var (
	concertWord      = regexp.MustCompile(`(?i)\bconcerts?\b`)
	masculineWording = regexp.MustCompile(`\bPassés\b|\b(ajouté|annoncé|modifié) par\b`)
)

// run runs Notify and returns the bodies Léa received (and their URLs, after « → »).
func (e *notifyEnv) run() []string {
	e.t.Helper()
	if err := Notify(e.ctx, e.st, e.sender, e.now, slog.New(slog.NewTextHandler(e.logs, nil))); err != nil {
		e.t.Fatalf("Notify at %v: %v", e.now, err)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	var got []string
	for _, p := range e.received {
		if p.Title == AlertTitle {
			got = append(got, "[alerte] "+p.Body+" → "+p.URL)
			continue
		}
		if p.Title != "Potes" {
			e.t.Errorf("payload %+v", p)
		}
		// Members share outings of every kind: no notification says « concert ».
		if concertWord.MatchString(p.Body) || masculineWording.MatchString(p.Body) {
			e.t.Errorf("payload body %q says concert, or a masculine leftover", p.Body)
		}
		got = append(got, p.Body+" → "+p.URL)
	}
	e.received = nil
	return got
}

func (e *notifyEnv) concert(member int64, artist, date string) int64 {
	e.t.Helper()
	id, err := e.st.CreateConcert(e.ctx, e.group, member, store.Concert{Artist: artist, Date: date, Venue: "La Source"}, validate.Today(e.now))
	if err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *notifyEnv) token(id int64) string {
	e.t.Helper()
	c, err := e.st.Concert(e.ctx, e.group, id)
	if err != nil {
		e.t.Fatal(err)
	}
	return c.Token
}

func (e *notifyEnv) answer(member, concert int64, status string) {
	e.t.Helper()
	if err := e.st.SetStatus(e.ctx, e.group, concert, member, status); err != nil {
		e.t.Fatal(err)
	}
}

func (e *notifyEnv) kinds(kinds ...string) {
	e.t.Helper()
	if err := e.st.SetPushKinds(e.ctx, e.lea, kinds, true); err != nil {
		e.t.Fatal(err)
	}
}

func want(t *testing.T, step string, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("%s: got %q, want %q", step, got, want)
	}
}

// A member's kinds are their account's unless the group has its own: ” sends nothing there, kinds
// replace the account's.
func TestNotifyAccountKinds(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	if _, err := e.st.ClaimMember(e.ctx, e.group, e.lea, store.NewAccount); err != nil {
		t.Fatal(err)
	}
	set := func(own bool, kinds ...string) {
		t.Helper()
		if err := e.st.SetPushKinds(e.ctx, e.lea, kinds, own); err != nil {
			t.Fatal(err)
		}
	}
	set(false, KindAdded)
	a := e.concert(e.tom, "A", "2027-04-01")
	e.at("2027-03-01 09:15")
	want(t, "following the account", e.run(), "Tom a ajouté A → /c/"+e.token(a))

	set(true) // « Rien pour ce groupe », the account's kinds unchanged
	e.concert(e.tom, "B", "2027-04-02")
	e.at("2027-03-01 09:30")
	want(t, "none for the group", e.run())

	set(false, KindAnswers)
	set(true, KindAdded)
	e.answer(e.tom, a, store.Going)
	c := e.concert(e.tom, "C", "2027-04-03")
	e.at("2027-03-01 09:45")
	want(t, "own kinds replace the account's", e.run(), "Tom a ajouté C → /c/"+e.token(c))
}

func TestNotifyAdded(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	want(t, "empty window", e.run())

	e.at("2027-03-01 09:10")
	e.concert(e.lea, "Mine", "2027-04-01")
	pomme := e.concert(e.tom, "Pomme", "2027-04-02")
	e.at("2027-03-01 09:10")
	want(t, "within the lag", e.run())
	e.at("2027-03-01 09:15")
	want(t, "own concert excluded", e.run(), "Tom a ajouté Pomme → /c/"+e.token(pomme))
	want(t, "sent once", e.run())

	e.concert(e.tom, "Zaz", "2027-04-03")
	e.concert(e.tom, "Past", "2027-02-01")
	gone := e.concert(e.tom, "Gone", "2027-04-04")
	if err := e.st.DeleteConcert(e.ctx, e.group, gone); err != nil {
		t.Fatal(err)
	}
	e.concert(e.tom, "Yael", "2027-04-05")
	e.at("2027-03-01 09:30")
	want(t, "several, past and deleted left out", e.run(), "Tom a ajouté Zaz et Yael → /n/1/news")

	ana, err := e.st.CreateMember(e.ctx, e.group, "Ana", 0)
	if err != nil {
		t.Fatal(err)
	}
	e.concert(e.tom, "Iliona", "2027-04-06")
	e.concert(ana.ID, "Oete", "2027-04-07")
	e.at("2027-03-01 09:45")
	want(t, "by two members", e.run(), "2 nouveautés\u202f: Tom a ajouté Iliona, Ana a ajouté Oete → /n/1/news")

	for _, artist := range []string{"A", "B", "C", "D"} {
		e.concert(e.tom, artist, "2027-04-08")
	}
	e.at("2027-03-01 10:00")
	want(t, "more than named", e.run(), "4 sorties ajoutées → /n/1/news")
}

// An import enters « Notre liste » with its first answer: KindAdded tells it when another member gave it.
func TestNotifyAddedImport(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	e.kinds(KindAdded)
	if err := e.st.Follow(e.ctx, e.group, "src"); err != nil {
		t.Fatal(err)
	}
	ana, err := e.st.CreateMember(e.ctx, e.group, "Ana", 0)
	if err != nil {
		t.Fatal(err)
	}
	var evs []store.Event
	for i, artist := range []string{"Pomme", "Zaz", "Yael", "Gone", "Oete"} {
		evs = append(evs, store.Event{SourceID: strconv.Itoa(i), Concert: store.Concert{Artist: artist, Date: "2027-04-01", Venue: "V"}})
	}
	evs = append(evs, store.Event{SourceID: "soon", Concert: store.Concert{Artist: "Soon", Date: "2027-03-02", Venue: "V"}})
	if _, err := e.st.ApplyImports(e.ctx, e.group, "src", evs, validate.Today(e.now)); err != nil {
		t.Fatal(err)
	}
	cs, err := e.st.Concerts(e.ctx, e.group)
	if err != nil {
		t.Fatal(err)
	}
	id := map[string]int64{}
	for _, c := range cs {
		id[c.Artist] = c.ID
	}

	e.at("2027-03-01 09:10")
	e.answer(e.tom, id["Pomme"], store.Interested)
	e.at("2027-03-01 09:15")
	want(t, "first answer", e.run(), "Pomme intéresse Tom → /c/"+e.token(id["Pomme"]))

	e.answer(ana.ID, id["Pomme"], store.Going)
	e.at("2027-03-01 09:30")
	want(t, "second answer", e.run())

	e.answer(e.lea, id["Zaz"], store.Going)
	e.at("2027-03-01 09:31")
	e.answer(e.tom, id["Zaz"], store.Going)
	e.at("2027-03-01 09:45")
	want(t, "mine first", e.run())

	e.answer(e.tom, id["Gone"], store.Going)
	if err := e.st.DeleteConcert(e.ctx, e.group, id["Gone"]); err != nil {
		t.Fatal(err)
	}
	e.concert(e.tom, "Iliona", "2027-04-02")
	e.at("2027-03-01 09:50")
	e.answer(e.tom, id["Yael"], store.Going)
	e.at("2027-03-01 10:00")
	want(t, "with a hand-added one, deleted left out", e.run(), "2 nouveautés\u202f: Tom a ajouté Iliona, Tom va à Yael → /n/1/news")

	e.kinds(KindAdded, KindAnswers)
	e.at("2027-03-01 10:05")
	e.answer(e.tom, id["Oete"], store.Going)
	e.at("2027-03-01 10:06")
	e.answer(ana.ID, id["Oete"], store.Interested)
	e.at("2027-03-01 10:15")
	want(t, "with answers, once", e.run(), "2 nouveautés\u202f: Tom va à Oete, Oete intéresse Ana → /c/"+e.token(id["Oete"]))

	e.at("2027-03-03 09:00")
	e.answer(e.tom, id["Soon"], store.Going)
	e.at("2027-03-03 09:15")
	want(t, "past", e.run())
}

func TestNotifyAnswers(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	e.kinds(KindAnswers)
	pomme := e.concert(e.lea, "Pomme", "2027-04-02")
	link := " → /c/" + e.token(pomme)
	step := func(name, at string, want_ ...string) {
		t.Helper()
		e.at(at)
		want(t, name, e.run(), want_...)
	}

	e.answer(e.lea, pomme, store.Going)
	e.answer(e.tom, pomme, store.Interested)
	step("own answer excluded", "2027-03-01 09:15", "Pomme intéresse Tom"+link)
	e.answer(e.tom, pomme, store.Interested) // the same answer sent again
	step("same answer twice", "2027-03-01 09:30")
	e.answer(e.tom, pomme, store.Going)
	e.answer(e.tom, pomme, store.Interested)
	e.answer(e.tom, pomme, store.Going)
	step("going → interested → going", "2027-03-01 09:45", "Tom va à Pomme"+link)
	if err := e.st.SetTicket(e.ctx, e.group, pomme, e.tom, store.Spare2, "2027-03-01"); err != nil {
		t.Fatal(err)
	}
	step("ticket change", "2027-03-01 10:00")

	// A rating changes no answer: on a past concert, which never notifies anyway.
	past := e.concert(e.lea, "Zaz", "2027-02-01")
	e.answer(e.tom, past, store.Going)
	step("answer on a past concert", "2027-03-01 10:05")
	db0, err := sql.Open("sqlite", e.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db0.Close() }()
	answeredAt := func() (at string) {
		t.Helper()
		if err := db0.QueryRow("SELECT answered_at FROM statuses WHERE concert_id = ? AND member_id = ?", past, e.tom).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	before := answeredAt()
	e.at("2027-03-01 10:07")
	if err := e.st.SetRating(e.ctx, e.group, past, e.tom, store.Loved, "2027-03-01"); err != nil {
		t.Fatal(err)
	}
	if after := answeredAt(); after != before {
		t.Errorf("a rating moved answered_at from %s to %s", before, after)
	}
	e.answer(e.tom, pomme, store.Interested)
	e.answer(e.tom, pomme, "")
	step("answer cleared since", "2027-03-01 10:15")

	// Answers given before the migration have no time and never notify.
	e.answer(e.tom, pomme, store.Going)
	db, err := sql.Open("sqlite", e.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec("UPDATE statuses SET answered_at = NULL"); err != nil {
		t.Fatal(err)
	}
	step("pre-migration answer", "2027-03-01 10:30")
}

func TestNotifyAffiche(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	e.kinds(KindAffiche)
	if err := e.st.Follow(e.ctx, e.group, "src"); err != nil {
		t.Fatal(err)
	}
	imports := func(ids ...string) {
		t.Helper()
		var evs []store.Event
		for _, id := range ids {
			venue := "V"
			if id == "9" {
				venue = "W"
			}
			evs = append(evs, store.Event{SourceID: id, Concert: store.Concert{Artist: "A" + id, Date: "2027-05-01", Venue: venue}})
		}
		if _, err := e.st.ApplyImports(e.ctx, e.group, "src", evs, validate.Today(e.now)); err != nil {
			t.Fatal(err)
		}
	}
	imports("1", "2", "3")
	e.at("2027-03-01 09:15")
	want(t, "first sync", e.run())
	e.at("2027-03-03 09:00")
	imports("4")
	e.at("2027-03-03 09:15")
	want(t, "one new", e.run(), "V a annoncé A4 → /n/1/listings?new=1")
	e.at("2027-03-04 09:00")
	imports("5", "6")
	e.at("2027-03-04 09:15")
	want(t, "two new", e.run(), "V a annoncé A5 et A6 → /n/1/listings?new=1")
	// Imports count, not venue lines.
	e.at("2027-03-05 09:00")
	imports("7", "9", "8")
	e.at("2027-03-05 09:15")
	want(t, "three new at two venues", e.run(), "3 nouveautés\u202f: V a annoncé A7 et A8, W a annoncé A9 → /n/1/listings?new=1")
	e.at("2027-03-06 09:00")
	imports("10", "11", "12", "13")
	e.at("2027-03-06 09:15")
	want(t, "four new", e.run(), "4 nouvelles sorties à l'affiche → /n/1/listings?new=1")
}

func TestNotifyReminders(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	pomme := e.concert(e.tom, "Pomme", "2027-03-02")
	zaz, err := e.st.CreateConcert(e.ctx, e.group, e.tom, store.Concert{Artist: "Zaz", Date: "2027-03-03", Time: "20:30", Venue: "La Cigale"}, validate.Today(e.now))
	if err != nil {
		t.Fatal(err)
	}
	e.answer(e.lea, pomme, store.Going)
	e.answer(e.lea, zaz, store.Going)
	e.at("2027-03-01 09:50")
	want(t, "added, before 10:00", e.run(), "Tom a ajouté Pomme et Zaz → /n/1/news")
	e.at("2027-03-01 10:05")
	want(t, "10:05", e.run(), "Demain : Pomme (La Source) → /c/"+e.token(pomme))
	e.at("2027-03-01 10:20")
	want(t, "10:20, already reminded", e.run())
	e.at("2027-03-02 09:50")
	want(t, "09:50 next day", e.run())
	e.at("2027-03-02 10:05")
	want(t, "10:05 next day", e.run(), "Demain : Zaz (20\u00a0h\u00a030, La Cigale) → /c/"+e.token(zaz))

	// « Quoi de neuf » lists none of my « J'y vais »: several reminders open the main screen.
	e.answer(e.lea, e.concert(e.lea, "Iliona", "2027-03-04"), store.Going)
	e.answer(e.lea, e.concert(e.lea, "Oete", "2027-03-04"), store.Going)
	e.at("2027-03-03 10:05")
	want(t, "two reminders", e.run(), "Demain : Iliona (La Source), Oete (La Source) → /n/1")
}

// « Ça m'intéresse » gets a « tu y vas ? » 7 days before, with « Demain » in the same message.
func TestNotifyInterested(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	pomme := e.concert(e.lea, "Pomme", "2027-03-08")
	e.answer(e.lea, pomme, store.Interested)
	e.answer(e.lea, e.concert(e.lea, "Zaz", "2027-03-08"), store.Going)
	e.answer(e.lea, e.concert(e.lea, "Yael", "2027-03-07"), store.Interested)
	e.at("2027-03-01 10:05")
	want(t, "7 days before", e.run(), "Dans 7 jours : Pomme (La Source). Tu y vas ? → /c/"+e.token(pomme))
	e.at("2027-03-01 10:20")
	want(t, "once", e.run())

	e.answer(e.lea, e.concert(e.lea, "Iliona", "2027-03-03"), store.Going)
	e.answer(e.lea, e.concert(e.lea, "Oete", "2027-03-09"), store.Interested)
	e.answer(e.tom, pomme, store.Going)
	e.kinds(KindAnswers, KindReminders)
	e.at("2027-03-02 10:05")
	want(t, "with Demain and news", e.run(), "Demain : Iliona (La Source). Dans 7 jours : Oete (La Source). Tu y vas ? Tom va à Pomme → /n/1/news")

	e.kinds(KindAdded)
	e.answer(e.lea, e.concert(e.lea, "Ben", "2027-03-10"), store.Interested)
	e.at("2027-03-03 10:05")
	want(t, "kind off", e.run())
}

// At night, events go only to members with KindNight, and reminders to nobody.
func TestNotifyNight(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	e.kinds(KindAdded, KindReminders, KindNight)
	e.answer(e.lea, e.concert(e.lea, "Zaz", "2027-03-02"), store.Going)
	e.at("2027-03-01 22:50")
	pomme := e.concert(e.tom, "Pomme", "2027-04-01")
	e.at("2027-03-01 23:00")
	want(t, "night on", e.run(), "Tom a ajouté Pomme → /c/"+e.token(pomme))

	e.kinds(KindAdded, KindReminders)
	yael := e.concert(e.tom, "Yael", "2027-04-02")
	e.at("2027-03-01 23:15")
	want(t, "night off", e.run())
	e.at("2027-03-02 08:00")
	want(t, "morning", e.run(), "Tom a ajouté Yael → /c/"+e.token(yael))
}

// « Quelqu'un te rejoint »: answers on outings Léa added or goes to, upcoming.
func TestNotifyJoins(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	nina, err := e.st.CreateMember(e.ctx, e.group, "Nina", 0)
	if err != nil {
		t.Fatal(err)
	}
	added := e.concert(e.lea, "Pomme", "2027-04-01") // Léa added it, no answer
	going := e.concert(nina.ID, "Air", "2027-04-02")
	interested := e.concert(nina.ID, "Zaz", "2027-04-03")
	other := e.concert(nina.ID, "Yael", "2027-04-04")
	past := e.concert(e.lea, "Oete", "2027-02-01")
	both := e.concert(nina.ID, "Iliona", "2027-04-05")
	spare := e.concert(e.lea, "Lomepal", "2027-04-06")
	e.answer(e.lea, going, store.Going)
	e.answer(e.lea, interested, store.Interested)
	e.answer(e.lea, spare, store.Interested)
	e.kinds(KindJoins)
	e.at("2027-03-01 09:05")
	want(t, "own answers", e.run())

	for _, tc := range []struct {
		name    string
		kinds   []string
		concert int64
		status  string
		want    string
	}{
		{"on an outing I added", nil, added, store.Interested, "Pomme intéresse Tom"},
		{"on an outing I go to", nil, going, store.Going, "Tom va à Air"},
		{"on an outing I'm only interested in", nil, interested, store.Going, ""},
		{"on another outing", nil, other, store.Going, ""},
		{"on a past outing I added", nil, past, store.Going, ""},
		{"with every answer, once", []string{KindAnswers, KindJoins}, both, store.Going, "Tom va à Iliona"},
	} {
		if tc.kinds != nil {
			e.kinds(tc.kinds...)
		}
		e.answer(e.tom, tc.concert, tc.status)
		if tc.concert == both {
			e.answer(e.lea, both, store.Going) // after Tom's: Léa now goes, so his answer is a join too
		}
		e.now = e.now.Add(10 * time.Minute)
		var w []string
		if tc.want != "" {
			w = append(w, tc.want+" → /c/"+e.token(tc.concert))
		}
		want(t, tc.name, e.run(), w...)
	}

	// Spare places tell their member's « J'y vais » once.
	e.kinds(KindJoins, KindTickets)
	e.answer(e.tom, spare, store.Going)
	if err := e.st.SetTicket(e.ctx, e.group, spare, e.tom, store.Spare1, validate.Today(e.now)); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(10 * time.Minute)
	want(t, "with tickets, once", e.run(), "Tom a une place en trop pour Lomepal → /c/"+e.token(spare))

	// An import's first answer, then Léa's « J'y vais » in the same window: told once, as added.
	e.kinds(KindJoins, KindAdded)
	if err := e.st.Follow(e.ctx, e.group, "src"); err != nil {
		t.Fatal(err)
	}
	ev := store.Event{SourceID: "1", Concert: store.Concert{Artist: "Bertrand", Date: "2027-04-07", Venue: "V"}}
	if _, err := e.st.ApplyImports(e.ctx, e.group, "src", []store.Event{ev}, validate.Today(e.now)); err != nil {
		t.Fatal(err)
	}
	cs, err := e.st.Concerts(e.ctx, e.group)
	if err != nil {
		t.Fatal(err)
	}
	imported := cs[slices.IndexFunc(cs, func(c store.Concert) bool { return c.Artist == "Bertrand" })].ID
	e.now = e.now.Add(time.Minute)
	e.answer(e.tom, imported, store.Going)
	e.now = e.now.Add(time.Minute)
	e.answer(e.lea, imported, store.Going)
	e.now = e.now.Add(10 * time.Minute)
	want(t, "an import's first answer, once", e.run(), "Tom va à Bertrand → /c/"+e.token(imported))
}

func TestNotifyTickets(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	e.kinds(KindTickets)
	ticket := func(member, concert int64, t_ string) {
		t.Helper()
		if err := e.st.SetTicket(e.ctx, e.group, concert, member, t_, validate.Today(e.now)); err != nil {
			t.Fatal(err)
		}
	}
	step := func(name, at string, want_ ...string) {
		t.Helper()
		e.at(at)
		want(t, name, e.run(), want_...)
	}
	pomme, air := e.concert(e.tom, "Pomme", "2027-04-01"), e.concert(e.tom, "Air", "2027-04-04")
	zaz, yael := e.concert(e.tom, "Zaz", "2027-04-02"), e.concert(e.tom, "Yael", "2027-04-03")
	e.answer(e.lea, pomme, store.Interested)
	e.answer(e.lea, air, store.Interested)
	e.answer(e.lea, zaz, store.Going)
	for _, c := range []int64{pomme, air, zaz, yael} {
		e.answer(e.tom, c, store.Going)
	}

	ticket(e.tom, pomme, store.Spare2)
	step("spare places where I'm interested", "2027-03-01 09:15", "Tom a 2 places en trop pour Pomme → /c/"+e.token(pomme))
	ticket(e.tom, zaz, store.Spare1)
	ticket(e.tom, yael, store.Spare1)
	ticket(e.lea, zaz, store.Spare1)
	step("going, not answered, and my own places", "2027-03-01 09:30")
	ticket(e.tom, pomme, store.Spare3)
	ticket(e.tom, pomme, "")
	step("cleared before the run", "2027-03-01 09:45")

	ticket(e.tom, pomme, store.Spare1)
	ticket(e.tom, air, store.Spare1)
	step("two concerts", "2027-03-01 10:15",
		"2 nouveautés : Tom a une place en trop pour Pomme, Tom a une place en trop pour Air → /n/1/news")

	e.kinds(KindAdded, KindAnswers, KindAffiche, KindReminders)
	ticket(e.tom, pomme, store.Spare4)
	step("kind off", "2027-03-01 10:30")

	// Within lag, the ticket waits for the next run; refused, it is sent again.
	e.kinds(KindTickets)
	e.at("2027-03-01 10:44")
	ticket(e.tom, pomme, "")
	e.now = e.now.Add(30 * time.Second)
	ticket(e.tom, pomme, store.Spare1)
	e.now = e.now.Add(30 * time.Second)
	want(t, "within lag", e.run())
	e.mu.Lock()
	e.status = http.StatusTooManyRequests
	e.mu.Unlock()
	e.at("2027-03-01 11:00")
	if err := Notify(e.ctx, e.st, e.sender, e.now, slog.New(slog.NewTextHandler(io.Discard, nil))); err == nil {
		t.Error("refused send: want an error")
	}
	e.mu.Lock()
	e.status = http.StatusCreated
	e.mu.Unlock()
	step("sent again", "2027-03-01 11:15", "Tom a une place en trop pour Pomme → /c/"+e.token(pomme))

	// At night, it waits for the morning.
	ticket(e.tom, pomme, "")
	e.at("2027-03-01 23:00")
	ticket(e.tom, pomme, store.Spare2)
	step("night", "2027-03-01 23:15")
	step("morning", "2027-03-02 08:00", "Tom a 2 places en trop pour Pomme → /c/"+e.token(pomme))
}

// Spare places come first among the news, after tomorrow's reminder, without their member's « J'y vais ».
func TestNotifyTicketsMerged(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	e.kinds(KindAnswers, KindReminders, KindTickets)
	spare := func(concert int64, today string) {
		t.Helper()
		if err := e.st.SetTicket(e.ctx, e.group, concert, e.tom, "", today); err != nil {
			t.Fatal(err)
		}
		if err := e.st.SetTicket(e.ctx, e.group, concert, e.tom, store.Spare1, today); err != nil {
			t.Fatal(err)
		}
	}
	pomme, air := e.concert(e.tom, "Pomme", "2027-03-02"), e.concert(e.tom, "Air", "2027-04-04")
	e.answer(e.lea, pomme, store.Going)
	e.answer(e.lea, air, store.Interested)
	e.answer(e.tom, air, store.Going)
	spare(air, "2027-03-01")
	e.at("2027-03-01 10:05")
	want(t, "reminder and spare places", e.run(), "Demain : Pomme (La Source). Tom a une place en trop pour Air → /n/1/news")

	// His answer elsewhere is told, after the spare places.
	yael := e.concert(e.tom, "Yael", "2027-04-01")
	e.answer(e.tom, yael, store.Interested)
	spare(air, "2027-03-01")
	e.at("2027-03-01 10:20")
	want(t, "with an answer", e.run(), "2 nouveautés : Tom a une place en trop pour Air, Yael intéresse Tom → /n/1/news")

	// With new imports, « Quoi de neuf ».
	e.kinds(KindAffiche, KindTickets)
	if err := e.st.Follow(e.ctx, e.group, "src"); err != nil {
		t.Fatal(err)
	}
	imports := func(id string) {
		t.Helper()
		ev := store.Event{SourceID: id, Concert: store.Concert{Artist: "A" + id, Date: "2027-05-01", Venue: "V"}}
		if _, err := e.st.ApplyImports(e.ctx, e.group, "src", []store.Event{ev}, validate.Today(e.now)); err != nil {
			t.Fatal(err)
		}
	}
	imports("1") // the first sync, never told
	e.at("2027-03-03 09:00")
	imports("2")
	spare(air, "2027-03-03")
	e.at("2027-03-03 09:15")
	want(t, "with new imports", e.run(), "2 nouveautés\u202f: Tom a une place en trop pour Air, V a annoncé A2 → /n/1/news")
}

// A reminder and spare places on one concert open its card.
func TestNotifyTicketsReminderCard(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	e.kinds(KindReminders, KindTickets)
	air := e.concert(e.tom, "Air", "2027-03-08")
	e.answer(e.lea, air, store.Interested)
	e.answer(e.tom, air, store.Going)
	if err := e.st.SetTicket(e.ctx, e.group, air, e.tom, store.Spare1, "2027-03-01"); err != nil {
		t.Fatal(err)
	}
	e.at("2027-03-01 10:05")
	want(t, "one concert", e.run(), "Dans 7 jours : Air (La Source). Tu y vas ? Tom a une place en trop pour Air → /c/"+e.token(air))
}

func TestNotifyMerged(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	e.kinds(KindAdded, KindAnswers, KindReminders)
	pomme := e.concert(e.lea, "Pomme", "2027-03-02")
	e.answer(e.lea, pomme, store.Going)
	e.answer(e.tom, pomme, store.Going)
	e.concert(e.tom, "Zaz", "2027-04-01")
	e.concert(e.tom, "Yael", "2027-04-02")
	e.at("2027-03-01 10:05")
	want(t, "merged", e.run(), "Demain : Pomme (La Source). 3 nouveautés : Tom a ajouté Zaz et Yael, Tom va à Pomme → /n/1/news")
}

func TestNotifyQuietHours(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	e.at("2027-03-01 23:00")
	e.concert(e.tom, "Pomme", "2027-04-01")
	e.at("2027-03-01 23:15")
	want(t, "23:15", e.run())
	e.at("2027-03-02 07:45")
	want(t, "07:45", e.run())
	e.at("2027-03-02 08:00")
	if got := e.run(); len(got) != 1 || !strings.HasPrefix(got[0], "Tom a ajouté Pomme") {
		t.Errorf("08:00: got %q", got)
	}
}

func TestNotifyNewSubscription(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	e.at("2027-03-01 08:00")
	e.concert(e.tom, "Before", "2027-04-01") // Léa subscribed at 08:55
	e.at("2027-03-01 09:30")
	want(t, "event before the subscription", e.run())
}

func TestNotifyFailures(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	e.concert(e.tom, "Pomme", "2027-04-01")
	e.mu.Lock()
	e.status = http.StatusTooManyRequests
	e.mu.Unlock()
	for _, at := range []string{"2027-03-01 09:15", "2027-03-01 09:30", "2027-03-01 09:45"} {
		e.at(at)
		if err := Notify(e.ctx, e.st, e.sender, e.now, slog.New(slog.NewTextHandler(e.logs, nil))); err == nil {
			t.Errorf("%s: every send failed, want an error", at)
		}
	}
	if strings.Contains(e.logs.String(), "/lea") {
		t.Errorf("logs name the endpoint's path: %s", e.logs)
	}
	e.mu.Lock()
	e.status = http.StatusCreated
	e.mu.Unlock()
	e.at("2027-03-01 10:00")
	if got := e.run(); len(got) != 1 {
		t.Errorf("after the 429s: got %q, want the event", got)
	}

	// Events older than a day are dropped, even while retrying.
	e.mu.Lock()
	e.status = http.StatusServiceUnavailable
	e.mu.Unlock()
	e.concert(e.tom, "Zaz", "2027-04-02")
	e.at("2027-03-02 21:00")
	_ = Notify(e.ctx, e.st, e.sender, e.now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	e.mu.Lock()
	e.status = http.StatusCreated
	e.mu.Unlock()
	e.at("2027-03-03 08:00")
	want(t, "older than a day", e.run())

	// A gone subscription is deleted.
	e.concert(e.tom, "Yael", "2027-04-03")
	e.mu.Lock()
	e.status = http.StatusGone
	e.mu.Unlock()
	e.at("2027-03-03 08:15")
	e.run()
	if subs, err := e.st.Subscriptions(e.ctx); err != nil || len(subs) != 0 {
		t.Errorf("after 410: %+v, %v", subs, err)
	}
}

// A push service that hangs is tried once a run, so the others still get their turn.
// Flaky: failed 1 of 1 full-suite pre-commit runs on 2026-12-06 at load average ~50 (« every push
// failed »), passed alone; suspected cause: the real 200 ms client timeout also cuts the working push.
func TestNotifyHangingHost(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	e.sender.Client.Timeout = 200 * time.Millisecond
	other := newSubscriber(t)
	for _, p := range []string{"/hang1", "/hang2"} {
		if err := e.st.Subscribe(e.ctx, 0, []store.PushTarget{{GroupID: e.group, MemberID: e.lea}}, e.srv.URL+p, other.p256dh(), other.auth); err != nil {
			t.Fatal(err)
		}
	}
	e.at("2027-03-01 09:05") // after the subscriptions
	e.concert(e.tom, "Pomme", "2027-04-01")
	e.at("2027-03-01 09:15")
	if got := e.run(); len(got) != 1 {
		t.Errorf("the working subscription got %q", got)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.hung != 1 {
		t.Errorf("%d requests to the hanging host, want 1", e.hung)
	}
}

// A member with two phones gets « La veille » on each, even when one push service fails at first.
func TestNotifyReminderRetried(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	// Léa's second phone, failing while !e.ok.
	if err := e.st.Subscribe(e.ctx, 0, []store.PushTarget{{GroupID: e.group, MemberID: e.lea}}, e.srv.URL+"/busy", e.sub.p256dh(), e.sub.auth); err != nil {
		t.Fatal(err)
	}
	pomme := e.concert(e.lea, "Pomme", "2027-03-02")
	e.answer(e.lea, pomme, store.Going)
	e.at("2027-03-01 10:05")
	want(t, "10:05", e.run(), "Demain\u202f: Pomme (La Source) → /c/"+e.token(pomme))
	subs, err := e.st.Subscriptions(e.ctx)
	if err != nil || len(subs) != 2 || subs[1].RemindedOn != "" {
		t.Fatalf("after a failed reminder: %+v, %v; want Léa not marked reminded", subs, err)
	}

	// « Après mes sorties » likewise.
	e.kinds(KindAfter)
	e.at("2027-03-03 10:05")
	want(t, "after, one phone failing", e.run(), "Alors, Pomme hier\u202f? → /c/"+e.token(pomme))
	if subs, err := e.st.Subscriptions(e.ctx); err != nil || subs[1].AfterOn != "" {
		t.Fatalf("after a failed « Après »: %+v, %v; want Léa not marked", subs, err)
	}
	e.mu.Lock()
	e.ok = true
	e.mu.Unlock()
	e.at("2027-03-03 10:20")
	got := "Alors, Pomme hier\u202f? → /c/" + e.token(pomme)
	want(t, "after, both phones", e.run(), got, got)
	if subs, err := e.st.Subscriptions(e.ctx); err != nil || subs[0].AfterOn != "2027-03-03" {
		t.Fatalf("after both sent: %+v, %v; want Léa marked", subs, err)
	}
	e.at("2027-03-03 10:35")
	want(t, "after, once", e.run())
}

// « Après mes sorties »: the day after an unrated « J'y vais », once, from remindFrom.
func TestNotifyAfter(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	e.kinds(KindAfter)
	going := func(artist, date string) int64 {
		t.Helper()
		id := e.concert(e.tom, artist, date)
		e.answer(e.lea, id, store.Going)
		return id
	}
	step := func(name, at string, want_ ...string) {
		t.Helper()
		e.at(at)
		want(t, name, e.run(), want_...)
	}
	pomme := going("Pomme", "2027-02-28")
	rated := going("Noté", "2027-02-28")
	if err := e.st.SetRating(e.ctx, e.group, rated, e.lea, store.Liked, "2027-03-01"); err != nil {
		t.Fatal(err)
	}
	e.answer(e.lea, e.concert(e.tom, "Intéressée", "2027-02-28"), store.Interested)
	if err := e.st.DeleteConcert(e.ctx, e.group, going("Supprimé", "2027-02-28")); err != nil {
		t.Fatal(err)
	}
	going("Avant-hier", "2027-02-27")
	step("09:50", "2027-03-01 09:50")
	step("10:05", "2027-03-01 10:05", "Alors, Pomme hier\u202f? → /c/"+e.token(pomme))
	step("once", "2027-03-01 10:20")

	going("Zaz", "2027-03-01")
	going("Yael", "2027-03-01")
	step("two outings", "2027-03-02 10:05", "Alors, Zaz et Yael hier\u202f? → /n/1")

	e.kinds(KindReminders, KindAfter)
	going("Air", "2027-03-02")
	going("Iliona", "2027-03-04")
	step("with a reminder", "2027-03-03 10:05", "Demain\u202f: Iliona (La Source). Alors, Air hier\u202f? → /n/1")

	// Its own bookkeeping: a « J'y vais » for tomorrow given later that day still gets its reminder.
	bertrand := going("Bertrand", "2027-03-03")
	step("after first", "2027-03-04 10:05", "Alors, Bertrand hier\u202f? → /c/"+e.token(bertrand))
	lomepal := going("Lomepal", "2027-03-05")
	step("reminder later that day", "2027-03-04 15:00", "Demain\u202f: Lomepal (La Source) → /c/"+e.token(lomepal))

	going("Oete", "2027-03-04") // Iliona too
	e.kinds(KindAfter, KindNight)
	step("at night", "2027-03-05 07:00")
	e.kinds(KindReminders)
	step("kind off", "2027-03-05 10:05")
	e.kinds(KindAfter, KindNight)
	step("with night", "2027-03-05 10:10", "Alors, Iliona et Oete hier\u202f? → /n/1")

	// A failed send is not marked: the next run sends it.
	going("Feu", "2027-03-05") // Lomepal too
	e.mu.Lock()
	e.status = http.StatusTooManyRequests
	e.mu.Unlock()
	e.at("2027-03-06 10:05")
	if err := Notify(e.ctx, e.st, e.sender, e.now, slog.New(slog.NewTextHandler(io.Discard, nil))); err == nil {
		t.Error("refused send: want an error")
	}
	if subs, err := e.st.Subscriptions(e.ctx); err != nil || subs[0].AfterOn != "2027-03-05" {
		t.Fatalf("after a failed send: %+v, %v; want after_on unchanged", subs, err)
	}
	e.mu.Lock()
	e.status = http.StatusCreated
	e.mu.Unlock()
	step("sent again", "2027-03-06 10:20", "Alors, Lomepal et Feu hier\u202f? → /n/1")
	if subs, err := e.st.Subscriptions(e.ctx); err != nil || subs[0].AfterOn != "2027-03-06" {
		t.Fatalf("after the send: %+v, %v; want after_on today", subs, err)
	}
}

func TestCut(t *testing.T) {
	t.Parallel()
	if got := cut("aébc", 4); got != "a…" {
		t.Errorf("cut = %q", got)
	}
	if got := cut(strings.Repeat("é", maxBody), maxBody); len(got) > maxBody || !strings.HasSuffix(got, "é…") {
		t.Errorf("cut: %d bytes, %q", len(got), got[len(got)-8:])
	}
}

func TestDescribe(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		status, want string
	}{
		{"", "Tom a ajouté Pomme"},
		{store.Going, "Tom va à Pomme"},
		{store.Interested, "Pomme intéresse Tom"},
	} {
		if got := Describe(store.PushEvent{Artist: "Pomme", Member: "Tom", Status: tc.status}); got != tc.want {
			t.Errorf("Describe(%q) = %q, want %q", tc.status, got, tc.want)
		}
	}
	// A ticket event carries its member's answer too: the ticket wins.
	for _, tc := range []struct {
		ticket, want string
	}{
		{store.Spare1, "Tom a une place en trop pour Pomme"},
		{store.Spare2, "Tom a 2 places en trop pour Pomme"},
		{store.Spare4, "Tom a 4 places en trop pour Pomme"},
	} {
		if got := Describe(store.PushEvent{Artist: "Pomme", Member: "Tom", Status: store.Going, Ticket: tc.ticket}); got != tc.want {
			t.Errorf("Describe(%q) = %q, want %q", tc.ticket, got, tc.want)
		}
	}
}
