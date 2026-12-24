package user

// User handlers (specs/api.md §2.8): the admin-only user list, patch and
// password reset. They implement the generated strict-server interface
// (specs/api.md §1.1); service errors are mapped to *httpx.StatusError here
// and only here (standards §5).

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/keyset"
	"github.com/flungster/thicket/apps/api/internal/openapi"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// Handlers implements the OpenAPI strict-server methods for /users.
type Handlers struct {
	Service *Service
	Authn   *auth.Authenticator
	// Gate reports whether setup has run; these endpoints answer
	// 503 SETUP_REQUIRED until it has (specs/api.md §1.2).
	Gate *httpx.SetupGate
}

// NewHandlers builds the user handlers.
func NewHandlers(service *Service, authn *auth.Authenticator, gate *httpx.SetupGate) *Handlers {
	return &Handlers{Service: service, Authn: authn, Gate: gate}
}

// ListUsers GET /users: paginated live users, oldest first.
func (h *Handlers) ListUsers(ctx context.Context, request openapi.ListUsersRequestObject) (openapi.ListUsersResponseObject, error) {
	if err := httpx.GuardSetupErr(h.Gate); err != nil {
		return nil, err
	}
	if _, err := h.Authn.AdminUser(httpx.RequestFrom(ctx)); err != nil {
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
	users, next, err := h.Service.List(ctx, cursor, limit)
	if err != nil {
		return nil, mapError(err)
	}
	items := make([]openapi.User, 0, len(users))
	for _, u := range users {
		items = append(items, auth.ToAPIUser(u))
	}
	resp := openapi.ListUsers200JSONResponse{
		Items: items,
	}
	if next != "" {
		resp.NextCursor = &next
	}
	return resp, nil
}

// PatchUser PATCH /users/{userId}: role, disabled state or display name.
func (h *Handlers) PatchUser(ctx context.Context, request openapi.PatchUserRequestObject) (openapi.PatchUserResponseObject, error) {
	if err := httpx.GuardSetupErr(h.Gate); err != nil {
		return nil, err
	}
	if _, err := h.Authn.AdminUser(httpx.RequestFrom(ctx)); err != nil {
		return nil, err
	}
	body := *request.Body
	in := UpdateInput{}
	if body.Role != nil {
		role := ref.UserRole(*body.Role)
		in.Role = &role
	}
	in.Disabled = body.Disabled
	in.DisplayName = body.DisplayName
	updated, err := h.Service.Update(ctx, uuid.UUID(request.UserId), in)
	if err != nil {
		return nil, mapError(err)
	}
	return openapi.PatchUser200JSONResponse(auth.ToAPIUser(updated)), nil
}

// PostUserPasswordReset POST /users/{userId}/password-reset: sets a
// temporary password (shown once) and revokes the user's sessions.
func (h *Handlers) PostUserPasswordReset(ctx context.Context, request openapi.PostUserPasswordResetRequestObject) (openapi.PostUserPasswordResetResponseObject, error) {
	if err := httpx.GuardSetupErr(h.Gate); err != nil {
		return nil, err
	}
	if _, err := h.Authn.AdminUser(httpx.RequestFrom(ctx)); err != nil {
		return nil, err
	}
	temp, err := h.Service.ResetPassword(ctx, uuid.UUID(request.UserId))
	if err != nil {
		return nil, mapError(err)
	}
	return openapi.PostUserPasswordReset200JSONResponse(
		openapi.PasswordResetResponse{TemporaryPassword: temp}), nil
}

// mapError maps service errors onto the envelope (specs/api.md §1.2).
func mapError(err error) error {
	var invalid validation.Errors
	switch {
	case errors.As(err, &invalid):
		return httpx.ValidationError(invalid)
	case errors.Is(err, ErrNotFound):
		return httpx.ErrNotFound
	case errors.Is(err, ErrLastAdmin):
		return &httpx.StatusError{
			Status:  http.StatusConflict,
			Code:    httpx.CodeConflict,
			Message: "This is the last active admin and cannot be demoted or disabled.",
		}
	case errors.Is(err, keyset.ErrInvalid):
		return httpx.ValidationError(map[string]string{"cursor": "invalid"})
	default:
		return err
	}
}
