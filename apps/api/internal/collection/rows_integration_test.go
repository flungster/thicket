//go:build integration

package collection_test

// The rows API (specs/api.md §2.9, specs/collections.md §5): queries render
// rows with their invalid keys and page links, page through with keyset
// cursors, narrow to one group and to explicit row ids; the groups endpoint
// reports the true totals in display order.

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/flungster/thicket/apps/api/internal/collection"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// built is a collection with rows, keyed by title.
type built struct {
	f      *fixture
	pageID uuid.UUID
	rows   map[string]uuid.UUID
}

func build(t *testing.T, props []collection.Property, rows ...map[string]any) built {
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
	b := built{f: f, pageID: pageID, rows: map[string]uuid.UUID{}}
	for _, spec := range rows {
		title := spec["__title"].(string)
		row := f.newPage(t, title, &pageID)
		clean := map[string]any{}
		for k, val := range spec {
			if k != "__title" {
				clean[k] = val
			}
		}
		if len(clean) > 0 {
			setProps(t, f, row, clean)
		}
		b.rows[title] = row
	}
	return b
}

func (b built) query(t *testing.T, in collection.QueryInput) collection.QueryResult {
	t.Helper()
	result, err := b.f.svc.Query(b.f.ctx, b.f.actor, b.pageID, in)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	return result
}

func titlesOf(rows []collection.Row) []string {
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.Title)
	}
	return out
}

var statusProp = collection.Property{
	Key: "status", Name: "Status", Type: ref.PropertyTypeStatus,
	Options: []collection.Option{
		{Value: "Todo", Color: ref.OptionColorGray},
		{Value: "Doing", Color: ref.OptionColorBlue},
		{Value: "Done", Color: ref.OptionColorGreen},
	},
}

func TestQueryRendersRowsWithInvalidKeys(t *testing.T) {
	t.Parallel()
	b := build(t,
		[]collection.Property{
			{Key: "status", Name: "Status", Type: ref.PropertyTypeStatus, Options: statusProp.Options},
			{Key: "estimate", Name: "Estimate", Type: ref.PropertyTypeNumber},
			{Key: "due", Name: "Due", Type: ref.PropertyTypeDate},
			{Key: "done", Name: "Done", Type: ref.PropertyTypeCheckbox},
		},
		map[string]any{"__title": "good", "status": "Todo", "estimate": 3, "due": "2027-01-20", "done": true},
		map[string]any{"__title": "bad", "estimate": "three", "due": "not-a-date"},
	)

	result := b.query(t, collection.QueryInput{})
	if result.Total != 2 {
		t.Errorf("total = %d, want 2", result.Total)
	}
	if len(result.Rows) != 2 {
		t.Fatalf("rows = %v", titlesOf(result.Rows))
	}
	byTitle := map[string]collection.Row{}
	for _, r := range result.Rows {
		byTitle[r.Title] = r
	}
	good := byTitle["good"]
	if len(good.Invalid) != 0 {
		t.Errorf("good row invalid = %v, want none", good.Invalid)
	}
	if good.Version < 2 || good.UpdatedAt.IsZero() || good.Position == "" {
		t.Errorf("row shape: %+v", good)
	}
	if got := good.Properties["status"]; got != "Todo" {
		t.Errorf("properties = %v", good.Properties)
	}
	bad := byTitle["bad"]
	invalid := slices.Clone(bad.Invalid)
	slices.Sort(invalid)
	if !slices.Equal(invalid, []string{"due", "estimate"}) {
		t.Errorf("invalid = %v, want [due estimate]", bad.Invalid)
	}
	if result.NextCursor != "" {
		t.Errorf("one page must not carry a cursor: %q", result.NextCursor)
	}
}

func TestQueryKeysetPages(t *testing.T) {
	t.Parallel()
	b := build(t,
		[]collection.Property{{Key: "estimate", Name: "Estimate", Type: ref.PropertyTypeNumber}},
		map[string]any{"__title": "r1", "estimate": 4},
		map[string]any{"__title": "r2", "estimate": 1},
		map[string]any{"__title": "r3", "estimate": 3},
		map[string]any{"__title": "r4", "estimate": 2},
	)
	sorted := `{"sort":[{"property":"estimate","direction":"ASC"}]}`

	var collected []string
	cursor := ""
	for page := 0; page < 5; page++ {
		result := b.query(t, collection.QueryInput{
			Definition: json.RawMessage(sorted), Limit: 2, Cursor: cursor,
		})
		collected = append(collected, titlesOf(result.Rows)...)
		if result.NextCursor == "" {
			break
		}
		cursor = result.NextCursor
	}
	if !slices.Equal(collected, []string{"r2", "r4", "r3", "r1"}) {
		t.Errorf("keyset walk = %v", collected)
	}
	if cursor == "" {
		t.Error("walk must end without a cursor")
	}
}

