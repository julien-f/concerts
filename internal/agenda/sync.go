package agenda

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	neturl "net/url"
	"slices"
	"strings"
	"time"

	"concerts/internal/prefill"
	"concerts/internal/store"
	"concerts/internal/validate"
)

const (
	maxEvents  = 200 // per venue and run
	maxDetails = 40  // event pages per run: the first runs after a venue is followed read more
	// venueTimeout bounds a venue's reading unless it sets its own: their sum stays under the sync unit's TimeoutStartSec (TestVenues).
	venueTimeout = 2 * time.Minute
)

// Sync imports the upcoming concerts of the followed venues into the groups following them,
// venue by venue in list order (promoters last), each read within venueTimeout, and keeps what
// each venue said once for every group (store.PutVenueEvents).
// It returns an error when a venue failed or listed no upcoming concert (its parser broke),
// after applying whatever the others gave. Logs name venue keys, hosts and group ids, never
// a URL or a concert.
func Sync(ctx context.Context, st *store.Store, client *http.Client, venues []Venue,
	now func() time.Time, sleep func(context.Context, time.Duration) error, log *slog.Logger,
) error {
	today := validate.Today(now())
	f := &fetcher{client: client, sleep: sleep, now: now, last: map[string]time.Time{}}
	var failed []string
	details := maxDetails
	for i := range venues {
		v := &venues[i]
		groups, err := st.Followers(ctx, v.Key)
		if err != nil {
			return err
		}
		if len(groups) == 0 {
			continue
		}
		vctx, cancel := context.WithTimeout(ctx, cmp.Or(v.timeout, venueTimeout))
		events, err := f.read(vctx, st, v, today, now, &details, log)
		cancel()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil && len(events) == 0 {
			err = errors.New("no upcoming concert: has the page changed?")
		}
		// Once for every group, before they apply: what « Relire la billetterie » compares an import with.
		if perr := st.PutVenueEvents(ctx, v.Key, events); perr != nil {
			err = errors.Join(err, perr)
		}
		if err != nil {
			log.ErrorContext(ctx, "venue failed", "venue", v.Key, "host", v.host(), "err", err)
			failed = append(failed, v.Key)
		}
		for _, g := range groups {
			n, err := st.ApplyImports(ctx, g, v.Key, events, today)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				log.ErrorContext(ctx, "import failed", "venue", v.Key, "group", g, "err", err)
				if !slices.Contains(failed, v.Key) {
					failed = append(failed, v.Key)
				}
				continue
			}
			log.InfoContext(ctx, "imported", "venue", v.Key, "group", g, "inserted", n.Inserted, "updated", n.Updated,
				"moved", n.Moved, "duplicate", n.Duplicate, "kept", n.Kept, "full", n.Full, "past", n.Past, "bad_id", n.BadID,
				"unfollowed", n.Unfollowed)
		}
	}
	if _, err := st.PruneEventDetails(ctx, today); err != nil {
		return err
	}
	if _, err := st.PruneVenueEvents(ctx, today); err != nil {
		return err
	}
	if len(failed) > 0 {
		return fmt.Errorf("venues failed: %s", strings.Join(failed, ", "))
	}
	return nil
}

// host names a venue in logs: its first listing's host.
func (v *Venue) host() string {
	if u, err := neturl.Parse(v.Listings[0]); err == nil {
		return hostname(u)
	}
	return "?"
}

// read returns v's upcoming events, at most maxEvents, cleaned and validated; with v.Details,
// what the listing lacks (time, price, ticket link, address, listening links) comes from the event pages, read
// once ever (store.EventDetail) within the run's budget. The events read are returned even
// with an error.
func (f *fetcher) read(ctx context.Context, st *store.Store, v *Venue, today string, now func() time.Time,
	budget *int, log *slog.Logger,
) ([]store.Event, error) {
	items, pages, err := f.listing(ctx, v, today)
	var upcoming []listed
	for _, l := range items {
		if l.date == "" || l.date >= today { // no date: counted invalid below
			upcoming = append(upcoming, l)
		}
	}
	past := len(items) - len(upcoming)
	upcoming = upcoming[:min(len(upcoming), maxEvents)]
	fetched, undated, left := 0, 0, 0
	if v.Details && !errors.Is(err, errBusy) && ctx.Err() == nil {
		var derr error
		fetched, undated, left, derr = f.details(ctx, st, v, upcoming, now, budget, log)
		err = errors.Join(err, derr)
	}
	var events []store.Event
	for _, l := range upcoming {
		if e, ok := v.event(l); ok {
			events = append(events, e)
		}
	}
	log.InfoContext(ctx, "venue read", "venue", v.Key, "host", v.host(), "pages", pages, "listed", len(items),
		"past", past, "over_cap", len(items)-past-len(upcoming), "invalid", len(upcoming)-len(events), "event_pages", fetched, "undated", undated, "event_pages_left", left)
	return events, err
}

