package web

import (
	"slices"
	"sync"
	"time"
)

// codeLimiter bounds guessing of device codes, per group since no IP is kept: codeFailures failed codes (wrong,
// expired or reused) within codeWindow close code entry for that group for codeWindow. In memory: a restart reopens it.
type codeLimiter struct {
	mu       sync.Mutex
	failures map[int64][]time.Time // within the window as of the group's last failure
	closed   map[int64]time.Time   // until when; deleted once seen ended
}

const (
	codeFailures = 20
	codeWindow   = 10 * time.Minute
)

func newCodeLimiter() *codeLimiter {
	return &codeLimiter{failures: map[int64][]time.Time{}, closed: map[int64]time.Time{}}
}

// locked reports whether code entry is closed for group at now.
func (l *codeLimiter) locked(group int64, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	until, ok := l.closed[group]
	if ok && !now.Before(until) {
		delete(l.closed, group)
		return false
	}
	return ok
}

// fail records a failed code in group at now, closing code entry on the codeFailures-th within codeWindow.
func (l *codeLimiter) fail(group int64, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	keep := slices.DeleteFunc(l.failures[group], func(t time.Time) bool { return now.Sub(t) >= codeWindow })
	if keep = append(keep, now); len(keep) >= codeFailures {
		l.closed[group] = now.Add(codeWindow)
		delete(l.failures, group)
		return
	}
	l.failures[group] = keep
}
