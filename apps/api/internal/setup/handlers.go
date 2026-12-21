package setup

// Setup handlers (specs/api.md §2.2): first-start setup. Errors map to the
// envelope here and only here (Q-009=B, R1-F20).

import (
	"errors"
	"net/http"
	"unicode/utf8"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/openapi"
)

// Handlers implements the OpenAPI interface methods for /setup.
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
func (h *Handlers) GetSetup(w http.ResponseWriter, r *http.Request) {
	required, err := h.Service.Required(r.Context())
	if err != nil {
		httpx.WriteInternal(w)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, openapi.SetupStatus{Required: required})
}

// PostSetup POST /setup: creates the admin, sets workspace.name, generates
// secrets and logs the caller in. 409 SETUP_COMPLETE once any user exists.
func (h *Handlers) PostSetup(w http.ResponseWriter, r *http.Request) {
	var req openapi.PostSetupJSONRequestBody
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	fields := map[string]string{}
	if req.WorkspaceName == "" || utf8.RuneCountInString(req.WorkspaceName) > 100 {
		fields["workspaceName"] = "must be 1-100 characters"
	}
	if req.DisplayName == "" || utf8.RuneCountInString(req.DisplayName) > 100 {
		fields["displayName"] = "must be 1-100 characters"
	}
	if utf8.RuneCountInString(req.Password) < auth.MinPasswordLength || utf8.RuneCountInString(req.Password) > auth.MaxPasswordLength {
		fields["password"] = "must be 10-256 characters"
	}
	if len(fields) > 0 {
		httpx.WriteValidationFailed(w, fields)
		return
	}

	id, err := h.Service.Run(r.Context(), Input{
		WorkspaceName: req.WorkspaceName,
		Email:         string(req.Email),
		Username:      req.Username,
		DisplayName:   req.DisplayName,
		Password:      req.Password,
	})
	if err != nil {
		switch {
		case errors.Is(err, ErrComplete):
			httpx.WriteError(w, http.StatusConflict, httpx.CodeSetupComplete,
				"Setup has already been completed.", nil)
		case errors.Is(err, auth.ErrInvalidCredentials):
			httpx.WriteValidationFailed(w, map[string]string{"password": "must be 10-256 characters"})
		default:
			httpx.WriteInternal(w)
		}
		return
	}

	user, err := h.Auth.GetUser(r.Context(), id)
	if err != nil {
		httpx.WriteInternal(w)
		return
	}
	if h.Gate != nil {
		h.Gate.MarkDone()
	}
	// Log the new admin straight in, like the old combined handler did.
	token, sess, err := h.Auth.CreateSession(r.Context(), user.ID, r.UserAgent(), httpx.ClientAddr(r))
	if err != nil {
		httpx.WriteInternal(w)
		return
	}
	auth.SetSessionCookie(w, token, sess.ExpiresAt, auth.SecureCookies(r))
	httpx.WriteJSON(w, http.StatusCreated, auth.ToAPIUser(user))
}