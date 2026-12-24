package auth

import (
	"strings"
	"time"

	"github.com/flungster/thicket/apps/api/internal/ratelimit"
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
// anyone out of signup or password change (R5-F10).
type LoginLimiter struct {
	ip       map[string]*ratelimit.Limiter
	accounts map[string]*ratelimit.Limiter
}

// opLogin/opSignup/opPassword namespace the buckets of the three
// API§1.5 operations.
const (
	opLogin    = "login"
	opSignup   = "signup"
	opPassword = "password"
)

// NewLoginLimiter builds an in-memory login rate limiter, with the IP and
// account buckets of all three operations ready.
func NewLoginLimiter() *LoginLimiter {
	l := &LoginLimiter{
		ip:       map[string]*ratelimit.Limiter{},
		accounts: map[string]*ratelimit.Limiter{},
	}
	for _, op := range []string{opLogin, opSignup, opPassword} {
		l.ip[op] = ratelimit.New(loginPerIP, time.Minute)
		l.accounts[op] = ratelimit.New(loginPerAccount, time.Hour)
	}
	return l
}

// AllowLogin reports whether this login attempt may proceed: both the IP
// (5/min) and the account identifier (10/hour) must be under their limit.
// An empty identifier (unknown account) is only limited by IP.
func (l *LoginLimiter) AllowLogin(ip, identifier string) bool {
	return l.allow(opLogin, ip, identifier)
}

// AllowSignup reports whether this signup attempt may proceed, in its own
// buckets (API§1.5): failed logins cannot lock a signup out, and vice
// versa.
func (l *LoginLimiter) AllowSignup(ip, identifier string) bool {
	return l.allow(opSignup, ip, identifier)
}

// AllowPasswordChange reports whether this password-change attempt may
// proceed, in its own buckets (API§1.5).
func (l *LoginLimiter) AllowPasswordChange(ip, identifier string) bool {
	return l.allow(opPassword, ip, identifier)
}

// allow checks one operation's IP and account buckets; op namespaces the
// keys so the operations never share a bucket.
func (l *LoginLimiter) allow(op, ip, identifier string) bool {
	if !l.ip[op].Allow(ip) {
		return false
	}
	if identifier == "" {
		return true
	}
	return l.accounts[op].Allow(strings.ToLower(identifier))
}

// setNow overrides the limiters' clocks; tests only.
func (l *LoginLimiter) setNow(now func() time.Time) {
	for _, m := range []map[string]*ratelimit.Limiter{l.ip, l.accounts} {
		for _, lim := range m {
			lim.SetNow(now)
		}
	}
}
