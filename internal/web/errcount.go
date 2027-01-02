package web

import (
	"crypto/sha256"
	"strconv"
	"sync"
	"time"
)

// errCount counts the server's own errors (fail's 500s) since the process started, for /status: in
// memory, since the database may be what fails.
type errCount struct {
	started time.Time
	mu      sync.Mutex
	n       int
	last    time.Time
	route   string // the last one's route pattern, never its path: no secret
}

func (c *errCount) add(at time.Time, route string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n++
	c.last, c.route = at, route
}

// String is the errors as /status says them: « Aucune erreur depuis le démarrage du 16/12 à 21 h 04. »
func (c *errCount) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	since := " depuis le démarrage du " + dayTimeBare(c.started)
	if c.n == 0 {
		return "Aucune erreur" + since + "."
	}
	n := "1 erreur"
	if c.n > 1 {
		n = strconv.Itoa(c.n) + " erreurs"
	}
	return n + since + ", la dernière " + dayTime(c.last) + " (" + c.route + ")\u202f: scripts/admin logs"
}

// browserErrors remembers the last server error each browser met, attached to the message it then sends
// (feedback.go): in memory, since the database may be what failed.
type browserErrors struct {
	mu   sync.Mutex
	last map[[sha256.Size]byte]routeError // by the account cookie's hash
}

// routeError is a 500 on route, a pattern (never its path: no secret).
type routeError struct {
	at    time.Time
	route string
}

const (
	maxBrowserErrors = 100 // the oldest makes room
	browserErrorTTL  = time.Hour
)

func (e *browserErrors) add(cookie string, x routeError) {
	e.mu.Lock()
	defer e.mu.Unlock()
	k := sha256.Sum256([]byte(cookie))
	if _, ok := e.last[k]; !ok && len(e.last) >= maxBrowserErrors {
		oldest := k
		for other, o := range e.last {
			if oldest == k || o.at.Before(e.last[oldest].at) {
				oldest = other
			}
		}
		delete(e.last, oldest)
	}
	e.last[k] = x
}

// get returns the browser's last error if it is at most browserErrorTTL old at now.
func (e *browserErrors) get(cookie string, now time.Time) (routeError, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	x, ok := e.last[sha256.Sum256([]byte(cookie))]
	return x, ok && now.Sub(x.at) <= browserErrorTTL
}
