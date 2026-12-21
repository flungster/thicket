// Package authz answers "may this user do X" for spaces and pages
// (specs/api.md §1.6). One Checker is created per request; it caches space
// state (existence, visibility, membership role) so a handler that touches
// several resources queries each space at most once.
package authz

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/flungster/thicket/apps/api/internal/db"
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

// New returns a Checker for userID. admin short-circuits every check to
// true: ADMIN users may do everything in every space (specs/api.md §1.6).
func New(q *db.Queries, userID uuid.UUID, admin bool) *Checker {
	return &Checker{
		q:      q,
		userID: userID,
		admin:  admin,
		spaces: map[uuid.UUID]spaceState{},
	}
}

// CanReadSpace reports whether the user may read the space: members always,
// and any signed-in user when the space is MEMBERS or PUBLIC.
func (c *Checker) CanReadSpace(ctx context.Context, spaceID uuid.UUID) (bool, error) {
	if c.admin {
		return true, nil
	}
	st, err := c.loadSpace(ctx, spaceID)
	if err != nil {
		return false, err
	}
	if !st.exists {
		return false, nil
	}
	if st.role != "" {
		return true, nil
	}
	return st.visibility == ref.SpaceVisibilityMembers || st.visibility == ref.SpaceVisibilityPublic, nil
}

// CanEditSpace reports whether the user may read and write pages of the
// space: OWNER and EDITOR (specs/api.md §1.6).
func (c *Checker) CanEditSpace(ctx context.Context, spaceID uuid.UUID) (bool, error) {
	if c.admin {
		return true, nil
	}
	st, err := c.loadSpace(ctx, spaceID)
	if err != nil {
		return false, err
	}
	return st.exists && (st.role == ref.SpaceRoleOwner || st.role == ref.SpaceRoleEditor), nil
}

// CanOwnSpace reports whether the user may manage members, visibility and
// deletion of the space: OWNER only.
func (c *Checker) CanOwnSpace(ctx context.Context, spaceID uuid.UUID) (bool, error) {
	if c.admin {
		return true, nil
	}
	st, err := c.loadSpace(ctx, spaceID)
	if err != nil {
		return false, err
	}
	return st.exists && st.role == ref.SpaceRoleOwner, nil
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
	id, err := c.q.GetPageSpaceID(ctx, pgUUID(pageID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, false, nil
		}
		return uuid.Nil, false, err
	}
	return uuidFromPG(id), true, nil
}

// loadSpace returns the cached state for a space, querying visibility and
// membership at most once per Checker.
func (c *Checker) loadSpace(ctx context.Context, spaceID uuid.UUID) (spaceState, error) {
	if st, ok := c.spaces[spaceID]; ok {
		return st, nil
	}
	st := spaceState{}
	row, err := c.q.GetSpace(ctx, pgUUID(spaceID))
	switch {
	case err == nil:
		st.exists = true
		st.visibility = ref.SpaceVisibility(row.VisibilityKey)
		role, err := c.q.GetSpaceMemberRole(ctx, db.GetSpaceMemberRoleParams{
			SpaceID: pgUUID(spaceID),
			UserID:  pgUUID(c.userID),
		})
		switch {
		case err == nil:
			st.role = ref.SpaceRole(role)
		case !errors.Is(err, pgx.ErrNoRows):
			return st, err
		}
	case !errors.Is(err, pgx.ErrNoRows):
		return st, err
	}
	c.spaces[spaceID] = st
	return st, nil
}

func pgUUID(id uuid.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: true}
}

func uuidFromPG(u pgtype.UUID) uuid.UUID {
	if !u.Valid {
		return uuid.Nil
	}
	return uuid.UUID(u.Bytes)
}
