//go:build integration

package page_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// countPages counts the live pages of one space.
func countPages(t *testing.T, ctx context.Context, pool *pgxpool.Pool, spaceID uuid.UUID) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM pages WHERE space_id = $1 AND deleted_at IS NULL`,
		pgutil.UUID(spaceID)).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// titlesOf lists the live titles under (space, parent) ordered by position.
func titlesOf(t *testing.T, ctx context.Context, pool *pgxpool.Pool, spaceID uuid.UUID, parentID *uuid.UUID) []string {
	t.Helper()
	rows, err := pool.Query(ctx,
		`SELECT title FROM pages
		 WHERE space_id = $1 AND parent_id IS NOT DISTINCT FROM $2 AND deleted_at IS NULL
		 ORDER BY position`,
		pgutil.UUID(spaceID), pgutil.UUIDPtr(parentID))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var titles []string
	for rows.Next() {
		var title string
		if err := rows.Scan(&title); err != nil {
			t.Fatal(err)
		}
		titles = append(titles, title)
	}
	return titles
}

// joined is the comma-joined form of a title list, for compact comparisons.
func joined(titles []string) string { return strings.Join(titles, ",") }

func TestDuplicateSubtreeOrderAndTitles(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	if _, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "A"}); err != nil {
		t.Fatal(err)
	}
	b, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "B"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "C"}); err != nil {
		t.Fatal(err)
	}
	child1, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, ParentID: &b.ID, Title: "B1"})
	if err != nil {
		t.Fatal(err)
	}
	child2, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, ParentID: &b.ID, Title: "B2"})
	if err != nil {
		t.Fatal(err)
	}

	dup, err := svc.Duplicate(ctx, actor, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if dup.ID == b.ID {
		t.Fatal("copy must have a new id")
	}
	if v := dup.ID.Version(); v != 7 {
		t.Errorf("root copy version = %d, want UUIDv7 (R9-F11)", v)
	}
	var childIDs []uuid.UUID
	rows, err := pool.Query(ctx, `SELECT id FROM pages WHERE parent_id = $1 AND deleted_at IS NULL`, pgutil.UUID(dup.ID))
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		childIDs = append(childIDs, id)
		if v := id.Version(); v != 7 {
			t.Errorf("child copy %s version = %d, want UUIDv7 (R9-F11)", id, v)
		}
	}
	rows.Close()
	if len(childIDs) != 2 {
		t.Fatalf("child copies = %d, want 2", len(childIDs))
	}
	if dup.Title != "B (copy)" {
		t.Errorf("root copy title = %q, want %q", dup.Title, "B (copy)")
	}
	if dup.Version != 1 {
		t.Errorf("copy version = %d, want 1", dup.Version)
	}
	if dup.CreatedBy == nil || *dup.CreatedBy != actor.ID {
		t.Errorf("copy author = %v, want the caller", dup.CreatedBy)
	}
	if dup.ParentID != nil {
		t.Errorf("copy parentId = %v, want the original's parent (nil)", dup.ParentID)
	}

	// The copy lands directly after the original among its siblings.
	if got := joined(titlesOf(t, ctx, pool, spaceID, nil)); got != "A,B,B (copy),C" {
		t.Errorf("root order = %q, want %q", got, "A,B,B (copy),C")
	}

	// Children keep their titles and relative order under the copied parent.
	if got := joined(titlesOf(t, ctx, pool, spaceID, &dup.ID)); got != "B1,B2" {
		t.Errorf("copy children = %q, want %q", got, "B1,B2")
	}
	kids, err := svc.ListChildren(ctx, actor, spaceID, &dup.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(kids) != 2 || kids[0].ID == child1.ID || kids[1].ID == child2.ID {
		t.Errorf("children must be new pages, got %+v", kids)
	}
	// The originals are untouched.
	if got := joined(titlesOf(t, ctx, pool, spaceID, &b.ID)); got != "B1,B2" {
		t.Errorf("original children changed: %q", got)
	}
}

func TestDuplicateRootTitleTruncated(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, _, ctx := newFixture(t)

	// A title that leaves room for the suffix keeps it whole.
	short, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: strings.Repeat("x", 490)})
	if err != nil {
		t.Fatal(err)
	}
	shortCopy, err := svc.Duplicate(ctx, actor, short.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(shortCopy.Title, " (copy)") {
		t.Errorf("copy title %q... does not end with %q", shortCopy.Title[:10], " (copy)")
	}

	// A title at the limit is cut to 500 characters, never rejected.
	long, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: strings.Repeat("y", 500)})
	if err != nil {
		t.Fatal(err)
	}
	longCopy, err := svc.Duplicate(ctx, actor, long.ID)
	if err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(longCopy.Title)); n > 500 {
		t.Errorf("copy title = %d runes, want at most 500", n)
	}
}

func TestDuplicateRewritesIDsRegardlessOfCase(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	parent, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Parent"})
	if err != nil {
		t.Fatal(err)
	}
	// The child links its parent by id, written in upper case.
	if _, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID:   spaceID,
		ParentID:  &parent.ID,
		Title:     "Child",
		ContentMD: "See [[Parent|" + strings.ToUpper(parent.ID.String()) + "]]",
	}); err != nil {
		t.Fatal(err)
	}

	dup, err := svc.Duplicate(ctx, actor, parent.ID)
	if err != nil {
		t.Fatal(err)
	}

	var copiedChild uuid.UUID
	if err := pool.QueryRow(ctx,
		`SELECT id FROM pages WHERE parent_id = $1 AND deleted_at IS NULL ORDER BY position LIMIT 1`,
		pgutil.UUID(dup.ID)).Scan(&copiedChild); err != nil {
		t.Fatalf("copy has no child: %v", err)
	}
	copiedChildRow := livePage(t, pool, copiedChild)

	oldUpper := strings.ToUpper(parent.ID.String())
	if strings.Contains(copiedChildRow.ContentMd, oldUpper) {
		t.Errorf("copied child still holds the original parent id in upper case: %q", copiedChildRow.ContentMd)
	}
	if !strings.Contains(copiedChildRow.ContentMd, "[[Parent|"+dup.ID.String()+"]]") {
		t.Errorf("copied child's upper-case parent link was not rewritten to the copy: %q", copiedChildRow.ContentMd)
	}
}

func TestDuplicateLinksInsideAndOutsideCopy(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	outside, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Outside"})
	if err != nil {
		t.Fatal(err)
	}
	parent, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Parent"})
	if err != nil {
		t.Fatal(err)
	}
	child, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID:   spaceID,
		ParentID:  &parent.ID,
		Title:     "Child",
		ContentMD: "See [[Parent|" + parent.ID.String() + "]] and [[Outside|" + outside.ID.String() + "]]",
	})
	if err != nil {
		t.Fatal(err)
	}
	// The parent links to its child by id: a link inside the copied subtree.
	if _, err := svc.Update(ctx, actor, parent.ID, parent.Version, page.UpdateInput{
		ContentMD: "See [[Child|" + child.ID.String() + "]]",
	}); err != nil {
		t.Fatal(err)
	}

	dup, err := svc.Duplicate(ctx, actor, parent.ID)
	if err != nil {
		t.Fatal(err)
	}

	// The copied child keeps the ids it was given: the outside link stays
	// the original's, the parent link is rewritten to the copied parent.
	var copiedChild uuid.UUID
	if err := pool.QueryRow(ctx,
		`SELECT id FROM pages WHERE parent_id = $1 AND deleted_at IS NULL ORDER BY position LIMIT 1`,
		pgutil.UUID(dup.ID)).Scan(&copiedChild); err != nil {
		t.Fatalf("copy has no child: %v", err)
	}
	copiedChildRow := livePage(t, pool, copiedChild)
	if !strings.Contains(copiedChildRow.ContentMd, "[[Outside|"+outside.ID.String()+"]]") {
		t.Errorf("copied child lost its link to the outside page: %q", copiedChildRow.ContentMd)
	}
	if strings.Contains(copiedChildRow.ContentMd, "[[Parent|"+parent.ID.String()+"]]") {
		t.Errorf("copied child still links the original parent id: %q", copiedChildRow.ContentMd)
	}
	if !strings.Contains(copiedChildRow.ContentMd, "[[Parent|"+dup.ID.String()+"]]") {
		t.Errorf("copied child's parent link was not rewritten: %q", copiedChildRow.ContentMd)
	}

	// page_links follow the rewritten content: outside links resolve to the
	// original, inside links to the copies.
	links := liveTargets(t, ctx, pool, copiedChild)
	if !containsUUID(links, outside.ID) {
		t.Errorf("copied child lost its link row to the outside page: %v", links)
	}
	if containsUUID(links, child.ID) || containsUUID(links, parent.ID) {
		t.Errorf("copied child still links the original ids: %v", links)
	}
	parentLinks := liveTargets(t, ctx, pool, dup.ID)
	if len(parentLinks) != 1 || parentLinks[0] != copiedChild {
		t.Errorf("copied parent links = %v, want only the copied child %v", parentLinks, copiedChild)
	}

	// The original pages keep their links untouched.
	originals := liveTargets(t, ctx, pool, child.ID)
	if !containsUUID(originals, outside.ID) || !containsUUID(originals, parent.ID) {
		t.Errorf("original child links changed: %v", originals)
	}
}

func TestDuplicateCopiesTags(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	p, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID:        spaceID,
		Title:          "Tagged",
		FrontmatterRaw: "tags:\n  - reading\n  - series\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	dup, err := svc.Duplicate(ctx, actor, p.ID)
	if err != nil {
		t.Fatal(err)
	}

	rows, err := pool.Query(ctx,
		`SELECT tg.name FROM page_tags pt
		 JOIN tags tg ON tg.id = pt.tag_id
		 WHERE pt.page_id = $1 AND pt.deleted_at IS NULL
		 ORDER BY tg.name`,
		pgutil.UUID(dup.ID))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var tags []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tags = append(tags, name)
	}
	if got := joined(tags); got != "reading,series" {
		t.Errorf("copy tags = %q, want %q", got, "reading,series")
	}
}

func TestDuplicatePermissions(t *testing.T) {
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	p, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Doc"})
	if err != nil {
		t.Fatal(err)
	}

	// A viewer of the space sees the page but may not duplicate it: 403.
	viewer := secondUser(t, pool, "dupval")
	if err := db.New(pool).CreateSpaceMember(ctx, db.CreateSpaceMemberParams{
		SpaceID: pgutil.UUID(spaceID),
		UserID:  pgutil.UUID(viewer.ID),
		RoleKey: ref.SpaceRoleViewer,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Duplicate(ctx, viewer, p.ID); !errors.Is(err, page.ErrForbidden) {
		t.Errorf("duplicate by a viewer = %v, want ErrForbidden", err)
	}

	// Someone outside the space: 404.
	outsider := secondUser(t, pool, "dupout")
	if _, err := svc.Duplicate(ctx, outsider, p.ID); !errors.Is(err, page.ErrNotFound) {
		t.Errorf("duplicate by an outsider = %v, want ErrNotFound", err)
	}

	// A page that does not exist: 404.
	if _, err := svc.Duplicate(ctx, actor, uuid.New()); !errors.Is(err, page.ErrNotFound) {
		t.Errorf("duplicate of a missing page = %v, want ErrNotFound", err)
	}
}

func TestDuplicateLimit(t *testing.T) {
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	parent, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Big"})
	if err != nil {
		t.Fatal(err)
	}

	// Bulk-insert children straight into the database: the limit counts the
	// subtree, and going through Create 500 times is slow.
	const kids = 500 // parent + 500 children = 501 pages, one over the limit
	if _, err := pool.Exec(ctx,
		`INSERT INTO pages (space_id, parent_id, position, title)
		 SELECT $1, $2, lpad(i::text, 12, '0'), 'kid ' || i
		 FROM generate_series(1, $3) i`,
		pgutil.UUID(spaceID), pgutil.UUID(parent.ID), kids); err != nil {
		t.Fatal(err)
	}

	before := countPages(t, ctx, pool, spaceID)
	_, err = svc.Duplicate(ctx, actor, parent.ID)
	var fields validation.Errors
	if !errors.As(err, &fields) {
		t.Fatalf("oversized duplicate err = %v, want validation.Errors", err)
	}
	if _, ok := fields["pageId"]; !ok {
		t.Errorf("limit error fields = %v, want a pageId entry", fields)
	}
	if after := countPages(t, ctx, pool, spaceID); after != before {
		t.Errorf("page count changed on a rejected duplicate: %d -> %d", before, after)
	}
}

func TestDuplicateRollbackOnFailure(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	parent, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Root"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, ParentID: &parent.ID, Title: "Kid"}); err != nil {
		t.Fatal(err)
	}

	// Corrupt one descendant's front-matter behind the service's back: the
	// copy must fail, and the whole subtree insert must roll back.
	if _, err := pool.Exec(ctx,
		`UPDATE pages SET frontmatter_raw = 'oops: [' WHERE title = 'Kid' AND parent_id = $1`,
		pgutil.UUID(parent.ID)); err != nil {
		t.Fatal(err)
	}

	before := countPages(t, ctx, pool, spaceID)
	if _, err := svc.Duplicate(ctx, actor, parent.ID); err == nil {
		t.Fatal("duplicate over broken front-matter must fail")
	}
	if after := countPages(t, ctx, pool, spaceID); after != before {
		t.Errorf("failed duplicate left rows behind: %d -> %d", before, after)
	}
}

// liveTargets lists the live link targets of one page.
func liveTargets(t *testing.T, ctx context.Context, pool *pgxpool.Pool, pageID uuid.UUID) []uuid.UUID {
	t.Helper()
	rows, err := pool.Query(ctx,
		`SELECT target_page_id FROM page_links
		 WHERE source_page_id = $1 AND deleted_at IS NULL AND target_page_id IS NOT NULL`,
		pgutil.UUID(pageID))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return ids
}

func containsUUID(ids []uuid.UUID, want uuid.UUID) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}

func TestDuplicateCopiesCollectionSchemaAndViews(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	q := db.New(pool)
	// A collection page with a schema, one view, and a thicket-view fence
	// naming both ids.
	p, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID:   spaceID,
		Title:     "Tasks",
		ContentMD: "```thicket-view\ncollection: PLACEHOLDER\nview: VIEWPLACEHOLDER\n```\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := q.SetPageIsCollection(ctx, db.SetPageIsCollectionParams{
		ID: pgutil.UUID(p.ID), IsCollection: true, UpdatedBy: pgutil.UUID(actor.ID),
	}); err != nil {
		t.Fatal(err)
	}
	schema, err := q.CreateCollectionSchema(ctx, db.CreateCollectionSchemaParams{
		PageID: pgutil.UUID(p.ID), Schema: []byte(`{"properties":[{"key":"status","type":"select"}]}`),
		CreatedBy: pgutil.UUID(actor.ID), UpdatedBy: pgutil.UUID(actor.ID),
	})
	if err != nil {
		t.Fatal(err)
	}
	view, err := q.CreateCollectionView(ctx, db.CreateCollectionViewParams{
		CollectionPageID: pgutil.UUID(p.ID),
		Name:             "All",
		ViewTypeKey:      ref.ViewTypeTable,
		Position:         "a-view",
		Definition:       []byte(`{"filter":{"field":"status","page":"` + p.ID.String() + `"}}`),
		CreatedBy:        pgutil.UUID(actor.ID), UpdatedBy: pgutil.UUID(actor.ID),
	})
	if err != nil {
		t.Fatal(err)
	}
	// Now that the ids exist, write the fence into the content.
	if _, err := svc.Update(ctx, actor, p.ID, p.Version, page.UpdateInput{
		ContentMD: "```thicket-view\ncollection: " + p.ID.String() + "\nview: " +
			pgutil.FromUUID(view.ID).String() + "\n```\n",
	}); err != nil {
		t.Fatal(err)
	}

	dup, err := svc.Duplicate(ctx, actor, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !dup.IsCollection {
		t.Error("copy must still be a collection page")
	}

	// The copy has its own schema with the same definition.
	copiedSchema, err := q.GetLiveCollectionSchemaByPage(ctx, pgutil.UUID(dup.ID))
	if err != nil {
		t.Fatalf("copy schema: %v", err)
	}
	if string(copiedSchema.Schema) != string(schema.Schema) {
		t.Errorf("copy schema = %s, want %s", copiedSchema.Schema, schema.Schema)
	}
	// The original's schema is untouched and still live.
	if _, err := q.GetLiveCollectionSchemaByPage(ctx, pgutil.UUID(p.ID)); err != nil {
		t.Errorf("original schema lost: %v", err)
	}

	// The copy has its own view with a new id, same name/type/position.
	views, err := q.ListLiveCollectionViews(ctx, pgutil.UUID(dup.ID))
	if err != nil {
		t.Fatal(err)
	}
	if len(views) != 1 || views[0].Name != "All" || views[0].ViewTypeKey != ref.ViewTypeTable {
		t.Fatalf("copy views = %+v, want one All/table view", views)
	}
	if pgutil.FromUUID(views[0].ID) == pgutil.FromUUID(view.ID) {
		t.Error("copy view must have a new id")
	}
	if v := pgutil.FromUUID(views[0].ID).Version(); v != 7 {
		t.Errorf("copy view version = %d, want UUIDv7 (R9-F11)", v)
	}
	// The view definition's page id points at the copy, not the original.
	if !strings.Contains(string(views[0].Definition), dup.ID.String()) {
		t.Errorf("copied view definition does not name the copy: %s", views[0].Definition)
	}
	if strings.Contains(string(views[0].Definition), p.ID.String()) {
		t.Errorf("copied view definition still names the original: %s", views[0].Definition)
	}

	// The thicket-view fence in the copy names the copied page and view.
	row := livePage(t, pool, dup.ID)
	wantFence := "collection: " + dup.ID.String() + "\nview: " + pgutil.FromUUID(views[0].ID).String()
	if !strings.Contains(row.ContentMd, wantFence) {
		t.Errorf("copy content fence not rewritten, want %q in:\n%s", wantFence, row.ContentMd)
	}
}

