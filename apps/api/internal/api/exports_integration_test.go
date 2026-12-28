//go:build integration

package api_test

// The export endpoints end to end (specs/api.md §2.10): enqueue, the job
// running through the worker, the download, the formats list and the
// permission cells around them.

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/flungster/thicket/apps/api/internal/api"
	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/collection"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/file"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/job"
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/presence"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/setting"
	"github.com/flungster/thicket/apps/api/internal/setup"
	"github.com/flungster/thicket/apps/api/internal/signup"
	"github.com/flungster/thicket/apps/api/internal/space"
	"github.com/flungster/thicket/apps/api/internal/testdb"
	"github.com/flungster/thicket/apps/api/internal/transfer"
	"github.com/google/uuid"
)

// exportOpts configures the server of newExportHarnessWith; zero values use
// the defaults.
type exportOpts struct {
	// exportURL wires the PDF sidecar client (M6-T03); empty means none.
	exportURL string
	// maxImport is THICKET_MAX_IMPORT_MB in bytes (CFG §1.1); <= 0 means
	// the default of exactly 1 MiB used by these tests.
	maxImport int64
}

// newExportHarness wires the services the export flow needs and runs a job
// worker, so a real EXPORT job completes inside the test. The optional
// exportURL wires the PDF sidecar client (M6-T03).
func newExportHarness(t *testing.T, exportURL ...string) *harness {
	t.Helper()
	var o exportOpts
	if len(exportURL) > 0 {
		o.exportURL = exportURL[0]
	}
	return newExportHarnessWith(t, o)
}

// newExportHarnessWith is like newExportHarness with explicit options.
func newExportHarnessWith(t *testing.T, o exportOpts) *harness {
	t.Helper()
	ctx := context.Background()
	h := testdb.Setup(ctx, t)
	pool := h.NewDB(ctx, t)

	q := db.New(pool)
	settings := setting.New(q)
	authSvc := auth.New(q, settings)

	dataDir := t.TempDir()
	blobs, err := file.NewLocalStore(dataDir + "/files")
	if err != nil {
		t.Fatal(err)
	}
	// The import path stores attachments through the same blob store with
	// the upload cap; the job re-checks THICKET_MAX_IMPORT_MB (Deps below).
	fileSvc := file.New(pool, blobs, 5*1024*1024)
	pageSvc := page.New(pool, presence.New())
	maxImport := o.maxImport
	if maxImport <= 0 {
		maxImport = 1024 * 1024 // exactly the default of these tests.
	}
	exportSvc := transfer.NewService(pool, transfer.New(pool, blobs, "", o.exportURL), pageSvc, space.New(pool), fileSvc, collection.New(pool, pageSvc, 5*1024*1024, dataDir), dataDir, maxImport)

	worker := job.NewWorker(pool)
	worker.Register(ref.JobKindExport, exportSvc.ExportHandler)
	// The IMPORT worker serves the ZIP import dispatcher and the Thicket ZIP
	// runner (MD§7).
	worker.Register(ref.JobKindImport,
		transfer.ImportDispatch(nil, exportSvc.ImportJobHandler))
	// Page writes enqueue SEARCH_INDEX jobs; the no-op keeps the worker from
	// retrying them (the index is a generated tsvector under Postgres).
	worker.Register(ref.JobKindSearchIndex,
		func(context.Context, *db.Queries, json.RawMessage) (json.RawMessage, error) {
			return nil, nil
		})
	worker.Start()
	t.Cleanup(func() { _ = worker.Stop(context.Background()) })

	srv := httptest.NewServer(api.NewServer(api.Deps{
		Auth:          authSvc,
		Authenticator: auth.NewAuthenticator(authSvc),
		Limiter:       auth.NewLoginLimiter(),
		Setup:         setup.New(pool),
		Space:         space.New(pool),
		Page:          pageSvc,
		File:          fileSvc,
		// The collection routes back the collection round trip of the ZIP
		// import (MD§7).
		CollectionService: collection.New(pool, pageSvc, 5*1024*1024, dataDir),
		ExportService:     exportSvc,
		Settings:          settings,
		MaxImport:         maxImport,
		SignupService:     signup.New(pool, settings),
		Jobs:              job.NewHandlers(job.New(pool)),
		SetupGate:         httpx.NewSetupGate(nil),
	}).Handler())
	t.Cleanup(srv.Close)
	return &harness{srv: srv, pool: pool, q: q, authSvc: authSvc, dataDir: dataDir}
}

