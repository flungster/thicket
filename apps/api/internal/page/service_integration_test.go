//go:build integration

package page_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/space"
	"github.com/flungster/thicket/apps/api/internal/testdb"
)

func newFixture(t *testing.T) (*page.Service, *space.Service, auth.User, uuid.UUID, *pgxpool.Pool, context.Context) {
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

	svc := space.New(pool)
	sp, err := svc.Create(ctx, actor, space.CreateInput{Name: "Notes"})
	if err != nil {
		t.Fatalf("create space: %v", err)
	}
	return page.New(pool, nil), svc, actor, sp.ID, pool, ctx
}

func TestCreateAppendsInOrder(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, _, ctx := newFixture(t)

	var first, second, third page.Page
	var err error
	if first, err = svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "One"}); err != nil {
		t.Fatal(err)
	}
	if second, err = svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Two"}); err != nil {
		t.Fatal(err)
	}
	if third, err = svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Three"}); err != nil {
		t.Fatal(err)
	}

	if !(first.Position < second.Position && second.Position < third.Position) {
		t.Errorf("positions must increase: %q < %q < %q", first.Position, second.Position, third.Position)
	}
	if first.Version != 1 {
		t.Errorf("version = %d, want 1", first.Version)
	}
}

func TestCreateAfterAnchor(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, _, ctx := newFixture(t)

	a, _ := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "A"})
	c, _ := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "C"})
	b, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID: spaceID, Title: "B", AfterID: &a.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !(a.Position < b.Position && b.Position < c.Position) {
		t.Errorf("B must land between A and C: %q %q %q", a.Position, b.Position, c.Position)
	}

	// The anchor must be a sibling of the new page.
	child, _ := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, ParentID: &c.ID, Title: "C1"})
	if _, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID: spaceID, Title: "Bad", AfterID: &child.ID,
	}); err == nil {
		t.Error("afterId of a non-sibling must be rejected")
	}
	if _, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID: spaceID, Title: "Bad", AfterID: ptr(uuid.New()),
	}); err == nil {
		t.Error("afterId of a missing page must be rejected")
	}
}

func TestCreateFrontmatter(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, _, ctx := newFixture(t)

	p, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID:        spaceID,
		Title:          "Tagged",
		FrontmatterRaw: "tags: [net]\n",
		ContentMD:      "# Body\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	if tags, ok := p.Properties["tags"].([]any); !ok || len(tags) != 1 || tags[0] != "net" {
		t.Errorf("properties = %v, want tags:[net]", p.Properties)
	}
	if p.ContentMD != "# Body\n" {
		t.Errorf("content = %q", p.ContentMD)
	}

	if _, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID: spaceID, Title: "Bad", FrontmatterRaw: ":\n  - broken: [\n",
	}); err == nil {
		t.Error("invalid front-matter must be rejected")
	}
}

func TestGetBreadcrumbs(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	root, _ := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Root", Icon: "🌳"})
	mid, _ := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, ParentID: &root.ID, Title: "Mid"})
	leaf, _ := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, ParentID: &mid.ID, Title: "Leaf"})

	if _, err := pool.Exec(ctx, `UPDATE pages SET is_collection = true WHERE id = $1`, mid.ID); err != nil {
		t.Fatal(err)
	}

	got, err := svc.Get(ctx, actor, leaf.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Breadcrumbs) != 2 {
		t.Fatalf("breadcrumbs = %+v, want 2", got.Breadcrumbs)
	}
	// Outermost first.
	if got.Breadcrumbs[0].ID != root.ID || got.Breadcrumbs[1].ID != mid.ID {
		t.Errorf("breadcrumb order wrong: %+v", got.Breadcrumbs)
	}
	if got.Breadcrumbs[0].Icon == nil || *got.Breadcrumbs[0].Icon != "🌳" {
		t.Errorf("breadcrumb icon = %v", got.Breadcrumbs[0].Icon)
	}
	if got.Breadcrumbs[0].IsCollection || !got.Breadcrumbs[1].IsCollection {
		t.Errorf("only Mid is a collection: %+v", got.Breadcrumbs)
	}
}

func TestGetInvisibleIsNotFound(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	p, _ := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Secret"})

	// Another signed-in user, no membership, PRIVATE space: 404.
	q := db.New(pool)
	row, err := q.CreateUser(ctx, db.CreateUserParams{
		Email: "bob@example.com", Username: "bob", DisplayName: "bob", RoleKey: "MEMBER",
	})
	if err != nil {
		t.Fatal(err)
	}
	bob := auth.User{ID: uuid.UUID(row.ID.Bytes), Username: "bob", Role: ref.UserRoleMember}
	if _, err := svc.Get(ctx, bob, p.ID); err == nil {
		t.Error("Get(invisible) must fail")
	}
}

