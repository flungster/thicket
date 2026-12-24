// Package share implements publishing (specs/api.md §2.8, DB§6.1): a share
// publishes a page and, through it, all its subpages. The token is stored as
// it is so editors can copy the link again (Q-021 #7); it is never logged.
// Unpublishing a share is a soft delete.
package share

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/authz"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// TokenLen is the size in bytes of the random share token; the link carries
// it base64url-encoded (specs/api.md §2.8).
const TokenLen = 32

// Sentinel errors the handlers map onto the envelope (specs/api.md §1.2).
var (
	// ErrNotFound is a missing page or share, or one the caller cannot
	// see: 404, never 403 (specs/api.md §1.6).
	ErrNotFound = errors.New("not found")
	// ErrForbidden is a page the caller can read but not publish: 403.
	ErrForbidden = errors.New("forbidden")
	// ErrAlreadyShared is a page that already has a live share: 409.
	ErrAlreadyShared = errors.New("page is already published")
)

// Share is a live share as services and handlers see it.
type Share struct {
	ID           uuid.UUID
	PageID       uuid.UUID
	Token        string
	PasswordHash *string
	ExpiresAt    *time.Time
}

// CreateInput is a publish request; Create validates it.
type CreateInput struct {
	PageID    uuid.UUID
	Password  *string // optional link password (account password rules)
	ExpiresAt *time.Time
}

// UpdateInput is a share update. A nil field leaves the value unchanged;
// the Clear flags remove it (null in the request, specs/api.md §2.8).
type UpdateInput struct {
	Password      *string
	ClearPassword bool
	ExpiresAt     *time.Time
	ClearExpiry   bool
}

// Service owns shares.
type Service struct {
	pool *pgxpool.Pool
}

