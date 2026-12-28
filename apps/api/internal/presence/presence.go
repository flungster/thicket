// Package presence is the in-memory, single-instance presence map
// (specs/api.md §2.7, Q-014 decision 7): who has which page open, advisory
// only, never stored, never blocking. Its only side effect is delaying
// rename propagation for pages with an active editor (plan M2-T05).
package presence

import (
	"bytes"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
)

// TTL is how long a heartbeat counts as active (API§2.7: "others active in
// last 45 s"); CleanupInterval drains expired entries. Both are fields on
// the Store so unit tests shorten them.
const (
	defaultTTL             = 45 * time.Second
	defaultCleanupInterval = time.Minute
)

// Editor is one active user, as returned by the heartbeat endpoint.
type Editor struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"displayName"`
	Editing     bool      `json:"editing"`
}

// entry is one user's presence on one page.
type entry struct {
	displayName string
	lastSeen    time.Time
	editing     bool
}

// Store is the presence map: page → user → entry. Safe for concurrent use.
type Store struct {
	mu      sync.Mutex
	pages   map[uuid.UUID]map[uuid.UUID]entry
	ttl     time.Duration
	cleanup time.Duration

	stop chan struct{}
	done chan struct{}
}

// New returns a started Store: the cleanup ticker sweeps expired entries
// every minute (plan M3-T08). Call Stop on shutdown.
func New() *Store {
	s := &Store{
		pages:   map[uuid.UUID]map[uuid.UUID]entry{},
		ttl:     defaultTTL,
		cleanup: defaultCleanupInterval,
		stop:    make(chan struct{}),
		done:    make(chan struct{}),
	}
	go s.sweepLoop()
	return s
}

// Heartbeat records one heartbeat and returns every user active on the page
// within the TTL, ordered by user ID.
func (s *Store) Heartbeat(pageID, userID uuid.UUID, displayName string, editing bool) []Editor {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	users := s.pages[pageID]
	if users == nil {
		users = map[uuid.UUID]entry{}
		s.pages[pageID] = users
	}
	users[userID] = entry{displayName: displayName, lastSeen: now, editing: editing}
	return s.activeLocked(pageID, now, uuid.Nil)
}

// Editors returns the users active on the page within the TTL, excluding
// exceptUser (uuid.Nil excludes nobody).
func (s *Store) Editors(pageID, exceptUser uuid.UUID) []Editor {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.activeLocked(pageID, time.Now(), exceptUser)
}

// Active reports whether anyone beat on the page within the TTL. The rename
// propagation job consults it per linking page (plan M2-T05 skip rule).
func (s *Store) Active(pageID uuid.UUID) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	active := s.activeLocked(pageID, time.Now(), uuid.Nil)
	return len(active) > 0
}

// activeLocked lists live entries; callers hold the mutex.
func (s *Store) activeLocked(pageID uuid.UUID, now time.Time, exceptUser uuid.UUID) []Editor {
	cutoff := now.Add(-s.ttl)
	var out []Editor
	for id, e := range s.pages[pageID] {
		if e.lastSeen.Before(cutoff) || id == exceptUser {
			continue
		}
		out = append(out, Editor{ID: id, DisplayName: e.displayName, Editing: e.editing})
	}
	slices.SortFunc(out, func(a, b Editor) int { return bytes.Compare(a.ID[:], b.ID[:]) })
	return out
}

// sweepLoop removes expired entries until Stop. Reads skip expired entries,
// so the gaps between ticks do not matter.
func (s *Store) sweepLoop() {
	defer close(s.done)
	ticker := time.NewTicker(s.cleanup)
	defer ticker.Stop()
	for {
		select {
		case <-s.stop:
			return
		case <-ticker.C:
			s.sweep()
		}
	}
}

// sweep drops users whose heartbeat expired and pages left empty.
func (s *Store) sweep() {
	s.mu.Lock()
	defer s.mu.Unlock()
	cutoff := time.Now().Add(-s.ttl)
	for pageID, users := range s.pages {
		for id, e := range users {
			if e.lastSeen.Before(cutoff) {
				delete(users, id)
			}
		}
		if len(users) == 0 {
			delete(s.pages, pageID)
		}
	}
}

// Stop halts the cleanup ticker and waits for it to exit.
func (s *Store) Stop() {
	select {
	case <-s.stop:
	default:
		close(s.stop)
	}
	<-s.done
}
