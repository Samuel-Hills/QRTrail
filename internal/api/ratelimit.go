package api

import (
	"net"
	"net/http"
	"sync"
	"time"
)

// failureLimiter counts failed sign-in attempts in fixed windows. It only
// counts failures, so legitimate sign-ins are never slowed down by it.
//
// The client address is the socket peer address. Forwarded headers are not
// trusted, because nothing in this release configures trusted proxies.
type failureLimiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	counts map[string]*window
}

type window struct {
	failures int
	resetAt  time.Time
}

func newFailureLimiter(max int, win time.Duration) *failureLimiter {
	return &failureLimiter{max: max, window: win, counts: make(map[string]*window)}
}

// retryAfter reports how long a key must wait, or zero if it may try now.
func (l *failureLimiter) retryAfter(key string, now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	w, ok := l.counts[key]
	if !ok || now.After(w.resetAt) {
		return 0
	}
	if w.failures >= l.max {
		return w.resetAt.Sub(now)
	}
	return 0
}

// recordFailure counts one failed attempt against key.
func (l *failureLimiter) recordFailure(key string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.counts) > 10000 {
		for k, w := range l.counts {
			if now.After(w.resetAt) {
				delete(l.counts, k)
			}
		}
	}
	w, ok := l.counts[key]
	if !ok || now.After(w.resetAt) {
		w = &window{resetAt: now.Add(l.window)}
		l.counts[key] = w
	}
	w.failures++
}

// reset forgets a key, used after a successful sign-in for that username.
func (l *failureLimiter) reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.counts, key)
}

// clientIP returns the socket peer address without any proxy headers.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

const (
	loginIPMaxFailures   = 30
	loginUserMaxFailures = 10
	loginWindow          = 15 * time.Minute
)
