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
	failures map[int64][]time.Time // attempts failed or in flight, within the window as of the last one seen
	closed   map[int64]time.Time   // until when; deleted once seen ended
}

const (
	codeFailures = 20
	codeWindow   = 10 * time.Minute
)

func newCodeLimiter() *codeLimiter {
	return &codeLimiter{failures: map[int64][]time.Time{}, closed: map[int64]time.Time{}}
}

// reserve takes one attempt in group at now, counted as a failure until release gives it back: false while code
// entry is closed or codeFailures attempts, failed or in flight, are within codeWindow. Reserving before the lookup
// keeps concurrent guesses from all passing a check made before any of them failed.
func (l *codeLimiter) reserve(group int64, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if until, ok := l.closed[group]; ok {
		if now.Before(until) {
			return false
		}
		delete(l.closed, group)
	}
	keep := slices.DeleteFunc(l.failures[group], func(t time.Time) bool { return now.Sub(t) >= codeWindow })
	if len(keep) >= codeFailures {
		l.failures[group] = keep
		return false
	}
	l.failures[group] = append(keep, now)
	return true
}

// release gives back the attempt reserved in group at at: its code worked.
func (l *codeLimiter) release(group int64, at time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	f := l.failures[group]
	if i := slices.Index(f, at); i >= 0 {
		l.failures[group] = slices.Delete(f, i, i+1)
	}
}

// fail confirms a reserved attempt as failed at now, closing code entry for codeWindow once codeFailures are within
// codeWindow.
func (l *codeLimiter) fail(group int64, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	keep := slices.DeleteFunc(l.failures[group], func(t time.Time) bool { return now.Sub(t) >= codeWindow })
	if len(keep) >= codeFailures {
		l.closed[group] = now.Add(codeWindow)
		delete(l.failures, group)
		return
	}
	l.failures[group] = keep
}
