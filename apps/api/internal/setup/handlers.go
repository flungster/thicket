package setup

// Setup handlers (specs/api.md §2.2): first-start setup. They implement the
// generated strict-server interface (specs/api.md §1.1, M2-T00); service
// errors are mapped to *httpx.StatusError here and only here
// (Q-009=B, R1-F20).

import (
	"context"
	"errors"
	"net/http"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/openapi"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// Handlers implements the OpenAPI strict-server methods for /setup.
type Handlers struct {
	Service *Service
	// Auth mints the session for the user setup creates.
	Auth *auth.Service
	// Gate is marked done when setup completes.
	Gate *httpx.SetupGate
}

// NewHandlers builds the setup handlers.
func NewHandlers(service *Service, authSvc *auth.Service, gate *httpx.SetupGate) *Handlers {
	return &Handlers{Service: service, Auth: authSvc, Gate: gate}
}

// GetSetup GET /setup.
func (h *Handlers) GetSetup(ctx context.Context, _ openapi.GetSetupRequestObject) (openapi.GetSetupResponseObject, error) {
	required, err := h.Service.Required(ctx)
	if err != nil {
		return nil, err
	}
	return openapi.GetSetup200JSONResponse(openapi.SetupStatus{Required: required}), nil
}

// PostSetup POST /setup: creates the admin, sets workspace.name, generates
// secrets and logs the caller in. 409 SETUP_COMPLETE once any user exists.
func (h *Handlers) PostSetup(ctx context.Context, request openapi.PostSetupRequestObject) (openapi.PostSetupResponseObject, error) {
	req := request.Body
	id, err := h.Service.Run(ctx, Input{
		WorkspaceName: req.WorkspaceName,
		Email:         string(req.Email),
		Username:      req.Username,
		DisplayName:   req.DisplayName,
		Password:      req.Password,
	})
	if err != nil {
		return nil, mapError(err)
	}

	user, err := h.Auth.GetUser(ctx, id)
	if err != nil {
		return nil, err
	}
	if h.Gate != nil {
		h.Gate.MarkDone()
	}
	// Log the new admin straight in, like the old combined handler did.
	r := httpx.RequestFrom(ctx)
	token, sess, err := h.Auth.CreateSession(ctx, user.ID, r.UserAgent(), httpx.ClientAddr(r))
	if err != nil {
		return nil, err
	}
	return setupResponse{
		PostSetup201JSONResponse: openapi.PostSetup201JSONResponse(auth.ToAPIUser(user)),
		cookie:                   auth.SessionCookie(token, sess.ExpiresAt, auth.SecureCookies(r)),
	}, nil
}

// setupResponse is the generated setup response carrying the session cookie.
type setupResponse struct {
	openapi.PostSetup201JSONResponse
	cookie *http.Cookie
}

func (r setupResponse) VisitPostSetupResponse(w http.ResponseWriter) error {
	http.SetCookie(w, r.cookie)
	return r.PostSetup201JSONResponse.VisitPostSetupResponse(w)
}

// mapError maps setup service errors to the envelope (specs/api.md §2.2).
func mapError(err error) error {
	var invalid validation.Errors
	switch {
	case errors.As(err, &invalid):
		return httpx.ValidationError(invalid)
	case errors.Is(err, ErrComplete):
		return &httpx.StatusError{
			Status:  http.StatusConflict,
			Code:    httpx.CodeSetupComplete,
			Message: "Setup has already been completed.",
		}
	default:
		return err
	}
}
