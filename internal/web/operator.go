package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"concerts/internal/push"
	"concerts/internal/store"
	"concerts/internal/validate"
)

// statusPage is the operator's view of the sources, where alerts lead (ADR 0018).
type statusPage struct {
	*groupRequest
	Failing     []failingSource
	OK          string // « 7 salles, synchro, sauvegarde : OK », "" if none is
	LastRuns    string // « Dernier passage : synchro le 17/12 à 6 h 02, sauvegarde … », of the ok ones
	NoSource    bool
	NoBackup    bool   // no nightly snapshot recorded yet
	Delivery    string // where alerts go, or why they wait
	LastSend    string // notify's last attempt, "" if none
	TestAsked   string // the test alert waiting, "" if none: the button shows instead
	Members     string // notify's last run to members' browsers
	MembersSent string // its last send some browser took, when the last run had none
	Free        string // free space on the database's filesystem, "" if unreadable
	Errors      string // the server's own errors since it started
	Version     string // the build's commit, "" if unknown
	Groups      []knownGroup
	Messages    []operatorMessage // those open, newest first
	Closed      []operatorMessage // the last ones closed
	ClosedOpen  bool              // one of Closed was refused its answer
}

// operatorMessage is a member's message with its answer's form.
type operatorMessage struct {
	store.OperatorFeedback
	Attached []attached
	Max      int
	Form     string // the state checked in the form
	Text     string // the answer in the form: what was refused, or a closed message's, to correct it
	Error    string // its answer is refused, and kept in the form
}

// maxClosedFeedback is how many closed messages the page keeps, folded.
const maxClosedFeedback = 20

// failingSource is a failing source in the alerts' words, with what to do.
type failingSource struct {
	Text   string // its alert
	Detail string // runs failed, next step
	Told   string // what the operator was last told of it
}

// operatorStatus shows the sources' state to the operator's browsers only. Any other request gets the
// response of an unknown path, and nothing is written: no cookie refresh, no migration.
func (s *server) operatorStatus(w http.ResponseWriter, r *http.Request) {
	d, err := s.operatorDevice(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if d == nil {
		s.notFound(w, r, nil)
		return
	}
	s.renderStatus(w, r, d, http.StatusOK, nil)
}

// renderStatus shows the page to d, the operator's; refused is the answer the form sent, nil without.
func (s *server) renderStatus(w http.ResponseWriter, r *http.Request, d *store.Device, status int, refused *refusedAnswer) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Vary", "Cookie")
	ctx := r.Context()
	srcs, err := s.store.Sources(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	due, err := s.store.DueAlerts(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	dueKeys := map[string]bool{}
	for _, a := range due {
		dueKeys[a.Key] = true
	}
	waiting := len(due) > 0 // an alert notify is to send
	p := &statusPage{groupRequest: &groupRequest{}, NoSource: len(srcs) == 0, NoBackup: true}
	var venues int
	var syncOK, backupOK string // their last good run, "" unless ok
	for _, x := range srcs {
		if x.Key == store.BackupSource {
			p.NoBackup = false
		}
		stale := s.store.Stale(x)
		if x.State == "ok" && !stale {
			switch x.Key {
			case store.SyncSource:
				syncOK = x.LastOK
			case store.BackupSource:
				backupOK = x.LastOK
			default:
				venues++
			}
			continue
		}
		since := x.Since
		pending := dueKeys[x.Key]
		if stale {
			x.Kind, since = store.SourceStale, x.LastOK
			// notify will mark it failing stale: an alert unless told that already.
			pending = x.Told != "failing "+store.SourceStale
			waiting = waiting || pending
		}
		at, _ := time.Parse(time.RFC3339, since)
		f := failingSource{Text: push.DescribeSource(x.Key, "failing", x.Kind, at), Detail: nextStep(x)}
		if toldState, toldKind, _ := strings.Cut(x.Told, " "); pending {
			f.Told = "Alerte en attente d'envoi"
		} else if toldState == "failing" {
			f.Told = "Alerte envoyée\u202f: « " + push.DescribeSource(x.Key, toldState, toldKind, at) + " »"
		} else {
			f.Told = "Pas encore d'alerte"
		}
		p.Failing = append(p.Failing, f)
	}
	var ok []string
	if venues > 0 {
		ok = append(ok, plural(venues, "salle", "salles"))
	}
	var last []string
	if syncOK != "" {
		ok = append(ok, "synchro")
		last = append(last, lastRun("synchro", syncOK))
	}
	if backupOK != "" {
		ok = append(ok, "sauvegarde")
		last = append(last, lastRun("sauvegarde", backupOK))
	}
	if len(ok) > 0 {
		p.OK = strings.Join(ok, ", ") + "\u202f: OK"
	}
	if len(last) > 0 {
		p.LastRuns = "Dernier passage\u202f: " + strings.Join(last, ", ") + "."
	}
	if err := s.delivery(r, p, waiting); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.members(r, p); err != nil {
		s.fail(w, r, err)
		return
	}
	if free, err := s.store.FreeSpace(); err != nil {
		s.log.WarnContext(ctx, "free space", "err", err)
	} else {
		p.Free = bytesFr(free)
	}
	p.Errors, p.Version = s.errs.String(), s.version
	if p.Groups, err = s.knownGroups(r, d, 0); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.messages(r, p, refused); err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, status, "operator", p)
}

// refusedAnswer is an answer not stored, for the message id.
type refusedAnswer struct {
	id            int64
	state, answer string
}

// messages fills the members' messages, refused kept in its message's form.
func (s *server) messages(r *http.Request, p *statusPage, refused *refusedAnswer) error {
	open, err := s.store.OpenFeedback(r.Context())
	if err != nil {
		return err
	}
	closed, err := s.store.ClosedFeedback(r.Context(), maxClosedFeedback)
	if err != nil {
		return err
	}
	item := func(f store.OperatorFeedback) operatorMessage {
		var c *store.Concert
		if f.ConcertID != 0 {
			c = &f.Concert
		}
		m := operatorMessage{OperatorFeedback: f, Attached: s.attachedTo(f.Feedback, c), Max: maxAnswerRunes, Form: f.State}
		if f.Display != "" {
			m.Attached = append(m.Attached, attached{"Affichage", f.Display})
		}
		if f.State != store.FeedbackNew { // an open one's was a question: not the next answer
			m.Text = f.Answer
		}
		if refused != nil && refused.id == f.ID {
			m.Form, m.Text = refused.state, refused.answer
			m.Error = fmt.Sprintf("Écris une réponse, %d caractères au plus.", maxAnswerRunes)
			p.Notice = "Erreur"
		}
		return m
	}
	for _, f := range open {
		p.Messages = append(p.Messages, item(f))
	}
	for _, f := range closed {
		m := item(f)
		p.Closed, p.ClosedOpen = append(p.Closed, m), p.ClosedOpen || m.Error != ""
	}
	return nil
}

// answerFeedback answers a member's message, from the operator's browsers only.
func (s *server) answerFeedback(w http.ResponseWriter, r *http.Request) {
	d := s.operatorPost(w, r)
	if d == nil || !parseForm(w, r) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.notFound(w, r, nil)
		return
	}
	state := r.PostForm.Get("state")
	answer, ok := cleanMessage(r.PostForm.Get("answer"), maxAnswerRunes)
	switch state {
	case store.FeedbackNew:
	case store.FeedbackDone, store.FeedbackDeclined:
		ok = ok || answer == ""
	default:
		ok = false
	}
	if !ok {
		s.renderStatus(w, r, d, http.StatusUnprocessableEntity, &refusedAnswer{id, state, answer})
		return
	}
	err = s.store.AnswerFeedback(r.Context(), id, state, answer)
	switch {
	case errors.Is(err, store.ErrNotFound):
		s.errorPage(w, r, nil, http.StatusNotFound, "Message introuvable", "La personne qui l'a envoyé l'a supprimé.")
	case err != nil:
		s.fail(w, r, err)
	default:
		seeOther(w, r, push.FeedbackPage)
	}
}