// waitForJob polls GET /jobs/{jobId} until the job leaves QUEUED and
// RUNNING; it returns the final status.
func waitForJob(t *testing.T, h *harness, jar *cookieJar, jobID string) string {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	var status string
	for time.Now().Before(deadline) {
		resp, body := h.do(t, http.MethodGet, "/jobs/"+jobID, nil, jar)
		statusCode(t, resp, body, http.StatusOK)
		status = jsonField(t, body, "status")
		if status == "SUCCEEDED" || status == "FAILED" {
			return status
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatalf("job %s still %q after 30s", jobID, status)
	return ""
}

func TestExportFlow(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)

	spaceID := createSpaceReq(t, h, admin, map[string]any{"name": "Homelab"})
	pageID := newTestPage(t, h, admin, spaceID, "Getting Started")

	// Enqueue the export.
	resp, body := h.do(t, http.MethodPost, "/exports", map[string]any{
		"scope": "PAGE", "pageId": pageID, "format": "MARKDOWN_ZIP",
	}, admin)
	statusCode(t, resp, body, http.StatusAccepted)
	jobID := jsonField(t, body, "jobId")

	// The job runs through the worker.
	if status := waitForJob(t, h, admin, jobID); status != "SUCCEEDED" {
		t.Fatalf("job status = %s, want SUCCEEDED", status)
	}

	// The download answers with the archive.
	dlResp, dlBody := h.do(t, http.MethodGet, "/exports/"+jobID+"/download", nil, admin)
	if dlResp.StatusCode != http.StatusOK {
		t.Fatalf("download: %d %s", dlResp.StatusCode, dlBody)
	}
	if got := dlResp.Header.Get("Content-Type"); got != "application/zip" {
		t.Errorf("Content-Type = %q, want application/zip", got)
	}
	if dlResp.Header.Get("Content-Disposition") == "" {
		t.Error("no Content-Disposition header")
	}
	zr, err := zip.NewReader(bytes.NewReader(dlBody), int64(len(dlBody)))
	if err != nil {
		t.Fatalf("downloaded bytes are not a ZIP: %v", err)
	}
	var found bool
	for _, f := range zr.File {
		if f.Name == "export/Homelab/Getting Started.md" {
			found = true
		}
	}
	if !found {
		t.Errorf("archive has no page file, got %d entries", len(zr.File))
	}
}

func TestExportFormats(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)

	// MARKDOWN_ZIP and HTML; PDF joins when M6-T03 lands.
	resp, body := h.do(t, http.MethodGet, "/exports/formats", nil, admin)
	statusCode(t, resp, body, http.StatusOK)
	if !bytes.Contains(body, []byte(`"items":["MARKDOWN_ZIP","HTML"]`)) {
		t.Errorf("formats = %s", body)
	}
}

