//go:build integration

package api_test

// Security tests for specs/api.md §1.5: logging in or signing up revokes
// the session named by the request's cookie, and password change is rate
// limited like login (5/min per IP, 10/hour per account identifier).

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/flungster/thicket/apps/api/internal/auth"
)

// doWithCookie sends one request carrying an explicit session cookie value.
func doWithCookie(t *testing.T, h *harness, method, path, token string, body any) (*http.Response, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, h.srv.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(resp.Body); err != nil {
		t.Fatal(err)
	}
	return resp, buf.Bytes()
}

// Logging in revokes the session named by the request's cookie, if any
// (API§1.5): the setup session dies when ann logs in again carrying it, and
// the fresh cookie works.
func TestLoginRevokesPreviousSession(t *testing.T) {
	h := newHarness(t)
	jar := newJar()
	runSetup(t, h, jar)
	old := jar.find(auth.CookieName)
	if old == nil {
		t.Fatal("setup should set a session cookie")
	}

	// Log in again while carrying the setup session's cookie (a browser
	// replaces the cookie by name; the recording jar appends, so capture
	// the old token first and log in with a fresh jar carrying it).
	oldReq, err := http.NewRequest(http.MethodPost, h.srv.URL+"/auth/login",
		bytes.NewReader(mustJSON(t, map[string]any{"login": "ann", "password": "correct horse battery"})))
	if err != nil {
		t.Fatal(err)
	}
	oldReq.Header.Set("Content-Type", "application/json")
	oldReq.AddCookie(old)
	resp, err := http.DefaultClient.Do(oldReq)
	if err != nil {
		t.Fatal(err)
	}
	drainClose(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("re-login: status = %d", resp.StatusCode)
	}

	// The old session is revoked.
	resp, _ = doWithCookie(t, h, http.MethodGet, "/me", old.Value, nil)
	statusCode(t, resp, nil, http.StatusUnauthorized)

	// A fresh login works.
	jar2 := newJar()
	resp, respBody := h.do(t, http.MethodPost, "/auth/login", map[string]any{
		"login": "ann", "password": "correct horse battery",
	}, jar2)
	statusCode(t, resp, respBody, http.StatusOK)
	resp, respBody = h.do(t, http.MethodGet, "/me", nil, jar2)
	statusCode(t, resp, respBody, http.StatusOK)
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func drainClose(rc io.ReadCloser) {
	_, _ = io.Copy(io.Discard, rc)
	_ = rc.Close()
}

// Signing up revokes the session named by the request's cookie too
// (API§1.5): ann's session dies when she signs up (in open mode) while
// carrying it.
func TestSignupRevokesPreviousSession(t *testing.T) {
	h := newAdminHarness(t, "")
	ann := newJar()
	runSetup(t, h, ann)
	old := ann.find(auth.CookieName)
	if old == nil {
		t.Fatal("setup should set a session cookie")
	}
	setSignupMode(t, h, "OPEN")

	resp, body := h.do(t, http.MethodPost, "/auth/signup", signupBody("bob"), ann)
	statusCode(t, resp, body, http.StatusCreated)

	resp, _ = doWithCookie(t, h, http.MethodGet, "/me", old.Value, nil)
	statusCode(t, resp, nil, http.StatusUnauthorized)
}

// Password change is rate limited like login (API§1.5): after the 5/min
// per-IP burst is spent the endpoint answers 429 RATE_LIMITED with
// Retry-After (API§1.2), even while the caller is authenticated.
func TestPasswordChangeRateLimited(t *testing.T) {
	h := newHarness(t)
	jar := newJar()
	runSetup(t, h, jar)

	reqBody := map[string]any{"currentPassword": "wrong", "newPassword": "another correct battery"}
	for i := range 5 {
		resp, respBody := h.do(t, http.MethodPost, "/me/password", reqBody, jar)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("attempt %d: status = %d, want 401: %s", i+1, resp.StatusCode, respBody)
		}
	}

	resp, body := h.do(t, http.MethodPost, "/me/password", reqBody, jar)
	statusCode(t, resp, body, http.StatusTooManyRequests)
	if !contains(body, "RATE_LIMITED") {
		t.Errorf("expected RATE_LIMITED: %s", body)
	}
	if resp.Header.Get("Retry-After") == "" {
		t.Error("429 should carry Retry-After")
	}
}
