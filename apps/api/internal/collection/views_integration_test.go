//go:build integration

package collection_test

// Saved view CRUD (specs/api.md §2.9, specs/collections.md §3): the list in
// tab order, creation (appended last, type fixed, definition validated),
// the versioned update under If-Match and the delete that cannot take the
// last view away. Writes record their author (Q-030).

import (
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/collection"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// convertTo makes a fresh collection and returns its page id.
func convertTo(t *testing.T, f *fixture, title string) uuid.UUID {
	t.Helper()
	pageID := f.newPage(t, title, nil)
	if _, _, err := f.svc.Convert(f.ctx, f.actor, pageID); err != nil {
		t.Fatalf("convert: %v", err)
	}
	return pageID
}

func TestListViewsInTabOrder(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	pageID := convertTo(t, f, "Projects")

	// A board needs a property to group by and its column order (COL§3).
	v := 1
	if _, _, _, err := f.svc.PutSchema(f.ctx, f.actor, pageID, &v, collection.PutInput{
		Schema: collection.Schema{Properties: []collection.Property{{Key: "status", Name: "Status", Type: ref.PropertyTypeStatus}}},
	}); err != nil {
		t.Fatalf("put schema v1: %v", err)
	}

	boardDef := json.RawMessage(`{"groupBy":"status","board":{"columnOrder":["Todo"],"hideEmptyGroups":false}}`)
	if _, err := f.svc.CreateView(f.ctx, f.actor, pageID, collection.CreateViewInput{
		Name: "Board", Type: ref.ViewTypeBoard, Definition: boardDef,
	}); err != nil {
		t.Fatalf("create board view: %v", err)
	}
	views, err := f.svc.ListViews(f.ctx, f.actor, pageID)
	if err != nil {
		t.Fatalf("list views: %v", err)
	}
	if len(views) != 2 || views[0].Name != "All" || views[1].Name != "Board" {
		t.Fatalf("views = %+v, want All then Board", views)
	}
	for _, v := range views {
		if v.Version < 1 {
			t.Errorf("view %q must carry a version for If-Match", v.Name)
		}
	}

	// A page that is not a collection has no views to reveal: 404.
	plain := f.newPage(t, "Plain", nil)
	if _, err := f.svc.ListViews(f.ctx, f.actor, plain); !errors.Is(err, collection.ErrNotFound) {
		t.Errorf("ListViews(non-collection) = %v, want ErrNotFound", err)
	}
}

func TestCreateViewAppendsLastAndAttributes(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	pageID := convertTo(t, f, "Projects")

	view, err := f.svc.CreateView(f.ctx, f.actor, pageID, collection.CreateViewInput{
		Name:       "Open",
		Type:       ref.ViewTypeTable,
		Definition: json.RawMessage(`{"sort":[{"property":"title","direction":"ASC"}]}`),
	})
	if err != nil {
		t.Fatalf("create view: %v", err)
	}
	if view.Name != "Open" || view.Type != ref.ViewTypeTable {
		t.Errorf("view = %+v", view)
	}

	// The new view sits after the default one and is attributed (Q-030).
	q := db.New(f.pool)
	rows, err := q.ListLiveCollectionViews(f.ctx, pgutil.UUID(pageID))
	if err != nil || len(rows) != 2 {
		t.Fatalf("live views: %v, %v", rows, err)
	}
	if rows[1].Name != "Open" {
		t.Errorf("new view must be placed last, got %q then %q", rows[0].Name, rows[1].Name)
	}
	if pgutil.Ptr(rows[1].CreatedBy) == nil || *pgutil.Ptr(rows[1].CreatedBy) != f.actor.ID {
		t.Error("created_by must name the creator (Q-030)")
	}
	if pgutil.Ptr(rows[1].UpdatedBy) == nil || *pgutil.Ptr(rows[1].UpdatedBy) != f.actor.ID {
		t.Error("updated_by must name the creator (Q-030)")
	}

	// An invalid definition is a 400, not a stored view.
	_, err = f.svc.CreateView(f.ctx, f.actor, pageID, collection.CreateViewInput{
		Name:       "Bad",
		Type:       ref.ViewTypeTable,
		Definition: json.RawMessage(`{"nope":1}`),
	})
	var invalid validation.Errors
	if !errors.As(err, &invalid) {
		t.Errorf("invalid definition = %v, want validation error", err)
	}

	// An empty name is a 400 too.
	if _, err := f.svc.CreateView(f.ctx, f.actor, pageID, collection.CreateViewInput{
		Name: "", Type: ref.ViewTypeTable,
	}); !errors.As(err, &invalid) {
		t.Errorf("empty name = %v, want validation error", err)
	}

	// A BOARD view needs its board configuration; an empty definition is a 400.
	if _, err := f.svc.CreateView(f.ctx, f.actor, pageID, collection.CreateViewInput{
		Name: "Boardless", Type: ref.ViewTypeBoard,
	}); !errors.As(err, &invalid) {
		t.Errorf("board view without definition = %v, want validation error", err)
	}
}

func TestUpdateViewUnderIfMatch(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	pageID := convertTo(t, f, "Projects")
	created, err := f.svc.CreateView(f.ctx, f.actor, pageID, collection.CreateViewInput{
		Name: "Open", Type: ref.ViewTypeTable,
	})
	if err != nil {
		t.Fatalf("create view: %v", err)
	}

	// A write without If-Match is refused before anything else.
	if _, err := f.svc.UpdateView(f.ctx, f.actor, created.ID, nil,
		collection.UpdateViewInput{Name: ptr("Renamed")}); !errors.Is(err, collection.ErrVersionMissing) {
		t.Errorf("missing If-Match = %v, want ErrVersionMissing", err)
	}

	// A stale version conflicts and reports the stored one.
	_, err = f.svc.UpdateView(f.ctx, f.actor, created.ID, ptr(created.Version-1),
		collection.UpdateViewInput{Name: ptr("Renamed")})
	var conflict *collection.VersionConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("stale If-Match = %v, want VersionConflictError", err)
	}
	if conflict.Current != created.Version {
		t.Errorf("currentVersion = %d, want %d", conflict.Current, created.Version)
	}

	// The rename lands and bumps the version; the definition is untouched.
	updated, err := f.svc.UpdateView(f.ctx, f.actor, created.ID, ptr(created.Version),
		collection.UpdateViewInput{Name: ptr("Renamed")})
	if err != nil {
		t.Fatalf("update view: %v", err)
	}
	if updated.Name != "Renamed" || updated.Version != created.Version+1 {
		t.Errorf("updated = %+v, want Renamed at version %d", updated, created.Version+1)
	}
	if string(updated.Definition) != "{}" {
		t.Errorf("definition must survive a rename: %s", updated.Definition)
	}

	// A definition is validated against the view's own type: a board
	// section on a table view is a 400.
	if _, err := f.svc.UpdateView(f.ctx, f.actor, created.ID, ptr(updated.Version),
		collection.UpdateViewInput{
			Definition: json.RawMessage(`{"board":{"columnOrder":["a"]}}`),
		}); err == nil {
		t.Error("a board section on a TABLE view must be rejected")
	}
}

