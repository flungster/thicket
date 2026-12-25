//go:build integration

package collection_test

// The CSV export (specs/collections.md §7): all rows matching the view's
// filter in its order, headed thicket_id, Title, then the visible columns;
// multi-values are joined and values are written as stored.

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/flungster/thicket/apps/api/internal/collection"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// exportRuns the view's export and parses it back into records.
func exportRuns(t *testing.T, b built, viewID string) [][]string {
	t.Helper()
	id, err := uuid.Parse(viewID)
	if err != nil {
		t.Fatalf("view id: %v", err)
	}
	doc, err := b.f.svc.ExportView(b.f.ctx, b.f.actor, id)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	records, err := csv.NewReader(strings.NewReader(string(doc))).ReadAll()
	if err != nil {
		t.Fatalf("export is not valid CSV: %v\n%s", err, doc)
	}
	return records
}

func TestExportViewCSV(t *testing.T) {
	t.Parallel()
	b := build(t,
		[]collection.Property{
			statusProp,
			{Key: "tags", Name: "Tags", Type: ref.PropertyTypeMultiSelect},
			{Key: "done", Name: "Done", Type: ref.PropertyTypeCheckbox},
		},
		map[string]any{"__title": "Alpha, Inc.", "status": "Todo", "tags": []any{"a, b", `say "hi"`}, "done": true},
		map[string]any{"__title": "Beta", "status": "Doing", "tags": "solo"},
		map[string]any{"__title": "Gamma", "status": "Done"},
	)

	view, err := b.f.svc.CreateView(b.f.ctx, b.f.actor, b.pageID, collection.CreateViewInput{
		Name: "Open", Type: ref.ViewTypeTable,
		Definition: json.RawMessage(`{
			"columns": [{"key": "status"}, {"key": "tags"}, {"key": "done"}],
			"filter": {"property": "status", "op": "NEQ", "value": "Done"},
			"sort": [{"property": "status", "direction": "ASC"}]
		}`),
	})
	if err != nil {
		t.Fatalf("create view: %v", err)
	}

	records := exportRuns(t, b, view.ID.String())
	if len(records) != 3 {
		t.Fatalf("records = %d, want header + 2 filtered rows:\n%v", len(records), records)
	}
	wantHeader := []string{"thicket_id", "Title", "Status", "Tags", "Done"}
	if strings.Join(records[0], "|") != strings.Join(wantHeader, "|") {
		t.Fatalf("header = %v, want %v", records[0], wantHeader)
	}

	// The filter dropped Gamma; the sort put Doing (Beta) before Todo.
	byTitle := map[string][]string{}
	for _, r := range records[1:] {
		byTitle[r[1]] = r
	}
	if len(byTitle) != 2 {
		t.Fatalf("rows = %v, want Beta and Alpha", byTitle)
	}
	if records[1][1] != "Beta" || records[2][1] != "Alpha, Inc." {
		t.Errorf("order = %q then %q, want Beta then Alpha", records[1][1], records[2][1])
	}

	// thicket_id is the row's page id.
	if got, want := byTitle["Beta"][0], b.rows["Beta"].String(); got != want {
		t.Errorf("thicket_id = %s, want %s", got, want)
	}
	if got, want := byTitle["Alpha, Inc."][0], b.rows["Alpha, Inc."].String(); got != want {
		t.Errorf("thicket_id = %s, want %s", got, want)
	}

	// Multi-values join with ", " and stay as stored; quoting is the CSV
	// writer's job, so the parsed fields carry the raw text.
	alpha := byTitle["Alpha, Inc."]
	if alpha[3] != `a, b, say "hi"` {
		t.Errorf("tags = %q, want %q", alpha[3], `a, b, say "hi"`)
	}
	if alpha[4] != "true" {
		t.Errorf("done = %q, want true", alpha[4])
	}
	if byTitle["Beta"][3] != "solo" || byTitle["Beta"][4] != "" {
		t.Errorf("beta values = %q/%q, want solo/empty", byTitle["Beta"][3], byTitle["Beta"][4])
	}
}

func TestExportViewDefaultColumns(t *testing.T) {
	t.Parallel()
	b := build(t,
		[]collection.Property{statusProp},
		map[string]any{"__title": "one", "status": "Todo"},
	)

	// A view with no columns exports every property in schema order.
	view, err := b.f.svc.CreateView(b.f.ctx, b.f.actor, b.pageID, collection.CreateViewInput{
		Name: "All", Type: ref.ViewTypeTable,
	})
	if err != nil {
		t.Fatalf("create view: %v", err)
	}
	records := exportRuns(t, b, view.ID.String())
	if strings.Join(records[0], "|") != "thicket_id|Title|Status" {
		t.Errorf("header = %v", records[0])
	}
	if len(records) != 2 || records[1][1] != "one" || records[1][2] != "Todo" {
		t.Errorf("records = %v", records)
	}
}

func TestExportViewNotFound(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	pageID := convertTo(t, f, "Col")
	if _, err := f.svc.CreateView(f.ctx, f.actor, pageID, collection.CreateViewInput{
		Name: "All", Type: ref.ViewTypeTable,
	}); err != nil {
		t.Fatalf("create view: %v", err)
	}

	if _, err := f.svc.ExportView(f.ctx, f.actor, uuid.New()); !errors.Is(err, collection.ErrNotFound) {
		t.Errorf("unknown view = %v, want ErrNotFound", err)
	}
}
