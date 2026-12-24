// Package signup implements public account creation (specs/api.md §2.8):
// the signup-info probe and the signup itself, honoring auth.signup_mode,
// consuming invites and creating the new user's personal space in one
// transaction. Rate limiting lives in the handlers (auth.LoginLimiter).
package signup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/invite"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/setting"
	"github.com/flungster/thicket/apps/api/internal/space"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// usernameRe mirrors the users.username CHECK (specs/database.md §2.1).
var usernameRe = regexp.MustCompile(`^[a-zA-Z0-9_.-]{2,40}$`)

// Domain errors, mapped to HTTP statuses by the handlers.
var (
	// ErrSignupDisabled is mode DISABLED: signup is closed (403).
	ErrSignupDisabled = errors.New("signup disabled")
	// ErrInvalidInvite covers every bad invite — unknown, expired, used,
	// revoked, another email's, or missing under INVITE_ONLY — which all
	// give the same 403 with the same message (specs/api.md §2.8).
	ErrInvalidInvite = errors.New("invalid invite")
	// ErrConflict is an email or username already in use (409); Field names
	// the clashing field for details.field.
	ErrConflict = errors.New("already in use")
)

// ConflictError carries which field clashed (specs/api.md §1.2 CONFLICT).
type ConflictError struct {
	Field string
}

func (e *ConflictError) Error() string { return ErrConflict.Error() + ": " + e.Field }
func (e *ConflictError) Is(target error) bool {
	return target == ErrConflict
}

// Input is a signup request; Run validates it.
type Input struct {
	Invite      string // raw token from the link; "" when none
	Email       string
	Username    string
	DisplayName string
	Password    string
}

// Service runs signup.
type Service struct {
	pool     *pgxpool.Pool
	settings *setting.Service
}

// New builds the signup service.
func New(pool *pgxpool.Pool, settings *setting.Service) *Service {
	return &Service{pool: pool, settings: settings}
}

// Mode is the configured auth.signup_mode.
func (s *Service) Mode(ctx context.Context) (ref.SignupMode, error) {
	value, err := s.settings.GetString(ctx, setting.AuthSignupMode)
	if err != nil {
		return "", fmt.Errorf("%s: %w", setting.AuthSignupMode, err)
	}
	mode := ref.SignupMode(value)
	if !mode.Valid() {
		return "", fmt.Errorf("%s %q is not a ref_signup_mode key", setting.AuthSignupMode, value)
	}
	return mode, nil
}

// InviteStatus is what signup-info reports about one invite token.
type InviteStatus struct {
	Valid bool
	Email *string
}

// InviteInfo checks an invite token without consuming it: valid means live,
// unused and unexpired. An empty or malformed token is never valid.
func (s *Service) InviteInfo(ctx context.Context, token string) (InviteStatus, error) {
	status := InviteStatus{}
	if token == "" {
		return status, nil
	}
	hash, err := invite.HashToken(token)
	if err != nil {
		return status, nil
	}
	row, err := db.New(s.pool).GetLiveInviteByTokenHash(ctx, hash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return status, nil
		}
		return status, fmt.Errorf("get invite: %w", err)
	}
	status.Valid = true
	if email, ok := row.Email.(string); ok {
		status.Email = &email
	}
	return status, nil
}

