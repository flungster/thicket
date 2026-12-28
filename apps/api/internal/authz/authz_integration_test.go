//go:build integration

package authz_test

import (
	"context"
	"testing"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/authz"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/testdb"
)

// fixture builds the cast (admin, owner, editor, viewer, outsider) and one
// space per visibility level, each owned by the owner user.
type fixture struct {
	ctx      context.Context
	q        *db.Queries
	admin    uuid.UUID
	owner    uuid.UUID
	editor   uuid.UUID
	viewer   uuid.UUID
	outsider uuid.UUID
	page     uuid.UUID
	spaces   map[ref.SpaceVisibility]uuid.UUID
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	h := testdb.Setup(ctx, t)
	pool := h.NewDB(ctx, t)
	q := db.New(pool)

	f := &fixture{ctx: ctx, q: q, spaces: map[ref.SpaceVisibility]uuid.UUID{}}
	f.admin = createUser(t, ctx, q, "admin@example.com", "admin", "ADMIN")
	f.owner = createUser(t, ctx, q, "owner@example.com", "owner", "MEMBER")
	f.editor = createUser(t, ctx, q, "editor@example.com", "editor", "MEMBER")
	f.viewer = createUser(t, ctx, q, "viewer@example.com", "viewer", "MEMBER")
	f.outsider = createUser(t, ctx, q, "outsider@example.com", "outsider", "MEMBER")

	for _, visibility := range []ref.SpaceVisibility{
		ref.SpaceVisibilityPrivate,
		ref.SpaceVisibilityMembers,
		ref.SpaceVisibilityPublic,
	} {
		spaceID := createSpace(t, ctx, q, visibility)
		f.spaces[visibility] = spaceID
		addMember(t, ctx, q, spaceID, f.owner, ref.SpaceRoleOwner)
		addMember(t, ctx, q, spaceID, f.editor, ref.SpaceRoleEditor)
		addMember(t, ctx, q, spaceID, f.viewer, ref.SpaceRoleViewer)
	}
	f.page = createPage(t, ctx, pool, f.spaces[ref.SpaceVisibilityPrivate])
	return f
}

func createUser(t *testing.T, ctx context.Context, q *db.Queries, email, username, role string) uuid.UUID {
	t.Helper()
	row, err := q.CreateUser(ctx, db.CreateUserParams{
		Email:       email,
		Username:    username,
		DisplayName: username,
		RoleKey:     ref.UserRole(role),
	})
	if err != nil {
		t.Fatalf("create user %s: %v", username, err)
	}
	return uuid.UUID(row.ID.Bytes)
}

func createSpace(t *testing.T, ctx context.Context, q *db.Queries, visibility ref.SpaceVisibility) uuid.UUID {
	t.Helper()
	row, err := q.CreateSpace(ctx, db.CreateSpaceParams{
		Slug:          "space-" + string(visibility),
		Name:          "Space " + string(visibility),
		VisibilityKey: visibility,
	})
	if err != nil {
		t.Fatalf("create space: %v", err)
	}
	return uuid.UUID(row.ID.Bytes)
}

