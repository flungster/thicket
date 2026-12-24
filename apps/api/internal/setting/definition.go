// Package setting stores UI-editable settings in the settings table with
// typed getters, code-side defaults and per-key validation
// (specs/configuration.md §2).
package setting

import (
	"fmt"
	"math"
	"regexp"
	"strings"

	"github.com/flungster/thicket/apps/api/internal/ref"
)

// Secret keys (configuration.md §2): generated on first start, never listed.
const (
	SecretSessionPepper = "secret.session_pepper"
)

// Key names other packages read or write by name, so the string lives in
// exactly one place (R5-F02). Values follow configuration.md §2.
const (
	// AuthSignupMode holds a ref_signup_mode key (configuration.md §2).
	AuthSignupMode = "auth.signup_mode"
)

// definition is the code-side default and validation for one key.
type definition struct {
	def      any             // JSON value returned when no row exists
	validate func(any) error // Set-time validation; nil = any JSON value
}

var timePattern = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

// definitions covers every key in configuration.md §2.
var definitions = map[string]definition{
	"workspace.name": {
		def: "Thicket",
		validate: func(v any) error {
			s, ok := v.(string)
			if !ok {
				return errType("workspace.name", "string")
			}
			if n := len([]rune(s)); n < 1 || n > 100 {
				return fmt.Errorf("workspace.name must be 1-100 characters, got %d", n)
			}
			return nil
		},
	},
	AuthSignupMode: {
		def: string(ref.SignupModeInviteOnly),
		validate: func(v any) error {
			s, ok := v.(string)
			if !ok {
				return errType(AuthSignupMode, "string")
			}
			for _, k := range ref.AllSignupMode() {
				if string(k) == s {
					return nil
				}
			}
			return fmt.Errorf("%s %q is not a ref_signup_mode key", AuthSignupMode, s)
		},
	},
	"auth.session_days":                 intRange("auth.session_days", 1, 365, 30),
	"retention.trash_days":              intRange("retention.trash_days", 0, 3650, 30),
	"retention.revisions_days":          intRange("retention.revisions_days", 0, 3650, 0),
	"retention.sessions_days":           intRange("retention.sessions_days", 1, 365, 30),
	"retention.jobs_days":               intRange("retention.jobs_days", 1, 365, 14),
	"retention.page_views_days":         intRange("retention.page_views_days", 1, 3650, 90),
	"retention.deleted_records_days":    intRange("retention.deleted_records_days", 0, 3650, 90),
	"retention.purge_time":              timeOfDay("retention.purge_time", "03:30"),
	"backup.enabled":                    boolDef("backup.enabled", true),
	"backup.time":                       timeOfDay("backup.time", "03:00"),
	"backup.keep":                       intRange("backup.keep", 1, 365, 7),
	"export.scheduled_markdown_enabled": boolDef("export.scheduled_markdown_enabled", false),
	"export.scheduled_markdown_time":    timeOfDay("export.scheduled_markdown_time", "04:00"),
	"export.scheduled_markdown_keep":    intRange("export.scheduled_markdown_keep", 1, 30, 3),
	"updates.check_enabled":             boolDef("updates.check_enabled", true),
}

func intRange(key string, min, max int, def int) definition {
	return definition{
		def: def,
		validate: func(v any) error {
			n, ok := v.(float64)
			if !ok || n != math.Trunc(n) {
				return errType(key, "integer")
			}
			if n < float64(min) || n > float64(max) {
				return fmt.Errorf("%s must be %d-%d, got %d", key, min, max, int(n))
			}
			return nil
		},
	}
}

func boolDef(key string, def bool) definition {
	return definition{
		def: def,
		validate: func(v any) error {
			if _, ok := v.(bool); !ok {
				return errType(key, "boolean")
			}
			return nil
		},
	}
}

func timeOfDay(key, def string) definition {
	return definition{
		def: def,
		validate: func(v any) error {
			s, ok := v.(string)
			if !ok {
				return errType(key, "string")
			}
			if !timePattern.MatchString(s) {
				return fmt.Errorf("%s must be HH:MM (24 h), got %q", key, s)
			}
			return nil
		},
	}
}

func errType(key, want string) error {
	return fmt.Errorf("%s must be a JSON %s", key, want)
}

// Validate reports whether v is acceptable for key. Unknown keys are errors.
func Validate(key string, v any) error {
	d, ok := definitions[key]
	if !ok {
		if strings.HasPrefix(key, "secret.") {
			return nil // secrets are written by the server, not validated here
		}
		return fmt.Errorf("unknown setting %q", key)
	}
	return d.validate(v)
}

// Default returns the code-side default for key (configuration.md §2).
func Default(key string) (any, bool) {
	d, ok := definitions[key]
	if !ok {
		return nil, false
	}
	return d.def, true
}
