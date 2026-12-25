package collection

import (
	"encoding/csv"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// csv_test.go — the CSV export rendering (COL§7): cell values as stored,
// multi-values joined with ", ", the fixed thicket_id/Title prefix and the
// visible columns in view order.

func TestCSVValueRendersStoredValues(t *testing.T) {
	cases := []struct {
		value any
		want  string
	}{
		{nil, ""},
		{"Todo", "Todo"},
		{"has, comma", "has, comma"},
		{"=SUM(A1)", "=SUM(A1)"}, // a formula stays a formula (COL§7)
		{true, "true"},
		{false, "false"},
		{json.Number("42"), "42"},
		{float64(3), "3"},
		{float64(1.5), "1.5"},
		{[]any{"a", "b"}, "a, b"},
		{[]any{}, ""},
		{"solo", "solo"}, // a single string is not a list
	}
	for _, c := range cases {
		if got := csvValue(c.value); got != c.want {
			t.Errorf("csvValue(%#v) = %q, want %q", c.value, got, c.want)
		}
	}
}

func TestExportColumnsSkipTitleAndUnknown(t *testing.T) {
	schema := Schema{Properties: []Property{
		{Key: "status", Name: "Status", Type: ref.PropertyTypeStatus},
		{Key: "due", Name: "Due", Type: ref.PropertyTypeDate},
	}}

	// View order wins; the reserved title and gone properties drop out.
	cols := exportColumns(schema, ViewDefinition{Columns: []ViewColumn{
		{Key: "due"}, {Key: "title"}, {Key: "status"}, {Key: "gone"}, {Key: "due"},
	}})
	if len(cols) != 2 || cols[0].Header != "Due" || cols[1].Key != "status" {
		t.Errorf("columns = %+v, want [Due, status]", cols)
	}

	// No columns: every property in schema order.
	cols = exportColumns(schema, ViewDefinition{})
	if len(cols) != 2 || cols[0].Key != "status" || cols[1].Key != "due" {
		t.Errorf("default columns = %+v, want [status, due]", cols)
	}
}

func TestRenderCSVDocument(t *testing.T) {
	schema := Schema{Properties: []Property{
		{Key: "status", Name: "Status", Type: ref.PropertyTypeStatus},
		{Key: "tags", Name: "Tags", Type: ref.PropertyTypeMultiSelect},
	}}
	def := ViewDefinition{Columns: []ViewColumn{{Key: "status"}, {Key: "tags"}}}
	rowID := uuid.New()
	rows := []pageRow{{
		id:    pgutil.UUID(rowID),
		title: "Alpha, Inc.",
		properties: map[string]any{
			"status": "Todo",
			"tags":   []any{"a, b", `say "hi"`},
		},
	}}

	doc := renderCSV(schema, def, rows)

	parsed, err := csv.NewReader(strings.NewReader(string(doc))).ReadAll()
	if err != nil {
		t.Fatalf("output is not valid CSV: %v\n%s", err, doc)
	}
	if len(parsed) != 2 {
		t.Fatalf("rows = %d, want header + 1:\n%s", len(parsed), doc)
	}
	wantHeader := []string{"thicket_id", "Title", "Status", "Tags"}
	if strings.Join(parsed[0], "|") != strings.Join(wantHeader, "|") {
		t.Errorf("header = %v, want %v", parsed[0], wantHeader)
	}
	wantRow := []string{rowID.String(), "Alpha, Inc.", "Todo", "a, b, say \"hi\""}
	if strings.Join(parsed[1], "|") != strings.Join(wantRow, "|") {
		t.Errorf("row = %q, want %q", parsed[1], wantRow)
	}
}