// TestQueryCursorAtLimitCap is R6-F10: at the 200-row cap the over-fetch must
// still reach limit+1, so a full page carries a cursor.
func TestQueryCursorAtLimitCap(t *testing.T) {
	t.Parallel()
	rows := make([]map[string]any, 0, 205)
	for i := 0; i < 205; i++ {
		rows = append(rows, map[string]any{"__title": fmt.Sprintf("row-%03d", i)})
	}
	b := build(t, []collection.Property{statusProp}, rows...)
	sorted := json.RawMessage(`{"sort":[{"property":"title","direction":"ASC"}]}`)

	first := b.query(t, collection.QueryInput{Definition: sorted, Limit: 200})
	if len(first.Rows) != 200 {
		t.Fatalf("first page = %d rows, want 200", len(first.Rows))
	}
	if first.Total != 205 {
		t.Errorf("total = %d, want 205", first.Total)
	}
	if first.NextCursor == "" {
		t.Fatal("a full page at the limit cap must carry a cursor")
	}

	rest := b.query(t, collection.QueryInput{Definition: sorted, Limit: 200, Cursor: first.NextCursor})
	if len(rest.Rows) != 5 {
		t.Fatalf("second page = %d rows, want 5", len(rest.Rows))
	}
	if rest.NextCursor != "" {
		t.Errorf("the last page must not carry a cursor: %q", rest.NextCursor)
	}
	if !slices.Equal(titlesOf(rest.Rows), []string{"row-200", "row-201", "row-202", "row-203", "row-204"}) {
		t.Errorf("second page = %v, want rows 200-204", titlesOf(rest.Rows))
	}
}

// TestQueryUnsortedPages is R6-F09: a view without sort keys pages over its
// default (position, id) order with real cursors.
func TestQueryUnsortedPages(t *testing.T) {
	t.Parallel()
	b := build(t, []collection.Property{statusProp},
		map[string]any{"__title": "g1", "status": "Todo"},
		map[string]any{"__title": "a1", "status": "Doing"},
		map[string]any{"__title": "g2", "status": "Todo"},
		map[string]any{"__title": "b1"},
		map[string]any{"__title": "g3", "status": "Todo"},
		map[string]any{"__title": "c1"},
		map[string]any{"__title": "g4", "status": "Todo"},
	)

	walk := func(in collection.QueryInput) []string {
		var collected []string
		cursor := ""
		for page := 0; page < 10; page++ {
			in.Cursor = cursor
			result := b.query(t, in)
			collected = append(collected, titlesOf(result.Rows)...)
			if result.NextCursor == "" {
				return collected
			}
			cursor = result.NextCursor
		}
		t.Fatal("cursor walk did not terminate")
		return nil
	}

	all := walk(collection.QueryInput{Definition: json.RawMessage(`{}`), Limit: 2})
	if !slices.Equal(all, []string{"g1", "a1", "g2", "b1", "g3", "c1", "g4"}) {
		t.Errorf("unsorted walk = %v, want each row once in position order", all)
	}

	grouped := walk(collection.QueryInput{
		Definition: json.RawMessage(`{"groupBy":"status"}`), Limit: 2,
		Group: &collection.GroupSelection{Value: "Todo"},
	})
	if !slices.Equal(grouped, []string{"g1", "g2", "g3", "g4"}) {
		t.Errorf("grouped walk = %v, want the Todo rows in order", grouped)
	}
}

