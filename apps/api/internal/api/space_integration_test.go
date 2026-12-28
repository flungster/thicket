//go:build integration

package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"

	"testing"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/flungster/thicket/apps/api/internal/api"
	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/setting"
	"github.com/flungster/thicket/apps/api/internal/setup"
	"github.com/flungster/thicket/apps/api/internal/space"
	"github.com/flungster/thicket/apps/api/internal/testdb"
)

// newSpaceHarness builds the API server with the space service wired in.
func newSpaceHarness(t *testing.T) *harness {
	t.Helper()
	ctx := context.Background()
	h := testdb.Setup(ctx, t)
	pool := h.NewDB(ctx, t)

	q := db.New(pool)
	settings := setting.New(q)
	authSvc := auth.New(q, settings)
	setupSvc := setup.New(pool)
	srv := httptest.NewServer(api.NewServer(api.Deps{
		Auth:          authSvc,
		Authenticator: auth.NewAuthenticator(authSvc),
		Limiter:       auth.NewLoginLimiter(),
		Setup:         setupSvc,
		Space:         space.New(pool),
		SetupGate:     httpx.NewSetupGate(nil),
	}).Handler())
	t.Cleanup(srv.Close)
	return &harness{srv: srv, pool: pool, q: q}
}

// runSetup completes initial setup as ann (ADMIN) and keeps her session.
func runSetup(t *testing.T, h *harness, jar *cookieJar) {
	t.Helper()
	resp, body := h.do(t, http.MethodPost, "/setup", setupBody, jar)
	statusCode(t, resp, body, http.StatusCreated)
}

// jsonField pulls a top-level string field out of a JSON body.
func jsonField(t *testing.T, body []byte, field string) string {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatalf("decode body: %v: %s", err, body)
	}
	s, ok := m[field].(string)
	if !ok {
		t.Fatalf("field %q missing: %s", field, body)
	}
	return s
}

// signInUser creates a user directly and returns a jar signed in as them.
// When the harness carries an auth service (the role-matrix fixture), the
// session is minted directly instead of through POST /auth/login: every
// fixture role would otherwise spend the shared §1.5 login rate-limit
// budget (5/min per IP), which the endpoints under test now also consume.
func signInUser(t *testing.T, h *harness, username, role string) *cookieJar {
	t.Helper()
	hash, err := auth.HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	row, err := h.q.CreateUser(context.Background(), db.CreateUserParams{
		Email:        username + "@example.com",
		Username:     username,
		DisplayName:  username,
		PasswordHash: pgtype.Text{String: hash, Valid: true},
		RoleKey:      ref.UserRole(role),
	})
	if err != nil {
		t.Fatalf("create user %s: %v", username, err)
	}
	jar := newJar()
	if h.authSvc != nil {
		token, _, err := h.authSvc.CreateSession(context.Background(),
			pgutil.FromUUID(row.ID), "", netip.Addr{})
		if err != nil {
			t.Fatalf("mint session %s: %v", username, err)
		}
		jar.SetCookies(nil, []*http.Cookie{auth.SessionCookie(token, false)})
		return jar
	}
	resp, body := h.do(t, http.MethodPost, "/auth/login", map[string]any{
		"login": username, "password": "correct horse battery",
	}, jar)
	statusCode(t, resp, body, http.StatusOK)
	return jar
}

