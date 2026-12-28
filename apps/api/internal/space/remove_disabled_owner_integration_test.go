//go:build integration

package space_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/space"
)

// newDisabledUser creates a user who is already disabled.
func newDisabledUser(t *testing.T, ctx context.Context, q *db.Queries, username string) auth.User {
	t.Helper()

	hash, err := auth.HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}

	row, err := q.CreateUser(ctx, db.CreateUserParams{
		Email:        username + "@example.com",
		Username:     username,
		DisplayName:  username,
		PasswordHash: pgutil.Text(hash),
		RoleKey:      ref.UserRoleMember,
		DisabledAt:   pgtype.Timestamptz{Time: time.Now(), Valid: true},
	})

	if err != nil {
		t.Fatalf("create disabled user %s: %v", username, err)
	}

	return auth.User{ID: uuid.UUID(row.ID.Bytes), Username: username, Role: ref.UserRoleMember}
}

// TestRemoveDisabledOwner: only active owners count toward the last-owner
// rule (R5-F18, specs/api.md §2.3 "disabled users do not count"), so a
// space with one active owner and one disabled owner can still lose the
// disabled one. Removing the active owner stays refused.
func TestRemoveDisabledOwner(t *testing.T) {
	t.Parallel()

	svc, q, pool, ctx := newService(t)

	admin := newUser(t, ctx, q, "ann", "ADMIN")
	disabled := newDisabledUser(t, ctx, q, "bob")

	homelab, err := svc.Create(ctx, admin, space.CreateInput{Name: "Homelab"})
	if err != nil {
		t.Fatal(err)
	}

	// The admin owns the space and a disabled user is its co-owner.
	if err := addMember(ctx, q, homelab.ID, disabled.ID, ref.SpaceRoleOwner); err != nil {
		t.Fatal(err)
	}

	if err := svc.RemoveMember(ctx, admin, homelab.ID, disabled.ID); err != nil {
		t.Errorf("remove the disabled owner = %v, want success", err)
	}

	var removed bool

	if err := pool.QueryRow(ctx,
		`SELECT deleted_at IS NOT NULL FROM space_members
		 WHERE space_id = $1 AND user_id = $2`,
		pgutil.UUID(homelab.ID), pgutil.UUID(disabled.ID)).Scan(&removed); err != nil {
		t.Fatal(err)
	}

	if !removed {
		t.Error("disabled owner's membership still live")
	}

	// The guard still protects the one active owner.
	if err := svc.RemoveMember(ctx, admin, homelab.ID, admin.ID); !errors.Is(err, space.ErrLastOwner) {
		t.Errorf("remove the active owner = %v, want ErrLastOwner", err)
	}

	if n := countOwners(t, ctx, q, homelab.ID); n != 1 {
		t.Errorf("owners left = %d, want 1", n)
	}
}
