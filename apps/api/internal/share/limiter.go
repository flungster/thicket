package share

// Share-password unlock rate limit (specs/api.md §1.5): 5/min per IP per
// share, in memory, like the login limiter.

import (
	"time"

	"github.com/flungster/thicket/apps/api/internal/ratelimit"
)

// unlockPerMinute is the API§1.5 limit.
const unlockPerMinute = 5

// UnlockLimiter applies the share-unlock limit, keyed by IP and share.
// Idle keys are dropped by the limiter itself (internal/ratelimit).
type UnlockLimiter struct {
	inner *ratelimit.Limiter
}

// NewUnlockLimiter builds the in-memory unlock limiter.
func NewUnlockLimiter() *UnlockLimiter {
	return &UnlockLimiter{inner: ratelimit.New(unlockPerMinute, time.Minute)}
}

// Allow reports whether this unlock attempt may proceed.
func (l *UnlockLimiter) Allow(ip, shareID string) bool {
	return l.inner.Allow(ip + "|" + shareID)
}
