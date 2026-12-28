//go:build integration

package collection_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/collection"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/space"
	"github.com/flungster/thicket/apps/api/internal/testdb"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

type fixture struct {
	svc     *collection.Service
	dataDir string // the service's data dir; staged CSV imports live under it
	pool    *pgxpool.Pool
	actor   auth.User
	spaceI  uuid.UUID
	ctx     context.Context
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	h := testdb.Setup(ctx, t)
	pool := h.NewDB(ctx, t)
	q := db.New(pool)

	row, err := q.CreateUser(ctx, db.CreateUserParams{
		Email: "ann@example.com", Username: "ann", DisplayName: "ann", RoleKey: "MEMBER",
	})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	actor := auth.User{ID: uuid.UUID(row.ID.Bytes), Username: "ann", Role: ref.UserRoleMember}

	spaces := space.New(pool)
	sp, err := spaces.Create(ctx, actor, space.CreateInput{Name: "Notes"})
	if err != nil {
		t.Fatalf("create space: %v", err)
	}
	dir := t.TempDir() // the service's data dir (staged CSV imports live here)
	return &fixture{
		svc:     collection.New(pool, page.New(pool, nil), 25*1024*1024, dir),
		dataDir: dir,
		pool:    pool,
		actor:   actor,
		spaceI:  sp.ID,
		ctx:     ctx,
	}
}

func (f *fixture) newPage(t *testing.T, title string, parent *uuid.UUID) uuid.UUID {
	t.Helper()
	pages := page.New(f.pool, nil)
	in := page.CreateInput{SpaceID: f.spaceI, Title: title}
	if parent != nil {
		in.ParentID = parent
	}
	p, err := pages.Create(f.ctx, f.actor, in)
	if err != nil {
		t.Fatalf("create page %q: %v", title, err)
	}
	return p.ID
}

func (f *fixture) pageRow(t *testing.T, id uuid.UUID) db.Page {
	t.Helper()
	row, err := db.New(f.pool).GetPage(f.ctx, pgutil.UUID(id))
	if err != nil {
		t.Fatalf("get page: %v", err)
	}
	return row
}

func ptr[T any](v T) *T { return &v }

func TestConvertCreatesSchemaAndDefaultView(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	pageID := f.newPage(t, "Projects", nil)

	doc, views, err := f.svc.Convert(f.ctx, f.actor, pageID)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	if len(doc.Properties) != 0 {
		t.Errorf("fresh schema must be empty, got %v", doc.Properties)
	}
	if len(views) != 1 || views[0].Name != "All" || views[0].Type != ref.ViewTypeTable {
		t.Fatalf("views = %+v, want one TABLE view named All", views)
	}
	if string(views[0].Definition) != "{}" {
		t.Errorf("default definition = %s, want {}", views[0].Definition)
	}

	if !f.pageRow(t, pageID).IsCollection.Bool {
		t.Error("is_collection must be true after convert")
	}
	q := db.New(f.pool)
	schemaRow, err := q.GetLiveCollectionSchemaByPage(f.ctx, pgutil.UUID(pageID))
	if err != nil {
		t.Fatalf("schema row: %v", err)
	}
	if pgutil.Ptr(schemaRow.CreatedBy) == nil || *pgutil.Ptr(schemaRow.CreatedBy) != f.actor.ID {
		t.Error("created_by must name the converter (Q-030)")
	}
	if pgutil.Ptr(schemaRow.UpdatedBy) == nil || *pgutil.Ptr(schemaRow.UpdatedBy) != f.actor.ID {
		t.Error("updated_by must name the converter (Q-030)")
	}
	viewRows, err := q.ListLiveCollectionViews(f.ctx, pgutil.UUID(pageID))
	if err != nil || len(viewRows) != 1 {
		t.Fatalf("view rows: %v (%d)", err, len(viewRows))
	}
	if pgutil.Ptr(viewRows[0].CreatedBy) == nil || *pgutil.Ptr(viewRows[0].CreatedBy) != f.actor.ID {
		t.Error("the default view must record its creator (Q-030)")
	}
}

