//go:build integration

package api_test

// Raw source endpoints (M3-T02a, specs/api.md §2.4, specs/markdown.md §2):
// the full-file GET/PUT round-trip with and without front-matter, the ETag
// and If-Match rules, and invalid front-matter rejection.

import (
	"bytes"
	"net/http"
	"strings"
	"testing"
)

// doRaw sends a request with a text/markdown body (and optional If-Match).
func (h *harness) doRaw(t *testing.T, method, path, contentType, body string, jar *cookieJar, ifMatch string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, h.srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if ifMatch != "" {
		req.Header.Set("If-Match", ifMatch)
	}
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

// The raw round-trip: a page with front-matter reads back as a fenced file,
// a PUT replaces it byte-exactly, and the title survives.
func TestPageRawRoundTrip(t *testing.T) {
	h := newPageHarness(t)
	jar := newJar()
	runSetup(t, h, jar)

	spaceID := createSpaceReq(t, h, jar, map[string]any{"name": "Notes"})
	resp, body := h.do(t, http.MethodPost, "/pages", map[string]any{
		"spaceId":        spaceID,
		"title":          "Doc",
		"frontmatterRaw": "tags:\n  - a",
		"contentMd":      "# Doc\n",
	}, jar)
	statusCode(t, resp, body, http.StatusCreated)
	pageID := jsonField(t, body, "id")
	// The create response carries no ETag; read it from GET.
	resp, body = h.do(t, http.MethodGet, "/pages/"+pageID, nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	etag := resp.Header.Get("ETag")

	// GET raw: fenced file, byte-exact.
	want := "---\ntags:\n  - a\n---\n# Doc\n"
	resp, body = h.doRaw(t, http.MethodGet, "/pages/"+pageID+"/raw", "", "", jar, "")
	statusCode(t, resp, body, http.StatusOK)
	if string(body) != want {
		t.Fatalf("raw body = %q, want %q", body, want)
	}
	if got := resp.Header.Get("ETag"); got == "" || got != etag {
		t.Fatalf("raw ETag = %q, want %q", got, etag)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/markdown") {
		t.Fatalf("raw Content-Type = %q, want text/markdown", ct)
	}

	// PUT raw: new front-matter and body; the file replaces both.
	newFile := "---\ntitle-ish: kept\n---\n# New\n\nBody text.\n"
	resp, body = h.doRaw(t, http.MethodPut, "/pages/"+pageID+"/raw", "text/markdown", newFile, jar, etag)
	statusCode(t, resp, body, http.StatusOK)
	newETag := resp.Header.Get("ETag")
	if newETag == "" || newETag == etag {
		t.Fatalf("PUT should bump the ETag, got %q (was %q)", newETag, etag)
	}

	resp, body = h.doRaw(t, http.MethodGet, "/pages/"+pageID+"/raw", "", "", jar, "")
	statusCode(t, resp, body, http.StatusOK)
	if string(body) != newFile {
		t.Fatalf("round-trip = %q, want %q", body, newFile)
	}

	// The title is not part of the file and is unchanged.
	if !strings.Contains(string(body), "# New") {
		t.Fatal("body lost in PUT")
	}
	resp, body = h.do(t, http.MethodGet, "/pages/"+pageID, nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	if !strings.Contains(string(body), `"title":"Doc"`) {
		t.Fatalf("title changed: %s", body)
	}
}

// A page without front-matter reads back as the bare body (no fences).
func TestPageRawWithoutFrontmatter(t *testing.T) {
	h := newPageHarness(t)
	jar := newJar()
	runSetup(t, h, jar)

	spaceID := createSpaceReq(t, h, jar, map[string]any{"name": "Notes"})
	resp, body := h.do(t, http.MethodPost, "/pages", map[string]any{
		"spaceId":   spaceID,
		"title":     "Bare",
		"contentMd": "Just text.\n",
	}, jar)
	statusCode(t, resp, body, http.StatusCreated)
	pageID := jsonField(t, body, "id")
	resp, body = h.do(t, http.MethodGet, "/pages/"+pageID, nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	etag := resp.Header.Get("ETag")

	resp, body = h.doRaw(t, http.MethodGet, "/pages/"+pageID+"/raw", "", "", jar, "")
	statusCode(t, resp, body, http.StatusOK)
	if string(body) != "Just text.\n" {
		t.Fatalf("bare raw = %q, want the body only", body)
	}

	// Adding front-matter through a raw PUT produces a fenced file.
	resp, body = h.doRaw(t, http.MethodPut, "/pages/"+pageID+"/raw", "text/markdown", "---\na: 1\n---\nJust text.\n", jar, etag)
	statusCode(t, resp, body, http.StatusOK)
	resp, body = h.doRaw(t, http.MethodGet, "/pages/"+pageID+"/raw", "", "", jar, "")
	statusCode(t, resp, body, http.StatusOK)
	if string(body) != "---\na: 1\n---\nJust text.\n" {
		t.Fatalf("fenced raw = %q", body)
	}
}

// If-Match rules mirror PUT /pages/{pageId}: missing is 428, stale is 409.
func TestPageRawIfMatch(t *testing.T) {
	h := newPageHarness(t)
	jar := newJar()
	runSetup(t, h, jar)

	spaceID := createSpaceReq(t, h, jar, map[string]any{"name": "Notes"})
	resp, body := h.do(t, http.MethodPost, "/pages", map[string]any{
		"spaceId": spaceID, "title": "V", "contentMd": "x\n",
	}, jar)
	statusCode(t, resp, body, http.StatusCreated)
	pageID := jsonField(t, body, "id")
	resp, body = h.do(t, http.MethodGet, "/pages/"+pageID, nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	etag := resp.Header.Get("ETag")

	// Missing If-Match: 428.
	resp, _ = h.doRaw(t, http.MethodPut, "/pages/"+pageID+"/raw", "text/markdown", "y\n", jar, "")
	statusCode(t, resp, nil, http.StatusPreconditionRequired)

	// Stale If-Match: 409 VERSION_CONFLICT.
	resp, body = h.doRaw(t, http.MethodPut, "/pages/"+pageID+"/raw", "text/markdown", "y\n", jar, etag)
	statusCode(t, resp, body, http.StatusOK)
	resp, body = h.doRaw(t, http.MethodPut, "/pages/"+pageID+"/raw", "text/markdown", "z\n", jar, etag)
	statusCode(t, resp, body, http.StatusConflict)
	if !strings.Contains(string(body), "VERSION_CONFLICT") {
		t.Fatalf("conflict code missing: %s", body)
	}
}

// Front-matter that is not a YAML mapping is rejected with 400.
func TestPageRawInvalidFrontmatter(t *testing.T) {
	h := newPageHarness(t)
	jar := newJar()
	runSetup(t, h, jar)

	spaceID := createSpaceReq(t, h, jar, map[string]any{"name": "Notes"})
	resp, body := h.do(t, http.MethodPost, "/pages", map[string]any{
		"spaceId": spaceID, "title": "Bad", "contentMd": "x\n",
	}, jar)
	statusCode(t, resp, body, http.StatusCreated)
	pageID := jsonField(t, body, "id")
	resp, body = h.do(t, http.MethodGet, "/pages/"+pageID, nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	etag := resp.Header.Get("ETag")

	resp, body = h.doRaw(t, http.MethodPut, "/pages/"+pageID+"/raw", "text/markdown", "---\n- not\n- a mapping\n---\nbody\n", jar, etag)
	statusCode(t, resp, body, http.StatusBadRequest)
	if !strings.Contains(string(body), "frontmatterRaw") {
		t.Fatalf("error should name frontmatterRaw: %s", body)
	}
}
