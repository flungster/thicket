package space

// Space membership (M4-T02, specs/api.md §2.3): the member list, the
// owner-only candidate list, role changes and removals. The last active
// owner of a space can never be demoted or removed (409); disabled users
// do not count toward that rule (Q-021 #12) and cannot be added.

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/authz"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/keyset"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// ErrLastOwner is a demote or removal that would drop the last active owner
// of the space (409 CONFLICT, specs/api.md §2.3).
var ErrLastOwner = errors.New("last active owner")

// Member is one row of the member list. Username is only set when the
// caller may see usernames (owners and admins, specs/api.md §2.3).
type Member struct {
	ID          uuid.UUID
	DisplayName string
	Username    string
	Role        ref.SpaceRole
}

// Candidate is one row of the member-candidate list: an active user who is
// not yet a member of the space.
type Candidate struct {
	ID          uuid.UUID
	Username    string
	DisplayName string
}

// ListMembers returns the live members of a space the actor can read.
// Usernames are included only for admins and the space's owners.
func (s *Service) ListMembers(ctx context.Context, actor auth.User, spaceID uuid.UUID) ([]Member, error) {
	q := db.New(s.pool)
	checker := authz.New(q, actor.ID, actor.Role == ref.UserRoleAdmin)
	readable, err := checker.CanReadSpace(ctx, spaceID)
	if err != nil {
		return nil, err
	}
	if !readable {
		return nil, ErrNotFound
	}
	rows, err := q.ListSpaceMembers(ctx, pgutil.UUID(spaceID))
	if err != nil {
		return nil, fmt.Errorf("list members: %w", err)
	}
	showUsername := actor.Role == ref.UserRoleAdmin
	if !showUsername {
		role, err := q.GetLiveSpaceMemberRole(ctx, db.GetLiveSpaceMemberRoleParams{
			SpaceID: pgutil.UUID(spaceID),
			UserID:  pgutil.UUID(actor.ID),
		})
		if err == nil {
			showUsername = role == ref.SpaceRoleOwner
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("member role: %w", err)
		}
	}
	members := make([]Member, 0, len(rows))
	for _, row := range rows {
		m := Member{
			ID:          pgutil.FromUUID(row.UserID),
			DisplayName: row.DisplayName,
			Role:        row.RoleKey,
		}
		if showUsername {
			m.Username = citextText(row.Username)
		}
		members = append(members, m)
	}
	return members, nil
}

// MemberCandidates returns one keyset page of active users who are not yet
// members of a space the actor owns, and the cursor for the next page.
func (s *Service) MemberCandidates(ctx context.Context, actor auth.User, spaceID uuid.UUID, cursor string, limit int) ([]Candidate, string, error) {
	q := db.New(s.pool)
	if err := s.requireOwnable(ctx, q, actor, spaceID); err != nil {
		return nil, "", err
	}
	limit = keyset.ClampLimit(limit)
	params := db.ListMemberCandidatesPageParams{
		SpaceID:   pgutil.UUID(spaceID),
		LimitRows: int32(limit + 1), // PageWindow trims a limit+1 fetch
	}
	if cursor != "" {
		at, id, err := keyset.Decode(cursor)
		if err != nil {
			return nil, "", err // wraps keyset.ErrInvalid
		}
		params.AfterCreated = pgtype.Timestamptz{Time: at, Valid: true}
		params.AfterID = pgutil.UUID(id)
	}
	rows, err := q.ListMemberCandidatesPage(ctx, params)
	if err != nil {
		return nil, "", fmt.Errorf("list candidates: %w", err)
	}
	page, hasMore := keyset.PageWindow(rows, limit)
	candidates := make([]Candidate, 0, len(page))
	for _, row := range page {
		candidates = append(candidates, Candidate{
			ID:          pgutil.FromUUID(row.ID),
			Username:    citextText(row.Username),
			DisplayName: row.DisplayName,
		})
	}
	next := ""
	if hasMore && len(page) > 0 {
		last := page[len(page)-1]
		next = keyset.Encode(last.CreatedAt.Time, pgutil.FromUUID(last.ID))
	}
	return candidates, next, nil
}