// Run performs signup in one transaction: validate, create the user,
// consume the invite (when one is given or the mode requires it) and create
// the personal space. On success it returns the new user.
func (s *Service) Run(ctx context.Context, in Input) (auth.User, error) {
	fields := validation.Errors{}
	fields.Length("email", in.Email, 1, 320)
	fields.Length("displayName", in.DisplayName, 1, 100)
	fields.Length("password", in.Password, auth.MinPasswordLength, auth.MaxPasswordLength)
	if !usernameRe.MatchString(in.Username) {
		fields["username"] = "must be 2-40 letters, digits, dots, dashes or underscores"
	}
	if err := fields.Err(); err != nil {
		return auth.User{}, err
	}

	mode, err := s.Mode(ctx)
	if err != nil {
		return auth.User{}, err
	}
	if mode == ref.SignupModeDisabled {
		return auth.User{}, ErrSignupDisabled
	}
	if mode == ref.SignupModeInviteOnly && in.Invite == "" {
		return auth.User{}, ErrInvalidInvite
	}

	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		return auth.User{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return auth.User{}, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := db.New(tx)

	// Validate the invite before any clash check so a bad token cannot
	// be used to probe which emails or usernames exist (specs/api.md
	// §2.8: every invalid invite gives the same 403). The guarded
	// consume below still needs the new user ID, so it stays after
	// CreateUser.
	var invited *db.Invite

	if in.Invite != "" {
		hash, err := invite.HashToken(in.Invite)
		if err != nil {
			return auth.User{}, ErrInvalidInvite // malformed token
		}

		row, err := q.GetLiveInviteByTokenHash(ctx, hash)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, sql.ErrNoRows) {
				return auth.User{}, ErrInvalidInvite // unknown, used or expired
			}

			return auth.User{}, fmt.Errorf("get invite: %w", err)
		}

		if email, ok := row.Email.(string); ok && !strings.EqualFold(email, in.Email) {
			return auth.User{}, ErrInvalidInvite // the invite is for another address
		}

		invited = &row
	}

	// Clash check next so the common case answers 409, not a constraint
	// error; the live-unique indexes still guard the race.
	emailTaken, err := q.UserEmailLiveExists(ctx, in.Email)
	if err != nil {
		return auth.User{}, fmt.Errorf("check email: %w", err)
	}
	if emailTaken {
		return auth.User{}, &ConflictError{Field: "email"}
	}
	usernameTaken, err := q.UserUsernameLiveExists(ctx, in.Username)
	if err != nil {
		return auth.User{}, fmt.Errorf("check username: %w", err)
	}
	if usernameTaken {
		return auth.User{}, &ConflictError{Field: "username"}
	}

	row, err := q.CreateUser(ctx, db.CreateUserParams{
		Email:        in.Email,
		Username:     in.Username,
		DisplayName:  in.DisplayName,
		PasswordHash: pgutil.Text(hash),
		RoleKey:      ref.UserRoleMember,
	})
	if err != nil {
		if pgutil.IsUniqueViolation(err) {
			return auth.User{}, &ConflictError{Field: "email"}
		}
		return auth.User{}, fmt.Errorf("create user: %w", err)
	}
	userID := pgutil.FromUUID(row.ID)

	// A valid invite sets the role and is consumed in this transaction
	// (specs/api.md §2.8); any invalid one aborts the whole signup.
	if invited != nil {
		hash, err := invite.HashToken(in.Invite) // same token as validated above
		if err != nil {

			return auth.User{}, ErrInvalidInvite // unreachable: validated above
		}

		consumed, err := q.ConsumeInvite(ctx, db.ConsumeInviteParams{
			TokenHash: hash,
			UsedBy:    pgutil.UUID(userID),
			Email:     in.Email,
		})

		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, sql.ErrNoRows) {

				return auth.User{}, ErrInvalidInvite // used by a concurrent signup
			}

			return auth.User{}, fmt.Errorf("consume invite: %w", err)
		}

		if consumed.RoleKey != ref.UserRoleMember { // the invite sets the role
			if err := q.UpdateUserRole(ctx, db.UpdateUserRoleParams{
				ID:      pgutil.UUID(userID), // the new user, not the invite
				RoleKey: consumed.RoleKey,
			}); err != nil {

				return auth.User{}, fmt.Errorf("apply invite role: %w", err)
			}
		}
	}

	if err := space.CreatePersonalInTx(ctx, q, userID, in.DisplayName); err != nil {
		return auth.User{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return auth.User{}, fmt.Errorf("commit: %w", err)
	}

	updated, err := db.New(s.pool).GetUserByID(ctx, row.ID)
	if err != nil {
		return auth.User{}, fmt.Errorf("reload user: %w", err)
	}
	return auth.ToUser(updated), nil
}
