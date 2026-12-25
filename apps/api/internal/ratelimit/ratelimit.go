// Package ratelimit is the in-memory, keyed token-bucket rate limiter the
// API domains share (specs/api.md §1.5): a fixed allowance per window per
// key, with idle keys dropped so the map does not grow without bound.
package ratelimit

import (
	"sort"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// idleEvict drops keys no request has touched for over an hour.
const idleEvict = time.Hour

// Limiter allows at most burst requests per window for each key. The zero
// value is not usable; call New.
type Limiter struct {
	mu     sync.Mutex
	keys   map[string]*tracked
	now    func() time.Time
	burst  int
	window time.Duration
}

type tracked struct {
	limiter *rate.Limiter
	seen    time.Time
}

// New returns a Limiter allowing burst requests per window per key.
func New(burst int, window time.Duration) *Limiter {
	return &Limiter{
		keys:   map[string]*tracked{},
		now:    time.Now,
		burst:  burst,
		window: window,
	}
}

// SetNow overrides the clock; tests only.
func (l *Limiter) SetNow(now func() time.Time) { l.now = now }

// Keys returns the stored keys sorted; tests only.
func (l *Limiter) Keys() []string {
	l.mu.Lock()
	defer l.mu.Unlock()

	out := make([]string, 0, len(l.keys))
	for k := range l.keys {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Allow reports whether this request for key is within the limit.
func (l *Limiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	cutoff := now.Add(-idleEvict)
	for k, t := range l.keys {
		if t.seen.Before(cutoff) {
			delete(l.keys, k)
		}
	}

	t, ok := l.keys[key]
	if !ok {
		t = &tracked{
			limiter: rate.NewLimiter(rate.Every(l.window/time.Duration(l.burst)), l.burst),
			seen:    now,
		}
		l.keys[key] = t
	}
	t.seen = now
	return t.limiter.Allow()
}
