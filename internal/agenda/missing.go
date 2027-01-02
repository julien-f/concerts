package agenda

import (
	"context"
	"errors"
	"log/slog"
	neturl "net/url"
	"slices"
	"time"

	"concerts/internal/prefill"
	"concerts/internal/store"
	"concerts/internal/validate"
)

// maxChecks is the pages of missing events read per venue and run.
const maxChecks = 5

// ids are the events' ids as stored, those the store refuses left out.
func ids(items []listed) []string {
	out := []string{}
	for _, l := range items {
		if id, ok := store.CleanSourceID(l.id); ok {
			out = append(out, id)
		}
	}
	return out
}

// keepPages keeps the date and page of the upcoming items, to read once one leaves the listing (checkMissing).
func keepPages(ctx context.Context, st *store.Store, v *Venue, items []listed, today string) error {
	var pages []store.EventPage
	for _, l := range items {
		if id, ok := store.CleanSourceID(l.id); ok && l.date >= today && l.page != "" {
			pages = append(pages, store.EventPage{SourceID: id, Date: l.date, Page: l.page})
		}
	}
	// Even past the venue's deadline: the listing was read.
	return st.PutEventPages(context.WithoutCancel(ctx), v.Key, pages)
}

// checkMissing reads the page of up to maxChecks upcoming imports whose id is not among listed, a listing read
// whole, and notes as gone those whose page is (404, 410) or gives dates, none of them the one the venue last
// gave. Any other failure, or a page off the venue's site, tells nothing. It returns the counts, and errBusy to
// leave the venue for this run.
func (f *fetcher) checkMissing(ctx context.Context, st *store.Store, v *Venue, listed []string, today string,
	now func() time.Time, log *slog.Logger,
) (missing, checked, gone int, err error) {
	if ctx.Err() != nil {
		return 0, 0, 0, nil
	}
	events, err := st.MissingEvents(ctx, v.Key, listed, today)
	if err != nil {
		return 0, 0, 0, err
	}
	missing = len(events)
	for _, e := range events {
		u, err := neturl.Parse(e.Page)
		if err != nil || !v.site(u) {
			continue
		}
		if checked == maxChecks {
			break
		}
		body, final, err := f.get(ctx, v, u, "text/html")
		if ctx.Err() != nil { // the venue's time is up: the listing still applies
			return missing, checked, gone, nil
		}
		if errors.Is(err, errBusy) {
			return missing, checked, gone, err
		}
		checked++
		left := errors.Is(err, errGone)
		switch {
		case err == nil:
			dates := prefill.EventDates(body, hostname(final), now().In(validate.Paris), e.Date)
			left = len(dates) > 0 && !slices.Contains(dates, e.Date)
		case !left:
			log.WarnContext(ctx, "missing event's page unread", "venue", v.Key, "host", hostname(u), "err", err)
		}
		n, err := st.EventChecked(context.WithoutCancel(ctx), v.Key, e, left, today)
		if err != nil {
			return missing, checked, gone, err
		}
		if n > 0 {
			gone++
		}
	}
	return missing, checked, gone, nil
}
