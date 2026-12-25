//go:build integration

package api_test

// Chain tests for the API half of the deploy topology (architecture.md §3):
// a trusted reverse-proxy hop (Caddy → API) whose X-Forwarded-Proto and
// X-Forwarded-For headers decide the Secure cookie flag (API§1.5) and the
// key the per-IP rate limits bucket on. The full browser path — TLS proxy →
// Caddy → API — is covered by e2e/security.spec.ts against the compose
// stack; here the trusted hop is simulated deterministically.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/flungster/thicket/apps/api/internal/api"
	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/setting"
	"github.com/flungster/thicket/apps/api/internal/setup"
	"github.com/flungster/thicket/apps/api/internal/testdb"
)

// newChainHarness mounts the API inside the full httpx router (the real
// middleware stack) with the loopback trusted as a proxy, so tests can play
// the part of the Caddy leg: httptest dials from 127.0.0.1, which is the
// trusted peer, and the test sets the forwarded headers.
func newChainHarness(t *testing.T) *harness {
	t.Helper()
	ctx := context.Background()
	handle := testdb.Setup(ctx, t)
	pool := handle.NewDB(ctx, t)

	q := db.New(pool)
	settings := setting.New(q)
	authSvc := auth.New(q, settings)

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(httpx.NewRouter(httpx.Deps{
		Log:     log,
		Trusted: httpx.ParseTrustedProxies("127.0.0.0/8", log),
		Readyz:  func() bool { return true },
		API: api.NewServer(api.Deps{
			Auth:          authSvc,
			Authenticator: auth.NewAuthenticator(authSvc),
			Limiter:       auth.NewLoginLimiter(),
			Setup:         setup.New(pool),
			SetupGate:     httpx.NewSetupGate(nil),
		}).Handler(),
	}))
	t.Cleanup(srv.Close)
	return &harness{srv: srv, pool: pool, q: q, authSvc: authSvc}
}

// chainDo sends one request to the chain harness with explicit headers and
// returns the response and body.
func chainDo(t *testing.T, h *harness, method, path string, headers map[string]string, body any) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, h.srv.URL+path, mustReader(t, body))
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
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

func mustReader(t *testing.T, body any) io.Reader {
	t.Helper()
	if body == nil {
		return nil
	}
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.NewReader(b)
}

// Through a trusted proxy hop, X-Forwarded-Proto: https marks the session
// cookie Secure, a plain request does not; every response carries the
// security headers the API owns (API§1.5; CSP itself comes from Caddy).
func TestChainSecureCookieAndHeaders(t *testing.T) {
	h := newChainHarness(t)

	resp, body := chainDo(t, h, http.MethodPost, "/api/v1/setup", nil, setupBody)
	statusCode(t, resp, body, http.StatusCreated)

	resp, body = chainDo(t, h, http.MethodPost, "/api/v1/auth/login",
		map[string]string{"X-Forwarded-Proto": "https"},
		map[string]any{"login": "ann", "password": "correct horse battery"})
	statusCode(t, resp, body, http.StatusOK)
	secure := resp.Header.Values("Set-Cookie")
	if len(secure) == 0 || !strings.Contains(secure[0], "Secure") {
		t.Errorf("cookie via trusted https hop must be Secure: %v", secure)
	}
	if len(secure) == 0 || !strings.Contains(secure[0], "HttpOnly") {
		t.Errorf("cookie must be HttpOnly: %v", secure)
	}

	resp, _ = chainDo(t, h, http.MethodPost, "/api/v1/auth/login", nil,
		map[string]any{"login": "ann", "password": "correct horse battery"})
	statusCode(t, resp, nil, http.StatusOK)
	for _, c := range resp.Header.Values("Set-Cookie") {
		if strings.Contains(c, "Secure") {
			t.Errorf("plain request must not be Secure: %s", c)
		}
	}

	resp, _ = chainDo(t, h, http.MethodGet, "/api/v1/me", nil, nil)
	hh := resp.Header
	if hh.Get("X-Content-Type-Options") != "nosniff" ||
		hh.Get("X-Frame-Options") != "DENY" ||
		hh.Get("Referrer-Policy") != "no-referrer" ||
		hh.Get("Permissions-Policy") == "" {
		t.Errorf("missing security headers: %v", hh)
	}
}

// The per-IP login limit buckets on the client IP the trusted hop forwarded:
// one X-Forwarded-For exhausts its own budget without touching another's
// (API§1.5, Q-021 #13 — before the Caddy trusted_proxies fix every client
// collapsed onto the proxy's IP).
func TestChainLoginLimitKeysOnForwardedFor(t *testing.T) {
	h := newChainHarness(t)
	resp, body := chainDo(t, h, http.MethodPost, "/api/v1/setup", nil, setupBody)
	statusCode(t, resp, body, http.StatusCreated)

	login := map[string]any{"login": "ratelimit-probe@example.com", "password": "wrong password"}
	xff := map[string]string{"X-Forwarded-For": "203.0.113.7"}

	for i := range 5 {
		resp, _ := chainDo(t, h, http.MethodPost, "/api/v1/auth/login", xff, login)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("attempt %d: status = %d, want 401", i+1, resp.StatusCode)
		}
	}
	resp, body = chainDo(t, h, http.MethodPost, "/api/v1/auth/login", xff, login)
	statusCode(t, resp, body, http.StatusTooManyRequests)
	if resp.Header.Get("Retry-After") == "" {
		t.Error("429 should carry Retry-After")
	}

	// A different client IP has its own budget.
	other := map[string]string{"X-Forwarded-For": "203.0.113.8"}
	resp, _ = chainDo(t, h, http.MethodPost, "/api/v1/auth/login", other, login)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("second IP: status = %d, want 401 (its own bucket)", resp.StatusCode)
	}
}
