package auth

// Auth handlers (specs/api.md §2.1, §2.2): login/logout and the current
// user's own profile. They implement the generated strict-server interface
// (specs/api.md §1.1, M2-T00); service errors are mapped to *httpx.StatusError
// here and only here (standards §5).

import (
	"context"
	"errors"
	"net/http"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/openapi"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// maxLoginIdentifierLen is the openapi LoginRequest.login maxLength. The code
// generator does not enforce it, and an oversized identifier would be stored
// as a limiter key (R5-F21).
const maxLoginIdentifierLen = 320

// Handlers implements the OpenAPI strict-server methods for /auth and /me.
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
// 401 covers unknown user, wrong password and disabled user. The identifier
// is length-bounded before it reaches the limiter (R5-F21).
func (h *Handlers) PostLogin(ctx context.Context, request openapi.PostLoginRequestObject) (openapi.PostLoginResponseObject, error) {
	req := request.Body

	// The identifier becomes a limiter key, so bound it before the limiter
	// can store an oversized one (R5-F21).
	fields := validation.Errors{}
	fields.Length("login", req.Login, 0, maxLoginIdentifierLen)
	if err := fields.Err(); err != nil {
		return nil, httpx.ValidationError(fields)
	}

	if !h.Limiter.AllowLogin(httpx.ClientIP(httpx.RequestFrom(ctx)), req.Login) {
		return nil, rateLimited()
	}
	user, err := h.Service.Login(ctx, req.Login, req.Password)
	if err != nil {
		return nil, mapError(err)
	}
	return h.login(ctx, user)
}

// login mints a session and returns the user with the session cookie.
// The session named by the request's cookie is revoked: logging in ends
// the previous session (specs/api.md §1.5).
func (h *Handlers) login(ctx context.Context, user User) (openapi.PostLoginResponseObject, error) {
	r := httpx.RequestFrom(ctx)
	token, _, err := h.Service.CreateSession(ctx, user.ID, r.UserAgent(), httpx.ClientAddr(r))
	if err != nil {
		return nil, err
	}
	h.Service.RevokeCookieSession(ctx, r)
	return loginResponse{
		PostLogin200JSONResponse: openapi.PostLogin200JSONResponse(ToAPIUser(user)),
		cookie:                   SessionCookie(token, SecureCookies(r)),
	}, nil
}

// loginResponse is the generated login response carrying the session cookie.
type loginResponse struct {
	openapi.PostLogin200JSONResponse
	cookie *http.Cookie
}

func (r loginResponse) VisitPostLoginResponse(w http.ResponseWriter) error {
	http.SetCookie(w, r.cookie)
	return r.PostLogin200JSONResponse.VisitPostLoginResponse(w)
}

// PostLogout POST /auth/logout.
func (h *Handlers) PostLogout(ctx context.Context, _ openapi.PostLogoutRequestObject) (openapi.PostLogoutResponseObject, error) {
	if err := httpx.GuardSetupErr(h.Gate); err != nil {
		return nil, err
	}
	r := httpx.RequestFrom(ctx)
	if _, err := h.Authn.User(r); err != nil {
		return nil, httpx.ErrUnauthenticated
	}
	if token, err := TokenFromRequest(r); err == nil {
		if sess, err := h.Service.Authenticate(ctx, token); err == nil {
			_ = h.Service.Revoke(ctx, sess.ID)
		}
	}
	return logoutResponse{cookie: ClearedSessionCookie()}, nil
}

// logoutResponse is the generated logout response carrying the expired cookie.
type logoutResponse struct {
	openapi.PostLogout204Response
	cookie *http.Cookie
}

func (r logoutResponse) VisitPostLogoutResponse(w http.ResponseWriter) error {
	http.SetCookie(w, r.cookie)
	return r.PostLogout204Response.VisitPostLogoutResponse(w)
}

// GetMe GET /me.
func (h *Handlers) GetMe(ctx context.Context, _ openapi.GetMeRequestObject) (openapi.GetMeResponseObject, error) {
	if err := httpx.GuardSetupErr(h.Gate); err != nil {
		return nil, err
	}
	u, err := h.Authn.User(httpx.RequestFrom(ctx))
	if err != nil {
		return nil, httpx.ErrUnauthenticated
	}
	name, err := h.Service.WorkspaceName(ctx)
	if err != nil {
		return nil, err
	}
	base := ToAPIUser(u)
	return openapi.GetMe200JSONResponse{
		Id:            base.Id,
		Email:         base.Email,
		Username:      base.Username,
		DisplayName:   base.DisplayName,
		Role:          openapi.MeRole(base.Role),
		Disabled:      base.Disabled,
		CreatedAt:     base.CreatedAt,
		LastLoginAt:   base.LastLoginAt,
		WorkspaceName: name,
	}, nil
}

// PatchMe PATCH /me.
func (h *Handlers) PatchMe(ctx context.Context, request openapi.PatchMeRequestObject) (openapi.PatchMeResponseObject, error) {
	if err := httpx.GuardSetupErr(h.Gate); err != nil {
		return nil, err
	}
	u, err := h.Authn.User(httpx.RequestFrom(ctx))
	if err != nil {
		return nil, httpx.ErrUnauthenticated
	}
	updated, err := h.Service.SetDisplayName(ctx, u.ID, request.Body.DisplayName)
	if err != nil {
		return nil, mapError(err)
	}
	return openapi.PatchMe200JSONResponse(ToAPIUser(updated)), nil
}

// PostMePassword POST /me/password: verifies the current password and
// revokes every other session. Rate limited like login (specs/api.md §1.5:
// 5/min per IP, 10/hour per account identifier, in its own buckets).
func (h *Handlers) PostMePassword(ctx context.Context, request openapi.PostMePasswordRequestObject) (openapi.PostMePasswordResponseObject, error) {
	if err := httpx.GuardSetupErr(h.Gate); err != nil {
		return nil, err
	}
	u, err := h.Authn.User(httpx.RequestFrom(ctx))
	if err != nil {
		return nil, httpx.ErrUnauthenticated
	}
	if !h.Limiter.AllowPasswordChange(httpx.ClientIP(httpx.RequestFrom(ctx)), u.Email) {
		return nil, rateLimited()
	}
	req := request.Body
	if err := h.Service.ChangePassword(ctx, u.ID, req.CurrentPassword, req.NewPassword); err != nil {
		return nil, mapError(err)
	}
	// Keep the current session, revoke all others.
	if token, err := TokenFromRequest(httpx.RequestFrom(ctx)); err == nil {
		if sess, err := h.Service.Authenticate(ctx, token); err == nil {
			if err := h.Service.RevokeAllExcept(ctx, u.ID, sess.ID); err != nil {
				return nil, err
			}
		}
	}
	return openapi.PostMePassword204Response{}, nil
}

// rateLimited is the 429 every §1.5 rate-limited endpoint answers with
// (specs/api.md §1.2: RATE_LIMITED plus Retry-After).
func rateLimited() error {
	return &httpx.StatusError{
		Status:  http.StatusTooManyRequests,
		Code:    httpx.CodeRateLimited,
		Message: "Too many attempts. Try again later.",
		Headers: http.Header{"Retry-After": []string{"60"}},
	}
}

// mapError maps auth service errors: invalid fields are 400, bad credentials
// the single 401 of specs/api.md §2.2; anything else becomes 500 INTERNAL.
func mapError(err error) error {
	var invalid validation.Errors
	switch {
	case errors.As(err, &invalid):
		return httpx.ValidationError(invalid)
	case errors.Is(err, ErrInvalidCredentials):
		return &httpx.StatusError{
			Status:  http.StatusUnauthorized,
			Code:    httpx.CodeUnauthenticated,
			Message: "Email or password is incorrect.",
		}
	default:
		return err
	}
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