// The full space flow: setup → create (slug derived, creator OWNER) → list
// → get → patch → delete (specs/api.md §2.3).
func TestSpaceEndpoints(t *testing.T) {
	h := newSpaceHarness(t)
	jar := newJar()
	runSetup(t, h, jar)

	// Create without a slug: derived from the name.
	resp, body := h.do(t, http.MethodPost, "/spaces", map[string]any{
		"name":        "Homelab",
		"description": "Racks and switches",
	}, jar)
	statusCode(t, resp, body, http.StatusCreated)
	if !contains(body, `"slug":"homelab"`) {
		t.Errorf("slug should be derived: %s", body)
	}
	if !contains(body, `"myRole":"OWNER"`) {
		t.Errorf("creator should be OWNER: %s", body)
	}
	spaceID := jsonField(t, body, "id")

	// A second space with the same name gets a de-duplicated slug.
	resp, body = h.do(t, http.MethodPost, "/spaces", map[string]any{"name": "Homelab"}, jar)
	statusCode(t, resp, body, http.StatusCreated)
	if !contains(body, `"slug":"homelab-2"`) {
		t.Errorf("slug should de-duplicate: %s", body)
	}

	// An explicit slug that is taken is a 409 CONFLICT naming the field.
	resp, body = h.do(t, http.MethodPost, "/spaces", map[string]any{
		"name": "Other", "slug": "homelab",
	}, jar)
	statusCode(t, resp, body, http.StatusConflict)
	if !contains(body, "CONFLICT") {
		t.Errorf("slug conflict: %s", body)
	}
	if !contains(body, `"field":"slug"`) {
		t.Errorf("slug conflict should name the field: %s", body)
	}

	// A malformed explicit slug is 400 VALIDATION_FAILED, not 500.
	resp, body = h.do(t, http.MethodPost, "/spaces", map[string]any{
		"name": "Bad", "slug": "Not Valid!",
	}, jar)
	statusCode(t, resp, body, http.StatusBadRequest)
	if !contains(body, "VALIDATION_FAILED") || !contains(body, "slug") {
		t.Errorf("invalid slug: %s", body)
	}

	// An invalid name is 400.
	resp, body = h.do(t, http.MethodPost, "/spaces", map[string]any{"name": ""}, jar)
	statusCode(t, resp, body, http.StatusBadRequest)

	// List shows both spaces.
	resp, body = h.do(t, http.MethodGet, "/spaces", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	if !contains(body, `"slug":"homelab"`) || !contains(body, `"slug":"homelab-2"`) {
		t.Errorf("list should contain both spaces: %s", body)
	}

	// Get by id.
	resp, body = h.do(t, http.MethodGet, "/spaces/"+spaceID, nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	if !contains(body, `"name":"Homelab"`) {
		t.Errorf("get: %s", body)
	}

	// Patch renames and clears the description with an empty string.
	resp, body = h.do(t, http.MethodPatch, "/spaces/"+spaceID, map[string]any{
		"name":        "Renamed",
		"description": "",
	}, jar)
	statusCode(t, resp, body, http.StatusOK)
	if !contains(body, `"name":"Renamed"`) {
		t.Errorf("patch: %s", body)
	}
	if !contains(body, `"description":null`) {
		t.Errorf("empty string should clear the description: %s", body)
	}

	// An empty patch is 400.
	resp, body = h.do(t, http.MethodPatch, "/spaces/"+spaceID, map[string]any{}, jar)
	statusCode(t, resp, body, http.StatusBadRequest)

	// Delete is 204 and the space is gone.
	resp, _ = h.do(t, http.MethodDelete, "/spaces/"+spaceID, nil, jar)
	statusCode(t, resp, nil, http.StatusNoContent)
	resp, body = h.do(t, http.MethodGet, "/spaces/"+spaceID, nil, jar)
	statusCode(t, resp, body, http.StatusNotFound)
}

// An unknown id is 404; unauthenticated callers get 401.
func TestSpaceNotFoundAndAuth(t *testing.T) {
	h := newSpaceHarness(t)
	jar := newJar()
	runSetup(t, h, jar)

	resp, body := h.do(t, http.MethodGet, "/spaces/00000000-0000-7000-8000-000000000000", nil, jar)
	statusCode(t, resp, body, http.StatusNotFound)

	resp, _ = h.do(t, http.MethodGet, "/spaces", nil, newJar())
	statusCode(t, resp, nil, http.StatusUnauthorized)

	resp, _ = h.do(t, http.MethodPost, "/spaces", map[string]any{"name": "X"}, newJar())
	statusCode(t, resp, nil, http.StatusUnauthorized)
}

// Visibility decides what other users see: PRIVATE spaces are 404 for
// non-members, PUBLIC spaces are readable, and only owners may patch.
func TestSpaceVisibility(t *testing.T) {
	h := newSpaceHarness(t)
	ann := newJar()
	runSetup(t, h, ann) // ann is ADMIN

	resp, body := h.do(t, http.MethodPost, "/spaces", map[string]any{
		"name": "Public wiki",
	}, ann)
	statusCode(t, resp, body, http.StatusCreated)
	publicID := jsonField(t, body, "id")

	// Visibility is set by PATCH, never at create time (api.md §2.3).
	resp, body = h.do(t, http.MethodPatch, "/spaces/"+publicID, map[string]any{
		"visibility": "PUBLIC",
	}, ann)
	statusCode(t, resp, body, http.StatusOK)

	resp, body = h.do(t, http.MethodPost, "/spaces", map[string]any{
		"name": "Secret",
	}, ann)
	statusCode(t, resp, body, http.StatusCreated)
	privateID := jsonField(t, body, "id")

	bob := signInUser(t, h, "bob", "MEMBER")

	// bob sees only the public space.
	resp, body = h.do(t, http.MethodGet, "/spaces", nil, bob)
	statusCode(t, resp, body, http.StatusOK)
	if !contains(body, `"slug":"public-wiki"`) {
		t.Errorf("bob should see the public space: %s", body)
	}
	if contains(body, `"slug":"secret"`) {
		t.Errorf("bob must not see the private space: %s", body)
	}

	// Private: 404, public: 200 with myRole VIEWER.
	resp, body = h.do(t, http.MethodGet, "/spaces/"+privateID, nil, bob)
	statusCode(t, resp, body, http.StatusNotFound)
	resp, body = h.do(t, http.MethodGet, "/spaces/"+publicID, nil, bob)
	statusCode(t, resp, body, http.StatusOK)
	if !contains(body, `"myRole":"VIEWER"`) {
		t.Errorf("non-member role: %s", body)
	}

	// bob cannot patch either space: private is 404, public is 403.
	resp, body = h.do(t, http.MethodPatch, "/spaces/"+privateID, map[string]any{"name": "Hijacked"}, bob)
	statusCode(t, resp, body, http.StatusNotFound)
	resp, body = h.do(t, http.MethodPatch, "/spaces/"+publicID, map[string]any{"name": "Hijacked"}, bob)
	statusCode(t, resp, body, http.StatusForbidden)
}
