// Package space implements spaces and membership ownership (specs/api.md
// §2.3, specs/database.md §3.1). Access decisions live in internal/authz;
// this package only enforces them around its own data.
package space

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/authz"
	"github.com/flungster/thicket/apps/api/internal/database"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// Domain errors, mapped to HTTP statuses by the handlers.
var (
	// ErrNotFound covers both "does not exist" and "exists but is not
	// visible to the caller": inaccessible resources are 404, not 403
	// (specs/api.md §1.6).
	ErrNotFound = errors.New("space not found")
	// ErrForbidden is for callers that can see the space but may not
	// change it (403).
	ErrForbidden = errors.New("not allowed")
	// ErrSlugTaken is the explicit-slug collision on create/patch (409).
	ErrSlugTaken = errors.New("slug already in use")
	// ErrInvalidSlug is a slug that fails the format rule of
	// specs/database.md §3.1 (400 VALIDATION_FAILED, specs/api.md §1.2).
	ErrInvalidSlug = errors.New("invalid slug")
)

// Space is a space as services and handlers see it.
type Space struct {
	ID          uuid.UUID
	Slug        string
	Name        string
	Description *string
	Icon        *string
	Visibility  ref.SpaceVisibility
	MyRole      ref.SpaceRole
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// CreateInput is a create request; Create validates it.
type CreateInput struct {
	Name        string
	Slug        string // optional; derived from Name when empty
	Icon        string
	Description string
	Visibility  ref.SpaceVisibility // empty means PRIVATE
}

// UpdateInput is a patch request; nil fields are left untouched.
// A non-nil field replaces the stored value; empty strings clear nullable
// columns to NULL.
type UpdateInput struct {
	Name        *string
	Slug        *string
	Icon        *string
	Description *string
	Visibility  *ref.SpaceVisibility
}

// Service owns space CRUD.
type Service struct {
	pool *pgxpool.Pool
}

// New builds the space service.
func New(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

// List returns the spaces visible to the actor, ordered by name.
func (s *Service) List(ctx context.Context, actor auth.User) ([]Space, error) {
	q := db.New(s.pool)
	rows, err := q.ListSpacesForUser(ctx, db.ListSpacesForUserParams{
		UserID:  pgutil.UUID(actor.ID),
		IsAdmin: actor.IsAdmin(),
	})
	if err != nil {
		return nil, fmt.Errorf("list spaces: %w", err)
	}
	spaces := make([]Space, 0, len(rows))
	for _, row := range rows {
		spaces = append(spaces, Space{
			ID:          pgutil.FromUUID(row.ID),
			Slug:        citextText(row.Slug),
			Name:        row.Name,
			Description: pgutil.TextPtr(row.Description),
			Icon:        pgutil.TextPtr(row.Icon),
			Visibility:  row.VisibilityKey,
			MyRole:      memberRole(row.MyRoleKey),
			CreatedAt:   row.CreatedAt.Time,
			UpdatedAt:   row.UpdatedAt.Time,
		})
	}
	return spaces, nil
}

// Create creates a space; the creator becomes OWNER in space_members.
// The slug is derived from the name when not given and de-duplicated with
// "-2", "-3", … (specs/api.md §2.3). An explicit slug colliding with a live
// space is ErrSlugTaken.
func (s *Service) Create(ctx context.Context, actor auth.User, in CreateInput) (Space, error) {
	if err := in.validate(); err != nil {
		return Space{}, err
	}
	visibility := in.Visibility
	if visibility == "" {
		visibility = ref.SpaceVisibilityPrivate
	}

	// Each attempt runs in its own transaction: a slug we derived may lose
	// a race to a concurrent create, and a failed statement aborts the tx.
	var lastErr error
	for attempt := 0; attempt < 5; attempt++ {
		sp, err := s.createOnce(ctx, actor, in, visibility)
		if err == nil {
			return sp, nil
		}
		if !pgutil.IsUniqueViolation(err) {
			return Space{}, err
		}
		if in.Slug != "" {
			return Space{}, ErrSlugTaken
		}
		lastErr = err
	}
	return Space{}, fmt.Errorf("create space: %w", lastErr)
}

// createOnce runs one create attempt in a fresh transaction.
func (s *Service) createOnce(ctx context.Context, actor auth.User, in CreateInput, visibility ref.SpaceVisibility) (Space, error) {
	var sp Space
	err := database.InTx(ctx, s.pool, func(_ pgx.Tx, q *db.Queries) (err error) {
		sp, err = s.createWith(ctx, q, actor, in, visibility)
		return err
	})
	if err != nil {
		return Space{}, err
	}
	return sp, nil
}

// CreateInTx is like Create but inside an open transaction: each slug attempt
// runs in a nested one (a savepoint), so an aborted statement never poisons
// the surrounding transaction. The caller commits or rolls back with it.
func (s *Service) CreateInTx(ctx context.Context, tx pgx.Tx, actor auth.User, in CreateInput) (Space, error) {
	if err := in.validate(); err != nil {
		return Space{}, err
	}
	visibility := in.Visibility
	if visibility == "" {
		visibility = ref.SpaceVisibilityPrivate
	}

	var lastErr error
	for attempt := 0; attempt < 5; attempt++ {
		nested, err := tx.Begin(ctx) // one savepoint per slug attempt (Create's retry rule)
		if err != nil {
			return Space{}, fmt.Errorf("create space: %w", err)
		}
		sp, cerr := s.createWith(ctx, db.New(nested), actor, in, visibility)
		if cerr == nil {
			if err := nested.Commit(ctx); err != nil {
				return Space{}, fmt.Errorf("create space: %w", err)
			}
			return sp, nil
		}
		if rbErr := nested.Rollback(ctx); rbErr != nil {
			return Space{}, fmt.Errorf("create space: %w", rbErr)
		}
		if !pgutil.IsUniqueViolation(cerr) {
			return Space{}, cerr
		}
		if in.Slug != "" {
			return Space{}, ErrSlugTaken
		}
		lastErr = cerr
	}
	return Space{}, fmt.Errorf("create space: %w", lastErr)
}

// createWith runs one attempt on the given queries; the caller owns the transaction.
func (s *Service) createWith(ctx context.Context, q *db.Queries, actor auth.User, in CreateInput, visibility ref.SpaceVisibility) (Space, error) {
	slug, err := s.pickSlug(ctx, q, in)
	if err != nil {
		return Space{}, err
	}
	row, err := q.CreateSpace(ctx, db.CreateSpaceParams{
		Slug:          slug,
		Name:          in.Name,
		Description:   pgutil.Text(in.Description),
		Icon:          pgutil.Text(in.Icon),
		VisibilityKey: visibility,
		CreatedBy:     pgutil.UUID(actor.ID),
		UpdatedBy:     pgutil.UUID(actor.ID),
	})
	if err != nil {
		return Space{}, fmt.Errorf("create space: %w", err)
	}
	if err := q.CreateSpaceMember(ctx, db.CreateSpaceMemberParams{
		SpaceID: row.ID,
		UserID:  pgutil.UUID(actor.ID),
		RoleKey: ref.SpaceRoleOwner,
	}); err != nil {
		return Space{}, fmt.Errorf("create space member: %w", err)
	}
	return Space{
		ID:          pgutil.FromUUID(row.ID),
		Slug:        citextText(row.Slug),
		Name:        row.Name,
		Description: pgutil.TextPtr(row.Description),
		Icon:        pgutil.TextPtr(row.Icon),
		Visibility:  row.VisibilityKey,
		MyRole:      ref.SpaceRoleOwner,
		CreatedAt:   row.CreatedAt.Time,
		UpdatedAt:   row.UpdatedAt.Time,
	}, nil
}

// pickSlug picks the slug for a new space: the explicit one (erroring when
// taken) or the next free derivation of the name.
func (s *Service) pickSlug(ctx context.Context, q *db.Queries, in CreateInput) (string, error) {
	if in.Slug != "" {
		if err := validateSlug(in.Slug); err != nil {
			return "", err
		}
		taken, err := q.SlugLiveExists(ctx, db.SlugLiveExistsParams{Slug: in.Slug, ExcludeID: nullUUID})
		if err != nil {
			return "", fmt.Errorf("check slug: %w", err)
		}
		if taken {
			return "", ErrSlugTaken
		}
		return in.Slug, nil
	}
	base := DeriveSlug(in.Name)
	for n := 1; n <= 100; n++ {
		candidate := base
		if n > 1 {
			candidate = fmt.Sprintf("%s-%d", base, n)
		}
		taken, err := q.SlugLiveExists(ctx, db.SlugLiveExistsParams{Slug: candidate, ExcludeID: nullUUID})
		if err != nil {
			return "", fmt.Errorf("check slug: %w", err)
		}
		if !taken {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("derive slug for %q: no free variant", in.Name)
}

// Get loads a space the actor can read, with their role.
func (s *Service) Get(ctx context.Context, actor auth.User, id uuid.UUID) (Space, error) {
	q := db.New(s.pool)
	row, err := q.GetSpace(ctx, pgutil.UUID(id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Space{}, ErrNotFound
		}
		return Space{}, fmt.Errorf("get space: %w", err)
	}
	checker := authz.For(q, actor)
	ok, err := checker.CanReadSpace(ctx, id)
	if err != nil {
		return Space{}, err
	}
	if !ok {
		return Space{}, ErrNotFound
	}
	return s.withRole(ctx, q, actor, row)
}

// Update patches a space the actor owns.
func (s *Service) Update(ctx context.Context, actor auth.User, id uuid.UUID, in UpdateInput) (Space, error) {
	if err := in.validate(); err != nil {
		return Space{}, err
	}
	q := db.New(s.pool)
	row, err := q.GetSpace(ctx, pgutil.UUID(id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Space{}, ErrNotFound
		}
		return Space{}, fmt.Errorf("get space: %w", err)
	}
	checker := authz.For(q, actor)
	// Inaccessible spaces are 404; visible-but-not-editable is 403
	// (specs/api.md §1.6).
	readable, err := checker.CanReadSpace(ctx, id)
	if err != nil {
		return Space{}, err
	}
	if !readable {
		return Space{}, ErrNotFound
	}
	ownable, err := checker.CanOwnSpace(ctx, id)
	if err != nil {
		return Space{}, err
	}
	if !ownable {
		return Space{}, ErrForbidden
	}

	next := row
	if in.Name != nil {
		next.Name = *in.Name
	}
	if in.Icon != nil {
		next.Icon = pgutil.Text(*in.Icon)
	}
	if in.Description != nil {
		next.Description = pgutil.Text(*in.Description)
	}
	if in.Visibility != nil {
		next.VisibilityKey = *in.Visibility
	}
	if in.Slug != nil && *in.Slug != citextText(row.Slug) {
		if err := validateSlug(*in.Slug); err != nil {
			return Space{}, err
		}
		taken, err := q.SlugLiveExists(ctx, db.SlugLiveExistsParams{Slug: *in.Slug, ExcludeID: pgutil.UUID(id)})
		if err != nil {
			return Space{}, fmt.Errorf("check slug: %w", err)
		}
		if taken {
			return Space{}, ErrSlugTaken
		}
		next.Slug = *in.Slug
	}
	next.UpdatedBy = pgutil.UUID(actor.ID)

	updated, err := q.UpdateSpace(ctx, db.UpdateSpaceParams{
		ID:            pgutil.UUID(id),
		Slug:          next.Slug,
		Name:          next.Name,
		Description:   next.Description,
		Icon:          next.Icon,
		VisibilityKey: next.VisibilityKey,
		UpdatedBy:     next.UpdatedBy,
	})
	if err != nil {
		if pgutil.IsUniqueViolation(err) {
			return Space{}, ErrSlugTaken
		}
		return Space{}, fmt.Errorf("update space: %w", err)
	}
	return s.withRole(ctx, q, actor, updated)
}

// Delete soft-deletes a space the actor owns and all its pages with the
// same deleted_at timestamp (specs/api.md §2.3).
func (s *Service) Delete(ctx context.Context, actor auth.User, id uuid.UUID) error {
	q := db.New(s.pool)
	if _, err := q.GetSpace(ctx, pgutil.UUID(id)); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("get space: %w", err)
	}
	checker := authz.For(q, actor)
	// Inaccessible spaces are 404; visible-but-not-editable is 403
	// (specs/api.md §1.6).
	readable, err := checker.CanReadSpace(ctx, id)
	if err != nil {
		return err
	}
	if !readable {
		return ErrNotFound
	}
	ownable, err := checker.CanOwnSpace(ctx, id)
	if err != nil {
		return err
	}
	if !ownable {
		return ErrForbidden
	}

	return database.InTx(ctx, s.pool, func(_ pgx.Tx, tq *db.Queries) error {
		deletedAt := pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
		if err := tq.SoftDeleteSpace(ctx, db.SoftDeleteSpaceParams{ID: pgutil.UUID(id), DeletedAt: deletedAt}); err != nil {
			return fmt.Errorf("soft-delete space: %w", err)
		}
		if err := tq.SoftDeleteSpacePages(ctx, db.SoftDeleteSpacePagesParams{SpaceID: pgutil.UUID(id), DeletedAt: deletedAt}); err != nil {
			return fmt.Errorf("soft-delete space pages: %w", err)
		}
		return nil
	})
}

// withRole decorates a space row with the actor's role.
func (s *Service) withRole(ctx context.Context, q *db.Queries, actor auth.User, row db.Space) (Space, error) {
	role, err := q.GetSpaceMemberRole(ctx, db.GetSpaceMemberRoleParams{
		SpaceID: row.ID,
		UserID:  pgutil.UUID(actor.ID),
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Space{}, fmt.Errorf("get space member: %w", err)
	}
	// On ErrNoRows role stays the zero value: memberRole maps it to VIEWER.
	return Space{
		ID:          pgutil.FromUUID(row.ID),
		Slug:        citextText(row.Slug),
		Name:        row.Name,
		Description: pgutil.TextPtr(row.Description),
		Icon:        pgutil.TextPtr(row.Icon),
		Visibility:  row.VisibilityKey,
		MyRole:      memberRole(role),
		CreatedAt:   row.CreatedAt.Time,
		UpdatedAt:   row.UpdatedAt.Time,
	}, nil
}

// DeriveSlug builds the slug for a space name: lowercase ASCII
// alphanumeric, runs of other characters become "-", at most 63 characters
// (specs/database.md §3.1 CHECK). An empty result becomes "space".
func DeriveSlug(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
		} else {
			dash = true
		}
	}
	slug := b.String()
	if len(slug) > 63 {
		slug = strings.TrimRight(slug[:63], "-")
	}
	if slug == "" {
		return "space"
	}
	return slug
}

// validate checks the field limits of specs/api.md §2.3 (AGENTS.md §6
// defaults for names and descriptions).
func (in CreateInput) validate() error {
	fields := validation.Errors{}
	fields.Length("name", in.Name, 1, 100)
	fields.Length("description", in.Description, 0, 1000)
	fields.Length("icon", in.Icon, 0, 32)
	if in.Visibility != "" && !in.Visibility.Valid() {
		fields["visibility"] = "must be PRIVATE, MEMBERS or PUBLIC"
	}
	return fields.Err()
}

// validate checks a patch: at least one field, each within its limits.
func (in UpdateInput) validate() error {
	if in.Name == nil && in.Slug == nil && in.Icon == nil && in.Description == nil && in.Visibility == nil {
		return validation.Errors{"body": "at least one field is required"}
	}
	fields := validation.Errors{}
	if in.Name != nil {
		fields.Length("name", *in.Name, 1, 100)
	}
	if in.Description != nil {
		fields.Length("description", *in.Description, 0, 1000)
	}
	if in.Icon != nil {
		fields.Length("icon", *in.Icon, 0, 32)
	}
	if in.Visibility != nil && !in.Visibility.Valid() {
		fields["visibility"] = "must be PRIVATE, MEMBERS or PUBLIC"
	}
	return fields.Err()
}

// validateSlug enforces the slug CHECK of specs/database.md §3.1:
// ^[a-z0-9][a-z0-9-]{0,62}$.
func validateSlug(slug string) error {
	if slug == "" || len(slug) > 63 {
		return fmt.Errorf("%w %q: empty or longer than 63 characters", ErrInvalidSlug, slug)
	}
	first := slug[0]
	isLower := first >= 'a' && first <= 'z'
	isDigit := first >= '0' && first <= '9'
	if !isLower && !isDigit {
		return fmt.Errorf("%w %q: must start with a letter or digit", ErrInvalidSlug, slug)
	}
	for i := 1; i < len(slug); i++ {
		c := slug[i]
		lower := c >= 'a' && c <= 'z'
		digit := c >= '0' && c <= '9'
		dash := c == '-'
		if !lower && !digit && !dash {
			return fmt.Errorf("%w %q: only lowercase letters, digits and dashes", ErrInvalidSlug, slug)
		}
	}
	return nil
}

func memberRole(role ref.SpaceRole) ref.SpaceRole {
	if role == "" {
		// Non-members reading a MEMBERS/PUBLIC space act as viewers
		// (specs/api.md §1.6).
		return ref.SpaceRoleViewer
	}
	return role
}

// citext columns come back from sqlc as interface{}; every stored value is
// a string.
func citextText(v any) string {
	s, _ := v.(string)
	return s
}

var nullUUID = pgtype.UUID{}
