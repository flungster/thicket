// Package user implements user administration for admins
// (specs/api.md §2.8): the user list, role/disabled/display-name changes
// with last-admin protection, and the admin password reset.
package user

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/keyset"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// Domain errors, mapped to HTTP statuses by the handlers.
var (
	// ErrNotFound covers a missing or soft-deleted user (404).
	ErrNotFound = errors.New("user not found")
	// ErrLastAdmin is a demote or disable that would leave the workspace
	// without an active admin (409 CONFLICT, specs/api.md §2.8).
	ErrLastAdmin = errors.New("last active admin")
)

// UpdateInput is a PATCH body; nil fields are left untouched.
type UpdateInput struct {
	Role        *ref.UserRole
	Disabled    *bool
	DisplayName *string
}

// Service owns user administration.
type Service struct {
	pool *pgxpool.Pool
	auth *auth.Service
}

// New builds the user service.
func New(pool *pgxpool.Pool, authSvc *auth.Service) *Service {
	return &Service{pool: pool, auth: authSvc}
}

// List returns one keyset page of live users, oldest first, and the cursor
// for the next page ("" on the last).
func (s *Service) List(ctx context.Context, cursor string, limit int) ([]auth.User, string, error) {
	limit = keyset.ClampLimit(limit)
	params := db.ListUsersPageParams{LimitRows: int32(limit + 1)} // PageWindow trims a limit+1 fetch
	if cursor != "" {
		at, id, err := keyset.Decode(cursor)
		if err != nil {
			return nil, "", err // wraps keyset.ErrInvalid
		}
		params.AfterCreated = pgtype.Timestamptz{Time: at, Valid: true}
		params.AfterID = pgutil.UUID(id)
	}
	rows, err := db.New(s.pool).ListUsersPage(ctx, params)
	if err != nil {
		return nil, "", fmt.Errorf("list users: %w", err)
	}
	page, hasMore := keyset.PageWindow(rows, limit)
	users := make([]auth.User, 0, len(page))
	for _, row := range page {
		users = append(users, auth.ToUser(row))
	}
	next := ""
	if hasMore && len(page) > 0 {
		last := page[len(page)-1]
		next = keyset.Encode(last.CreatedAt.Time, pgutil.FromUUID(last.ID))
	}
	return users, next, nil
}

// Update applies a patch to one user and returns it. Disabling stamps
// disabled_at and soft-deletes the user's sessions; re-enabling clears it.
// Demoting or disabling the last active admin is ErrLastAdmin: disabled
// admins do not count (Q-021 #12). The guard and the writes run in one
// transaction, serialized by LockLastAdminGuard, so concurrent patches
// cannot interleave past the count (M4 review).
func (s *Service) Update(ctx context.Context, id uuid.UUID, in UpdateInput) (auth.User, error) {
	if in.Role == nil && in.Disabled == nil && in.DisplayName == nil {
		return auth.User{}, validation.Errors{"body": "at least one field is required"}
	}
	if in.Role != nil && !in.Role.Valid() {
		return auth.User{}, validation.Errors{"role": "must be ADMIN or MEMBER"}
	}
	if in.DisplayName != nil {
		fields := validation.Errors{}
		fields.Length("displayName", *in.DisplayName, 1, 100)
		if err := fields.Err(); err != nil {
			return auth.User{}, err
		}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return auth.User{}, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := db.New(tx)

	if err := q.LockLastAdminGuard(ctx); err != nil {
		return auth.User{}, fmt.Errorf("lock last-admin guard: %w", err)
	}
	row, err := q.GetUserByID(ctx, pgutil.UUID(id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return auth.User{}, ErrNotFound
		}
		return auth.User{}, fmt.Errorf("get user: %w", err)
	}
	target := auth.ToUser(row)
	activeAdmin := target.Role == ref.UserRoleAdmin && !target.Disabled

	// Losing admin status means disabling or demoting away from ADMIN.
	losesAdmin := activeAdmin &&
		((in.Disabled != nil && *in.Disabled) ||
			(in.Role != nil && *in.Role != ref.UserRoleAdmin))
	if losesAdmin {
		n, err := q.CountActiveAdmins(ctx)
		if err != nil {
			return auth.User{}, fmt.Errorf("count active admins: %w", err)
		}
		if n <= 1 {
			return auth.User{}, ErrLastAdmin
		}
	}

	if in.Disabled != nil {
		var disabledAt pgtype.Timestamptz
		if *in.Disabled {
			disabledAt = pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
		}
		if err := q.UpdateUserDisabledAt(ctx, db.UpdateUserDisabledAtParams{
			ID:         pgutil.UUID(id),
			DisabledAt: disabledAt,
		}); err != nil {
			return auth.User{}, fmt.Errorf("update disabled: %w", err)
		}
	}
	if in.Role != nil && *in.Role != target.Role {
		if err := q.UpdateUserRole(ctx, db.UpdateUserRoleParams{
			ID:      pgutil.UUID(id),
			RoleKey: *in.Role,
		}); err != nil {
			return auth.User{}, fmt.Errorf("update role: %w", err)
		}
	}
	if in.DisplayName != nil {
		if _, err := q.UpdateUserDisplayName(ctx, db.UpdateUserDisplayNameParams{
			ID:          pgutil.UUID(id),
			DisplayName: *in.DisplayName,
		}); err != nil {
			return auth.User{}, fmt.Errorf("update display name: %w", err)
		}
	}

	updated, err := q.GetUserByID(ctx, pgutil.UUID(id))
	if err != nil {
		return auth.User{}, fmt.Errorf("reload user: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return auth.User{}, fmt.Errorf("commit: %w", err)
	}

	if in.Disabled != nil && *in.Disabled {
		// Disabling signs the user out everywhere (specs/api.md §2.8). The
		// revoke runs after the commit: the auth service owns its own pool,
		// and a failed revoke leaves a disabled user whose sessions die at
		// their next check, never an enabled one.
		if err := s.auth.RevokeAllExcept(ctx, id, uuid.Nil); err != nil {
			return auth.User{}, err
		}
	}
	return auth.ToUser(updated), nil
}

// ResetPassword sets a temporary password for the user and revokes their
// sessions; the temporary password is returned once (specs/api.md §2.8).
func (s *Service) ResetPassword(ctx context.Context, id uuid.UUID) (string, error) {
	temp, err := s.auth.ResetPasswordByID(ctx, id)
	if err != nil {
		if errors.Is(err, auth.ErrUserNotFound) {
			return "", ErrNotFound
		}
		return "", err
	}
	return temp, nil
}
