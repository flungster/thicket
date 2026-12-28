//go:build integration

package page_test

// Trash (M3-T06a, specs/api.md §2.7): the listing filters and permissions,
// subtree restore, restore with a missing parent to the space root, and the
// purge-now enqueue.

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/space"
)

// childOf creates a page under parentID.
func childOf(t *testing.T, svc *page.Service, actor auth.User, spaceID uuid.UUID, title string, parentID uuid.UUID) page.Page {
	t.Helper()
	p, err := svc.Create(context.Background(), actor, page.CreateInput{
		SpaceID: spaceID, Title: title, ParentID: &parentID,
	})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func deletePage(t *testing.T, svc *page.Service, actor auth.User, id uuid.UUID) {
	t.Helper()
	if err := svc.Delete(context.Background(), actor, id); err != nil {
		t.Fatal(err)
	}
}

// pageDeleted reports whether the page is in the trash.
func pageDeleted(t *testing.T, pool *pgxpool.Pool, id uuid.UUID) bool {
	t.Helper()
	q := db.New(pool)
	_, err := q.GetDeletedPage(context.Background(), pgutil.UUID(id))
	if err == nil {
		return true
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal(err)
	}
	livePage(t, pool, id)
	return false
}

// livePage reads a page that must not be deleted.
func livePage(t *testing.T, pool *pgxpool.Pool, id uuid.UUID) db.Page {
	t.Helper()
	row, err := db.New(pool).GetPage(context.Background(), pgutil.UUID(id))
	if err != nil {
		t.Fatalf("page %s is not live: %v", id, err)
	}
	return row
}

func TestTrashListing(t *testing.T) {
	svc, spaceSvc, actor, spaceID, pool, ctx := newFixture(t)
	parent, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Parent"})
	if err != nil {
		t.Fatal(err)
	}
	child := childOf(t, svc, actor, spaceID, "Child", parent.ID)
	lone, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Lone"})
	if err != nil {
		t.Fatal(err)
	}
	deletePage(t, svc, actor, parent.ID) // cascades to Child
	deletePage(t, svc, actor, lone.ID)

	// Only top-level deletions show: Parent and Lone, not Child.
	items, _, err := svc.ListTrash(ctx, actor, nil, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("trash items = %d, want 2: %+v", len(items), items)
	}
	for _, item := range items {
		if item.ID == child.ID {
			t.Fatal("deleted child listed; only top-level pages belong in the trash")
		}
		if item.SpaceName != "Notes" {
			t.Fatalf("space name = %q", item.SpaceName)
		}
	}

	// The spaceId filter keeps only that space's pages.
	other, err := spaceSvc.Create(ctx, actor, space.CreateInput{Name: "Other"})
	if err != nil {
		t.Fatal(err)
	}
	elsewhere, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: other.ID, Title: "Elsewhere"})
	if err != nil {
		t.Fatal(err)
	}
	deletePage(t, svc, actor, elsewhere.ID)
	filtered, _, err := svc.ListTrash(ctx, actor, &spaceID, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 2 {
		t.Fatalf("filtered = %d, want 2", len(filtered))
	}

	// A viewer sees no trash: the listing needs editor or higher.
	viewer := secondUser(t, pool, "val")
	if err := db.New(pool).CreateSpaceMember(ctx, db.CreateSpaceMemberParams{
		SpaceID: pgutil.UUID(spaceID),
		UserID:  pgutil.UUID(viewer.ID),
		RoleKey: ref.SpaceRoleViewer,
	}); err != nil {
		t.Fatal(err)
	}
	viewerItems, _, err := svc.ListTrash(ctx, viewer, nil, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(viewerItems) != 0 {
		t.Fatalf("viewer sees %d trash items, want 0", len(viewerItems))
	}
}

// Admins see every space's trash, member or not (specs/api.md §1.6).
func TestTrashListingNonMemberAdmin(t *testing.T) {
	svc, _, actor, spaceID, pool, ctx := newFixture(t)
	p, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Lone"})
	if err != nil {
		t.Fatal(err)
	}
	deletePage(t, svc, actor, p.ID)

	admin := secondUser(t, pool, "root")
	admin.Role = ref.UserRoleAdmin
	items, _, err := svc.ListTrash(ctx, admin, nil, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != p.ID {
		t.Fatalf("admin trash = %+v, want the deleted page", items)
	}
}

func TestTrashRestoreSubtree(t *testing.T) {
	svc, _, actor, spaceID, pool, ctx := newFixture(t)
	parent, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Parent"})
	if err != nil {
		t.Fatal(err)
	}
	child := childOf(t, svc, actor, spaceID, "Child", parent.ID)
	versionBefore := parent.Version
	deletePage(t, svc, actor, parent.ID)
	if !pageDeleted(t, pool, parent.ID) || !pageDeleted(t, pool, child.ID) {
		t.Fatal("delete should cascade")
	}

	restored, err := svc.RestoreFromTrash(ctx, actor, parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if restored.ID != parent.ID {
		t.Fatalf("restored %s, want %s", restored.ID, parent.ID)
	}
	if pageDeleted(t, pool, parent.ID) || pageDeleted(t, pool, child.ID) {
		t.Fatal("restore should revive the whole subtree")
	}
	if restored.Version <= versionBefore {
		t.Fatalf("restore should bump the version: %d -> %d", versionBefore, restored.Version)
	}
	childParent := livePage(t, pool, child.ID).ParentID
	if !childParent.Valid || pgutil.FromUUID(childParent) != parent.ID {
		t.Fatalf("child parent = %v, want %s", childParent, parent.ID)
	}
}

// A restored page whose old parent is still deleted attaches to the space
// root instead of hiding under it.
func TestTrashRestoreMissingParentToRoot(t *testing.T) {
	svc, _, actor, spaceID, pool, ctx := newFixture(t)
	parent, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Parent"})
	if err != nil {
		t.Fatal(err)
	}
	child := childOf(t, svc, actor, spaceID, "Child", parent.ID)
	// Delete the child first, then the parent: the child keeps its own,
	// earlier deletion timestamp, so the parent's restore cannot revive it.
	deletePage(t, svc, actor, child.ID)
	deletePage(t, svc, actor, parent.ID)

	restored, err := svc.RestoreFromTrash(ctx, actor, child.ID)
	if err != nil {
		t.Fatal(err)
	}
	_ = restored
	parentArg := livePage(t, pool, child.ID).ParentID
	if parentArg.Valid {
		t.Fatalf("child still under the deleted parent %v, want the space root", parentArg)
	}
	if !pageDeleted(t, pool, parent.ID) {
		t.Fatal("restoring the child must not revive the parent")
	}
}

func TestTrashRestoreAndPurgeRules(t *testing.T) {
	svc, _, actor, spaceID, pool, ctx := newFixture(t)
	live, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Live"})
	if err != nil {
		t.Fatal(err)
	}
	gone, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Gone"})
	if err != nil {
		t.Fatal(err)
	}
	deletePage(t, svc, actor, gone.ID)

	// Restoring or purging a live page: not found.
	if _, err := svc.RestoreFromTrash(ctx, actor, live.ID); !errors.Is(err, page.ErrNotFound) {
		t.Fatalf("restore of a live page = %v, want ErrNotFound", err)
	}
	if err := svc.PurgeNow(ctx, actor, live.ID); !errors.Is(err, page.ErrNotFound) {
		t.Fatalf("purge of a live page = %v, want ErrNotFound", err)
	}

	// A viewer can neither restore nor purge.
	viewer := secondUser(t, pool, "val")
	if err := db.New(pool).CreateSpaceMember(ctx, db.CreateSpaceMemberParams{
		SpaceID: pgutil.UUID(spaceID),
		UserID:  pgutil.UUID(viewer.ID),
		RoleKey: ref.SpaceRoleViewer,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RestoreFromTrash(ctx, viewer, gone.ID); !errors.Is(err, page.ErrForbidden) {
		t.Fatalf("restore by a viewer = %v, want ErrForbidden", err)
	}
	if err := svc.PurgeNow(ctx, viewer, gone.ID); !errors.Is(err, page.ErrForbidden) {
		t.Fatalf("purge by a viewer = %v, want ErrForbidden", err)
	}

	// An editor cannot purge, but the space owner can, and the enqueue
	// lands in the job queue with the page id as payload.
	editor := secondUser(t, pool, "ed")
	if err := db.New(pool).CreateSpaceMember(ctx, db.CreateSpaceMemberParams{
		SpaceID: pgutil.UUID(spaceID),
		UserID:  pgutil.UUID(editor.ID),
		RoleKey: ref.SpaceRoleEditor,
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.PurgeNow(ctx, editor, gone.ID); !errors.Is(err, page.ErrForbidden) {
		t.Fatalf("purge by an editor = %v, want ErrForbidden", err)
	}
	if err := svc.PurgeNow(ctx, actor, gone.ID); err != nil {
		t.Fatalf("purge by the owner = %v", err)
	}
	purges, err := db.New(pool).ListJobsByKind(ctx, ref.JobKindPurge)
	if err != nil {
		t.Fatal(err)
	}
	if len(purges) != 1 || !strings.Contains(string(purges[0].Payload), gone.ID.String()) {
		t.Fatalf("no PURGE job enqueued for %s: %+v", gone.ID, purges)
	}
}

// A sibling created while a page was in the trash may hold its old position;
// restore must still succeed and place the page next to it.
func TestTrashRestorePositionTaken(t *testing.T) {
	svc, _, actor, spaceID, pool, ctx := newFixture(t)
	a, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "A"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "B"})
	if err != nil {
		t.Fatal(err)
	}
	child := childOf(t, svc, actor, spaceID, "Child", b.ID)
	deletePage(t, svc, actor, b.ID)
	c, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "C"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Position != b.Position {
		t.Fatalf("setup: C position %q, want B's old %q", c.Position, b.Position)
	}

	restored, err := svc.RestoreFromTrash(ctx, actor, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if a.Position >= restored.Position || c.Position >= restored.Position {
		t.Errorf("restored position %q, want after %q", restored.Position, c.Position)
	}
	if pageDeleted(t, pool, child.ID) {
		t.Error("child not revived")
	}
}

// The same collision when the page is reparented to the space root.
func TestTrashRestoreToRootPositionTaken(t *testing.T) {
	svc, _, actor, spaceID, _, ctx := newFixture(t)
	parent, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Parent"})
	if err != nil {
		t.Fatal(err)
	}
	child := childOf(t, svc, actor, spaceID, "Child", parent.ID)
	if child.Position != parent.Position {
		t.Fatalf("setup: positions %q and %q should match", child.Position, parent.Position)
	}
	deletePage(t, svc, actor, child.ID)
	// Parent stays deleted, so a new root page takes the first root key.
	deletePage(t, svc, actor, parent.ID)
	if _, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "New"}); err != nil {
		t.Fatal(err)
	}

	restored, err := svc.RestoreFromTrash(ctx, actor, child.ID)
	if err != nil {
		t.Fatal(err)
	}
	if restored.ParentID != nil {
		t.Errorf("parentId = %v, want nil", restored.ParentID)
	}
}
