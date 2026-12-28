// Package validation carries per-field input errors from the domain
// services to the handlers, which answer 400 VALIDATION_FAILED with
// details.fields (specs/api.md §1.2). Services validate; handlers only map
// (standards §5 "thin handlers").
package validation

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// UsernamePattern mirrors the users.username CHECK (specs/database.md §2.1).
var UsernamePattern = regexp.MustCompile(`^[a-zA-Z0-9_.\-]{2,40}$`)

// Errors maps a request field to the reason it is invalid.
type Errors map[string]string

// Error lists the fields in a stable order.
func (e Errors) Error() string {
	keys := slices.Sorted(maps.Keys(e))
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+": "+e[k])
	}
	return "validation failed: " + strings.Join(parts, "; ")
}

// Err returns e as an error, or nil when no field failed.
func (e Errors) Err() error {
	if len(e) == 0 {
		return nil
	}
	return e
}

// Length records field when value is not between lo and hi characters.
// Lengths are counted in runes to match the char_length CHECKs in the
// schema.
func (e Errors) Length(field, value string, lo, hi int) {
	n := utf8.RuneCountInString(value)
	if n >= lo && n <= hi {
		return
	}
	if lo == 0 {
		e[field] = fmt.Sprintf("must be at most %d characters", hi)
		return
	}
	e[field] = fmt.Sprintf("must be %d-%d characters", lo, hi)
}
