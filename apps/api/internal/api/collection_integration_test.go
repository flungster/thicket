//go:build integration

package api_test

import (
	"bytes"
	"context"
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
		CollectionService: collection.New(pool, pages, maxUpload, t.TempDir()),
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