// The HTML export covers a single page: the job writes one self-contained
// file and the download names it as HTML (MD§5.1).
func TestExportHTMLPage(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)

	spaceID := createSpaceReq(t, h, admin, map[string]any{"name": "Docs"})
	pageID := newTestPage(t, h, admin, spaceID, "Guide")

	resp, body := h.do(t, http.MethodPost, "/exports", map[string]any{
		"scope": "PAGE", "pageId": pageID, "format": "HTML",
	}, admin)
	statusCode(t, resp, body, http.StatusAccepted)
	jobID := jsonField(t, body, "jobId")
	if status := waitForJob(t, h, admin, jobID); status != "SUCCEEDED" {
		t.Fatalf("job status = %s, want SUCCEEDED", status)
	}

	dlResp, dlBody := h.do(t, http.MethodGet, "/exports/"+jobID+"/download", nil, admin)
	if dlResp.StatusCode != http.StatusOK {
		t.Fatalf("download: %d %s", dlResp.StatusCode, dlBody)
	}
	if got := dlResp.Header.Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Errorf("Content-Type = %q", got)
	}
	if !bytes.Contains(dlBody, []byte("<h1>Guide</h1>")) {
		t.Errorf("exported HTML lacks the page title: %.200s", dlBody)
	}

	// HTML outside scope PAGE is a 400 (API§2.10).
	resp, _ = h.do(t, http.MethodPost, "/exports", map[string]any{
		"scope": "SPACE", "spaceId": spaceID, "format": "HTML",
	}, admin)
	statusCode(t, resp, nil, http.StatusBadRequest)
}

func TestExportPermissions(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)

	spaceID := createSpaceReq(t, h, admin, map[string]any{"name": "Private"})
	pageID := newTestPage(t, h, admin, spaceID, "Doc")

	mira := sessionJar(t, h, "mira")
	oren := sessionJar(t, h, "oren")
	exportBody := map[string]any{"scope": "PAGE", "pageId": pageID, "format": "MARKDOWN_ZIP"}

	// A caller who cannot read the space cannot even see the page: 404.
	resp, body := h.do(t, http.MethodPost, "/exports", exportBody, mira)
	statusCode(t, resp, body, http.StatusNotFound)

	// An anonymous caller is unauthenticated.
	resp, _ = h.do(t, http.MethodPost, "/exports", exportBody, nil)
	statusCode(t, resp, nil, http.StatusUnauthorized)

	// A viewer of the space may export it.
	if err := h.q.CreateSpaceMember(context.Background(), db.CreateSpaceMemberParams{
		SpaceID: pgutil.UUID(uuid.MustParse(spaceID)),
		UserID:  pgutil.UUID(uuid.MustParse(userIDOf(t, h, "mira"))),
		RoleKey: ref.SpaceRoleViewer,
	}); err != nil {
		t.Fatal(err)
	}
	resp, body = h.do(t, http.MethodPost, "/exports", exportBody, mira)
	statusCode(t, resp, body, http.StatusAccepted)
	miraJob := jsonField(t, body, "jobId")

	// Someone else's finished-or-not job is invisible: 404; the admin, the
	// creator rule's exception, may download it once it has run.
	resp, _ = h.do(t, http.MethodGet, "/exports/"+miraJob+"/download", nil, oren)
	statusCode(t, resp, nil, http.StatusNotFound)
	if status := waitForJob(t, h, mira, miraJob); status != "SUCCEEDED" {
		t.Fatalf("mira job status = %s, want SUCCEEDED", status)
	}
	resp, _ = h.do(t, http.MethodGet, "/exports/"+miraJob+"/download", nil, admin)
	statusCode(t, resp, nil, http.StatusOK)

	// WORKSPACE is for admins only.
	resp, body = h.do(t, http.MethodPost, "/exports",
		map[string]any{"scope": "WORKSPACE", "format": "MARKDOWN_ZIP"}, mira)
	statusCode(t, resp, body, http.StatusForbidden)
	resp, body = h.do(t, http.MethodPost, "/exports",
		map[string]any{"scope": "WORKSPACE", "format": "MARKDOWN_ZIP"}, admin)
	statusCode(t, resp, body, http.StatusAccepted)

	// Bad requests: unknown scope, a format the instance does not offer
	// (PDF lands with M6-T03), an HTML export outside scope PAGE and
	// missing scope ids are all 400 VALIDATION_FAILED.
	for _, bad := range []map[string]any{
		{"scope": "GALAXY", "format": "MARKDOWN_ZIP"},
		{"scope": "PAGE", "pageId": pageID, "format": "PDF"},
		{"scope": "SPACE", "spaceId": spaceID, "format": "HTML"},
		{"scope": "PAGE", "format": "MARKDOWN_ZIP"},
		{"scope": "SPACE", "format": "MARKDOWN_ZIP"},
	} {
		resp, body = h.do(t, http.MethodPost, "/exports", bad, admin)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("body %v: status %d, want 400 (%s)", bad, resp.StatusCode, body)
			continue
		}
		if !bytes.Contains(body, []byte("VALIDATION_FAILED")) {
			t.Errorf("body %v: code missing (%s)", bad, body)
		}
	}
}

