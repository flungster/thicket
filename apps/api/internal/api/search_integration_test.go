//go:build integration

package api_test

// Search endpoints (M2-T07a, specs/api.md §2.6): GET /search and
// GET /pages/suggest, including permission filtering and the recent-pages
// fallback for an empty suggest query.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/flungster/thicket/apps/api/internal/api"
	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/search"
	"github.com/flungster/thicket/apps/api/internal/setting"
	"github.com/flungster/thicket/apps/api/internal/setup"
	"github.com/flungster/thicket/apps/api/internal/space"
	"github.com/flungster/thicket/apps/api/internal/testdb"
)

// newSearchHarness builds the API server with the search wiring.
func newSearchHarness(t *testing.T) *harness {
	t.Helper()
	ctx := context.Background()
	h := testdb.Setup(ctx, t)
	pool := h.NewDB(ctx, t)

	q := db.New(pool)
	settings := setting.New(q)
	authSvc := auth.New(q, settings)
	authenticator := auth.NewAuthenticator(authSvc)
	pageSvc := page.New(pool, nil)
	gate := httpx.NewSetupGate(nil)
	srv := httptest.NewServer(api.NewServer(api.Deps{
		Auth:          authSvc,
		Authenticator: authenticator,
		Limiter:       auth.NewLoginLimiter(),
		Setup:         setup.New(pool),
		Space:         space.New(pool),
		Page:          pageSvc,
		Search:        search.NewHandlers(pool, search.NewPostgres(pool), pageSvc, authenticator, gate),
		SetupGate:     gate,
	}).Handler())
	t.Cleanup(srv.Close)
	return &harness{srv: srv, pool: pool, q: q}
}

// searchJSON decodes a 200 JSON body of an endpoint test.
func searchJSON(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatalf("decode body: %v: %s", err, body)
	}
	return m
}

func createSearchPage(t *testing.T, h *harness, jar *cookieJar, body map[string]any) string {
	t.Helper()
	resp, payload := h.do(t, http.MethodPost, "/pages", body, jar)
	statusCode(t, resp, payload, http.StatusCreated)
	return jsonField(t, payload, "id")
}