func TestDeleteViewKeepsOne(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	pageID := convertTo(t, f, "Projects")
	extra, err := f.svc.CreateView(f.ctx, f.actor, pageID, collection.CreateViewInput{
		Name: "Open", Type: ref.ViewTypeTable,
	})
	if err != nil {
		t.Fatalf("create view: %v", err)
	}

	// Deleting one of two views works and soft-deletes the row.
	if err := f.svc.DeleteView(f.ctx, f.actor, extra.ID); err != nil {
		t.Fatalf("delete view: %v", err)
	}
	if _, err := db.New(f.pool).GetLiveCollectionView(f.ctx, pgutil.UUID(extra.ID)); err == nil {
		t.Error("deleted view must not come back as live")
	}
	views, err := f.svc.ListViews(f.ctx, f.actor, pageID)
	if err != nil || len(views) != 1 || views[0].Name != "All" {
		t.Fatalf("views after delete = %+v, %v", views, err)
	}

	// The last view stays: a collection always has ≥ 1 (COL§1).
	last := views[0]
	if err := f.svc.DeleteView(f.ctx, f.actor, last.ID); !errors.Is(err, collection.ErrLastView) {
		t.Errorf("delete last view = %v, want ErrLastView", err)
	}

	// An unknown view is a 404.
	if err := f.svc.DeleteView(f.ctx, f.actor, uuid.New()); !errors.Is(err, collection.ErrNotFound) {
		t.Errorf("delete unknown = %v, want ErrNotFound", err)
	}
}