// details fills what the listing left empty from what the events' pages gave, reading the
// pages never read (or read before they gave more than a time) while the budget and the venue's
// deadline last, events lacking a time first; it returns how many pages it read, how many had no
// date, and how many it left for a later run. A page without a date, or unread, is read again
// next run, but one gone (404, 410) is kept empty; a row read again keeps what the new read leaves out. It stops at a 429 or 503, and fails when it
// read pages and none had a date: prefill no longer reads them.
func (f *fetcher) details(ctx context.Context, st *store.Store, v *Venue, events []listed, now func() time.Time,
	budget *int, log *slog.Logger,
) (fetched, undated, left int, err error) {
	var unread [3][]*listed                 // no row and no time, no row, a row from before migration 0014 or 0018
	kept := map[*listed]store.EventDetail{} // the rows read again: what a new read leaves out stays
	for i := range events {
		l := &events[i]
		if l.date == "" {
			continue
		}
		d, err := st.EventDetail(ctx, v.Key, l.id)
		switch {
		case errors.Is(err, store.ErrSourceID):
			continue // event() refuses it too
		case errors.Is(err, store.ErrNotFound) || err == nil && d.Date != l.date:
			if l.time == "" {
				unread[0] = append(unread[0], l)
			} else {
				unread[1] = append(unread[1], l)
			}
			continue
		case err != nil:
			return fetched, undated, left, err
		}
		fill(l, d)
		if d.ReadAt.IsZero() {
			unread[2] = append(unread[2], l)
			kept[l] = d
		}
	}
	queue := slices.Concat(unread[:]...)
	for i, l := range queue {
		if *budget == 0 {
			return fetched, undated, len(queue) - i, nil
		}
		u, err := neturl.Parse(l.page)
		if err != nil {
			continue
		}
		*budget--
		body, final, err := f.get(ctx, v, u, "text/html")
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			return fetched, undated, len(queue) - i, nil // the venue's time is up: the listing still applies
		case errors.Is(err, errBusy) || ctx.Err() != nil:
			return fetched, undated, left, err
		case errors.Is(err, errGone):
			if err := st.PutEventDetail(ctx, v.Key, l.id, cmp.Or(kept[l], store.EventDetail{Date: l.date}), false); err != nil {
				return fetched, undated, left, err
			}
			continue
		case err != nil:
			log.WarnContext(ctx, "event page unread", "venue", v.Key, "host", hostname(u), "err", err)
			continue
		}
		fetched++
		res := prefill.Parse(bytes.NewReader(body), hostname(final), now().In(validate.Paris))
		if res.Date == "" {
			undated++
			log.WarnContext(ctx, "event page without date", "venue", v.Key, "host", hostname(final))
			continue
		}
		d := cmp.Or(kept[l], store.EventDetail{Date: l.date})
		if res.Date == l.date { // what was read beside another date is not this event's
			d.Time, d.Price, d.TicketURL = cmp.Or(res.Time, d.Time), cmp.Or(res.Price, d.Price), cmp.Or(res.TicketURL, d.TicketURL)
			d.Address = cmp.Or(res.Address, d.Address)
			d.Listen = cmp.Or(validate.AssignListen(l.artist, res.Listen), d.Listen)
		}
		fill(l, d)
		if err := st.PutEventDetail(ctx, v.Key, l.id, d, false); err != nil {
			return fetched, undated, left, err
		}
	}
	if fetched > 0 && undated == fetched {
		return fetched, undated, left, errors.New("no date on any event page: has the page changed?")
	}
	return fetched, undated, left, nil
}

// fill sets what the listing left empty from what its event's page gave: the listing, read
// every run, wins. An address only for another hall than the venue: the venue's own is known.
func fill(l *listed, d store.EventDetail) {
	l.time = cmp.Or(l.time, d.Time)
	l.price = cmp.Or(l.price, d.Price)
	l.ticket = cmp.Or(l.ticket, d.TicketURL)
	l.listen = cmp.Or(l.listen, d.Listen)
	if l.venue != "" {
		l.address = cmp.Or(l.address, d.Address)
	}
}
