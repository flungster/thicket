package collection

import (
	"strconv"
	"strings"
	"testing"

	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// validDoc is the COL§2 sample document.
func validDoc() Schema {
	return Schema{Properties: []Property{
		{Key: "status", Name: "Status", Type: ref.PropertyTypeStatus, Options: []Option{
			{Value: "Todo", Color: ref.OptionColorGray},
			{Value: "Doing", Color: ref.OptionColorBlue},
			{Value: "Done", Color: ref.OptionColorGreen},
		}},
		{Key: "due", Name: "Due", Type: ref.PropertyTypeDate},
		{Key: "owner", Name: "Owner", Type: ref.PropertyTypePerson},
		{Key: "estimate", Name: "Estimate", Type: ref.PropertyTypeNumber, Format: formatInt()},
		{Key: "tags", Name: "Tags", Type: ref.PropertyTypeMultiSelect},
		{Key: "related", Name: "Related", Type: ref.PropertyTypePageLink},
	}}
}

func formatInt() *string { v := "INTEGER"; return &v }

func TestValidateSampleDocument(t *testing.T) {
	doc := validDoc()
	if err := Validate(&doc); err != nil {
		t.Fatalf("the COL§2 sample must validate: %v", err)
	}
}

func TestValidateFailures(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Schema)
		field  string
	}{
		{"too many properties", func(s *Schema) {
			for i := 0; i <= MaxProperties; i++ {
				s.Properties = append(s.Properties, Property{
					Key: "p" + strconv.Itoa(i), Name: "P" + strconv.Itoa(i), Type: ref.PropertyTypeText,
				})
			}
		}, "properties"},
		{"key not lower case", func(s *Schema) { s.Properties[0].Key = "Status" }, "properties[0].key"},
		{"key starts with digit", func(s *Schema) { s.Properties[0].Key = "9status" }, "properties[0].key"},
		{"key with space", func(s *Schema) { s.Properties[0].Key = "my key" }, "properties[0].key"},
		{"reserved key title", func(s *Schema) { s.Properties[0] = Property{Key: "title", Name: "X", Type: ref.PropertyTypeText} }, "properties[0].key"},
		{"reserved key thicket", func(s *Schema) { s.Properties[0] = Property{Key: "thicket", Name: "X", Type: ref.PropertyTypeText} }, "properties[0].key"},
		{"duplicate key", func(s *Schema) { s.Properties[1].Key = "status" }, "properties[1].key"},
		{"empty name", func(s *Schema) { s.Properties[0].Name = "" }, "properties[0].name"},
		{"long name", func(s *Schema) { s.Properties[0].Name = strings.Repeat("n", 101) }, "properties[0].name"},
		{"duplicate name case-insensitive", func(s *Schema) { s.Properties[1].Name = "STATUS" }, "properties[1].name"},
		{"reserved name Title", func(s *Schema) { s.Properties[1].Name = "Title" }, "properties[1].name"},
		{"reserved name thicket_id", func(s *Schema) { s.Properties[1].Name = "Thicket_ID" }, "properties[1].name"},
		{"unknown type", func(s *Schema) { s.Properties[0].Type = ref.PropertyType("RICH_TEXT") }, "properties[0].type"},
		{"tags must be multi-select", func(s *Schema) {
			for i := range s.Properties {
				if s.Properties[i].Key == "tags" {
					s.Properties[i].Type = ref.PropertyTypeSelect
				}
			}
		}, "properties[4].type"},
		{"options on text", func(s *Schema) {
			s.Properties = append(s.Properties, Property{Key: "note", Name: "Note", Type: ref.PropertyTypeText,
				Options: []Option{{Value: "a", Color: ref.OptionColorGray}}})
		}, "properties[6].options"},
		{"option value with comma", func(s *Schema) { s.Properties[0].Options[0].Value = "a,b" }, "properties[0].options[0].value"},
		{"empty option value", func(s *Schema) { s.Properties[0].Options[0].Value = "" }, "properties[0].options[0].value"},
		{"duplicate option value", func(s *Schema) { s.Properties[0].Options[1].Value = "Todo" }, "properties[0].options[1].value"},
		{"unknown option color", func(s *Schema) { s.Properties[0].Options[0].Color = ref.OptionColor("MAUVE") }, "properties[0].options[0].color"},
		{"tag option with whitespace", func(s *Schema) {
			s.Properties[4].Options = []Option{{Value: "two words", Color: ref.OptionColorGray}}
		}, "properties[4].options[0].value"},
		{"tag option with hash", func(s *Schema) {
			s.Properties[4].Options = []Option{{Value: "#tag", Color: ref.OptionColorGray}}
		}, "properties[4].options[0].value"},
		{"tag option too long", func(s *Schema) {
			s.Properties[4].Options = []Option{{Value: strings.Repeat("t", 65), Color: ref.OptionColorGray}}
		}, "properties[4].options[0].value"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			doc := validDoc()
			tc.mutate(&doc)
			err := Validate(&doc)
			if err == nil {
				t.Fatalf("want an error naming %q", tc.field)
			}
			var fields validation.Errors
			if !asErrors(err, &fields) {
				t.Fatalf("error is not validation.Errors: %v", err)
			}
			if _, ok := fields[tc.field]; !ok {
				t.Fatalf("fields = %v, want a problem at %q", fields, tc.field)
			}
		})
	}
}

func asErrors(err error, target *validation.Errors) bool {
	e, ok := err.(validation.Errors)
	if ok {
		*target = e
	}
	return ok
}

func TestParseSchemaRejectsUnknownFields(t *testing.T) {
	for _, raw := range []string{
		`{"properties":[],"extra":1}`,
		`{"properties":[{"key":"a","name":"A","type":"TEXT","colour":"red"}]}`,
	} {
		if _, err := ParseSchema([]byte(raw)); err == nil {
			t.Errorf("ParseSchema(%s) must reject unknown fields", raw)
		}
	}
}

func TestParseSchemaNormalisesEmptyProperties(t *testing.T) {
	doc, err := ParseSchema([]byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if doc.Properties == nil || len(doc.Properties) != 0 {
		t.Fatalf("properties = %#v, want an empty slice", doc.Properties)
	}
}

func TestEncodeIsStable(t *testing.T) {
	a, err := Encode(validDoc())
	if err != nil {
		t.Fatal(err)
	}
	b, err := Encode(validDoc())
	if err != nil {
		t.Fatal(err)
	}
	if string(a) != string(b) {
		t.Fatalf("encoding is not deterministic: %s vs %s", a, b)
	}
}
