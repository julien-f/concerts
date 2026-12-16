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
)

// statusPage is the operator's view of the sources, where alerts lead (ADR 0018).
type statusPage struct {
	*groupRequest
	Failing  []failingSource
	OK       string // « 7 salles, synchro, sauvegarde : OK », "" if none is
	NoSource bool
	NoBackup bool   // no nightly snapshot recorded yet
	Delivery string // where alerts go, or why they wait
	Free     string // free space on the database's filesystem
	Groups   []knownGroup
}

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
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Vary", "Cookie")
	ctx := r.Context()
	srcs, err := s.store.Sources(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p := &statusPage{groupRequest: &groupRequest{}, NoSource: len(srcs) == 0, NoBackup: true}
	var venues int
	var syncOK, backupOK bool
	for _, x := range srcs {
		if x.Key == store.BackupSource {
			p.NoBackup = false
		}
		stale := s.store.Stale(x)
		if x.State == "ok" && !stale {
			switch x.Key {
			case store.SyncSource:
				syncOK = true
			case store.BackupSource:
				backupOK = true
			default:
				venues++
			}
			continue
		}
		since := x.Since
		if stale {
			x.Kind, since = store.SourceStale, x.LastOK
		}
		at, _ := time.Parse(time.RFC3339, since)
		f := failingSource{Text: push.DescribeSource(x.Key, "failing", x.Kind, at), Detail: nextStep(x)}
		if toldState, toldKind, _ := strings.Cut(x.Told, " "); toldState == "failing" {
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
	if syncOK {
		ok = append(ok, "synchro")
	}
	if backupOK {
		ok = append(ok, "sauvegarde")
	}
	if len(ok) > 0 {
		p.OK = strings.Join(ok, ", ") + "\u202f: OK"
	}
	if p.Delivery, err = s.delivery(r); err != nil {
		s.fail(w, r, err)
		return
	}
	if free, err := s.store.FreeSpace(); err != nil {
		s.log.WarnContext(ctx, "free space", "err", err)
	} else {
		p.Free = bytesFr(free)
	}
	if p.Groups, err = s.knownGroups(r, d, 0); err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, "operator", p)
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
	case x.Kind == store.SourceEventPages:
		return runs + ", à corriger dans internal/prefill"
	case x.Kind == store.SourceFailed:
		return runs + "\u202f: disque plein\u202f? scripts/admin logs"
	}
	return runs + "\u202f: scripts/admin logs"
}

// delivery says where the alerts go now, or why they wait: the rule notify follows.
func (s *server) delivery(r *http.Request) (string, error) {
	subs, _, err := s.store.OperatorSubscriptions(r.Context())
	if err != nil {
		return "", err
	}
	if len(subs) == 0 {
		return "Aucun appareil ne reçoit les alertes\u202f: active les notifications dans un de tes groupes.", nil
	}
	night, n := push.Night(s.now()), 0
	for _, sub := range subs {
		if push.Reaches(sub, night) {
			n++
		}
	}
	if n == 0 {
		return "La nuit, les alertes attendent 8\u00a0h\u202f: coche « Aussi la nuit » pour les recevoir.", nil
	}
	return "Alertes envoyées à " + plural(n, "appareil", "appareils") + ".", nil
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
