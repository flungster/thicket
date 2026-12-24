package share

// Share-password unlock rate limit (specs/api.md §1.5): 5/min per IP per
// share, in memory, like the login limiter.

import (
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// unlockPerMinute is the API§1.5 limit.
const unlockPerMinute = 5

// UnlockLimiter applies the share-unlock limit, keyed by IP and share.
// Limiters idle for an hour are dropped so the map does not grow without
// bound; now is injectable for tests.
type UnlockLimiter struct {
	mu   sync.Mutex
	keys map[string]*tracked
	now  func() time.Time
}

type tracked struct {
	limiter *rate.Limiter
	seen    time.Time
}

// NewUnlockLimiter builds the in-memory unlock limiter.
func NewUnlockLimiter() *UnlockLimiter {
	return &UnlockLimiter{keys: map[string]*tracked{}, now: time.Now}
}

const unlockIdleEvict = time.Hour

// Allow reports whether this unlock attempt may proceed.
func (l *UnlockLimiter) Allow(ip, shareID string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	cutoff := now.Add(-unlockIdleEvict)
	for k, t := range l.keys {
		if t.seen.Before(cutoff) {
			delete(l.keys, k)
		}
	}
	key := ip + "|" + shareID
	t, ok := l.keys[key]
	if !ok {
		t = &tracked{limiter: rate.NewLimiter(rate.Every(time.Minute/time.Duration(unlockPerMinute)), unlockPerMinute), seen: now}
		l.keys[key] = t
	}
	t.seen = now
	return t.limiter.Allow()
}
