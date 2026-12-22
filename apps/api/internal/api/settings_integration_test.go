//go:build integration

package api_test

// Settings endpoints (M3-T07b, specs/api.md §2.7): admin-only access,
// defaults applied on GET, validation and atomicity on PATCH, and secrets
// never appearing.

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/api"
	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/setting"
	"github.com/flungster/thicket/apps/api/internal/setup"
	"github.com/flungster/thicket/apps/api/internal/space"
	"github.com/flungster/thicket/apps/api/internal/testdb"
)

// failingWrites passes reads through and fails every Exec, standing in for a
// database that breaks between the validation and the write.
type failingWrites struct{ *pgxpool.Pool }

func (failingWrites) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, errors.New("connection refused to db-host:5432")
}

// newSettingsHarness builds the API server with the settings service wired.
func newSettingsHarness(t *testing.T) *harness {
	t.Helper()
	return newSettingsHarnessOn(t, func(pool *pgxpool.Pool) db.DBTX { return pool })
}

func newSettingsHarnessOn(t *testing.T, settingsDB func(*pgxpool.Pool) db.DBTX) *harness {
	t.Helper()
	ctx := context.Background()
	h := testdb.Setup(ctx, t)
	pool := h.NewDB(ctx, t)

	q := db.New(pool)
	settings := setting.New(db.New(settingsDB(pool)))
	authSvc := auth.New(q, settings)
	srv := httptest.NewServer(api.NewServer(api.Deps{
		Auth:          authSvc,
		Authenticator: auth.NewAuthenticator(authSvc),
		Limiter:       auth.NewLoginLimiter(),
		Setup:         setup.New(pool),
		Space:         space.New(pool),
		Settings:      settings,
		SetupGate:     httpx.NewSetupGate(nil),
	}).Handler())
	t.Cleanup(srv.Close)
	return &harness{srv: srv, pool: pool, q: q}
}

func TestSettingsEndpoints(t *testing.T) {
	h := newSettingsHarness(t)
	jar := newJar()
	runSetup(t, h, jar)

	// GET: defaults applied, no secrets.
	resp, body := h.do(t, http.MethodGet, "/settings", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	text := string(body)
	for _, key := range []string{
		"workspace.name", "retention.trash_days", "retention.purge_time",
		"backup.enabled", "updates.check_enabled",
	} {
		if !strings.Contains(text, `"`+key+`"`) {
			t.Fatalf("GET /settings missing %q: %s", key, text)
		}
	}
	if strings.Contains(text, "secret.") {
		t.Fatalf("GET /settings leaked a secret: %s", text)
	}
	if !strings.Contains(text, `"retention.trash_days":30`) {
		t.Fatalf("default retention.trash_days missing: %s", text)
	}

	// PATCH: one valid key updates and returns the full map.
	resp, body = h.do(t, http.MethodPatch, "/settings", map[string]any{
		"retention.trash_days": 7,
	}, jar)
	statusCode(t, resp, body, http.StatusOK)
	if !strings.Contains(string(body), `"retention.trash_days":7`) {
		t.Fatalf("PATCH did not apply: %s", body)
	}
	resp, body = h.do(t, http.MethodGet, "/settings", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	if !strings.Contains(string(body), `"retention.trash_days":7`) {
		t.Fatalf("PATCH did not persist: %s", body)
	}

	// PATCH: an invalid value is a 400 and changes nothing.
	resp, body = h.do(t, http.MethodPatch, "/settings", map[string]any{
		"retention.trash_days": 99999,
	}, jar)
	statusCode(t, resp, body, http.StatusBadRequest)
	if !strings.Contains(string(body), `"fields":{"retention.trash_days":`) {
		t.Fatalf("400 missing details.fields: %s", body)
	}
	resp, body = h.do(t, http.MethodGet, "/settings", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	if !strings.Contains(string(body), `"retention.trash_days":7`) {
		t.Fatalf("invalid PATCH changed the value: %s", body)
	}

	// PATCH: an unknown key is a 400.
	resp, body = h.do(t, http.MethodPatch, "/settings", map[string]any{
		"no.such.key": 1,
	}, jar)
	statusCode(t, resp, body, http.StatusBadRequest)
	if !strings.Contains(string(body), `"fields":{"no.such.key":"unknown setting"}`) {
		t.Fatalf("400 missing details.fields: %s", body)
	}

	// PATCH: a secret key is rejected.
	resp, body = h.do(t, http.MethodPatch, "/settings", map[string]any{
		"secret.session_pepper": "x",
	}, jar)
	statusCode(t, resp, body, http.StatusBadRequest)

	// A member gets 403 on both.
	member := signInUser(t, h, "meg", "MEMBER")
	resp, body = h.do(t, http.MethodGet, "/settings", nil, member)
	statusCode(t, resp, body, http.StatusForbidden)
	resp, body = h.do(t, http.MethodPatch, "/settings", map[string]any{
		"retention.trash_days": 1,
	}, member)
	statusCode(t, resp, body, http.StatusForbidden)

	// Unauthenticated: 401.
	resp, body = h.do(t, http.MethodGet, "/settings", nil, newJar())
	statusCode(t, resp, body, http.StatusUnauthorized)
}

// A failing write is a 500 with the generic message, not a 400 echoing the
// database error (specs/api.md §1.2).
func TestSettingsDatabaseFailure(t *testing.T) {
	h := newSettingsHarnessOn(t, func(pool *pgxpool.Pool) db.DBTX { return failingWrites{pool} })
	jar := newJar()
	runSetup(t, h, jar)

	resp, body := h.do(t, http.MethodPatch, "/settings", map[string]any{
		"retention.trash_days": 7,
	}, jar)
	statusCode(t, resp, body, http.StatusInternalServerError)
	if strings.Contains(string(body), "db-host") {
		t.Fatalf("response leaked the database error: %s", body)
	}
}
