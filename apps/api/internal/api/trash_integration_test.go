//go:build integration

package api_test

// Trash endpoints (M3-T06a, specs/api.md §2.7): list, restore and
// purge-now over HTTP.

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestTrashEndpoints(t *testing.T) {
	h := newPageHarness(t)
	jar := newJar()
	runSetup(t, h, jar)

	spaceID := createSpaceReq(t, h, jar, map[string]any{"name": "Notes"})
	resp, body := h.do(t, http.MethodPost, "/pages", map[string]any{
		"spaceId": spaceID, "title": "Doc", "contentMd": "x\n",
	}, jar)
	statusCode(t, resp, body, http.StatusCreated)
	pageID := jsonField(t, body, "id")

	// Empty trash before any deletion.
	resp, body = h.do(t, http.MethodGet, "/trash", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	if !strings.Contains(string(body), `"items":[]`) {
		t.Fatalf("trash not empty: %s", body)
	}

	// DELETE the page, then it shows in the trash with its space name.
	resp, body = h.do(t, http.MethodDelete, "/pages/"+pageID, nil, jar)
	statusCode(t, resp, body, http.StatusNoContent)
	resp, body = h.do(t, http.MethodGet, "/trash", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	if !strings.Contains(string(body), `"title":"Doc"`) || !strings.Contains(string(body), `"spaceName":"Notes"`) {
		t.Fatalf("trash listing wrong: %s", body)
	}

	// Restore: back to live with a new version.
	resp, body = h.do(t, http.MethodPost, "/trash/"+pageID+"/restore", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	if !strings.Contains(string(body), `"id":"`+pageID+`"`) {
		t.Fatalf("restored page wrong: %s", body)
	}
	resp, body = h.do(t, http.MethodGet, "/trash", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	if !strings.Contains(string(body), `"items":[]`) {
		t.Fatalf("trash not empty after restore: %s", body)
	}

	// Restoring a live page: 404.
	resp, body = h.do(t, http.MethodPost, "/trash/"+pageID+"/restore", nil, jar)
	statusCode(t, resp, body, http.StatusNotFound)

	// Purge of a live page: 404.
	resp, body = h.do(t, http.MethodDelete, "/trash/"+pageID, nil, jar)
	statusCode(t, resp, body, http.StatusNotFound)

	// Purge of a deleted page: 204 and a queued PURGE job with the page id.
	resp, body = h.do(t, http.MethodDelete, "/pages/"+pageID, nil, jar)
	statusCode(t, resp, body, http.StatusNoContent)
	resp, body = h.do(t, http.MethodDelete, "/trash/"+pageID, nil, jar)
	statusCode(t, resp, body, http.StatusNoContent)
	var jobs int
	err := h.pool.QueryRow(context.Background(), `
		SELECT count(*) FROM jobs
		WHERE job_kind_key = 'PURGE' AND job_status_key = 'QUEUED' AND payload->>'pageId' = $1`,
		pageID).Scan(&jobs)
	if err != nil {
		t.Fatal(err)
	}
	if jobs != 1 {
		t.Fatalf("queued purge jobs = %d, want 1", jobs)
	}

	// Unauthenticated: 401.
	resp, body = h.do(t, http.MethodGet, "/trash", nil, newJar())
	statusCode(t, resp, body, http.StatusUnauthorized)
}
