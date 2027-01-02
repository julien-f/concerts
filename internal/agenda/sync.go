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
	maxEvents = 200 // per venue and run
	// maxDetails is event pages per run, a ticketing page read with one counting as another, so
	// about 20 events: the first runs after a venue is followed read more.
	maxDetails = 40
	// venueTimeout bounds a venue's reading unless it sets its own: their sum stays under the sync unit's TimeoutStartSec (TestVenues).
	venueTimeout = 2 * time.Minute
)

// What a venue's read failed on, besides a fetch (store.SourceDown): its kind of source alert.
var (
	errParser  = errors.New("has the page changed?")                            // store.SourceParser: the listing
	errUndated = errors.New("no date on any event page: has the page changed?") // store.SourceEventPages
	errShrunk  = errors.New("has the page changed, or is the season over?")     // store.SourceShrunk
)

// sourceKind is the alert kind of a read's error, "" for none; several joined: the parser's
// first, then the event pages', the listing's size, then a fetch's.
func sourceKind(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, errParser):
		return store.SourceParser
	case errors.Is(err, errUndated):
		return store.SourceEventPages
	case errors.Is(err, errShrunk):
		return store.SourceShrunk
	}
	return store.SourceDown
}

// Sync imports the upcoming concerts of the followed venues into the groups following them,
// venue by venue in list order (promoters last), each read within venueTimeout.
// It returns an error when a venue failed or listed no dated item (its parser broke),
// after applying whatever the others gave, then checks the groups' data (checkData). Each
// venue read records its outcome as a source (store.SourceResult), the venues not read lose
// theirs, and a run not cancelled marks store.SyncSource ok. Logs name
// venue keys, hosts, group and concert ids, never a URL or a concert's text.
func Sync(ctx context.Context, st *store.Store, client *http.Client, venues []Venue,
	now func() time.Time, sleep func(context.Context, time.Duration) error, log *slog.Logger,
) error {
	start := now()
	today := validate.Today(start)
	f := &fetcher{client: client, sleep: sleep, now: now, last: map[string]time.Time{}}
	var failed, read []string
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
		events, whole, pages, err := f.read(vctx, st, v, today, now, &details, log)
		cancel()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			log.ErrorContext(ctx, "venue failed", "venue", v.Key, "host", v.host(), "err", err)
			failed = append(failed, v.Key)
		}
		read = append(read, v.Key)
		if err := st.SourceResult(ctx, v.Key, sourceKind(err)); err != nil {
			return err
		}
		for _, g := range groups {
			renamed, err := 0, error(nil)
			if whole != nil {
				renamed, err = st.RenameImports(ctx, g, v.Key, events, whole, today)
			}
			var n store.ImportCounts
			if err == nil {
				n, err = st.ApplyImports(ctx, g, v.Key, events, today)
			}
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
				"unfollowed", n.Unfollowed, "noticed", n.Noticed, "cancelled", n.Cancelled, "renamed", renamed)
		}
		// After every group: ApplyImports compares an edited row's date with the one kept before.
		if err := st.PutEventPages(ctx, v.Key, pages); err != nil {
			return err
		}
	}
	if _, err := st.PruneEventDetails(ctx, today); err != nil {
		return err
	}
	checkData(ctx, st, today, log)
	if err := st.DropSources(ctx, read); err != nil {
		return err
	}
	if err := st.SourceResult(ctx, store.SyncSource, ""); err != nil {
		return err
	}
	log.InfoContext(ctx, "sync done", append(f.stats.attrs(), "took", now().Sub(start), "failed", len(failed))...)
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
// what the listing lacks (time, price, ticket link, address, listening links, description,
// on-sale date) comes from the event pages and the ticketing pages they name, read
// once ever (store.EventDetail) within the run's budget. The events read are returned even
// with an error; whole holds the ids of a listing read whole, every item's, else nil; kept is what
// to keep of its items, once imported. A listing without any dated item, past ones included, or
// whose upcoming items all fail validation, is an error: the page changed. One listing only past
// items (a venue between seasons that keeps them, as Austra Rocks) is not. The pages of imports missing
// from a listing read whole come after the event pages (checkMissing), so that none of them can cost those;
// none is read where it shrank, an error (store.ListingSize): its events are still imported.
func (f *fetcher) read(ctx context.Context, st *store.Store, v *Venue, today string, now func() time.Time,
	budget *int, log *slog.Logger,
) (events []store.Event, whole []string, kept []store.EventPage, err error) {
	start, before := now(), f.stats
	items, pages, err := f.listing(ctx, v, today)
	var upcoming []listed
	dated := false
	for _, l := range items {
		dated = dated || l.date != ""
		if l.date == "" || l.date >= today { // no date: counted invalid below
			upcoming = append(upcoming, l)
		}
	}
	past := len(items) - len(upcoming)
	upcoming = upcoming[:min(len(upcoming), maxEvents)]
	check := false
	// Past the venue's deadline too, the listing being read, but a cancelled run keeps nothing of the venue.
	if err == nil && dated && len(items)-past == len(upcoming) && !errors.Is(ctx.Err(), context.Canceled) {
		whole = ids(items)
		var was int
		var shrunk bool
		if was, shrunk, err = st.ListingSize(context.WithoutCancel(ctx), v.Key, len(upcoming), today); shrunk {
			err = fmt.Errorf("%d upcoming events, %d before: %w", len(upcoming), was, errShrunk)
		}
		check = err == nil // shrunk, the missing may be the parser's fault: no page checked
	}
	fetched, undated, left := 0, 0, 0
	if v.Details && !errors.Is(err, errBusy) && ctx.Err() == nil {
		var derr error
		fetched, undated, left, derr = f.details(ctx, st, v, upcoming, now, budget, log)
		err = errors.Join(err, derr)
	}
	var missing, checked, gone int
	if check && !errors.Is(err, errBusy) {
		var merr error
		missing, checked, gone, merr = f.checkMissing(ctx, st, v, whole, today, now, log)
		err = errors.Join(err, merr)
	}
	for _, l := range upcoming {
		if l.onSale < today { // kept from an earlier read: past, no longer news, as prefill drops it
			l.onSale = ""
		}
		if e, ok := v.event(l); ok {
			events = append(events, e)
		}
	}
	if err == nil && (!dated || len(upcoming) > 0 && len(events) == 0) {
		err = fmt.Errorf("no dated item, or no valid upcoming one: %w", errParser)
	}
	log.InfoContext(ctx, "venue read", append([]any{"venue", v.Key, "host", v.host(), "pages", pages, "listed", len(items),
		"past", past, "over_cap", len(items) - past - len(upcoming), "invalid", len(upcoming) - len(events), "event_pages", fetched,
		"undated", undated, "event_pages_left", left, "missing", missing, "checked", checked, "gone", gone, "took", now().Sub(start)}, f.stats.sub(before).attrs()...)...)
	return events, whole, eventPages(items, today), err
}