// SetMemberRole gives a user a role in the space, adding them when they are
// not yet a member. Disabled or deleted users cannot be added (404), and an
// invalid role is a validation error (400). Demoting the last active owner
// is ErrLastOwner.
func (s *Service) SetMemberRole(ctx context.Context, actor auth.User, spaceID, userID uuid.UUID, role ref.SpaceRole) (Member, error) {
	if !role.Valid() {
		return Member{}, validation.Errors{"role": "must be OWNER, EDITOR or VIEWER"}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Member{}, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := db.New(tx)

	// Serialize the last-owner guard (R5-F15): concurrent owner changes
	// would otherwise both pass the count and leave a space ownerless, so
	// take the advisory lock before reading any roles.
	if err := q.LockLastOwnerGuard(ctx, spaceID.String()); err != nil {
		return Member{}, fmt.Errorf("last-owner guard: %w", err)
	}

	if err := s.requireOwnable(ctx, q, actor, spaceID); err != nil {
		return Member{}, err
	}

	user, err := q.GetActiveUserForMembership(ctx, pgutil.UUID(userID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Member{}, ErrNotFound
		}
		return Member{}, fmt.Errorf("get user: %w", err)
	}

	current, err := q.GetLiveSpaceMemberRole(ctx, db.GetLiveSpaceMemberRoleParams{
		SpaceID: pgutil.UUID(spaceID),
		UserID:  pgutil.UUID(userID),
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Member{}, fmt.Errorf("current role: %w", err)
	}
	if current == ref.SpaceRoleOwner && role != ref.SpaceRoleOwner {
		only, err := q.CountActiveSpaceOwners(ctx, pgutil.UUID(spaceID))
		if err != nil {
			return Member{}, fmt.Errorf("count owners: %w", err)
		}
		if only <= 1 {
			return Member{}, ErrLastOwner
		}
	}

	params := db.UpsertSpaceMemberParams{
		SpaceID: pgutil.UUID(spaceID),
		UserID:  pgutil.UUID(userID),
		RoleKey: role,
	}

	switch _, err := q.RestoreSpaceMember(ctx, db.RestoreSpaceMemberParams(params)); {
	case err == nil: // live or soft-deleted row updated in place (standards §1.1)
	case errors.Is(err, pgx.ErrNoRows): // no row exists at all: insert it (R5-F23)
		if err := q.UpsertSpaceMember(ctx, params); err != nil {
			return Member{}, fmt.Errorf("upsert member: %w", err)
		}
	default:
		return Member{}, fmt.Errorf("restore member: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Member{}, fmt.Errorf("commit: %w", err)
	}
	return Member{
		ID:          userID,
		DisplayName: user.DisplayName,
		Username:    citextText(user.Username),
		Role:        role,
	}, nil
}

// RemoveMember removes a live membership. Removing the last active owner is
// ErrLastOwner; removing a non-member is ErrNotFound.
func (s *Service) RemoveMember(ctx context.Context, actor auth.User, spaceID, userID uuid.UUID) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := db.New(tx)

	// Serialize the last-owner guard (R5-F15): concurrent owner changes
	// would otherwise both pass the count and leave a space ownerless, so
	// take the advisory lock before reading any roles.
	if err := q.LockLastOwnerGuard(ctx, spaceID.String()); err != nil {
		return fmt.Errorf("last-owner guard: %w", err)
	}

	if err := s.requireOwnable(ctx, q, actor, spaceID); err != nil {
		return err
	}

	role, err := q.GetLiveSpaceMemberRole(ctx, db.GetLiveSpaceMemberRoleParams{
		SpaceID: pgutil.UUID(spaceID),
		UserID:  pgutil.UUID(userID),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("current role: %w", err)
	}
	if role == ref.SpaceRoleOwner {
		// A disabled owner does not count toward the last-owner rule, so
		// removing one leaves the active owners untouched (R5-F18).
		disabled, err := q.IsTargetUserDisabled(ctx, pgutil.UUID(userID))
		if err != nil {
			return fmt.Errorf("target disabled: %w", err)
		}

		if !disabled {
			only, err := q.CountActiveSpaceOwners(ctx, pgutil.UUID(spaceID))
			if err != nil {
				return fmt.Errorf("count owners: %w", err)
			}

			if only <= 1 {
				return ErrLastOwner
			}
		}
	}
	if err := q.SoftDeleteSpaceMember(ctx, db.SoftDeleteSpaceMemberParams{
		SpaceID: pgutil.UUID(spaceID),
		UserID:  pgutil.UUID(userID),
	}); err != nil {
		return fmt.Errorf("remove member: %w", err)
	}
	return tx.Commit(ctx)
}

// requireOwnable enforces the member-management rule: a space the actor
// cannot see is ErrNotFound, one they can see but not own is ErrForbidden
// (specs/api.md §1.6).
func (s *Service) requireOwnable(ctx context.Context, q *db.Queries, actor auth.User, spaceID uuid.UUID) error {
	checker := authz.New(q, actor.ID, actor.Role == ref.UserRoleAdmin)
	readable, err := checker.CanReadSpace(ctx, spaceID)
	if err != nil {
		return err
	}
	if !readable {
		return ErrNotFound
	}
	ownable, err := checker.CanOwnSpace(ctx, spaceID)
	if err != nil {
		return err
	}
	if !ownable {
		return ErrForbidden
	}
	return nil
}
