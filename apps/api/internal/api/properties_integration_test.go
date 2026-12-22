//go:build integration

package api_test

// Properties PATCH endpoint (M3-T03a, specs/api.md §2.4,
// specs/markdown.md §2.2): set/unset patches front-matter in place with
// untouched lines byte-identical, ETag/If-Match rules, and tag edits
// reaching the tag index.

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestPagePropertiesPatch(t *testing.T) {
	h := newPageHarness(t)
	jar := newJar()
	runSetup(t, h, jar)

	spaceID := createSpaceReq(t, h, jar, map[string]any{"name": "Notes"})
	resp, body := h.do(t, http.MethodPost, "/pages", map[string]any{
		"spaceId":        spaceID,
		"title":          "Props",
		"frontmatterRaw": "status: draft\npriority: 3\n",
		"contentMd":      "# Props\n",
	}, jar)
	statusCode(t, resp, body, http.StatusCreated)
	pageID := jsonField(t, body, "id")
	resp, body = h.do(t, http.MethodGet, "/pages/"+pageID, nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	etag := resp.Header.Get("ETag")

	// Set an existing key: the other lines keep their bytes.
	resp, body = h.do2(t, http.MethodPatch, "/pages/"+pageID+"/properties",
		map[string]any{"set": map[string]any{"status": "done"}}, jar, etag)
	statusCode(t, resp, body, http.StatusOK)
	var page struct {
		FrontmatterRaw string         `json:"frontmatterRaw"`
		Properties     map[string]any `json:"properties"`
		Version        int            `json:"version"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		t.Fatal(err)
	}
	if page.FrontmatterRaw != "status: done\npriority: 3\n" {
		t.Fatalf("frontmatterRaw = %q, want untouched lines byte-identical", page.FrontmatterRaw)
	}
	if page.Properties["status"] != "done" || page.Properties["priority"] != float64(3) {
		t.Fatalf("properties = %v", page.Properties)
	}
	newETag := resp.Header.Get("ETag")
	if newETag == "" || newETag == etag {
		t.Fatalf("ETag should bump, got %q (was %q)", newETag, etag)
	}

	// Add a new key and unset another in one patch.
	resp, body = h.do2(t, http.MethodPatch, "/pages/"+pageID+"/properties",
		map[string]any{
			"set":   map[string]any{"assignee": "ann"},
			"unset": []string{"priority"},
		}, jar, newETag)
	statusCode(t, resp, body, http.StatusOK)
	// A fresh struct: Unmarshal merges into a reused map instead of replacing.
	page = struct {
		FrontmatterRaw string         `json:"frontmatterRaw"`
		Properties     map[string]any `json:"properties"`
		Version        int            `json:"version"`
	}{}
	if err := json.Unmarshal(body, &page); err != nil {
		t.Fatal(err)
	}
	if page.FrontmatterRaw != "status: done\nassignee: ann\n" {
		t.Fatalf("frontmatterRaw = %q", page.FrontmatterRaw)
	}
	if _, ok := page.Properties["priority"]; ok {
		t.Fatalf("priority should be unset: %v", page.Properties)
	}

	// If-Match rules: missing is 428, stale is 409.
	resp, _ = h.do2(t, http.MethodPatch, "/pages/"+pageID+"/properties",
		map[string]any{"set": map[string]any{"x": 1}}, jar, "")
	statusCode(t, resp, nil, http.StatusPreconditionRequired)
	resp, body = h.do2(t, http.MethodPatch, "/pages/"+pageID+"/properties",
		map[string]any{"set": map[string]any{"x": 1}}, jar, etag)
	statusCode(t, resp, body, http.StatusConflict)
	if !strings.Contains(string(body), "VERSION_CONFLICT") {
		t.Fatalf("conflict code missing: %s", body)
	}
}

// A tags edit through the endpoint reaches the tag index (GET /tags).
func TestPagePropertiesPatchTags(t *testing.T) {
	h := newPageHarness(t)
	jar := newJar()
	runSetup(t, h, jar)

	spaceID := createSpaceReq(t, h, jar, map[string]any{"name": "Notes"})
	resp, body := h.do(t, http.MethodPost, "/pages", map[string]any{
		"spaceId":   spaceID,
		"title":     "Tagged later",
		"contentMd": "text\n",
	}, jar)
	statusCode(t, resp, body, http.StatusCreated)
	pageID := jsonField(t, body, "id")
	resp, body = h.do(t, http.MethodGet, "/pages/"+pageID, nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	etag := resp.Header.Get("ETag")

	resp, body = h.do2(t, http.MethodPatch, "/pages/"+pageID+"/properties",
		map[string]any{"set": map[string]any{"tags": []any{"guides", "quokkas"}}}, jar, etag)
	statusCode(t, resp, body, http.StatusOK)

	resp, body = h.do(t, http.MethodGet, "/tags", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	if !strings.Contains(string(body), "guides") {
		t.Fatalf("tag index missing the new tag: %s", body)
	}
}