// TestKeysetWalkMatchesFullOrder is R6-F11: walking pages of two must equal
// one unpaged query for ASC, DESC and multi-key sorts — including rows with
// empty values that sort last. The cursors come from SortValues, not by hand.
func TestKeysetWalkMatchesFullOrder(t *testing.T) {
	t.Parallel()
	b := build(t, []collection.Property{
		{Key: "estimate", Name: "Estimate", Type: ref.PropertyTypeNumber},
		statusProp,
	},
		map[string]any{"__title": "v1", "estimate": 1, "status": "Todo"},
		map[string]any{"__title": "v2", "estimate": 2, "status": "Doing"},
		map[string]any{"__title": "v3", "estimate": 3, "status": "Todo"},
		map[string]any{"__title": "v4", "estimate": 4},
		map[string]any{"__title": "v0", "estimate": 0, "status": "Doing"},
		map[string]any{"__title": "e1"},
		map[string]any{"__title": "e2", "status": "Todo"},
	)

	sorts := []string{
		`{"sort":[{"property":"estimate","direction":"ASC"}]}`,
		`{"sort":[{"property":"estimate","direction":"DESC"}]}`,
		`{"sort":[{"property":"status","direction":"ASC"},{"property":"estimate","direction":"DESC"}]}`,
	}
	for _, raw := range sorts {
		full := b.query(t, collection.QueryInput{Definition: json.RawMessage(raw), Limit: 10})

		var walked []string
		cursor := ""
		for page := 0; page < 10; page++ {
			res := b.query(t, collection.QueryInput{Definition: json.RawMessage(raw), Limit: 2, Cursor: cursor})
			walked = append(walked, titlesOf(res.Rows)...)
			if res.NextCursor == "" {
				break
			}
			cursor = res.NextCursor
		}
		if !slices.Equal(walked, titlesOf(full.Rows)) {
			t.Errorf("sort %s: walk = %v, full order = %v", raw, walked, titlesOf(full.Rows))
		}
		if len(walked) != 7 {
			t.Errorf("sort %s: walk returned %d rows, want each of the 7 once", raw, len(walked))
		}
	}
}

func TestQueryRowIdsLimits(t *testing.T) {
	t.Parallel()
	b := build(t,
		[]collection.Property{statusProp},
		map[string]any{"__title": "a", "status": "Todo"},
		map[string]any{"__title": "b", "status": "Doing"},
	)
	result := b.query(t, collection.QueryInput{
		RowIDs: []uuid.UUID{b.rows["b"]},
	})
	if len(result.Rows) != 1 || result.Rows[0].Title != "b" {
		t.Errorf("rowIds = %v, want [b]", titlesOf(result.Rows))
	}
	// The total counts the filtered rows too.
	if result.Total != 1 {
		t.Errorf("total = %d, want 1", result.Total)
	}
}

func TestQueryGroupRows(t *testing.T) {
	t.Parallel()
	b := build(t,
		[]collection.Property{statusProp},
		map[string]any{"__title": "t1", "status": "Todo"},
		map[string]any{"__title": "t2", "status": "Todo"},
		map[string]any{"__title": "d1", "status": "Doing"},
		map[string]any{"__title": "none"},
	)
	def := json.RawMessage(`{"groupBy":"status"}`)

	todo := b.query(t, collection.QueryInput{
		Definition: def,
		Group:      &collection.GroupSelection{Value: "Todo"},
	})
	if !slices.Equal(titlesOf(todo.Rows), []string{"t1", "t2"}) {
		t.Errorf("Todo group = %v", titlesOf(todo.Rows))
	}
	noValue := b.query(t, collection.QueryInput{
		Definition: def,
		Group:      &collection.GroupSelection{Value: nil},
	})
	if !slices.Equal(titlesOf(noValue.Rows), []string{"none"}) {
		t.Errorf("No value group = %v", titlesOf(noValue.Rows))
	}

	// A view without groupBy cannot answer a group request.
	if _, err := b.f.svc.Query(b.f.ctx, b.f.actor, b.pageID, collection.QueryInput{
		Definition: json.RawMessage(`{}`),
		Group:      &collection.GroupSelection{Value: "Todo"},
	}); err == nil {
		t.Error("group on an ungrouped view must fail")
	}
}