func TestSearchEndpoint(t *testing.T) {
	h := newSearchHarness(t)
	jar := newJar()
	runSetup(t, h, jar)

	resp, payload := h.do(t, http.MethodPost, "/spaces", map[string]any{"name": "Notes"}, jar)
	statusCode(t, resp, payload, http.StatusCreated)
	spaceID := jsonField(t, payload, "id")

	createSearchPage(t, h, jar, map[string]any{
		"spaceId": spaceID, "title": "Quokkas",
		"contentMd": "Quokkas are small round marsupials. Wallabies are not.",
	})
	createSearchPage(t, h, jar, map[string]any{
		"spaceId": spaceID, "title": "Wallabies",
		"contentMd": "Wallabies are tall and lanky.",
	})

	resp, body := h.do(t, http.MethodGet, "/search?q=quokkas", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	items := searchJSON(t, body)["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("items = %v", items)
	}
	item := items[0].(map[string]any)
	if item["page"].(map[string]any)["title"] != "Quokkas" {
		t.Fatalf("page = %v", item["page"])
	}
	if item["spaceName"] != "Notes" {
		t.Fatalf("spaceName = %v", item["spaceName"])
	}
	snippet, _ := item["snippet"].(string)
	if !strings.Contains(snippet, "<mark>") {
		t.Fatalf("snippet lacks <mark>: %q", snippet)
	}
	if strings.ContainsAny(strings.NewReplacer("<mark>", "", "</mark>", "").Replace(snippet), "<>") {
		t.Fatalf("snippet has raw tags: %q", snippet)
	}
	if _, ok := item["rank"]; !ok {
		t.Fatal("rank missing")
	}

	// No match: empty items.
	resp, body = h.do(t, http.MethodGet, "/search?q=platypus", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	if n := len(searchJSON(t, body)["items"].([]any)); n != 0 {
		t.Fatalf("items = %v", body)
	}

	// Missing q is a binding error.
	resp, _ = h.do(t, http.MethodGet, "/search", nil, jar)
	statusCode(t, resp, nil, http.StatusBadRequest)
}

// A malformed cursor is a request error, never a 500: 400
// VALIDATION_FAILED with the cursor field (api.md §1.2), for the
// search cursor and the tag-pages cursor alike.
func TestBadCursorsAreValidationErrors(t *testing.T) {
	h := newSearchHarness(t)
	jar := newJar()
	runSetup(t, h, jar)

	for _, path := range []string{
		"/search?q=x&cursor=!!!not-a-cursor!!!",
		"/tags/guides/pages?cursor=!!!not-a-cursor!!!",
	} {
		resp, body := h.do(t, http.MethodGet, path, nil, jar)
		statusCode(t, resp, body, http.StatusBadRequest)
		if !strings.Contains(string(body), "VALIDATION_FAILED") {
			t.Fatalf("%s: %s", path, body)
		}
		if !strings.Contains(string(body), "cursor") {
			t.Fatalf("%s: no cursor detail: %s", path, body)
		}
	}
}

// Limits follow api.md: search defaults to 50 and caps at 200 (§1.3);
// suggest caps at 10 (§2.6). More matching pages than either clamp exist,
// so a reverted default of 20 or an uncapped limit cannot slip past.
func TestLimitClamps(t *testing.T) {
	h := newSearchHarness(t)
	jar := newJar()
	runSetup(t, h, jar)

	resp, payload := h.do(t, http.MethodPost, "/spaces", map[string]any{"name": "Limits"}, jar)
	statusCode(t, resp, payload, http.StatusCreated)
	spaceID := jsonField(t, payload, "id")

	// 201 pages that all match the query, created through the page service
	// rather than 201 raw INSERTs (AGENTS.md §3.6 forbids SQL strings in
	// Go, and the service is the only writer that fills every column).
	pageSvc := page.New(h.pool, nil)
	authSvc := auth.New(h.q, setting.New(h.q))
	admin, err := authSvc.GetUserByLogin(context.Background(), "ann")
	if err != nil {
		t.Fatalf("load admin: %v", err)
	}
	limitsSpace := uuid.MustParse(spaceID)
	for i := 1; i <= 201; i++ {
		if _, err := pageSvc.Create(context.Background(), admin, page.CreateInput{
			SpaceID:   limitsSpace,
			Title:     fmt.Sprintf("Wombat %d", i),
			ContentMD: "wombats are stocky marsupials",
		}); err != nil {
			t.Fatalf("create Wombat %d: %v", i, err)
		}
	}

	// Suggest over the cap clamps to 10.
	resp, body := h.do(t, http.MethodGet, "/pages/suggest?q=wombat&limit=500", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	if n := len(searchJSON(t, body)["items"].([]any)); n != 10 {
		t.Fatalf("suggest limit=500: %d items, want 10", n)
	}

	// Search without a limit uses the default of 50 and hands back a
	// cursor for the rest.
	resp, body = h.do(t, http.MethodGet, "/search?q=wombat", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	got := searchJSON(t, body)
	if n := len(got["items"].([]any)); n != 50 {
		t.Fatalf("search default: %d items, want 50", n)
	}
	if c, _ := got["nextCursor"].(string); c == "" {
		t.Fatalf("search default: no nextCursor")
	}

	// Search over the cap clamps to 200.
	resp, body = h.do(t, http.MethodGet, "/search?q=wombat&limit=500", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	if n := len(searchJSON(t, body)["items"].([]any)); n != 200 {
		t.Fatalf("search limit=500: %d items, want 200", n)
	}

	// An explicit small limit is honoured.
	resp, body = h.do(t, http.MethodGet, "/search?q=wombat&limit=1", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	if n := len(searchJSON(t, body)["items"].([]any)); n != 1 {
		t.Fatalf("search limit=1: %d items, want 1", n)
	}
}

func TestSuggestEndpoint(t *testing.T) {
	h := newSearchHarness(t)
	jar := newJar()
	runSetup(t, h, jar)

	resp, payload := h.do(t, http.MethodPost, "/spaces", map[string]any{"name": "Notes"}, jar)
	statusCode(t, resp, payload, http.StatusCreated)
	spaceID := jsonField(t, payload, "id")

	facts := createSearchPage(t, h, jar, map[string]any{"spaceId": spaceID, "title": "Quokka facts"})
	createSearchPage(t, h, jar, map[string]any{"spaceId": spaceID, "title": "Marsupial watch"})

	// Prefix match first.
	resp, body := h.do(t, http.MethodGet, "/pages/suggest?q=quok", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	items := searchJSON(t, body)["items"].([]any)
	if len(items) == 0 || items[0].(map[string]any)["title"] != "Quokka facts" {
		t.Fatalf("suggest = %v", body)
	}

	// Visiting a page records the view that an empty q replays.
	resp, _ = h.do(t, http.MethodGet, "/pages/"+facts, nil, jar)
	statusCode(t, resp, nil, http.StatusOK)

	// Empty q: the caller's recent pages.
	resp, body = h.do(t, http.MethodGet, "/pages/suggest", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	recent := searchJSON(t, body)["items"].([]any)
	if len(recent) == 0 || len(recent) > 10 {
		t.Fatalf("recent suggest = %v", recent)
	}
}

// Pages in spaces the caller cannot read never appear in search or suggest.
func TestSearchRespectsPermissions(t *testing.T) {
	h := newSearchHarness(t)
	alice := newJar()
	runSetup(t, h, alice)

	resp, payload := h.do(t, http.MethodPost, "/spaces", map[string]any{"name": "Public"}, alice)
	statusCode(t, resp, payload, http.StatusCreated)
	publicID := jsonField(t, payload, "id")
	// Visibility is set through the patch, not at creation.
	resp, payload = h.do(t, http.MethodPatch, "/spaces/"+publicID, map[string]any{"visibility": "PUBLIC"}, alice)
	statusCode(t, resp, payload, http.StatusOK)
	createSearchPage(t, h, alice, map[string]any{
		"spaceId": publicID, "title": "Quokkas", "contentMd": "Quokkas are public.",
	})
	resp, payload = h.do(t, http.MethodPost, "/spaces", map[string]any{"name": "Secret", "visibility": "PRIVATE"}, alice)
	statusCode(t, resp, payload, http.StatusCreated)
	privateID := jsonField(t, payload, "id")
	createSearchPage(t, h, alice, map[string]any{
		"spaceId": privateID, "title": "Quokka secrets", "contentMd": "Quokkas are secret.",
	})

	bob := signInUser(t, h, "bob", "MEMBER")
	resp, body := h.do(t, http.MethodGet, "/search?q=quokkas", nil, bob)
	statusCode(t, resp, body, http.StatusOK)
	public := false
	for _, it := range searchJSON(t, body)["items"].([]any) {
		pageBody := it.(map[string]any)["page"].(map[string]any)
		switch pageBody["title"] {
		case "Quokkas":
			public = true
		case "Quokka secrets":
			t.Fatalf("private page leaked: %v", body)
		default:
			t.Fatalf("unexpected hit: %v", pageBody)
		}
	}
	if !public {
		t.Fatalf("public page missing for bob: %v", body)
	}

	// Suggest is scoped the same way.
	resp, body = h.do(t, http.MethodGet, "/pages/suggest?q=quokka", nil, bob)
	statusCode(t, resp, body, http.StatusOK)
	for _, it := range searchJSON(t, body)["items"].([]any) {
		if it.(map[string]any)["title"] == "Quokka secrets" {
			t.Fatalf("private page leaked to suggest: %v", body)
		}
	}
}
