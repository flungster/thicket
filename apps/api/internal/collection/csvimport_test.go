package collection

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/flungster/thicket/apps/api/internal/ref"
)

// csvimport_test.go — the CSV import core (COL§7): file parsing (BOM,
// quoted commas, the line cap), the inference ladder, cell coercion and the
// plan's matching, unset counting and new-property derivation.

func TestParseCSVFileHandlesBOMAndQuoting(t *testing.T) {
	doc := "\xEF\xBB\xBFthicket_id,Title,Tags\n" +
		`0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e,"Alpha, Inc.","a, b"` + "\n" +
		"0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d5f,Beta,solo\n"
	f, err := parseCSVFile([]byte(doc))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if strings.Join(f.headers, "|") != "thicket_id|Title|Tags" {
		t.Errorf("headers = %v", f.headers)
	}
	if len(f.records) != 2 {
		t.Fatalf("records = %d, want 2", len(f.records))
	}
	if got := f.cell(f.records[0], 2); got != "a, b" {
		t.Errorf("quoted cell = %q, want %q", got, "a, b")
	}
	if got := f.cell(f.records[1], 5); got != "" {
		t.Errorf("missing cell = %q, want empty", got)
	}
}

func TestParseCSVFileCapsAndRejects(t *testing.T) {
	if _, err := parseCSVFile(nil); err == nil {
		t.Error("empty file accepted")
	}
	if _, err := parseCSVFile([]byte("a,b\n\"unterminated\n")); err == nil {
		t.Error("broken CSV accepted")
	}
	var sb strings.Builder
	sb.WriteString("Title\n")
	for i := 0; i < maxCSVRows; i++ {
		fmt.Fprintf(&sb, "row %d\n", i)
	}
	if _, err := parseCSVFile([]byte(sb.String())); err != nil {
		t.Errorf("file at the cap refused: %v", err)
	}
	sb.WriteString("one too many\n")
	if _, err := parseCSVFile([]byte(sb.String())); err == nil {
		t.Error("file over the cap accepted")
	}
}

// a: two headers that match case-insensitively, or a second Title or
// thicket_id, are refused with the header named.
func TestParseCSVFileRejectsDuplicateHeaders(t *testing.T) {
	cases := []struct{ doc, want string }{ // want is named in the error
		{"Title,Status,status\nx,y,z\n", "status"},  // case-insensitive match
		{"Title,Notes,title,x\na,b,c,d\n", "title"}, // second Title
	}
	for _, c := range cases {
		if _, err := parseCSVFile([]byte(c.doc)); err == nil || !strings.Contains(strings.ToLower(err.Error()), c.want) {
			t.Errorf("parseCSVFile(%q) err = %v, want a refusal naming %q", c.doc, err, c.want)
		}
	}

	// A second thicket_id is refused and named too.
	if _, err := parseCSVFile([]byte("thicket_id,Notes,THICKET_ID\na,b,c\n")); err == nil || !strings.Contains(strings.ToLower(err.Error()), "thicket") {
		t.Errorf("duplicate thicket_id err = %v, want it named", err)
	}

	if _, err := parseCSVFile([]byte("thicket_id,Title,x,y\na,b,c,d\n")); err != nil {
		t.Errorf("distinct headers refused: %v", err)
	}
	if _, err := parseCSVFile([]byte("Title,Status\nx,y\n")); err != nil {
		t.Errorf("distinct headers refused: %v", err)
	}
}