// R6-F49: two concurrent deletes of the last two views must serialize on row
// locks — one succeeds, the other gets ErrLastView (409), and at least one
// view always remains. An external transaction holds both views locked so the
// deletes are released into their critical section together: without locks of
// their own, both would count two live views and delete them both.
func TestDeleteViewConcurrentLastTwo(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	pageID := convertTo(t, f, "Projects")
	extra, err := f.svc.CreateView(f.ctx, f.actor, pageID, collection.CreateViewInput{
		Name: "Open", Type: ref.ViewTypeTable,
	})
	if err != nil {
		t.Fatalf("create view: %v", err)
	}
	views, err := f.svc.ListViews(f.ctx, f.actor, pageID) // exactly two now...
	if err != nil || len(views) != 2 {
		t.Fatalf("views = %+v, %v", views, err)
	}

	var other uuid.UUID // ... and the original is the one that is not extra.
	for _, v := range views {
		if v.ID != extra.ID {
			other = v.ID
		}
	}

	// Hold both view rows locked so neither delete can proceed yet.
	tx, err := f.pool.Begin(f.ctx)
	if err != nil {
		t.Fatalf("begin gate: %v", err)
	}
	defer func() { _ = tx.Rollback(f.ctx) }()
	if _, err := db.New(tx).ListLiveCollectionViewsForUpdate(f.ctx, pgutil.UUID(pageID)); err != nil {
		t.Fatalf("gate lock: %v", err)
	}

	var wg sync.WaitGroup // both deletes race...
	wg.Add(2)
	errs := make([]error, 2)
	go func() { defer wg.Done(); errs[0] = f.svc.DeleteView(f.ctx, f.actor, extra.ID) }()
	go func() { defer wg.Done(); errs[1] = f.svc.DeleteView(f.ctx, f.actor, other) }()
	time.Sleep(500 * time.Millisecond) // let both reach their blocking point...

	if err := tx.Commit(f.ctx); err != nil { // ... then release them together.
		t.Fatalf("release gate: %v", err)
	}
	wg.Wait()

	succeeded := 0 // exactly one of them may win...
	for i, err := range errs {
		switch {
		case err == nil:
			succeeded++
		case !errors.Is(err, collection.ErrLastView): // the loser is told nothing is left...
			t.Errorf("concurrent delete %d = %v, want ErrLastView", i+1, err)
		default:
			errs[i] = nil // consumed.
		}
	}
	if succeeded != 1 {
		t.Fatalf("deletes succeeded = %d, want exactly one", succeeded)
	}

	if views, err := f.svc.ListViews(f.ctx, f.actor, pageID); err != nil || len(views) != 1 { // one view always stays (COL§1).
		t.Fatalf("views after race = %+v, %v", views, err)
	}
}

// reader returns a signed-in user who can read the fixture's space but not
// edit it: a plain space member created directly in the DB.
func reader(t *testing.T, f *fixture) auth.User {
	t.Helper()
	q := db.New(f.pool)
	row, err := q.CreateUser(f.ctx, db.CreateUserParams{
		Email: "bo@example.com", Username: "bo", DisplayName: "bo", RoleKey: ref.UserRoleMember,
	})
	if err != nil {
		t.Fatalf("create reader: %v", err)
	}
	if err := q.CreateSpaceMember(f.ctx, db.CreateSpaceMemberParams{
		SpaceID: pgutil.UUID(f.spaceI),
		UserID:  pgutil.UUID(uuid.UUID(row.ID.Bytes)),
		RoleKey: ref.SpaceRoleViewer,
	}); err != nil {
		t.Fatalf("add member: %v", err)
	}
	return auth.User{ID: uuid.UUID(row.ID.Bytes), Username: "bo", Role: ref.UserRoleMember}
}

