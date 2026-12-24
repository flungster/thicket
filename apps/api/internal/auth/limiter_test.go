package auth

import (
	"testing"
	"time"
)

// fixedClock lets tests advance time without waiting.
type fixedClock struct{ t time.Time }

func (c *fixedClock) Now() time.Time { return c.t }
func (c *fixedClock) Advance(d time.Duration) {
	c.t = c.t.Add(d)
}

func newTestLimiter() (*LoginLimiter, *fixedClock) {
	clock := &fixedClock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	l := NewLoginLimiter()
	l.now = clock.Now
	return l, clock
}

func TestLoginPerIP(t *testing.T) {
	l, _ := newTestLimiter()
	for i := 0; i < loginPerIP; i++ {
		if !l.AllowLogin("203.0.113.10", "ann@example.com") {
			t.Fatalf("request %d should be allowed", i+1)
		}
	}
	if l.AllowLogin("203.0.113.10", "ann@example.com") {
		t.Error("6th request from the same IP should be limited")
	}
	// A different IP is unaffected.
	if !l.AllowLogin("203.0.113.11", "ann@example.com") {
		t.Error("other IP should be allowed")
	}
}

func TestLoginPerAccount(t *testing.T) {
	l, _ := newTestLimiter()
	// Many IPs, same account: the account limit (10/hour) binds first.
	for i := 0; i < loginPerIP; i++ {
		ip := []string{"203.0.113.1", "203.0.113.2", "203.0.113.3", "203.0.113.4", "203.0.113.5"}[i%5]
		if !l.AllowLogin(ip, "ann@example.com") {
			t.Fatalf("request %d should be allowed", i+1)
		}
	}
	for i := 0; i < 5; i++ {
		if !l.AllowLogin("198.51.100.1", "ann@example.com") {
			t.Fatalf("request %d should be allowed", loginPerIP+i+1)
		}
	}
	if l.AllowLogin("198.51.100.2", "ann@example.com") {
		t.Error("11th attempt for one account should be limited")
	}
	// Identifier casing does not create a second bucket.
	if l.AllowLogin("198.51.100.3", "ANN@example.com") {
		t.Error("account identifier should be case-insensitive")
	}
}

func TestLoginEmptyIdentifier(t *testing.T) {
	l, _ := newTestLimiter()
	// Empty identifier (unknown account) is limited by IP only: more than
	// the account limit is fine while the IP limit allows.
	for i := 0; i < loginPerIP; i++ {
		if !l.AllowLogin("203.0.113.20", "") {
			t.Fatalf("request %d should be allowed", i+1)
		}
	}
}

func TestLimiterEvictsIdle(t *testing.T) {
	l, clock := newTestLimiter()
	l.AllowLogin("203.0.113.30", "old@example.com")
	clock.Advance(2 * time.Hour)
	l.AllowLogin("203.0.113.31", "new@example.com") // triggers eviction
	if len(l.ips) != 1 || len(l.accounts) != 1 {
		t.Errorf("idle entries not evicted: ips=%d accounts=%d", len(l.ips), len(l.accounts))
	}
}

// API§1.5 lists three limits — login, signup and password change — so one
// operation spending its buckets must not lock the others out for the same
// identifier or IP (R5-F10).
func TestOperationsHaveOwnBuckets(t *testing.T) {
	l, _ := newTestLimiter()
	// Spend the login account bucket (10/hour) from rotating IPs, so the
	// per-IP limit does not bind first.
	ips := []string{
		"203.0.113.40", "203.0.113.41", "203.0.113.42",
		"203.0.113.43", "203.0.113.44", "203.0.113.45",
	}
	for i := 0; i < loginPerAccount; i++ {
		if !l.AllowLogin(ips[i%len(ips)], "ann@example.com") {
			t.Fatalf("login %d should be allowed", i+1)
		}
	}
	if l.AllowLogin("203.0.113.46", "ann@example.com") {
		t.Error("sanity: 11th login for one account should be limited")
	}
	// Signup and password change for the same account still work.
	if !l.AllowSignup("203.0.113.50", "ann@example.com") {
		t.Error("signup is locked out by the login account bucket")
	}
	if !l.AllowPasswordChange("203.0.113.51", "ann@example.com") {
		t.Error("password change is locked out by the login account bucket")
	}
	// The IP dimension is per operation too.
	for i := 0; i < loginPerIP; i++ {
		l.AllowLogin("203.0.113.60", "")
	}
	if l.AllowLogin("203.0.113.60", "") {
		t.Error("sanity: 6th login from one IP should be limited")
	}
	if !l.AllowSignup("203.0.113.60", "") {
		t.Error("signup is locked out by the login IP bucket")
	}
}
