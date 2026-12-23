//go:build integration

package api_test

// Presence heartbeat endpoint (M3-T08a, specs/api.md §2.7): [viewer]
// heartbeat returns the other users active in the last 45 s; pages the
// caller cannot read answer 404.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/flungster/thicket/apps/api/internal/api"
	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/presence"
	"github.com/flungster/thicket/apps/api/internal/setting"
	"github.com/flungster/thicket/apps/api/internal/setup"
	"github.com/flungster/thicket/apps/api/internal/space"
	"github.com/flungster/thicket/apps/api/internal/testdb"
)

// newPresenceHarness builds the API server with a live presence store.
func newPresenceHarness(t *testing.T) *harness {
	t.Helper()
	ctx := context.Background()
	h := testdb.Setup(ctx, t)
	pool := h.NewDB(ctx, t)

	q := db.New(pool)
	settings := setting.New(q)
	authSvc := auth.New(q, settings)
	store := presence.New()
	t.Cleanup(store.Stop)
	pageSvc := page.New(pool)
	pageSvc.Presence = store
	srv := httptest.NewServer(api.NewServer(api.Deps{
		Auth:          authSvc,
		Authenticator: auth.NewAuthenticator(authSvc),
		Limiter:       auth.NewLoginLimiter(),
		Setup:         setup.New(pool),
		Space:         space.New(pool),
		Page:          pageSvc,
		SetupGate:     httpx.NewSetupGate(nil),
	}).Handler())
	t.Cleanup(srv.Close)
	return &harness{srv: srv, pool: pool, q: q}
}

func TestPresenceEndpoint(t *testing.T) {
	h := newPresenceHarness(t)
	ann := newJar()
	runSetup(t, h, ann)

	spaceID := createSpaceReq(t, h, ann, map[string]any{"name": "Notes"})
	resp, body := h.do(t, http.MethodPost, "/pages", map[string]any{
		"spaceId": spaceID, "title": "Shared doc", "contentMd": "hi\n",
	}, ann)
	statusCode(t, resp, body, http.StatusCreated)
	pageID := jsonField(t, body, "id")

	// First heartbeat: no other editors.
	resp, body = h.do(t, http.MethodPost, "/pages/"+pageID+"/presence", map[string]any{"editing": true}, ann)
	statusCode(t, resp, body, http.StatusOK)
	if contains(body, "displayName") {
		t.Fatalf("first beat = %s, want empty editors", body)
	}

	// A second user on the page sees the first and vice versa.
	bob := signInMember(t, h, spaceID, "bob", "EDITOR")
	resp, body = h.do(t, http.MethodPost, "/pages/"+pageID+"/presence", map[string]any{"editing": false}, bob)
	statusCode(t, resp, body, http.StatusOK)
	if !contains([]byte(strings.ToLower(string(body))), "ann") {
		t.Fatalf("bob's beat = %s, want ann listed", body)
	}
	if !contains(body, `"editing":true`) {
		t.Fatalf("bob's beat = %s, want ann marked as editing", body)
	}
	resp, body = h.do(t, http.MethodPost, "/pages/"+pageID+"/presence", map[string]any{"editing": true}, ann)
	statusCode(t, resp, body, http.StatusOK)
	if !contains([]byte(strings.ToLower(string(body))), "bob") {
		t.Fatalf("ann's beat = %s, want bob listed", body)
	}
	if !contains(body, `"editing":false`) {
		t.Fatalf("ann's beat = %s, want bob marked as reading", body)
	}

	// A caller without membership gets 404, not the editors list.
	outsider := signInUser(t, h, "eve", "MEMBER")
	resp, body = h.do(t, http.MethodPost, "/pages/"+pageID+"/presence", map[string]any{"editing": true}, outsider)
	statusCode(t, resp, body, http.StatusNotFound)

	// Unauthenticated: 401.
	resp, body = h.do(t, http.MethodPost, "/pages/"+pageID+"/presence", map[string]any{"editing": true}, newJar())
	statusCode(t, resp, body, http.StatusUnauthorized)
}
