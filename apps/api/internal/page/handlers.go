package page

// Page handlers (specs/api.md §2.4). Errors map to the envelope here and
// only here (Q-009=B, R1-F20).

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/openapi"
)

// Handlers implements the OpenAPI interface methods for /pages, the space
// tree (which lists pages) and GET /me/recent.
type Handlers struct {
	Service *Service
	Authn   *auth.Authenticator
	// Gate reports whether setup has run; these endpoints answer
	// 503 SETUP_REQUIRED until it has (specs/api.md §1.2).
	Gate *httpx.SetupGate
}

// NewHandlers builds the page handlers.
func NewHandlers(service *Service, authn *auth.Authenticator, gate *httpx.SetupGate) *Handlers {
	return &Handlers{Service: service, Authn: authn, Gate: gate}
}

// PostPages POST /pages: creates a page among its siblings.
func (h *Handlers) PostPages(w http.ResponseWriter, r *http.Request) {
	if !httpx.GuardSetup(w, h.Gate) {
		return
	}
	u, ok := auth.RequireUser(w, r, h.Authn)
	if !ok {
		return
	}
	var req openapi.PostPagesJSONRequestBody
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	in, fields := createFromRequest(req)
	if len(fields) > 0 {
		httpx.WriteValidationFailed(w, fields)
		return
	}
	p, err := h.Service.Create(r.Context(), u, in)
	if err != nil {
		writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, toAPIPage(p))
}

// GetPage GET /pages/{pageId}: the page with breadcrumbs and ETag.
func (h *Handlers) GetPage(w http.ResponseWriter, r *http.Request, pageId openapi_types.UUID) {
	if !httpx.GuardSetup(w, h.Gate) {
		return
	}
	u, ok := auth.RequireUser(w, r, h.Authn)
	if !ok {
		return
	}
	pageID := uuidOf(pageId)
	p, err := h.Service.Get(r.Context(), u, pageID)
	if err != nil {
		writeError(w, err)
		return
	}
	// Best-effort view tracking for GET /me/recent (specs/api.md §2.4);
	// a failed upsert must not break reading the page.
	_ = h.Service.RecordView(r.Context(), u, pageID)
	writeETag(w, p.Version)
	httpx.WriteJSON(w, http.StatusOK, toAPIPage(p))
}

// GetMeRecent GET /me/recent: recently viewed pages, newest view first.
func (h *Handlers) GetMeRecent(w http.ResponseWriter, r *http.Request, params openapi.GetMeRecentParams) {
	if !httpx.GuardSetup(w, h.Gate) {
		return
	}
	u, ok := auth.RequireUser(w, r, h.Authn)
	if !ok {
		return
	}
	limit := 20
	if params.Limit != nil {
		limit = *params.Limit
	}
	pages, err := h.Service.Recent(r.Context(), u, limit)
	if err != nil {
		writeError(w, err)
		return
	}
	items := make([]openapi.PageSummary, 0, len(pages))
	for _, p := range pages {
		items = append(items, toAPIPageSummary(p))
	}
	httpx.WriteJSON(w, http.StatusOK, openapi.PageSummaryList{Items: items})
}

// PutPage PUT /pages/{pageId}: versioned write under If-Match.
func (h *Handlers) PutPage(w http.ResponseWriter, r *http.Request, pageId openapi_types.UUID, params openapi.PutPageParams) {
	if !httpx.GuardSetup(w, h.Gate) {
		return
	}
	u, ok := auth.RequireUser(w, r, h.Authn)
	if !ok {
		return
	}
	ifVersion := 0 // 0 = missing header; the service maps that to 428
	if params.IfMatch != nil && *params.IfMatch != "" {
		var bad bool
		ifVersion, bad = parseIfMatch(w, *params.IfMatch)
		if bad {
			return
		}
	}
	var req openapi.PutPageJSONRequestBody
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	in, fields := updateFromRequest(req)
	if len(fields) > 0 {
		httpx.WriteValidationFailed(w, fields)
		return
	}
	p, err := h.Service.Update(r.Context(), u, uuidOf(pageId), ifVersion, in)
	if err != nil {
		writeError(w, err)
		return
	}
	writeETag(w, p.Version)
	httpx.WriteJSON(w, http.StatusOK, toAPIPage(p))
}

