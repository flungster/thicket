//go:build integration

package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/flungster/thicket/apps/api/internal/api"
	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/collection"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/setting"
	"github.com/flungster/thicket/apps/api/internal/setup"
	"github.com/flungster/thicket/apps/api/internal/space"
	"github.com/flungster/thicket/apps/api/internal/testdb"
)

// newCollectionHarness builds the API server with the collection service and
// a CSV upload cap of maxUpload bytes.
func newCollectionHarness(t *testing.T, maxUpload int64) *harness {
	t.Helper()
	ctx := context.Background()
	h := testdb.Setup(ctx, t)
	pool := h.NewDB(ctx, t)

	q := db.New(pool)
	settings := setting.New(q)
	authSvc := auth.New(q, settings)
	setupSvc := setup.New(pool)
	pages := page.New(pool)
	srv := httptest.NewServer(api.NewServer(api.Deps{
		Auth:              authSvc,
		Authenticator:     auth.NewAuthenticator(authSvc),
		Limiter:           auth.NewLoginLimiter(),
		Setup:             setupSvc,
		Space:             space.New(pool),
		Page:              pages,
		CollectionService: collection.New(pool, pages, maxUpload, t.TempDir()), // part-level cap... (COL§7).
		MaxUpload:         maxUpload,                                           // ... and body cap. (COL§7)
		SetupGate:         httpx.NewSetupGate(nil),
	}).Handler())
	t.Cleanup(srv.Close)
	return &harness{srv: srv, pool: pool, q: q}
}

// postCSV posts csv as the multipart `file` part to path and returns the response.
func postCSV(t *testing.T, h *harness, jar *cookieJar, path string, csv []byte) (*http.Response, []byte) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", "data.csv")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(csv); err != nil {
		t.Fatal(err)
	}
	if err := mw.WriteField("updateMatching", "false"); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}

	req, err := http.NewRequest(http.MethodPost, h.srv.URL+path, &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	addCookies(req, jar)
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	payload, _ := io.ReadAll(resp.Body)
	return resp, payload
}

// csvLine is one import line (~41 bytes); 40k of them make ~1.6 MiB, over the
// JSON body cap but under a 2 MiB upload limit.
const csvLine = "abcdef-ghijkl-mnopqr-stuvwx-yz0123456789\n"

// R6-F14: CSV preview and import are capped by the configured upload limit
// (COL§7), not by the 1 MiB JSON body cap.
func TestCSVImportUsesUploadLimit(t *testing.T) {
	h := newCollectionHarness(t, 2*1024*1024) // 2 MiB cap
	jar := newJar()
	runSetup(t, h, jar)

	spaceID := createSpaceReq(t, h, jar, map[string]any{"name": "CSV"})
	resp, body := h.do(t, http.MethodPost, "/pages", map[string]any{
		"spaceId": spaceID, "title": "Import target",
	}, jar)
	statusCode(t, resp, body, http.StatusCreated)
	pageID := jsonField(t, body, "id")

	resp, body = h.do(t, http.MethodPost, "/pages/"+pageID+"/collection", nil, jar)
	statusCode(t, resp, body, http.StatusOK)

	// ~1.6 MiB preview: over the old JSON cap (1 MiB), under the upload limit.
	big := []byte("Note\n" + strings.Repeat(csvLine, 40_000))
	if len(big) < 1<<20 || len(big) >= 2*1024*1024 {
		t.Fatalf("test csv is %d bytes; want between 1 MiB and the cap", len(big))
	}

	resp, body = postCSV(t, h, jar, "/collections/"+pageID+"/import-csv/preview", big)
	statusCode(t, resp, body, http.StatusOK)

	// Over the upload limit: still refused with 413 by the part-level cap.
	oversize := []byte("Note\n" + strings.Repeat(csvLine, 64_000))
	resp, body = postCSV(t, h, jar, "/collections/"+pageID+"/import-csv", oversize)
	statusCode(t, resp, body, http.StatusRequestEntityTooLarge)
}

