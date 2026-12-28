//go:build integration

package api_test

// Revisions endpoints (M3-T05a, specs/api.md §2.7): listing with cursor
// pagination, one full revision, restore as a normal save, and the If-Match
// rules.

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
)

// decodeJSON unmarshals a response body into v.
func decodeJSON(t *testing.T, body []byte, v any) {
	t.Helper()
	if err := json.Unmarshal(body, v); err != nil {
		t.Fatal(err)
	}
}

// mustPutPage saves a page with If-Match and returns the new ETag.
func mustPutPage(t *testing.T, h *harness, jar *cookieJar, pageID, content, etag string) string {
	t.Helper()
	resp, body := h.do2(t, http.MethodPut, "/pages/"+pageID, map[string]any{
		"title": "Doc", "icon": nil, "frontmatterRaw": "", "contentMd": content,
	}, jar, etag)
	statusCode(t, resp, body, http.StatusOK)
	return resp.Header.Get("ETag")
}

// ageRevisions moves every revision of a page past the coalescing window so
// the next save starts a new revision.
func ageRevisions(t *testing.T, h *harness, pageID string) {
	t.Helper()
	err := h.q.BackdatePageRevisions(context.Background(), db.BackdatePageRevisionsParams{
		CreatedAt: pgtype.Timestamptz{Time: time.Now().Add(-11 * time.Minute), Valid: true},
		PageID:    pgutil.UUID(uuid.MustParse(pageID)),
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPageRevisions(t *testing.T) {
	h := newPageHarness(t)
	jar := newJar()
	runSetup(t, h, jar)

	spaceID := createSpaceReq(t, h, jar, map[string]any{"name": "Notes"})
	resp, body := h.do(t, http.MethodPost, "/pages", map[string]any{
		"spaceId": spaceID, "title": "Doc", "contentMd": "zero\n",
	}, jar)
	statusCode(t, resp, body, http.StatusCreated)
	pageID := jsonField(t, body, "id")
	resp, body = h.do(t, http.MethodGet, "/pages/"+pageID, nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	etag := resp.Header.Get("ETag")

	// Three saves in separate coalescing windows: three revisions.
	etag = mustPutPage(t, h, jar, pageID, "one\n", etag)
	ageRevisions(t, h, pageID)
	etag = mustPutPage(t, h, jar, pageID, "two\n", etag)
	ageRevisions(t, h, pageID)
	mustPutPage(t, h, jar, pageID, "three\n", etag)

	// List: newest first, with the author.
	resp, body = h.do(t, http.MethodGet, "/pages/"+pageID+"/revisions", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	if !strings.Contains(string(body), `"displayName"`) {
		t.Fatalf("list missing author displayName: %s", body)
	}

	// One revision per save; fetch the newest via the list, then the full body.
	var listed struct {
		Items []struct {
			ID          string `json:"id"`
			PageVersion int    `json:"pageVersion"`
			Title       string `json:"title"`
			Author      *struct {
				ID          string `json:"id"`
				DisplayName string `json:"displayName"`
			} `json:"author"`
		} `json:"items"`
		NextCursor *string `json:"nextCursor"`
	}
	decodeJSON(t, body, &listed)
	if len(listed.Items) != 3 {
		t.Fatalf("items = %d, want 3: %s", len(listed.Items), body)
	}
	newestID := listed.Items[0].ID

	resp, body = h.do(t, http.MethodGet, "/pages/"+pageID+"/revisions/"+newestID, nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	if !strings.Contains(string(body), `"contentMd":"three\n"`) {
		t.Fatalf("newest revision content wrong: %s", body)
	}

	// Cursor pagination with limit=1 walks all three.
	resp, body = h.do(t, http.MethodGet, "/pages/"+pageID+"/revisions?limit=1", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	decodeJSON(t, body, &listed)
	if len(listed.Items) != 1 || listed.NextCursor == nil {
		t.Fatalf("limit=1 list wrong: %s", body)
	}
	resp, body = h.do(t, http.MethodGet, "/pages/"+pageID+"/revisions?limit=1&cursor="+*listed.NextCursor, nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	decodeJSON(t, body, &listed)
	if len(listed.Items) != 1 || listed.Items[0].ID == newestID {
		t.Fatalf("cursor walk wrong: %s", body)
	}

	// A revision id from another page: 404.
	otherID := jsonField(t, mustCreatePage(t, h, jar, spaceID), "id")
	resp, body = h.do(t, http.MethodGet, "/pages/"+otherID+"/revisions/"+newestID, nil, jar)
	statusCode(t, resp, body, http.StatusNotFound)
}

// Restore saves the revision's state over the page: new version, restored
// content, and a new revision.
func TestPageRevisionRestore(t *testing.T) {
	h := newPageHarness(t)
	jar := newJar()
	runSetup(t, h, jar)

	spaceID := createSpaceReq(t, h, jar, map[string]any{"name": "Notes"})
	resp, body := h.do(t, http.MethodPost, "/pages", map[string]any{
		"spaceId": spaceID, "title": "Doc", "contentMd": "old\n",
	}, jar)
	statusCode(t, resp, body, http.StatusCreated)
	pageID := jsonField(t, body, "id")
	resp, body = h.do(t, http.MethodGet, "/pages/"+pageID, nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	etag := resp.Header.Get("ETag")

	// The oldest snapshot: age it so it is its own revision.
	etag = mustPutPage(t, h, jar, pageID, "old2\n", etag)
	ageRevisions(t, h, pageID)

	// List to find the "old2" revision.
	resp, body = h.do(t, http.MethodGet, "/pages/"+pageID+"/revisions", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	var listed struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	decodeJSON(t, body, &listed)
	if len(listed.Items) == 0 {
		t.Fatal("no revisions listed")
	}
	targetID := listed.Items[len(listed.Items)-1].ID // oldest

	// Restore rules first: 428 without If-Match.
	resp, body = h.do(t, http.MethodPost, "/pages/"+pageID+"/revisions/"+targetID+"/restore", nil, jar)
	statusCode(t, resp, body, http.StatusPreconditionRequired)

	// Restore with the current ETag.
	resp, body = h.do2(t, http.MethodPost, "/pages/"+pageID+"/revisions/"+targetID+"/restore", nil, jar, etag)
	statusCode(t, resp, body, http.StatusOK)
	if !strings.Contains(string(body), `"contentMd":"old2\n"`) {
		t.Fatalf("restored content wrong: %s", body)
	}
	newETag := resp.Header.Get("ETag")
	if newETag == "" || newETag == etag {
		t.Fatalf("restore should bump the ETag, got %q (was %q)", newETag, etag)
	}

	// Stale If-Match: 409.
	resp, body = h.do2(t, http.MethodPost, "/pages/"+pageID+"/revisions/"+targetID+"/restore", nil, jar, etag)
	statusCode(t, resp, body, http.StatusConflict)
}

// mustCreatePage creates a page in the space and returns its body.
func mustCreatePage(t *testing.T, h *harness, jar *cookieJar, spaceID string) []byte {
	t.Helper()
	resp, body := h.do(t, http.MethodPost, "/pages", map[string]any{
		"spaceId": spaceID, "title": "Other", "contentMd": "x\n",
	}, jar)
	statusCode(t, resp, body, http.StatusCreated)
	return body
}

// Restoring a revision of a trashed page is 409 CONFLICT (Q-014).
func TestPageRevisionRestoreTrashed(t *testing.T) {
	h := newPageHarness(t)
	jar := newJar()
	runSetup(t, h, jar)

	spaceID := createSpaceReq(t, h, jar, map[string]any{"name": "Notes"})
	pageID := jsonField(t, mustCreatePage(t, h, jar, spaceID), "id")
	resp, body := h.do(t, http.MethodGet, "/pages/"+pageID, nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	etag := mustPutPage(t, h, jar, pageID, "one\n", resp.Header.Get("ETag"))
	resp, body = h.do(t, http.MethodGet, "/pages/"+pageID+"/revisions", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	var listed struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	decodeJSON(t, body, &listed)
	resp, body = h.do(t, http.MethodDelete, "/pages/"+pageID, nil, jar)
	statusCode(t, resp, body, http.StatusNoContent)

	resp, body = h.do2(t, http.MethodPost, "/pages/"+pageID+"/revisions/"+listed.Items[0].ID+"/restore", nil, jar, etag)
	statusCode(t, resp, body, http.StatusConflict)
	if !strings.Contains(string(body), `"code":"CONFLICT"`) {
		t.Fatalf("wrong error code: %s", body)
	}
}
