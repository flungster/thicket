package collection

import (
	"reflect"
	"strings"
	"testing"

	"github.com/flungster/thicket/apps/api/internal/ref"
)

func TestCursorRoundTrip(t *testing.T) {
	raw, err := EncodeCursor("Todo", float64(3), nil, "a0", "11111111-1111-1111-1111-111111111111")
	if err != nil {
		t.Fatal(err)
	}
	values, err := DecodeCursor(raw)
	if err != nil {
		t.Fatal(err)
	}
	want := []any{"Todo", float64(3), nil, "a0", "11111111-1111-1111-1111-111111111111"}
	if !reflect.DeepEqual(values, want) {
		t.Fatalf("cursor = %#v, want %#v", values, want)
	}
	empty, err := DecodeCursor(nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty cursor = %#v, %v", empty, err)
	}
	if _, err := DecodeCursor([]byte("not base64!!!")); err == nil {
		t.Fatal("a broken cursor must fail")
	}
}

func schemaWith(props ...Property) Schema { return Schema{Properties: props} }

func TestParseViewDefinitionValidation(t *testing.T) {
	tests := []struct {
		name     string
		raw      string
		viewType ref.ViewType
		wantErr  bool
	}{
		{"empty", "", ref.ViewTypeTable, false},
		{"plain definition", `{"columns":[{"key":"status","width":200}]}`, ref.ViewTypeTable, false},
		{"unknown field", `{"nope":1}`, ref.ViewTypeTable, true},
		{"width too small", `{"columns":[{"key":"a","width":10}]}`, ref.ViewTypeTable, true},
		{"width too large", `{"columns":[{"key":"a","width":900}]}`, ref.ViewTypeTable, true},
		{"four sort keys", `{"sort":[{"property":"a","direction":"ASC"},{"property":"b","direction":"ASC"},{"property":"c","direction":"ASC"},{"property":"d","direction":"ASC"}]}`, ref.ViewTypeTable, true},
		{"bad sort direction", `{"sort":[{"property":"a","direction":"SIDEWAYS"}]}`, ref.ViewTypeTable, true},
		{"filter nesting too deep", `{"filter":{"and":[{"and":[{"and":[{"property":"a","op":"EQ","value":1}]}]}]}}`, ref.ViewTypeTable, true},
		{"empty and", `{"filter":{"and":[]}}`, ref.ViewTypeTable, true},
		{"neither and nor or nor condition", `{"filter":{"nope":true}}`, ref.ViewTypeTable, true},
		{"board on table view", `{"board":{"columnOrder":["a"]}}`, ref.ViewTypeTable, true},
		{"board without columnOrder", `{"board":{"cardProperties":[]}}`, ref.ViewTypeBoard, true},
		{"board without groupBy", `{"board":{"columnOrder":["a"]}}`, ref.ViewTypeBoard, true},
		{"board view without board", `{}`, ref.ViewTypeBoard, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseViewDefinition([]byte(tc.raw), tc.viewType)
			if tc.wantErr && err == nil {
				t.Fatal("want an error, got none")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestParseViewDefinitionConditionLimit(t *testing.T) {
	conds := ""
	for i := 0; i < 21; i++ {
		if i > 0 {
			conds += ","
		}
		conds += `{"property":"a","op":"IS_EMPTY"}`
	}
	if _, err := ParseViewDefinition([]byte(`{"filter":{"and":[`+conds+`]}}`), ref.ViewTypeTable); err == nil {
		t.Fatal("21 conditions must be rejected")
	}
	ok := conds[:len(conds)-len(`,{"property":"a","op":"IS_EMPTY"}`)]
	if _, err := ParseViewDefinition([]byte(`{"filter":{"and":[`+ok+`]}}`), ref.ViewTypeTable); err != nil {
		t.Fatalf("20 conditions must pass: %v", err)
	}
}

func compileOne(t *testing.T, def string, schema Schema) error {
	t.Helper()
	parsed, err := ParseViewDefinition([]byte(def), ref.ViewTypeTable)
	if err != nil {
		return err
	}
	_, err = BuildRowsQuery(parsed, schema, QueryOpts{Limit: 50})
	return err
}

func TestCompileRejectsBadFilters(t *testing.T) {
	schema := schemaWith(
		Property{Key: "status", Name: "Status", Type: ref.PropertyTypeStatus,
			Options: []Option{{Value: "Todo", Color: ref.OptionColorGray}}},
		Property{Key: "estimate", Name: "Estimate", Type: ref.PropertyTypeNumber},
		Property{Key: "done", Name: "Done", Type: ref.PropertyTypeCheckbox},
	)
	tests := []struct {
		name string
		def  string
	}{
		{"unknown property", `{"filter":{"property":"nope","op":"EQ","value":"x"}}`},
		{"op not allowed for type", `{"filter":{"property":"estimate","op":"CONTAINS","value":"x"}}`},
		{"unknown op", `{"filter":{"property":"status","op":"SMASH","value":"x"}}`},
		{"EQ without value", `{"filter":{"property":"status","op":"EQ"}}`},
		{"IS_EMPTY with value", `{"filter":{"property":"status","op":"IS_EMPTY","value":"x"}}`},
		{"number compared to string", `{"filter":{"property":"estimate","op":"GT","value":"abc"}}`},
		{"checkbox compared to string", `{"filter":{"property":"done","op":"EQ","value":"yes"}}`},
		{"sort unknown property", `{"sort":[{"property":"nope","direction":"ASC"}]}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := compileOne(t, tc.def, schema); err == nil {
				t.Fatal("want a compile error, got none")
			}
		})
	}
}

func TestCompileBindsKeysAndValues(t *testing.T) {
	schema := schemaWith(Property{Key: "status", Name: "Status", Type: ref.PropertyTypeSelect})
	parsed, err := ParseViewDefinition([]byte(
		`{"filter":{"property":"status","op":"EQ","value":"Todo"},"sort":[{"property":"status","direction":"DESC"}]}`),
		ref.ViewTypeTable)
	if err != nil {
		t.Fatal(err)
	}
	q, err := BuildRowsQuery(parsed, schema, QueryOpts{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	// The value must be a parameter, never a literal (COL§4 rule 3):
	// containment carries the key inside its single JSON parameter.
	if !strings.Contains(q.SQL, "p.properties @> $2::jsonb") {
		t.Errorf("equality must be a bound containment, got: %s", q.SQL)
	}
	joined := ""
	for _, a := range q.Args {
		switch v := a.(type) {
		case string:
			joined += v
		case []byte:
			joined += string(v)
		}
	}
	if !strings.Contains(joined, `"status":"Todo"`) {
		t.Errorf("key and value must be bound as one JSON parameter: %#v", q.Args)
	}
	if !strings.Contains(q.SQL, "DESC NULLS LAST") {
		t.Errorf("sort must keep NULLS LAST with the direction: %s", q.SQL)
	}
	if !strings.Contains(q.SQL, "p.position, p.id") {
		t.Errorf("the tiebreak must always be appended: %s", q.SQL)
	}
}
