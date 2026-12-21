//go:build integration

package api_test

import (
	"encoding/json"
	"net/http"
	"testing"
)

// recentIDs GETs /me/recent and returns the item ids in order.
func recentIDs(t *testing.T, h *harness, jar *cookieJar) []string {
	t.Helper()
	resp, body := h.do(t, http.MethodGet, "/me/recent", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	var list struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatalf("parse recent: %v", err)
	}
	ids := make([]string, 0, len(list.Items))
	for _, item := range list.Items {
		ids = append(ids, item.ID)
	}
	return ids
}

// newTestPage creates a page in the space and returns its id.
func newTestPage(t *testing.T, h *harness, jar *cookieJar, spaceID, title string) string {
	t.Helper()
	resp, body := h.do(t, http.MethodPost, "/pages", map[string]any{
		"spaceId": spaceID, "title": title,
	}, jar)
	statusCode(t, resp, body, http.StatusCreated)
	return jsonField(t, body, "id")
}

// visitPage GETs a page, asserting 200.
func visitPage(t *testing.T, h *harness, jar *cookieJar, path string) {
	t.Helper()
	resp, body := h.do(t, http.MethodGet, path, nil, jar)
	statusCode(t, resp, body, http.StatusOK)
}

// GET /me/recent tracks views: newest view first, repeat views move the
// page up, and pages the caller cannot read never appear
// (specs/api.md §2.4, §1.6).
func TestRecentPages(t *testing.T) {
	h := newPageHarness(t)
	jar := newJar()
	runSetup(t, h, jar)

	spaceID := createSpaceReq(t, h, jar, map[string]any{"name": "Recent"})
	first := newTestPage(t, h, jar, spaceID, "First")
	second := newTestPage(t, h, jar, spaceID, "Second")

	// Empty before any page view.
	if ids := recentIDs(t, h, jar); len(ids) != 0 {
		t.Errorf("recent before views = %v, want empty", ids)
	}

	// Visit First, then Second: newest view first.
	visitPage(t, h, jar, "/pages/"+first)
	visitPage(t, h, jar, "/pages/"+second)
	ids := recentIDs(t, h, jar)
	if len(ids) != 2 || ids[0] != second || ids[1] != first {
		t.Errorf("recent = %v, want [%s %s]", ids, second, first)
	}

	// Revisiting First moves it to the top.
	visitPage(t, h, jar, "/pages/"+first)
	ids = recentIDs(t, h, jar)
	if len(ids) != 2 || ids[0] != first || ids[1] != second {
		t.Errorf("recent after revisit = %v, want [%s %s]", ids, first, second)
	}

	// The limit parameter is honoured.
	resp, body := h.do(t, http.MethodGet, "/me/recent?limit=1", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	var list struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 {
		t.Errorf("limit=1 returned %d items", len(list.Items))
	}

	// A non-member of the private space sees nothing.
	outsider := signInUser(t, h, "outsider", "MEMBER")
	if ids := recentIDs(t, h, outsider); len(ids) != 0 {
		t.Errorf("outsider recent = %v, want empty", ids)
	}
}

// An ADMIN sees pages they viewed even in private spaces they are not a
// member of (specs/api.md §1.6: ADMIN sees everything, R1-F13).
func TestRecentPagesAdminSeesPrivate(t *testing.T) {
	h := newPageHarness(t)
	ann := newJar()
	runSetup(t, h, ann)

	spaceID := createSpaceReq(t, h, ann, map[string]any{"name": "Vault"})
	pageID := newTestPage(t, h, ann, spaceID, "Secret")

	// A second admin, not a member of the space.
	admin := signInUser(t, h, "root2", "ADMIN")
	visitPage(t, h, admin, "/pages/"+pageID)
	if ids := recentIDs(t, h, admin); len(ids) != 1 || ids[0] != pageID {
		t.Errorf("admin recent = %v, want [%s]", ids, pageID)
	}
}