// New builds the share service.
func New(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

// Create publishes the page: one live share per page (DB§6.1), 409 when one
// already exists.
func (s *Service) Create(ctx context.Context, actor auth.User, in CreateInput) (Share, error) {
	if err := validateShareInput(in.Password, in.ExpiresAt); err != nil {
		return Share{}, err
	}
	if err := s.requireEdit(ctx, actor, in.PageID); err != nil {
		return Share{}, err
	}
	if _, err := db.New(s.pool).GetLiveShareByPage(ctx, pgutil.UUID(in.PageID)); err == nil {
		return Share{}, ErrAlreadyShared
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return Share{}, fmt.Errorf("check existing share: %w", err)
	}

	token, err := newToken()
	if err != nil {
		return Share{}, err
	}
	var password pgtype.Text
	if in.Password != nil {
		hash, err := auth.HashPassword(*in.Password)
		if err != nil {
			return Share{}, fmt.Errorf("hash share password: %w", err)
		}
		password = pgtype.Text{String: hash, Valid: true}
	}
	row, err := db.New(s.pool).CreateShare(ctx, db.CreateShareParams{
		Token:        token,
		PageID:       pgutil.UUID(in.PageID),
		PasswordHash: password,
		ExpiresAt:    pgutil.TimestamptzPtr(in.ExpiresAt),
		CreatedBy:    pgutil.UUID(actor.ID),
		UpdatedBy:    pgutil.UUID(actor.ID),
	})
	if err != nil {
		// Two publishes racing: the live-unique index is the arbiter.
		if pgutil.IsUniqueViolation(err) {
			return Share{}, ErrAlreadyShared
		}
		return Share{}, fmt.Errorf("create share: %w", err)
	}
	return toShare(row), nil
}

// ListForPage returns the page's own share, so zero or one
// (specs/api.md §2.8, GET /shares?pageId=).
func (s *Service) ListForPage(ctx context.Context, actor auth.User, pageID uuid.UUID) ([]Share, error) {
	if err := s.requireEdit(ctx, actor, pageID); err != nil {
		return nil, err
	}
	row, err := db.New(s.pool).GetLiveShareByPage(ctx, pgutil.UUID(pageID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return []Share{}, nil
		}
		return nil, fmt.Errorf("get share: %w", err)
	}
	return []Share{toShare(row)}, nil
}

// Update changes the share's password or expiry; the link does not change.
func (s *Service) Update(ctx context.Context, actor auth.User, shareID uuid.UUID, in UpdateInput) (Share, error) {
	if err := validateShareInput(in.Password, in.ExpiresAt); err != nil {
		return Share{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Share{}, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := db.New(tx)

	// Lock the share row before merging so that concurrent updates to one
	// share serialize (R5-F17): an update that starts while another holds
	// the lock waits for it, then merges from the row the first wrote
	// instead of from values read before that write.
	current, err := q.GetLiveShareForUpdate(ctx, pgutil.UUID(shareID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Share{}, ErrNotFound // unpublished or never existed
		}
		return Share{}, fmt.Errorf("lock share: %w", err)
	}

	if err := s.requireEdit(ctx, actor, pgutil.FromUUID(current.PageID)); err != nil {
		return Share{}, err
	}

	password := current.PasswordHash // merged from the locked row
	if in.ClearPassword {
		password = pgtype.Text{} // null again: the link opens without a password
	} else if in.Password != nil {
		hash, err := auth.HashPassword(*in.Password)
		if err != nil {
			return Share{}, fmt.Errorf("hash share password: %w", err)
		}
		password = pgtype.Text{String: hash, Valid: true}
	}

	expires := current.ExpiresAt // merged from the locked row
	if in.ClearExpiry {
		expires = pgtype.Timestamptz{} // null again: the link never expires
	} else if in.ExpiresAt != nil {
		expires = pgutil.TimestamptzPtr(in.ExpiresAt)
	}

	row, err := q.UpdateShare(ctx, db.UpdateShareParams{
		ID:           pgutil.UUID(shareID),
		PasswordHash: password,
		ExpiresAt:    expires,
		UpdatedBy:    pgutil.UUID(actor.ID),
	})
	if err != nil {
		return Share{}, fmt.Errorf("update share: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return Share{}, fmt.Errorf("commit: %w", err)
	}

	return toShare(row), nil
}

// Unpublish soft-deletes the share; its link stops working (specs/api.md
// §2.8). The share survives its creator being disabled or removed, so no
// creator check is made.
func (s *Service) Unpublish(ctx context.Context, actor auth.User, shareID uuid.UUID) error {
	if _, err := s.requireShare(ctx, actor, shareID); err != nil {
		return err
	}
	if _, err := db.New(s.pool).SoftDeleteShare(ctx, pgutil.UUID(shareID)); err != nil {
		return fmt.Errorf("unpublish share: %w", err)
	}
	return nil
}

// requireShare loads a live share and checks the caller may manage its
// page: OWNER, EDITOR and admins edit it, readers get 403 and everyone
// else 404 (specs/api.md §1.6).
func (s *Service) requireShare(ctx context.Context, actor auth.User, shareID uuid.UUID) (Share, error) {
	row, err := db.New(s.pool).GetLiveShare(ctx, pgutil.UUID(shareID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Share{}, ErrNotFound
		}
		return Share{}, fmt.Errorf("get share: %w", err)
	}
	pageID := pgutil.FromUUID(row.PageID)
	if err := s.requireEdit(ctx, actor, pageID); err != nil {
		return Share{}, err
	}
	return toShare(row), nil
}

// requireEdit enforces publish rights on a page: the caller must be able to
// edit it (specs/api.md §1.6 — a readable page is 403, an invisible one 404).
func (s *Service) requireEdit(ctx context.Context, actor auth.User, pageID uuid.UUID) error {
	checker := authz.New(db.New(s.pool), actor.ID, actor.Role == ref.UserRoleAdmin)
	editable, err := checker.CanEditPage(ctx, pageID)
	if err != nil {
		return err
	}
	if editable {
		return nil
	}
	readable, err := checker.CanReadPage(ctx, pageID)
	if err != nil {
		return err
	}
	if readable {
		return ErrForbidden
	}
	return ErrNotFound
}

// validateShareInput applies the rules a share password and expiry share
// between Create and Update: the account password rules for the password,
// and a future point in time for the expiry (M4 review: both handlers
// repeated this block verbatim).
func validateShareInput(password *string, expires *time.Time) error {
	fields := validation.Errors{}
	if password != nil {
		if err := auth.ValidatePassword(*password); err != nil {
			fields["password"] = err.Error()
		}
	}
	if expires != nil && !expires.After(time.Now()) {
		fields["expiresAt"] = "must be in the future"
	}
	return fields.Err()
}

func toShare(row db.Share) Share {
	share := Share{
		ID:     pgutil.FromUUID(row.ID),
		PageID: pgutil.FromUUID(row.PageID),
		Token:  row.Token,
	}
	if row.PasswordHash.Valid {
		share.PasswordHash = &row.PasswordHash.String
	}
	if row.ExpiresAt.Valid {
		t := row.ExpiresAt.Time
		share.ExpiresAt = &t
	}
	return share
}

// newToken is TokenLen random bytes, base64url without padding.
func newToken() (string, error) {
	b := make([]byte, TokenLen)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate share token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