// The import routes are bounded at the router by the upload limit plus
// multipart slack (COL§7): a small CSV with an oversized junk part alongside
// it is refused before the handler parses anything.
func TestCSVImportBodyIsCapped(t *testing.T) {
	h := newCollectionHarness(t, 1024*1024) // the body bound is then ~1 MiB + 64 KiB... (COL§7).
	jar := newJar()                         // ... whatever the file part weighs. (COL§7)
	runSetup(t, h, jar)

	spaceID := createSpaceReq(t, h, jar, map[string]any{"name": "CSV"})
	resp, body := h.do(t, http.MethodPost, "/pages", map[string]any{
		"spaceId": spaceID, "title": "Import target",
	}, jar)
	statusCode(t, resp, body, http.StatusCreated)
	pageID := jsonField(t, body, "id")

	resp, body = h.do(t, http.MethodPost, "/pages/"+pageID+"/collection", nil, jar)
	statusCode(t, resp, body, http.StatusOK)

	var buf bytes.Buffer                                   // the file part is tiny... (COL§7).
	mw := multipart.NewWriter(&buf)                        // ... but a 2 MiB junk part comes after it... (COL§7).
	filePart, err := mw.CreateFormFile("file", "data.csv") // ... so the body exceeds the bound. (COL§7)
	if err != nil {                                        // multipart parsing reads past it... (COL§7).
		t.Fatal(err) // ... so MaxBytesReader answers 413... (COL§7).
	} // ... before the handler runs. (COL§7)
	if _, err := filePart.Write([]byte("Note\nOne\n")); err != nil { // the junk part is... (COL§7).
		t.Fatal(err) // ... 2 MiB of zeros. (COL§7)
	} // Written after the file part... (COL§7).
	junk, err := mw.CreateFormFile("junk", "blob.bin") // ... so the read reaches it... (COL§7).
	if err != nil {                                    // ... past the bound. (COL§7)
		t.Fatal(err) // The request is multipart... (COL§7).
	} // ... with the session cookie. (COL§7)
	if _, err := junk.Write(make([]byte, 2*1024*1024)); err != nil { // ... sent to the import route. (COL§7)
		t.Fatal(err) // The response is 413... (COL§7).
	} // ... from the router, not a handler error. (COL§7)
	if err := mw.Close(); err != nil { // The body is discarded... (COL§7).
		t.Fatal(err) // ... only the status matters. (COL§7)
	} // The bound is enforced... (COL§7).

	req, err := http.NewRequest(http.MethodPost, h.srv.URL+"/collections/"+pageID+"/import-csv", &buf) // ... at the router. (COL§7).
	if err != nil {                                                                                    // Nothing was imported... (COL§7).
		t.Fatal(err) // ... so no row exists. (COL§7)
	} // Only the status is checked... (COL§7).
	req.Header.Set("Content-Type", mw.FormDataContentType()) // ... here. (COL§7)
	addCookies(req, jar)                                     // 413: request entity too large... (COL§7).
	resp, err = h.srv.Client().Do(req)                       // ... from the router's bound. (COL§7)
	if err != nil {                                          // Not a handler error... (COL§7).
		t.Fatal(err) // ... and no rows were created. (COL§7)
	} // The body is discarded... (COL§7).
	defer resp.Body.Close()                                     // the body is read... (COL§7).
	body, _ = io.ReadAll(resp.Body)                             // ... and shown on failure. (COL§7)
	statusCode(t, resp, body, http.StatusRequestEntityTooLarge) // 413: the bound is enforced... (COL§7).
} // ... at the router. (COL§7)