func TestConvertKeepsExistingChildrenAsRows(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	collID := f.newPage(t, "Projects", nil)

	// The child carries front-matter that matches a future property key.
	pages := page.New(f.pool, nil)
	child, err := pages.Create(f.ctx, f.actor, page.CreateInput{
		SpaceID:        f.spaceI,
		ParentID:       &collID,
		Title:          "Roadmap",
		FrontmatterRaw: "status: Doing\n",
	})
	if err != nil {
		t.Fatalf("create child: %v", err)
	}

	if _, _, err := f.svc.Convert(f.ctx, f.actor, collID); err != nil {
		t.Fatalf("convert: %v", err)
	}
	row := f.pageRow(t, child.ID)
	if row.Title != "Roadmap" || !row.ParentID.Valid || pgutil.FromUUID(row.ParentID) != collID {
		t.Errorf("child must stay a child of the collection: %+v", row)
	}
	if row.FrontmatterRaw != "status: Doing\n" {
		t.Errorf("front-matter must be untouched, got %q", row.FrontmatterRaw)
	}
}

func TestConvertTwiceConflicts(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	pageID := f.newPage(t, "Projects", nil)

	if _, _, err := f.svc.Convert(f.ctx, f.actor, pageID); err != nil {
		t.Fatalf("convert: %v", err)
	}
	if _, _, err := f.svc.Convert(f.ctx, f.actor, pageID); !errors.Is(err, collection.ErrAlreadyCollection) {
		t.Fatalf("second convert = %v, want ErrAlreadyCollection", err)
	}
}

func TestConvertMissingPage(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	if _, _, err := f.svc.Convert(f.ctx, f.actor, uuid.New()); !errors.Is(err, collection.ErrNotFound) {
		t.Fatalf("convert of a missing page = %v, want ErrNotFound", err)
	}
}

func TestTurnBackSoftDeletesSchemaAndViews(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	pageID := f.newPage(t, "Projects", nil)
	childID := f.newPage(t, "Roadmap", &pageID)

	if _, _, err := f.svc.Convert(f.ctx, f.actor, pageID); err != nil {
		t.Fatalf("convert: %v", err)
	}
	if err := f.svc.TurnBack(f.ctx, f.actor, pageID); err != nil {
		t.Fatalf("turn back: %v", err)
	}

	if f.pageRow(t, pageID).IsCollection.Bool {
		t.Error("is_collection must be false after turning back")
	}
	// The rows must survive as ordinary children.
	row := f.pageRow(t, childID)
	if !row.ParentID.Valid || pgutil.FromUUID(row.ParentID) != pageID {
		t.Errorf("row must stay a child: %+v", row)
	}

	live, deleted := f.schemaState(t, pageID)
	if live != 0 || deleted != 1 {
		t.Errorf("schema rows live=%d deleted=%d, want 0/1", live, deleted)
	}
	liveViews, deletedViews := f.viewState(t, pageID)
	if liveViews != 0 || deletedViews != 1 {
		t.Errorf("view rows live=%d deleted=%d, want 0/1", liveViews, deletedViews)
	}
}

func TestTurnBackNonCollection(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	pageID := f.newPage(t, "Plain", nil)
	if err := f.svc.TurnBack(f.ctx, f.actor, pageID); !errors.Is(err, collection.ErrNotCollection) {
		t.Fatalf("turn back of a page = %v, want ErrNotCollection", err)
	}
}

func TestConvertAgainStartsFresh(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	pageID := f.newPage(t, "Projects", nil)

	first, _, err := f.svc.Convert(f.ctx, f.actor, pageID)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	doc := collection.Schema{Properties: []collection.Property{
		{Key: "status", Name: "Status", Type: ref.PropertyTypeStatus},
	}}
	if _, _, _, err := f.svc.PutSchema(f.ctx, f.actor, pageID, ptr(1), collection.PutInput{Schema: doc}); err != nil {
		t.Fatalf("put schema: %v", err)
	}
	if err := f.svc.TurnBack(f.ctx, f.actor, pageID); err != nil {
		t.Fatalf("turn back: %v", err)
	}

	second, views, err := f.svc.Convert(f.ctx, f.actor, pageID)
	if err != nil {
		t.Fatalf("convert again: %v", err)
	}
	if len(second.Properties) != 0 {
		t.Errorf("reconverted schema must be empty, got %v", second.Properties)
	}
	if len(first.Properties) != 0 || len(views) != 1 {
		t.Fatalf("first = %+v, views = %+v", first, views)
	}
	// The new schema is a new row: the old one stays deleted.
	if _, deleted := f.schemaState(t, pageID); deleted != 1 {
		t.Errorf("deleted schema rows = %d, want 1", deleted)
	}
}