// operatorDevice returns the browser's device when its account is the operator's, else nil. It only
// reads: a stranger's request must leave no trace a later one could tell apart.
func (s *server) operatorDevice(r *http.Request) (*store.Device, error) {
	c, err := r.Cookie(accountCookie)
	if err != nil {
		return nil, nil
	}
	d, err := s.store.DeviceAccount(r.Context(), c.Value)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	op, err := s.store.Operator(r.Context())
	if errors.Is(err, store.ErrNotFound) || err == nil && op != d.AccountID {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// nextStep is a failing source's runs failed and what to do, from docs/operations.md.
func nextStep(x store.Source) string {
	runs := plural(x.Failures, "échec", "échecs") + " de suite"
	switch {
	case x.Kind == store.SourceStale:
		return "Timer arrêté\u202f? scripts/admin logs"
	case x.Kind == store.SourceDown && x.Failures < 2:
		return "1 échec, alerte si encore demain"
	case x.Kind == store.SourceDown:
		return runs + ", réessayé à chaque synchro"
	case x.Kind == store.SourceParser:
		return runs + ", à corriger dans internal/agenda"
	case x.Kind == store.SourceShrunk:
		return runs + "\u202f: comparer au site, accepté après 7 jours"
	case x.Kind == store.SourceEventPages:
		return runs + ", à corriger dans internal/prefill"
	case x.Kind == store.SourceFailed:
		return runs + "\u202f: disque plein\u202f? scripts/admin logs"
	}
	return runs + "\u202f: scripts/admin logs"
}

// testOverdue is how long a test alert may wait before the page says it never left: one 15-minute
// notify period and a margin.
const testOverdue = 20 * time.Minute

// delivery fills where the alerts go now or why they wait, notify's last attempt and the test
// alert, putting first in Failing alerts that do not leave while something waits (waiting, or the test).
func (s *server) delivery(r *http.Request, p *statusPage, waiting bool) error {
	ctx := r.Context()
	subs, err := s.store.OperatorSubscriptions(ctx)
	if err != nil {
		return err
	}
	d, err := s.store.OperatorDelivery(ctx)
	if err != nil {
		return err
	}
	if len(subs) == 0 {
		p.Delivery = "Aucun appareil ne reçoit les alertes\u202f: active les notifications sur un de tes appareils."
	} else {
		p.Delivery = plural(len(subs), "appareil abonné", "appareils abonnés") + " aux alertes."
	}
	var first []failingSource
	if tried, err := time.Parse(time.RFC3339, d.Tried); err == nil {
		at := "Dernier envoi " + dayTime(tried)
		if d.Test {
			at += " (essai)"
		}
		p.LastSend = at + "\u202f: " + sendParts(d.Sent, 0, d.Failed) + "."
		if d.Sent == 0 && (waiting || d.TestAsked != "") {
			first = append(first, failingSource{Text: "Les alertes ne partent pas",
				Detail: p.LastSend + " Réessayé à chaque passage des notifications\u202f: scripts/admin logs"})
		}
	}
	if asked, err := time.Parse(time.RFC3339, d.TestAsked); err == nil {
		p.TestAsked = "Essai demandé " + dayTime(asked) + "\u202f: "
		if len(subs) == 0 {
			p.TestAsked += "en attente d'un appareil abonné."
		} else {
			p.TestAsked += "il part au prochain passage des notifications (15\u00a0min au plus)."
			// Tried since the ask: notify runs, « ne partent pas » says the rest. Both UTC RFC 3339: they sort as times.
			if s.now().Sub(asked) > testOverdue && d.Tried < d.TestAsked {
				first = append(first, failingSource{Text: "L'essai n'est pas parti",
					Detail: "Demandé " + dayTime(asked) + ". Notifications arrêtées\u202f? scripts/admin logs"})
			}
		}
	}
	p.Failing = append(first, p.Failing...)
	return nil
}

// sendParts is what a send's browsers did: « transmis à 9 appareils, refusé par 2, 1 abonnement
// expiré retiré », each part only when non-zero.
func sendParts(sent, gone, failed int) string {
	var out []string
	if sent > 0 {
		out = append(out, "transmis à "+plural(sent, "appareil", "appareils"))
	}
	switch {
	case failed > 0 && sent > 0:
		out = append(out, "refusé par "+strconv.Itoa(failed))
	case failed > 0:
		out = append(out, "refusé par "+plural(failed, "appareil", "appareils"))
	}
	if gone > 0 {
		out = append(out, plural(gone, "abonnement expiré retiré", "abonnements expirés retirés"))
	}
	return strings.Join(out, ", ")
}

// members fills the members' notifications: notify's last run to their browsers, and its last
// send some browser took when this one had none.
func (s *server) members(r *http.Request, p *statusPage) error {
	run, err := s.store.LastPushRun(r.Context())
	if errors.Is(err, store.ErrNotFound) {
		p.Members = "Aucun envoi enregistré."
		return nil
	}
	if err != nil {
		return err
	}
	at, err := time.Parse(time.RFC3339, run.At)
	if err != nil {
		return err
	}
	p.Members = "Dernier envoi " + dayTime(at) + "\u202f: " + sendParts(run.Sent, run.Gone, run.Failed) + "."
	if run.Sent == 0 {
		if last, err := time.Parse(time.RFC3339, run.LastSent); err == nil {
			p.MembersSent = "Dernier envoi réussi " + dayTime(last) + "."
		} else {
			p.MembersSent = "Aucun envoi réussi enregistré."
		}
	}
	return nil
}

// operatorPost is operatorDevice for a POST: any other browser gets what the mux answers a POST to an
// unknown path, and nothing is written. nil once answered.
func (s *server) operatorPost(w http.ResponseWriter, r *http.Request) *store.Device {
	d, err := s.operatorDevice(r)
	switch {
	case err != nil:
		s.fail(w, r, err)
		return nil
	case d == nil:
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
	}
	return d
}

// askTest asks notify for a test alert, from the operator's browsers only.
func (s *server) askTest(w http.ResponseWriter, r *http.Request) {
	if s.operatorPost(w, r) == nil {
		return
	}
	if err := s.store.AskTestAlert(r.Context()); err != nil {
		s.fail(w, r, err)
		return
	}
	seeOther(w, r, push.StatusPage)
}

// dayTime is t as the status page says it: « le 16/12 à 14 h 15 ».
func dayTime(t time.Time) string { return "le " + dayTimeBare(t) }

// lastRun is « synchro le 17/12 à 6 h 02 », from a source's last good run (RFC 3339).
func lastRun(name, at string) string {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return name
	}
	return name + " " + dayTime(t)
}

// dayTimeBare is dayTime without « le »: « 16/12 à 14 h 15 ».
func dayTimeBare(t time.Time) string {
	t = t.In(validate.Paris)
	return t.Format("02/01") + " à " + validate.FrTime(t.Format("15:04"))
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// bytesFr writes n in Go or Mo, French style: « 12,3 Go ».
func bytesFr(n uint64) string {
	if n >= 1e9 {
		return strings.Replace(fmt.Sprintf("%.1f", float64(n)/1e9), ".", ",", 1) + "\u00a0Go"
	}
	return strconv.FormatUint(n/1e6, 10) + "\u00a0Mo"
}