// TestViewWritesNeedEdit shows a reader of the space gets ErrForbidden on
// every view write (specs/api.md §1.6).
func TestViewWritesNeedEdit(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	pageID := convertTo(t, f, "Projects")
	bo := reader(t, f)

	if _, err := f.svc.CreateView(f.ctx, bo, pageID, collection.CreateViewInput{
		Name: "Nope", Type: ref.ViewTypeTable,
	}); !errors.Is(err, collection.ErrForbidden) {
		t.Errorf("CreateView(reader) = %v, want ErrForbidden", err)
	}
	views, err := f.svc.ListViews(f.ctx, f.actor, pageID)
	if err != nil || len(views) != 1 {
		t.Fatalf("list views: %v, %v", views, err)
	}
	if _, err := f.svc.UpdateView(f.ctx, bo, views[0].ID, ptr(1),
		collection.UpdateViewInput{Name: ptr("Nope")}); !errors.Is(err, collection.ErrForbidden) {
		t.Errorf("UpdateView(reader) = %v, want ErrForbidden", err)
	}
	if _, err := f.svc.CreateView(f.ctx, f.actor, pageID, collection.CreateViewInput{
		Name: "Extra", Type: ref.ViewTypeTable,
	}); err != nil {
		t.Fatalf("create extra: %v", err)
	}
	extra, err := f.svc.ListViews(f.ctx, f.actor, pageID)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.DeleteView(f.ctx, bo, extra[1].ID); !errors.Is(err, collection.ErrForbidden) {
		t.Errorf("DeleteView(reader) = %v, want ErrForbidden", err)
	}
}

// TestViewSurvivesSchemaChange is R6-F31: saving a view rejects properties
// and operators that do not fit the current schema; deleting or retyping a
// column prunes its filter conditions, sort keys and groupBy from every saved
// view in the PutSchema transaction, so the views still query.
func TestViewSurvivesSchemaChange(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	pageID := convertTo(t, f, "Tasks")

	props := []collection.Property{
		{Key: "status", Name: "Status", Type: ref.PropertyTypeStatus},
		{Key: "note", Name: "Note", Type: ref.PropertyTypeText},
	}
	v := 1
	if _, _, _, err := f.svc.PutSchema(f.ctx, f.actor, pageID, &v, collection.PutInput{
		Schema: collection.Schema{Properties: props},
	}); err != nil {
		t.Fatalf("put schema v1: %v", err)
	}

	def := json.RawMessage(`{"filter":{"property":"status","op":"EQ","value":"Todo"},"sort":[{"property":"status","direction":"ASC"}],"groupBy":"status"}`)
	view, err := f.svc.CreateView(f.ctx, f.actor, pageID, collection.CreateViewInput{
		Name: "Grouped", Type: ref.ViewTypeTable, Definition: def,
	})
	if err != nil {
		t.Fatalf("create view: %v", err)
	}

	// A board keeps its (now dead after removal) grouping reference: a board
	// cannot exist without groupBy and its type never changes (COL§3), so the
	// rows must still load.
	boardDef := json.RawMessage(`{"groupBy":"status","board":{"columnOrder":["Todo"],"hideEmptyGroups":false}}`)
	board, err := f.svc.CreateView(f.ctx, f.actor, pageID, collection.CreateViewInput{
		Name: "Board", Type: ref.ViewTypeBoard, Definition: boardDef,
	})
	if err != nil {
		t.Fatalf("create board view: %v", err)
	}

	var invalid validation.Errors
	if _, err := f.svc.CreateView(f.ctx, f.actor, pageID, collection.CreateViewInput{
		Name: "Unknown column", Type: ref.ViewTypeTable,
		Definition: json.RawMessage(`{"filter":{"property":"nope","op":"EQ","value":"x"}}`),
	}); !errors.As(err, &invalid) {
		t.Errorf("unknown filter property = %v, want validation error", err)
	}
	if _, err := f.svc.CreateView(f.ctx, f.actor, pageID, collection.CreateViewInput{
		Name: "Wrong operator", Type: ref.ViewTypeTable,
		Definition: json.RawMessage(`{"filter":{"property":"status","op":"CONTAINS","value":"x"}}`),
	}); !errors.As(err, &invalid) {
		t.Errorf("operator that does not fit the type = %v, want validation error", err)
	}

	// Updating a saved view to an invalid definition is rejected too.
	if _, err := f.svc.UpdateView(f.ctx, f.actor, view.ID, ptr(view.Version),
		collection.UpdateViewInput{Definition: json.RawMessage(`{"sort":[{"property":"nope","direction":"ASC"}]}`)}); !errors.As(err, &invalid) {
		t.Errorf("update to unknown sort property = %v, want validation error", err)
	}

	// Delete the column: filter conditions, sort keys and groupBy must go.
	v = 2
	if _, _, _, err := f.svc.PutSchema(f.ctx, f.actor, pageID, &v, collection.PutInput{
		Schema: collection.Schema{Properties: props[1:]}, // keep only note.
	}); err != nil {
		t.Fatalf("put schema v2: %v", err)
	}

	result, err := f.svc.Query(f.ctx, f.actor, pageID, collection.QueryInput{ViewID: view.ID})
	if err != nil {
		t.Fatalf("query after column removal = %v, want 200", err)
	}

	if _, err := f.svc.Query(f.ctx, f.actor, pageID, collection.QueryInput{ViewID: board.ID}); err != nil {
		t.Fatalf("board query after column removal = %v, want 200", err)
	}

	stored, err := f.svc.ListViews(f.ctx, f.actor, pageID)
	if err != nil {
		t.Fatalf("list views: %v", err)
	}
	for _, got := range stored {
		if got.Name != "Grouped" {
			continue
		}
		var pruned map[string]any
		if err := json.Unmarshal(got.Definition, &pruned); err != nil {
			t.Fatalf("stored definition is not an object: %v", err)
		}
		for _, key := range []string{"filter", "sort", "groupBy"} {
			if _, present := pruned[key]; present {
				t.Errorf("definition of %q still has %s: %s", got.Name, key, string(got.Definition))
			}
		}
		break
	}
	if result.Total < 0 { // the query ran; with no rows it returns an empty page.
		t.Error("unexpected negative total")
	}
}