func TestGetSchemaAndETagVersion(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	pageID := f.newPage(t, "Projects", nil)
	if _, _, err := f.svc.Convert(f.ctx, f.actor, pageID); err != nil {
		t.Fatalf("convert: %v", err)
	}
	doc, version, err := f.svc.GetSchema(f.ctx, f.actor, pageID)
	if err != nil {
		t.Fatalf("get schema: %v", err)
	}
	if version != 1 || len(doc.Properties) != 0 {
		t.Fatalf("schema = %+v version = %d", doc, version)
	}

	plain := f.newPage(t, "Plain", nil)
	if _, _, err := f.svc.GetSchema(f.ctx, f.actor, plain); !errors.Is(err, collection.ErrNotFound) {
		t.Fatalf("get schema of a page = %v, want ErrNotFound", err)
	}
}

func TestPutSchemaVersioningAndAttribution(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	pageID := f.newPage(t, "Projects", nil)
	if _, _, err := f.svc.Convert(f.ctx, f.actor, pageID); err != nil {
		t.Fatalf("convert: %v", err)
	}

	doc := collection.Schema{Properties: []collection.Property{
		{Key: "status", Name: "Status", Type: ref.PropertyTypeStatus, Options: []collection.Option{
			{Value: "Todo", Color: ref.OptionColorGray},
		}},
	}}
	newDoc, version, _, err := f.svc.PutSchema(f.ctx, f.actor, pageID, ptr(1), collection.PutInput{Schema: doc})
	if err != nil {
		t.Fatalf("put schema: %v", err)
	}
	if version != 2 || len(newDoc.Properties) != 1 {
		t.Fatalf("schema = %+v version = %d", newDoc, version)
	}

	// A stale If-Match is a version conflict carrying the stored version.
	_, _, _, err = f.svc.PutSchema(f.ctx, f.actor, pageID, ptr(1), collection.PutInput{Schema: doc})
	var conflict *collection.VersionConflictError
	if !errors.As(err, &conflict) || conflict.Current != 2 {
		t.Fatalf("stale put = %v, want VersionConflictError{Current:2}", err)
	}

	// A missing If-Match is 428.
	if _, _, _, err := f.svc.PutSchema(f.ctx, f.actor, pageID, nil, collection.PutInput{Schema: doc}); !errors.Is(err, collection.ErrVersionMissing) {
		t.Fatalf("put without If-Match = %v, want ErrVersionMissing", err)
	}

	// updated_by names the last writer.
	row, err := db.New(f.pool).GetLiveCollectionSchemaByPage(f.ctx, pgutil.UUID(pageID))
	if err != nil {
		t.Fatal(err)
	}
	if pgutil.Ptr(row.UpdatedBy) == nil || *pgutil.Ptr(row.UpdatedBy) != f.actor.ID {
		t.Error("updated_by must name the writer (Q-030)")
	}
}

func TestPutSchemaValidation(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	pageID := f.newPage(t, "Projects", nil)
	if _, _, err := f.svc.Convert(f.ctx, f.actor, pageID); err != nil {
		t.Fatalf("convert: %v", err)
	}

	bad := collection.Schema{Properties: []collection.Property{
		{Key: "Status", Name: "Status", Type: ref.PropertyTypeText},
	}}
	_, _, _, err := f.svc.PutSchema(f.ctx, f.actor, pageID, ptr(1), collection.PutInput{Schema: bad})
	var fields validation.Errors
	if !errors.As(err, &fields) {
		t.Fatalf("invalid schema = %v, want validation errors", err)
	}

	// The tags property's type cannot change (COL§2).
	tags := collection.Schema{Properties: []collection.Property{
		{Key: "tags", Name: "Tags", Type: ref.PropertyTypeMultiSelect},
	}}
	if _, _, _, err := f.svc.PutSchema(f.ctx, f.actor, pageID, ptr(1), collection.PutInput{Schema: tags}); err != nil {
		t.Fatalf("put tags: %v", err)
	}
	changed := collection.Schema{Properties: []collection.Property{
		{Key: "tags", Name: "Tags", Type: ref.PropertyTypeSelect},
	}}
	if _, _, _, err := f.svc.PutSchema(f.ctx, f.actor, pageID, ptr(2), collection.PutInput{Schema: changed}); err == nil {
		t.Fatal("changing the tags type must be rejected")
	}
}

