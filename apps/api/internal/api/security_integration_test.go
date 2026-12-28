//go:build integration

package api_test

// Security tests for specs/api.md §1.5: logging in or signing up revokes
// the session named by the request's cookie, and password change is rate
// limited like login (5/min per IP, 10/hour per account identifier).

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
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/setting"
	"github.com/flungster/thicket/apps/api/internal/setup"
	"github.com/flungster/thicket/apps/api/internal/space"
	"github.com/flungster/thicket/apps/api/internal/testdb"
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

// newLoggedChainHarness is the chain harness with the logger captured into
// a buffer, so a test can assert what the production middleware stack logs.
func newLoggedChainHarness(t *testing.T) (*harness, *strings.Builder) {
	t.Helper()
	ctx := context.Background()
	handle := testdb.Setup(ctx, t)
	pool := handle.NewDB(ctx, t)

	q := db.New(pool)
	settings := setting.New(q)
	authSvc := auth.New(q, settings)

	var logs strings.Builder
	log := slog.New(slog.NewTextHandler(&logs, nil))
	srv := httptest.NewServer(httpx.NewRouter(httpx.Deps{
		Log:     log,
		Trusted: httpx.ParseTrustedProxies("127.0.0.0/8", log),
		Readyz:  func() bool { return true },
		API: api.NewServer(api.Deps{
			Auth:          authSvc,
			Authenticator: auth.NewAuthenticator(authSvc),
			Limiter:       auth.NewLoginLimiter(),
			Setup:         setup.New(pool),
			Space:         space.New(pool),
			Page:          page.New(pool, nil),
			SetupGate:     httpx.NewSetupGate(nil),
		}).Handler(),
	}))
	t.Cleanup(srv.Close)
	return &harness{srv: srv, pool: pool, q: q, authSvc: authSvc}, &logs
}

// Nothing secret rides the logs (M4 review, checklist "no passwords, tokens
// or page content in logs"): the full middleware stack runs setup, a login
// and a page write with distinctive secrets, and none of them — the
// password, the session token, the page content — appears in the output.
func TestLogsCarryNoCredentialsOrContent(t *testing.T) {
	h, logs := newLoggedChainHarness(t)

	resp, body := chainDo(t, h, http.MethodPost, "/api/v1/setup", nil, setupBody)
	statusCode(t, resp, body, http.StatusCreated)

	resp, body = chainDo(t, h, http.MethodPost, "/api/v1/auth/login", nil,
		map[string]any{"login": "ann", "password": "correct horse battery"})
	statusCode(t, resp, body, http.StatusOK)
	token := ""
	for _, c := range resp.Header.Values("Set-Cookie") {
		if v, ok := strings.CutPrefix(c, auth.CookieName+"="); ok {
			token = strings.Split(v, ";")[0]
		}
	}
	if token == "" {
		t.Fatal("login should set a session cookie")
	}
	cookie := auth.CookieName + "=" + token

	resp, body = chainDo(t, h, http.MethodPost, "/api/v1/spaces",
		map[string]string{"Cookie": cookie}, map[string]any{"name": "Logs"})
	statusCode(t, resp, body, http.StatusCreated)
	spaceID := jsonField(t, body, "id")

	const content = "TOP-SECRET-PAGE-CONTENT-42"
	resp, body = chainDo(t, h, http.MethodPost, "/api/v1/pages",
		map[string]string{"Cookie": cookie},
		map[string]any{"spaceId": spaceID, "title": "Secret", "contentMd": content})
	statusCode(t, resp, body, http.StatusCreated)

	out := logs.String()
	for _, secret := range []string{"correct horse battery", token, content} {
		if strings.Contains(out, secret) {
			t.Errorf("secret %q leaked into the logs:\n%s", secret, out)
		}
	}
	// Sanity: the requests were logged at all, just without the secrets.
	if !strings.Contains(out, "/api/v1/auth/login") {
		t.Errorf("access log seems silent:\n%s", out)
	}
}
