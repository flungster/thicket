package job

// Job service (specs/api.md §2.10): the API-facing reads of jobs, kept out
// of the handlers (R6-F48).

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// ErrNotFound covers both "does not exist" and "exists but is invisible to
// the actor"; callers answer 404, never 403 (specs/api.md §1.6).
var ErrNotFound = errors.New("job not found")

// Service owns the API reads of jobs.
type Service struct {
	pool *pgxpool.Pool
}

// NewService builds the job service.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

// Get returns one job for its creator or an admin; anyone else — and a bad
// id — gets ErrNotFound (specs/api.md §2.10).
func (s *Service) Get(ctx context.Context, actor auth.User, id uuid.UUID) (db.Job, error) {
	row, err := db.New(s.pool).GetJobById(ctx, pgutil.UUID(id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.Job{}, ErrNotFound
		}
		return db.Job{}, fmt.Errorf("get job: %w", err)
	}
	creator := pgutil.Ptr(row.CreatedBy) // nil for system jobs...
	if creator == nil || *creator != actor.ID {
		if actor.Role != ref.UserRoleAdmin { // ... are admin-only; invisible ones stay 404.
			return db.Job{}, ErrNotFound
		}
	}
	return row, nil
}
