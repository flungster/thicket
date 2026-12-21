// Package api implements the generated OpenAPI server interface
// (packages/api-schema/openapi.yaml). Handlers decode via the generated
// types and never hand-parse JSON (specs/api.md §1.1); business logic lives
// in internal/auth, internal/setup and the other domain packages.
package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/setup"
)

// Deps are the collaborators the API server needs.
type Deps struct {
	Auth          *auth.Service
	Authenticator *auth.Authenticator
	Limiter       *auth.LoginLimiter
	Setup         *setup.Service
	// SetupGate reports whether setup has run; authenticated endpoints
	// answer 503 SETUP_REQUIRED until it has (specs/api.md §1.2).
	SetupGate *SetupGate
}

// Server implements ServerInterface.
type Server struct {
	deps Deps
}

// NewServer returns the API server with its collaborators.
func NewServer(deps Deps) *Server { return &Server{deps: deps} }

// Handler returns the strict-server chi handler for mounting under /api/v1.
// The router carries the JSON error envelope for unmatched paths.
func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) { httpx.WriteNotFound(w) })
	return HandlerFromMux(s, r)
}

// --- setup (#2.2) ---

// GetSetup GET /setup.
func (s *Server) GetSetup(w http.ResponseWriter, r *http.Request) {
	required, err := s.deps.Setup.Required(r.Context())
	if err != nil {
		httpx.WriteInternal(w)
		return
	}
	writeJSON(w, http.StatusOK, SetupStatus{Required: required})
}

// PostSetup POST /setup: creates the admin, sets workspace.name, generates
// secrets and logs the caller in. 409 SETUP_COMPLETE once any user exists.
func (s *Server) PostSetup(w http.ResponseWriter, r *http.Request) {
	var req PostSetupJSONRequestBody
	if err := decodeJSON(w, r, &req); err != nil {
		return
	}
	fields := map[string]string{}
	if req.WorkspaceName == "" || len(req.WorkspaceName) > 100 {
		fields["workspaceName"] = "must be 1-100 characters"
	}
	if req.DisplayName == "" || len(req.DisplayName) > 100 {
		fields["displayName"] = "must be 1-100 characters"
	}
	if len(req.Password) < auth.MinPasswordLength || len(req.Password) > auth.MaxPasswordLength {
		fields["password"] = "must be 10-256 characters"
	}
	if len(fields) > 0 {
		httpx.WriteValidationFailed(w, fields)
		return
	}

	id, err := s.deps.Setup.Run(r.Context(), setup.Input{
		WorkspaceName: req.WorkspaceName,
		Email:         string(req.Email),
		Username:      req.Username,
		DisplayName:   req.DisplayName,
		Password:      req.Password,
	})
	if err != nil {
		switch {
		case errors.Is(err, setup.ErrComplete):
			httpx.WriteError(w, http.StatusConflict, httpx.CodeSetupComplete,
				"Setup has already been completed.", nil)
		case errors.Is(err, auth.ErrInvalidCredentials):
			httpx.WriteValidationFailed(w, map[string]string{"password": "must be 10-256 characters"})
		default:
			httpx.WriteInternal(w)
		}
		return
	}

	user, err := s.deps.Auth.GetUser(r.Context(), id)
	if err != nil {
		httpx.WriteInternal(w)
		return
	}
	if s.deps.SetupGate != nil {
		s.deps.SetupGate.MarkDone()
	}
	s.login(w, r, user, http.StatusCreated)
}

// --- auth (#2.2) ---

// PostLogin POST /auth/login. Rate limited per IP and identifier; the same
// 401 covers unknown user, wrong password and disabled user.
func (s *Server) PostLogin(w http.ResponseWriter, r *http.Request) {
	var req PostLoginJSONRequestBody
	if err := decodeJSON(w, r, &req); err != nil {
		return
	}
	if req.Login == "" || req.Password == "" {
		httpx.WriteValidationFailed(w, map[string]string{"login": "required", "password": "required"})
		return
	}
	if !s.deps.Limiter.AllowLogin(httpx.ClientIP(r), req.Login) {
		writeRateLimited(w)
		return
	}
	user, err := s.deps.Auth.Login(r.Context(), req.Login, req.Password)
	if err != nil {
		if errors.Is(err, auth.ErrInvalidCredentials) {
			httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthenticated,
				"Email or password is incorrect.", nil)
			return
		}
		httpx.WriteInternal(w)
		return
	}
	s.login(w, r, user, http.StatusOK)
}

// login mints a session, sets the cookie and returns the user with status.
func (s *Server) login(w http.ResponseWriter, r *http.Request, user auth.User, status int) {
	token, sess, err := s.deps.Auth.CreateSession(r.Context(), user.ID, r.UserAgent(), httpx.ClientAddr(r))
	if err != nil {
		httpx.WriteInternal(w)
		return
	}
	auth.SetSessionCookie(w, token, sess.ExpiresAt, auth.SecureCookies(r))
	writeJSON(w, status, toAPIUser(user))
}