// DeletePage DELETE /pages/{pageId}: soft-deletes the page and its subtree.
func (h *Handlers) DeletePage(w http.ResponseWriter, r *http.Request, pageId openapi_types.UUID) {
	if !httpx.GuardSetup(w, h.Gate) {
		return
	}
	u, ok := auth.RequireUser(w, r, h.Authn)
	if !ok {
		return
	}
	if err := h.Service.Delete(r.Context(), u, uuidOf(pageId)); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PostPageMove POST /pages/{pageId}/move: reparents/repositions a page.
// parentId is decoded manually so JSON null (move to root) stays distinct
// from an omitted field (keep the current parent).
func (h *Handlers) PostPageMove(w http.ResponseWriter, r *http.Request, pageId openapi_types.UUID) {
	if !httpx.GuardSetup(w, h.Gate) {
		return
	}
	u, ok := auth.RequireUser(w, r, h.Authn)
	if !ok {
		return
	}
	// ParentID is a RawMessage, not a pointer: encoding/json sets a pointer
	// field to nil for JSON null, which would erase the root-move signal.
	var raw struct {
		ParentID json.RawMessage     `json:"parentId"`
		BeforeID *openapi_types.UUID `json:"beforeId,omitempty"`
		AfterID  *openapi_types.UUID `json:"afterId,omitempty"`
		SpaceID  *openapi_types.UUID `json:"spaceId,omitempty"`
	}
	if err := httpx.DecodeJSON(w, r, &raw); err != nil {
		return
	}
	if raw.ParentID == nil && raw.BeforeID == nil && raw.AfterID == nil && raw.SpaceID == nil {
		httpx.WriteValidationFailed(w, map[string]string{"body": "at least one field is required"})
		return
	}
	in := MoveInput{}
	if raw.ParentID != nil {
		if string(raw.ParentID) != "null" {
			var id openapi_types.UUID
			if err := json.Unmarshal(raw.ParentID, &id); err != nil {
				httpx.WriteValidationFailed(w, map[string]string{"parentId": "must be a uuid or null"})
				return
			}
			parent := uuidOf(id)
			in.ParentID = &parent
		}
		in.Reparent = true
	}
	if raw.BeforeID != nil {
		before := uuidOf(*raw.BeforeID)
		in.BeforeID = &before
	}
	if raw.AfterID != nil {
		after := uuidOf(*raw.AfterID)
		in.AfterID = &after
	}
	if raw.SpaceID != nil {
		spaceID := uuidOf(*raw.SpaceID)
		in.SpaceID = &spaceID
	}
	p, err := h.Service.Move(r.Context(), u, uuidOf(pageId), in)
	if err != nil {
		writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toAPIPage(p))
}

// GetSpaceTree GET /spaces/{spaceId}/tree: direct children ordered by position.
func (h *Handlers) GetSpaceTree(w http.ResponseWriter, r *http.Request, spaceId openapi_types.UUID, params openapi.GetSpaceTreeParams) {
	if !httpx.GuardSetup(w, h.Gate) {
		return
	}
	u, ok := auth.RequireUser(w, r, h.Authn)
	if !ok {
		return
	}
	var parentID *uuid.UUID
	if params.ParentId != nil {
		p := uuidOf(*params.ParentId)
		parentID = &p
	}
	pages, err := h.Service.ListChildren(r.Context(), u, uuidOf(spaceId), parentID)
	if err != nil {
		writeError(w, err)
		return
	}
	items := make([]openapi.PageSummary, 0, len(pages))
	for _, p := range pages {
		items = append(items, toAPIPageSummary(p))
	}
	httpx.WriteJSON(w, http.StatusOK, openapi.PageSummaryList{Items: items})
}

// createFromRequest validates a create body; fields collects errors.
func createFromRequest(req openapi.PageCreateRequest) (CreateInput, map[string]string) {
	fields := map[string]string{}
	in := CreateInput{SpaceID: uuidOf(req.SpaceId)}
	if req.Title != nil {
		if utf8.RuneCountInString(*req.Title) > 500 {
			fields["title"] = "must be at most 500 characters"
		} else {
			in.Title = *req.Title
		}
	}
	if req.ParentId != nil {
		parent := uuidOf(*req.ParentId)
		in.ParentID = &parent
	}
	if req.AfterId != nil {
		after := uuidOf(*req.AfterId)
		in.AfterID = &after
	}
	if req.ContentMd != nil {
		in.ContentMD = *req.ContentMd
	}
	if req.FrontmatterRaw != nil {
		in.FrontmatterRaw = *req.FrontmatterRaw
	}
	return in, fields
}

// updateFromRequest validates a PUT body.
func updateFromRequest(req openapi.PageUpdateRequest) (UpdateInput, map[string]string) {
	fields := map[string]string{}
	in := UpdateInput{}
	if req.Title != nil {
		if utf8.RuneCountInString(*req.Title) > 500 {
			fields["title"] = "must be at most 500 characters"
		} else {
			in.Title = *req.Title
		}
	}
	if req.Icon != nil {
		if utf8.RuneCountInString(*req.Icon) > 32 {
			fields["icon"] = "must be at most 32 characters"
		} else {
			in.Icon = *req.Icon
		}
	}
	if req.FrontmatterRaw != nil {
		in.FrontmatterRaw = *req.FrontmatterRaw
	}
	if req.ContentMd != nil {
		in.ContentMD = *req.ContentMd
	}
	return in, fields
}

// parseIfMatch reads the If-Match ETag: "7" or 7. bad reports whether a
// 400 was already written.
func parseIfMatch(w http.ResponseWriter, header string) (int, bool) {
	v := strings.Trim(strings.TrimSpace(header), `"`)
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		httpx.WriteValidationFailed(w, map[string]string{"If-Match": "must be the ETag version, e.g. \"7\""})
		return 0, true
	}
	return n, false
}