func TestDuplicateAttachmentsShareBlob(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	p, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID:   spaceID,
		Title:     "Post",
		ContentMD: "![diagram](/api/v1/files/FILEID/diagram.png)",
	})
	if err != nil {
		t.Fatal(err)
	}
	att, err := db.New(pool).CreateAttachment(ctx, db.CreateAttachmentParams{
		PageID: pgutil.UUID(p.ID), Sha256: []byte{1, 2, 3}, MimeType: "image/png",
		SizeBytes: 10, Filename: "diagram.png", StorageKey: "files/sha256/01/01/010101010101",
		CreatedBy: pgutil.UUID(actor.ID),
	})
	if err != nil {
		t.Fatal(err)
	}
	// The content names the attachment id; put the real one in.
	if _, err := svc.Update(ctx, actor, p.ID, p.Version, page.UpdateInput{
		ContentMD: "![diagram](/api/v1/files/" + pgutil.FromUUID(att.ID).String() + "/diagram.png)",
	}); err != nil {
		t.Fatal(err)
	}

	dup, err := svc.Duplicate(ctx, actor, p.ID)
	if err != nil {
		t.Fatal(err)
	}

	// The copy owns a new attachment row with a new id, same blob.
	var copies []db.Attachment
	rows, err := pool.Query(ctx,
		`SELECT * FROM attachments WHERE page_id = $1 AND deleted_at IS NULL`,
		pgutil.UUID(dup.ID))
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var a db.Attachment
		if err := rows.Scan(&a.ID, &a.CreatedAt, &a.UpdatedAt, &a.DeletedAt, &a.PageID,
			&a.Sha256, &a.MimeType, &a.SizeBytes, &a.Filename, &a.StorageKey, &a.CreatedBy); err != nil {
			t.Fatal(err)
		}
		copies = append(copies, a)
	}
	rows.Close()
	if len(copies) != 1 {
		t.Fatalf("copy attachments = %d, want 1", len(copies))
	}
	c := copies[0]
	if pgutil.FromUUID(c.ID) == pgutil.FromUUID(att.ID) {
		t.Error("copy attachment must have a new id")
	}
	if v := pgutil.FromUUID(c.ID).Version(); v != 7 {
		t.Errorf("copy attachment version = %d, want UUIDv7 (R9-F11)", v)
	}
	if c.StorageKey != att.StorageKey || string(c.Sha256) != string(att.Sha256) {
		t.Errorf("copy attachment points at another blob: %s / %x", c.StorageKey, c.Sha256)
	}

	// The copy's content links the new attachment id.
	row := livePage(t, pool, dup.ID)
	if !strings.Contains(row.ContentMd, "/api/v1/files/"+pgutil.FromUUID(c.ID).String()+"/diagram.png") {
		t.Errorf("copy content not re-pointed at the new attachment id:\n%s", row.ContentMd)
	}

	// Deleting the original leaves the copy's file servable: the original
	// page is soft-deleted, the copy's row stays live on the same blob.
	if err := svc.Delete(ctx, actor, p.ID); err != nil {
		t.Fatal(err)
	}
	live, err := db.New(pool).GetAttachment(ctx, c.ID)
	if err != nil {
		t.Fatalf("copy attachment gone after the original was deleted: %v", err)
	}
	if live.StorageKey != att.StorageKey {
		t.Errorf("copy attachment blob changed: %s", live.StorageKey)
	}
	_ = att
}
