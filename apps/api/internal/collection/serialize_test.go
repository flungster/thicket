package collection

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

// compactJSON normalizes the fixtures to the compact shape jsonb stores, so
// the byte-identity check is about content, not source formatting.
func compactJSON(t *testing.T, raw string) string {
	t.Helper()
	var buf bytes.Buffer
	if err := json.Compact(&buf, []byte(raw)); err != nil {
		t.Fatalf("fixture is not valid JSON: %v", err)
	}
	return buf.String()
}

// serialize_test.go — the `thicket.collection` node round-trips (M5-T09):
// serialize → parse must yield byte-identical schema and view JSON, and the
// node must survive a real YAML document (the shape the exporter writes and
// the importer reads).

// fixtures cover the COL§2/§3 example shapes plus the awkward edges: empty
// options, null rowOrder, unicode, values that look like other YAML scalars.
var serializeFixtures = []struct {
	name   string
	schema string
	views  []ExportedView
}{
	{
		name:   "spec example",
		schema: `{"properties": [{"key": "status", "name": "Status", "type": "STATUS", "options": [{"value": "Todo", "color": "GRAY"}, {"value": "Doing", "color": "BLUE"}, {"value": "Done", "color": "GREEN"}]}, {"key": "due", "name": "Due", "type": "DATE"}, {"key": "estimate", "name": "Estimate", "type": "NUMBER", "format": "INTEGER"}]}`,
		views: []ExportedView{{
			ID:         "0198a1b2-3c4d-7e5f-6a7b-8c9d0e1f2a3b",
			Name:       "Table",
			Type:       "TABLE",
			Definition: json.RawMessage(`{"columns": [{"key": "title", "width": 280}, {"key": "status", "width": 140}, {"key": "due"}], "filter": {"and": [{"property": "status", "op": "NEQ", "value": "Done"}, {"or": [{"property": "estimate", "op": "GT", "value": 1.5}]}]}, "sort": [{"property": "due", "direction": "ASC"}, {"property": "title", "direction": "DESC"}], "groupBy": "status", "rowOrder": null}`),
		}},
	},
	{
		name:   "minimal collection",
		schema: `{"properties": []}`,
		views: []ExportedView{
			{ID: "0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e", Name: "Default", Type: "TABLE", Definition: json.RawMessage(`{}`)},
			{ID: "0198a1b2-3c4d-7e5f-6a7b-8c9d0e1f2a3c", Name: "Board", Type: "BOARD", Definition: json.RawMessage(`{"groupBy": "priority", "board": {"cardProperties": [], "columnOrder": ["Todo"], "hideEmptyGroups": false}}`)},
		},
	},
	{
		name:   "awkward scalars and unicode",
		schema: `{"properties": [{"key": "flag", "name": "Ünicode ✱", "type": "CHECKBOX"}, {"key": "note", "name": "Note", "type": "TEXT"}]}`,
		views: []ExportedView{{
			ID:         "0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d5f",
			Name:       "Ünicode ✱",
			Type:       "TABLE",
			Definition: json.RawMessage(`{"columns": [], "filter": {"property": "note", "op": "EQ", "value": "true"}, "sort": [], "groupBy": null, "rowOrder": null}`),
		}},
	},
	{
		name:   "number shapes",
		schema: `{"properties": [{"key": "n", "name": "N", "type": "NUMBER"}]}`,
		views: []ExportedView{{
			ID:         "0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d60",
			Name:       "Nums",
			Type:       "TABLE",
			Definition: json.RawMessage(`{"columns": [{"key": "n"}], "filter": {"property": "n", "op": "LTE", "value": 1e3}, "rowOrder": null}`),
		}},
	},
}

func TestCollectionRoundTrip(t *testing.T) {
	for _, f := range serializeFixtures {
		t.Run(f.name, func(t *testing.T) {
			node, err := MarshalCollection(json.RawMessage(f.schema), f.views)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			gotSchema, gotViews, err := ParseCollection(node)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			want := compactJSON(t, f.schema)
			if string(gotSchema) != want {
				t.Errorf("schema not byte-identical:\n got: %s\nwant: %s", gotSchema, want)
			}
			if len(gotViews) != len(f.views) {
				t.Fatalf("views: got %d want %d", len(gotViews), len(f.views))
			}
			for i, want := range f.views {
				got := gotViews[i]
				if got.ID != want.ID || got.Name != want.Name || got.Type != want.Type {
					t.Errorf("views[%d] fields: got %+v want %+v", i, got, want)
				}
				wantDef := compactJSON(t, string(want.Definition))
				if string(got.Definition) != wantDef {
					t.Errorf("views[%d] definition not byte-identical:\n got: %s\nwant: %s",
						i, got.Definition, wantDef)
				}
			}
		})
	}
}

