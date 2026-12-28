//go:build integration

package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/api"
	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/setting"
	"github.com/flungster/thicket/apps/api/internal/setup"
	"github.com/flungster/thicket/apps/api/internal/testdb"
)

type harness struct {
	srv  *httptest.Server
	pool *pgxpool.Pool
	q    *db.Queries
	// authSvc is the auth service when the harness wired one (the full
	// matrix harness), so tests can mint sessions without spending the
	// login rate limiter's budget.
	authSvc *auth.Service
	// dataDir is the service's <THICKET_DATA_DIR> when the harness used one
	// (the export harness), so tests can reach the exported files.
	dataDir string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	return newHarnessWithGate(t, nil)
}

// newHarnessWithGate builds an API server whose setup gate consults the
// database unless lookup overrides it (guard tests).
func newHarnessWithGate(t *testing.T, lookup func() (bool, error)) *harness {
	t.Helper()
	ctx := context.Background()
	h := testdb.Setup(ctx, t)
	pool := h.NewDB(ctx, t)

	q := db.New(pool)
	settings := setting.New(q)
	authSvc := auth.New(q, settings)
	setupSvc := setup.New(pool)
	if lookup == nil {
		lookup = func() (bool, error) {
			required, err := setupSvc.Required(ctx)
			return !required, err
		}
	}
	srv := httptest.NewServer(api.NewServer(api.Deps{
		Auth:          authSvc,
		Authenticator: auth.NewAuthenticator(authSvc),
		Limiter:       auth.NewLoginLimiter(),
		Setup:         setupSvc,
		SetupGate:     httpx.NewSetupGate(lookup),
	}).Handler())
	t.Cleanup(srv.Close)
	return &harness{srv: srv, pool: pool, q: q}
}

// cookieJar records the cookies it is given so tests can assert on them;
// http.CookieJar has no accessor.
type cookieJar struct {
	mu      sync.Mutex
	cookies []*http.Cookie
}

func newJar() *cookieJar { return &cookieJar{} }

func (j *cookieJar) SetCookies(_ *url.URL, cookies []*http.Cookie) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.cookies = append(j.cookies, cookies...)
}

func (j *cookieJar) Cookies(_ *url.URL) []*http.Cookie {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := make([]*http.Cookie, len(j.cookies))
	copy(out, j.cookies)
	return out
}

