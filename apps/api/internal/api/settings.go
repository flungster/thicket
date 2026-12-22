package api

// Settings endpoints (M3-T07b, specs/api.md §2.7): admin-only read and
// update of the non-secret settings. They live in the api package because
// the setting package cannot import auth (auth uses setting; a handler in
// setting would close the import cycle).

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/openapi"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// GetSettings GET /settings: every non-secret key with defaults applied.
func (s *Server) GetSettings(ctx context.Context, _ openapi.GetSettingsRequestObject) (openapi.GetSettingsResponseObject, error) {
	if err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	values, err := s.settingsService.Effective(ctx)
	if err != nil {
		return nil, fmt.Errorf("effective settings: %w", err)
	}
	return openapi.GetSettings200JSONResponse(values), nil
}

// UpdateSettings PATCH /settings: validates the whole batch, then writes it
// and returns the full settings.
func (s *Server) UpdateSettings(ctx context.Context, request openapi.UpdateSettingsRequestObject) (openapi.UpdateSettingsResponseObject, error) {
	if err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	if request.Body == nil {
		return nil, &httpx.StatusError{
			Status:  http.StatusBadRequest,
			Code:    httpx.CodeValidationFailed,
			Message: "A settings object is required.",
		}
	}
	if err := s.settingsService.SetMany(ctx, *request.Body); err != nil {
		var invalid validation.Errors
		if errors.As(err, &invalid) {
			return nil, &httpx.StatusError{
				Status:  http.StatusBadRequest,
				Code:    httpx.CodeValidationFailed,
				Message: invalid.Error(),
			}
		}
		return nil, fmt.Errorf("set settings: %w", err)
	}
	values, err := s.settingsService.Effective(ctx)
	if err != nil {
		return nil, fmt.Errorf("effective settings: %w", err)
	}
	return openapi.UpdateSettings200JSONResponse(values), nil
}

// requireAdmin runs the setup gate, resolves the caller and enforces the
// admin role (specs/api.md §2.7).
func (s *Server) requireAdmin(ctx context.Context) error {
	if err := httpx.GuardSetupErr(s.authHandlers.Gate); err != nil {
		return err
	}
	u, err := s.authHandlers.Authn.User(httpx.RequestFrom(ctx))
	if err != nil {
		return httpx.ErrUnauthenticated
	}
	if u.Role != ref.UserRoleAdmin {
		return &httpx.StatusError{
			Status:  http.StatusForbidden,
			Code:    httpx.CodeForbidden,
			Message: "Admins only.",
		}
	}
	return nil
}
