// Package authz answers "may this user do X" for spaces and pages
// (specs/api.md §1.6). One Checker is created per request; it caches space
// state (existence, visibility, membership role) so a handler that touches
// several resources queries each space at most once.
package authz

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// Checker decides access for one user within one request.
type Checker struct {
	q      *db.Queries
	userID uuid.UUID
	admin  bool

	spaces map[uuid.UUID]spaceState
}

// spaceState is the cached per-space access information.
type spaceState struct {
	exists     bool
	visibility ref.SpaceVisibility
	role       ref.SpaceRole // "" when the user is not a member
}

// New returns a Checker for userID. admin short-circuits the permission part
// of every check to true: ADMIN users may do everything in every space
// (specs/api.md §1.6). Existence is still enforced, so a deleted or missing
// space is never writable, not even by an admin.
func New(q *db.Queries, userID uuid.UUID, admin bool) *Checker {
	return &Checker{
		q:      q,
		userID: userID,
		admin:  admin,
		spaces: map[uuid.UUID]spaceState{},
	}
}

// For returns a Checker for a signed-in user.
func For(q *db.Queries, u auth.User) *Checker { return New(q, u.ID, u.IsAdmin()) }

// CanReadSpace reports whether the user may read the space: members always,
// and any signed-in user when the space is MEMBERS or PUBLIC.
func (c *Checker) CanReadSpace(ctx context.Context, spaceID uuid.UUID) (bool, error) {
	st, err := c.loadSpace(ctx, spaceID)
	if err != nil {
		return false, err
	}
	if !st.exists {
		return false, nil
	}
	if c.admin {
		return true, nil
	}
	if st.role != "" {
		return true, nil
	}
	return st.visibility == ref.SpaceVisibilityMembers || st.visibility == ref.SpaceVisibilityPublic, nil
}

// ReadableSpaces returns the ids of the live spaces the user may read:
// all of them for admins, membership spaces plus MEMBERS/PUBLIC spaces for
// everyone else (specs/api.md §1.6). It backs the search Scope.
func (c *Checker) ReadableSpaces(ctx context.Context) ([]uuid.UUID, error) {
	return ReadableSpaceIDs(ctx, c.q, c.userID, c.admin)
}

// ReadableSpaceIDs is the single implementation behind ReadableSpaces and
// the domains' readable-scope helpers.
func ReadableSpaceIDs(ctx context.Context, q *db.Queries, userID uuid.UUID, admin bool) ([]uuid.UUID, error) {
	rows, err := q.ReadableSpaceIDs(ctx, db.ReadableSpaceIDsParams{
		UserID:  pgutil.UUID(userID),
		IsAdmin: admin,
	})
	if err != nil {
		return nil, fmt.Errorf("readable spaces: %w", err)
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, pgutil.FromUUID(r))
	}
	return ids, nil
}

// CanEditSpace reports whether the user may read and write pages of the
// space: OWNER and EDITOR (specs/api.md §1.6).
func (c *Checker) CanEditSpace(ctx context.Context, spaceID uuid.UUID) (bool, error) {
	st, err := c.loadSpace(ctx, spaceID)
	if err != nil {
		return false, err
	}
	if !st.exists {
		return false, nil
	}
	if c.admin {
		return true, nil
	}
	return st.role == ref.SpaceRoleOwner || st.role == ref.SpaceRoleEditor, nil
}

// CanOwnSpace reports whether the user may manage members, visibility and
// deletion of the space: OWNER only.
func (c *Checker) CanOwnSpace(ctx context.Context, spaceID uuid.UUID) (bool, error) {
	st, err := c.loadSpace(ctx, spaceID)
	if err != nil {
		return false, err
	}
	if !st.exists {
		return false, nil
	}
	if c.admin {
		return true, nil
	}
	return st.role == ref.SpaceRoleOwner, nil
}

// CanReadPage reports whether the user may read the page, resolved through
// the space the page lives in.
func (c *Checker) CanReadPage(ctx context.Context, pageID uuid.UUID) (bool, error) {
	spaceID, ok, err := c.pageSpace(ctx, pageID)
	if err != nil || !ok {
		return false, err
	}
	return c.CanReadSpace(ctx, spaceID)
}

// CanEditPage reports whether the user may write the page.
func (c *Checker) CanEditPage(ctx context.Context, pageID uuid.UUID) (bool, error) {
	spaceID, ok, err := c.pageSpace(ctx, pageID)
	if err != nil || !ok {
		return false, err
	}
	return c.CanEditSpace(ctx, spaceID)
}

// pageSpace resolves a live page to its space. ok is false when the page
// does not exist.
func (c *Checker) pageSpace(ctx context.Context, pageID uuid.UUID) (uuid.UUID, bool, error) {
	id, err := c.q.GetPageSpaceID(ctx, pgutil.UUID(pageID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, false, nil
		}
		return uuid.Nil, false, err
	}
	return pgutil.FromUUID(id), true, nil
}

// loadSpace returns the cached state for a space, querying visibility and
// membership at most once per Checker.
func (c *Checker) loadSpace(ctx context.Context, spaceID uuid.UUID) (spaceState, error) {
	if st, ok := c.spaces[spaceID]; ok {
		return st, nil
	}
	st := spaceState{}
	row, err := c.q.GetSpace(ctx, pgutil.UUID(spaceID))
	switch {
	case err == nil:
		st.exists = true
		st.visibility = row.VisibilityKey
		role, err := c.q.GetSpaceMemberRole(ctx, db.GetSpaceMemberRoleParams{
			SpaceID: pgutil.UUID(spaceID),
			UserID:  pgutil.UUID(c.userID),
		})
		switch {
		case err == nil:
			st.role = role
		case !errors.Is(err, pgx.ErrNoRows):
			return st, err
		}
	case !errors.Is(err, pgx.ErrNoRows):
		return st, err
	}
	c.spaces[spaceID] = st
	return st, nil
}