// TestViewSurvivesRetype is R6-F31: retyping a column keeps conditions whose
// operator still applies, drops the ones that do not, and clears groupBy when
// the new type cannot be grouped.
func TestViewSurvivesRetype(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	pageID := convertTo(t, f, "Tasks")

	props := []collection.Property{
		{Key: "status", Name: "Status", Type: ref.PropertyTypeSelect, Options: []collection.Option{{Value: "Todo", Color: ref.OptionColorGray}}},
	}
	v := 1
	if _, _, _, err := f.svc.PutSchema(f.ctx, f.actor, pageID, &v, collection.PutInput{
		Schema: collection.Schema{Properties: props},
	}); err != nil {
		t.Fatalf("put schema v1: %v", err)
	}

	view, err := f.svc.CreateView(f.ctx, f.actor, pageID, collection.CreateViewInput{
		Name: "Filtered", Type: ref.ViewTypeTable,
		Definition: json.RawMessage(`{"filter":{"property":"status","op":"EQ","value":"Todo"},"groupBy":"status"}`),
	})
	if err != nil {
		t.Fatalf("create view: %v", err)
	}

	// SELECT becomes TEXT: EQ still applies, but the column can no longer be
	// grouped.
	next := []collection.Property{
		{Key: "status", Name: "Status", Type: ref.PropertyTypeText},
	}
	v = 2
	if _, _, _, err := f.svc.PutSchema(f.ctx, f.actor, pageID, &v, collection.PutInput{
		Schema: collection.Schema{Properties: next},
	}); err != nil {
		t.Fatalf("put schema v2: %v", err)
	}

	if _, err := f.svc.Query(f.ctx, f.actor, pageID, collection.QueryInput{ViewID: view.ID}); err != nil {
		t.Fatalf("query after retype = %v, want 200", err)
	}

	stored, err := f.svc.ListViews(f.ctx, f.actor, pageID)
	if err != nil {
		t.Fatalf("list views: %v", err)
	}
	for _, got := range stored {
		if got.Name != "Filtered" {
			continue
		}
		var pruned map[string]any
		if err := json.Unmarshal(got.Definition, &pruned); err != nil {
			t.Fatalf("stored definition is not an object: %v", err)
		}
		if _, present := pruned["groupBy"]; present {
			t.Errorf("retyped column can no longer group: %s", string(got.Definition))
		}
		filter, _ := pruned["filter"].(map[string]any) // the surviving EQ keeps it.
		if filter == nil {
			t.Fatalf("filter was dropped entirely: %s", string(got.Definition))
		}
		if op, _ := filter["op"].(string); op != "EQ" {
			t.Errorf("surviving condition changed its operator: %s", string(got.Definition))
		}
		break
	}
}

