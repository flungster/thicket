package auth

import (
	"context"
	"encoding/base64"
	"net/http"
	"time"
)

// cookieLifetime is the longest browsers keep a cookie.
const cookieLifetime = 400 * 24 * time.Hour

// SessionCookie builds the session cookie: HttpOnly, SameSite=Lax, Path=/,
// Secure when the request is HTTPS (direct or via X-Forwarded-Proto from a
// trusted proxy) (specs/api.md §1.5). Strict handlers return it on their
// response object; SetCookie is the caller's job. The cookie outlives the
// session on purpose: the server-side expiry slides and alone decides.
func SessionCookie(token []byte, secure bool) *http.Cookie {
	return &http.Cookie{
		Name:     CookieName,
		Value:    base64.RawURLEncoding.EncodeToString(token),
		Path:     "/",
		Expires:  time.Now().Add(cookieLifetime),
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	}
}

// ClearedSessionCookie expires the session cookie now.
func ClearedSessionCookie() *http.Cookie {
	return &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}
}

// TokenFromRequest decodes the session cookie into the raw 32-byte token.
// A missing or malformed cookie fails.
func TokenFromRequest(r *http.Request) ([]byte, error) {
	c, err := r.Cookie(CookieName)
	if err != nil {
		return nil, http.ErrNoCookie
	}
	token, err := base64.RawURLEncoding.DecodeString(c.Value)
	if err != nil || len(token) != SessionTokenLen {
		return nil, http.ErrNoCookie
	}
	return token, nil
}

// RevokeCookieSession revokes the session named by r's cookie, if any:
// logging in or signing up ends the previous session (specs/api.md §1.5).
// A missing, malformed or already-dead cookie is a no-op.
func (s *Service) RevokeCookieSession(ctx context.Context, r *http.Request) {
	token, err := TokenFromRequest(r)
	if err != nil {
		return
	}
	if sess, err := s.Authenticate(ctx, token); err == nil {
		_ = s.Revoke(ctx, sess.ID)
	}
}

// RequestIsHTTPS reports whether the request arrived over TLS, directly or
// through a trusted proxy that set X-Forwarded-Proto.
func RequestIsHTTPS(r *http.Request, fromTrustedProxy bool) bool {
	if r.TLS != nil {
		return true
	}
	return fromTrustedProxy && r.Header.Get("X-Forwarded-Proto") == "https"
}