// details fills what the listing left empty from what the events' pages gave, reading the
// pages never read (or to read again: store.EventDetail) while the budget and the venue's
// deadline last, events lacking a time first; it returns how many pages it read, how many had no
// date, and how many it left for a later run. A page several events share (a tour's) is read once. A page naming its ticketing page is read with it
// (hop): one budget unit each. A page without a date, or unread, is read again next run, but one
// gone (404, 410) is kept empty; a row read again keeps what the new read leaves out. A hop cut
// short (budget, deadline, 429 or 503) keeps the page's result to read both again next run, so a
// venue busy run after run costs 2 units per such event each run; a hop failing otherwise keeps
// the page's result as read, with the event page as the link (unless the listing gave one). It stops at a 429 or 503, and
// fails when it read pages and none had a date: prefill no longer reads them.
func (f *fetcher) details(ctx context.Context, st *store.Store, v *Venue, events []listed, now func() time.Time,
	budget *int, log *slog.Logger,
) (fetched, undated, left int, err error) {
	var unread [3][]*listed                 // no row and no time, no row, a row to read again
	kept := map[*listed]store.EventDetail{} // the rows read again: what a new read leaves out stays
	listing := map[*listed]listed{}         // the rows read again, as the listing gave them: a new read fills them anew
	fromListing := map[*listed]bool{}       // the listing gave a ticket link: read every run, it stays
	for i := range events {
		l := &events[i]
		fromListing[l] = l.ticket != ""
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
		if d.ReadAt.IsZero() {
			unread[2] = append(unread[2], l)
			kept[l], listing[l] = d, *l
		}
		fill(l, d)
	}
	type eventPage struct {
		body  []byte
		final *neturl.URL
		err   error
	}
	pages := map[string]eventPage{} // read in this run, by address
	queue := slices.Concat(unread[:]...)
	for i, l := range queue {
		if *budget == 0 {
			return fetched, undated, len(queue) - i, nil
		}
		u, err := neturl.Parse(l.page)
		if err != nil {
			continue
		}
		p, again := pages[l.page]
		if !again {
			*budget--
			p.body, p.final, p.err = f.get(ctx, v, u, "text/html")
			pages[l.page] = p
		}
		body, final, err := p.body, p.final, p.err
		switch {
		case errors.Is(ctx.Err(), context.DeadlineExceeded): // not a client's timeout, which fails like any error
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
		if !again {
			fetched++
		}
		res := prefill.ParseDate(bytes.NewReader(body), hostname(final), now().In(validate.Paris), l.date)
		if res.Date == "" {
			if !again {
				undated++
			}
			log.WarnContext(ctx, "event page without date", "venue", v.Key, "host", hostname(final))
			continue
		}
		var cut error   // why the hop was cut short: both pages are read again next run
		var dead string // the ticketing link of a failed hop: the event page is the link, as in prefill.Fetch
		// Else the merge would lend another date's time, price…; a KeptUnread link is kept unread, as prefill.Fetch does.
		if res.TicketURL != "" && res.Date == l.date && !prefill.KeptUnread(res.TicketURL) {
			var hopped prefill.Result
			hopped, cut, err = f.hop(ctx, v, res, now, budget)
			switch {
			case cut != nil:
			case ctx.Err() != nil:
				return fetched, undated, left, ctx.Err()
			case err != nil:
				log.WarnContext(ctx, "ticketing page unread", "venue", v.Key, "host", hostname(final), "err", err)
				dead, res.TicketURL = res.TicketURL, ""
			case hopped.Date == l.date:
				res = hopped
			default: // the event page's result alone
				dead, res.TicketURL = res.TicketURL, ""
			}
		}
		d := cmp.Or(kept[l], store.EventDetail{Date: l.date})
		if res.Date == l.date { // what was read beside another date is not this event's
			d.Time, d.Price, d.TicketURL = cmp.Or(res.Time, d.Time), cmp.Or(res.Price, d.Price), cmp.Or(res.TicketURL, d.TicketURL)
			d.Address = cmp.Or(res.Address, d.Address)
			if v.TownOnly {
				d.Venue = cmp.Or(res.Venue, d.Venue)
			}
			d.Listen = cmp.Or(validate.AssignListen(l.artist, res.Listen), d.Listen)
			d.Description = cmp.Or(validate.FitParagraphs(res.Description, validate.MaxDescriptionRunes), d.Description)
			d.OnSaleDate = cmp.Or(res.OnSaleDate, d.OnSaleDate) // checked by event, as every field
		}
		if orig, ok := listing[l]; ok { // else the old read's values, filled above, would win
			*l = orig
		}
		if dead != "" { // kept from a read before the hop
			if d.TicketURL == dead {
				d.TicketURL = ""
			}
			if l.ticket == dead && !fromListing[l] {
				l.ticket = ""
			}
		}
		fill(l, d)
		// Kept even past the venue's deadline: the page was read.
		if err := st.PutEventDetail(context.WithoutCancel(ctx), v.Key, l.id, d, cut != nil); err != nil {
			return fetched, undated, left, err
		}
		switch {
		case errors.Is(cut, errBusy):
			return fetched, undated, left, cut
		case cut != nil:
			return fetched, undated, len(queue) - i, nil
		}
	}
	if fetched > 0 && undated == fetched {
		return fetched, undated, left, errUndated
	}
	return fetched, undated, left, nil
}

// errNoBudget cuts a hop when the run's event pages are spent.
var errNoBudget = errors.New("no budget left")

// hop reads the ticketing page an event page's result names and merges both (prefill.Hop). cut
// says why the hop was cut short, to make next run: errNoBudget, the venue's deadline or
// errBusy; err why it failed otherwise, a link off the venue's site (never requested) included.
func (f *fetcher) hop(ctx context.Context, v *Venue, res prefill.Result, now func() time.Time, budget *int,
) (hopped prefill.Result, cut, err error) {
	u, err := neturl.Parse(res.TicketURL)
	switch {
	case err != nil:
		return prefill.Result{}, nil, err
	case !v.site(u):
		return prefill.Result{}, nil, errors.New("ticketing page off the venue's site")
	case *budget == 0:
		return prefill.Result{}, errNoBudget, nil
	}
	*budget--
	body, final, err := f.get(ctx, v, u, "text/html")
	switch {
	case errors.Is(err, errBusy):
		return prefill.Result{}, err, nil
	case errors.Is(ctx.Err(), context.DeadlineExceeded): // the venue's, not a client's timeout
		return prefill.Result{}, ctx.Err(), nil
	case err != nil:
		return prefill.Result{}, nil, err
	}
	ticket := prefill.Parse(bytes.NewReader(body), hostname(final), now().In(validate.Paris))
	hopped, err = prefill.Hop(res, ticket, hostname(final))
	return hopped, nil, err
}

// fill sets what the listing left empty from what its event's page gave: the listing, read
// every run, wins (none gives an on-sale date today). An address only
// for another hall or an event elsewhere: the venue's own is Venue.Address. A hall (Venue.TownOnly)
// replaces the listing's town, then its address.
func fill(l *listed, d store.EventDetail) {
	if d.Venue != "" {
		l.venue, l.address = d.Venue, l.venue
	}
	l.time = cmp.Or(l.time, d.Time)
	l.price = cmp.Or(l.price, d.Price)
	l.ticket = cmp.Or(l.ticket, d.TicketURL)
	l.listen = cmp.Or(l.listen, d.Listen)
	l.description = cmp.Or(l.description, d.Description)
	l.onSale = cmp.Or(l.onSale, d.OnSaleDate)
	if l.venue != "" || l.elsewhere {
		l.address = cmp.Or(l.address, d.Address)
	}
}