func addMember(t *testing.T, ctx context.Context, q *db.Queries, spaceID, userID uuid.UUID, role ref.SpaceRole) {
	t.Helper()
	err := q.CreateSpaceMember(ctx, db.CreateSpaceMemberParams{
		SpaceID: pgutil.UUID(spaceID),
		UserID:  pgutil.UUID(userID),
		RoleKey: role,
	})
	if err != nil {
		t.Fatalf("add member: %v", err)
	}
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

// TestCheckerMatrix is the table from the task: admin / owner / editor /
// viewer / non-member × space visibility, against specs/api.md §1.6.
func TestCheckerMatrix(t *testing.T) {
	t.Parallel()
	f := newFixture(t)

	actors := []struct {
		name string
		id   uuid.UUID
		role ref.UserRole
	}{
		{"admin", f.admin, ref.UserRoleAdmin},
		{"owner", f.owner, ref.UserRoleMember},
		{"editor", f.editor, ref.UserRoleMember},
		{"viewer", f.viewer, ref.UserRoleMember},
		{"non-member", f.outsider, ref.UserRoleMember},
	}

	visibilities := []ref.SpaceVisibility{
		ref.SpaceVisibilityPrivate,
		ref.SpaceVisibilityMembers,
		ref.SpaceVisibilityPublic,
	}

	// [actor][visibility] = {read, edit, own}
	want := map[string]map[ref.SpaceVisibility][3]bool{
		"admin": {
			ref.SpaceVisibilityPrivate: {true, true, true},
			ref.SpaceVisibilityMembers: {true, true, true},
			ref.SpaceVisibilityPublic:  {true, true, true},
		},
		"owner": {
			ref.SpaceVisibilityPrivate: {true, true, true},
			ref.SpaceVisibilityMembers: {true, true, true},
			ref.SpaceVisibilityPublic:  {true, true, true},
		},
		"editor": {
			ref.SpaceVisibilityPrivate: {true, true, false},
			ref.SpaceVisibilityMembers: {true, true, false},
			ref.SpaceVisibilityPublic:  {true, true, false},
		},
		"viewer": {
			ref.SpaceVisibilityPrivate: {true, false, false},
			ref.SpaceVisibilityMembers: {true, false, false},
			ref.SpaceVisibilityPublic:  {true, false, false},
		},
		"non-member": {
			ref.SpaceVisibilityPrivate: {false, false, false},
			ref.SpaceVisibilityMembers: {true, false, false},
			ref.SpaceVisibilityPublic:  {true, false, false},
		},
	}

	for _, actor := range actors {
		for _, visibility := range visibilities {
			t.Run(actor.name+"/"+string(visibility), func(t *testing.T) {
				t.Parallel()
				c := authz.For(f.q, auth.User{ID: actor.id, Role: actor.role})
				spaceID := f.spaces[visibility]
				w := want[actor.name][visibility]

				read, err := c.CanReadSpace(f.ctx, spaceID)
				if err != nil {
					t.Fatal(err)
				}
				edit, err := c.CanEditSpace(f.ctx, spaceID)
				if err != nil {
					t.Fatal(err)
				}
				own, err := c.CanOwnSpace(f.ctx, spaceID)
				if err != nil {
					t.Fatal(err)
				}
				if read != w[0] || edit != w[1] || own != w[2] {
					t.Errorf("read/edit/own = %v/%v/%v, want %v/%v/%v", read, edit, own, w[0], w[1], w[2])
				}
			})
		}
	}
}

// TestCheckerPages resolves page access through the page's space.
func TestCheckerPages(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	page := f.page // lives in the PRIVATE space

	cases := []struct {
		name     string
		actor    uuid.UUID
		admin    bool
		wantRead bool
		wantEdit bool
	}{
		{name: "owner", actor: f.owner, wantRead: true, wantEdit: true},
		{name: "viewer", actor: f.viewer, wantRead: true},
		{name: "outsider", actor: f.outsider},
		{name: "admin", actor: f.admin, admin: true, wantRead: true, wantEdit: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := authz.New(f.q, tc.actor, tc.admin)
			read, err := c.CanReadPage(f.ctx, page)
			if err != nil {
				t.Fatal(err)
			}
			edit, err := c.CanEditPage(f.ctx, page)
			if err != nil {
				t.Fatal(err)
			}
			if read != tc.wantRead || edit != tc.wantEdit {
				t.Errorf("read/edit = %v/%v, want %v/%v", read, edit, tc.wantRead, tc.wantEdit)
			}
		})
	}

	t.Run("missing page", func(t *testing.T) {
		t.Parallel()
		c := authz.New(f.q, f.admin, false)
		read, err := c.CanReadPage(f.ctx, uuid.New())
		if err != nil {
			t.Fatal(err)
		}
		if read {
			t.Error("missing page must not be readable")
		}
	})
}
