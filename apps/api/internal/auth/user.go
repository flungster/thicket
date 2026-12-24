package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// ErrInvalidCredentials is the single login failure: unknown user, wrong
// password and disabled user are indistinguishable (specs/api.md §2.2).
var ErrInvalidCredentials = errors.New("invalid credentials")

// User is a user as services and handlers see it.
type User struct {
	ID          uuid.UUID
	Email       string
	Username    string
	DisplayName string
	Role        ref.UserRole
	Disabled    bool
	CreatedAt   time.Time
	LastLoginAt *time.Time
}

// citext columns come back from sqlc as interface{}; every stored value is
// a string.
func citextText(v any) string {
	s, _ := v.(string)
	return s
}

// ToUser maps a sqlc row to a User. Exported for the domain packages that
// read the users table (user admin, signup).
func ToUser(row db.User) User {
	return toUser(row)
}

func toUser(row db.User) User {
	u := User{
		ID:          pgutil.FromUUID(row.ID),
		Email:       citextText(row.Email),
		Username:    citextText(row.Username),
		DisplayName: row.DisplayName,
		Role:        row.RoleKey,
		Disabled:    row.DisabledAt.Valid,
		CreatedAt:   row.CreatedAt.Time,
	}
	if row.LastLoginAt.Valid {
		t := row.LastLoginAt.Time
		u.LastLoginAt = &t
	}
	return u
}

// GetUser loads a live user by ID.
func (s *Service) GetUser(ctx context.Context, id uuid.UUID) (User, error) {
	row, err := s.q.GetUserByID(ctx, pgutil.UUID(id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return User{}, fmt.Errorf("user %s: %w", id, err)
		}
		return User{}, fmt.Errorf("get user: %w", err)
	}
	return toUser(row), nil
}

// GetUserByLogin finds a live user by email or username (case-insensitive).
func (s *Service) GetUserByLogin(ctx context.Context, login string) (User, error) {
	row, err := s.q.GetUserByLogin(ctx, login)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return User{}, fmt.Errorf("login %q: %w", login, err)
		}
		return User{}, fmt.Errorf("get user by login: %w", err)
	}
	return toUser(row), nil
}

// Login verifies credentials and, on success, records the login time.
// Unknown user, wrong password and disabled user all fail with
// ErrInvalidCredentials. The password hash column is read here, so this
// returns the raw row too.
func (s *Service) Login(ctx context.Context, login, password string) (User, error) {
	fields := validation.Errors{}
	if login == "" {
		fields["login"] = "required"
	}
	if password == "" {
		fields["password"] = "required"
	}
	if err := fields.Err(); err != nil {
		return User{}, err
	}
	row, err := s.q.GetUserByLogin(ctx, login)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			return User{}, fmt.Errorf("get user by login: %w", err)
		}
		// Still burn the time of a hash comparison so unknown accounts and
		// wrong passwords take the same time (no user enumeration by
		// timing).
		VerifyPassword(dummyHash, password)
		return User{}, ErrInvalidCredentials
	}
	if !row.PasswordHash.Valid || !VerifyPassword(row.PasswordHash.String, password) {
		return User{}, ErrInvalidCredentials
	}
	u := toUser(row)
	if u.Disabled {
		return User{}, ErrInvalidCredentials
	}
	if err := s.q.TouchUserLastLogin(ctx, row.ID); err != nil {
		return User{}, fmt.Errorf("touch last login: %w", err)
	}
	now := time.Now()
	u.LastLoginAt = &now
	return u, nil
}

// dummyHash is a well-formed argon2id PHC string used to equalise timing
// for unknown logins. It never verifies.
const dummyHash = "$argon2id$v=19$m=19456,t=2,p=1$ZHVtbXlzb21lc2FsdDE$ZHVtbXloYXNoZHVtbXloYXNoZDVt"

