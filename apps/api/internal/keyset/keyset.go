// Package keyset implements the keyset pagination of specs/api.md §1.3: the
// opaque cursor (base64url "RFC3339Nano,id": sort value plus row id
// tiebreak) and the page-size defaults every list endpoint shares.
package keyset

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ErrInvalid is a malformed keyset cursor (specs/api.md §1.3); domains wrap
// it with their own sentinel so handlers keep mapping one error to 400.
var ErrInvalid = errors.New("keyset: invalid cursor")

// Encode builds the opaque pagination cursor: base64url of
// "RFC3339Nano,id", the sort value plus the row id tiebreak.
func Encode(at time.Time, id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString([]byte(at.UTC().Format(time.RFC3339Nano) + "," + id.String()))
}

// Decode parses an Encode cursor.
func Decode(s string) (time.Time, uuid.UUID, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return time.Time{}, uuid.Nil, fmt.Errorf("decode cursor %q: %w: %w", s, ErrInvalid, err)
	}
	text, idText, found := strings.Cut(string(b), ",")
	if !found {
		return time.Time{}, uuid.Nil, fmt.Errorf("decode cursor %q: %w", s, ErrInvalid)
	}
	at, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		return time.Time{}, uuid.Nil, fmt.Errorf("decode cursor %q: %w: %w", s, ErrInvalid, err)
	}
	id, err := uuid.Parse(idText)
	if err != nil {
		return time.Time{}, uuid.Nil, fmt.Errorf("decode cursor %q: %w: %w", s, ErrInvalid, err)
	}
	return at, id, nil
}

// List endpoints default to 50 rows and accept at most 200
// (specs/api.md §1.3).
const (
	DefaultLimit = 50
	MaxLimit     = 200
)

// ClampLimit normalises a requested page size: 0 or less takes the default,
// more than the maximum clamps to it (specs/api.md §1.3).
func ClampLimit(n int) int {
	switch {
	case n <= 0:
		return DefaultLimit
	case n > MaxLimit:
		return MaxLimit
	default:
		return n
	}
}

// PageWindow trims a limit+1 fetch to the page size and reports whether
// another page follows: the extra row is the cursor's next page, never a
// result.
func PageWindow[T any](rows []T, limit int) ([]T, bool) {
	if len(rows) <= limit {
		return rows, false
	}
	return rows[:limit], true
}
