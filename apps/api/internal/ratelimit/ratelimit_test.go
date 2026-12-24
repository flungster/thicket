package ratelimit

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

func newTestLimiter(burst int, window time.Duration) (*Limiter, *fixedClock) {
	clock := &fixedClock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	l := New(burst, window)
	l.SetNow(clock.Now)
	return l, clock
}

func TestAllowsBurstThenLimits(t *testing.T) {
	l, _ := newTestLimiter(5, time.Minute)
	for i := 0; i < 5; i++ {
		if !l.Allow("k") {
			t.Fatalf("request %d should be allowed", i+1)
		}
	}
	if l.Allow("k") {
		t.Error("6th request should be limited")
	}
}

func TestKeysAreIndependent(t *testing.T) {
	l, _ := newTestLimiter(5, time.Minute)
	for i := 0; i < 5; i++ {
		l.Allow("a")
	}
	if !l.Allow("b") {
		t.Error("a different key should not spend a's budget")
	}
}

func TestEvictsIdleKeys(t *testing.T) {
	l, clock := newTestLimiter(5, time.Minute)
	l.Allow("old")
	clock.Advance(2 * time.Hour)
	l.Allow("new") // triggers eviction
	l.mu.Lock()
	kept := len(l.keys)
	l.mu.Unlock()
	if kept != 1 {
		t.Errorf("keys after eviction = %d, want 1", kept)
	}
}
