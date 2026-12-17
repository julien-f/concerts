package web

import (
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
