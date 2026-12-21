package auth

import (
	"net"
	"net/http"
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

// loginLimiter applies the login/signup rate limits, keyed by IP and by
// account identifier. Limiters idle for an hour are dropped so the maps do
// not grow without bound.
type loginLimiter struct {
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
func NewLoginLimiter() *loginLimiter {
	return &loginLimiter{
		ips:      map[string]*tracked{},
		accounts: map[string]*tracked{},
		now:      time.Now,
	}
}

const idleEvict = time.Hour

func (l *loginLimiter) get(m map[string]*tracked, key string, burst int, every time.Duration) *rate.Limiter {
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
func (l *loginLimiter) AllowLogin(ip, identifier string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.evictLocked()

	ipL := l.get(l.ips, ip, loginPerIP, time.Minute/time.Duration(loginPerIP))
	if !ipL.Allow() {
		return false
	}
	if identifier == "" {
		return true
	}
	accL := l.get(l.accounts, strings.ToLower(identifier), loginPerAccount, time.Hour/time.Duration(loginPerAccount))
	return accL.Allow()
}

// evictLocked drops limiters idle for over an hour; callers hold l.mu.
func (l *loginLimiter) evictLocked() {
	cutoff := l.now().Add(-idleEvict)
	for _, m := range []map[string]*tracked{l.ips, l.accounts} {
		for k, t := range m {
			if t.seen.Before(cutoff) {
				delete(m, k)
			}
		}
	}
}

// ClientIP returns the client IP as a string for limiter keys: the host
// part of RemoteAddr (which RealIP has already resolved through trusted
// proxies), or "" when absent.
func ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return host
}
