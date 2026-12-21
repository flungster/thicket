package space

// Space handlers (specs/api.md §2.3). Errors map to the envelope here and
// only here (Q-009=B, R1-F20).

import (
	"errors"
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/openapi"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// Handlers implements the OpenAPI interface methods for /spaces.
type Handlers struct {
	Service *Service
	Authn   *auth.Authenticator
	// Gate reports whether setup has run; these endpoints answer
	// 503 SETUP_REQUIRED until it has (specs/api.md §1.2).
	Gate *httpx.SetupGate
}

// NewHandlers builds the space handlers.
func NewHandlers(service *Service, authn *auth.Authenticator, gate *httpx.SetupGate) *Handlers {
	return &Handlers{Service: service, Authn: authn, Gate: gate}
}

// GetSpaces GET /spaces: spaces visible to the caller, ordered by name.
func (h *Handlers) GetSpaces(w http.ResponseWriter, r *http.Request) {
	if !httpx.GuardSetup(w, h.Gate) {
		return
	}
	u, ok := auth.RequireUser(w, r, h.Authn)
	if !ok {
		return
	}
	spaces, err := h.Service.List(r.Context(), u)
	if err != nil {
		httpx.WriteInternal(w)
		return
	}
	items := make([]openapi.Space, 0, len(spaces))
	for _, sp := range spaces {
		items = append(items, toAPISpace(sp))
	}
	httpx.WriteJSON(w, http.StatusOK, openapi.SpaceList{Items: items})
}

// PostSpaces POST /spaces: creates a space; the caller becomes OWNER.
func (h *Handlers) PostSpaces(w http.ResponseWriter, r *http.Request) {
	if !httpx.GuardSetup(w, h.Gate) {
		return
	}
	u, ok := auth.RequireUser(w, r, h.Authn)
	if !ok {
		return
	}
	var req openapi.PostSpacesJSONRequestBody
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	in := createFromRequest(req)
	sp, err := h.Service.Create(r.Context(), u, in)
	if err != nil {
		writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, toAPISpace(sp))
}

// GetSpace GET /spaces/{spaceId}.
func (h *Handlers) GetSpace(w http.ResponseWriter, r *http.Request, spaceId openapi_types.UUID) {
	if !httpx.GuardSetup(w, h.Gate) {
		return
	}
	u, ok := auth.RequireUser(w, r, h.Authn)
	if !ok {
		return
	}
	sp, err := h.Service.Get(r.Context(), u, uuid.UUID(spaceId))
	if err != nil {
		writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toAPISpace(sp))
}

// PatchSpace PATCH /spaces/{spaceId} (owner only).
func (h *Handlers) PatchSpace(w http.ResponseWriter, r *http.Request, spaceId openapi_types.UUID) {
	if !httpx.GuardSetup(w, h.Gate) {
		return
	}
	u, ok := auth.RequireUser(w, r, h.Authn)
	if !ok {
		return
	}
	var req openapi.PatchSpaceJSONRequestBody
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	in := patchFromRequest(req)
	sp, err := h.Service.Update(r.Context(), u, uuid.UUID(spaceId), in)
	if err != nil {
		writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toAPISpace(sp))
}

// DeleteSpace DELETE /spaces/{spaceId} (owner only): soft-deletes the space
// and all its pages.
func (h *Handlers) DeleteSpace(w http.ResponseWriter, r *http.Request, spaceId openapi_types.UUID) {
	if !httpx.GuardSetup(w, h.Gate) {
		return
	}
	u, ok := auth.RequireUser(w, r, h.Authn)
	if !ok {
		return
	}
	if err := h.Service.Delete(r.Context(), u, uuid.UUID(spaceId)); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// createFromRequest maps a create body to the service input; the service
// validates it.
func createFromRequest(req openapi.SpaceCreateRequest) CreateInput {
	in := CreateInput{Name: req.Name}
	if req.Description != nil {
		in.Description = *req.Description
	}
	if req.Icon != nil {
		in.Icon = *req.Icon
	}
	if req.Slug != nil {
		in.Slug = *req.Slug
	}
	return in
}

// patchFromRequest maps a patch body to the service input; the service
// validates it.
func patchFromRequest(req openapi.SpacePatchRequest) UpdateInput {
	in := UpdateInput{
		Name:        req.Name,
		Slug:        req.Slug,
		Icon:        req.Icon,
		Description: req.Description,
	}
	if req.Visibility != nil {
		v := ref.SpaceVisibility(*req.Visibility)
		in.Visibility = &v
	}
	return in
}

// writeError maps space service errors to the envelope: invisible resources
// are 404, visible-but-not-editable is 403, slug collisions 409 with
// details.field, malformed slugs and invalid fields 400 (specs/api.md
// §1.2, §1.6, §2.3).
func writeError(w http.ResponseWriter, err error) {
	var invalid validation.Errors
	switch {
	case errors.As(err, &invalid):
		httpx.WriteValidationFailed(w, invalid)
	case errors.Is(err, ErrNotFound):
		httpx.WriteNotFound(w)
	case errors.Is(err, ErrForbidden):
		httpx.WriteError(w, http.StatusForbidden, httpx.CodeForbidden,
			"You are not allowed to change this space.", nil)
	case errors.Is(err, ErrSlugTaken):
		httpx.WriteError(w, http.StatusConflict, httpx.CodeConflict,
			"That slug is already in use.", map[string]any{"field": "slug"})
	case errors.Is(err, ErrInvalidSlug):
		httpx.WriteValidationFailed(w, map[string]string{
			"slug": "must match ^[a-z0-9][a-z0-9-]{0,62}$",
		})
	default:
		httpx.WriteInternal(w)
	}
}

func toAPISpace(sp Space) openapi.Space {
	return openapi.Space{
		Id:          openapi_types.UUID(sp.ID),
		Slug:        sp.Slug,
		Name:        sp.Name,
		Description: sp.Description,
		Icon:        sp.Icon,
		Visibility:  openapi.SpaceVisibility(sp.Visibility),
		MyRole:      openapi.SpaceMyRole(sp.MyRole),
		CreatedAt:   sp.CreatedAt.UTC(),
		UpdatedAt:   sp.UpdatedAt.UTC(),
	}
}
