package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/setting"
)

// CookieName is the session cookie (specs/api.md §1.5).
const CookieName = "thicket_session"

// SessionTokenLen is the size in bytes of the random session token; the
// cookie carries it base64url-encoded and the DB stores sha256(token).
const SessionTokenLen = 32

// Service creates and resolves sessions.
type Service struct {
	q        *db.Queries
	settings *setting.Service
}

// New builds the auth service over sqlc queries and the settings service
// (session lifetime comes from auth.session_days).
func New(q *db.Queries, settings *setting.Service) *Service {
	return &Service{q: q, settings: settings}
}

// Session is a live session as the service sees it.
type Session struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	ExpiresAt time.Time
}

// NewToken returns 32 random bytes.
func NewToken() ([]byte, error) {
	b := make([]byte, SessionTokenLen)
	if _, err := rand.Read(b); err != nil {
		return nil, fmt.Errorf("generate session token: %w", err)
	}
	return b, nil
}

// tokenHash is what the DB stores: sha256 of the raw token.
func tokenHash(token []byte) []byte {
	sum := sha256.Sum256(token)
	return sum[:]
}

// CreateSession mints a session for userID and returns the raw token (for the
// cookie) and the session row. userAgent and ip may be zero.
func (s *Service) CreateSession(ctx context.Context, userID uuid.UUID, userAgent string, ip netip.Addr) ([]byte, Session, error) {
	token, err := NewToken()
	if err != nil {
		return nil, Session{}, err
	}
	expires, err := s.expiry(ctx)
	if err != nil {
		return nil, Session{}, err
	}
	now := time.Now()
	params := db.CreateSessionParams{
		UserID:     pgtype.UUID{Bytes: userID, Valid: true},
		TokenHash:  tokenHash(token),
		ExpiresAt:  pgtype.Timestamptz{Time: expires, Valid: true},
		LastSeenAt: pgtype.Timestamptz{Time: now, Valid: true},
	}
	if userAgent != "" {
		params.UserAgent = pgtype.Text{String: userAgent, Valid: true}
	}
	if ip.IsValid() {
		params.Ip = &ip
	}
	row, err := s.q.CreateSession(ctx, params)
	if err != nil {
		return nil, Session{}, fmt.Errorf("create session: %w", err)
	}
	return token, Session{
		ID:        pgutil.FromUUID(row.ID),
		UserID:    userID,
		ExpiresAt: row.ExpiresAt.Time,
	}, nil
}

// touchInterval bounds how often a session in use is written.
const touchInterval = 5 * time.Minute

// expiry is when a session used now runs out, to the microsecond Postgres
// stores.
func (s *Service) expiry(ctx context.Context) (time.Time, error) {
	days, err := s.settings.GetInt(ctx, "auth.session_days")
	if err != nil {
		return time.Time{}, fmt.Errorf("auth.session_days: %w", err)
	}
	return time.Now().Add(time.Duration(days) * 24 * time.Hour).Truncate(time.Microsecond), nil
}

// Authenticate resolves a raw cookie token to a live session: unknown,
// revoked or expired tokens all fail with the same error, and an expired
// session is soft-deleted on the way out. A session last seen more than
// 5 minutes ago slides: last_seen_at and expires_at move forward (at most
// one write per 5 minutes; enforced in SQL too).
func (s *Service) Authenticate(ctx context.Context, token []byte) (Session, error) {
	row, err := s.q.GetSessionByHash(ctx, tokenHash(token))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Session{}, fmt.Errorf("session: %w", err)
		}
		return Session{}, fmt.Errorf("look up session: %w", err)
	}
	sess := Session{
		ID:        pgutil.FromUUID(row.ID),
		UserID:    pgutil.FromUUID(row.UserID),
		ExpiresAt: row.ExpiresAt.Time,
	}
	if !sess.ExpiresAt.After(time.Now()) {
		if err := s.q.RevokeSession(ctx, row.ID); err != nil {
			return Session{}, fmt.Errorf("revoke expired session: %w", err)
		}
		return Session{}, errors.New("session expired")
	}
	if time.Since(row.LastSeenAt.Time) > touchInterval {
		expires, err := s.expiry(ctx)
		if err != nil {
			return Session{}, err
		}
		if err := s.q.SlideSession(ctx, db.SlideSessionParams{
			ID:        row.ID,
			ExpiresAt: pgtype.Timestamptz{Time: expires, Valid: true},
		}); err != nil {
			return Session{}, fmt.Errorf("slide session: %w", err)
		}
		sess.ExpiresAt = expires
	}
	return sess, nil
}

// Revoke soft-deletes one session.
func (s *Service) Revoke(ctx context.Context, sessionID uuid.UUID) error {
	if err := s.q.RevokeSession(ctx, pgtype.UUID{Bytes: sessionID, Valid: true}); err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	return nil
}

// WorkspaceName is the configured workspace name, which GET /me reports.
func (s *Service) WorkspaceName(ctx context.Context) (string, error) {
	name, err := s.settings.GetString(ctx, "workspace.name")
	if err != nil {
		return "", fmt.Errorf("workspace name: %w", err)
	}
	return name, nil
}

// RevokeAllExcept soft-deletes every session of userID except keep. Passing
// the zero UUID revokes all of them.
func (s *Service) RevokeAllExcept(ctx context.Context, userID, keep uuid.UUID) error {
	params := db.RevokeUserSessionsExceptParams{
		UserID: pgutil.UUID(userID),
		ID:     pgutil.UUID(keep),
	}
	if err := s.q.RevokeUserSessionsExcept(ctx, params); err != nil {
		return fmt.Errorf("revoke sessions: %w", err)
	}
	return nil
}
