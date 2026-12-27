// Package validation carries per-field input errors from the domain
// services to the handlers, which answer 400 VALIDATION_FAILED with
// details.fields (specs/api.md §1.2). Services validate; handlers only map
// (standards §5 "thin handlers").
package validation

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// UsernamePattern mirrors the users.username CHECK (specs/database.md §2.1).
var UsernamePattern = regexp.MustCompile(`^[a-zA-Z0-9_.\-]{2,40}$`)

// Errors maps a request field to the reason it is invalid.
type Errors map[string]string

// Error lists the fields in a stable order.
func (e Errors) Error() string {
	keys := make([]string, 0, len(e))
	for k := range e {
		keys = append(keys, k)
	}
	sort.Strings(keys)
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

// Length records field when value is not between min and max characters.
// Lengths are counted in runes to match the char_length CHECKs in the
// schema.
func (e Errors) Length(field, value string, min, max int) {
	n := utf8.RuneCountInString(value)
	if n >= min && n <= max {
		return
	}
	if min == 0 {
		e[field] = fmt.Sprintf("must be at most %d characters", max)
		return
	}
	e[field] = fmt.Sprintf("must be %d-%d characters", min, max)
}
