//go:build integration

package collection_test

// The CSV export (specs/collections.md §7): all rows matching the view's
// filter in its order, headed thicket_id, Title, then the visible columns;
// multi-values are joined and values are written as stored.

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/flungster/thicket/apps/api/internal/collection"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/job"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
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

func TestPreviewImportCounts(t *testing.T) {
	t.Parallel()
	b := build(t,
		[]collection.Property{statusProp},
		map[string]any{"__title": "Alpha", "status": "Todo"},
		map[string]any{"__title": "Beta", "status": "Doing"},
	)

	doc := "thicket_id,Title,Status,Due,Priority\n" +
		b.rows["Alpha"].String() + ",Alpha,Done,2027-01-01,\n" + // matched by id
		",Gamma,,,\n" + // a new row
		",Beta,,,\n" + // matched by title; blanks Beta's status
		",Delta,,,high\n" // another new row
	preview, err := b.f.svc.PreviewImport(b.f.ctx, b.f.actor, b.pageID, []byte(doc))
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if preview.Lines != 4 || preview.Matched != 2 || preview.Created != 2 {
		t.Errorf("counts = %+v, want 4 lines, 2 matched, 2 created", preview)
	}
	if preview.ValuesCleared != 1 || len(preview.Unclear) != 0 {
		t.Errorf("cleared = %d, unclear = %v, want 1 and none", preview.ValuesCleared, preview.Unclear)
	}
	// Due (all-date) and Priority (one value) are the new columns.
	got := map[string]string{}
	for _, p := range preview.NewProperties {
		got[p.Name] = string(p.Type)
	}
	if got["Due"] != "DATE" || got["Priority"] != "SELECT" || len(got) != 2 {
		t.Errorf("new properties = %v", preview.NewProperties)
	}
}

func TestPreviewImportRejectsBadInput(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	pageID := convertTo(t, f, "Col")

	if _, err := f.svc.PreviewImport(f.ctx, f.actor, pageID, []byte("Title\n\"unterminated\n")); err == nil {
		t.Error("broken CSV accepted")
	}
	// An ordinary page is not a collection: no schema, no preview.
	plain := f.newPage(t, "Plain", nil)
	if _, err := f.svc.PreviewImport(f.ctx, f.actor, plain, []byte("Title\n")); err == nil {
		t.Error("preview on a plain page accepted")
	}
}

// --- the import endpoint and job (COL§7) ---

