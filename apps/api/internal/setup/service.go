// Package setup runs first-start setup: it creates the admin user, sets
// workspace.name and generates secrets in one transaction under an advisory
// lock (specs/api.md §2.2, implementation-plan M1-T03).
package setup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/database"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/setting"
	"github.com/flungster/thicket/apps/api/internal/space"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// advisoryLockKey serialises concurrent setup attempts cluster-wide.
const advisoryLockKey = 7261955

// ErrComplete is returned when setup already ran (any live user exists).
var ErrComplete = errors.New("setup already complete")

// Service answers whether setup is required and performs it.
type Service struct {
	pool *pgxpool.Pool
}

// New builds the setup service.
func New(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

// Required reports whether setup is still required: true while no live user
// exists. Authenticated endpoints answer 503 SETUP_REQUIRED until then.
func (s *Service) Required(ctx context.Context) (bool, error) {
	n, err := db.New(s.pool).CountUsers(ctx)
	if err != nil {
		return false, fmt.Errorf("count users: %w", err)
	}
	return n == 0, nil
}

// Input is a setup request; Run validates it.
type Input struct {
	WorkspaceName string
	Email         string
	Username      string
	DisplayName   string
	Password      string
}

// Run performs setup in one transaction: advisory lock, fail with
// ErrComplete when a user already exists, create the ADMIN user, set
// workspace.name and generate the session pepper. It returns the new
// admin's ID.
func (s *Service) Run(ctx context.Context, in Input) (uuid.UUID, error) {
	fields := validation.Errors{}
	fields.Length("workspaceName", in.WorkspaceName, 1, 100)
	fields.Length("displayName", in.DisplayName, 1, 100)
	fields.Length("email", in.Email, 1, 320)
	if !validation.UsernamePattern.MatchString(in.Username) {
		fields["username"] = "must be 2-40 letters, digits, dots, dashes or underscores"
	}
	fields.Length("password", in.Password, auth.MinPasswordLength, auth.MaxPasswordLength)
	if err := fields.Err(); err != nil {
		return uuid.Nil, err
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		return uuid.Nil, err
	}

	var adminID uuid.UUID
	if err := database.InTx(ctx, s.pool, func(_ pgx.Tx, q *db.Queries) error {
		if err := q.AdvisoryXactLock(ctx, advisoryLockKey); err != nil {
			return fmt.Errorf("advisory lock: %w", err)
		}
		n, err := q.CountUsers(ctx)
		if err != nil {
			return fmt.Errorf("count users: %w", err)
		}
		if n > 0 {
			return ErrComplete
		}

		row, err := q.CreateUser(ctx, db.CreateUserParams{
			Email:        in.Email,
			Username:     in.Username,
			DisplayName:  in.DisplayName,
			PasswordHash: pgutil.Text(hash),
			RoleKey:      ref.UserRoleAdmin,
		})
		if err != nil {
			return fmt.Errorf("create admin: %w", err)
		}

		adminID = pgutil.FromUUID(row.ID)

		// M4: the admin's personal space, in the same transaction
		// (specs/api.md §2.2, §2.8 "Personal space").
		if err := space.CreatePersonalInTx(ctx, q, adminID, in.DisplayName); err != nil {
			return err
		}

		nameJSON, err := jsonText(in.WorkspaceName)
		if err != nil {
			return err
		}
		if err := q.UpsertSetting(ctx, db.UpsertSettingParams{Key: "workspace.name", Value: nameJSON}); err != nil {
			return fmt.Errorf("set workspace.name: %w", err)
		}

		if err := setting.New(q).EnsureSecrets(ctx); err != nil {
			return err
		}
		return nil
	}); err != nil {
		return uuid.Nil, err
	}
	return adminID, nil
}

// jsonText is a JSON string as the jsonb value bytes.
func jsonText(s string) ([]byte, error) {
	b, err := json.Marshal(s)
	if err != nil {
		return nil, fmt.Errorf("marshal string: %w", err)
	}
	return b, nil
}
