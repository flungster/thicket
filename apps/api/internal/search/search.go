// Package search is the seam every search goes through (architecture.md
// §8.1): handlers, the editor and the quick switcher never touch
// pages.search or pg_trgm directly. Postgres is the only v1.0 backend; an
// engine backend would implement the same interface and filter on an
// indexed space_id, with the API re-checking ids against Postgres.
package search

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/flungster/thicket/apps/api/internal/authz"
)

// ErrInvalidCursor is a malformed pagination cursor from Results.NextCursor:
// handlers map it to 400 VALIDATION_FAILED, never 500 (api.md §1.2,
// R2-F08).
var ErrInvalidCursor = errors.New("invalid cursor")

// Scope names the spaces a search may return (architecture.md §8 rule 2):
// the space ids the caller can read; admins get every live space, so the
// predicate is uniform. The share-token scope of the sketch lands with
// sharing (M4).
type Scope struct {
	SpaceIDs []uuid.UUID
}

// Query is a full-text search request: engine-neutral (no tsquery syntax
// leaks through), permissions applied through Scope.
type Query struct {
	Scope        Scope
	Text         string
	SpaceID      *uuid.UUID
	Tags         []string
	AuthorID     *uuid.UUID
	UpdatedAfter *time.Time
	Limit        int
	Cursor       string // opaque, from Results.NextCursor
}

// Result is one search hit. Snippet is HTML containing only <mark> tags;
// everything else is escaped.
type Result struct {
	PageID  uuid.UUID
	SpaceID uuid.UUID
	Rank    float64
	Snippet string
}

// Results is a page of hits. NextCursor is "" when there is no next page.
type Results struct {
	Items      []Result
	NextCursor string
}

// SuggestQuery is a title suggestion request (quick switcher and [[
// autocomplete): prefix match first, then trigram similarity, then the
// caller's recent views.
type SuggestQuery struct {
	Scope   Scope
	UserID  uuid.UUID // orders ties by this user's viewed_at
	Text    string
	SpaceID *uuid.UUID
	Limit   int
}

// Hit is one suggested page.
type Hit struct {
	PageID uuid.UUID
}

// Doc is a page as an engine backend needs it.
type Doc struct {
	PageID  uuid.UUID
	SpaceID uuid.UUID
	Title   string
	Body    string
}

// Searcher is the engine seam (architecture.md §8.1). The Postgres
// backend keeps permissions authoritative by joining on Scope.
type Searcher interface {
	Search(ctx context.Context, q Query) (Results, error)
	Suggest(ctx context.Context, q SuggestQuery) ([]Hit, error)
	Index(ctx context.Context, docs ...Doc) error
	Delete(ctx context.Context, ids ...uuid.UUID) error
	Reindex(ctx context.Context, progress func(done, total int)) error
}

// ScopeFor builds the search Scope for a request from its authz checker:
// every live space the user can read (specs/api.md §1.6).
func ScopeFor(ctx context.Context, c *authz.Checker) (Scope, error) {
	ids, err := c.ReadableSpaces(ctx)
	if err != nil {
		return Scope{}, err
	}
	return Scope{SpaceIDs: ids}, nil
}