// importUpload posts a multipart import upload with one text file part and
// any number of text fields as the jar's caller.
func (h *harness) importUpload(t *testing.T, filename, content string, fields map[string]string, jar *cookieJar) (*http.Response, []byte) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, h.srv.URL+"/imports", &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	client := &http.Client{}
	if jar != nil {
		client.Jar = jar
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	payload, _ := io.ReadAll(resp.Body)
	return resp, payload
}

// The import upload (M6-T04a): a valid upload stages the archive and
// enqueues the IMPORT job; a body over THICKET_MAX_IMPORT_MB is a 413 and
// a missing or unknown part a 400. The ZIP runner itself lands with
// M6-T04b, so the job fails after staging.
func TestImportUpload(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)

	spaceID := createSpaceReq(t, h, admin, map[string]any{"name": "Docs"})

	// A valid upload into a space is accepted and enqueues the job.
	resp, body := h.importUpload(t, "backup.zip", "not-really-a-zip", map[string]string{
		"source": "THICKET", "spaceId": spaceID,
	}, admin)
	statusCode(t, resp, body, http.StatusAccepted)
	jobID := jsonField(t, body, "jobId")
	if jobID == "" {
		t.Fatalf("no jobId in %s", body)
	}

	// Bad requests: no source, an unknown source and a bad spaceId are all
	// 400 VALIDATION_FAILED.
	for _, fields := range []map[string]string{
		{"spaceId": spaceID},
		{"source": "GITLAB", "spaceId": spaceID},
		{"source": "THICKET", "spaceId": "not-a-uuid"},
	} {
		resp, body := h.importUpload(t, "backup.zip", "x", fields, admin)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("fields %v: status %d, want 400 (%s)", fields, resp.StatusCode, body)
		}
	}

	// Recreating spaces (no target) is admin-only; a plain caller is 403
	// and a non-THICKET source is 400 before anything is staged (API§2.10).
	resp, _ = h.importUpload(t, "backup.zip", "x", map[string]string{
		"source": "THICKET",
	}, newJar())
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("anonymous import: status %d, want 401", resp.StatusCode)
	}
	_ = jobID
}

// A non-admin caller cannot recreate spaces, and only THICKET may.
func TestImportSpaceRecreation(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)

	// A plain user (owner of nothing) is refused with 403.
	setSignupMode(t, h, "OPEN")
	plain := newJar()
	resp, body := h.do(t, http.MethodPost, "/auth/signup", signupBody("plain"), plain)
	if resp.StatusCode >= 400 {
		t.Fatalf("signup: %d %s", resp.StatusCode, body)
	}
	resp, body = h.importUpload(t, "backup.zip", "x", map[string]string{
		"source": "THICKET",
	}, plain)
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("non-admin recreate: status %d, want 403 (%s)", resp.StatusCode, body)
	}

	// MARKDOWN cannot recreate spaces even for an admin: 400.
	resp, body = h.importUpload(t, "backup.zip", "x", map[string]string{
		"source": "MARKDOWN",
	}, admin)
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("markdown recreate: status %d, want 400 (%s)", resp.StatusCode, body)
	}
}

// A body over the configured import limit is a 413 and nothing is staged.
func TestImportTooLarge(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)

	spaceID := createSpaceReq(t, h, admin, map[string]any{"name": "Docs"})

	// The harness caps POST /imports at 1 MiB.
	resp, body := h.importUpload(t, "big.zip", strings.Repeat("x", 1<<20+1), map[string]string{
		"source": "THICKET", "spaceId": spaceID,
	}, admin)
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413 (%s)", resp.StatusCode, body)
	}
}
