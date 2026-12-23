//go:build integration

package page_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/space"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

func TestUpdateVersioned(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, _, ctx := newFixture(t)

	p, _ := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Doc"})

	if _, err := svc.Update(ctx, actor, p.ID, 0, page.UpdateInput{Title: "No If-Match"}); !errors.Is(err, page.ErrVersionMissing) {
		t.Errorf("missing If-Match = %v, want ErrVersionMissing", err)
	}
	if _, err := svc.Update(ctx, actor, p.ID, 99, page.UpdateInput{Title: "Stale"}); !errors.Is(err, page.ErrVersionConflict) {
		t.Errorf("stale version = %v, want ErrVersionConflict", err)
	}

	got, err := svc.Update(ctx, actor, p.ID, p.Version, page.UpdateInput{
		Title:     "Renamed",
		Icon:      "📌",
		ContentMD: "# New body\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != p.Version+1 {
		t.Errorf("version = %d, want %d", got.Version, p.Version+1)
	}
	if got.Title != "Renamed" || got.ContentMD != "# New body\n" {
		t.Errorf("update lost: %+v", got)
	}

	// The old version is now stale.
	if _, err := svc.Update(ctx, actor, p.ID, p.Version, page.UpdateInput{Title: "Again"}); !errors.Is(err, page.ErrVersionConflict) {
		t.Errorf("reused version = %v, want ErrVersionConflict", err)
	}

	// Invalid front-matter is rejected before anything is written.
	if _, err := svc.Update(ctx, actor, p.ID, got.Version, page.UpdateInput{
		Title: "Broken", FrontmatterRaw: "oops: [\n",
	}); !errors.Is(err, page.ErrFrontmatterInvalid) {
		t.Errorf("bad front-matter = %v, want ErrFrontmatterInvalid", err)
	}
}

func TestMoveReparentsAndOrders(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, _, ctx := newFixture(t)

	a, _ := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "A"})
	b, _ := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "B"})

	// Move B before A.
	moved, err := svc.Move(ctx, actor, b.ID, page.MoveInput{BeforeID: &a.ID})
	if err != nil {
		t.Fatal(err)
	}
	if !(moved.Position < a.Position) {
		t.Errorf("B (%q) must sort before A (%q)", moved.Position, a.Position)
	}

	// Move A under B (reparent), then list children of B.
	if _, err := svc.Move(ctx, actor, a.ID, page.MoveInput{Reparent: true, ParentID: &b.ID}); err != nil {
		t.Fatal(err)
	}
	kids, err := svc.ListChildren(ctx, actor, spaceID, &b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(kids) != 1 || kids[0].ID != a.ID {
		t.Errorf("children of B = %+v", kids)
	}
	if kids[0].HasChildren {
		t.Error("A has no children, HasChildren must be false")
	}

	// Move back to the root.
	roots, err := svc.Move(ctx, actor, a.ID, page.MoveInput{Reparent: true})
	if err != nil {
		t.Fatal(err)
	}
	if roots.ParentID != nil {
		t.Errorf("parentId = %v, want nil", roots.ParentID)
	}
}

func TestMoveIntoOwnSubtree(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, _, ctx := newFixture(t)

	root, _ := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Root"})
	child, _ := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, ParentID: &root.ID, Title: "Child"})
	grand, _ := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, ParentID: &child.ID, Title: "Grand"})

	if _, err := svc.Move(ctx, actor, root.ID, page.MoveInput{Reparent: true, ParentID: &child.ID}); !errors.Is(err, page.ErrInvalidMove) {
		t.Errorf("into own child = %v, want ErrInvalidMove", err)
	}
	if _, err := svc.Move(ctx, actor, root.ID, page.MoveInput{Reparent: true, ParentID: &grand.ID}); !errors.Is(err, page.ErrInvalidMove) {
		t.Errorf("into own grandchild = %v, want ErrInvalidMove", err)
	}
	// A descendant as sibling anchor is also inside the subtree.
	if _, err := svc.Move(ctx, actor, root.ID, page.MoveInput{AfterID: &child.ID}); !errors.Is(err, page.ErrInvalidMove) {
		t.Errorf("anchor inside subtree = %v, want ErrInvalidMove", err)
	}
	// Self as anchor.
	if _, err := svc.Move(ctx, actor, root.ID, page.MoveInput{AfterID: &root.ID}); !errors.Is(err, page.ErrInvalidMove) {
		t.Errorf("self anchor = %v, want ErrInvalidMove", err)
	}
}

func TestMoveCrossSpaceCarriesSubtree(t *testing.T) {
	t.Parallel()
	svc, spaceSvc, actor, spaceID, pool, ctx := newFixture(t)

	other, err := spaceSvc.Create(ctx, actor, space.CreateInput{Name: "Other"})
	if err != nil {
		t.Fatal(err)
	}

	root, _ := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Root"})
	child, _ := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, ParentID: &root.ID, Title: "Child"})

	// Move the root into the other space.
	moved, err := svc.Move(ctx, actor, root.ID, page.MoveInput{
		Reparent: true, SpaceID: &other.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if moved.SpaceID != other.ID {
		t.Errorf("space = %s, want %s", moved.SpaceID, other.ID)
	}

	// The child followed the subtree, still parented to the root.
	got, err := db.New(pool).GetPage(ctx, pgutil.UUID(child.ID))
	if err != nil {
		t.Fatal(err)
	}
	if pgutil.FromUUID(got.SpaceID) != other.ID || pgutil.FromUUID(got.ParentID) != root.ID {
		t.Errorf("child = space %s parent %s, want space %s parent %s",
			pgutil.FromUUID(got.SpaceID), pgutil.FromUUID(got.ParentID), other.ID, root.ID)
	}
}

func TestListChildrenOrderAndHasChildren(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, _, ctx := newFixture(t)

	first, _ := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "First"})
	_, _ = svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, ParentID: &first.ID, Title: "Deep"})
	second, _ := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Second"})

	kids, err := svc.ListChildren(ctx, actor, spaceID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(kids) != 2 {
		t.Fatalf("children = %+v, want 2", kids)
	}
	if kids[0].ID != first.ID || kids[1].ID != second.ID {
		t.Errorf("order wrong: %+v", kids)
	}
	if !kids[0].HasChildren || kids[1].HasChildren {
		t.Errorf("hasChildren = %v/%v, want true/false", kids[0].HasChildren, kids[1].HasChildren)
	}
}

