package space

// Space handlers (specs/api.md §2.3). They implement the generated
// strict-server interface (specs/api.md §1.1, M2-T00); service errors are
// mapped to *httpx.StatusError here and only here (Q-009=B, R1-F20).

import (
	"context"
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

// Handlers implements the OpenAPI strict-server methods for /spaces.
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
func (h *Handlers) GetSpaces(ctx context.Context, _ openapi.GetSpacesRequestObject) (openapi.GetSpacesResponseObject, error) {
	u, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	spaces, err := h.Service.List(ctx, u)
	if err != nil {
		return nil, err
	}
	items := make([]openapi.Space, 0, len(spaces))
	for _, sp := range spaces {
		items = append(items, toAPISpace(sp))
	}
	return openapi.GetSpaces200JSONResponse(openapi.SpaceList{Items: items}), nil
}

// PostSpaces POST /spaces: creates a space; the caller becomes OWNER.
func (h *Handlers) PostSpaces(ctx context.Context, request openapi.PostSpacesRequestObject) (openapi.PostSpacesResponseObject, error) {
	u, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	sp, err := h.Service.Create(ctx, u, createFromRequest(*request.Body))
	if err != nil {
		return nil, mapError(err)
	}
	return openapi.PostSpaces201JSONResponse(toAPISpace(sp)), nil
}

// GetSpace GET /spaces/{spaceId}.
func (h *Handlers) GetSpace(ctx context.Context, request openapi.GetSpaceRequestObject) (openapi.GetSpaceResponseObject, error) {
	u, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	sp, err := h.Service.Get(ctx, u, uuid.UUID(request.SpaceId))
	if err != nil {
		return nil, mapError(err)
	}
	return openapi.GetSpace200JSONResponse(toAPISpace(sp)), nil
}

// PatchSpace PATCH /spaces/{spaceId} (owner only).
func (h *Handlers) PatchSpace(ctx context.Context, request openapi.PatchSpaceRequestObject) (openapi.PatchSpaceResponseObject, error) {
	u, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	sp, err := h.Service.Update(ctx, u, uuid.UUID(request.SpaceId), patchFromRequest(*request.Body))
	if err != nil {
		return nil, mapError(err)
	}
	return openapi.PatchSpace200JSONResponse(toAPISpace(sp)), nil
}

// DeleteSpace DELETE /spaces/{spaceId} (owner only): soft-deletes the space
// and all its pages.
func (h *Handlers) DeleteSpace(ctx context.Context, request openapi.DeleteSpaceRequestObject) (openapi.DeleteSpaceResponseObject, error) {
	u, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.Service.Delete(ctx, u, uuid.UUID(request.SpaceId)); err != nil {
		return nil, mapError(err)
	}
	return openapi.DeleteSpace204Response{}, nil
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

// mapError maps space service errors: invisible resources are 404,
// visible-but-not-editable is 403, slug collisions 409 with details.field,
// malformed slugs and invalid fields 400 (specs/api.md §1.2, §1.6, §2.3).
func mapError(err error) error {
	var invalid validation.Errors
	switch {
	case errors.As(err, &invalid):
		return httpx.ValidationError(invalid)
	case errors.Is(err, ErrNotFound):
		return httpx.ErrNotFound
	case errors.Is(err, ErrForbidden):
		return &httpx.StatusError{
			Status:  http.StatusForbidden,
			Code:    httpx.CodeForbidden,
			Message: "You are not allowed to change this space.",
		}
	case errors.Is(err, ErrSlugTaken):
		return &httpx.StatusError{
			Status:  http.StatusConflict,
			Code:    httpx.CodeConflict,
			Message: "That slug is already in use.",
			Details: map[string]any{"field": "slug"},
		}
	case errors.Is(err, ErrInvalidSlug):
		return httpx.ValidationError(map[string]string{
			"slug": "must match ^[a-z0-9][a-z0-9-]{0,62}$",
		})
	default:
		return err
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
