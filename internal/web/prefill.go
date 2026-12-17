package web

import (
	"cmp"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"time"

	"concerts/internal/prefill"
	"concerts/internal/store"
	"concerts/internal/validate"
)

// fetchLimiter keeps prefill fetches cheap for the server and polite to ticketing
// sites: one in flight per group, 10 per minute per group, 2 in flight in total.
type fetchLimiter struct {
	mu       sync.Mutex
	inFlight map[int64]bool
	recent   map[int64][]time.Time // emptied entries are deleted
	total    int
}

const (
	fetchesPerMinute = 10
	fetchesInFlight  = 2
)

func newFetchLimiter() *fetchLimiter {
	return &fetchLimiter{inFlight: map[int64]bool{}, recent: map[int64][]time.Time{}}
}

// acquire reserves a fetch for group at now; call release when done.
func (l *fetchLimiter) acquire(group int64, now time.Time) (release func(), ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	keep := slices.DeleteFunc(l.recent[group], func(t time.Time) bool { return now.Sub(t) >= time.Minute })
	if len(keep) == 0 {
		delete(l.recent, group)
	} else {
		l.recent[group] = keep
	}
	if l.inFlight[group] || len(keep) >= fetchesPerMinute || l.total >= fetchesInFlight {
		return nil, false
	}
	l.inFlight[group], l.recent[group] = true, append(keep, now)
	l.total++
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		delete(l.inFlight, group)
		l.total--
	}, true
}

// Shotgun and HelloAsso are never read (prefill.Unreadable): pasted, the member can try the venue's page;
// on « Relire la billetterie » there is no link to paste.
const (
	unreadablePaste   = "Cette billetterie ne laisse pas lire ses pages : essaie la page de la sortie sur le site de la salle, ou remplis à la main."
	unreadableRefresh = "Cette billetterie ne laisse pas lire ses pages : complète à la main."
	// A resale link (Reelax, once sold out) is never read either: nothing about the concert there.
	resaleLink = "Reelax ne laisse rien lire : complète à la main."
)

// prefill reads the ticketing page u. It returns the concert found (only values the form
// itself accepts), whether the page told if it is sold out (c.SoldOut), and when nothing was
// found, why and whether the link itself is wrong.
func (s *server) prefill(r *http.Request, gr *groupRequest, u string) (c store.Concert, soldOutKnown bool, problem string, badLink bool) {
	if _, errs := parseConcert(url.Values{"ticket_url": {u}}); errs["ticket_url"] != "" {
		return store.Concert{}, false, errs["ticket_url"], true
	}
	c.TicketURL = u
	switch { // before the limiter: no read, no slot
	case prefill.Unreadable(u):
		return c, false, unreadablePaste, false
	case prefill.Resale(u):
		return c, false, resaleLink, false
	}
	release, ok := s.fetches.acquire(gr.Group.ID, s.now())
	if !ok {
		return c, false, "Trop de lectures en cours : réessaie dans une minute, ou remplis à la main.", false
	}
	defer release()
	res, hopErr, err := prefill.Fetch(r.Context(), s.fetch, u, s.now().In(validate.Paris))
	if hopErr != nil { // host only, as err, see prefill.Fetch
		s.log.InfoContext(r.Context(), "prefill hop failed", "err", hopErr)
	}
	switch { // redirected there
	case errors.Is(err, prefill.ErrUnreadable):
		return c, false, unreadablePaste, false
	case errors.Is(err, prefill.ErrResale):
		return c, false, resaleLink, false
	}
	if err != nil {
		s.log.InfoContext(r.Context(), "prefill failed", "err", err)
		return c, false, "Impossible de lire cette page : essaie le lien de la salle ou de l'organisateur, ou remplis à la main.", false
	}
	if prefill.KeptUnread(res.TicketURL) { // the pasted page stays the link, so « Relire la billetterie » can read it again
		res.TicketURL = ""
	}
	// The page is untrusted input: the sync's rule, then the link pasted if the page's is refused.
	c = validate.Lenient(store.Concert{Artist: res.Artist, Date: res.Date, Time: res.Time, Venue: res.Venue,
		Address: res.Address, TicketURL: cmp.Or(res.TicketURL, u), OnSaleDate: res.OnSaleDate, Price: res.Price,
		Genre: res.Genre, Description: res.Description})
	c.TicketURL = cmp.Or(c.TicketURL, u) // checked above
	c.Genre = compiledGenre(c.Genre)
	c.Listen = validate.AssignListen(c.Artist, res.Listen)
	found := c
	found.TicketURL = "" // a link alone is no concert found
	if found == (store.Concert{}) {
		return c, false, "Rien trouvé sur cette page : remplis à la main.", false
	}
	if res.SoldOut != nil {
		c.SoldOut = *res.SoldOut
	}
	return c, res.SoldOut != nil, "", false
}
