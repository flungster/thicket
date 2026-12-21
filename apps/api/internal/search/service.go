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
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// Service is the search domain's service seam.
type Service struct {
	pool  *pgxpool.Pool
	pages *page.Service
}

// NewService returns the search service over the pool; pages backs the
// shared page re-read (R2-F14).
func NewService(pool *pgxpool.Pool, pages *page.Service) *Service {
	return &Service{pool: pool, pages: pages}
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

// HitPages reads the given page rows in the given order, keyed by page id,
// through the page domain's query (R2-F14).
func (s *Service) HitPages(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]db.HitPagesRow, error) {
	return s.pages.HitRows(ctx, ids)
}
