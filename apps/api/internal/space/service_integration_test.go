//go:build integration

package space_test

import (
	"context"
	"errors"
	"testing"

	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/space"
	"github.com/flungster/thicket/apps/api/internal/testdb"
)

func newService(t *testing.T) (*space.Service, *db.Queries, *pgxpool.Pool, context.Context) {
	t.Helper()
	ctx := context.Background()
	h := testdb.Setup(ctx, t)
	pool := h.NewDB(ctx, t)
	return space.New(pool), db.New(pool), pool, ctx
}

func newUser(t *testing.T, ctx context.Context, q *db.Queries, username, role string) auth.User {
	t.Helper()
	row, err := q.CreateUser(ctx, db.CreateUserParams{
		Email:       username + "@example.com",
		Username:    username,
		DisplayName: username,
		RoleKey:     ref.UserRole(role),
	})
	if err != nil {
		t.Fatalf("create user %s: %v", username, err)
	}
	return auth.User{
		ID:       uuid.UUID(row.ID.Bytes),
		Username: username,
		Role:     ref.UserRole(role),
	}
}

func TestCreateDerivesAndDedupesSlugs(t *testing.T) {
	t.Parallel()
	svc, q, _, ctx := newService(t)
	ann := newUser(t, ctx, q, "ann", "MEMBER")

	first, err := svc.Create(ctx, ann, space.CreateInput{Name: "Homelab"})
	if err != nil {
		t.Fatal(err)
	}
	if first.Slug != "homelab" {
		t.Errorf("slug = %q, want homelab", first.Slug)
	}
	if first.MyRole != ref.SpaceRoleOwner {
		t.Errorf("creator role = %q, want OWNER", first.MyRole)
	}

	second, err := svc.Create(ctx, ann, space.CreateInput{Name: "Homelab"})
	if err != nil {
		t.Fatal(err)
	}
	if second.Slug != "homelab-2" {
		t.Errorf("slug = %q, want homelab-2", second.Slug)
	}

	third, err := svc.Create(ctx, ann, space.CreateInput{Name: "My Cool Space!!"})
	if err != nil {
		t.Fatal(err)
	}
	if third.Slug != "my-cool-space" {
		t.Errorf("slug = %q, want my-cool-space", third.Slug)
	}
}

