package presence

// Unit tests for expiry (plan M3-T08 done-when): a heartbeat counts for the
// TTL, sweeps drain expired entries, and Heartbeat prunes lazily between ticks.

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestEditorsExpire(t *testing.T) {
	s := &Store{
		pages:   map[uuid.UUID]map[uuid.UUID]entry{},
		ttl:     50 * time.Millisecond,
		cleanup: time.Hour, // manual sweeps only
		stop:    make(chan struct{}),
		done:    make(chan struct{}),
	}
	page, ann := uuid.New(), uuid.New()

	beat := s.Heartbeat(page, ann, "Ann", true)
	if len(beat) != 1 || beat[0].DisplayName != "Ann" {
		t.Fatalf("beat = %+v, want Ann", beat)
	}
	if !s.Active(page) {
		t.Fatal("page not active right after a beat")
	}

	time.Sleep(80 * time.Millisecond)
	if s.Active(page) {
		t.Fatal("page still active after the TTL passed")
	}
	if got := s.Editors(page, uuid.Nil); len(got) != 0 {
		t.Fatalf("editors after expiry = %+v, want none", got)
	}
}

func TestBeatExcludesExceptUser(t *testing.T) {
	s := newManualStore()
	page, ann, bob := uuid.New(), uuid.New(), uuid.New()

	s.Heartbeat(page, ann, "Ann", true)
	s.Heartbeat(page, bob, "Bob", false)

	got := s.Editors(page, ann)
	if len(got) != 1 || got[0].DisplayName != "Bob" {
		t.Fatalf("editors = %+v, want only Bob", got)
	}
	if len(s.Editors(page, uuid.Nil)) != 2 {
		t.Fatal("exceptUser=Nil must keep everyone")
	}
}

func TestSweepRemovesExpiredEntries(t *testing.T) {
	s := newManualStore()
	page := uuid.New()
	s.Heartbeat(page, uuid.New(), "Ann", true)
	time.Sleep(80 * time.Millisecond)

	s.sweep()
	s.mu.Lock()
	pages := len(s.pages)
	s.mu.Unlock()
	if pages != 0 {
		t.Fatalf("pages after sweep = %d, want 0", pages)
	}
}

func TestBeatPrunesLazilyBetweenTicks(t *testing.T) {
	s := newManualStore()
	page := uuid.New()
	s.Heartbeat(page, uuid.New(), "Ann", true)
	time.Sleep(80 * time.Millisecond)

	// A beat from a second user on the same page must not resurrect the
	// first: activeLocked drops stale entries from the answer.
	got := s.Heartbeat(page, uuid.New(), "Bob", false)
	if len(got) != 1 || got[0].DisplayName != "Bob" {
		t.Fatalf("beat = %+v, want only Bob (Ann expired)", got)
	}
}

func newManualStore() *Store {
	return &Store{
		pages:   map[uuid.UUID]map[uuid.UUID]entry{},
		ttl:     50 * time.Millisecond,
		cleanup: time.Hour,
		stop:    make(chan struct{}),
		done:    make(chan struct{}),
	}
}