func (j *cookieJar) find(name string) *http.Cookie {
	for _, c := range j.cookies {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func (h *harness) do(t *testing.T, method, path string, body any, jar *cookieJar) (*http.Response, []byte) {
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
	client := &http.Client{}
	if jar != nil {
		client.Jar = jar
	}
	resp, err := client.Do(req)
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

func statusCode(t *testing.T, resp *http.Response, body []byte, want int) {
	t.Helper()
	if resp.StatusCode != want {
		t.Fatalf("status = %d, want %d: %s", resp.StatusCode, want, body)
	}
}

var setupBody = map[string]any{
	"workspaceName": "Homelab",
	"email":         "ann@example.com",
	"username":      "ann",
	"displayName":   "Ann",
	"password":      "correct horse battery",
}

// GET /setup reports required, then false; POST /setup runs once, returns 201
// and 409 SETUP_COMPLETE afterwards (specs/api.md §2.2).
func TestSetupOnce(t *testing.T) {
	h := newHarness(t)
	jar := newJar()

	resp, body := h.do(t, http.MethodGet, "/setup", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	if !contains(body, `"required":true`) {
		t.Errorf("setup should be required: %s", body)
	}

	resp, body = h.do(t, http.MethodPost, "/setup", setupBody, jar)
	statusCode(t, resp, body, http.StatusCreated)
	if !contains(body, `"role":"ADMIN"`) {
		t.Errorf("admin should be ADMIN: %s", body)
	}
	// The caller is logged in: the session cookie is set.
	if jar.find(auth.CookieName) == nil {
		t.Error("setup should set the session cookie")
	}
	if c := jar.find(auth.CookieName); c != nil && !c.HttpOnly {
		t.Error("session cookie must be HttpOnly")
	}

	resp, body = h.do(t, http.MethodGet, "/setup", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	if !contains(body, `"required":false`) {
		t.Errorf("setup should be complete: %s", body)
	}

	resp, body = h.do(t, http.MethodPost, "/setup", setupBody, jar)
	statusCode(t, resp, body, http.StatusConflict)
	if !contains(body, "SETUP_COMPLETE") {
		t.Errorf("second setup should be SETUP_COMPLETE: %s", body)
	}
}

// Authenticated endpoints answer 503 SETUP_REQUIRED while setup has not run.
func TestSetupRequiredGuard(t *testing.T) {
	// A gate that never reports setup complete, whatever the database says.
	h := newHarnessWithGate(t, func() (bool, error) { return false, nil })

	resp, body := h.do(t, http.MethodGet, "/me", nil, newJar())
	statusCode(t, resp, body, http.StatusServiceUnavailable)
	if !contains(body, "SETUP_REQUIRED") {
		t.Errorf("expected SETUP_REQUIRED: %s", body)
	}

	resp, body = h.do(t, http.MethodPost, "/auth/logout", nil, newJar())
	statusCode(t, resp, body, http.StatusServiceUnavailable)
}

// Login by email and by username; wrong password and unknown user give the
// same 401; logout revokes; /me works with the cookie.
func TestLoginLogoutMe(t *testing.T) {
	h := newHarness(t)
	jar := newJar()
	if resp, body := h.do(t, http.MethodPost, "/setup", setupBody, jar); resp.StatusCode != http.StatusCreated {
		t.Fatalf("setup: %d %s", resp.StatusCode, body)
	}

	// Log in by username with a clean jar.
	jar2 := newJar()
	resp, body := h.do(t, http.MethodPost, "/auth/login", map[string]any{"login": "ann", "password": "correct horse battery"}, jar2)
	statusCode(t, resp, body, http.StatusOK)
	if !contains(body, `"username":"ann"`) {
		t.Errorf("login by username: %s", body)
	}

	// /me with the cookie.
	resp, body = h.do(t, http.MethodGet, "/me", nil, jar2)
	statusCode(t, resp, body, http.StatusOK)
	if !contains(body, `"email":"ann@example.com"`) {
		t.Errorf("/me: %s", body)
	}

	// By email, case-insensitive.
	jar3 := newJar()
	resp, body = h.do(t, http.MethodPost, "/auth/login", map[string]any{"login": "ANN@example.com", "password": "correct horse battery"}, jar3)
	statusCode(t, resp, body, http.StatusOK)

	// Wrong password and unknown user: identical 401.
	_, wrong := h.do(t, http.MethodPost, "/auth/login", map[string]any{"login": "ann", "password": "wrong password"}, newJar())
	_, unknown := h.do(t, http.MethodPost, "/auth/login", map[string]any{"login": "nobody", "password": "wrong password"}, newJar())
	var w, u map[string]any
	_ = json.Unmarshal(wrong, &w)
	_ = json.Unmarshal(unknown, &u)
	if codeOf(w) != "UNAUTHENTICATED" || codeOf(u) != "UNAUTHENTICATED" {
		t.Errorf("wrong=%v unknown=%v", codeOf(w), codeOf(u))
	}
	if msg(w) != msg(u) {
		t.Errorf("messages differ: %q vs %q", msg(w), msg(u))
	}

	// Logout revokes the session: /me fails after.
	resp, _ = h.do(t, http.MethodPost, "/auth/logout", nil, jar2)
	statusCode(t, resp, nil, http.StatusNoContent)
	resp, body = h.do(t, http.MethodGet, "/me", nil, jar2)
	statusCode(t, resp, body, http.StatusUnauthorized)
}

// Password change revokes the other sessions, keeps the current one.
func TestPasswordChangeRevokesOtherSessions(t *testing.T) {
	h := newHarness(t)
	jar := newJar()
	if resp, body := h.do(t, http.MethodPost, "/setup", setupBody, jar); resp.StatusCode != http.StatusCreated {
		t.Fatalf("setup: %d %s", resp.StatusCode, body)
	}
	// A second session via login.
	jar2 := newJar()
	resp, body := h.do(t, http.MethodPost, "/auth/login", map[string]any{"login": "ann", "password": "correct horse battery"}, jar2)
	statusCode(t, resp, body, http.StatusOK)

	// Change the password on the setup session.
	resp, body = h.do(t, http.MethodPost, "/me/password", map[string]any{
		"currentPassword": "correct horse battery",
		"newPassword":     "new correct battery",
	}, jar)
	statusCode(t, resp, body, http.StatusNoContent)

	// The other session is dead.
	resp, body = h.do(t, http.MethodGet, "/me", nil, jar2)
	statusCode(t, resp, body, http.StatusUnauthorized)

	// The current session survives and the new password works.
	resp, body = h.do(t, http.MethodGet, "/me", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	jar3 := newJar()
	resp, body = h.do(t, http.MethodPost, "/auth/login", map[string]any{"login": "ann", "password": "new correct battery"}, jar3)
	statusCode(t, resp, body, http.StatusOK)
}

// PATCH /me updates the display name.
func TestPatchMe(t *testing.T) {
	h := newHarness(t)
	jar := newJar()
	if resp, body := h.do(t, http.MethodPost, "/setup", setupBody, jar); resp.StatusCode != http.StatusCreated {
		t.Fatalf("setup: %d %s", resp.StatusCode, body)
	}
	resp, body := h.do(t, http.MethodPatch, "/me", map[string]any{"displayName": "Ann L."}, jar)
	statusCode(t, resp, body, http.StatusOK)
	if !contains(body, `"displayName":"Ann L."`) {
		t.Errorf("patch me: %s", body)
	}
}

// The CLI `thicket-api user reset-password` prints a working temporary
// password (implementation-plan M1-T03).
func TestCLIResetPassword(t *testing.T) {
	h := newHarness(t)
	jar := newJar()
	if resp, body := h.do(t, http.MethodPost, "/setup", setupBody, jar); resp.StatusCode != http.StatusCreated {
		t.Fatalf("setup: %d %s", resp.StatusCode, body)
	}

	bin := filepath.Join(t.TempDir(), "thicket-api")
	build := exec.Command("go", "build", "-o", bin, "../../cmd/thicket-api")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v: %s", err, out)
	}
	dsn := h.pool.Config().ConnString()

	cmd := exec.Command(bin, "user", "reset-password", "ann@example.com")
	cmd.Env = append(os.Environ(), "DATABASE_URL="+dsn)
	out, err := cmd.Output() // stdout only: the hint goes to stderr
	if err != nil {
		t.Fatalf("reset-password: %v", err)
	}
	temp := tempPasswordFrom(t, string(out))

	// The reset signs the user out everywhere (Q-018).
	resp, body := h.do(t, http.MethodGet, "/me", nil, jar)
	statusCode(t, resp, body, http.StatusUnauthorized)

	// The temporary password logs in.
	jar2 := newJar()
	resp, body = h.do(t, http.MethodPost, "/auth/login", map[string]any{"login": "ann", "password": temp}, jar2)
	statusCode(t, resp, body, http.StatusOK)

	// Unknown user fails cleanly.
	cmd = exec.Command(bin, "user", "reset-password", "nobody@example.com")
	cmd.Env = append(os.Environ(), "DATABASE_URL="+dsn)
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Errorf("reset-password for unknown user should fail: %s", out)
	}
}

// --- helpers ---

func tempPasswordFrom(t *testing.T, out string) string {
	t.Helper()
	// "Temporary password for ann@example.com: <pw>"
	i := lastIndex(out, ": ")
	if i < 0 {
		t.Fatalf("no temporary password in output: %q", out)
	}
	return strings.TrimSpace(out[i+2:])
}

func contains(b []byte, sub string) bool { return lastIndex(string(b), sub) >= 0 }

func lastIndex(s, sub string) int {
	for i := len(s) - len(sub); i >= 0; i-- {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func codeOf(m map[string]any) string {
	e, _ := m["error"].(map[string]any)
	c, _ := e["code"].(string)
	return c
}

func msg(m map[string]any) string {
	e, _ := m["error"].(map[string]any)
	s, _ := e["message"].(string)
	return s
}

// Claiming a multipart body must not lift the JSON cap off other routes.
func TestBodyCapIgnoresMultipartContentType(t *testing.T) {
	h := newHarness(t)
	body := `{"login":"ann","password":"` + strings.Repeat("x", 2<<20) + `"}`
	for _, ct := range []string{"application/json", "multipart/x"} {
		req, err := http.NewRequest(http.MethodPost, h.srv.URL+"/auth/login", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", ct)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusRequestEntityTooLarge {
			t.Errorf("%s: status = %d, want 413", ct, resp.StatusCode)
		}
	}
}

// Values the users table rejects are field errors, not a 500.
func TestSetupRejectsBadUsername(t *testing.T) {
	h := newHarness(t)
	for field, value := range map[string]string{
		"username": "ann smith",
		"email":    strings.Repeat("a", 60) + "@" + strings.Repeat("b.", 140) + "com",
	} {
		body := map[string]any{
			"workspaceName": "W", "email": "ann@example.com", "username": "ann",
			"displayName": "Ann", "password": "correct horse battery",
		}
		body[field] = value
		resp, got := h.do(t, http.MethodPost, "/setup", body, newJar())
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("bad %s: status = %d, want 400: %s", field, resp.StatusCode, got)
		}
	}
}

// Every signed-in user can read the workspace name (api.md §2.2, Q-020).
func TestMeCarriesWorkspaceName(t *testing.T) {
	h := newHarness(t)
	jar := newJar()
	resp, body := h.do(t, http.MethodPost, "/setup", setupBody, jar)
	statusCode(t, resp, body, http.StatusCreated)

	member := signInUser(t, h, "bob", "MEMBER")
	resp, body = h.do(t, http.MethodGet, "/me", nil, member)
	statusCode(t, resp, body, http.StatusOK)
	if got := jsonField(t, body, "workspaceName"); got != "Homelab" {
		t.Fatalf("workspaceName = %q in %s", got, body)
	}
}
