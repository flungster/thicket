//go:build integration

package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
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

// newPageHarness builds the API server with the space and page services.
func newPageHarness(t *testing.T) *harness {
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
		Page:          page.New(pool, nil),
		SetupGate:     httpx.NewSetupGate(nil),
	}).Handler())
	t.Cleanup(srv.Close)
	return &harness{srv: srv, pool: pool, q: q}
}

// createSpace posts a space and returns its id.
func createSpaceReq(t *testing.T, h *harness, jar *cookieJar, body map[string]any) string {
	t.Helper()
	resp, payload := h.do(t, http.MethodPost, "/spaces", body, jar)
	statusCode(t, resp, payload, http.StatusCreated)
	return jsonField(t, payload, "id")
}

// The full page flow: create → get (ETag) → put (If-Match) → move → tree →
// delete (specs/api.md §2.4).
func TestPageEndpoints(t *testing.T) {
	h := newPageHarness(t)
	jar := newJar()
	runSetup(t, h, jar)

	spaceID := createSpaceReq(t, h, jar, map[string]any{"name": "Notes"})

	// Create a root page.
	resp, body := h.do(t, http.MethodPost, "/pages", map[string]any{
		"spaceId": spaceID, "title": "Root", "contentMd": "# Root\n",
	}, jar)
	statusCode(t, resp, body, http.StatusCreated)
	rootID := jsonField(t, body, "id")

	// A child page after the root among its own (empty) sibling set.
	resp, body = h.do(t, http.MethodPost, "/pages", map[string]any{
		"spaceId": spaceID, "parentId": rootID, "title": "Child",
	}, jar)
	statusCode(t, resp, body, http.StatusCreated)
	childID := jsonField(t, body, "id")

	// Get: ETag header and breadcrumbs.
	resp, body = h.do(t, http.MethodGet, "/pages/"+childID, nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	if etag := resp.Header.Get("ETag"); etag != `"1"` {
		t.Errorf("ETag = %q, want %q", etag, `"1"`)
	}
	if !contains(body, `"title":"Root"`) {
		t.Errorf("breadcrumbs missing: %s", body)
	}
	if !contains(body, `"breadcrumbs":[{"icon":null,"id":"`+rootID+`","isCollection":false,"title":"Root"}]`) {
		t.Errorf("breadcrumb must say whether it is a collection: %s", body)
	}

	// Put with the right ETag: version bumps.
	resp, body = h.do2(t, http.MethodPut, "/pages/"+childID, map[string]any{
		"title": "Renamed", "contentMd": "new body",
	}, jar, `"1"`)
	statusCode(t, resp, body, http.StatusOK)
	if etag := resp.Header.Get("ETag"); etag != `"2"` {
		t.Errorf("new ETag = %q, want %q", etag, `"2"`)
	}

	// Put without If-Match: 428 PRECONDITION_REQUIRED.
	resp, body = h.do(t, http.MethodPut, "/pages/"+childID, map[string]any{"title": "X"}, jar)
	statusCode(t, resp, body, http.StatusPreconditionRequired)
	if !contains(body, "PRECONDITION_REQUIRED") {
		t.Errorf("428 body: %s", body)
	}

	// Put with a stale ETag: 409 VERSION_CONFLICT with currentVersion.
	resp, body = h.do2(t, http.MethodPut, "/pages/"+childID, map[string]any{"title": "X"}, jar, `"1"`)
	statusCode(t, resp, body, http.StatusConflict)
	if !contains(body, "VERSION_CONFLICT") || !contains(body, `"currentVersion":2`) {
		t.Errorf("conflict details: %s", body)
	}

	// Invalid front-matter on put: 400 on frontmatterRaw.
	resp, body = h.do2(t, http.MethodPut, "/pages/"+childID, map[string]any{
		"title": "X", "frontmatterRaw": "oops: [\n",
	}, jar, `"2"`)
	statusCode(t, resp, body, http.StatusBadRequest)
	if !contains(body, "frontmatterRaw") {
		t.Errorf("front-matter field: %s", body)
	}

	// Tree: root lists the page, root's children list the child.
	resp, body = h.do(t, http.MethodGet, "/spaces/"+spaceID+"/tree", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	if !contains(body, `"id":"`+rootID+`"`) || !contains(body, `"hasChildren":true`) {
		t.Errorf("root tree: %s", body)
	}
	resp, body = h.do(t, http.MethodGet, "/spaces/"+spaceID+"/tree?parentId="+rootID, nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	if !contains(body, `"id":"`+childID+`"`) || contains(body, `"hasChildren":true`) {
		t.Errorf("child tree: %s", body)
	}

	// Move the child next to the root (parentId null).
	resp, body = h.do(t, http.MethodPost, "/pages/"+childID+"/move", map[string]any{
		"parentId": nil,
	}, jar)
	statusCode(t, resp, body, http.StatusOK)
	if !contains(body, `"parentId":null`) {
		t.Errorf("move to root: %s", body)
	}

	// A second root page inserted after the child.
	resp, body = h.do(t, http.MethodPost, "/pages", map[string]any{
		"spaceId": spaceID, "title": "Second", "afterId": childID,
	}, jar)
	statusCode(t, resp, body, http.StatusCreated)
	secondID := jsonField(t, body, "id")

	resp, body = h.do(t, http.MethodGet, "/spaces/"+spaceID+"/tree", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	if strings.Index(string(body), `"id":"`+childID+`"`) > strings.Index(string(body), `"id":"`+secondID+`"`) {
		t.Errorf("afterId ordering wrong: %s", body)
	}

	// Reordering with afterId (no parentId) keeps the parent.
	resp, body = h.do(t, http.MethodPost, "/pages/"+secondID+"/move", map[string]any{
		"afterId": rootID,
	}, jar)
	statusCode(t, resp, body, http.StatusOK)

	// Delete the child: subtree gone.
	resp, _ = h.do(t, http.MethodDelete, "/pages/"+childID, nil, jar)
	statusCode(t, resp, nil, http.StatusNoContent)
	resp, body = h.do(t, http.MethodGet, "/pages/"+childID, nil, jar)
	statusCode(t, resp, body, http.StatusNotFound)
}

// Move into the page's own subtree is a 400 VALIDATION_FAILED.
func TestPageMoveIntoOwnSubtree(t *testing.T) {
	h := newPageHarness(t)
	jar := newJar()
	runSetup(t, h, jar)

	spaceID := createSpaceReq(t, h, jar, map[string]any{"name": "Notes"})
	resp, body := h.do(t, http.MethodPost, "/pages", map[string]any{"spaceId": spaceID, "title": "Root"}, jar)
	statusCode(t, resp, body, http.StatusCreated)
	rootID := jsonField(t, body, "id")
	resp, body = h.do(t, http.MethodPost, "/pages", map[string]any{"spaceId": spaceID, "parentId": rootID, "title": "Child"}, jar)
	statusCode(t, resp, body, http.StatusCreated)
	childID := jsonField(t, body, "id")

	resp, body = h.do(t, http.MethodPost, "/pages/"+rootID+"/move", map[string]any{"parentId": childID}, jar)
	statusCode(t, resp, body, http.StatusBadRequest)
	if !contains(body, "VALIDATION_FAILED") {
		t.Errorf("subtree move: %s", body)
	}

	// An empty body is 400 too.
	resp, _ = h.do(t, http.MethodPost, "/pages/"+rootID+"/move", map[string]any{}, jar)
	statusCode(t, resp, nil, http.StatusBadRequest)
}

// Unauthenticated 401s and invisible pages 404.
func TestPageAuthAndVisibility(t *testing.T) {
	h := newPageHarness(t)
	ann := newJar()
	runSetup(t, h, ann)

	spaceID := createSpaceReq(t, h, ann, map[string]any{"name": "Secret"})
	resp, body := h.do(t, http.MethodPost, "/pages", map[string]any{"spaceId": spaceID, "title": "Hidden"}, ann)
	statusCode(t, resp, body, http.StatusCreated)
	pageID := jsonField(t, body, "id")

	resp, _ = h.do(t, http.MethodGet, "/pages/"+pageID, nil, newJar())
	statusCode(t, resp, nil, http.StatusUnauthorized)

	bob := signInUser(t, h, "bob", "MEMBER")
	resp, body = h.do(t, http.MethodGet, "/pages/"+pageID, nil, bob)
	statusCode(t, resp, body, http.StatusNotFound)
	resp, body = h.do(t, http.MethodPost, "/pages/"+pageID+"/move", map[string]any{"parentId": nil}, bob)
	statusCode(t, resp, body, http.StatusNotFound)

	// bob cannot even create a page in the private space.
	resp, body = h.do(t, http.MethodPost, "/pages", map[string]any{"spaceId": spaceID, "title": "X"}, bob)
	statusCode(t, resp, body, http.StatusNotFound)
}

// Moving into an unreadable destination reveals nothing: 404 for
// spaces the caller cannot read, 403 only for visible-but-not-editable ones
// (specs/api.md §1.6).
func TestPageMoveInvisibleDestination(t *testing.T) {
	h := newPageHarness(t)
	ann := newJar()
	runSetup(t, h, ann)

	private := createSpaceReq(t, h, ann, map[string]any{"name": "Private"})
	public := createSpaceReq(t, h, ann, map[string]any{"name": "Public"})
	// Visibility is set by PATCH, never at create time (api.md §2.3).
	resp, body := h.do(t, http.MethodPatch, "/spaces/"+public, map[string]any{"visibility": "PUBLIC"}, ann)
	statusCode(t, resp, body, http.StatusOK)

	bob := signInUser(t, h, "bob", "MEMBER")
	bobSpace := createSpaceReq(t, h, bob, map[string]any{"name": "Bob"})
	resp, body = h.do(t, http.MethodPost, "/pages", map[string]any{"spaceId": bobSpace, "title": "Mine"}, bob)
	statusCode(t, resp, body, http.StatusCreated)
	pageID := jsonField(t, body, "id")

	// Ann's private space: bob cannot read it, so the move is a 404.
	resp, body = h.do(t, http.MethodPost, "/pages/"+pageID+"/move", map[string]any{"spaceId": private}, bob)
	statusCode(t, resp, body, http.StatusNotFound)

	// A PUBLIC space: bob can read but not edit, so the move is a 403.
	resp, body = h.do(t, http.MethodPost, "/pages/"+pageID+"/move", map[string]any{"spaceId": public}, bob)
	statusCode(t, resp, body, http.StatusForbidden)

	// The same rules apply when the destination is a parent page.
	resp, body = h.do(t, http.MethodPost, "/pages", map[string]any{"spaceId": private, "title": "Hidden parent"}, ann)
	statusCode(t, resp, body, http.StatusCreated)
	hiddenParent := jsonField(t, body, "id")
	resp, body = h.do(t, http.MethodPost, "/pages", map[string]any{"spaceId": public, "title": "Visible parent"}, ann)
	statusCode(t, resp, body, http.StatusCreated)
	visibleParent := jsonField(t, body, "id")

	resp, body = h.do(t, http.MethodPost, "/pages/"+pageID+"/move", map[string]any{"parentId": hiddenParent}, bob)
	statusCode(t, resp, body, http.StatusNotFound)
	resp, body = h.do(t, http.MethodPost, "/pages/"+pageID+"/move", map[string]any{"parentId": visibleParent}, bob)
	statusCode(t, resp, body, http.StatusForbidden)
}

// Admin powers do not extend to deleted or missing spaces: creating
// a page there is a 404, never a write into a soft-deleted space and never
// a 500 from the foreign key.
func TestPageAdminSpaceMustBeLive(t *testing.T) {
	h := newPageHarness(t)
	ann := newJar()
	runSetup(t, h, ann)

	spaceID := createSpaceReq(t, h, ann, map[string]any{"name": "Doomed"})
	resp, _ := h.do(t, http.MethodDelete, "/spaces/"+spaceID, nil, ann)
	statusCode(t, resp, nil, http.StatusNoContent)

	resp, body := h.do(t, http.MethodPost, "/pages", map[string]any{"spaceId": spaceID, "title": "X"}, ann)
	statusCode(t, resp, body, http.StatusNotFound)

	resp, body = h.do(t, http.MethodPost, "/pages", map[string]any{
		"spaceId": "11111111-1111-1111-1111-111111111111", "title": "X",
	}, ann)
	statusCode(t, resp, body, http.StatusNotFound)
}

// do2 sends a request with an extra If-Match header.
func (h *harness) do2(t *testing.T, method, path string, body any, jar *cookieJar, ifMatch string) (*http.Response, []byte) {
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
	req.Header.Set("If-Match", ifMatch)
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

// Field limits are enforced once, in the services, and counted in
// characters, not bytes: 100 multi-byte runes fit a space name,
// 101 do not, and each failure names its field.
func TestFieldLimitsCountCharacters(t *testing.T) {
	h := newPageHarness(t)
	ann := newJar()
	runSetup(t, h, ann)

	resp, body := h.do(t, http.MethodPost, "/spaces", map[string]any{"name": strings.Repeat("é", 100)}, ann)
	statusCode(t, resp, body, http.StatusCreated)
	spaceID := jsonField(t, body, "id")

	resp, body = h.do(t, http.MethodPost, "/spaces", map[string]any{"name": strings.Repeat("é", 101)}, ann)
	statusCode(t, resp, body, http.StatusBadRequest)
	if !contains(body, `"name":"must be 1-100 characters"`) {
		t.Errorf("long space name: %s", body)
	}

	resp, body = h.do(t, http.MethodPost, "/pages", map[string]any{"spaceId": spaceID, "title": strings.Repeat("ü", 500)}, ann)
	statusCode(t, resp, body, http.StatusCreated)
	resp, body = h.do(t, http.MethodPost, "/pages", map[string]any{"spaceId": spaceID, "title": strings.Repeat("ü", 501)}, ann)
	statusCode(t, resp, body, http.StatusBadRequest)
	if !contains(body, `"title":"must be at most 500 characters"`) {
		t.Errorf("long page title: %s", body)
	}

	resp, body = h.do(t, http.MethodPatch, "/me", map[string]any{"displayName": ""}, ann)
	statusCode(t, resp, body, http.StatusBadRequest)
	if !contains(body, `"displayName":"must be 1-100 characters"`) {
		t.Errorf("empty display name: %s", body)
	}

	resp, body = h.do(t, http.MethodPost, "/me/password", map[string]any{
		"currentPassword": "whatever", "newPassword": "short",
	}, ann)
	statusCode(t, resp, body, http.StatusBadRequest)
	if !contains(body, `"newPassword":"must be 10-256 characters"`) {
		t.Errorf("short new password: %s", body)
	}
}

// A PUT leaves the text fields it omits as they are, and an empty one is
// rejected: neither may empty the page.
func TestPutPageKeepsOmittedFields(t *testing.T) {
	h := newPageHarness(t)
	jar := newJar()
	runSetup(t, h, jar)
	spaceID := createSpaceReq(t, h, jar, map[string]any{"name": "Notes"})
	resp, body := h.do(t, http.MethodPost, "/pages", map[string]any{
		"spaceId": spaceID, "title": "Doc", "frontmatterRaw": "a: 1\n", "contentMd": "keep me",
	}, jar)
	statusCode(t, resp, body, http.StatusCreated)
	var created struct{ ID string }
	decodeJSON(t, body, &created)

	resp, body = h.do2(t, http.MethodPut, "/pages/"+created.ID, map[string]any{}, jar, `"1"`)
	statusCode(t, resp, body, http.StatusBadRequest)

	resp, body = h.do2(t, http.MethodPut, "/pages/"+created.ID, map[string]any{"title": "New"}, jar, `"1"`)
	statusCode(t, resp, body, http.StatusOK)
	for _, want := range []string{`"title":"New"`, `"frontmatterRaw":"a: 1\n"`, `"contentMd":"keep me"`} {
		if !contains(body, want) {
			t.Errorf("response lacks %s: %s", want, body)
		}
	}
}

// A body over the cap is 413 on both ways of writing a page.
func TestPageBodyOverCapIs413(t *testing.T) {
	h := newPageHarness(t)
	jar := newJar()
	runSetup(t, h, jar)
	spaceID := createSpaceReq(t, h, jar, map[string]any{"name": "Notes"})
	resp, body := h.do(t, http.MethodPost, "/pages", map[string]any{"spaceId": spaceID, "title": "Doc"}, jar)
	statusCode(t, resp, body, http.StatusCreated)
	var created struct{ ID string }
	decodeJSON(t, body, &created)
	big := strings.Repeat("x", 1<<20+1)

	resp, body = h.do2(t, http.MethodPut, "/pages/"+created.ID, map[string]any{"contentMd": big}, jar, `"1"`)
	statusCode(t, resp, body, http.StatusRequestEntityTooLarge)
	if !contains(body, "PAYLOAD_TOO_LARGE") {
		t.Errorf("JSON PUT: %s", body)
	}
	resp, body = h.doRaw(t, http.MethodPut, "/pages/"+created.ID+"/raw", "text/markdown", big, jar, `"1"`)
	statusCode(t, resp, body, http.StatusRequestEntityTooLarge)
	if !contains(body, "PAYLOAD_TOO_LARGE") {
		t.Errorf("raw PUT: %s", body)
	}
}
