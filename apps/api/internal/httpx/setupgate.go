package httpx

import (
	"encoding/json"
	"errors"
	"net/http"
	"sync"
)

// DecodeJSON decodes the request body into v or writes 400 VALIDATION_FAILED.
// Handlers never hand-parse JSON (specs/api.md §1.1).
func DecodeJSON(w http.ResponseWriter, r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := dec.Decode(v); err != nil {
		WriteValidationFailed(w, map[string]string{"body": "invalid JSON"})
		return errors.New("decode: " + err.Error())
	}
	return nil
}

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

// GuardSetup answers 503 SETUP_REQUIRED on authenticated endpoints until
// setup has run (specs/api.md §1.2). It reports whether the request may
// continue.
func GuardSetup(w http.ResponseWriter, g *SetupGate) bool {
	if g != nil && !g.Done() {
		WriteError(w, http.StatusServiceUnavailable, CodeSetupRequired,
			"Setup has not been completed yet.", nil)
		return false
	}
	return true
}