func TestCreateExplicitSlug(t *testing.T) {
	t.Parallel()
	svc, q, _, ctx := newService(t)
	ann := newUser(t, ctx, q, "ann", "MEMBER")
	bob := newUser(t, ctx, q, "bob", "MEMBER")

	if _, err := svc.Create(ctx, ann, space.CreateInput{Name: "Taken", Slug: "taken"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, bob, space.CreateInput{Name: "Other", Slug: "taken"}); !errors.Is(err, space.ErrSlugTaken) {
		t.Errorf("duplicate explicit slug = %v, want ErrSlugTaken", err)
	}
	if _, err := svc.Create(ctx, bob, space.CreateInput{Name: "Bad", Slug: "Not Valid"}); err == nil {
		t.Error("invalid slug must fail")
	}
}

func TestListFiltersByVisibility(t *testing.T) {
	t.Parallel()
	svc, q, _, ctx := newService(t)
	ann := newUser(t, ctx, q, "ann", "MEMBER")
	bob := newUser(t, ctx, q, "bob", "MEMBER")

	private, err := svc.Create(ctx, ann, space.CreateInput{Name: "Private"})
	if err != nil {
		t.Fatal(err)
	}
	public, err := svc.Create(ctx, ann, space.CreateInput{
		Name:       "Public wiki",
		Visibility: ref.SpaceVisibilityPublic,
	})
	if err != nil {
		t.Fatal(err)
	}

	annSpaces, err := svc.List(ctx, ann)
	if err != nil {
		t.Fatal(err)
	}
	if len(annSpaces) != 2 {
		t.Errorf("ann sees %d spaces, want 2", len(annSpaces))
	}

	bobSpaces, err := svc.List(ctx, bob)
	if err != nil {
		t.Fatal(err)
	}
	if len(bobSpaces) != 1 || bobSpaces[0].ID != public.ID {
		t.Errorf("bob sees %v, want only the public space %s", bobSpaces, public.ID)
	}
	if bobSpaces[0].MyRole != ref.SpaceRoleViewer {
		t.Errorf("non-member role = %q, want VIEWER", bobSpaces[0].MyRole)
	}
	if annSpaces[0].Name != "Private" {
		t.Errorf("list must be ordered by name, first = %q", annSpaces[0].Name)
	}
	_ = private
}

func TestGetInvisibleIsNotFound(t *testing.T) {
	t.Parallel()
	svc, q, _, ctx := newService(t)
	ann := newUser(t, ctx, q, "ann", "MEMBER")
	bob := newUser(t, ctx, q, "bob", "MEMBER")

	created, err := svc.Create(ctx, ann, space.CreateInput{Name: "Private"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, bob, created.ID); !errors.Is(err, space.ErrNotFound) {
		t.Errorf("Get(invisible) = %v, want ErrNotFound", err)
	}
	got, err := svc.Get(ctx, ann, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.MyRole != ref.SpaceRoleOwner {
		t.Errorf("owner role = %q, want OWNER", got.MyRole)
	}
	if _, err := svc.Get(ctx, ann, uuid.New()); !errors.Is(err, space.ErrNotFound) {
		t.Errorf("Get(missing) = %v, want ErrNotFound", err)
	}
}

func TestUpdateRules(t *testing.T) {
	t.Parallel()
	svc, q, _, ctx := newService(t)
	ann := newUser(t, ctx, q, "ann", "MEMBER")
	bob := newUser(t, ctx, q, "bob", "MEMBER")
	admin := newUser(t, ctx, q, "root", "ADMIN")

	created, err := svc.Create(ctx, ann, space.CreateInput{Name: "Original"})
	if err != nil {
		t.Fatal(err)
	}

	// Bob is not a member: not found, not forbidden.
	if _, err := svc.Update(ctx, bob, created.ID, space.UpdateInput{Name: ptr("Hijacked")}); !errors.Is(err, space.ErrNotFound) {
		t.Errorf("Update(non-member) = %v, want ErrNotFound", err)
	}

	// Bob becomes a viewer: can see but not change (403 in handlers).
	if err := addMember(ctx, q, created.ID, bob.ID, ref.SpaceRoleViewer); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(ctx, bob, created.ID, space.UpdateInput{Name: ptr("Hijacked")}); !errors.Is(err, space.ErrForbidden) {
		t.Errorf("Update(viewer) = %v, want ErrForbidden", err)
	}

	// Owner renames and clears the description.
	updated, err := svc.Update(ctx, ann, created.ID, space.UpdateInput{
		Name:        ptr("Renamed"),
		Description: ptr(""),
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "Renamed" || updated.Description != nil {
		t.Errorf("updated = %+v, want Renamed with nil description", updated)
	}
	if updated.Slug != "original" {
		t.Errorf("rename must keep the slug, got %q", updated.Slug)
	}

	// Slug collision on patch.
	other, err := svc.Create(ctx, ann, space.CreateInput{Name: "Original", Slug: "taken"})
	if err != nil {
		t.Fatal(err)
	}
	_ = other
	if _, err := svc.Update(ctx, ann, created.ID, space.UpdateInput{Slug: ptr("taken")}); !errors.Is(err, space.ErrSlugTaken) {
		t.Errorf("Update(slug taken) = %v, want ErrSlugTaken", err)
	}

	// Admin is never forbidden.
	if _, err := svc.Update(ctx, admin, created.ID, space.UpdateInput{Name: ptr("By admin")}); err != nil {
		t.Errorf("Update(admin) = %v, want nil", err)
	}
}

func TestDeleteCascadesPagesWithSameTimestamp(t *testing.T) {
	t.Parallel()
	svc, q, pool, ctx := newService(t)
	ann := newUser(t, ctx, q, "ann", "MEMBER")
	bob := newUser(t, ctx, q, "bob", "MEMBER")

	created, err := svc.Create(ctx, ann, space.CreateInput{Name: "Doomed"})
	if err != nil {
		t.Fatal(err)
	}
	pageID := createPage(t, ctx, pool, created.ID)

	// A non-owner cannot delete.
	if err := svc.Delete(ctx, bob, created.ID); !errors.Is(err, space.ErrNotFound) {
		t.Errorf("Delete(non-member) = %v, want ErrNotFound", err)
	}
	if err := addMember(ctx, q, created.ID, bob.ID, ref.SpaceRoleEditor); err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(ctx, bob, created.ID); !errors.Is(err, space.ErrForbidden) {
		t.Errorf("Delete(editor) = %v, want ErrForbidden", err)
	}

	if err := svc.Delete(ctx, ann, created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, ann, created.ID); !errors.Is(err, space.ErrNotFound) {
		t.Errorf("Get(deleted) = %v, want ErrNotFound", err)
	}

	// Space and page share the same deleted_at timestamp.
	var spaceDeleted, pageDeleted pgtype.Timestamptz
	if err := pool.QueryRow(ctx, "SELECT deleted_at FROM spaces WHERE id = $1", pgutil.UUID(created.ID)).Scan(&spaceDeleted); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT deleted_at FROM pages WHERE id = $1", pgutil.UUID(pageID)).Scan(&pageDeleted); err != nil {
		t.Fatal(err)
	}
	if !spaceDeleted.Valid || !pageDeleted.Valid || !spaceDeleted.Time.Equal(pageDeleted.Time) {
		t.Errorf("deleted_at space=%v page=%v, want identical non-null", spaceDeleted, pageDeleted)
	}
}

func addMember(ctx context.Context, q *db.Queries, spaceID, userID uuid.UUID, role ref.SpaceRole) error {
	return q.CreateSpaceMember(ctx, db.CreateSpaceMemberParams{
		SpaceID: pgutil.UUID(spaceID),
		UserID:  pgutil.UUID(userID),
		RoleKey: role,
	})
}

// Test fixtures insert rows directly; product code never writes raw SQL.
func createPage(t *testing.T, ctx context.Context, pool *pgxpool.Pool, spaceID uuid.UUID) uuid.UUID {
	t.Helper()
	var id pgtype.UUID
	err := pool.QueryRow(ctx,
		"INSERT INTO pages (space_id, position, title) VALUES ($1, 'a0', 'Fixture') RETURNING id",
		pgutil.UUID(spaceID)).Scan(&id)
	if err != nil {
		t.Fatalf("create page: %v", err)
	}
	return uuid.UUID(id.Bytes)
}

func ptr[T any](v T) *T { return &v }

// An admin can do everything in every space, so the list names them all
// (api.md §1.6).
func TestListShowsAdminEverySpace(t *testing.T) {
	t.Parallel()
	svc, q, _, ctx := newService(t)
	ann := newUser(t, ctx, q, "ann", "MEMBER")
	root := newUser(t, ctx, q, "root", "ADMIN")
	private, err := svc.Create(ctx, ann, space.CreateInput{Name: "Ann private"})
	if err != nil {
		t.Fatal(err)
	}

	spaces, err := svc.List(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(spaces) != 1 || spaces[0].ID != private.ID {
		t.Fatalf("admin list = %+v, want ann's private space", spaces)
	}
}