func TestInferColumnLadder(t *testing.T) {
	cases := []struct {
		header string
		values []string
		want   ref.PropertyType
	}{
		{"Done", []string{"yes", "false", "TRUE"}, ref.PropertyTypeCheckbox},
		{"Count", []string{"1", "2", "3"}, ref.PropertyTypeNumber},
		{"Score", []string{"1", "2.5"}, ref.PropertyTypeNumber},
		{"Due", []string{"2027-01-20", "2027-02-01"}, ref.PropertyTypeDate},
		{"Due", []string{"January 20, 2027"}, ref.PropertyTypeDate},
		{"Site", []string{"https://a.example", "http://b.example"}, ref.PropertyTypeUrl},
		{"Tags", []string{"red, blue", "green"}, ref.PropertyTypeMultiSelect},
		{"Color", []string{"red", "blue", "red"}, ref.PropertyTypeSelect},
		{"Status", []string{"Todo", "Doing", "Done"}, ref.PropertyTypeStatus},
		// Three distinct values are still a SELECT (COL§7 rule 6).
		{"Note", []string{"one", "two", "three"}, ref.PropertyTypeSelect},
		{"Empty", nil, ref.PropertyTypeText},
		// A mix breaks the numeric/date/URL rules; two distinct values still
		// make a SELECT (COL§7 rule 6).
		{"Mixed", []string{"1", "abc"}, ref.PropertyTypeSelect},
		// NaN and Inf are not numbers (COL§7): the column falls to SELECT.
		{"Count", []string{"1", "NaN"}, ref.PropertyTypeSelect},
		// More than 20 distinct values cannot be a select.
		{"Many", nonEmptyValues(21), ref.PropertyTypeText},
	}

	for _, c := range cases {
		got := inferColumn(keyOf(c.header), c.header, c.values)
		if got.Type != c.want {
			t.Errorf("inferColumn(%q, %v) = %s, want %s", c.header, c.values, got.Type, c.want)
		}
	}

	// b: a value over 100 characters forces TEXT, and a bare comma (not
	// the ", " multi-value join) is not a select or status value.
	long := strings.Repeat("x", 150)
	if got := inferColumn(keyOf("Note"), "Note", []string{long}); got.Type != ref.PropertyTypeText {
		t.Errorf("inferColumn long value = %s, want TEXT", got.Type)
	}
	if got := inferColumn(keyOf("City"), "City", []string{"a,b", "c"}); got.Type != ref.PropertyTypeText {
		t.Errorf("inferColumn bare comma = %s, want TEXT", got.Type)
	}
	if got := inferColumn(keyOf("Status"), "Status", []string{"A,B", "C"}); got.Type != ref.PropertyTypeText {
		t.Errorf("inferColumn status with bare comma = %s, want TEXT", got.Type)
	}
}

// b: MULTI_SELECT inference splits every cell on ", " first, then counts
// the distinct parts and builds options from them — never from whole cells.
func TestInferColumnMultiSelectSplitsParts(t *testing.T) {
	got := inferColumn(keyOf("Labels"), "Labels", []string{"red, blue", "blue", "green"})
	if got.Type != ref.PropertyTypeMultiSelect {
		t.Fatalf("type = %s, want MULTI_SELECT", got.Type)
	}
	want := []string{"red", "blue", "green"} // the parts, in first-seen order
	if len(got.Options) != len(want) {
		t.Fatalf("options = %+v, want %d parts", got.Options, len(want))
	}
	for i, o := range want {
		if got.Options[i].Value != o {
			t.Errorf("options[%d] = %q, want %q", i, got.Options[i].Value, o)
		}
	}

	// A part that cannot be an option (a bare comma inside) stays out of the
	// options; the column is still MULTI_SELECT over its valid parts.
	got = inferColumn(keyOf("Labels"), "Labels", []string{"red, a,b", "blue"})
	if got.Type != ref.PropertyTypeMultiSelect {
		t.Fatalf("type = %s, want MULTI_SELECT", got.Type)
	}
	if len(got.Options) != 2 || got.Options[0].Value != "red" || got.Options[1].Value != "blue" {
		t.Errorf("options = %+v, want red and blue only", got.Options)
	}

	// A column with no ", " separator but a bare comma is TEXT, not SELECT.
	if got := inferColumn(keyOf("City"), "City", []string{"a,b"}); got.Type != ref.PropertyTypeText {
		t.Errorf("type = %s, want TEXT", got.Type)
	}
}

// keyOf derives the import key a header gets with no collisions.
func keyOf(header string) string { return deriveImportKey(header, map[string]bool{}) }

func nonEmptyValues(n int) []string {
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, fmt.Sprintf("value-%d", i))
	}
	return out
}

