package signup

// Signup handlers (specs/api.md §2.8): the public signup-info probe and the
// signup itself. They implement the generated strict-server interface
// (specs/api.md §1.1). Signup is rate-limited like login (specs/api.md §1.5:
// 5/min per IP, 10/hour per account identifier) and signs the new user in
// with the session cookie.

import (
	"context"
	"errors"
	"net/http"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/openapi"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// SignupError is the one message every invalid invite state shares
// (specs/api.md §2.8, Q-021 #11); DISABLED reports the same shape.
const SignupError = "Signup is not available."

// maxSignupUsernameLen is the openapi SignupRequest.username maxLength. The
// generator does not enforce it, and an oversized username would be stored as
// a limiter key (R5-F21). The service regex still checks the format.
const maxSignupUsernameLen = 40

// Handlers implements the OpenAPI strict-server methods for /auth/signup*.
type Handlers struct {
	Service *Service
	Authn   *auth.Authenticator
	// Limiter guards signup abuse like login (specs/api.md §1.5).
	Limiter *auth.LoginLimiter
	// Gate reports whether setup has run; the endpoints answer
	// 503 SETUP_REQUIRED until it has (specs/api.md §1.2).
	Gate *httpx.SetupGate
}

// NewHandlers builds the signup handlers.
func NewHandlers(service *Service, authn *auth.Authenticator, limiter *auth.LoginLimiter, gate *httpx.SetupGate) *Handlers {
	return &Handlers{Service: service, Authn: authn, Limiter: limiter, Gate: gate}
}

// GetSignupInfo GET /auth/signup-info: the signup mode and the validity of
// the invite given, if any. Public; before setup answers 503.
func (h *Handlers) GetSignupInfo(ctx context.Context, request openapi.GetSignupInfoRequestObject) (openapi.GetSignupInfoResponseObject, error) {
	if err := httpx.GuardSetupErr(h.Gate); err != nil {
		return nil, err
	}
	mode, err := h.Service.Mode(ctx)
	if err != nil {
		return nil, err
	}
	resp := openapi.GetSignupInfo200JSONResponse(
		openapi.SignupInfo{Mode: openapi.SignupInfoMode(mode)})
	if request.Params.Invite != nil && *request.Params.Invite != "" {
		status, err := h.Service.InviteInfo(ctx, *request.Params.Invite)
		if err != nil {
			return nil, err
		}
		resp.InviteValid = status.Valid
		resp.Email = status.Email
	} else {
		resp.InviteValid = false
	}
	return resp, nil
}

// PostSignup POST /auth/signup: creates the account, signs the caller in and
// returns the new user.
func (h *Handlers) PostSignup(ctx context.Context, request openapi.PostSignupRequestObject) (openapi.PostSignupResponseObject, error) {
	if err := httpx.GuardSetupErr(h.Gate); err != nil {
		return nil, err
	}
	identifier := ""
	if request.Body != nil {
		// The username becomes a limiter key, so bound it before the limiter
		// can store an oversized one (R5-F21).
		fields := validation.Errors{}
		fields.Length("username", request.Body.Username, 0, maxSignupUsernameLen)
		if err := fields.Err(); err != nil {
			return nil, httpx.ValidationError(fields)
		}
		identifier = request.Body.Username
	}
	if !h.Limiter.AllowSignup(httpx.ClientIP(httpx.RequestFrom(ctx)), identifier) {
		return nil, &httpx.StatusError{
			Status:  http.StatusTooManyRequests,
			Code:    httpx.CodeRateLimited,
			Message: "Too many attempts. Try again later.",
			Headers: http.Header{"Retry-After": []string{"60"}},
		}
	}
	in := Input{}
	if request.Body != nil {
		in.Invite = valueOrEmpty(request.Body.Invite)
		in.Email = string(request.Body.Email)
		in.Username = request.Body.Username
		in.DisplayName = request.Body.DisplayName
		in.Password = request.Body.Password
	}
	user, err := h.Service.Run(ctx, in)
	if err != nil {
		return nil, mapError(err)
	}

	// Sign the new user in exactly like login so the response carries the
	// session cookie (specs/api.md §2.8). Signing up revokes the session
	// named by the request's cookie, if any (API§1.5).
	r := httpx.RequestFrom(ctx)
	h.Authn.Sessions.RevokeCookieSession(ctx, r)
	token, _, err := h.Authn.Sessions.CreateSession(ctx, user.ID, r.UserAgent(), httpx.ClientAddr(r))
	if err != nil {
		return nil, err
	}
	return signupResponse{
		PostSignup201JSONResponse: openapi.PostSignup201JSONResponse(auth.ToAPIUser(user)),
		cookie:                    auth.SessionCookie(token, auth.SecureCookies(r)),
	}, nil
}

// signupResponse is the generated signup response carrying the session cookie.
type signupResponse struct {
	openapi.PostSignup201JSONResponse
	cookie *http.Cookie
}

func (r signupResponse) VisitPostSignupResponse(w http.ResponseWriter) error {
	http.SetCookie(w, r.cookie)
	return r.PostSignup201JSONResponse.VisitPostSignupResponse(w)
}

// mapError maps service errors onto the envelope (specs/api.md §1.2).
func mapError(err error) error {
	var invalid validation.Errors
	var conflict *ConflictError
	switch {
	case errors.As(err, &invalid):
		return httpx.ValidationError(invalid)
	case errors.As(err, &conflict):
		return &httpx.StatusError{
			Status:  http.StatusConflict,
			Code:    httpx.CodeConflict,
			Message: "That " + conflict.Field + " is already in use.",
			Details: map[string]any{"field": conflict.Field},
		}
	case errors.Is(err, ErrSignupDisabled), errors.Is(err, ErrInvalidInvite):
		return &httpx.StatusError{
			Status:  http.StatusForbidden,
			Code:    httpx.CodeForbidden,
			Message: SignupError,
		}
	default:
		return err
	}
}

func valueOrEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
