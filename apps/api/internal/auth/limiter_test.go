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
