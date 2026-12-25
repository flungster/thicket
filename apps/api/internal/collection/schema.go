// Schema document validation for collection schemas (specs/collections.md §2).
// The document is stored as JSON in collection_schemas.schema; this file is
// the single place that decides whether a document is a valid schema.

package collection

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// MaxProperties is the per-collection property limit (COL§2).
const MaxProperties = 64

// Schema is the validated collection schema document (COL§2).
type Schema struct {
	Properties []Property `json:"properties"`
}

// Property is one schema property. Options is non-nil only for SELECT,
// MULTI_SELECT and STATUS; Format is the NUMBER display hint (COL§2).
type Property struct {
	Key     string           `json:"key"`
	Name    string           `json:"name"`
	Type    ref.PropertyType `json:"type"`
	Options []Option         `json:"options,omitempty"`
	Format  *string          `json:"format,omitempty"`
}

// Option is one selectable value of a SELECT, MULTI_SELECT or STATUS
// property.
type Option struct {
	Value string          `json:"value"`
	Color ref.OptionColor `json:"color"`
}

// keyPattern is the COL§2 key rule: lower-case leading letter, then letters,
// digits and underscores, at most 64 characters in total.
var keyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// Reserved keys and names (COL§2): `title` and `thicket` are never keys;
// `Title` and `thicket_id` are reserved for the CSV headers (COL§7).
var (
	reservedKeys  = map[string]bool{"title": true, "thicket": true}
	reservedNames = map[string]bool{"title": true, "thicket_id": true}
)

// ParseSchema decodes and validates a schema document. Unknown fields are
// rejected so the stored JSON always round-trips (COL§2 defines the shape);
// field-level problems come back as validation.Errors.
func ParseSchema(raw []byte) (Schema, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var s Schema
	if err := dec.Decode(&s); err != nil {
		return Schema{}, fmt.Errorf("decode schema: %w", err)
	}
	if s.Properties == nil {
		s.Properties = []Property{}
	}
	if err := Validate(&s); err != nil {
		return Schema{}, err
	}
	return s, nil
}

// Encode renders the schema for storage; the field order is fixed by the
// struct, so equal schemas encode to equal bytes.
func Encode(s Schema) ([]byte, error) {
	if s.Properties == nil {
		s.Properties = []Property{}
	}
	return json.Marshal(s)
}

// Validate applies the COL§2 rules to a decoded document. Errors are keyed
// by JSON-pointer-ish field paths for the 400 details.fields envelope.
func Validate(s *Schema) error {
	fields := validation.Errors{}
	if len(s.Properties) > MaxProperties {
		fields["properties"] = fmt.Sprintf("at most %d properties", MaxProperties)
		return fields.Err()
	}
	keys := map[string]bool{}
	names := map[string]bool{}
	for i, p := range s.Properties {
		at := fmt.Sprintf("properties[%d]", i)
		validateKey(fields, at, p, keys)
		validateName(fields, at, p, names)
		validateType(fields, at, p)
		validateOptions(fields, at, p)
	}
	return fields.Err()
}

func validateKey(fields validation.Errors, at string, p Property, keys map[string]bool) {
	field := at + ".key"
	if !keyPattern.MatchString(p.Key) || reservedKeys[p.Key] {
		fields[field] = "must match ^[a-z][a-z0-9_]{0,63}$ and not be reserved"
		return
	}
	if keys[p.Key] {
		fields[field] = "must be unique"
		return
	}
	keys[p.Key] = true
}

func validateName(fields validation.Errors, at string, p Property, names map[string]bool) {
	field := at + ".name"
	lower := strings.ToLower(p.Name)
	if reservedNames[lower] {
		fields[field] = "is reserved for CSV headers"
		return
	}
	namesErr := validation.Errors{}
	namesErr.Length(field, p.Name, 1, 100)
	if len(namesErr) > 0 {
		fields[field] = namesErr[field]
		return
	}
	if names[lower] {
		fields[field] = "must be unique, case-insensitively"
		return
	}
	names[lower] = true
}

func validateType(fields validation.Errors, at string, p Property) {
	field := at + ".type"
	if !p.Type.Valid() {
		fields[field] = "must be a known property type"
		return
	}
	// The tags column shows the page's real tags: only MULTI_SELECT, and its
	// type can never change (COL§2; the change rule lives in PutSchema).
	if p.Key == "tags" && p.Type != ref.PropertyTypeMultiSelect {
		fields[field] = "the tags property must be MULTI_SELECT"
	}
}

func validateOptions(fields validation.Errors, at string, p Property) {
	optioned := p.Type == ref.PropertyTypeSelect ||
		p.Type == ref.PropertyTypeMultiSelect ||
		p.Type == ref.PropertyTypeStatus
	if !optioned && len(p.Options) > 0 {
		fields[at+".options"] = "options are only allowed on SELECT, MULTI_SELECT and STATUS"
		return
	}
	values := map[string]bool{}
	for j, o := range p.Options {
		field := fmt.Sprintf("%s.options[%d]", at, j)
		if o.Value == "" || len([]rune(o.Value)) > 100 {
			fields[field+".value"] = "must be 1-100 characters"
		} else if strings.Contains(o.Value, ",") {
			// Commas separate values in CSV (COL§2, §7).
			fields[field+".value"] = "must not contain a comma"
		} else if values[o.Value] {
			fields[field+".value"] = "must be unique within the property"
		} else {
			values[o.Value] = true
		}
		if !o.Color.Valid() {
			fields[field+".color"] = "must be a known option color"
		}
		// Tag option values must be valid tag names (COL§2).
		if p.Key == "tags" && !validTagName(o.Value) {
			fields[field+".value"] = "tag option values must not contain whitespace, commas or #, and must be at most 64 characters"
		}
	}
}

// validTagName is the tag-name rule for tags options: no whitespace, no
// commas or #, max 64 characters (COL§2; see also specs/markdown.md §2.1).
func validTagName(v string) bool {
	if len([]rune(v)) > 64 {
		return false
	}
	for _, r := range v {
		if unicode.IsSpace(r) || r == ',' || r == '#' {
			return false
		}
	}
	return v != ""
}