func TestInferColumnOptionsAndSpecialCases(t *testing.T) {
	col := inferColumn(keyOf("Color"), "Color", []string{"red", "blue", "red"})
	if len(col.Options) != 2 || col.Options[0].Value != "red" {
		t.Errorf("select options = %+v", col.Options)
	}
	status := inferColumn(keyOf("Status"), "Status", []string{"Todo", "Doing"})
	if status.Type != ref.PropertyTypeStatus || len(status.Options) != 2 {
		t.Errorf("status column = %+v", status)
	}
	// A Status column past ten distinct values is a plain select.
	many := nonEmptyValues(11)
	many[0] = "Status-ish"
	header := "Status"
	big := inferColumn(keyOf(header), header, append(many, "extra values here"))
	if big.Type != ref.PropertyTypeSelect {
		t.Errorf("11-value Status column = %s, want SELECT", big.Type)
	}
	// tags is MULTI_SELECT and its options are valid tag names only.
	tags := inferColumn(keyOf("tags"), "tags", []string{"red, blue", "has space, x", "ok#no"})
	if tags.Type != ref.PropertyTypeMultiSelect {
		t.Fatalf("tags column = %s", tags.Type)
	}
	for _, o := range tags.Options {
		if strings.ContainsAny(o.Value, " \t,#") {
			t.Errorf("tag option %q is not a valid tag name", o.Value)
		}
	}
	// NUMBER format: integers get INTEGER, decimals do not.
	if f, ok := numberFormat([]string{"1", "2"}); !ok || f == nil || *f != "INTEGER" {
		t.Errorf("integer format = %v, %v", f, ok)
	}
	if f, ok := numberFormat([]string{"1", "2.5"}); !ok || f != nil {
		t.Errorf("decimal format = %v, %v", f, ok)
	}
}

func TestCoerceCell(t *testing.T) {
	cases := []struct {
		typ  ref.PropertyType
		cell string
		want any
		ok   bool
	}{
		{ref.PropertyTypeCheckbox, "yes", true, true},
		{ref.PropertyTypeCheckbox, "no", false, true},
		{ref.PropertyTypeCheckbox, "maybe", "maybe", false},
		{ref.PropertyTypeNumber, "3", "3", true},
		{ref.PropertyTypeNumber, "2.50", "2.5", true},
		{ref.PropertyTypeNumber, "three", "three", false},
		// NaN and Inf parse as floats but are not import numbers (COL§7).
		{ref.PropertyTypeNumber, "NaN", "NaN", false},
		{ref.PropertyTypeNumber, "+Inf", "+Inf", false},
		{ref.PropertyTypeDate, "January 20, 2027", "2027-01-20", true},
		{ref.PropertyTypeDate, "2027-01-20", "2027-01-20", true},
		{ref.PropertyTypeDate, "soon", "soon", false},
		{ref.PropertyTypeMultiSelect, "", nil, true},
		{ref.PropertyTypeMultiSelect, "solo", []any{"solo"}, true}, // always a list (COL§2)
		{ref.PropertyTypeMultiSelect, "a, b", []any{"a", "b"}, true},
		{ref.PropertyTypeText, "plain", "plain", true},
		{ref.PropertyTypeSelect, "Todo", "Todo", true},
	}
	for _, c := range cases {
		got, ok := coerceCell(c.typ, c.cell)
		if ok != c.ok {
			t.Errorf("coerceCell(%s, %q) ok = %v, want %v", c.typ, c.cell, ok, c.ok)
			continue
		}
		if fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("coerceCell(%s, %q) = %#v, want %#v", c.typ, c.cell, got, c.want)
		}
	}
	// json.Number is gone: NUMBER cells coerce to float64, the canonical
	// jsonb number form.
	if v, _ := coerceCell(ref.PropertyTypeNumber, "3"); true {
		if n, isNum := v.(float64); !isNum || n != 3 {
			t.Errorf("number cell = %#v, want float64(3)", v)
		}
	}
}

func TestDeriveImportKey(t *testing.T) {
	taken := map[string]bool{"title": true, "thicket": true, "status": true}
	if got := deriveImportKey("Due Date", taken); got != "due_date" {
		t.Errorf("key = %q", got)
	}
	if got := deriveImportKey("Status!", taken); got != "status_2" {
		t.Errorf("clash key = %q, want status_2", got)
	}
	if got := deriveImportKey("!!!", taken); got != "property" {
		t.Errorf("fallback key = %q", got)
	}
	if got := deriveImportKey("Title", taken); got != "title_2" {
		t.Errorf("reserved key = %q, want title_2", got)
	}
}

