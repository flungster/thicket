// Package invite implements admin-created signup invites
// (specs/api.md §2.8): create, list and revoke. The token is 32 random
// bytes; only its sha256 hash is stored, so the invite link can be shown
// once at creation and never again.
package invite

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// TokenLen is the size in bytes of the random invite token; the link
// carries it base64url-encoded and the DB stores sha256(token) (the plan
// for M4-T01, like session tokens in specs/api.md §1.5).
const TokenLen = 32

// ErrNotFound is an invite that does not exist or is already revoked (404).
var ErrNotFound = errors.New("invite not found")

// Invite is a live, unused invite as services and handlers see it.
type Invite struct {
	ID        uuid.UUID
	Role      ref.UserRole
	Email     *string
	ExpiresAt time.Time
	CreatedAt time.Time
}

// Created is a fresh invite with its URL token, for the one-time link.
type Created struct {
	Invite
	Token string
}

// CreateInput is a create request; Create validates it.
type CreateInput struct {
	Role          ref.UserRole
	Email         string // optional restriction; "" means any address
	ExpiresInDays int    // 0 means the default of 7 (specs/api.md §2.8)
}

// Service owns invites.
type Service struct {
	pool *pgxpool.Pool
}

// New builds the invite service.
func New(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

// Create mints an invite for the role (optionally restricted to one email)
// and returns it with the raw token. The link is built by the handler from
// the base URL; only the hash is stored.
func (s *Service) Create(ctx context.Context, actor uuid.UUID, in CreateInput) (Created, error) {
	fields := validation.Errors{}
	if !in.Role.Valid() {
		fields["role"] = "must be ADMIN or MEMBER"
	}
	fields.Length("email", in.Email, 0, 320)
	days := in.ExpiresInDays
	if days == 0 {
		days = 7
	}
	if days < 1 || days > 30 {
		fields["expiresInDays"] = "must be 1-30"
	}
	if err := fields.Err(); err != nil {
		return Created{}, err
	}

	token, err := newToken()
	if err != nil {
		return Created{}, err
	}
	// citext columns take a plain string or nil (sqlc types them interface{}).
	var email any
	if in.Email != "" {
		email = in.Email
	}
	row, err := db.New(s.pool).CreateInvite(ctx, db.CreateInviteParams{
		TokenHash: tokenHash(token),
		RoleKey:   in.Role,
		Email:     email,
		ExpiresAt: pgtype.Timestamptz{
			Time:  time.Now().Add(time.Duration(days) * 24 * time.Hour),
			Valid: true,
		},
		CreatedBy: pgutil.UUID(actor),
	})
	if err != nil {
		return Created{}, fmt.Errorf("create invite: %w", err)
	}
	created := Created{Invite: toInvite(row), Token: TokenString(token)}
	return created, nil
}

// List returns the live, unused, unexpired invites.
func (s *Service) List(ctx context.Context) ([]Invite, error) {
	rows, err := db.New(s.pool).ListLiveInvites(ctx)
	if err != nil {
		return nil, fmt.Errorf("list invites: %w", err)
	}
	invites := make([]Invite, 0, len(rows))
	for _, row := range rows {
		invites = append(invites, toInvite(row))
	}
	return invites, nil
}

// Revoke soft-deletes an invite.
func (s *Service) Revoke(ctx context.Context, id uuid.UUID) error {
	n, err := db.New(s.pool).SoftDeleteInvite(ctx, pgutil.UUID(id))
	if err != nil {
		return fmt.Errorf("revoke invite: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func toInvite(row db.Invite) Invite {
	inv := Invite{
		ID:        pgutil.FromUUID(row.ID),
		Role:      row.RoleKey,
		ExpiresAt: row.ExpiresAt.Time,
		CreatedAt: row.CreatedAt.Time,
	}
	// citext columns come back from sqlc as interface{}; every stored
	// value is a string.
	if s, ok := row.Email.(string); ok {
		inv.Email = &s
	}
	return inv
}

// newToken is TokenLen random bytes.
func newToken() ([]byte, error) {
	b := make([]byte, TokenLen)
	if _, err := rand.Read(b); err != nil {
		return nil, fmt.Errorf("generate invite token: %w", err)
	}
	return b, nil
}

// tokenHash is what the DB stores: sha256 of the raw token.
func tokenHash(token []byte) []byte {
	sum := sha256.Sum256(token)
	return sum[:]
}

// TokenString encodes the raw token bytes for the URL: base64url without
// padding (43 characters for 32 bytes).
func TokenString(raw []byte) string {
	return base64.RawURLEncoding.EncodeToString(raw)
}

// HashToken decodes a URL token and returns the hash the DB stores. A
// malformed or wrong-length token is an error: callers treat it as an
// invalid invite.
func HashToken(token string) ([]byte, error) {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) != TokenLen {
		return nil, fmt.Errorf("malformed invite token")
	}
	return tokenHash(raw), nil
}
