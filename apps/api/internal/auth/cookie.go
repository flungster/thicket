package auth

import (
	"encoding/base64"
	"net/http"
	"time"
)

// SessionCookie builds the session cookie: HttpOnly, SameSite=Lax, Path=/,
// Secure when the request is HTTPS (direct or via X-Forwarded-Proto from a
// trusted proxy) (specs/api.md §1.5). Strict handlers return it on their
// response object; SetCookie is the caller's job.
func SessionCookie(token []byte, expires time.Time, secure bool) *http.Cookie {
	return &http.Cookie{
		Name:     CookieName,
		Value:    base64.RawURLEncoding.EncodeToString(token),
		Path:     "/",
		Expires:  expires,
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

// RequestIsHTTPS reports whether the request arrived over TLS, directly or
// through a trusted proxy that set X-Forwarded-Proto.
func RequestIsHTTPS(r *http.Request, fromTrustedProxy bool) bool {
	if r.TLS != nil {
		return true
	}
	return fromTrustedProxy && r.Header.Get("X-Forwarded-Proto") == "https"
}