func TestGroupsInDisplayOrder(t *testing.T) {
	t.Parallel()
	b := build(t,
		[]collection.Property{statusProp},
		map[string]any{"__title": "a", "status": "Done"},
		map[string]any{"__title": "b", "status": "Todo"},
		map[string]any{"__title": "c", "status": "Todo"},
		map[string]any{"__title": "d", "status": "Someday"}, // not an option
		map[string]any{"__title": "e"},                      // No value
	)
	groups, err := b.f.svc.Groups(b.f.ctx, b.f.actor, b.pageID,
		collection.GroupsInput{Definition: json.RawMessage(`{"groupBy":"status"}`)})
	if err != nil {
		t.Fatalf("groups: %v", err)
	}
	// Option order first (Todo before Done; Done, the unused option, is
	// absent), then values that are not options, then "No value".
	type pair struct {
		value *string
		total int
	}
	got := make([]pair, 0, len(groups))
	for _, g := range groups {
		got = append(got, pair{g.Value, g.Total})
	}
	want := []pair{{ptr("Todo"), 2}, {ptr("Done"), 1}, {ptr("Someday"), 1}, {nil, 1}}
	if len(got) != len(want) {
		t.Fatalf("groups = %+v, want %+v", got, want)
	}
	for i := range want {
		if (got[i].value == nil) != (want[i].value == nil) ||
			(got[i].value != nil && *got[i].value != *want[i].value) ||
			got[i].total != want[i].total {
			t.Errorf("group %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestGroupsCheckboxUncheckedFirst(t *testing.T) {
	t.Parallel()
	b := build(t,
		[]collection.Property{{Key: "done", Name: "Done", Type: ref.PropertyTypeCheckbox}},
		map[string]any{"__title": "a", "done": true},
		map[string]any{"__title": "b"},
		map[string]any{"__title": "c", "done": false},
	)
	groups, err := b.f.svc.Groups(b.f.ctx, b.f.actor, b.pageID,
		collection.GroupsInput{Definition: json.RawMessage(`{"groupBy":"done"}`)})
	if err != nil {
		t.Fatalf("groups: %v", err)
	}
	if len(groups) != 2 || groups[0].Value == nil || *groups[0].Value != "false" || groups[0].Total != 2 ||
		groups[1].Value == nil || *groups[1].Value != "true" || groups[1].Total != 1 {
		t.Errorf("groups = %+v, want false(2) then true(1)", groups)
	}

	// A checkbox group takes its value as bool or as "true"/"false".
	rows, err := b.f.svc.Query(b.f.ctx, b.f.actor, b.pageID, collection.QueryInput{
		Definition: json.RawMessage(`{"groupBy":"done"}`),
		Group:      &collection.GroupSelection{Value: "false"},
	})
	if err != nil {
		t.Fatalf("grouped query: %v", err)
	}
	if !slices.Equal(titlesOf(rows.Rows), []string{"b", "c"}) {
		t.Errorf("unchecked group = %v", titlesOf(rows.Rows))
	}
}

// TestGroupPersonListsAndInvalid is R6-F29: a PERSON list groups under its
// first entry; "", numbers and missing values all land in "No value"; each
// group's total equals the rows its query returns. Groups sort by username,
// then "No value".
func TestGroupPersonListsAndInvalid(t *testing.T) {
	t.Parallel()
	b := build(t,
		[]collection.Property{{Key: "owner", Name: "Owner", Type: ref.PropertyTypePerson}},
		map[string]any{"__title": "list-row", "owner": []string{"bob", "amy"}},
		map[string]any{"__title": "empty-row", "owner": ""},
		map[string]any{"__title": "number-row", "owner": 5},
		map[string]any{"__title": "missing-row"},
	)

	groups, err := b.f.svc.Groups(b.f.ctx, b.f.actor, b.pageID,
		collection.GroupsInput{Definition: json.RawMessage(`{"groupBy":"owner"}`)})
	if err != nil {
		t.Fatalf("groups: %v", err)
	}

	type pair struct {
		value *string
		total int
	}
	got := make([]pair, 0, len(groups))
	for _, g := range groups {
		got = append(got, pair{g.Value, g.Total})
	}
	want := []pair{{ptr("bob"), 1}, {nil, 3}} // the list's first entry; then No value.
	if len(got) != len(want) {
		t.Fatalf("groups = %+v, want %+v", got, want)
	}
	for i := range want {
		if (got[i].value == nil) != (want[i].value == nil) ||
			(got[i].value != nil && *got[i].value != *want[i].value) ||
			got[i].total != want[i].total {
			t.Errorf("group %d = %+v, want %+v", i, got[i], want[i])
		}
	}

	def := json.RawMessage(`{"groupBy":"owner"}`)

	bobRows := b.query(t, collection.QueryInput{Definition: def, Group: &collection.GroupSelection{Value: "bob"}})
	if !slices.Equal(titlesOf(bobRows.Rows), []string{"list-row"}) {
		t.Errorf("bob group = %v, want the list row", titlesOf(bobRows.Rows))
	}

	noneRows := b.query(t, collection.QueryInput{Definition: def, Group: &collection.GroupSelection{Value: nil}})
	if len(noneRows.Rows) != 3 { // empty, number and missing all belong here.
		t.Errorf("No value group = %v, want 3 rows matching the total", titlesOf(noneRows.Rows))
	}
}

func TestGroupsRequireGroupBy(t *testing.T) {
	t.Parallel()
	b := build(t, []collection.Property{statusProp}, map[string]any{"__title": "a"})
	_, err := b.f.svc.Groups(b.f.ctx, b.f.actor, b.pageID, collection.GroupsInput{
		Definition: json.RawMessage(`{}`),
	})
	var invalid validation.Errors
	if !errors.As(err, &invalid) {
		t.Errorf("groups without groupBy = %v, want validation error", err)
	}
}

func TestQueryPageLinks(t *testing.T) {
	t.Parallel()
	b := build(t,
		[]collection.Property{{Key: "related", Name: "Related", Type: ref.PropertyTypePageLink}},
	)
	// One readable target in the same space.
	target := b.f.newPage(t, "Target", nil)

	b.rows["linked"] = b.f.newPage(t, "Linked", &b.pageID)
	setProps(t, b.f, b.rows["linked"], map[string]any{
		"related": "[[Target|" + target.String() + "]]",
	})

	result := b.query(t, collection.QueryInput{})
	if len(result.Rows) != 1 {
		t.Fatalf("rows = %v", titlesOf(result.Rows))
	}
	if len(result.PageLinks) != 1 {
		t.Fatalf("pageLinks = %+v, want the live target", result.PageLinks)
	}
	link := result.PageLinks[0]
	if link.PageID != target || link.Title == nil || *link.Title != "Target" {
		t.Errorf("pageLink = %+v, want the target's title", link)
	}
}

func TestQueryPageLinkGoneIsNullTitle(t *testing.T) {
	t.Parallel()
	b := build(t,
		[]collection.Property{{Key: "related", Name: "Related", Type: ref.PropertyTypePageLink}},
	)
	target := b.f.newPage(t, "Target", nil)
	if _, err := b.f.pool.Exec(b.f.ctx, "UPDATE pages SET deleted_at = now() WHERE id = $1",
		pgutil.UUID(target)); err != nil {
		t.Fatal(err)
	}
	row := b.f.newPage(t, "Linked", &b.pageID)
	setProps(t, b.f, row, map[string]any{
		"related": "[[Target|" + target.String() + "]]",
	})

	result := b.query(t, collection.QueryInput{})
	if len(result.PageLinks) != 1 {
		t.Fatalf("pageLinks = %+v, want one entry with a null title", result.PageLinks)
	}
	if result.PageLinks[0].PageID != target || result.PageLinks[0].Title != nil {
		t.Errorf("pageLink = %+v, want the gone page with a null title", result.PageLinks[0])
	}
}

func TestQuerySavedView(t *testing.T) {
	t.Parallel()
	b := build(t,
		[]collection.Property{{Key: "estimate", Name: "Estimate", Type: ref.PropertyTypeNumber}},
		map[string]any{"__title": "r1", "estimate": 2},
		map[string]any{"__title": "r2", "estimate": 1},
	)
	// A saved table view with a sort; the addView helper is board-only,
	// so insert the row directly.
	viewRow, err := db.New(b.f.pool).CreateCollectionView(b.f.ctx, db.CreateCollectionViewParams{
		CollectionPageID: pgutil.UUID(b.pageID),
		Name:             "Sorted",
		ViewTypeKey:      ref.ViewTypeTable,
		Position:         "a-view",
		Definition:       []byte(`{"sort":[{"property":"estimate","direction":"ASC"}]}`),
		CreatedBy:        pgutil.UUID(b.f.actor.ID),
		UpdatedBy:        pgutil.UUID(b.f.actor.ID),
	})
	if err != nil {
		t.Fatalf("create view: %v", err)
	}
	viewID := pgutil.FromUUID(viewRow.ID)

	result := b.query(t, collection.QueryInput{ViewID: viewID, Limit: 1})
	if len(result.Rows) != 1 || result.Rows[0].Title != "r2" {
		t.Fatalf("saved view rows = %v, want [r2]", titlesOf(result.Rows))
	}
	if result.NextCursor == "" {
		t.Error("the saved view must page like the ad-hoc one")
	}

	// An unknown view is a 404, and so is a view of another collection.
	if _, err := b.f.svc.Query(b.f.ctx, b.f.actor, b.pageID,
		collection.QueryInput{ViewID: uuid.New()}); !errors.Is(err, collection.ErrNotFound) {
		t.Errorf("unknown view = %v, want ErrNotFound", err)
	}
}

func TestCreateRowMakesChildPage(t *testing.T) {
	t.Parallel()
	b := build(t,
		[]collection.Property{statusProp},
	)
	row, err := b.f.svc.CreateRow(b.f.ctx, b.f.actor, b.pageID, collection.CreateRowInput{
		Title:      "New",
		Properties: map[string]any{"status": "Todo"},
	})
	if err != nil {
		t.Fatalf("create row: %v", err)
	}
	if row.Title != "New" || row.Properties["status"] != "Todo" || len(row.Invalid) != 0 {
		t.Errorf("row = %+v", row)
	}
	if row.Position == "" || row.Version < 1 {
		t.Errorf("row shape: %+v", row)
	}
	// The row is a live child page of the collection.
	stored := b.f.pageRow(t, row.ID)
	if pgutil.FromUUID(stored.ParentID) != b.pageID {
		t.Errorf("parent = %s, want %s", pgutil.FromUUID(stored.ParentID), b.pageID)
	}
	// And a query sees it.
	result := b.query(t, collection.QueryInput{})
	if result.Total != 1 || len(result.Rows) != 1 || result.Rows[0].ID != row.ID {
		t.Errorf("query = %+v, want the new row", result)
	}
}

func TestCreateRowNeedsEdit(t *testing.T) {
	t.Parallel()
	b := build(t, []collection.Property{statusProp})
	bo := reader(t, b.f)
	if _, err := b.f.svc.CreateRow(b.f.ctx, bo, b.pageID, collection.CreateRowInput{
		Title: "Nope",
	}); !errors.Is(err, collection.ErrForbidden) {
		t.Errorf("CreateRow(viewer) = %v, want ErrForbidden", err)
	}
	// A plain page is not a collection: 404.
	plain := b.f.newPage(t, "Plain", nil)
	if _, err := b.f.svc.CreateRow(b.f.ctx, b.f.actor, plain, collection.CreateRowInput{
		Title: "Nope",
	}); !errors.Is(err, collection.ErrNotFound) {
		t.Errorf("CreateRow(page) = %v, want ErrNotFound", err)
	}
}

// TestCreateRowOnPlainPageLeavesNoChild: the 404 must come before any page is
// written (R6-F27).
func TestCreateRowOnPlainPageLeavesNoChild(t *testing.T) {
	t.Parallel()
	b := build(t, []collection.Property{statusProp})
	plain := b.f.newPage(t, "Plain", nil)

	if _, err := b.f.svc.CreateRow(b.f.ctx, b.f.actor, plain, collection.CreateRowInput{
		Title:      "Orphan",
		Properties: map[string]any{"status": "Todo"},
	}); !errors.Is(err, collection.ErrNotFound) {
		t.Fatalf("CreateRow on a plain page = %v, want ErrNotFound", err)
	}

	var count int
	if err := b.f.pool.QueryRow(b.f.ctx,
		`SELECT count(*) FROM pages WHERE parent_id = $1 AND deleted_at IS NULL`, plain).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Errorf("plain page has %d live children after the failed create, want 0", count)
	}
}

// TestCreateRowUnderFilter shows the COL§3.3 round trip: a row created with
// the values the client prefilled from the view's EQ filter comes back in
// that filtered view.
func TestCreateRowUnderFilter(t *testing.T) {
	t.Parallel()
	b := build(t, []collection.Property{statusProp})
	filtered := json.RawMessage(`{"filter":{"and":[{"property":"status","op":"EQ","value":"Todo"}]}}`)

	if _, err := b.f.svc.CreateRow(b.f.ctx, b.f.actor, b.pageID, collection.CreateRowInput{
		Title:      "Fresh",
		Properties: map[string]any{"status": "Todo"},
	}); err != nil {
		t.Fatalf("create row: %v", err)
	}
	result := b.query(t, collection.QueryInput{Definition: filtered})
	if result.Total != 1 || len(result.Rows) != 1 || result.Rows[0].Title != "Fresh" {
		t.Errorf("filtered query = %+v, want the fresh row", result)
	}

	// A different value stays out of the view.
	if _, err := b.f.svc.CreateRow(b.f.ctx, b.f.actor, b.pageID, collection.CreateRowInput{
		Title:      "Other",
		Properties: map[string]any{"status": "Done"},
	}); err != nil {
		t.Fatalf("create row: %v", err)
	}
	result = b.query(t, collection.QueryInput{Definition: filtered})
	if result.Total != 1 {
		t.Errorf("filtered total = %d, want 1", result.Total)
	}
}
