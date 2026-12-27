//go:build integration

package collection_test

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/flungster/thicket/apps/api/internal/collection"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// --- helpers ---

// seeded is one collection with a schema and rows, ready for compiled-query
// tests.
type seeded struct {
	f      *fixture
	pageID uuid.UUID
}

func seed(t *testing.T, props []collection.Property, rows ...map[string]any) seeded {
	t.Helper()
	f := newFixture(t)
	pageID := f.newPage(t, "Col", nil)
	if _, _, err := f.svc.Convert(f.ctx, f.actor, pageID); err != nil {
		t.Fatalf("convert: %v", err)
	}
	v := 1
	if _, _, _, err := f.svc.PutSchema(f.ctx, f.actor, pageID, &v,
		collection.PutInput{Schema: collection.Schema{Properties: props}}); err != nil {
		t.Fatalf("put schema: %v", err)
	}
	for _, props := range rows {
		row := f.newPage(t, fmt.Sprint(props["__title"]), &pageID)
		clean := map[string]any{}
		for k, val := range props {
			if k != "__title" {
				clean[k] = val
			}
		}
		if len(clean) > 0 {
			setProps(t, f, row, clean)
		}
	}
	return seeded{f: f, pageID: pageID}
}

// run compiles def against the schema and returns the titles it selects.
func (s seeded) run(t *testing.T, def string, opts collection.QueryOpts) []string {
	t.Helper()
	schema, err := collection.ParseSchema(mustSchema(t, s))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := collection.ParseViewDefinition([]byte(def), ref.ViewTypeTable)
	if err != nil {
		t.Fatalf("parse definition %s: %v", def, err)
	}
	opts.ParentID = pgutil.UUID(s.pageID)
	if opts.Limit == 0 {
		opts.Limit = 200
	}
	q, err := collection.BuildRowsQuery(parsed, schema, opts)
	if err != nil {
		t.Fatalf("compile %s: %v", def, err)
	}
	return s.query(t, q)
}

// mustSchema reads the stored schema document back out of the DB.
func mustSchema(t *testing.T, s seeded) []byte {
	t.Helper()
	row, err := db.New(s.f.pool).GetLiveCollectionSchemaByPage(s.f.ctx, pgutil.UUID(s.pageID))
	if err != nil {
		t.Fatal(err)
	}
	return row.Schema
}