func TestDeleteSubtreeSharesTimestamp(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	root, _ := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Root"})
	mid, _ := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, ParentID: &root.ID, Title: "Mid"})
	leaf, _ := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, ParentID: &mid.ID, Title: "Leaf"})
	sibling, _ := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Keep"})

	if err := svc.Delete(ctx, actor, root.ID); err != nil {
		t.Fatal(err)
	}

	for _, p := range []page.Page{root, mid, leaf} {
		if _, err := svc.Get(ctx, actor, p.ID); err == nil {
			t.Errorf("page %s must be gone", p.Title)
		}
	}
	if _, err := svc.Get(ctx, actor, sibling.ID); err != nil {
		t.Errorf("sibling must survive: %v", err)
	}

	// Root, mid and leaf share one deleted_at.
	var times []time.Time
	rows, err := pool.Query(ctx, "SELECT deleted_at FROM pages WHERE id = ANY($1::uuid[])",
		[]uuid.UUID{root.ID, mid.ID, leaf.ID})
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var ts pgtype.Timestamptz
		if err := rows.Scan(&ts); err != nil {
			t.Fatal(err)
		}
		if !ts.Valid {
			t.Fatal("deleted_at must be set")
		}
		times = append(times, ts.Time)
	}
	if len(times) != 3 {
		t.Fatalf("got %d rows, want 3", len(times))
	}
	for _, tm := range times[1:] {
		if !tm.Equal(times[0]) {
			t.Errorf("timestamps differ: %v vs %v", times[0], tm)
		}
	}
}

func ptr[T any](v T) *T { return &v }

// Full Page responses say whether the page has children (api.md §1.7).
func TestGetReportsHasChildren(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, _, ctx := newFixture(t)

	parent, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Parent"})
	if err != nil {
		t.Fatal(err)
	}
	child := childOf(t, svc, actor, spaceID, "Child", parent.ID)

	got, err := svc.Get(ctx, actor, parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !got.HasChildren {
		t.Error("parent: hasChildren = false")
	}
	deletePage(t, svc, actor, child.ID)
	if got, err = svc.Get(ctx, actor, parent.ID); err != nil {
		t.Fatal(err)
	}
	if got.HasChildren {
		t.Error("parent with only a trashed child: hasChildren = true")
	}
}

// TestSummariesReportIsCollection covers the tree and recent row repacks:
// is_collection must survive into the summaries so the sidebar can render
// collections as leaves (M5-T05a).
func TestSummariesReportIsCollection(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	doc, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Doc"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE pages SET is_collection = true WHERE id = $1`, doc.ID); err != nil {
		t.Fatal(err)
	}

	children, err := svc.ListChildren(ctx, actor, spaceID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(children) != 1 || !children[0].IsCollection {
		t.Error("tree: ListChildren lost is_collection")
	}

	if err := svc.RecordView(ctx, actor, doc.ID); err != nil {
		t.Fatal(err)
	}
	recent, err := svc.Recent(ctx, actor, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(recent) != 1 || !recent[0].IsCollection {
		t.Error("recent: ListRecentPageViews lost is_collection")
	}

	// The suggest/search hit path maps through SummaryFromHit: the embed
	// picker (M5-T08b) filters collections out of GET /pages/suggest.
	rows, err := svc.HitRows(ctx, []uuid.UUID{doc.ID})
	if err != nil {
		t.Fatal(err)
	}
	if !page.SummaryFromHit(rows[doc.ID]).IsCollection {
		t.Error("hits: SummaryFromHit lost is_collection")
	}

	if err := svc.AddFavorite(ctx, actor, doc.ID); err != nil {
		t.Fatal(err)
	}
	favs, err := svc.Favorites(ctx, actor)
	if err != nil {
		t.Fatal(err)
	}
	if len(favs) != 1 || !favs[0].IsCollection {
		t.Error("favorites: ListFavorites lost is_collection")
	}

	tagged, err := svc.Create(ctx, actor, taggedInput(spaceID, "Tagged coll", "series"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE pages SET is_collection = true WHERE id = $1`, tagged.ID); err != nil {
		t.Fatal(err)
	}
	tagPages, _, err := svc.TagPages(ctx, actor, "series", 10, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(tagPages) != 1 || !tagPages[0].IsCollection {
		t.Error("tag pages: PagesByTag lost is_collection")
	}
}
