package search

// The Postgres backend (architecture.md §8): pages.search (generated
// tsvector) and pg_trgm do the work; permissions are applied by joining on
// the caller's Scope in SQL.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
)

// Page sizes follow specs/api.md: search defaults to 50 and caps at 200
// (§1.3); suggest caps at 10 (§2.6).
const (
	defaultLimit = 50
	maxLimit     = 200

	defaultSuggestLimit = 10
	maxSuggestLimit     = 10
)

// Postgres is the Searcher over the application database.
type Postgres struct {
	pool *pgxpool.Pool
}

// NewPostgres returns the Postgres search backend.
func NewPostgres(pool *pgxpool.Pool) *Postgres {
	return &Postgres{pool: pool}
}

// Search runs a full-text query, ranked, scoped and cursor-paged.
func (p *Postgres) Search(ctx context.Context, q Query) (Results, error) {
	limit := clampLimit(q.Limit)
	cursor, err := decodeCursor(q.Cursor)
	if err != nil {
		return Results{}, err
	}
	params := db.SearchPagesParams{
		Text:         q.Text,
		ScopeIds:     uuidArray(q.Scope.SpaceIDs),
		SpaceID:      pgutil.UUIDPtr(q.SpaceID),
		Author:       pgutil.UUIDPtr(q.AuthorID),
		UpdatedAfter: pgutil.TimestamptzPtr(q.UpdatedAfter),
		Tags:         orEmpty(q.Tags),
		CursorID:     pgtype.UUID{},
		LimitRows:    int32(limit + 1),
	}
	if cursor != nil {
		params.CursorRank = cursor.rank
		params.CursorID = pgutil.UUID(cursor.id)
	}
	rows, err := db.New(p.pool).SearchPages(ctx, params)
	if err != nil {
		return Results{}, fmt.Errorf("search: %w", err)
	}
	var out Results
	for _, r := range rows {
		out.Items = append(out.Items, Result{
			PageID:  pgutil.FromUUID(r.ID),
			SpaceID: pgutil.FromUUID(r.SpaceID),
			Rank:    float64(r.Rank),
			Snippet: string(r.Snippet),
		})
	}
	if len(out.Items) > limit {
		out.Items = out.Items[:limit]
		last := out.Items[len(out.Items)-1]
		out.NextCursor = encodeCursor(last.Rank, last.PageID)
	}
	return out, nil
}

// Suggest returns page title suggestions: prefix matches first, then
// similar titles, then the caller's recent views.
func (p *Postgres) Suggest(ctx context.Context, q SuggestQuery) ([]Hit, error) {
	limit := clampSuggestLimit(q.Limit)
	prefix := escapeLike(q.Text) + "%"
	rows, err := db.New(p.pool).SuggestPages(ctx, db.SuggestPagesParams{
		UserID:    pgutil.UUID(q.UserID),
		ScopeIds:  uuidArray(q.Scope.SpaceIDs),
		SpaceID:   pgutil.UUIDPtr(q.SpaceID),
		Text:      q.Text,
		Prefix:    prefix,
		LimitRows: int32(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("suggest: %w", err)
	}
	hits := make([]Hit, 0, len(rows))
	for _, r := range rows {
		hits = append(hits, Hit{PageID: pgutil.FromUUID(r)})
	}
	return hits, nil
}

// Index is a no-op on Postgres: pages.search is a generated column and
// updates itself with the row (architecture.md §8 rule 4). An engine
// backend pushes the docs here instead.
func (p *Postgres) Index(context.Context, ...Doc) error { return nil }

// Delete is a no-op on Postgres for the same reason as Index.
func (p *Postgres) Delete(context.Context, ...uuid.UUID) error { return nil }

// Reindex is a no-op on Postgres: there is no separate index to rebuild;
// the command exists for engine backends (architecture.md §8 rule 4).
func (p *Postgres) Reindex(_ context.Context, progress func(done, total int)) error {
	progress(0, 0)
	return nil
}

// orEmpty keeps nil slices out of the SQL: pgx sends nil as NULL, and
// cardinality(NULL) is NULL, which would filter every row.
func orEmpty(tags []string) []string {
	if tags == nil {
		return []string{}
	}
	return tags
}

// clampLimit applies the default and the maximum page size.
func clampLimit(n int) int {
	switch {
	case n <= 0:
		return defaultLimit
	case n > maxLimit:
		return maxLimit
	default:
		return n
	}
}

// clampSuggestLimit applies the suggest page size: 1..10 (api.md §2.6).
func clampSuggestLimit(n int) int {
	switch {
	case n <= 0:
		return defaultSuggestLimit
	case n > maxSuggestLimit:
		return maxSuggestLimit
	default:
		return n
	}
}

// uuidArray maps UUIDs for the ANY($scope) predicate.
func uuidArray(ids []uuid.UUID) []pgtype.UUID {
	out := make([]pgtype.UUID, len(ids))
	for i, id := range ids {
		out[i] = pgutil.UUID(id)
	}
	return out
}

// escapeLike quotes the ILIKE wildcards in user text.
func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

// pageCursor is the opaque pagination point: rank plus id tiebreak.
type pageCursor struct {
	rank float32
	id   uuid.UUID
}

func encodeCursor(rank float64, id uuid.UUID) string {
	b, _ := json.Marshal([]any{rank, id.String()})
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(s string) (*pageCursor, error) {
	if s == "" {
		return nil, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("%w %q", ErrInvalidCursor, s)
	}
	var pair []any
	if err := json.Unmarshal(b, &pair); err != nil || len(pair) != 2 {
		return nil, fmt.Errorf("%w %q", ErrInvalidCursor, s)
	}
	rank, ok1 := pair[0].(float64)
	idStr, ok2 := pair[1].(string)
	if !ok1 || !ok2 {
		return nil, fmt.Errorf("%w %q", ErrInvalidCursor, s)
	}
	id, err := uuid.Parse(idStr)
	if err != nil {
		return nil, fmt.Errorf("%w %q", ErrInvalidCursor, s)
	}
	return &pageCursor{rank: float32(rank), id: id}, nil
}