// Trashed descendants follow a cross-space move too, so trash permissions
// and restore see them in the page's new space.
func TestMoveCrossSpaceCarriesTrashedDescendants(t *testing.T) {
	t.Parallel()
	svc, spaceSvc, actor, spaceID, pool, ctx := newFixture(t)

	other, err := spaceSvc.Create(ctx, actor, space.CreateInput{Name: "Other"})
	if err != nil {
		t.Fatal(err)
	}
	root, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Root"})
	if err != nil {
		t.Fatal(err)
	}
	child := childOf(t, svc, actor, spaceID, "Child", root.ID)
	grandchild := childOf(t, svc, actor, spaceID, "Grandchild", child.ID)
	deletePage(t, svc, actor, child.ID)

	if _, err := svc.Move(ctx, actor, root.ID, page.MoveInput{Reparent: true, SpaceID: &other.ID}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []uuid.UUID{child.ID, grandchild.ID} {
		row, err := db.New(pool).GetDeletedPage(ctx, pgutil.UUID(id))
		if err != nil {
			t.Fatal(err)
		}
		if got := pgutil.FromUUID(row.SpaceID); got != other.ID {
			t.Errorf("trashed descendant %s in space %s, want %s", row.Title, got, other.ID)
		}
	}
}

// The destination space may already use the moved page's position.
func TestMoveCrossSpacePositionTaken(t *testing.T) {
	t.Parallel()
	svc, spaceSvc, actor, spaceID, _, ctx := newFixture(t)

	other, err := spaceSvc.Create(ctx, actor, space.CreateInput{Name: "Other"})
	if err != nil {
		t.Fatal(err)
	}
	moving, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Moving"})
	if err != nil {
		t.Fatal(err)
	}
	child := childOf(t, svc, actor, spaceID, "Child", moving.ID)
	resident, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: other.ID, Title: "Resident"})
	if err != nil {
		t.Fatal(err)
	}
	if resident.Position != moving.Position {
		t.Fatalf("setup: positions %q and %q should match", resident.Position, moving.Position)
	}

	moved, err := svc.Move(ctx, actor, moving.ID, page.MoveInput{Reparent: true, SpaceID: &other.ID})
	if err != nil {
		t.Fatal(err)
	}
	if moved.SpaceID != other.ID || !(resident.Position < moved.Position) {
		t.Errorf("moved = space %s position %q, want space %s after %q",
			moved.SpaceID, moved.Position, other.ID, resident.Position)
	}
	got, err := svc.Get(ctx, actor, child.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.SpaceID != other.ID {
		t.Errorf("child space = %s, want %s", got.SpaceID, other.ID)
	}
}

// Two opposite moves must not both pass the cycle check.
func TestConcurrentOppositeMoves(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	a, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "A"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "B"})
	if err != nil {
		t.Fatal(err)
	}

	// Holding both rows makes each move stop at its write, after its checks.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT 1 FROM pages WHERE id = ANY($1) FOR UPDATE`,
		[]uuid.UUID{a.ID, b.ID}); err != nil {
		t.Fatal(err)
	}
	// Without the lock both moves commit and the loop makes the breadcrumb
	// query run for ever, so the moves get a deadline.
	moveCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	errs := make(chan error, 2)
	for _, m := range [][2]uuid.UUID{{a.ID, b.ID}, {b.ID, a.ID}} {
		go func() {
			_, err := svc.Move(moveCtx, actor, m[0], page.MoveInput{Reparent: true, ParentID: &m[1]})
			errs <- err
		}()
	}
	time.Sleep(500 * time.Millisecond)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	first, second := <-errs, <-errs
	if (first == nil) == (second == nil) {
		t.Fatalf("errors = %v, %v; want exactly one move to succeed", first, second)
	}
	if err := errors.Join(first, second); !errors.Is(err, page.ErrInvalidMove) {
		t.Errorf("loser = %v, want ErrInvalidMove", err)
	}
}

// A spaceId that contradicts the destination parent's space is refused, not
// silently dropped.
func TestMoveRejectsContradictingSpaceID(t *testing.T) {
	t.Parallel()
	svc, spaceSvc, actor, spaceID, _, ctx := newFixture(t)
	other, err := spaceSvc.Create(ctx, actor, space.CreateInput{Name: "Other"})
	if err != nil {
		t.Fatal(err)
	}
	parent, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Parent"})
	if err != nil {
		t.Fatal(err)
	}
	child := childOf(t, svc, actor, spaceID, "Child", parent.ID)

	var invalid validation.Errors
	_, err = svc.Move(ctx, actor, child.ID, page.MoveInput{SpaceID: &other.ID})
	if !errors.As(err, &invalid) || invalid["spaceId"] == "" {
		t.Errorf("err = %v, want a spaceId validation error", err)
	}
	// Naming the space the page stays in is fine.
	if _, err := svc.Move(ctx, actor, child.ID, page.MoveInput{SpaceID: &spaceID}); err != nil {
		t.Errorf("same space: %v", err)
	}
}
