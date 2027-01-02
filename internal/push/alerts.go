package push

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"time"

	"concerts/internal/agenda"
	"concerts/internal/store"
	"concerts/internal/validate"
)

// StatusPage is the operator's status page, which alerts open.
const StatusPage = "/status"

// AlertTitle titles the operator's source alerts: never a group's name, so never taken for its news.
const AlertTitle = "Concerts" + nnbsp + ": alerte"

// TestAlert is the test alert the operator asks from StatusPage, first in its message.
const TestAlert = "Essai" + nnbsp + ": les alertes arrivent sur cet appareil"

// alertOperator sends the pending source alerts (store.PendingAlerts), after the test alert when
// the operator asked one, to the operator's browsers in one message of their own, opening
// StatusPage, and marks them told once a browser got it (Sent; a rejection is retried), recording
// the attempt for StatusPage. Night too: the operator wants to know at once.
// Without an operator, or a browser of theirs, nothing is sent and the alerts wait, logged once per run.
func alertOperator(ctx context.Context, st *store.Store, s *Sender, now time.Time, down map[string]bool, log *slog.Logger,
) (sent, gone, failed int, err error) {
	alerts, err := st.PendingAlerts(ctx)
	if err != nil {
		return 0, 0, 0, err
	}
	d, err := st.OperatorDelivery(ctx)
	switch {
	case errors.Is(err, store.ErrNotFound):
		if len(alerts) > 0 {
			log.WarnContext(ctx, "source alerts pending, no operator (set-operator)", "alerts", len(alerts))
		}
		return 0, 0, 0, nil
	case err != nil:
		return 0, 0, 0, err
	case len(alerts) == 0 && d.TestAsked == "":
		return 0, 0, 0, nil
	}
	// Read after the delivery's account: an operator set in between gets nothing recorded (RecordAttempt).
	subs, err := st.OperatorSubscriptions(ctx)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return 0, 0, 0, nil
	case err != nil:
		return 0, 0, 0, err
	case len(subs) == 0:
		log.WarnContext(ctx, "source alerts pending, the operator has no push subscription",
			"alerts", len(alerts), "test", d.TestAsked != "")
		return 0, 0, 0, nil
	}
	// Whole alerts up to maxBody: those left out wait for the next run, so none is marked told unsent.
	var text string
	n := 0
	if d.TestAsked != "" {
		text = TestAlert
	} else {
		text, n = describeAlert(alerts[0]), 1
	}
	for ; n < len(alerts); n++ {
		next := text + ". " + describeAlert(alerts[n])
		if len(next) > maxBody {
			break
		}
		text = next
	}
	alerts = alerts[:n]
	sent, gone, failed, err = sendOperator(ctx, st, s, subs, Payload{Title: AlertTitle, Body: cut(text, maxBody), URL: alertURL(now)}, down, log)
	if err != nil {
		return sent, gone, failed, err
	}
	if sent > 0 {
		for _, a := range alerts {
			if err := st.MarkTold(ctx, a); err != nil {
				return sent, gone, failed, err
			}
		}
	}
	// Gone browsers are deleted, not refused: a run with none left to try records nothing.
	if sent+failed > 0 {
		if err := st.RecordAttempt(ctx, d.Account, sent, failed, d.TestAsked); err != nil {
			return sent, gone, failed, err
		}
	}
	return sent, gone, failed, nil
}

// alertURL is StatusPage with the run's time, which the page ignores: as feedbackURL, no page already open has this URL.
func alertURL(now time.Time) string {
	return StatusPage + "?alert=" + strconv.FormatInt(now.Unix(), 10)
}

// sendOperator sends p to subs, the operator's browsers, and deletes those gone; down holds the hosts that timed
// out this run. What p tells is told once one took it (sent > 0), else its caller retries the next run.
func sendOperator(ctx context.Context, st *store.Store, s *Sender, subs []store.OperatorSubscription, p Payload, down map[string]bool, log *slog.Logger,
) (sent, gone, failed int, err error) {
	body, err := json.Marshal(p)
	if err != nil {
		return 0, 0, 0, err
	}
	for _, sub := range subs {
		host := hostOf(sub.Endpoint)
		out, err := Retry, fmt.Errorf("push to %s: skipped, timed out earlier in this run", host)
		if !down[host] {
			out, err = s.Send(ctx, sub.Endpoint, sub.P256dh, sub.Auth, body)
			if ne := net.Error(nil); errors.As(err, &ne) && ne.Timeout() {
				down[host] = true
			}
		}
		if ctx.Err() != nil {
			return sent, gone, failed, ctx.Err()
		}
		switch out {
		case Sent:
			sent++
		case Gone:
			gone++
			for _, id := range sub.IDs {
				if err := st.DeleteSubscription(ctx, id); err != nil {
					return sent, gone, failed, err
				}
			}
		case Rejected, Retry:
			// Unlike the messages to members, a rejected one stays pending: a 403 may be our own VAPID
			// fault, and the operator must hear of a broken source in the end.
			failed++
			log.WarnContext(ctx, "push to the operator failed, retried next run", "err", err)
		}
	}
	return sent, gone, failed, nil
}

// describeAlert phrases an alert: « La Belle Électrique ne répond plus depuis le 14/12 ».
func describeAlert(a store.Alert) string { return DescribeSource(a.Key, a.State, a.Kind, a.Since) }

// DescribeSource phrases a source's state, failing since since or recovered, in the alerts' words:
// the operator's status page uses them too.
func DescribeSource(key, state, kind string, since time.Time) string {
	day := since.In(validate.Paris).Format("02/01")
	switch key {
	case store.SyncSource:
		if state == "ok" {
			return "La synchro tourne de nouveau"
		}
		return "La synchro n'a pas tourné depuis le " + day
	case store.BackupSource:
		switch {
		case state == "ok":
			return "La sauvegarde fonctionne de nouveau"
		case kind == store.SourceFailed:
			return "La sauvegarde a échoué le " + day
		}
		return "Pas de sauvegarde depuis le " + day
	}
	name := agenda.Name(key)
	if name == "" {
		name = key
	}
	switch {
	case state == "ok":
		return name + nnbsp + ": rétabli"
	case kind == store.SourceDown:
		return name + " ne répond plus depuis le " + day
	case kind == store.SourceParser:
		return "Le programme de " + name + " a changé de forme" + nnbsp + ": à corriger"
	case kind == store.SourceShrunk:
		return "Le programme de " + name + " a perdu plus de la moitié de ses sorties" + nnbsp + ": à vérifier"
	case kind == store.SourceEventPages:
		return "Les pages des sorties de " + name + " n'ont plus de date" + nnbsp + ": à corriger"
	}
	return name + nnbsp + ": en échec (" + kind + ") depuis le " + day
}
