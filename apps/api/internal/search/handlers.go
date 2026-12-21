package search

// Search handlers (specs/api.md §2.6): GET /search and GET /pages/suggest.
// They implement the generated strict-server interface; all matching goes
// through the Searcher (architecture.md §8 rule 1) and the hit rows are
// re-read here for the summary fields.

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/authz"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/openapi"
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// Handlers implements the OpenAPI strict-server methods for search.
type Handlers struct {
	Backend Searcher
	Pages   *page.Service // recent-pages fallback for an empty suggest q
	Authn   *auth.Authenticator
	Gate    *httpx.SetupGate
	pool    *pgxpool.Pool
}

// NewHandlers builds the search handlers.
func NewHandlers(pool *pgxpool.Pool, backend Searcher, pages *page.Service, authn *auth.Authenticator, gate *httpx.SetupGate) *Handlers {
	return &Handlers{Backend: backend, Pages: pages, Authn: authn, Gate: gate, pool: pool}
}

// caller runs the setup gate and resolves the signed-in user.
func (h *Handlers) caller(ctx context.Context) (auth.User, error) {
	if err := httpx.GuardSetupErr(h.Gate); err != nil {
		return auth.User{}, err
	}
	u, err := h.Authn.User(httpx.RequestFrom(ctx))
	if err != nil {
		return auth.User{}, httpx.ErrUnauthenticated
	}
	return u, nil
}

func (h *Handlers) scope(ctx context.Context, u auth.User) (Scope, error) {
	checker := authz.New(db.New(h.pool), u.ID, u.Role == ref.UserRoleAdmin)
	ids, err := checker.ReadableSpaces(ctx)
	if err != nil {
		return Scope{}, err
	}
	return Scope{SpaceIDs: ids}, nil
}

// Search GET /search: ranked full-text hits with snippets.
func (h *Handlers) Search(ctx context.Context, request openapi.SearchRequestObject) (openapi.SearchResponseObject, error) {
	u, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := h.scope(ctx, u)
	if err != nil {
		return nil, err
	}
	q := Query{Scope: scope, Text: request.Params.Q, Limit: derefInt(request.Params.Limit)}
	if request.Params.SpaceId != nil {
		id := uuid.UUID(*request.Params.SpaceId)
		q.SpaceID = &id
	}
	if request.Params.Tag != nil {
		q.Tags = []string{*request.Params.Tag}
	}
	q.UpdatedAfter = request.Params.UpdatedAfter
	if request.Params.Cursor != nil {
		q.Cursor = *request.Params.Cursor
	}
	res, err := h.Backend.Search(ctx, q)
	if err != nil {
		if errors.Is(err, ErrInvalidCursor) {
			return nil, httpx.ValidationError(map[string]string{"cursor": "not a valid cursor"})
		}
		return nil, err
	}
	rows, err := h.hitPages(ctx, pageIDs(res.Items))
	if err != nil {
		return nil, err
	}
	items := make([]openapi.SearchResult, 0, len(res.Items))
	for _, r := range res.Items {
		row, ok := rows[r.PageID]
		if !ok {
			continue // vanished between ranking and read
		}
		items = append(items, openapi.SearchResult{
			Page:      toSummary(row),
			SpaceName: row.SpaceName,
			Snippet:   r.Snippet,
			Rank:      float32(r.Rank),
		})
	}
	resp := openapi.SearchResponse{Items: items}
	if res.NextCursor != "" {
		resp.NextCursor = &res.NextCursor
	}
	return openapi.Search200JSONResponse(resp), nil
}

// GetSuggest GET /pages/suggest: title suggestions; an empty q returns the
// caller's recent pages.
func (h *Handlers) GetSuggest(ctx context.Context, request openapi.GetSuggestRequestObject) (openapi.GetSuggestResponseObject, error) {
	u, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	limit := derefInt(request.Params.Limit)
	if limit <= 0 {
		limit = 10
	}
	q := ""
	if request.Params.Q != nil {
		q = *request.Params.Q
	}
	if q == "" {
		recent, err := h.Pages.Recent(ctx, u, limit)
		if err != nil {
			return nil, err
		}
		items := make([]openapi.PageSummary, 0, len(recent))
		for _, p := range recent {
			items = append(items, pageSummary(p))
		}
		return openapi.GetSuggest200JSONResponse{Items: items}, nil
	}

	scope, err := h.scope(ctx, u)
	if err != nil {
		return nil, err
	}
	sq := SuggestQuery{Scope: scope, UserID: u.ID, Text: q, Limit: limit}
	if request.Params.SpaceId != nil {
		id := uuid.UUID(*request.Params.SpaceId)
		sq.SpaceID = &id
	}
	hits, err := h.Backend.Suggest(ctx, sq)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(hits))
	for _, hit := range hits {
		ids = append(ids, hit.PageID)
	}
	rows, err := h.hitPages(ctx, ids)
	if err != nil {
		return nil, err
	}
	items := make([]openapi.PageSummary, 0, len(ids))
	for _, id := range ids {
		if row, ok := rows[id]; ok {
			items = append(items, toSummary(row))
		}
	}
	return openapi.GetSuggest200JSONResponse{Items: items}, nil
}

// hitPages reads the hit rows in the given order, keyed by page id.
func (h *Handlers) hitPages(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]db.HitPagesRow, error) {
	out := map[uuid.UUID]db.HitPagesRow{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := db.New(h.pool).HitPages(ctx, uuidArray(ids))
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[pgutil.FromUUID(r.ID)] = r
	}
	return out, nil
}

func pageIDs(items []Result) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(items))
	for _, r := range items {
		ids = append(ids, r.PageID)
	}
	return ids
}

func derefInt(n *int) int {
	if n == nil {
		return 0
	}
	return *n
}

// pageSummary packs a domain page (recent fallback) into the API summary.
func pageSummary(p page.Page) openapi.PageSummary {
	s := openapi.PageSummary{
		HasChildren:  p.HasChildren,
		Id:           openapi_types.UUID(p.ID),
		IsCollection: false,
		SpaceId:      openapi_types.UUID(p.SpaceID),
		Title:        p.Title,
		UpdatedAt:    p.UpdatedAt.UTC(),
		Position:     &p.Position,
	}
	if p.Icon != nil {
		icon := *p.Icon
		s.Icon = &icon
	}
	if p.ParentID != nil {
		parent := openapi_types.UUID(*p.ParentID)
		s.ParentId = &parent
	}
	return s
}

// toSummary packs a hit row into the API page summary (specs/api.md §1.7);
// collections arrive with the collections milestone.
func toSummary(r db.HitPagesRow) openapi.PageSummary {
	p := openapi.PageSummary{
		HasChildren:  r.HasChildren,
		Id:           openapi_types.UUID(pgutil.FromUUID(r.ID)),
		IsCollection: false,
		SpaceId:      openapi_types.UUID(pgutil.FromUUID(r.SpaceID)),
		Title:        r.Title,
		UpdatedAt:    r.UpdatedAt.Time.UTC(),
	}
	if r.Icon.Valid {
		icon := r.Icon.String
		p.Icon = &icon
	}
	if r.ParentID.Valid {
		parent := pgutil.FromUUID(r.ParentID)
		p.ParentId = (*openapi_types.UUID)(&parent)
	}
	pos := r.Position
	p.Position = &pos
	return p
}