// Headers can share their first 64 characters. The suffix must fit inside the
// key limit, or every candidate equals the taken key and the search never ends.
func TestDeriveImportKeyLongHeadersStayDistinct(t *testing.T) {
	long := strings.Repeat("a", 69)
	keys := make(chan []string, 1)
	go func() {
		taken := map[string]bool{}
		got := []string{}
		for i := 0; i < 11; i++ {
			key := deriveImportKey(fmt.Sprintf("%s%c", long, 'a'+i), taken)
			taken[key] = true
			got = append(got, key)
		}
		keys <- got
	}()
	select {
	case got := <-keys:
		if got[0] != strings.Repeat("a", 64) {
			t.Errorf("first key = %q, want the 64-character base", got[0])
		}
		if want := strings.Repeat("a", 62) + "_2"; got[1] != want {
			t.Errorf("second key = %q, want %q", got[1], want)
		}
		if want := strings.Repeat("a", 61) + "_11"; got[10] != want {
			t.Errorf("eleventh key = %q, want %q", got[10], want)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("deriveImportKey did not return for headers sharing 64 characters")
	}
}

// planFixture is a small collection schema for the plan tests.
func planFixture() Schema {
	return Schema{Properties: []Property{
		{Key: "status", Name: "Status", Type: ref.PropertyTypeStatus,
			Options: []Option{{Value: "Todo", Color: ref.OptionColorGray}}},
		{Key: "due", Name: "Due", Type: ref.PropertyTypeDate},
	}}
}

func TestBuildImportPlanMatching(t *testing.T) {
	idA, idB := uuid.New(), uuid.New()
	existing := []ExistingRow{
		{ID: idA, Title: "Alpha", Properties: map[string]any{"status": "Todo", "due": "2027-01-01"}},
		{ID: idB, Title: "Beta", Properties: map[string]any{}},
	}

	// A file with thicket_id and a quoted comma in the title.
	doc := "thicket_id,Title,Status,Due\n" +
		idA.String() + `,"Alpha, II",Doing,2027-03-01` + "\n" +
		",,Todo,\n" // no id, no title: a new row with a status only
	f, err := parseCSVFile([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := buildImportPlan(f, planFixture(), existing, true)
	if err != nil {
		t.Fatal(err)
	}
	if columnIndex(plan.Columns, columnID) != 0 || columnIndex(plan.Columns, columnTitle) != 1 {
		t.Fatalf("columns = %+v", plan.Columns)
	}
	if len(plan.Entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(plan.Entries))
	}
	first := plan.Entries[0]
	if first.Matched == nil || first.Matched.ID != idA {
		t.Fatalf("line 1 did not match by thicket_id")
	}
	if first.Title != "Alpha, II" {
		t.Errorf("title = %q", first.Title)
	}
	if first.Set["status"] != "Doing" || first.Set["due"] != "2027-03-01" {
		t.Errorf("set = %v", first.Set)
	}
	if len(first.Unset) != 0 || plan.Cleared != 0 {
		t.Errorf("unexpected unsets: %v (%d)", first.Unset, plan.Cleared)
	}

	// Line 2 has no id and no title: a new row carrying only its status.
	second := plan.Entries[1]
	if second.Matched != nil {
		t.Errorf("line 2 matched %+v, want a new row", second.Matched)
	}
	if second.Set["status"] != "Todo" || len(second.Set) != 1 {
		t.Errorf("line 2 set = %v, want just the status", second.Set)
	}
}

func TestBuildImportPlanTitleMatchingAndUnclear(t *testing.T) {
	idA, idB, idDup := uuid.New(), uuid.New(), uuid.New()
	existing := []ExistingRow{
		{ID: idA, Title: "Alpha", Properties: map[string]any{"status": "Todo"}},
		{ID: idB, Title: "Beta", Properties: map[string]any{}},
		{ID: idDup, Title: "Same", Properties: map[string]any{}},
		{ID: uuid.New(), Title: "Same", Properties: map[string]any{}}, // a second "Same"
	}

	// Foreign file: no thicket_id column; matches by unique title. The two
	// "Same" lines are unclear; the unique "alpha" matches case-insensitively.
	doc := "Title,Status\nalpha,Doing\nSame,Todo\nSame,Done\nBeta,\n"
	f, err := parseCSVFile([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := buildImportPlan(f, planFixture(), existing, true)
	if err != nil {
		t.Fatal(err)
	}
	if i := columnIndex(plan.Columns, columnID); i != -1 {
		t.Errorf("thicket index = %d, want -1", i)
	}
	if plan.Entries[0].Matched == nil || plan.Entries[0].Matched.ID != idA {
		t.Errorf("alpha did not match by title")
	}
	if plan.Entries[0].Set["status"] != "Doing" {
		t.Errorf("alpha set = %v", plan.Entries[0].Set)
	}
	if plan.Entries[1].Matched != nil || plan.Entries[2].Matched != nil {
		t.Errorf("ambiguous Same lines matched")
	}
	if len(plan.Unclear) != 2 || plan.Unclear[0] != 2 || plan.Unclear[1] != 3 {
		t.Errorf("unclear = %v, want [2 3]", plan.Unclear)
	}
	// Beta's status cell is blank and Beta stores no status: nothing is
	// cleared and the entry stays a match with no set.
	if plan.Entries[3].Matched == nil || plan.Entries[3].Matched.ID != idB {
		t.Fatalf("beta did not match")
	}
	if plan.Cleared != 0 || len(plan.Entries[3].Unset) != 0 {
		t.Errorf("cleared = %d, unsets = %v", plan.Cleared, plan.Entries[3].Unset)
	}
}

func TestBuildImportPlanBlankCellsClearValues(t *testing.T) {
	idA := uuid.New()
	existing := []ExistingRow{
		{ID: idA, Title: "Alpha", Properties: map[string]any{"status": "Todo", "due": "2027-01-01"}},
	}
	doc := "Title,Status,Due\nAlpha,,\n"
	f, err := parseCSVFile([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := buildImportPlan(f, planFixture(), existing, true)
	if err != nil {
		t.Fatal(err)
	}
	entry := plan.Entries[0]
	if entry.Matched == nil {
		t.Fatal("did not match")
	}
	if len(entry.Unset) != 2 || plan.Cleared != 2 {
		t.Errorf("unsets = %v, cleared = %d, want 2/2", entry.Unset, plan.Cleared)
	}
}

func TestBuildImportPlanNewColumnsAndInvalidCells(t *testing.T) {
	doc := "Title,Tags,Count,Due\n" +
		"Alpha,\"red, blue\",3,2027-01-01\n" +
		"Beta,green,4,soon\n"
	f, err := parseCSVFile([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := buildImportPlan(f, planFixture(), nil, true)
	if err != nil {
		t.Fatal(err)
	}
	// New columns: Tags (multi-select over its values) and Count (all
	// numbers → NUMBER with the INTEGER format).
	wantKeys := map[string]ref.PropertyType{
		"tags":  ref.PropertyTypeMultiSelect,
		"count": ref.PropertyTypeNumber,
	}
	for _, p := range plan.NewProperties {
		want, ok := wantKeys[p.Key]
		if !ok {
			t.Errorf("unexpected new property %q", p.Key)
			continue
		}
		if p.Type != want {
			t.Errorf("%s = %s, want %s", p.Key, p.Type, want)
		}
	}
	if len(plan.NewProperties) != len(wantKeys) {
		t.Errorf("new properties = %v, want %v", plan.NewProperties, wantKeys)
	}

	alpha := plan.Entries[0]
	if alpha.Title != "Alpha" {
		t.Errorf("title = %q", alpha.Title)
	}
	if fmt.Sprint(alpha.Set["tags"]) != fmt.Sprint([]any{"red", "blue"}) {
		t.Errorf("tags = %#v", alpha.Set["tags"])
	}
	if alpha.Set["count"] == nil || fmt.Sprint(alpha.Set["count"]) != "3" {
		t.Errorf("count = %#v", alpha.Set["count"])
	}
	// Beta's Due cell does not fit the DATE property: stored as text and
	// reported (COL§7).
	beta := plan.Entries[1]
	if beta.Set["due"] != "soon" {
		t.Errorf("invalid cell = %#v, want the text", beta.Set["due"])
	}
	if len(beta.Invalid) != 1 || beta.Invalid[0].Column != "Due" || beta.Invalid[0].Line != 2 || beta.Invalid[0].Value != "soon" {
		t.Errorf("invalid report = %+v", beta.Invalid)
	}
}

func TestBuildImportPlanTitleFallback(t *testing.T) {
	// No Title header: the first column that matches no property feeds the
	// title — thicket_id is not a candidate.
	doc := "thicket_id,Notes,Status\nx1,hello,Todo\n"
	f, err := parseCSVFile([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := buildImportPlan(f, planFixture(), nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if i := columnIndex(plan.Columns, columnTitle); i != 1 {
		t.Errorf("title index = %d, want 1", i)
	}
	if plan.Entries[0].Title != "hello" {
		t.Errorf("title = %q, want hello", plan.Entries[0].Title)
	}
	// The fallback title column is not a property, so nothing new is
	// inferred here: Status matches the schema, thicket_id matches rows.
	if len(plan.NewProperties) != 0 {
		t.Errorf("new properties = %v, want none", plan.NewProperties)
	}
}

// importedSchema plans the CSV into an empty collection and returns the schema
// the import job would save; the job fails when that is not valid.
func importedSchema(t *testing.T, doc string) Schema {
	t.Helper()
	f, err := parseCSVFile([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := buildImportPlan(f, Schema{}, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	schema := Schema{Properties: plan.NewProperties}
	if err := Validate(&schema); err != nil {
		t.Errorf("the planned schema is refused: %v", err)
	}
	return schema
}

func TestBuildImportPlanCutsNamesByCharacters(t *testing.T) {
	schema := importedSchema(t, "Title,"+strings.Repeat("é", 120)+"\nOne,x\n")
	if got, want := schema.Properties[0].Name, strings.Repeat("é", 100); got != want {
		t.Errorf("name = %q, want 100 characters", got)
	}
}

func propertyNames(s Schema) []string {
	names := make([]string, len(s.Properties))
	for i, p := range s.Properties {
		names[i] = p.Name
	}
	return names
}

func TestBuildImportPlanNamesStayDistinct(t *testing.T) {
	long := strings.Repeat("a", 100)
	for _, tc := range []struct {
		name, header string
		want         []string
	}{
		{"unnamed columns", "Title,,", []string{"Property", "Property 2"}},
		{"an unnamed column before a taken name", "Title,,,Property 2", []string{"Property", "Property 3", "Property 2"}},
		{"names equal after the cut", "Title," + long + "b," + long + "c", []string{long, long[:98] + " 2"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := "One" + strings.Repeat(",x", strings.Count(tc.header, ","))
			got := propertyNames(importedSchema(t, tc.header+"\n"+row+"\n"))
			if !slices.Equal(got, tc.want) {
				t.Errorf("names = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestBuildImportPlanEmptyTagsColumn(t *testing.T) {
	schema := importedSchema(t, "Title,tags\nOne,\n")
	if got := schema.Properties[0].Type; got != ref.PropertyTypeMultiSelect {
		t.Errorf("type = %s, want MULTI_SELECT", got)
	}
}

func TestPlanColumnsRoles(t *testing.T) {
	f := csvFile{
		headers: []string{"", " Thicket_ID ", "STATUS", "Notes", "", "Extra"},
		records: [][]string{{"", "", "Todo", "hello", "unnamed", "x"}},
	}
	want := []columnRole{columnIgnored, columnID, columnExisting, columnTitle, columnNew, columnNew}
	for i, col := range planColumns(f, planFixture()) {
		if col.Role != want[i] {
			t.Errorf("column %d %q has role %d, want %d", i, col.Header, col.Role, want[i])
		}
		if hasProp := col.Prop.Key != ""; hasProp != (col.Role == columnExisting || col.Role == columnNew) {
			t.Errorf("column %d has role %d and property %q", i, col.Role, col.Prop.Key)
		}
	}
}