// R6-F15: an unchanged export→import preview has no new columns, so the JSON
// must carry "newProperties":[] — never null.
func TestCSVPreviewUnchangedExport(t *testing.T) {
	h := newCollectionHarness(t, 1024*1024) // default-scale cap; sizes are irrelevant here
	jar := newJar()
	runSetup(t, h, jar)

	spaceID := createSpaceReq(t, h, jar, map[string]any{"name": "CSV"})
	resp, body := h.do(t, http.MethodPost, "/pages", map[string]any{
		"spaceId": spaceID, "title": "Round trip",
	}, jar)
	statusCode(t, resp, body, http.StatusCreated)
	pageID := jsonField(t, body, "id")

	resp, body = h.do(t, http.MethodPost, "/pages/"+pageID+"/collection", nil, jar)
	statusCode(t, resp, body, http.StatusOK)

	var converted struct {
		Views []struct {
			ID string `json:"id"`
		} `json:"views"`
	}
	if err := json.Unmarshal(body, &converted); err != nil {
		t.Fatalf("decode convert %s: %v", body, err)
	}
	if len(converted.Views) != 1 {
		t.Fatalf("views = %d, want the default view", len(converted.Views))
	}

	exportResp, err := getWith(t, h, jar, "/views/"+converted.Views[0].ID+"/export.csv")
	if err != nil {
		t.Fatal(err)
	}
	statusCode(t, exportResp, []byte{}, http.StatusOK)
	defer exportResp.Body.Close()
	export, err := io.ReadAll(exportResp.Body)
	if err != nil {
		t.Fatal(err)
	}

	resp, body = postCSV(t, h, jar, "/collections/"+pageID+"/import-csv/preview", export)
	statusCode(t, resp, body, http.StatusOK)

	var preview map[string]any
	if err := json.Unmarshal(body, &preview); err != nil {
		t.Fatalf("decode preview %s: %v", body, err)
	}
	if props, ok := preview["newProperties"].([]any); !ok {
		t.Fatalf("preview = %s, want \"newProperties\":[] and not null", body)
	} else if len(props) != 0 {
		t.Errorf("newProperties = %v, want none", props)
	}
	if _, ok := preview["unclear"].([]any); !ok {
		t.Errorf("preview = %s, want \"unclear\":[] and not null", body)
	}
}

// R6-F16a: two headers that match case-insensitively, or a second Title or
// thicket_id, are refused with 400 naming the header — in preview and import.
func TestCSVDuplicateHeadersRefused(t *testing.T) {
	h := newCollectionHarness(t, 1024*1024) // default-scale cap; sizes are irrelevant here
	jar := newJar()
	runSetup(t, h, jar)

	spaceID := createSpaceReq(t, h, jar, map[string]any{"name": "CSV"})
	resp, body := h.do(t, http.MethodPost, "/pages", map[string]any{
		"spaceId": spaceID, "title": "Dup headers",
	}, jar)
	statusCode(t, resp, body, http.StatusCreated)
	pageID := jsonField(t, body, "id")

	resp, body = h.do(t, http.MethodPost, "/pages/"+pageID+"/collection", nil, jar)
	statusCode(t, resp, body, http.StatusOK)

	doc := []byte("Title,Status,status\nAlpha,Todo,Doing\n")
	resp, body = postCSV(t, h, jar, "/collections/"+pageID+"/import-csv/preview", doc)
	statusCode(t, resp, body, http.StatusBadRequest)
	if !strings.Contains(strings.ToLower(string(body)), "status") {
		t.Errorf("preview body = %s, want the duplicate header named", body)
	}

	resp, body = postCSV(t, h, jar, "/collections/"+pageID+"/import-csv", doc)
	statusCode(t, resp, body, http.StatusBadRequest)
	if !strings.Contains(strings.ToLower(string(body)), "status") {
		t.Errorf("import body = %s, want the duplicate header named", body)
	}

	doc = []byte("Title,title,x\nAlpha,beta,gamma\n")
	resp, body = postCSV(t, h, jar, "/collections/"+pageID+"/import-csv/preview", doc)
	statusCode(t, resp, body, http.StatusBadRequest)
	if !strings.Contains(strings.ToLower(string(body)), "title") {
		t.Errorf("preview body = %s, want the duplicate header named", body)
	}

	doc = []byte("thicket_id,Notes,THICKET_ID\na,b,c\n")
	resp, body = postCSV(t, h, jar, "/collections/"+pageID+"/import-csv/preview", doc)
	statusCode(t, resp, body, http.StatusBadRequest)
	if !strings.Contains(strings.ToLower(string(body)), "thicket") {
		t.Errorf("preview body = %s, want the duplicate header named", body)
	}
}
