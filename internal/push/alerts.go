package push

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"strconv"

	"concerts/internal/agenda"
	"concerts/internal/store"
	"concerts/internal/validate"
)

// AlertTitle titles the operator's source alerts: never a group's name, so never taken for its news.
const AlertTitle = "Concerts" + nnbsp + ": alerte"

// alertOperator sends the pending source alerts (store.PendingAlerts) to the operator's browsers
// in one message of their own, opening their oldest group, and marks them told once a browser got
// it (Sent; a rejection is retried). At night, only to browsers whose members have KindNight.
// Without an operator, or a browser of theirs, nothing is sent and the alerts wait, logged once per run.
func alertOperator(ctx context.Context, st *store.Store, s *Sender, night bool, down map[string]bool, log *slog.Logger,
) (sent, gone, failed int, err error) {
	alerts, err := st.PendingAlerts(ctx)
	if err != nil || len(alerts) == 0 {
		return 0, 0, 0, err
	}
	subs, group, err := st.OperatorSubscriptions(ctx)
	switch {
	case errors.Is(err, store.ErrNotFound):
		log.WarnContext(ctx, "source alerts pending, no operator (set-operator)", "alerts", len(alerts))
		return 0, 0, 0, nil
	case err != nil:
		return 0, 0, 0, err
	case len(subs) == 0:
		log.WarnContext(ctx, "source alerts pending, the operator has no push subscription", "alerts", len(alerts))
		return 0, 0, 0, nil
	}
	// Whole alerts up to maxBody: those left out wait for the next run, so none is marked told unsent.
	text := describeAlert(alerts[0])
	n := 1
	for ; n < len(alerts); n++ {
		next := text + ". " + describeAlert(alerts[n])
		if len(next) > maxBody {
			break
		}
		text = next
	}
	alerts = alerts[:n]
	body, err := json.Marshal(Payload{Title: AlertTitle, Body: cut(text, maxBody),
		URL: "/n/" + strconv.FormatInt(group, 10)})
	if err != nil {
		return 0, 0, 0, err
	}
	told := false
	for _, sub := range subs {
		if night && !slices.Contains(sub.Kinds, KindNight) {
			continue
		}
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
			told = true
		case Gone:
			gone++
			for _, id := range sub.IDs {
				if err := st.DeleteSubscription(ctx, id); err != nil {
					return sent, gone, failed, err
				}
			}
		case Rejected, Retry:
			// Unlike members' messages, a rejected alert stays pending: a 403 may be our own VAPID
			// fault, and the operator must hear of a broken source in the end.
			failed++
			log.WarnContext(ctx, "push failed, alert retried next run", "err", err)
		}
	}
	if told {
		for _, a := range alerts {
			if err := st.MarkTold(ctx, a); err != nil {
				return sent, gone, failed, err
			}
		}
	}
	return sent, gone, failed, nil
}

// describeAlert phrases an alert: « La Belle Électrique ne répond plus depuis le 14/12 ».
func describeAlert(a store.Alert) string {
	since := a.Since.In(validate.Paris).Format("02/01")
	if a.Key == store.SyncSource {
		if a.State == "ok" {
			return "La synchro tourne de nouveau"
		}
		return "La synchro n'a pas tourné depuis le " + since
	}
	name := agenda.Name(a.Key)
	if name == "" {
		name = a.Key
	}
	switch {
	case a.State == "ok":
		return name + nnbsp + ": rétabli"
	case a.Kind == store.SourceDown:
		return name + " ne répond plus depuis le " + since
	case a.Kind == store.SourceParser:
		return "Le programme de " + name + " a changé de forme" + nnbsp + ": à corriger"
	case a.Kind == store.SourceEventPages:
		return "Les pages des sorties de " + name + " n'ont plus de date" + nnbsp + ": à corriger"
	}
	return name + nnbsp + ": en échec (" + a.Kind + ") depuis le " + since
}
