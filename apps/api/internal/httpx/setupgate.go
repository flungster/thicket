package httpx

import (
	"net/http"
	"sync"
)

// SetupGate caches whether setup has run so authenticated endpoints can
// answer 503 SETUP_REQUIRED without a database round trip per request. The
// first check consults the database (a live user means setup is done); a
// successful POST /setup marks it done in memory.
//
// It lives in httpx because handlers across the domain packages share it and
// no domain package may import another (Q-009=B, R1-F20).
type SetupGate struct {
	mu      sync.RWMutex
	done    bool
	checked bool
	lookup  func() (bool, error) // true when setup is complete
}

// NewSetupGate builds a gate around a completeness check.
func NewSetupGate(lookup func() (bool, error)) *SetupGate {
	return &SetupGate{lookup: lookup}
}

// Done reports whether setup has run. A failing check reports false: the
// endpoints stay closed rather than open on a database error.
func (g *SetupGate) Done() bool {
	if g == nil {
		return true
	}
	g.mu.RLock()
	done, checked := g.done, g.checked
	g.mu.RUnlock()
	if checked {
		return done
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.checked {
		return g.done
	}
	complete, err := g.lookup()
	if err != nil {
		return false
	}
	g.done, g.checked = complete, true
	return g.done
}

// MarkDone records a completed setup.
func (g *SetupGate) MarkDone() {
	g.mu.Lock()
	g.done, g.checked = true, true
	g.mu.Unlock()
}

// GuardSetupErr reports ErrSetupRequired until setup has run so strict
// handlers can return it (specs/api.md §1.2).
func GuardSetupErr(g *SetupGate) error {
	if g != nil && !g.Done() {
		return ErrSetupRequired
	}
	return nil
}

// GuardSetup answers 503 SETUP_REQUIRED on authenticated endpoints until
// setup has run (specs/api.md §1.2). It reports whether the request may
// continue. Deprecated: strict handlers use GuardSetupErr.
func GuardSetup(w http.ResponseWriter, g *SetupGate) bool {
	if err := GuardSetupErr(g); err != nil {
		WriteFromError(w, err)
		return false
	}
	return true
}
