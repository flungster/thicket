package auth

// Auth handlers (specs/api.md §2.1, §2.2): login/logout and the current
// user's own profile. Errors map to the envelope here and only here
// (Q-009=B, R1-F20).

import (
	"errors"
	"net/http"
	"time"
	"unicode/utf8"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/openapi"
)

// Handlers implements the OpenAPI interface methods for /auth and /me.
type Handlers struct {
	Service *Service
	Authn   *Authenticator
	Limiter *LoginLimiter
	// Gate reports whether setup has run; these endpoints answer
	// 503 SETUP_REQUIRED until it has (specs/api.md §1.2).
	Gate *httpx.SetupGate
}

// NewHandlers builds the auth handlers.
func NewHandlers(service *Service, authn *Authenticator, limiter *LoginLimiter, gate *httpx.SetupGate) *Handlers {
	return &Handlers{Service: service, Authn: authn, Limiter: limiter, Gate: gate}
}

// PostLogin POST /auth/login. Rate limited per IP and identifier; the same
// 401 covers unknown user, wrong password and disabled user.
func (h *Handlers) PostLogin(w http.ResponseWriter, r *http.Request) {
	var req openapi.PostLoginJSONRequestBody
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	if req.Login == "" || req.Password == "" {
		httpx.WriteValidationFailed(w, map[string]string{"login": "required", "password": "required"})
		return
	}
	if !h.Limiter.AllowLogin(httpx.ClientIP(r), req.Login) {
		writeRateLimited(w)
		return
	}
	user, err := h.Service.Login(r.Context(), req.Login, req.Password)
	if err != nil {
		writeError(w, err)
		return
	}
	h.login(w, r, user, http.StatusOK)
}

// login mints a session, sets the cookie and returns the user with status.
func (h *Handlers) login(w http.ResponseWriter, r *http.Request, user User, status int) {
	token, sess, err := h.Service.CreateSession(r.Context(), user.ID, r.UserAgent(), httpx.ClientAddr(r))
	if err != nil {
		httpx.WriteInternal(w)
		return
	}
	SetSessionCookie(w, token, sess.ExpiresAt, SecureCookies(r))
	httpx.WriteJSON(w, status, ToAPIUser(user))
}

// PostLogout POST /auth/logout.
func (h *Handlers) PostLogout(w http.ResponseWriter, r *http.Request) {
	if !httpx.GuardSetup(w, h.Gate) {
		return
	}
	if _, ok := RequireUser(w, r, h.Authn); !ok {
		return
	}
	if token, err := TokenFromRequest(r); err == nil {
		if sess, err := h.Service.Authenticate(r.Context(), token); err == nil {
			_ = h.Service.Revoke(r.Context(), sess.ID)
		}
	}
	ClearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

// GetMe GET /me.
func (h *Handlers) GetMe(w http.ResponseWriter, r *http.Request) {
	if !httpx.GuardSetup(w, h.Gate) {
		return
	}
	u, ok := RequireUser(w, r, h.Authn)
	if !ok {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, ToAPIUser(u))
}

// PatchMe PATCH /me.
func (h *Handlers) PatchMe(w http.ResponseWriter, r *http.Request) {
	if !httpx.GuardSetup(w, h.Gate) {
		return
	}
	u, ok := RequireUser(w, r, h.Authn)
	if !ok {
		return
	}
	var req openapi.PatchMeJSONRequestBody
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	if req.DisplayName == "" || utf8.RuneCountInString(req.DisplayName) > 100 {
		httpx.WriteValidationFailed(w, map[string]string{"displayName": "must be 1-100 characters"})
		return
	}
	updated, err := h.Service.SetDisplayName(r.Context(), u.ID, req.DisplayName)
	if err != nil {
		writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, ToAPIUser(updated))
}

// PostMePassword POST /me/password: verifies the current password and
// revokes every other session.
func (h *Handlers) PostMePassword(w http.ResponseWriter, r *http.Request) {
	if !httpx.GuardSetup(w, h.Gate) {
		return
	}
	u, ok := RequireUser(w, r, h.Authn)
	if !ok {
		return
	}
	var req openapi.PostMePasswordJSONRequestBody
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	if utf8.RuneCountInString(req.NewPassword) < MinPasswordLength || utf8.RuneCountInString(req.NewPassword) > MaxPasswordLength {
		httpx.WriteValidationFailed(w, map[string]string{"newPassword": "must be 10-256 characters"})
		return
	}
	if err := h.Service.ChangePassword(r.Context(), u.ID, req.CurrentPassword, req.NewPassword); err != nil {
		writeError(w, err)
		return
	}
	// Keep the current session, revoke all others.
	if token, err := TokenFromRequest(r); err == nil {
		if sess, err := h.Service.Authenticate(r.Context(), token); err == nil {
			if err := h.Service.RevokeAllExcept(r.Context(), u.ID, sess.ID); err != nil {
				httpx.WriteInternal(w)
				return
			}
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// writeError maps auth service errors to the envelope: bad credentials
// are the single 401 of specs/api.md §2.2.
func writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInvalidCredentials):
		httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthenticated,
			"Email or password is incorrect.", nil)
	default:
		httpx.WriteInternal(w)
	}
}

func writeRateLimited(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "60")
	httpx.WriteError(w, http.StatusTooManyRequests, httpx.CodeRateLimited,
		"Too many attempts. Try again later.", nil)
}

// ToAPIUser maps a user to its API representation. Exported for the setup
// handler, which logs the new admin in.
func ToAPIUser(u User) openapi.User {
	return openapi.User{
		Id:          openapi_types.UUID(u.ID),
		Email:       openapi_types.Email(u.Email),
		Username:    u.Username,
		DisplayName: u.DisplayName,
		Role:        openapi.UserRole(u.Role),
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