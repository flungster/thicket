package search

// Service owns the search endpoints' shared work (standards §5: thin
// handlers): the caller's readable scope and the re-read of hit rows for
// the summary fields. The handlers keep only request mapping.

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/authz"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// Service is the search domain's service seam.
type Service struct {
	pool *pgxpool.Pool
}

// NewService returns the search service over the pool.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

// Scope returns the spaces the user can read (architecture.md §8 rule 2).
func (s *Service) Scope(ctx context.Context, u auth.User) (Scope, error) {
	checker := authz.New(db.New(s.pool), u.ID, u.Role == ref.UserRoleAdmin)
	ids, err := checker.ReadableSpaces(ctx)
	if err != nil {
		return Scope{}, err
	}
	return Scope{SpaceIDs: ids}, nil
}

// HitPages reads the given page rows in the given order, keyed by page id.
func (s *Service) HitPages(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]db.HitPagesRow, error) {
	out := map[uuid.UUID]db.HitPagesRow{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := db.New(s.pool).HitPages(ctx, uuidArray(ids))
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[pgutil.FromUUID(r.ID)] = r
	}
	return out, nil
}