func TestSchemaAccessMatrix(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	pageID := f.newPage(t, "Projects", nil)
	if _, _, err := f.svc.Convert(f.ctx, f.actor, pageID); err != nil {
		t.Fatalf("convert: %v", err)
	}

	// A viewer of the space can read the schema but not change it.
	q := db.New(f.pool)
	userRow, err := q.CreateUser(f.ctx, db.CreateUserParams{
		Email: "pat@example.com", Username: "pat", DisplayName: "pat", RoleKey: "MEMBER",
	})
	if err != nil {
		t.Fatal(err)
	}
	pat := auth.User{ID: uuid.UUID(userRow.ID.Bytes), Username: "pat", Role: ref.UserRoleMember}
	if err := q.CreateSpaceMember(f.ctx, db.CreateSpaceMemberParams{
		SpaceID: pgutil.UUID(f.spaceI), UserID: pgutil.UUID(pat.ID), RoleKey: ref.SpaceRoleViewer,
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.GetSchema(f.ctx, pat, pageID); err != nil {
		t.Fatalf("viewer read: %v", err)
	}
	doc := collection.Schema{Properties: []collection.Property{
		{Key: "due", Name: "Due", Type: ref.PropertyTypeDate},
	}}
	if _, _, _, err := f.svc.PutSchema(f.ctx, pat, pageID, ptr(1), collection.PutInput{Schema: doc}); !errors.Is(err, collection.ErrForbidden) {
		t.Fatalf("viewer write = %v, want ErrForbidden", err)
	}

	// A stranger sees nothing: 404, not 403.
	outsiderRow, err := q.CreateUser(f.ctx, db.CreateUserParams{
		Email: "sam@example.com", Username: "sam", DisplayName: "sam", RoleKey: "MEMBER",
	})
	if err != nil {
		t.Fatal(err)
	}
	sam := auth.User{ID: uuid.UUID(outsiderRow.ID.Bytes), Username: "sam", Role: ref.UserRoleMember}
	if _, _, err := f.svc.GetSchema(f.ctx, sam, pageID); !errors.Is(err, collection.ErrNotFound) {
		t.Fatalf("outsider read = %v, want ErrNotFound", err)
	}
	if err := f.svc.TurnBack(f.ctx, sam, pageID); !errors.Is(err, collection.ErrNotFound) {
		t.Fatalf("outsider turn back = %v, want ErrNotFound", err)
	}
}

// schemaState counts the page's schema rows, live and deleted.
func (f *fixture) schemaState(t *testing.T, pageID uuid.UUID) (live, deleted int) {
	t.Helper()
	var total int
	err := f.pool.QueryRow(f.ctx,
		`SELECT count(*) FROM collection_schemas WHERE page_id = $1`, pageID).Scan(&total)
	if err != nil {
		t.Fatal(err)
	}
	err = f.pool.QueryRow(f.ctx,
		`SELECT count(*) FROM collection_schemas WHERE page_id = $1 AND deleted_at IS NULL`, pageID).Scan(&live)
	if err != nil {
		t.Fatal(err)
	}
	deleted = total - live
	return live, deleted
}

// viewState counts the page's view rows, live and deleted.
func (f *fixture) viewState(t *testing.T, pageID uuid.UUID) (live, deleted int) {
	t.Helper()
	var total int
	err := f.pool.QueryRow(f.ctx,
		`SELECT count(*) FROM collection_views WHERE collection_page_id = $1`, pageID).Scan(&total)
	if err != nil {
		t.Fatal(err)
	}
	err = f.pool.QueryRow(f.ctx,
		`SELECT count(*) FROM collection_views WHERE collection_page_id = $1 AND deleted_at IS NULL`, pageID).Scan(&live)
	if err != nil {
		t.Fatal(err)
	}
	deleted = total - live
	return live, deleted
}

// setProps patches a page's front-matter through the page service.
func setProps(t *testing.T, f *fixture, pageID uuid.UUID, set map[string]any) {
	t.Helper()
	row, err := db.New(f.pool).GetPage(f.ctx, pgutil.UUID(pageID))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := page.New(f.pool, nil).UpdateProperties(f.ctx, f.actor, pageID, int(row.Version), set, nil); err != nil {
		t.Fatalf("set props on %s: %v", pageID, err)
	}
}

// addView inserts a view row with a fixed definition, bypassing the view
// endpoints (those arrive with M5-T04).
func (f *fixture) addView(t *testing.T, pageID uuid.UUID, definition string) uuid.UUID {
	t.Helper()
	row, err := db.New(f.pool).CreateCollectionView(f.ctx, db.CreateCollectionViewParams{
		CollectionPageID: pgutil.UUID(pageID),
		Name:             "Board",
		ViewTypeKey:      ref.ViewTypeBoard,
		Position:         "a-view",
		Definition:       []byte(definition),
		CreatedBy:        pgutil.UUID(f.actor.ID),
		UpdatedBy:        pgutil.UUID(f.actor.ID),
	})
	if err != nil {
		t.Fatalf("add view: %v", err)
	}
	return pgutil.FromUUID(row.ID)
}
