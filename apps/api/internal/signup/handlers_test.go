package signup

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/openapi"
)

// R5-F21: a signup username over the openapi maxLength (40) must be refused
// with 400 before it can reach the signup limiter buckets.
func TestPostSignupRejectsOversizedUsername(t *testing.T) {
	limiter := auth.NewLoginLimiter()

	h := &Handlers{
		Service: nil, // must never reach the service
		Limiter: limiter,
		Gate:    httpx.NewSetupGate(func() (bool, error) { return true, nil }),
	}

	r := httptest.NewRequest(http.MethodPost, "/auth/signup", nil)
	r.RemoteAddr = "203.0.113.9:54321"
	ctx := httpx.WithRequest(context.Background(), r)

	_, err := h.PostSignup(ctx, openapi.PostSignupRequestObject{
		Body: &openapi.SignupRequest{Username: strings.Repeat("a", maxSignupUsernameLen+1)},
	})

	var se *httpx.StatusError
	if !errors.As(err, &se) {
		t.Fatalf("error = %v (%T), want *httpx.StatusError", err, err)
	}
	if se.Status != http.StatusBadRequest || se.Code != httpx.CodeValidationFailed {
		t.Fatalf("status/code = %d/%s, want 400 VALIDATION_FAILED", se.Status, se.Code)
	}
	fields, ok := se.Details["fields"].(map[string]string) // validation.Errors is map[string]string
	if !ok || fields["username"] == "" {
		t.Errorf("details should name the username field: %v", se.Details)
	}
}