// PostLogout POST /auth/logout.
func (s *Server) PostLogout(w http.ResponseWriter, r *http.Request) {
	if !s.guardSetup(w, r) {
		return
	}
	if _, ok := s.user(w, r); !ok {
		return
	}
	if sess, err := s.currentSession(r); err == nil {
		_ = s.deps.Auth.Revoke(r.Context(), sess.ID)
	}
	auth.ClearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

// GetMe GET /me.
func (s *Server) GetMe(w http.ResponseWriter, r *http.Request) {
	if !s.guardSetup(w, r) {
		return
	}
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, toAPIUser(u))
}

// PatchMe PATCH /me.
func (s *Server) PatchMe(w http.ResponseWriter, r *http.Request) {
	if !s.guardSetup(w, r) {
		return
	}
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	var req PatchMeJSONRequestBody
	if err := decodeJSON(w, r, &req); err != nil {
		return
	}
	if req.DisplayName == "" || len(req.DisplayName) > 100 {
		httpx.WriteValidationFailed(w, map[string]string{"displayName": "must be 1-100 characters"})
		return
	}
	updated, err := s.deps.Auth.SetDisplayName(r.Context(), u.ID, req.DisplayName)
	if err != nil {
		httpx.WriteInternal(w)
		return
	}
	writeJSON(w, http.StatusOK, toAPIUser(updated))
}

// PostMePassword POST /me/password: verifies the current password and
// revokes every other session.
func (s *Server) PostMePassword(w http.ResponseWriter, r *http.Request) {
	if !s.guardSetup(w, r) {
		return
	}
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	var req PostMePasswordJSONRequestBody
	if err := decodeJSON(w, r, &req); err != nil {
		return
	}
	if len(req.NewPassword) < auth.MinPasswordLength || len(req.NewPassword) > auth.MaxPasswordLength {
		httpx.WriteValidationFailed(w, map[string]string{"newPassword": "must be 10-256 characters"})
		return
	}
	if err := s.deps.Auth.ChangePassword(r.Context(), u.ID, req.CurrentPassword, req.NewPassword); err != nil {
		if errors.Is(err, auth.ErrInvalidCredentials) {
			httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthenticated,
				"Email or password is incorrect.", nil)
			return
		}
		httpx.WriteInternal(w)
		return
	}
	// Keep the current session, revoke all others.
	if token, err := auth.TokenFromRequest(r); err == nil {
		if sess, err := s.deps.Auth.Authenticate(r.Context(), token); err == nil {
			if err := s.deps.Auth.RevokeAllExcept(r.Context(), u.ID, sess.ID); err != nil {
				httpx.WriteInternal(w)
				return
			}
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// guardSetup answers 503 SETUP_REQUIRED on authenticated endpoints until
// setup has run (specs/api.md §1.2).
func (s *Server) guardSetup(w http.ResponseWriter, r *http.Request) bool {
	if s.deps.SetupGate != nil && !s.deps.SetupGate.Done() {
		httpx.WriteError(w, http.StatusServiceUnavailable, httpx.CodeSetupRequired,
			"Setup has not been completed yet.", nil)
		return false
	}
	return true
}

// user resolves the caller; on failure it has written the response.
func (s *Server) user(w http.ResponseWriter, r *http.Request) (auth.User, bool) {
	u, err := s.deps.Authenticator.User(r)
	if err != nil {
		writeUnauthenticated(w)
		return auth.User{}, false
	}
	return u, true
}

// currentSession resolves the caller's live session, if any.
func (s *Server) currentSession(r *http.Request) (auth.Session, error) {
	token, err := auth.TokenFromRequest(r)
	if err != nil {
		return auth.Session{}, err
	}
	return s.deps.Auth.Authenticate(r.Context(), token)
}

// --- helpers ---

func writeJSON(w http.ResponseWriter, status int, v any) {
	httpx.WriteJSON(w, status, v)
}

func writeUnauthenticated(w http.ResponseWriter) {
	httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthenticated, "Sign in to continue.", nil)
}

func writeRateLimited(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "60")
	httpx.WriteError(w, http.StatusTooManyRequests, httpx.CodeRateLimited,
		"Too many attempts. Try again later.", nil)
}

// decodeJSON decodes the request body into v or writes 400 VALIDATION_FAILED.
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := dec.Decode(v); err != nil {
		httpx.WriteValidationFailed(w, map[string]string{"body": "invalid JSON"})
		return errors.New("decode: " + err.Error())
	}
	return nil
}

func toAPIUser(u auth.User) User {
	return User{
		Id:          openapi_types.UUID(u.ID),
		Email:       openapi_types.Email(u.Email),
		Username:    u.Username,
		DisplayName: u.DisplayName,
		Role:        UserRole(u.Role),
		Disabled:    u.Disabled,
		CreatedAt:   u.CreatedAt.UTC(),
		LastLoginAt: ptrUTC(u.LastLoginAt),
	}
}

func ptrUTC(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}