// query runs a compiled query inside a transaction with the 5 s statement
// timeout (COL§4 rule 7) and returns the row titles in order.
func (s seeded) query(t *testing.T, q collection.BuiltQuery) []string {
	t.Helper()
	tx, err := s.f.pool.Begin(s.f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(s.f.ctx) }()
	if _, err := tx.Exec(s.f.ctx, "SET LOCAL statement_timeout = '5s'"); err != nil {
		t.Fatal(err)
	}
	// Only the title column is needed; rebuild the select list around it.
	fromIdx := strings.Index(q.SQL, " FROM pages p ")
	sqlText := "SELECT p.title" + q.SQL[fromIdx:]
	rows, err := tx.Query(s.f.ctx, sqlText, q.Args...)
	if err != nil {
		t.Fatalf("query: %v\nSQL: %s\nargs: %#v", err, q.SQL, q.Args)
	}
	defer rows.Close()
	titles := []string{}
	for rows.Next() {
		var title string
		if err := rows.Scan(&title); err != nil {
			t.Fatal(err)
		}
		titles = append(titles, title)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return titles
}

func sameUnordered(a, b []string) bool {
	as, bs := slices.Clone(a), slices.Clone(b)
	sort.Strings(as)
	sort.Strings(bs)
	return reflect.DeepEqual(as, bs)
}

// --- the type × operator matrix (COL§4 rule 8) ---

func TestFilterMatrixText(t *testing.T) {
	t.Parallel()
	s := seed(t,
		[]collection.Property{{Key: "note", Name: "Note", Type: ref.PropertyTypeText}},
		map[string]any{"__title": "alpha", "note": "alpha text"},
		map[string]any{"__title": "beta", "note": "beta"},
		map[string]any{"__title": "empty-str", "note": ""},
		map[string]any{"__title": "missing"},
	)
	tests := []struct {
		def  string
		want []string
	}{
		{`{"filter":{"property":"note","op":"EQ","value":"beta"}}`, []string{"beta"}},
		// NEQ also matches rows where the value is empty (COL§3).
		{`{"filter":{"property":"note","op":"NEQ","value":"beta"}}`, []string{"alpha", "empty-str", "missing"}},
		{`{"filter":{"property":"note","op":"CONTAINS","value":"ETA"}}`, []string{"beta"}},
		{`{"filter":{"property":"note","op":"NOT_CONTAINS","value":"ETA"}}`, []string{"alpha", "empty-str", "missing"}},
		{`{"filter":{"property":"note","op":"STARTS_WITH","value":"alp"}}`, []string{"alpha"}},
		{`{"filter":{"property":"note","op":"IS_EMPTY"}}`, []string{"empty-str", "missing"}},
		{`{"filter":{"property":"note","op":"IS_NOT_EMPTY"}}`, []string{"alpha", "beta"}},
	}
	for _, tc := range tests {
		got := s.run(t, tc.def, collection.QueryOpts{})
		if !sameUnordered(got, tc.want) {
			t.Errorf("%s\n got %v\nwant %v", tc.def, got, tc.want)
		}
	}
}

func TestFilterMatrixUrl(t *testing.T) {
	t.Parallel()
	s := seed(t,
		[]collection.Property{{Key: "link", Name: "Link", Type: ref.PropertyTypeUrl}},
		map[string]any{"__title": "alpha", "link": "https://example.com/alpha"},
		map[string]any{"__title": "beta", "link": "https://other.io/beta"},
		map[string]any{"__title": "empty-str", "link": ""},
		map[string]any{"__title": "invalid", "link": 42}, // wrong type: kept (COL§2.1), only IS_NOT_EMPTY sees it
		map[string]any{"__title": "missing"},
	)
	tests := []struct {
		def  string
		want []string
	}{
		{`{"filter":{"property":"link","op":"EQ","value":"https://other.io/beta"}}`, []string{"beta"}},
		{`{"filter":{"property":"link","op":"NEQ","value":"https://other.io/beta"}}`, []string{"alpha", "empty-str", "invalid", "missing"}},
		{`{"filter":{"property":"link","op":"CONTAINS","value":"OTHER.IO"}}`, []string{"beta"}},
		{`{"filter":{"property":"link","op":"NOT_CONTAINS","value":"OTHER.IO"}}`, []string{"alpha", "empty-str", "invalid", "missing"}},
		{`{"filter":{"property":"link","op":"STARTS_WITH","value":"https://example"}}`, []string{"alpha"}},
		{`{"filter":{"property":"link","op":"IS_EMPTY"}}`, []string{"empty-str", "missing"}},
		{`{"filter":{"property":"link","op":"IS_NOT_EMPTY"}}`, []string{"alpha", "beta", "invalid"}},
	}
	for _, tc := range tests {
		got := s.run(t, tc.def, collection.QueryOpts{})
		if !sameUnordered(got, tc.want) {
			t.Errorf("%s\n got %v\nwant %v", tc.def, got, tc.want)
		}
	}
}

func TestFilterMatrixNumber(t *testing.T) {
	t.Parallel()
	s := seed(t,
		[]collection.Property{{Key: "estimate", Name: "Estimate", Type: ref.PropertyTypeNumber}},
		map[string]any{"__title": "three", "estimate": 3},
		map[string]any{"__title": "half", "estimate": 2.5},
		map[string]any{"__title": "invalid", "estimate": "abc"},
		map[string]any{"__title": "missing"},
	)
	tests := []struct {
		def  string
		want []string
	}{
		{`{"filter":{"property":"estimate","op":"EQ","value":3}}`, []string{"three"}},
		{`{"filter":{"property":"estimate","op":"NEQ","value":3}}`, []string{"half", "invalid", "missing"}},
		{`{"filter":{"property":"estimate","op":"GT","value":2}}`, []string{"three", "half"}},
		{`{"filter":{"property":"estimate","op":"GTE","value":2.5}}`, []string{"three", "half"}},
		{`{"filter":{"property":"estimate","op":"LT","value":3}}`, []string{"half"}},
		{`{"filter":{"property":"estimate","op":"LTE","value":3}}`, []string{"three", "half"}},
		{`{"filter":{"property":"estimate","op":"IS_EMPTY"}}`, []string{"missing"}},
		{`{"filter":{"property":"estimate","op":"IS_NOT_EMPTY"}}`, []string{"three", "half", "invalid"}},
	}
	for _, tc := range tests {
		got := s.run(t, tc.def, collection.QueryOpts{})
		if !sameUnordered(got, tc.want) {
			t.Errorf("%s\n got %v\nwant %v", tc.def, got, tc.want)
		}
	}
}

func TestFilterMatrixDate(t *testing.T) {
	t.Parallel()
	today := time.Now().UTC()
	day := func(n int) string { return today.AddDate(0, 0, n).Format("2006-01-02") }
	s := seed(t,
		[]collection.Property{{Key: "due", Name: "Due", Type: ref.PropertyTypeDate}},
		map[string]any{"__title": "early", "due": day(-10)},
		map[string]any{"__title": "late", "due": day(10)},
		map[string]any{"__title": "rfc", "due": today.Format("2006-01-02") + "T10:00:00Z"},
		map[string]any{"__title": "invalid", "due": "2027-13-45"},
		map[string]any{"__title": "missing"},
		map[string]any{"__title": "today", "due": day(0)},
	)
	tests := []struct {
		def  string
		want []string
	}{
		{`{"filter":{"property":"due","op":"EQ","value":"` + day(-10) + `"}}`, []string{"early"}},
		// The RFC datetime stores its first 10 characters as the date.
		{`{"filter":{"property":"due","op":"GT","value":"` + day(-5) + `"}}`, []string{"late", "rfc", "today"}},
		{`{"filter":{"property":"due","op":"GTE","value":"` + day(0) + `"}}`, []string{"late", "rfc", "today"}},
		{`{"filter":{"property":"due","op":"LT","value":"` + day(5) + `"}}`, []string{"early", "rfc", "today"}},
		{`{"filter":{"property":"due","op":"LTE","value":"` + day(-5) + `"}}`, []string{"early"}},
		{`{"filter":{"property":"due","op":"IS_EMPTY"}}`, []string{"missing"}},
		{`{"filter":{"property":"due","op":"IS_NOT_EMPTY"}}`, []string{"early", "late", "rfc", "invalid", "today"}},
		// Relative tokens resolve in the time zone sent with the query.
		{`{"filter":{"property":"due","op":"EQ","value":"TODAY"}}`, []string{"rfc", "today"}},
		{`{"filter":{"property":"due","op":"LT","value":"TODAY"}}`, []string{"early"}},
	}
	for _, tc := range tests {
		got := s.run(t, tc.def, collection.QueryOpts{TZ: time.UTC})
		if !sameUnordered(got, tc.want) {
			t.Errorf("%s\n got %v\nwant %v", tc.def, got, tc.want)
		}
	}
}

func TestFilterMatrixSelectStatusPerson(t *testing.T) {
	t.Parallel()
	s := seed(t,
		[]collection.Property{
			{Key: "status", Name: "Status", Type: ref.PropertyTypeStatus, Options: []collection.Option{
				{Value: "Todo", Color: ref.OptionColorGray}}},
			{Key: "owner", Name: "Owner", Type: ref.PropertyTypePerson},
		},
		map[string]any{"__title": "todo", "status": "Todo", "owner": "ann"},
		map[string]any{"__title": "doing", "status": "Doing"},
		map[string]any{"__title": "greyed", "status": "Removed"},
		map[string]any{"__title": "missing"},
		map[string]any{"__title": "list-owner", "owner": []any{"ann", "bob"}},
	)
	tests := []struct {
		def  string
		want []string
	}{
		{`{"filter":{"property":"status","op":"EQ","value":"Todo"}}`, []string{"todo"}},
		// NEQ and NOT_IN also match rows where the value is empty (COL§3):
		// "missing" and "list-owner" carry no status.
		{`{"filter":{"property":"status","op":"NEQ","value":"Todo"}}`, []string{"doing", "greyed", "missing", "list-owner"}},
		{`{"filter":{"property":"status","op":"IN","value":["Todo","Doing"]}}`, []string{"todo", "doing"}},
		{`{"filter":{"property":"status","op":"NOT_IN","value":["Todo"]}}`, []string{"doing", "greyed", "missing", "list-owner"}},
		{`{"filter":{"property":"status","op":"IS_EMPTY"}}`, []string{"missing", "list-owner"}},
		{`{"filter":{"property":"status","op":"IS_NOT_EMPTY"}}`, []string{"todo", "doing", "greyed"}},
		// PERSON: a stored list matches when any entry matches.
		{`{"filter":{"property":"owner","op":"EQ","value":"ann"}}`, []string{"todo", "list-owner"}},
		{`{"filter":{"property":"owner","op":"NEQ","value":"ann"}}`, []string{"doing", "greyed", "missing"}},
		{`{"filter":{"property":"owner","op":"IN","value":["bob"]}}`, []string{"list-owner"}},
		// NOT_IN excludes every row carrying the entry, and keeps empty ones (COL§3).
		{`{"filter":{"property":"owner","op":"NOT_IN","value":["ann"]}}`, []string{"doing", "greyed", "missing"}},
		{`{"filter":{"property":"owner","op":"IS_EMPTY"}}`, []string{"doing", "greyed", "missing"}},
		{`{"filter":{"property":"owner","op":"IS_NOT_EMPTY"}}`, []string{"todo", "list-owner"}},
	}
	for _, tc := range tests {
		got := s.run(t, tc.def, collection.QueryOpts{})
		if !sameUnordered(got, tc.want) {
			t.Errorf("%s\n got %v\nwant %v", tc.def, got, tc.want)
		}
	}
}

func TestFilterMatrixMultiSelect(t *testing.T) {
	t.Parallel()
	s := seed(t,
		[]collection.Property{{Key: "tags", Name: "Tags", Type: ref.PropertyTypeMultiSelect}},
		map[string]any{"__title": "ab", "tags": []any{"a", "b"}},
		map[string]any{"__title": "c", "tags": []any{"c"}},
		map[string]any{"__title": "empty-list", "tags": []any{}},
		map[string]any{"__title": "missing"},
	)
	tests := []struct {
		def  string
		want []string
	}{
		{`{"filter":{"property":"tags","op":"CONTAINS","value":"a"}}`, []string{"ab"}},
		{`{"filter":{"property":"tags","op":"NOT_CONTAINS","value":"a"}}`, []string{"c", "empty-list", "missing"}},
		{`{"filter":{"property":"tags","op":"IN","value":["a","c"]}}`, []string{"ab", "c"}},
		{`{"filter":{"property":"tags","op":"IS_EMPTY"}}`, []string{"empty-list", "missing"}},
		{`{"filter":{"property":"tags","op":"IS_NOT_EMPTY"}}`, []string{"ab", "c"}},
	}
	for _, tc := range tests {
		got := s.run(t, tc.def, collection.QueryOpts{})
		if !sameUnordered(got, tc.want) {
			t.Errorf("%s\n got %v\nwant %v", tc.def, got, tc.want)
		}
	}
}

func TestFilterMatrixCheckboxAndPageLink(t *testing.T) {
	t.Parallel()
	target := uuid.New()
	s := seed(t,
		[]collection.Property{
			{Key: "done", Name: "Done", Type: ref.PropertyTypeCheckbox},
			{Key: "related", Name: "Related", Type: ref.PropertyTypePageLink},
		},
		map[string]any{"__title": "checked", "done": true, "related": "[[T|" + target.String() + "]]"},
		map[string]any{"__title": "unchecked", "done": false},
		map[string]any{"__title": "missing"},
	)
	tests := []struct {
		def  string
		want []string
	}{
		{`{"filter":{"property":"done","op":"EQ","value":true}}`, []string{"checked"}},
		// EQ false also matches a missing value (COL§3).
		{`{"filter":{"property":"done","op":"EQ","value":false}}`, []string{"unchecked", "missing"}},
		{`{"filter":{"property":"related","op":"CONTAINS","value":"` + target.String() + `"}}`, []string{"checked"}},
		{`{"filter":{"property":"related","op":"IS_EMPTY"}}`, []string{"unchecked", "missing"}},
		{`{"filter":{"property":"related","op":"IS_NOT_EMPTY"}}`, []string{"checked"}},
	}
	for _, tc := range tests {
		got := s.run(t, tc.def, collection.QueryOpts{})
		if !sameUnordered(got, tc.want) {
			t.Errorf("%s\n got %v\nwant %v", tc.def, got, tc.want)
		}
	}
}

func TestFilterMatrixTitle(t *testing.T) {
	t.Parallel()
	s := seed(t, nil)
	// The seed above has no rows; add titled children.
	for _, title := range []string{"Replace switch", "beta", ""} {
		row := s.f.newPage(t, title, &s.pageID)
		_ = row
	}
	tests := []struct {
		def  string
		want []string
	}{
		{`{"filter":{"property":"title","op":"EQ","value":"beta"}}`, []string{"beta"}},
		// NEQ also matches the empty title (COL§3).
		{`{"filter":{"property":"title","op":"NEQ","value":"beta"}}`, []string{"Replace switch", ""}},
		{`{"filter":{"property":"title","op":"CONTAINS","value":"replace"}}`, []string{"Replace switch"}},
		{`{"filter":{"property":"title","op":"NOT_CONTAINS","value":"replace"}}`, []string{"beta", ""}},
		{`{"filter":{"property":"title","op":"STARTS_WITH","value":"b"}}`, []string{"beta"}},
		{`{"filter":{"property":"title","op":"IS_EMPTY"}}`, []string{""}},
	}
	for _, tc := range tests {
		got := s.run(t, tc.def, collection.QueryOpts{})
		if !sameUnordered(got, tc.want) {
			t.Errorf("%s\n got %v\nwant %v", tc.def, got, tc.want)
		}
	}
}

func TestFilterTree(t *testing.T) {
	t.Parallel()
	s := seed(t,
		[]collection.Property{
			{Key: "status", Name: "Status", Type: ref.PropertyTypeStatus},
			{Key: "owner", Name: "Owner", Type: ref.PropertyTypePerson},
		},
		map[string]any{"__title": "a", "status": "Todo", "owner": "ann"},
		map[string]any{"__title": "b", "status": "Doing", "owner": "bob"},
		map[string]any{"__title": "c", "owner": "ann"},
	)
	def := `{"filter":{"and":[
		{"property":"status","op":"NEQ","value":"Done"},
		{"or":[{"property":"owner","op":"EQ","value":"ann"},{"property":"owner","op":"IS_EMPTY"}]}
	]}}`
	got := s.run(t, def, collection.QueryOpts{})
	if !sameUnordered(got, []string{"a", "c"}) {
		t.Errorf("tree filter: got %v, want [a c]", got)
	}
}

// --- injection (COL§4 rule 8) ---

func TestInjectionIsData(t *testing.T) {
	t.Parallel()
	evil := `O'Brien'; DROP TABLE pages; -- $1`
	s := seed(t,
		[]collection.Property{{Key: "st", Name: "St", Type: ref.PropertyTypeText}},
		map[string]any{"__title": "r1", "st": evil},
		map[string]any{"__title": "r2", "st": "normal"},
	)
	// The stored value matches its own CONTAINS/EQ verbatim; nothing else
	// does, and the query neither errors nor damages the table.
	got := s.run(t, fmt.Sprintf(`{"filter":{"property":"st","op":"CONTAINS","value":%q}}`, evil), collection.QueryOpts{})
	if !sameUnordered(got, []string{"r1"}) {
		t.Errorf("injection CONTAINS: got %v", got)
	}
	got = s.run(t, fmt.Sprintf(`{"filter":{"property":"st","op":"EQ","value":%q}}`, evil), collection.QueryOpts{})
	if !sameUnordered(got, []string{"r1"}) {
		t.Errorf("injection EQ: got %v", got)
	}
	// A hostile property key is a validation failure, not SQL.
	if err := compileOnly(t, s, `{"filter":{"property":"st'); DROP TABLE pages; --","op":"EQ","value":"x"}}`); err == nil {
		t.Error("a hostile key must be rejected")
	}
	var count int
	if err := s.f.pool.QueryRow(s.f.ctx, "SELECT count(*) FROM pages").Scan(&count); err != nil {
		t.Fatalf("pages table gone: %v", err)
	}
}

func compileOnly(t *testing.T, s seeded, def string) error {
	t.Helper()
	schema, err := collection.ParseSchema(mustSchema(t, s))
	if err != nil {
		return err
	}
	parsed, err := collection.ParseViewDefinition([]byte(def), ref.ViewTypeTable)
	if err != nil {
		return err
	}
	_, err = collection.BuildRowsQuery(parsed, schema, collection.QueryOpts{ParentID: pgutil.UUID(s.pageID)})
	return err
}

// --- sort, invalid values and keyset pagination ---

func TestSortPutsInvalidAndEmptyLast(t *testing.T) {
	t.Parallel()
	s := seed(t,
		[]collection.Property{{Key: "estimate", Name: "Estimate", Type: ref.PropertyTypeNumber}},
		map[string]any{"__title": "three", "estimate": 3},
		map[string]any{"__title": "half", "estimate": 2.5},
		map[string]any{"__title": "invalid", "estimate": "abc"},
		map[string]any{"__title": "missing"},
	)
	asc := s.run(t, `{"sort":[{"property":"estimate","direction":"ASC"}]}`, collection.QueryOpts{})
	want := []string{"half", "three", "invalid", "missing"}
	if !sameUnordered(asc, want) {
		t.Errorf("ASC: got %v", asc)
	}
	if asc[0] != "half" || asc[1] != "three" {
		t.Errorf("ASC order: got %v", asc)
	}
	desc := s.run(t, `{"sort":[{"property":"estimate","direction":"DESC"}]}`, collection.QueryOpts{})
	if desc[0] != "three" || desc[1] != "half" {
		t.Errorf("DESC order: got %v", desc)
	}
	// Invalid and empty values sort last in both directions (COL§3).
	if !sameUnordered(desc[2:], []string{"invalid", "missing"}) {
		t.Errorf("DESC tail must hold invalid and empty: %v", desc)
	}
}

// TestSortEmptyTextLastBothWays is R6-F30: in a TEXT column "" and wrong-type
// values sit after every valid value, in ASC and DESC; one-row pages walk the
// same order (the cursor mirrors the sort expression).
func TestSortEmptyTextLastBothWays(t *testing.T) {
	t.Parallel()
	s := seed(t,
		[]collection.Property{{Key: "v", Name: "V", Type: ref.PropertyTypeText}},
		map[string]any{"__title": "a-row", "v": "a"},
		map[string]any{"__title": "b-row", "v": "b"},
		map[string]any{"__title": "empty-row", "v": ""},
		map[string]any{"__title": "missing-row"},
		map[string]any{"__title": "number-row", "v": 5},
	)

	def := `{"sort":[{"property":"v","direction":"ASC"}]}`
	fullAsc := s.run(t, def, collection.QueryOpts{})
	if fullAsc[0] != "a-row" || fullAsc[1] != "b-row" {
		t.Errorf("ASC: a and b come first, got %v", fullAsc)
	}

	defDesc := `{"sort":[{"property":"v","direction":"DESC"}]}`
	fullDesc := s.run(t, defDesc, collection.QueryOpts{})
	if fullDesc[0] != "b-row" || fullDesc[1] != "a-row" {
		t.Errorf("DESC: b and a come first, got %v", fullDesc)
	}

	// One row per page through the service in both directions: every NextCursor
	// must continue exactly where ORDER BY left off, empty values included. (R6-F53)
	walk := func(def string) []string {
		var walked []string
		cursor := "" // the first page has no cursor.
		for len(walked) < 5 {
			result, err := s.f.svc.Query(s.f.ctx, s.f.actor, s.pageID, collection.QueryInput{
				Definition: json.RawMessage(def), Limit: 1, Cursor: cursor,
			})
			if err != nil {
				t.Fatalf("page %d: %v", len(walked)+1, err)
			}
			if len(result.Rows) == 0 {
				break // the pages are exhausted.
			}
			walked = append(walked, result.Rows[0].Title)
			if result.NextCursor == "" { // the last page carries no cursor.
				break
			}
			cursor = result.NextCursor
		} // the loop bound (5) is the row count, so it always ends.
		return walked
	}

	if got := walk(def); !slices.Equal(got, fullAsc) {
		t.Errorf("ASC limit-1 walk = %v, want the same order as one page: %v", got, fullAsc)
	}
	if got := walk(defDesc); !slices.Equal(got, fullDesc) {
		t.Errorf("DESC limit-1 walk = %v, want the same order as one page: %v", got, fullDesc)
	}
}

func TestKeysetPaginationWalksAllRows(t *testing.T) {
	t.Parallel()
	s := seed(t,
		[]collection.Property{{Key: "estimate", Name: "Estimate", Type: ref.PropertyTypeNumber}},
		map[string]any{"__title": "r1", "estimate": 3},
		map[string]any{"__title": "r2", "estimate": 2.5},
		map[string]any{"__title": "r3", "estimate": 10},
		map[string]any{"__title": "r4", "estimate": 1},
		map[string]any{"__title": "r5"},
	)
	def := `{"sort":[{"property":"estimate","direction":"ASC"}]}`
	full := s.run(t, def, collection.QueryOpts{})
	if len(full) != 5 {
		t.Fatalf("full = %v", full)
	}

	// Walk the pages two at a time, carrying the cursor of the last row.
	var collected []string
	cursor := []byte(nil)
	for page := 0; page < 3; page++ {
		schema, _ := collection.ParseSchema(mustSchema(t, s))
		parsed, err := collection.ParseViewDefinition([]byte(def), ref.ViewTypeTable)
		if err != nil {
			t.Fatal(err)
		}
		q, err := collection.BuildRowsQuery(parsed, schema, collection.QueryOpts{
			ParentID: pgutil.UUID(s.pageID), Limit: 2, Cursor: cursor,
		})
		if err != nil {
			t.Fatal(err)
		}
		titles := s.query(t, q)
		if len(titles) == 0 {
			break
		}
		collected = append(collected, titles...)
		// Build the next cursor from the last row of this page.
		cursor = cursorFor(t, s, titles[len(titles)-1])
		if len(titles) < 2 {
			break
		}
	}
	if !sameUnordered(collected, full) {
		t.Errorf("keyset walk: got %v, want %v", collected, full)
	}
}

// cursorFor encodes (sort value, position, id) of the row with the given
// title, read straight from the row.
func cursorFor(t *testing.T, s seeded, title string) []byte {
	t.Helper()
	tx, err := s.f.pool.Begin(s.f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(s.f.ctx) }()
	var value any
	var position string
	var id uuid.UUID
	err = tx.QueryRow(s.f.ctx, `SELECT properties -> 'estimate', position, id FROM pages
		WHERE parent_id = $1 AND deleted_at IS NULL AND title = $2`,
		pgutil.UUID(s.pageID), title).Scan(&value, &position, &id)
	if err != nil {
		t.Fatalf("cursor row %q: %v", title, err)
	}
	cursor, err := collection.EncodeCursor(value, position, id.String())
	if err != nil {
		t.Fatal(err)
	}
	return cursor
}

// --- groups (COL§3.1, COL§4 rule 9) ---

func TestGroupTotalsAndGroupRows(t *testing.T) {
	t.Parallel()
	s := seed(t,
		[]collection.Property{
			{Key: "status", Name: "Status", Type: ref.PropertyTypeStatus},
			{Key: "done", Name: "Done", Type: ref.PropertyTypeCheckbox},
		},
		map[string]any{"__title": "a", "status": "Todo", "done": true},
		map[string]any{"__title": "b", "status": "Todo"},
		map[string]any{"__title": "c", "status": "Doing"},
		map[string]any{"__title": "d"},
	)
	schema, err := collection.ParseSchema(mustSchema(t, s))
	if err != nil {
		t.Fatal(err)
	}
	def, err := collection.ParseViewDefinition([]byte(`{"groupBy":"status"}`), ref.ViewTypeTable)
	if err != nil {
		t.Fatal(err)
	}
	totals, err := collection.BuildGroupTotalsQuery(def, schema, collection.QueryOpts{ParentID: pgutil.UUID(s.pageID)})
	if err != nil {
		t.Fatal(err)
	}
	tx, err := s.f.pool.Begin(s.f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(s.f.ctx) }()
	rows, err := tx.Query(s.f.ctx, totals.SQL, totals.Args...)
	if err != nil {
		t.Fatalf("totals: %v", err)
	}
	gotTotals := map[string]int{}
	for rows.Next() {
		var value *string
		var total int
		if err := rows.Scan(&value, &total); err != nil {
			t.Fatal(err)
		}
		key := "<none>"
		if value != nil {
			key = *value
		}
		gotTotals[key] = total
	}
	rows.Close()
	wantTotals := map[string]int{"Todo": 2, "Doing": 1, "<none>": 1}
	if !reflect.DeepEqual(gotTotals, wantTotals) {
		t.Errorf("totals = %v, want %v", gotTotals, wantTotals)
	}

	// The rows of one group use the same compiler with the group as a
	// condition (COL§4 rule 9).
	got := s.run(t, `{"groupBy":"status"}`, collection.QueryOpts{
		Group: &collection.GroupCond{Key: "status", Value: "Todo"},
	})
	if !sameUnordered(got, []string{"a", "b"}) {
		t.Errorf("Todo group: got %v", got)
	}
	// The "No value" group includes rows without the property.
	got = s.run(t, `{"groupBy":"status"}`, collection.QueryOpts{
		Group: &collection.GroupCond{Key: "status", Value: nil},
	})
	if !sameUnordered(got, []string{"d"}) {
		t.Errorf("No value group: got %v", got)
	}

	// CHECKBOX groups into true/false, with missing counting as false.
	checkDef, err := collection.ParseViewDefinition([]byte(`{"groupBy":"done"}`), ref.ViewTypeTable)
	if err != nil {
		t.Fatal(err)
	}
	checkTotals, err := collection.BuildGroupTotalsQuery(checkDef, schema, collection.QueryOpts{ParentID: pgutil.UUID(s.pageID)})
	if err != nil {
		t.Fatal(err)
	}
	rows2, err := tx.Query(s.f.ctx, checkTotals.SQL, checkTotals.Args...)
	if err != nil {
		t.Fatal(err)
	}
	gotCheck := map[string]int{}
	for rows2.Next() {
		var value string
		var total int
		if err := rows2.Scan(&value, &total); err != nil {
			t.Fatal(err)
		}
		gotCheck[value] = total
	}
	rows2.Close()
	if !reflect.DeepEqual(gotCheck, map[string]int{"true": 1, "false": 3}) {
		t.Errorf("checkbox totals = %v", gotCheck)
	}
}

// --- index use (COL§4 rule 4, M5-T03 done-when) ---

func TestEqualityFilterUsesContainmentIndex(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	pageID := f.newPage(t, "Big", nil)
	if _, _, err := f.svc.Convert(f.ctx, f.actor, pageID); err != nil {
		t.Fatal(err)
	}
	v := 1
	if _, _, _, err := f.svc.PutSchema(f.ctx, f.actor, pageID, &v, collection.PutInput{
		Schema: collection.Schema{Properties: []collection.Property{
			{Key: "status", Name: "Status", Type: ref.PropertyTypeStatus, Options: []collection.Option{
				{Value: "Todo", Color: ref.OptionColorGray},
				{Value: "Done", Color: ref.OptionColorGreen},
			}},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	// Seed 5,000 rows in one statement: 100 Todo, the rest Done.
	const n = 5000
	values := make([]string, 0, n)
	for i := 0; i < n; i++ {
		status := "Done"
		if i%50 == 0 {
			status = "Todo"
		}
		values = append(values, fmt.Sprintf(
			"($1, $2, 'p%06d', 'row %d', '%s'::jsonb, '')", i, i, `{"status": "`+status+`"}`))
	}
	insertSQL := `INSERT INTO pages (space_id, parent_id, position, title, properties, frontmatter_raw)
		 VALUES ` + strings.Join(values, ",")
	if _, err := f.pool.Exec(f.ctx, insertSQL, pgutil.UUID(f.spaceI), pgutil.UUID(pageID)); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := f.pool.Exec(f.ctx, "ANALYZE pages"); err != nil {
		t.Fatal(err)
	}

	schema, err := collection.ParseSchema(mustSchema(t, seeded{f: f, pageID: pageID}))
	if err != nil {
		t.Fatal(err)
	}
	def, err := collection.ParseViewDefinition(
		[]byte(`{"filter":{"property":"status","op":"EQ","value":"Todo"}}`), ref.ViewTypeTable)
	if err != nil {
		t.Fatal(err)
	}
	q, err := collection.BuildRowsQuery(def, schema, collection.QueryOpts{
		ParentID: pgutil.UUID(pageID), Limit: 50,
	})
	if err != nil {
		t.Fatal(err)
	}
	explainSQL := "EXPLAIN " + q.SQL
	plan, err := planText(f.ctx, f, explainSQL, q.Args)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("plan:\n%s", plan)
	if !strings.Contains(plan, "pages_properties_idx") {
		t.Errorf("equality filter must use the jsonb_path_ops index, plan:\n%s", plan)
	}
}

func planText(ctx context.Context, f *fixture, sql string, args []any) (string, error) {
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = '5s'"); err != nil {
		return "", err
	}
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var sb strings.Builder
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return "", err
		}
		sb.WriteString(line)
		sb.WriteString("\n")
	}
	return sb.String(), rows.Err()
}
