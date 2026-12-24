package auth

import (
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// Login rate limits from specs/api.md §1.5: 5/min per IP and 10/hour per
// account identifier, in memory.
const (
	loginPerIP      = 5  // requests per minute per IP (burst = 5)
	loginPerAccount = 10 // requests per hour per account identifier
)

// LoginLimiter applies the login/signup/password-change rate limits, keyed
// by IP and by account identifier. API§1.5 lists three limits, so each
// operation keeps its own buckets: spending the login budget cannot lock
// anyone out of signup or password change (R5-F10). Limiters idle for an
// hour are dropped so the maps do not grow without bound.
type LoginLimiter struct {
	mu       sync.Mutex
	ips      map[string]*tracked
	accounts map[string]*tracked
	now      func() time.Time
}

type tracked struct {
	limiter *rate.Limiter
	seen    time.Time
}

// NewLoginLimiter builds an in-memory login rate limiter.
func NewLoginLimiter() *LoginLimiter {
	return &LoginLimiter{
		ips:      map[string]*tracked{},
		accounts: map[string]*tracked{},
		now:      time.Now,
	}
}

const idleEvict = time.Hour

func (l *LoginLimiter) get(m map[string]*tracked, key string, burst int, every time.Duration) *rate.Limiter {
	now := l.now()
	t, ok := m[key]
	if !ok {
		t = &tracked{limiter: rate.NewLimiter(rate.Every(every), burst), seen: now}
		m[key] = t
	}
	t.seen = now
	return t.limiter
}

// AllowLogin reports whether this login attempt may proceed: both the IP
// (5/min) and the account identifier (10/hour) must be under their limit.
// An empty identifier (unknown account) is only limited by IP.
func (l *LoginLimiter) AllowLogin(ip, identifier string) bool {
	return l.allow("login", ip, identifier)
}

// AllowSignup reports whether this signup attempt may proceed, in its own
// buckets (API§1.5): failed logins cannot lock a signup out, and vice
// versa.
func (l *LoginLimiter) AllowSignup(ip, identifier string) bool {
	return l.allow("signup", ip, identifier)
}

// AllowPasswordChange reports whether this password-change attempt may
// proceed, in its own buckets (API§1.5).
func (l *LoginLimiter) AllowPasswordChange(ip, identifier string) bool {
	return l.allow("password", ip, identifier)
}

// allow checks one operation's IP and account buckets; op namespaces the
// keys so the operations never share a bucket.
func (l *LoginLimiter) allow(op, ip, identifier string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.evictLocked()

	ipL := l.get(l.ips, op+"|"+ip, loginPerIP, time.Minute/time.Duration(loginPerIP))
	if !ipL.Allow() {
		return false
	}
	if identifier == "" {
		return true
	}
	accL := l.get(l.accounts, op+"|"+strings.ToLower(identifier), loginPerAccount, time.Hour/time.Duration(loginPerAccount))
	return accL.Allow()
}

// evictLocked drops limiters idle for over an hour; callers hold l.mu.
func (l *LoginLimiter) evictLocked() {
	cutoff := l.now().Add(-idleEvict)
	for _, m := range []map[string]*tracked{l.ips, l.accounts} {
		for k, t := range m {
			if t.seen.Before(cutoff) {
				delete(m, k)
			}
		}
	}
}
