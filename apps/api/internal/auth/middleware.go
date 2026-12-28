package auth

import (
	"context"
	"errors"
	"net/http"

	"github.com/flungster/thicket/apps/api/internal/httpx"
)

type ctxKey int

const userKey ctxKey = 0

// WithUser stores the signed-in user in ctx for Caller.
func WithUser(ctx context.Context, u User) context.Context {
	return context.WithValue(ctx, userKey, u)
}

// Caller returns the signed-in user of the request. The API server resolves it
// before the handler runs (api.checkAccess); on a public operation there is none
// and Caller answers 401.
func Caller(ctx context.Context) (User, error) {
	u, ok := ctx.Value(userKey).(User)
	if !ok {
		return User{}, httpx.ErrUnauthenticated
	}
	return u, nil
}

// Admin is Caller for operations only admins may use: others get 403.
func Admin(ctx context.Context) (User, error) {
	u, err := Caller(ctx)
	if err != nil {
		return User{}, err
	}
	if !u.IsAdmin() {
		return User{}, httpx.ErrAdminsOnly
	}
	return u, nil
}

// Authenticator resolves a request's session cookie to its user.
type Authenticator struct {
	Sessions *Service
}

// NewAuthenticator returns an Authenticator over the session service.
func NewAuthenticator(sessions *Service) *Authenticator {
	return &Authenticator{Sessions: sessions}
}

// User resolves the session cookie of r to a live, enabled user. A disabled
// user is refused and the session revoked (api.md §1.5).
func (a *Authenticator) User(r *http.Request) (User, error) {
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

// SecureCookies reports whether cookies for this request must be marked
// Secure: the request is HTTPS directly or via a trusted proxy.
func SecureCookies(r *http.Request) bool {
	return RequestIsHTTPS(r, httpx.FromTrustedProxy(r.Context()))
}