// ChangePassword checks the new password's length, verifies the current
// one and stores the new one. The caller revokes other sessions.
func (s *Service) ChangePassword(ctx context.Context, id uuid.UUID, current, next string) error {
	fields := validation.Errors{}
	fields.Length("newPassword", next, MinPasswordLength, MaxPasswordLength)
	if err := fields.Err(); err != nil {
		return err
	}
	row, err := s.q.GetUserByID(ctx, pgutil.UUID(id))
	if err != nil {
		return fmt.Errorf("get user: %w", err)
	}
	if !row.PasswordHash.Valid || !VerifyPassword(row.PasswordHash.String, current) {
		return ErrInvalidCredentials
	}
	hash, err := HashPassword(next)
	if err != nil {
		return err
	}
	if err := s.q.UpdateUserPassword(ctx, db.UpdateUserPasswordParams{
		ID:           pgutil.UUID(id),
		PasswordHash: pgtypeText(hash),
	}); err != nil {
		return fmt.Errorf("update password: %w", err)
	}
	return nil
}

// SetDisplayName updates and returns the user.
func (s *Service) SetDisplayName(ctx context.Context, id uuid.UUID, name string) (User, error) {
	fields := validation.Errors{}
	fields.Length("displayName", name, 1, 100)
	if err := fields.Err(); err != nil {
		return User{}, err
	}
	row, err := s.q.UpdateUserDisplayName(ctx, db.UpdateUserDisplayNameParams{
		ID:          pgutil.UUID(id),
		DisplayName: name,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return User{}, fmt.Errorf("user %s: %w", id, err)
		}
		return User{}, fmt.Errorf("update display name: %w", err)
	}
	return toUser(row), nil
}

// CountUsers returns the number of live users (setup state, admin lists).
func (s *Service) CountUsers(ctx context.Context) (int64, error) {
	n, err := s.q.CountUsers(ctx)
	if err != nil {
		return 0, fmt.Errorf("count users: %w", err)
	}
	return n, nil
}

// ErrUserNotFound is returned by ResetPassword for an unknown login.
var ErrUserNotFound = errors.New("no such user")

// ResetPassword generates a temporary password for the user matching login
// (email or username), stores it and returns it for the operator to pass on
// (CLI `thicket-api user reset-password`).
func (s *Service) ResetPassword(ctx context.Context, login string) (string, error) {
	row, err := s.q.GetUserByLogin(ctx, login)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrUserNotFound
		}
		return "", fmt.Errorf("get user by login: %w", err)
	}
	return s.resetPasswordFor(ctx, row.ID, uuid.UUID(row.ID.Bytes))
}

// ResetPasswordByID is the same reset for the admin endpoint
// (specs/api.md §2.8: POST /users/{userId}/password-reset).
func (s *Service) ResetPasswordByID(ctx context.Context, id uuid.UUID) (string, error) {
	row, err := s.q.GetUserByID(ctx, pgutil.UUID(id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrUserNotFound
		}
		return "", fmt.Errorf("get user: %w", err)
	}
	return s.resetPasswordFor(ctx, row.ID, id)
}

// resetPasswordFor stores a fresh temporary password for one user and signs
// every session out.
func (s *Service) resetPasswordFor(ctx context.Context, rowID pgtype.UUID, id uuid.UUID) (string, error) {
	temp, err := TempPassword()
	if err != nil {
		return "", err
	}
	hash, err := HashPassword(temp)
	if err != nil {
		return "", err
	}
	if err := s.q.UpdateUserPassword(ctx, db.UpdateUserPasswordParams{
		ID:           rowID,
		PasswordHash: pgtypeText(hash),
	}); err != nil {
		return "", fmt.Errorf("update password: %w", err)
	}
	// A reset may answer a takeover: sign every session out (Q-018).
	if err := s.RevokeAllExcept(ctx, id, uuid.Nil); err != nil {
		return "", fmt.Errorf("revoke sessions: %w", err)
	}
	return temp, nil
}

// TempPassword is 10 random bytes, base64url without padding: exactly 14
// URL-safe characters (Q-021 #10), past the 10-character minimum. Both the
// admin endpoint and the CLI reset use it.
func TempPassword() (string, error) {
	b := make([]byte, 10)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate temporary password: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func pgtypeText(s string) pgtype.Text { return pgtype.Text{String: s, Valid: true} }
