package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/openapi"
)

// R5-F21: a login identifier over the openapi maxLength (320) must be refused
// with 400 before it can reach the limiter; an oversized key lives for an hour
// and every call scans all keys under one lock.
func TestPostLoginRejectsOversizedIdentifier(t *testing.T) {
	limiter := NewLoginLimiter()
	h := &Handlers{Service: nil, Limiter: limiter} // must never reach the service

	r := httptest.NewRequest(http.MethodPost, "/auth/login", nil)
	r.RemoteAddr = "203.0.113.9:54321"
	ctx := httpx.WithRequest(context.Background(), r)

	_, err := h.PostLogin(ctx, openapi.PostLoginRequestObject{
		Body: &openapi.LoginRequest{
			Login:    strings.Repeat("a", maxLoginIdentifierLen+1),
			Password: "correct-horse-battery-9",
		},
	})

	var se *httpx.StatusError
	if !errors.As(err, &se) || se.Status != http.StatusBadRequest {
		t.Fatalf("error = %v, want 400 validation error", err)
	}

	for _, op := range []string{opLogin, opSignup, opPassword} {
		if keys := limiter.ip[op].Keys(); len(keys) != 0 {
			t.Errorf("ip bucket %q stored keys: %v", op, keys)
		}
		if keys := limiter.accounts[op].Keys(); len(keys) != 0 {
			t.Errorf("account bucket %q stored keys: %v", op, keys)
		}
	}
}
