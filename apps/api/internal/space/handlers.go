package space

// Space handlers (specs/api.md §2.3). They implement the generated
// strict-server interface (specs/api.md §1.1, M2-T00); service errors are
// mapped to *httpx.StatusError here and only here (standards §5).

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

// GetSpaceMembers GET /spaces/{spaceId}/members: the member list; usernames
// are included for every reader of the space (Q-029 #6; the service decides).
func (h *Handlers) GetSpaceMembers(ctx context.Context, request openapi.GetSpaceMembersRequestObject) (openapi.GetSpaceMembersResponseObject, error) {
	u, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	members, err := h.Service.ListMembers(ctx, u, uuid.UUID(request.SpaceId))
	if err != nil {
		return nil, mapError(err)
	}
	items := make([]openapi.SpaceMember, 0, len(members))
	for _, m := range members {
		items = append(items, toAPISpaceMember(m))
	}
	return openapi.GetSpaceMembers200JSONResponse(openapi.SpaceMemberList{Items: items}), nil
}

// GetSpaceMemberCandidates GET /spaces/{spaceId}/member-candidates (owner
// only): active users who are not yet members, paginated.
func (h *Handlers) GetSpaceMemberCandidates(ctx context.Context, request openapi.GetSpaceMemberCandidatesRequestObject) (openapi.GetSpaceMemberCandidatesResponseObject, error) {
	u, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	limit := 0
	if request.Params.Limit != nil {
		limit = *request.Params.Limit
	}
	cursor := ""
	if request.Params.Cursor != nil {
		cursor = *request.Params.Cursor
	}
	candidates, next, err := h.Service.MemberCandidates(ctx, u, uuid.UUID(request.SpaceId), cursor, limit)
	if err != nil {
		return nil, mapError(err)
	}
	items := make([]openapi.MemberCandidate, 0, len(candidates))
	for _, c := range candidates {
		items = append(items, openapi.MemberCandidate{
			Id:          openapi_types.UUID(c.ID),
			Username:    c.Username,
			DisplayName: c.DisplayName,
		})
	}
	resp := openapi.GetSpaceMemberCandidates200JSONResponse(
		openapi.MemberCandidateList{Items: items})
	if next != "" {
		resp.NextCursor = &next
	}
	return resp, nil
}

// PutSpaceMember PUT /spaces/{spaceId}/members/{userId} (owner only): sets
// the user's role, adding them when new.
func (h *Handlers) PutSpaceMember(ctx context.Context, request openapi.PutSpaceMemberRequestObject) (openapi.PutSpaceMemberResponseObject, error) {
	u, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	m, err := h.Service.SetMemberRole(ctx, u, uuid.UUID(request.SpaceId),
		uuid.UUID(request.UserId), ref.SpaceRole(request.Body.Role))
	if err != nil {
		return nil, mapError(err)
	}
	return openapi.PutSpaceMember200JSONResponse(toAPISpaceMember(m)), nil
}

// DeleteSpaceMember DELETE /spaces/{spaceId}/members/{userId} (owner only).
func (h *Handlers) DeleteSpaceMember(ctx context.Context, request openapi.DeleteSpaceMemberRequestObject) (openapi.DeleteSpaceMemberResponseObject, error) {
	u, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.Service.RemoveMember(ctx, u, uuid.UUID(request.SpaceId), uuid.UUID(request.UserId)); err != nil {
		return nil, mapError(err)
	}
	return openapi.DeleteSpaceMember204Response{}, nil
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
	case errors.Is(err, ErrLastOwner):
		return &httpx.StatusError{
			Status:  http.StatusConflict,
			Code:    httpx.CodeConflict,
			Message: "A space must keep an active owner.",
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

// toAPISpaceMember maps a member; the username always rides along now
// (Q-029 #6), but stays omitted when the service left it empty.
func toAPISpaceMember(m Member) openapi.SpaceMember {
	out := openapi.SpaceMember{
		Role: openapi.SpaceMemberRole(m.Role),
	}
	out.User.Id = openapi_types.UUID(m.ID)
	out.User.DisplayName = m.DisplayName
	if m.Username != "" {
		out.User.Username = &m.Username
	}
	return out
}
