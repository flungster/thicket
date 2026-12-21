package auth

import (
	"context"
	"errors"
	"net/http"

	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

type ctxKey int

const userKey ctxKey = 0

// WithUser stores the signed-in user in ctx.
func WithUser(ctx context.Context, u User) context.Context {
	return context.WithValue(ctx, userKey, u)
}

// UserFrom returns the signed-in user stored by the auth middleware.
func UserFrom(ctx context.Context) (User, bool) {
	u, ok := ctx.Value(userKey).(User)
	return u, ok
}

// Authenticator holds what the middleware needs: the session service and the
// trusted-proxy list for the Secure cookie flag.
type Authenticator struct {
	Sessions *Service
}

// NewAuthenticator builds the auth middleware.
func NewAuthenticator(sessions *Service) *Authenticator {
	return &Authenticator{Sessions: sessions}
}

// RequireAuth loads the session and user into the request context or answers
// 401 UNAUTHENTICATED. Disabled users are rejected and their session
// revoked (api.md §1.5).
func (a *Authenticator) RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, err := a.authenticate(r)
		if err != nil {
			httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthenticated, "Sign in to continue.", nil)
			return
		}
		next.ServeHTTP(w, r.WithContext(WithUser(r.Context(), u)))
	})
}

// User resolves the session cookie of r to a live, enabled user. Handlers
// on routes the generated server owns call this directly; the middleware
// below is for hand-written routes.
func (a *Authenticator) User(r *http.Request) (User, error) {
	return a.authenticate(r)
}

// RequireUser resolves the caller of r for a domain handler: on failure it
// writes 401 UNAUTHENTICATED and reports false.
func RequireUser(w http.ResponseWriter, r *http.Request, a *Authenticator) (User, bool) {
	u, err := a.User(r)
	if err != nil {
		httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthenticated, "Sign in to continue.", nil)
		return User{}, false
	}
	return u, true
}

// authenticate resolves the session cookie to a live, enabled user.
func (a *Authenticator) authenticate(r *http.Request) (User, error) {
	token, err := TokenFromRequest(r)
	if err != nil {
		return User{}, err
	}
	sess, err := a.Sessions.Authenticate(r.Context(), token)
	if err != nil {
		return User{}, err
	}
	u, err := a.Sessions.GetUser(r.Context(), sess.UserID)
	if err != nil {
		return User{}, err
	}
	if u.Disabled {
		_ = a.Sessions.Revoke(r.Context(), sess.ID)
		return User{}, errors.New("user disabled")
	}
	return u, nil
}

// RequireAdmin rejects callers whose user is not an ADMIN with
// 403 FORBIDDEN. It must run after RequireAuth.
func (a *Authenticator) RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, ok := UserFrom(r.Context())
		if !ok || u.Role != ref.UserRoleAdmin {
			httpx.WriteError(w, http.StatusForbidden, httpx.CodeForbidden, "Admins only.", nil)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// SecureCookies reports whether cookies for this request must be marked
// Secure: the request is HTTPS directly or via a trusted proxy.
func SecureCookies(r *http.Request) bool {
	return RequestIsHTTPS(r, httpx.FromTrustedProxy(r.Context()))
}