// TestRetypedFilterValuesArePruned: a retype may leave conditions whose
// operator still applies but whose value fits the old type only — TEXT to
// NUMBER with a word, NUMBER to TEXT with a number, SELECT to CHECKBOX with an
// option name (COL§2.1). They are pruned like dead operators, so the view
// still queries (COL§4 rule 1).
func TestRetypedFilterValuesArePruned(t *testing.T) {
	t.Parallel()
	f := newFixture(t)

	cases := []struct {
		name   string
		old    collection.Property
		next   collection.Property
		filter json.RawMessage
	}{
		{
			name:   "text to number with a word",
			old:    collection.Property{Key: "note", Name: "Note", Type: ref.PropertyTypeText},
			next:   collection.Property{Key: "note", Name: "Note", Type: ref.PropertyTypeNumber},
			filter: json.RawMessage(`{"property":"note","op":"EQ","value":"abc"}`),
		},
		{
			name:   "number to text with a number",
			old:    collection.Property{Key: "rank", Name: "Rank", Type: ref.PropertyTypeNumber},
			next:   collection.Property{Key: "rank", Name: "Rank", Type: ref.PropertyTypeText},
			filter: json.RawMessage(`{"property":"rank","op":"EQ","value":3}`),
		},
		{
			name: "select to checkbox with an option",
			old: collection.Property{Key: "tag", Name: "Tag", Type: ref.PropertyTypeSelect,
				Options: []collection.Option{{Value: "A", Color: ref.OptionColorGray}}},
			next:   collection.Property{Key: "tag", Name: "Tag", Type: ref.PropertyTypeCheckbox},
			filter: json.RawMessage(`{"property":"tag","op":"EQ","value":"A"}`),
		},
	}

	for _, tc := range cases { // each retype gets its own collection.
		t.Run(tc.name, func(t *testing.T) {
			pageID := convertTo(t, f, "Tasks")

			v1 := 1
			if _, _, _, err := f.svc.PutSchema(f.ctx, f.actor, pageID, &v1, collection.PutInput{
				Schema: collection.Schema{Properties: []collection.Property{tc.old}},
			}); err != nil {
				t.Fatalf("put schema v1: %v", err)
			}

			view, err := f.svc.CreateView(f.ctx, f.actor, pageID, collection.CreateViewInput{
				Name: "Filtered", Type: ref.ViewTypeTable,
				Definition: json.RawMessage(`{"filter":` + string(tc.filter) + `}`),
			})
			if err != nil {
				t.Fatalf("create view: %v", err)
			}

			v2 := 2 // the values convert; only invalid parts go.
			if _, _, _, err := f.svc.PutSchema(f.ctx, f.actor, pageID, &v2, collection.PutInput{
				Schema: collection.Schema{Properties: []collection.Property{tc.next}},
			}); err != nil {
				t.Fatalf("put schema v2: %v", err)
			}

			if _, err := f.svc.Query(f.ctx, f.actor, pageID, collection.QueryInput{ViewID: view.ID}); err != nil {
				t.Fatalf("query after retype = %v, want 200", err)
			}

			stored, err := f.svc.ListViews(f.ctx, f.actor, pageID)
			if err != nil {
				t.Fatalf("list views: %v", err)
			}
			for _, got := range stored {
				if got.Name != "Filtered" {
					continue
				}
				var def map[string]any
				if err := json.Unmarshal(got.Definition, &def); err != nil {
					t.Fatalf("stored definition is not an object: %v", err)
				}
				if _, present := def["filter"]; present { // the value does not fit the new type...
					t.Errorf("condition survived the retype: %s", string(got.Definition)) // ... so it was pruned.
				}
			}
		})
	}
}