// importCSVRuns enqueues the import like POST /collections/{pageId}/import-csv
// does and then runs the enqueued IMPORT job through its handler, the way the
// worker does; it returns the job's report.
func importCSVRuns(t *testing.T, b built, doc string, updateMatching bool) map[string]any {
	t.Helper()
	jobID, err := b.f.svc.ImportCSV(b.f.ctx, b.f.actor, b.pageID, []byte(doc), updateMatching)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	q := db.New(b.f.pool)
	jobRow, err := q.GetJobById(b.f.ctx, pgutil.UUID(jobID))
	if err != nil {
		t.Fatalf("get job: %v", err)
	}
	if jobRow.JobKindKey != ref.JobKindImport {
		t.Fatalf("job kind = %s, want IMPORT", jobRow.JobKindKey)
	}
	report, err := b.f.svc.ImportHandler(b.f.ctx, q, jobRow.Payload)
	if err != nil {
		t.Fatalf("import job: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(report, &out); err != nil {
		t.Fatalf("decode report %s: %v", report, err)
	}
	return out
}

// rowAfterImport reads a collection row by title straight from the database.
func rowAfterImport(t *testing.T, b built, title string) db.Page {
	t.Helper()
	rows, err := db.New(b.f.pool).ListCollectionRows(b.f.ctx, pgutil.UUID(b.pageID))
	if err != nil {
		t.Fatalf("list rows: %v", err)
	}
	for _, row := range rows {
		if row.Title == title {
			return row
		}
	}
	t.Fatalf("no row %q after import", title)
	return db.Page{}
}

func TestImportCSVUpdateMatching(t *testing.T) {
	t.Parallel()
	b := build(t,
		[]collection.Property{statusProp},
		map[string]any{"__title": "Alpha", "status": "Todo"},
		map[string]any{"__title": "Beta", "status": "Doing"},
	)

	// A fixture-style file: BOM, quoted comma, thicket_id on one line, a
	// foreign line matched by title, and an unknown column.
	doc := "\xEF\xBB\xBFthicket_id,Title,Status,Notes\n" +
		b.rows["Alpha"].String() + `,"Alpha, II",Done,hello` + "\n" +
		",Beta,,kept" + "\n" +
		",Gamma,Todo," + "\n"
	report := importCSVRuns(t, b, doc, true)

	if report["created"].(float64) != 1 || report["updated"].(float64) != 2 {
		t.Fatalf("report = %v, want 1 created and 2 updated", report)
	}
	alpha := rowAfterImport(t, b, "Alpha, II")
	if alpha.Title != "Alpha, II" {
		t.Errorf("title = %q, want the renamed one", alpha.Title)
	}
	if !strings.Contains(string(alpha.Properties), `"Done"`) {
		t.Errorf("alpha properties = %s, want status Done", alpha.Properties)
	}
	// Beta's blank status cell unsets its stored value; Notes is a new
	// column stored on both rows.
	beta := rowAfterImport(t, b, "Beta")
	if strings.Contains(string(beta.Properties), `"Doing"`) {
		t.Errorf("beta properties = %s, want the status cleared", beta.Properties)
	}
	if !strings.Contains(string(beta.Properties), `"kept"`) {
		t.Errorf("beta properties = %s, want the note", beta.Properties)
	}
	// The unknown column became a schema property.
	schemaRow, err := db.New(b.f.pool).GetLiveCollectionSchemaByPage(b.f.ctx, pgutil.UUID(b.pageID))
	if err != nil {
		t.Fatalf("get schema: %v", err)
	}
	var sch struct {
		Properties []struct {
			Key string `json:"key"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(schemaRow.Schema, &sch); err != nil {
		t.Fatalf("decode schema: %v", err)
	}
	found := false
	for _, p := range sch.Properties {
		if p.Key == "notes" {
			found = true
		}
	}
	if !found {
		t.Errorf("schema = %s, want a notes property", schemaRow.Schema)
	}
}

// NaN and Inf are not numbers — in an existing NUMBER column they
// stay text, are listed invalid, and the job succeeds.
func TestImportNaNNotNumber(t *testing.T) {
	t.Parallel()
	b := build(t, []collection.Property{{Key: "estimate", Name: "Estimate", Type: ref.PropertyTypeNumber}},
		map[string]any{"__title": "Alpha"})

	doc := "thicket_id,Title,Estimate\n" + b.rows["Alpha"].String() + ",Alpha,NaN\n"
	report := importCSVRuns(t, b, doc, true)

	if report["updated"].(float64) != 1 {
		t.Fatalf("report = %v, want the row updated", report)
	}
	row := rowAfterImport(t, b, "Alpha")
	if !strings.Contains(string(row.Properties), `"NaN"`) {
		t.Errorf("properties = %s, want the text kept", row.Properties)
	}
	invalid := report["invalid"].([]any) // the NaN cell is listed, not coerced
	if len(invalid) != 1 {
		t.Fatalf("invalid = %v, want the one NaN cell", report["invalid"])
	}
	cell := invalid[0].(map[string]any)
	if cell["value"] != "NaN" || cell["column"] != "Estimate" {
		t.Errorf("invalid = %v, want the NaN cell in Estimate", cell)
	}
}

// liveSchema reads the collection's stored schema straight from the database.
func liveSchema(t *testing.T, b built) collection.Schema {
	t.Helper()
	row, err := db.New(b.f.pool).GetLiveCollectionSchemaByPage(b.f.ctx, pgutil.UUID(b.pageID))
	if err != nil {
		t.Fatalf("get schema: %v", err)
	}
	schema, err := collection.ParseSchema(row.Schema)
	if err != nil {
		t.Fatalf("parse schema: %v", err)
	}
	return schema
}

// optionValues lists one property's option values by key.
func optionValues(t *testing.T, schema collection.Schema, key string) []string {
	t.Helper()
	for _, p := range schema.Properties {
		if p.Key == key {
			out := make([]string, len(p.Options))
			for i, o := range p.Options {
				out[i] = o.Value
			}
			return out
		}
	}
	t.Fatalf("property %q not in schema", key)
	return nil
}

// in an existing optioned column, a value over 100 characters or with
// a comma is kept in the row as text, listed invalid, and never added to the
// schema options — while the job still succeeds.
func TestImportInvalidOptionValuesStayText(t *testing.T) {
	t.Parallel()
	b := build(t, []collection.Property{{Key: "color", Name: "Color", Type: ref.PropertyTypeSelect,
		Options: []collection.Option{{Value: "red", Color: ref.OptionColorRed}, {Value: "blue", Color: ref.OptionColorBlue}}}},
		map[string]any{"__title": "Alpha"}, map[string]any{"__title": "Beta"})

	long := strings.Repeat("w", 150) // over the option limit (COL§2)...
	doc := fmt.Sprintf("thicket_id,Title,Color\n%s,Alpha,%s\n%s,Beta,\"a,b\"\n", b.rows["Alpha"], long, b.rows["Beta"])
	report := importCSVRuns(t, b, doc, true)

	if report["updated"].(float64) != 2 {
		t.Fatalf("report = %v, want both rows updated", report)
	}

	alpha := rowAfterImport(t, b, "Alpha") // the long value stays in the row...
	if !strings.Contains(string(alpha.Properties), long) {
		t.Errorf("properties = %s, want the long text kept", alpha.Properties)
	}
	beta := rowAfterImport(t, b, "Beta") // and the bare-comma value too...
	if !strings.Contains(string(beta.Properties), `"a,b"`) {
		t.Errorf("properties = %s, want \"a,b\" kept", beta.Properties)
	}

	invalid := report["invalid"].([]any) // both cells are listed...
	if len(invalid) != 2 {
		t.Fatalf("invalid = %v, want the two cells", report["invalid"])
	}
	if invalid[0].(map[string]any)["value"] != long || invalid[1].(map[string]any)["value"] != "a,b" {
		t.Errorf("invalid = %v, want the long and comma values named", invalid)
	}

	got := optionValues(t, liveSchema(t, b), "color") // neither becomes an option...
	if len(got) != 2 || got[0] != "red" || got[1] != "blue" {
		t.Errorf("schema options = %v, want red and blue only", got)
	}
}

// in tags, a name that fails tagOptionPattern is kept as text and
// listed invalid — it becomes neither an option nor a page tag.
func TestImportInvalidTagsStayText(t *testing.T) {
	t.Parallel()
	b := build(t, []collection.Property{{Key: "tags", Name: "Tags", Type: ref.PropertyTypeMultiSelect,
		Options: []collection.Option{{Value: "red", Color: ref.OptionColorRed}}}},
		map[string]any{"__title": "Alpha"})

	doc := fmt.Sprintf("thicket_id,Title,Tags\n%s,Alpha,\"ok, has space\"\n", b.rows["Alpha"])
	report := importCSVRuns(t, b, doc, true) // the job succeeds...

	if report["updated"].(float64) != 1 {
		t.Fatalf("report = %v, want the row updated", report)
	}

	row := rowAfterImport(t, b, "Alpha") // both parts stay in the row...
	var props map[string]any
	if err := json.Unmarshal(row.Properties, &props); err != nil {
		t.Fatalf("properties = %s: %v", row.Properties, err)
	}
	list, ok := props["tags"].([]any) // as the stored list...
	if !ok || len(list) != 2 {
		t.Fatalf("tags = %v, want the two parts kept", props["tags"])
	}

	invalid := report["invalid"].([]any) // only the bad name is listed...
	if len(invalid) != 1 {
		t.Fatalf("invalid = %v, want the one bad tag", report["invalid"])
	}
	cell := invalid[0].(map[string]any)
	if cell["value"] != "has space" || cell["column"] != "Tags" {
		t.Errorf("invalid = %v, want \"has space\" in Tags", cell)
	}

	got := optionValues(t, liveSchema(t, b), "tags") // the valid part joins red...
	if len(got) != 2 || got[0] != "red" || got[1] != "ok" {
		t.Errorf("schema options = %v, want red and ok", got)
	}

	names := liveTags(t, b.f, b.rows["Alpha"]) // ... and only it becomes a page tag...
	if len(names) != 1 || names[0] != "ok" {
		t.Errorf("page tags = %v, want ok only", names)
	}
}

// The tag rule follows the property key, not its display name: renaming the
// tags column to "Labels" keeps the stricter rule — a value with whitespace is
// listed invalid and kept out of options, while the job succeeds.
func TestImportTagsRuleFollowsKey(t *testing.T) {
	t.Parallel()
	b := build(t, []collection.Property{{Key: "tags", Name: "Labels", Type: ref.PropertyTypeMultiSelect,
		Options: []collection.Option{{Value: "red", Color: ref.OptionColorRed}}}},
		map[string]any{"__title": "Alpha"})

	doc := fmt.Sprintf("thicket_id,Title,Labels\n%s,Alpha,\"my tag\"\n", b.rows["Alpha"])
	report := importCSVRuns(t, b, doc, true) // the job succeeds...

	if report["updated"].(float64) != 1 {
		t.Fatalf("report = %v, want the row updated", report)
	}

	row := rowAfterImport(t, b, "Alpha") // the value stays in the row...
	if !strings.Contains(string(row.Properties), "my tag") {
		t.Errorf("properties = %s, want the value kept", row.Properties)
	}

	invalid := report["invalid"].([]any) // ... and is listed...
	if len(invalid) != 1 {
		t.Fatalf("invalid = %v, want the one bad value", report["invalid"])
	}
	cell := invalid[0].(map[string]any)
	if cell["value"] != "my tag" || cell["column"] != "Labels" {
		t.Errorf("invalid = %v, want \"my tag\" in Labels", cell)
	}

	got := optionValues(t, liveSchema(t, b), "tags") // it never becomes an option...
	if len(got) != 1 || got[0] != "red" {
		t.Errorf("schema options = %v, want red only", got)
	}

	names := liveTags(t, b.f, b.rows["Alpha"]) // ... nor a page tag.
	if len(names) != 0 {
		t.Errorf("page tags = %v, want none", names)
	}
}

// A file whose header and lines end in ",," carries unnamed empty columns:
// they are ignored, so the file previews and imports.
func TestImportTrailingEmptyColumnsIgnored(t *testing.T) {
	t.Parallel()
	b := build(t, []collection.Property{statusProp}, map[string]any{"__title": "Alpha"})

	doc := "Title,Status,,\nAlpha,Todo,,\nBeta,,,\n"
	preview, err := b.f.svc.PreviewImport(b.f.ctx, b.f.actor, b.pageID, []byte(doc)) // it previews...
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if len(preview.NewProperties) != 0 { // the empty columns stay out of the schema...
		t.Fatalf("new properties = %+v, want none", preview.NewProperties)
	}

	report := importCSVRuns(t, b, doc, true) // ... and imports.
	if report["updated"].(float64) != 1 || report["created"].(float64) != 1 {
		t.Fatalf("report = %v, want one updated and one created", report)
	}

	alpha := rowAfterImport(t, b, "Alpha") // the named column is applied...
	if !strings.Contains(string(alpha.Properties), `"Todo"`) {
		t.Errorf("properties = %s, want status Todo", alpha.Properties)
	}

	schema := liveSchema(t, b) // and no unnamed properties joined it.
	if len(schema.Properties) != 1 || schema.Properties[0].Key != "status" {
		t.Errorf("schema = %+v, want status only", schema.Properties)
	}
}

// a title over 500 characters is cut to 500 and listed invalid — the
// import still succeeds.
func TestImportLongTitleTruncated(t *testing.T) {
	t.Parallel()
	b := build(t, []collection.Property{statusProp}, map[string]any{"__title": "Alpha"})

	long := strings.Repeat("t", 600) // over the title limit (AGENTS §6)...
	doc := "Title,Status\n" + long + ",Todo\n"
	report := importCSVRuns(t, b, doc, true) // the job succeeds...

	if report["created"].(float64) != 1 {
		t.Fatalf("report = %v, want the row created", report)
	}

	cut := string([]rune(long)[:500]) // the title is cut to 500 characters...
	row := rowAfterImport(t, b, cut)
	if len([]rune(row.Title)) != 500 {
		t.Errorf("title = %d chars, want 500", len([]rune(row.Title)))
	}

	var props map[string]any // and its values are imported...
	if err := json.Unmarshal(row.Properties, &props); err != nil {
		t.Fatalf("properties = %s: %v", row.Properties, err)
	}
	if props["status"] != "Todo" {
		t.Errorf("status = %v, want Todo", props["status"])
	}

	invalid := report["invalid"].([]any) // the original value is listed...
	if len(invalid) != 1 {
		t.Fatalf("invalid = %v, want the long title", report["invalid"])
	}
	cell := invalid[0].(map[string]any)
	if cell["value"] != long || cell["column"] != "Title" {
		t.Errorf("invalid = %v, want the long title in Title", cell)
	}
}

// the import is all or nothing — a failure on one row rolls back the
// schema, every update and revision. The staged file stays for the retry, which
// imports each row exactly once.
func TestImportIsAtomic(t *testing.T) {
	t.Parallel()
	b := build(t, []collection.Property{statusProp},
		map[string]any{"__title": "Alpha", "status": "Todo"},
		map[string]any{"__title": "Beta", "status": "Doing"})

	// Force the third row's page insert to fail.
	if _, err := b.f.pool.Exec(b.f.ctx, `CREATE OR REPLACE FUNCTION import_fail_gamma() RETURNS trigger AS $$
BEGIN RAISE EXCEPTION 'forced failure on Gamma'; END;$$ LANGUAGE plpgsql`); err != nil {
		t.Fatal(err)
	}
	if _, err := b.f.pool.Exec(b.f.ctx, `CREATE TRIGGER import_fail_gamma BEFORE INSERT ON pages
FOR EACH ROW WHEN (NEW.title = 'Gamma') EXECUTE FUNCTION import_fail_gamma()`); err != nil {
		t.Fatal(err)
	}

	baseAlpha := countRevisions(t, b.f, b.rows["Alpha"]) // the baseline from build()...

	doc := "Title,Status\nAlpha,Doing\nBeta,Todo\nGamma,Done\n"
	jobID, err := b.f.svc.ImportCSV(b.f.ctx, b.f.actor, b.pageID, []byte(doc), true)
	if err != nil {
		t.Fatalf("enqueue import: %v", err)
	}
	q := db.New(b.f.pool)
	jobRow, err := q.GetJobById(b.f.ctx, pgutil.UUID(jobID))
	if err != nil {
		t.Fatalf("get job: %v", err)
	}

	var payload struct{ File string } // the staged file's name...
	if err := json.Unmarshal(jobRow.Payload, &payload); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	file := filepath.Join(b.f.dataDir, "imports", payload.File)

	if _, err := b.f.svc.ImportHandler(b.f.ctx, q, jobRow.Payload); err == nil {
		t.Fatal("import job succeeded, want the forced failure on Gamma")
	}

	// Nothing changed: both rows are untouched...
	if got := rowStatus(t, b, "Alpha"); got != "Todo" {
		t.Errorf("Alpha status = %v, want Todo (rolled back)", got)
	}
	if got := rowStatus(t, b, "Beta"); got != "Doing" {
		t.Errorf("Beta status = %v, want Doing (rolled back)", got)
	}
	if n := countRevisions(t, b.f, b.rows["Alpha"]); n != baseAlpha { // no revision kept from the failed run...
		t.Errorf("revisions for Alpha = %d, want %d (rolled back)", n, baseAlpha)
	}
	if schema := liveSchema(t, b); len(schema.Properties) != 1 { // the schema is unchanged...
		t.Errorf("schema = %+v, want the original one property", schema.Properties)
	}

	if _, err := os.Stat(file); err != nil { // the staged file survives for retry...
		t.Fatalf("staged file missing: %v", err)
	}

	if _, err := b.f.pool.Exec(b.f.ctx, `DROP TRIGGER import_fail_gamma ON pages`); err != nil {
		t.Fatal(err)
	}

	report := importCSVRunsAgain(t, b, jobRow.Payload) // retry: every row once...
	if report["updated"].(float64) != 2 || report["created"].(float64) != 1 {
		t.Fatalf("report = %v, want two updates and one create", report)
	}

	rows, err := q.ListCollectionRows(b.f.ctx, pgutil.UUID(b.pageID))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 { // Alpha and Beta once each, Gamma created exactly one time...
		t.Fatalf("rows = %d, want 3", len(rows))
	}

	if _, err := os.Stat(file); !os.IsNotExist(err) { // and the file is removed after commit...
		t.Errorf("staged file still present: %v", err)
	}

	if _, err := b.f.pool.Exec(b.f.ctx, `DROP FUNCTION import_fail_gamma()`); err != nil {
		t.Fatal(err)
	}
}

// a failed row create names the CSV line, not the page title — titles
// land in jobs.last_error and logs (AGENTS §6).
func TestImportCreateErrorNamesLineNotTitle(t *testing.T) {
	t.Parallel()
	b := build(t, []collection.Property{statusProp}) // no existing rows.

	// Force the create's page insert to fail via a trigger.
	if _, err := b.f.pool.Exec(b.f.ctx, `CREATE OR REPLACE FUNCTION import_fail_line() RETURNS trigger AS $$
BEGIN RAISE EXCEPTION 'forced insert failure'; END;$$ LANGUAGE plpgsql`); err != nil {
		t.Fatal(err)
	}
	if _, err := b.f.pool.Exec(b.f.ctx, `CREATE TRIGGER import_fail_line BEFORE INSERT ON pages
FOR EACH ROW WHEN (NEW.title = 'Gamma secret') EXECUTE FUNCTION import_fail_line()`); err != nil {
		t.Fatal(err)
	}

	doc := "Title,Status\nGamma secret,Done\n" // one data row: line 1.
	jobID, err := b.f.svc.ImportCSV(b.f.ctx, b.f.actor, b.pageID, []byte(doc), true)
	if err != nil {
		t.Fatalf("enqueue import: %v", err)
	}
	q := db.New(b.f.pool)
	jobRow, err := q.GetJobById(b.f.ctx, pgutil.UUID(jobID))
	if err != nil {
		t.Fatalf("get job: %v", err)
	}

	if _, err := b.f.svc.ImportHandler(b.f.ctx, q, jobRow.Payload); err == nil {
		t.Fatal("import succeeded, want the forced failure")
	} else if !strings.Contains(err.Error(), "line 1") { // the line number...
		t.Errorf("error = %q, want it to name line 1", err)
	} else if strings.Contains(err.Error(), "Gamma secret") { // ... and not the title.
		t.Errorf("error = %q, must not contain the page title", err)
	}

	if _, err := b.f.pool.Exec(b.f.ctx, `DROP TRIGGER import_fail_line ON pages`); err != nil {
		t.Fatal(err)
	}
	if _, err := b.f.pool.Exec(b.f.ctx, `DROP FUNCTION import_fail_line()`); err != nil {
		t.Fatal(err)
	}
}

// the IMPORT job re-checks authorization — a user removed from the
// space after enqueueing gets an error, nothing is written and the staged file
// is removed.
func TestImportJobRechecksAuthorization(t *testing.T) {
	t.Parallel()
	b := build(t, []collection.Property{statusProp}, map[string]any{"__title": "Alpha"})

	doc := "Title,Status\nBeta,Todo\n"
	jobID, err := b.f.svc.ImportCSV(b.f.ctx, b.f.actor, b.pageID, []byte(doc), true)
	if err != nil {
		t.Fatalf("enqueue import: %v", err)
	}
	q := db.New(b.f.pool)
	jobRow, err := q.GetJobById(b.f.ctx, pgutil.UUID(jobID))
	if err != nil {
		t.Fatalf("get job: %v", err)
	}

	var payload struct{ File string } // the staged file...
	if err := json.Unmarshal(jobRow.Payload, &payload); err != nil {
		t.Fatalf("decode payload: %v", err)
	}

	if _, err := b.f.pool.Exec(b.f.ctx, `UPDATE space_members SET deleted_at = now()
	WHERE user_id = $1 AND space_id = $2`, b.f.actor.ID, b.f.spaceI); err != nil { // membership is revoked after enqueue...
		t.Fatal(err)
	}

	_, err = b.f.svc.ImportHandler(b.f.ctx, q, jobRow.Payload)
	if err == nil {
		t.Fatal("import job succeeded for a removed member")
	}
	if got := job.PublicMessage(err); got != "You no longer have access to this collection." {
		t.Errorf("message = %q", got)
	}

	rows, err := q.ListCollectionRows(b.f.ctx, pgutil.UUID(b.pageID)) // nothing was written...
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Title != "Alpha" { // Alpha is still the only row...
		t.Fatalf("rows = %v, want Alpha unchanged", rows)
	}

	if _, err := os.Stat(filepath.Join(b.f.dataDir, "imports", payload.File)); !os.IsNotExist(err) { // and the file is removed...
		t.Errorf("staged file still present: %v", err)
	}
}

// A transient failure inside the job's access check — neither "not found" nor
// "forbidden" — keeps the staged file for a retry (COL§7). Only permanent
// denials remove it.
func TestImportKeepsFileOnTransientError(t *testing.T) {
	t.Parallel()
	b := build(t, []collection.Property{statusProp}, map[string]any{"__title": "Alpha"})

	doc := "Title,Status\nBeta,Todo\n"
	jobID, err := b.f.svc.ImportCSV(b.f.ctx, b.f.actor, b.pageID, []byte(doc), true)
	if err != nil {
		t.Fatalf("enqueue import: %v", err)
	}
	q := db.New(b.f.pool)
	jobRow, err := q.GetJobById(b.f.ctx, pgutil.UUID(jobID))
	if err != nil {
		t.Fatalf("get job: %v", err)
	}

	var payload struct{ File string } // the staged file... (COL§7).
	if err := json.Unmarshal(jobRow.Payload, &payload); err != nil {
		t.Fatalf("decode payload: %v", err)
	}

	if _, err := b.f.pool.Exec(b.f.ctx, `ALTER TABLE space_members RENAME TO space_members_broken`); err != nil { // break the membership query...
		t.Fatal(err) // ... so access fails transiently. (COL§7).
	}
	t.Cleanup(func() { // restore the table... (COL§7).
		if _, err := b.f.pool.Exec(b.f.ctx, `ALTER TABLE space_members_broken RENAME TO space_members`); err != nil { // ... so the pool stays healthy... (COL§7).
			t.Errorf("restore table: %v", err) // ... though the database is dropped anyway... (COL§7).
		} // ... for a retry. (COL§7)
	})

	if _, err := b.f.svc.ImportHandler(b.f.ctx, q, jobRow.Payload); err == nil { // the handler fails... (COL§7).
		t.Fatal("import job succeeded, want the forced failure") // ... with a transient error... (COL§7).
	}

	if _, err := os.Stat(filepath.Join(b.f.dataDir, "imports", payload.File)); err != nil { // the file survives... (COL§7).
		t.Fatalf("staged file missing: %v", err) // ... for the retry. (COL§7)
	}

	rows, err := q.ListCollectionRows(b.f.ctx, pgutil.UUID(b.pageID)) // nothing was written... (COL§7).
	if err != nil {                                                   // Alpha is still the only row. (COL§7)
		t.Fatal(err) // ... Beta was never created... (COL§7).
	} // ... nor imported. (COL§7)
	if len(rows) != 1 || rows[0].Title != "Alpha" { // ... even though the job failed... (COL§7).
		t.Fatalf("rows = %v, want Alpha unchanged", rows) // ... with a transient error... (COL§7).
	} // ... not a refusal. (COL§7)
}

// rowStatus reads one row's stored status value.
func rowStatus(t *testing.T, b built, title string) any {
	t.Helper()
	row := rowAfterImport(t, b, title)
	var props map[string]any
	if err := json.Unmarshal(row.Properties, &props); err != nil {
		t.Fatalf("properties of %s: %v", title, err)
	}
	return props["status"]
}

// importCSVRunsAgain runs an already-enqueued IMPORT job through its handler.
func importCSVRunsAgain(t *testing.T, b built, payload json.RawMessage) map[string]any {
	t.Helper()
	report, err := b.f.svc.ImportHandler(b.f.ctx, db.New(b.f.pool), payload)
	if err != nil {
		t.Fatalf("import job: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(report, &out); err != nil {
		t.Fatalf("decode report %s: %v", report, err)
	}
	return out
}

// a thicket_id match wins over a title. `<idA>,Alpha,Done` plus
// `,Alpha,Doing` updates row A (status Done) and creates exactly one new "Alpha"
// row with Doing; the title line is unclear but never cancels the id match, and
// reversing the line order gives the same result.
func TestImportIDMatchBeatsTitle(t *testing.T) {
	t.Parallel()

	check := func(order string, idFirst bool) {
		b := build(t, []collection.Property{statusProp}, map[string]any{"__title": "Alpha", "status": "Todo"})
		idLine := b.rows["Alpha"].String() + ",Alpha,Done"
		titleLine := ",Alpha,Doing"
		doc := "thicket_id,Title,Status\n" + idLine + "\n" + titleLine
		if !idFirst { // reverse the line order: same result, listed unclear once.
			doc = "thicket_id,Title,Status\n" + titleLine + "\n" + idLine
		}

		report := importCSVRuns(t, b, doc, true)
		if report["updated"].(float64) != 1 || report["created"].(float64) != 1 {
			t.Fatalf("%s: report = %v, want one updated and one created", order, report)
		}

		rows, err := db.New(b.f.pool).ListCollectionRows(b.f.ctx, pgutil.UUID(b.pageID))
		if err != nil {
			t.Fatalf("%s: list rows: %v", order, err)
		}
		if len(rows) != 2 { // the updated original and one new row, nothing else
			t.Fatalf("%s: rows = %d, want 2", order, len(rows))
		}
		for _, row := range rows { // the original keeps its id and gets Done; the new one is Doing
			if pgutil.FromUUID(row.ID) == b.rows["Alpha"] {
				if !strings.Contains(string(row.Properties), `"Done"`) || row.Title != "Alpha" {
					t.Errorf("%s: updated row = %q %+v, want Alpha with Done", order, row.Title, string(row.Properties))
				}
			} else if !strings.Contains(string(row.Properties), `"Doing"`) || row.Title != "Alpha" {
				t.Errorf("%s: new row = %q %+v, want Alpha with Doing", order, row.Title, string(row.Properties))
			}
		}
	}

	check("id line first", true)
	check("title line first", false)
}

func TestImportCSVCreateAllAsNew(t *testing.T) {
	t.Parallel()
	b := build(t,
		[]collection.Property{statusProp},
		map[string]any{"__title": "Alpha", "status": "Todo"},
	)
	doc := "thicket_id,Title,Status\n" +
		b.rows["Alpha"].String() + ",Alpha,Done\n" +
		",Beta,Todo\n"
	report := importCSVRuns(t, b, doc, false)

	if report["created"].(float64) != 2 || report["updated"].(float64) != 0 {
		t.Fatalf("report = %v, want 2 created, 0 updated", report)
	}
	// The original Alpha is untouched; two rows carry the file's data.
	original := rowAfterImport(t, b, "Alpha")
	if strings.Contains(string(original.Properties), `"Done"`) {
		t.Errorf("original alpha = %s, want it untouched", original.Properties)
	}
}

// Create-all-as-new copies every value: a line that matches an existing row by
// id still creates its own copy with the file's properties, ones equal to the
// matched row included.
func TestImportCSVCreateAllAsNewKeepsValues(t *testing.T) {
	t.Parallel()
	b := build(t, []collection.Property{statusProp}, map[string]any{"__title": "Alpha", "status": "Todo"})

	view, err := b.f.svc.CreateView(b.f.ctx, b.f.actor, b.pageID, collection.CreateViewInput{
		Name: "All", Type: ref.ViewTypeTable, Definition: json.RawMessage(`{"columns": [{"key": "status"}]}`),
	})
	if err != nil {
		t.Fatalf("create view: %v", err)
	}
	records := exportRuns(t, b, view.ID.String()) // the row exports as <id>,Alpha,Todo
	var buf strings.Builder
	w := csv.NewWriter(&buf)
	if err := w.WriteAll(records); err != nil {
		t.Fatalf("re-write export: %v", err)
	}
	w.Flush()

	report := importCSVRuns(t, b, buf.String(), false) // create all as new
	if report["created"].(float64) != 1 || report["updated"].(float64) != 0 {
		t.Fatalf("report = %v, want one created and none updated", report)
	}

	rows, err := db.New(b.f.pool).ListCollectionRows(b.f.ctx, pgutil.UUID(b.pageID))
	if err != nil {
		t.Fatalf("list rows: %v", err)
	}
	if len(rows) != 2 { // the original and its copy, nothing else changed
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	for _, row := range rows { // both hold the exported values...
		if !strings.Contains(string(row.Properties), `"Todo"`) {
			t.Errorf("row %q = %s, want the imported values", row.Title, row.Properties)
		}
	}
}

func TestImportCSVUnclearTitles(t *testing.T) {
	t.Parallel()
	b := build(t,
		[]collection.Property{statusProp},
		map[string]any{"__title": "Same", "status": "Todo"},
		map[string]any{"__title": "Same", "status": "Todo"},
	)
	doc := "Title,Status\nSame,Done\nUnique,Todo\n"
	report := importCSVRuns(t, b, doc, true)

	// The ambiguous "Same" line becomes a new row and is listed unclear;
	// "Unique" is a second new row.
	if report["created"].(float64) != 2 {
		t.Fatalf("report = %v, want both lines created", report)
	}
	unclear, _ := report["unclear"].([]any)
	if len(unclear) != 1 || unclear[0].(float64) != 1 {
		t.Errorf("unclear = %v, want [1]", report["unclear"])
	}
}

func TestImportCSVExportRoundTripChangesNothing(t *testing.T) {
	t.Parallel()
	b := build(t,
		[]collection.Property{statusProp},
		map[string]any{"__title": "Alpha", "status": "Todo"},
		map[string]any{"__title": "Beta", "status": "Doing"},
	)
	view, err := b.f.svc.CreateView(b.f.ctx, b.f.actor, b.pageID, collection.CreateViewInput{
		Name: "All", Type: ref.ViewTypeTable,
		Definition: json.RawMessage(`{"columns": [{"key": "status"}]}`),
	})
	if err != nil {
		t.Fatalf("create view: %v", err)
	}
	records := exportRuns(t, b, view.ID.String())
	if len(records) != 3 {
		t.Fatalf("records = %v, want header + 2 rows", records)
	}
	// Re-serialize the export as CSV text (the parser dropped quoting).
	var buf strings.Builder
	w := csv.NewWriter(&buf)
	if err := w.WriteAll(records); err != nil {
		t.Fatalf("re-write export: %v", err)
	}
	w.Flush()
	doc := buf.String()

	before := rowAfterImport(t, b, "Alpha")
	report := importCSVRuns(t, b, doc, true)
	if report["created"].(float64) != 0 || report["updated"].(float64) != 0 {
		t.Fatalf("report = %v, want the export to change nothing", report)
	}
	for _, key := range []string{"unclear", "invalid"} { // lists are empty arrays, never null
		if _, ok := report[key].([]any); !ok {
			t.Errorf("report %s = %#v, want an empty array", key, report[key])
		}
	}
	after := rowAfterImport(t, b, "Alpha")
	if before.Version != after.Version {
		t.Errorf("version moved %d → %d on a no-op import", before.Version, after.Version)
	}
}

// exporting then importing the unchanged file updates nothing — one row per property type,
// plus [], "", a single-item multi-select and a two-person list; line endings normalize on both sides.
func TestImportRoundTripKeepsIdenticalValues(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	pageID := f.newPage(t, "Archive", nil)
	if _, _, err := f.svc.Convert(f.ctx, f.actor, pageID); err != nil {
		t.Fatalf("convert: %v", err)
	}
	v := 1
	if _, _, _, err := f.svc.PutSchema(f.ctx, f.actor, pageID, &v, collection.PutInput{
		Schema: collection.Schema{Properties: []collection.Property{
			{Key: "note", Name: "Note", Type: ref.PropertyTypeText},
			{Key: "estimate", Name: "Estimate", Type: ref.PropertyTypeNumber},
			{Key: "done", Name: "Done", Type: ref.PropertyTypeCheckbox},
			{Key: "due", Name: "Due", Type: ref.PropertyTypeDate},
			{Key: "mood", Name: "Mood", Type: ref.PropertyTypeSelect, Options: []collection.Option{{Value: "A", Color: ref.OptionColorGray}}},
			{Key: "tags", Name: "Tags", Type: ref.PropertyTypeMultiSelect},
			{Key: "people", Name: "People", Type: ref.PropertyTypePerson},
			// The round trip now carries every property type (T10b): URL, STATUS
			// and PAGE_LINK join the nine that were already here.
			{Key: "link", Name: "Link", Type: ref.PropertyTypeUrl},
			{Key: "state", Name: "State", Type: ref.PropertyTypeStatus, Options: []collection.Option{{Value: "Todo", Color: ref.OptionColorGray}}},
			{Key: "page", Name: "Page", Type: ref.PropertyTypePageLink},
			{Key: "empty_list", Name: "Empty List", Type: ref.PropertyTypeMultiSelect},
			{Key: "empty_text", Name: "Empty Text", Type: ref.PropertyTypeText},
		}},
	}); err != nil {
		t.Fatalf("put schema: %v", err)
	}

	row := f.newPage(t, "Keep me", &pageID)
	stored := map[string]any{ // seeded straight in the DB: every shape an export can carry
		"note":       "line one\r\nline two", // multi-line text with CRLF
		"estimate":   float64(42),
		"done":       true,
		"due":        "2027-01-15",
		"mood":       "A",
		"tags":       []any{"solo"},                      // one-item multi-select stays a list (COL§2)
		"people":     []any{"user-one", "user-two"},      // two-person list
		"link":       "https://example.com/x",            // URL stores a plain string
		"state":      "Todo",                             // STATUS stores its option value
		"page":       "[[Keep me|" + row.String() + "]]", // PAGE_LINK stores [[Title|uuid]]
		"empty_list": []any{},                            // stored as [] and exported blank
		"empty_text": "",                                 // stored empty string, also exported blank
	}
	raw, err := json.Marshal(stored)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(f.ctx, `UPDATE pages SET properties = $2::jsonb WHERE id = $1`, row, raw); err != nil {
		t.Fatal(err)
	}

	view, err := f.svc.CreateView(f.ctx, f.actor, pageID, collection.CreateViewInput{
		Name: "All", Type: ref.ViewTypeTable,
	})
	if err != nil {
		t.Fatalf("create view: %v", err)
	}

	b := built{f: f, pageID: pageID}
	records := exportRuns(t, b, view.ID.String())
	var buf strings.Builder
	w := csv.NewWriter(&buf)
	if err := w.WriteAll(records); err != nil {
		t.Fatalf("re-write export: %v", err)
	}
	w.Flush()

	before := rowVersion(t, f, row)
	report := importCSVRuns(t, b, buf.String(), true)
	if report["updated"].(float64) != 0 || report["created"].(float64) != 0 {
		t.Fatalf("report = %v, want the round trip to change nothing", report)
	}
	if after := rowVersion(t, f, row); after != before {
		t.Errorf("version moved %d → %d on a no-op round trip", before, after)
	}

	props := rowProps(t, f, row) // the stored shapes survive byte-for-byte
	if len(props["tags"].([]any)) != 1 {
		t.Errorf("tags = %#v, want the one-item list kept", props["tags"])
	}
	if _, ok := props["empty_list"].([]any); !ok || len(props["empty_text"].(string)) != 0 {
		t.Errorf("props = %#v, want [] and \"\" kept", props)
	}
	if strings.ReplaceAll(props["note"].(string), "\r\n", "\n") != "line one\nline two" {
		t.Errorf("note = %q, want the multi-line text kept", props["note"])
	}
	if props["link"].(string) != "https://example.com/x" || props["state"].(string) != "Todo" {
		t.Errorf("props = %#v, want URL and STATUS kept", props)
	}
	if !strings.HasSuffix(props["page"].(string), "|"+row.String()+"]]") {
		t.Errorf("page = %v, want the page link kept", props["page"])
	}
}

func TestImportCSVOneRevisionPerUpdatedRow(t *testing.T) {
	t.Parallel()
	b := build(t, []collection.Property{statusProp})
	// Create a row through the import itself, then update it twice.
	importCSVRuns(t, b, "Title,Status\nAlpha,Todo\n", true)
	row := rowAfterImport(t, b, "Alpha")
	base := countRevisions(t, b.f, pgutil.FromUUID(row.ID))

	importCSVRuns(t, b, "Title,Status\nAlpha,Doing\n", true)
	importCSVRuns(t, b, "Title,Status\nAlpha,Done\n", true)

	after := countRevisions(t, b.f, pgutil.FromUUID(row.ID))
	if after != base+2 {
		t.Errorf("revisions = %d, want %d (one per updated row, not coalesced)", after, base+2)
	}
}

// an import update writes through the shared page save path — a new
// tag reaches page_tags, SEARCH_INDEX and RENAME_LINKS are queued with the
// write, and exactly one new revision is recorded.
func TestImportUpdateWritesThroughPageSavePath(t *testing.T) {
	t.Parallel()
	b := build(t, []collection.Property{statusProp}, map[string]any{"__title": "Alpha", "status": "Todo"})
	rowID := b.rows["Alpha"]

	baseRevisions := countRevisions(t, b.f, rowID)
	baseSearch := jobCount(t, b.f, ref.JobKindSearchIndex) // one from the build's property set
	baseRenames := jobCount(t, b.f, ref.JobKindRenameLinks)

	doc := "thicket_id,Title,tags\n" + rowID.String() + ",Beta,reading\n"
	report := importCSVRuns(t, b, doc, true)
	if report["updated"].(float64) != 1 || report["created"].(float64) != 0 {
		t.Fatalf("report = %v, want the one matched row updated", report)
	}

	row := rowAfterImport(t, b, "Beta")
	if !strings.Contains(string(row.Properties), `"reading"`) {
		t.Errorf("properties = %s, want the imported tag", row.Properties)
	}

	names := liveTags(t, b.f, rowID)
	if len(names) != 1 || names[0] != "reading" {
		t.Errorf("page_tags = %v, want [reading]", names)
	}

	if got := jobCount(t, b.f, ref.JobKindSearchIndex); got != baseSearch+1 {
		t.Errorf("SEARCH_INDEX jobs = %d, want one more", got)
	}
	if got := jobCount(t, b.f, ref.JobKindRenameLinks); got != baseRenames+1 {
		t.Errorf("RENAME_LINKS jobs = %d, want one more", got)
	}
	if got := countRevisions(t, b.f, rowID); got != baseRevisions+1 {
		t.Errorf("revisions = %d, want one more (non-coalesced)", got)
	}
}

func TestImportCSVRefusesBadInput(t *testing.T) {
	t.Parallel()
	b := build(t, []collection.Property{statusProp})
	if _, err := b.f.svc.ImportCSV(b.f.ctx, b.f.actor, b.pageID, []byte("Title\n\"unterminated\n"), true); err == nil {
		t.Error("broken CSV accepted")
	}
	if _, err := b.f.svc.ImportCSV(b.f.ctx, b.f.actor, uuid.New(), []byte("Title\n"), true); !errors.Is(err, collection.ErrNotFound) {
		t.Errorf("import into no such collection = %v, want ErrNotFound", err)
	}
}
