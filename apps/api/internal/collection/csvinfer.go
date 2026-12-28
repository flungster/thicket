package collection

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/flungster/thicket/apps/api/internal/ref"
)

// numberIntegerFormat is the NUMBER format hint for all-integer columns.
var numberIntegerFormat = "INTEGER"

// csvDateFormats are the two date shapes an import accepts (COL§7): the ISO
// date and "Month D, YYYY". Both normalize to YYYY-MM-DD.
var csvDateFormats = []string{"2006-01-02", "January 2, 2006", "Jan 2, 2006"}

// inferColumn infers a new property from a column: its type over all its non-empty values
// (COL§7): the checkbox/number/date/URL ladder, then the select thresholds,
// then text. A column whose key is `tags` is always MULTI_SELECT; a column named
// `Status` with at most 10 distinct values is STATUS. Any value over 100
// characters forces TEXT, and a comma that is not the ", " multi-value join
// makes select and status impossible.
func inferColumn(key, header string, values []string) Property {
	col := Property{Key: key, Name: header, Type: ref.PropertyTypeText}
	if key == "tags" { // always MULTI_SELECT (COL§7); the rule follows the key, not the name.
		col.Type = ref.PropertyTypeMultiSelect
		col.Options = tagOptions(values)
		return col
	}
	if len(values) == 0 {
		return col
	}

	// Any value over 100 characters can never be an option: TEXT (COL§2).
	if slices.ContainsFunc(values, func(v string) bool { return len([]rune(v)) > 100 }) {
		return col // TEXT: options are capped at 100 characters (COL§2)
	}

	distinct := distinctValues(values)
	if allBoolish(values) { // true/false/yes/no (COL§7 rule 1)
		col.Type = ref.PropertyTypeCheckbox
		return col
	}
	if format, ok := numberFormat(values); ok { // rule 2; NaN and Inf are not numbers
		col.Type = ref.PropertyTypeNumber
		col.Format = format
		return col
	}
	if allDates(values) { // rule 3: ISO or "Month D, YYYY"
		col.Type = ref.PropertyTypeDate
		return col
	}
	if allURLs(values) { // rule 4: every value an http(s) URL
		col.Type = ref.PropertyTypeUrl
		return col
	}

	// Multi-value columns split on the export's ", " join (COL§7 rule 5):
	// count distinct parts and build options from them, never whole cells.
	if hasSeparator(values) {
		parts := distinctParts(values)
		if len(parts) <= 20 {
			col.Type = ref.PropertyTypeMultiSelect
			opts := []Option{}
			for _, p := range parts {
				if isOptionValue(p) {
					opts = append(opts, Option{Value: p, Color: ref.OptionColorGray})
				}
			}
			col.Options = opts
		}
		return col
	}

	// A bare comma (not the ", " join) is not a select or status value: TEXT.
	if slices.ContainsFunc(values, func(v string) bool { return strings.Contains(v, ",") }) {
		return col
	}

	// The named-column special cases (COL§7) sit at the select decision.
	if strings.EqualFold(header, "status") && len(distinct) <= 10 { // Status with ≤10 values
		col.Type = ref.PropertyTypeStatus
		col.Options = plainOptions(distinct)
		return col
	}
	if len(distinct) <= 20 {
		col.Type = ref.PropertyTypeSelect
		col.Options = plainOptions(distinct)
		return col
	}
	return col
}

// distinctValues lists the non-empty values in order of first appearance.
func distinctValues(values []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, v := range values {
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func plainOptions(values []string) []Option {
	out := make([]Option, 0, len(values))
	for _, v := range values {
		out = append(out, Option{Value: v, Color: ref.OptionColorGray})
	}
	return out
}

// hasSeparator reports whether any value carries the export's multi-value join ", ".
func hasSeparator(values []string) bool {
	return slices.ContainsFunc(values, func(v string) bool { return strings.Contains(v, ", ") })
}

// distinctParts splits every value on the export's ", " join and lists the
// non-empty, trimmed parts in order of first appearance (COL§7).
func distinctParts(values []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, v := range values {
		for _, part := range strings.Split(v, ", ") {
			part = strings.TrimSpace(part)
			if part == "" || seen[part] {
				continue
			}
			seen[part] = true
			out = append(out, part)
		}
	}
	return out
}

// isOptionValue reports whether a string can become an option value (COL§2):
// 1-100 characters and no comma, so it round-trips through the ", " join.
func isOptionValue(v string) bool {
	return v != "" && len([]rune(v)) <= 100 && !strings.Contains(v, ",")
}

// canBeOption reports whether a value may become an option of the column with
// property key (COL§2): for tags it must match tagOptionPattern, otherwise it
// needs to be 1-100 characters without a comma. Values that fail stay in the
// row as text and are listed invalid; they never enter the schema. The rule is
// keyed, not named: renaming a tags column does not lift it.
func canBeOption(key, v string) bool {
	if key == "tags" {
		return tagOptionPattern.MatchString(v)
	}
	return isOptionValue(v)
}

// isOptionType reports whether the column carries options (COL§2).
func isOptionType(typ ref.PropertyType) bool {
	switch typ {
	case ref.PropertyTypeSelect, ref.PropertyTypeStatus, ref.PropertyTypeMultiSelect:
		return true
	default:
		return false
	}
}

// tagOptionPattern is a valid tag name (COL§2): no whitespace, `,` or `#`,
// at most 64 characters.
var tagOptionPattern = regexp.MustCompile(`^[^ \t,#]{1,64}$`)

// tagOptions lists the valid tag names among a column's parts: every value is
// split on ", " first, and only the names that match tagOptionPattern become options (COL§2).
func tagOptions(values []string) []Option {
	out := []Option{}
	for _, part := range distinctParts(values) {
		if tagOptionPattern.MatchString(part) {
			out = append(out, Option{Value: part, Color: ref.OptionColorGray})
		}
	}
	return out
}

func allBoolish(values []string) bool {
	for _, v := range values {
		switch strings.ToLower(v) {
		case "true", "false", "yes", "no":
		default:
			return false
		}
	}
	return true
}

// parseImportNumber parses one import number (COL§7): a finite float. NaN and
// Inf parse in Go but are not numbers here, so they fail like any other text.
func parseImportNumber(v string) (float64, bool) {
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

// numberFormat reports the NUMBER format for an all-number column: INTEGER
// when every value is an integer literal, nil otherwise.
func numberFormat(values []string) (*string, bool) {
	allInt := true
	for _, v := range values {
		if _, err := strconv.ParseInt(v, 10, 64); err != nil {
			allInt = false
			if _, ok := parseImportNumber(v); !ok { // NaN and Inf are not numbers (COL§7)
				return nil, false
			}
		}
	}
	if allInt {
		return &numberIntegerFormat, true
	}
	return nil, true
}

func allDates(values []string) bool {
	for _, v := range values {
		if _, ok := parseCSVDate(v); !ok {
			return false
		}
	}
	return true
}

// parseCSVDate parses an import date and normalizes it to YYYY-MM-DD.
func parseCSVDate(v string) (string, bool) {
	for _, format := range csvDateFormats {
		if t, err := time.Parse(format, v); err == nil {
			return t.Format("2006-01-02"), true
		}
	}
	return "", false
}

func allURLs(values []string) bool {
	for _, v := range values {
		if !strings.HasPrefix(v, "http://") && !strings.HasPrefix(v, "https://") {
			return false
		}
		if _, err := time.Parse(time.RFC3339, v); err == nil {
			return false // a date, not a URL, if it parses as one
		}
	}
	return true
}