// writeETag sets the ETag header per specs/api.md §1.4: a quoted version.
func writeETag(w http.ResponseWriter, version int) {
	w.Header().Set("ETag", `"`+strconv.Itoa(version)+`"`)
}

// writeError maps page service errors to the envelope (specs/api.md
// §1.4, §1.6, §2.4).
func writeError(w http.ResponseWriter, err error) {
	var conflict *VersionConflictError
	switch {
	case errors.As(err, &conflict):
		httpx.WriteError(w, http.StatusConflict, httpx.CodeVersionConflict,
			"The page was changed by someone else.",
			map[string]any{"currentVersion": conflict.Current})
	case errors.Is(err, ErrNotFound):
		httpx.WriteNotFound(w)
	case errors.Is(err, ErrForbidden):
		httpx.WriteError(w, http.StatusForbidden, httpx.CodeForbidden,
			"You are not allowed to change this page.", nil)
	case errors.Is(err, ErrVersionMissing):
		httpx.WriteError(w, http.StatusPreconditionRequired, httpx.CodePreconditionRequired,
			"If-Match is required.", nil)
	case errors.Is(err, ErrFrontmatterInvalid):
		httpx.WriteValidationFailed(w, map[string]string{"frontmatterRaw": "not valid YAML"})
	case errors.Is(err, ErrInvalidMove):
		httpx.WriteValidationFailed(w, map[string]string{"body": "cannot move a page into its own subtree"})
	case errors.Is(err, ErrTooManyChildren):
		httpx.WriteValidationFailed(w, map[string]string{"body": "a folder can hold at most 1000 pages"})
	default:
		httpx.WriteInternal(w)
	}
}

func toAPIPage(p Page) openapi.Page {
	api := openapi.Page{
		ContentMd:    p.ContentMD,
		CreatedBy:    apiID(p.CreatedBy),
		HasChildren:  p.HasChildren,
		Icon:         p.Icon,
		Id:           openapi_types.UUID(p.ID),
		IsCollection: false, // collections arrive in M2
		ParentId:     apiID(p.ParentID),
		Position:     &p.Position,
		SpaceId:      openapi_types.UUID(p.SpaceID),
		Title:        p.Title,
		UpdatedAt:    p.UpdatedAt.UTC(),
		CreatedAt:    p.CreatedAt.UTC(),
		Version:      p.Version,
		UpdatedBy:    apiID(p.UpdatedBy),
	}
	if p.FrontmatterRaw != "" {
		fm := p.FrontmatterRaw
		api.FrontmatterRaw = &fm
	}
	if p.Properties != nil {
		props := p.Properties
		api.Properties = &props
	}
	if len(p.Breadcrumbs) > 0 {
		crumbs := make([]openapi.Breadcrumb, 0, len(p.Breadcrumbs))
		for _, c := range p.Breadcrumbs {
			crumbs = append(crumbs, openapi.Breadcrumb{
				Id:    openapi_types.UUID(c.ID),
				Title: c.Title,
				Icon:  c.Icon,
			})
		}
		api.Breadcrumbs = &crumbs
	}
	return api
}

func toAPIPageSummary(p Page) openapi.PageSummary {
	return openapi.PageSummary{
		HasChildren:  p.HasChildren,
		Icon:         p.Icon,
		Id:           openapi_types.UUID(p.ID),
		IsCollection: false, // collections arrive in M2
		ParentId:     apiID(p.ParentID),
		Position:     &p.Position,
		SpaceId:      openapi_types.UUID(p.SpaceID),
		Title:        p.Title,
		UpdatedAt:    p.UpdatedAt.UTC(),
	}
}

// apiID converts an optional domain UUID to its API form.
func apiID(u *uuid.UUID) *openapi_types.UUID {
	if u == nil {
		return nil
	}
	id := openapi_types.UUID(*u)
	return &id
}

func uuidOf(id openapi_types.UUID) uuid.UUID { return uuid.UUID(id) }