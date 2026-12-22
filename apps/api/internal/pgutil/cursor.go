package pgutil

import (
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ErrKeyset is a malformed keyset cursor (specs/api.md §1.3); domains wrap it
// with their own sentinel so handlers keep mapping one error to 400.
var ErrKeyset = fmt.Errorf("pgutil: invalid keyset cursor")

// EncodeKeyset builds the opaque pagination cursor: base64url of
// "RFC3339Nano,id", the sort value plus the row id tiebreak.
func EncodeKeyset(at time.Time, id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString([]byte(at.UTC().Format(time.RFC3339Nano) + "," + id.String()))
}

// DecodeKeyset parses an EncodeKeyset cursor.
func DecodeKeyset(s string) (time.Time, uuid.UUID, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return time.Time{}, uuid.Nil, fmt.Errorf("decode cursor %q: %w: %w", s, ErrKeyset, err)
	}
	text, idText, found := strings.Cut(string(b), ",")
	if !found {
		return time.Time{}, uuid.Nil, fmt.Errorf("decode cursor %q: %w", s, ErrKeyset)
	}
	at, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		return time.Time{}, uuid.Nil, fmt.Errorf("decode cursor %q: %w: %w", s, ErrKeyset, err)
	}
	id, err := uuid.Parse(idText)
	if err != nil {
		return time.Time{}, uuid.Nil, fmt.Errorf("decode cursor %q: %w: %w", s, ErrKeyset, err)
	}
	return at, id, nil
}

// specs/api.md §1.3: list endpoints default to 50 rows and accept at most 200.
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