// TestCollectionSurvivesYAMLDocument puts the node inside a real front-matter
// document — the exporter writes it under thicket.collection, the importer
// parses a file — and checks the round trip still holds.
func TestCollectionSurvivesYAMLDocument(t *testing.T) {
	f := serializeFixtures[0]
	node, err := MarshalCollection(json.RawMessage(f.schema), f.views)
	if err != nil {
		t.Fatal(err)
	}
	root := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
		keyScalar("thicket"),
		{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
			keyScalar("collection"), node,
		}},
	}}
	text, err := yaml.Marshal(root)
	if err != nil {
		t.Fatal(err)
	}

	var parsed yaml.Node
	if err := yaml.Unmarshal(text, &parsed); err != nil {
		t.Fatalf("unmarshal document:\n%s\n%v", text, err)
	}
	// Reach thicket.collection the way the importer does.
	collection := parsed.Content[0].Content[1].Content[1]
	gotSchema, gotViews, err := ParseCollection(collection)
	if err != nil {
		t.Fatalf("parse collection:\n%s\n%v", text, err)
	}
	wantSchema := compactJSON(t, f.schema)
	if string(gotSchema) != wantSchema {
		t.Errorf("schema not byte-identical through a document:\n got: %s\nwant: %s", gotSchema, wantSchema)
	}
	wantDef := compactJSON(t, string(f.views[0].Definition))
	if len(gotViews) != 1 || string(gotViews[0].Definition) != wantDef {
		t.Errorf("views not identical through a document:\n got: %+v\nwant: %+v", gotViews, f.views)
	}
}

func TestCollectionParseRejectsBadShape(t *testing.T) {
	cases := map[string]string{
		"not a mapping":  `- 1`,
		"no schema":      `views: []`,
		"views not list": "schema: {properties: []}\nviews: 3",
		"view no id":     "schema: {properties: []}\nviews:\n  - name: A\n    type: TABLE",
	}
	for name, doc := range cases {
		t.Run(name, func(t *testing.T) {
			var node yaml.Node
			if err := yaml.Unmarshal([]byte(doc), &node); err != nil {
				t.Fatal(err)
			}
			if _, _, err := ParseCollection(&node); err == nil {
				t.Error("expected an error")
			}
		})
	}
}

func TestCollectionMarshalRejectsBadInput(t *testing.T) {
	if _, err := MarshalCollection(json.RawMessage(`{bad json}`), nil); err == nil {
		t.Error("bad schema JSON accepted")
	}
	if _, err := MarshalCollection(json.RawMessage(`{}`), []ExportedView{{Name: "A"}}); err == nil {
		t.Error("view without id accepted")
	}
	if _, err := MarshalCollection(json.RawMessage(`{}`), []ExportedView{
		{ID: "x", Name: "A", Type: "TABLE", Definition: json.RawMessage(`{bad`)},
	}); err == nil {
		t.Error("bad definition JSON accepted")
	}
}

// TestCollectionYAMLIsReadable checks the output is the human-facing shape:
// plain keys, a schema mapping and a views list under it.
func TestCollectionYAMLIsReadable(t *testing.T) {
	node, err := MarshalCollection(json.RawMessage(`{"properties": []}`), serializeFixtures[1].views)
	if err != nil {
		t.Fatal(err)
	}
	text, err := yaml.Marshal(node)
	if err != nil {
		t.Fatal(err)
	}
	out := string(text)
	for _, want := range []string{"schema:", "views:", "- id:", "name:", "type:", "definition:"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

// R7-F34: the importer accepts what the API would store and refuses the rest.
// A board may keep a groupBy that no longer groups (Q-036).
func TestValidateImported(t *testing.T) {
	const schema = `{"properties":[{"key":"status","name":"Status","type":"STATUS"},{"key":"note","name":"Note","type":"TEXT"}]}`
	for name, tc := range map[string]struct {
		schema, view, viewType, def string
		ok                          bool
	}{
		"plain table":            {schema, "v", "TABLE", `{}`, true},
		"grouped table":          {schema, "v", "TABLE", `{"groupBy":"status"}`, true},
		"board":                  {schema, "v", "BOARD", `{"groupBy":"status","board":{"columnOrder":["Todo"]}}`, true},
		"board, removed groupBy": {schema, "v", "BOARD", `{"groupBy":"gone","board":{"columnOrder":["Todo"]}}`, true},
		"board, retyped groupBy": {schema, "v", "BOARD", `{"groupBy":"note","board":{"columnOrder":["Todo"]}}`, true},

		"unknown property type":  {`{"properties":[{"key":"p","name":"P","type":"NOPE"}]}`, "v", "TABLE", `{}`, false},
		"unknown view type":      {schema, "v", "NOPE", `{}`, false},
		"empty view name":        {schema, "", "TABLE", `{}`, false},
		"long view name":         {schema, strings.Repeat("v", 101), "TABLE", `{}`, false},
		"board without config":   {schema, "v", "BOARD", `{}`, false},
		"board, unknown filter":  {schema, "v", "BOARD", `{"groupBy":"status","board":{"columnOrder":["Todo"]},"filter":{"property":"gone","op":"IS_EMPTY"}}`, false},
		"operator does not fit":  {schema, "v", "TABLE", `{"filter":{"property":"status","op":"CONTAINS","value":"x"}}`, false},
		"unknown sort property":  {schema, "v", "TABLE", `{"sort":[{"property":"gone","direction":"ASC"}]}`, false},
		"table, unknown groupBy": {schema, "v", "TABLE", `{"groupBy":"gone"}`, false},
	} {
		err := ValidateImported(json.RawMessage(tc.schema), []ExportedView{
			{ID: "a", Name: tc.view, Type: tc.viewType, Definition: json.RawMessage(tc.def)},
		})
		if (err == nil) != tc.ok {
			t.Errorf("%s: err = %v, want ok %v", name, err, tc.ok)
		}
	}
}
