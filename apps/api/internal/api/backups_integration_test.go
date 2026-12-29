//go:build integration

package api_test

// Backup endpoints (M7-T01d, specs/api.md §2.11): admin-only access, the
// 202 job from POST /backups, upload validation (invalid archives are
// removed and answered with 400), download and delete by name, and a bad
// name answered with 404. Permissions are pinned by the authz matrix.

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/flungster/thicket/apps/api/internal/api"
	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/backup"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/setting"
	"github.com/flungster/thicket/apps/api/internal/setup"
	"github.com/flungster/thicket/apps/api/internal/space"
	"github.com/flungster/thicket/apps/api/internal/testdb"
)

// newBackupHarness builds the API server with the backup handlers wired to
// a fresh data directory.
func newBackupHarness(t *testing.T) *harness {
	t.Helper()
	ctx := context.Background()
	h := testdb.Setup(ctx, t)
	pool := h.NewDB(ctx, t)

	q := db.New(pool)
	settings := setting.New(q)
	authSvc := auth.New(q, settings)
	setupSvc := setup.New(pool)
	dataDir := t.TempDir()
	srv := httptest.NewServer(api.NewServer(api.Deps{
		Auth:          authSvc,
		Authenticator: auth.NewAuthenticator(authSvc),
		Limiter:       auth.NewLoginLimiter(),
		Setup:         setupSvc,
		Space:         space.New(pool),
		Settings:      settings,
		Backups:       backup.NewHandlers(dataDir, pool),
		SetupGate:     httpx.NewSetupGate(nil),
	}).Handler())
	t.Cleanup(srv.Close)
	return &harness{srv: srv, pool: pool, q: q, dataDir: dataDir}
}

// uploadBackup posts one multipart file to /backups/upload.
func uploadBackup(t *testing.T, h *harness, jar *cookieJar, filename string, content []byte) (*http.Response, []byte) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, h.srv.URL+"/backups/upload", &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	for _, c := range jar.cookies {
		req.AddCookie(c)
	}
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, raw
}

// makeArchive builds a minimal archive that backup.Validate accepts.
func makeArchive(t *testing.T, appVersion string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	m, err := json.Marshal(backup.Manifest{
		FormatVersion: backup.FormatVersion,
		AppVersion:    appVersion,
		SchemaVersion: "20261229155227",
		CreatedAt:     time.Now().UTC(),
		Kind:          "MANUAL",
	})
	if err != nil {
		t.Fatal(err)
	}
	w, err := zw.Create("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(m); err != nil {
		t.Fatal(err)
	}
	w, err = zw.Create("database.dump")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("dump")); err != nil {
		t.Fatal(err)
	}
	var tarbuf bytes.Buffer
	tw := tar.NewWriter(&tarbuf)
	if err := tw.WriteHeader(&tar.Header{
		Name: "notes.md", Typeflag: tar.TypeReg, Size: 2, Mode: 0o600,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte("# ")); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	w, err = zw.Create("files.tar")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(tarbuf.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestBackupEndpoints(t *testing.T) {
	h := newBackupHarness(t)
	jar := newJar()
	runSetup(t, h, jar)

	// GET: empty listing to start.
	resp, body := h.do(t, http.MethodGet, "/backups", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	if !strings.Contains(string(body), `"items":[]`) {
		t.Fatalf("empty listing expected, got: %s", body)
	}

	// POST: 202 with a job id; the job is a queued BACKUP with a MANUAL
	// payload (the worker is not part of this harness).
	resp, body = h.do(t, http.MethodPost, "/backups", nil, jar)
	statusCode(t, resp, body, http.StatusAccepted)
	jobID := jsonField(t, body, "jobId")
	var kind, payloadKind string
	if err := h.pool.QueryRow(context.Background(),
		`SELECT job_kind_key, payload->>'kind' FROM jobs WHERE id = $1`, jobID,
	).Scan(&kind, &payloadKind); err != nil {
		t.Fatalf("load job: %v", err)
	}
	if kind != "BACKUP" || payloadKind != "MANUAL" {
		t.Errorf("job = (%q, %q), want (BACKUP, MANUAL)", kind, payloadKind)
	}

	// Upload: a valid archive is stored under a MANUAL name.
	archive := makeArchive(t, "v9.9.9-test")
	resp, body = uploadBackup(t, h, jar, "my-backup.zip", archive)
	statusCode(t, resp, body, http.StatusCreated)
	var item struct {
		Name      string `json:"name"`
		Kind      string `json:"kind"`
		SizeBytes int    `json:"sizeBytes"`
	}
	if err := json.Unmarshal(body, &item); err != nil {
		t.Fatalf("decode upload response: %v: %s", err, body)
	}
	if item.Kind != "MANUAL" {
		t.Errorf("uploaded kind = %q, want MANUAL", item.Kind)
	}
	if _, _, ok := backup.ParseName(item.Name); !ok {
		t.Errorf("uploaded name %q does not match the backup pattern", item.Name)
	}
	if item.SizeBytes != len(archive) {
		t.Errorf("sizeBytes = %d, want %d", item.SizeBytes, len(archive))
	}
	stored := filepath.Join(backup.Dir(h.dataDir), item.Name)
	if _, err := os.Stat(stored); err != nil {
		t.Errorf("uploaded file not stored: %v", err)
	}
	// No staging leftovers.
	entries, err := os.ReadDir(backup.Dir(h.dataDir))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("staging leftover: %s", e.Name())
		}
	}

	// GET lists it with the kind and the app version.
	resp, body = h.do(t, http.MethodGet, "/backups", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	if !strings.Contains(string(body), item.Name) || !strings.Contains(string(body), "v9.9.9-test") {
		t.Fatalf("listing missing the upload: %s", body)
	}

	// Download: the archive comes back byte for byte.
	resp, body = h.doRaw(t, "GET", "/backups/"+item.Name+"/download", "", "", jar, "")
	statusCode(t, resp, body, http.StatusOK)
	if !bytes.Equal(body, archive) {
		t.Error("downloaded archive differs from the uploaded one")
	}
	if disp := resp.Header.Get("Content-Disposition"); !strings.Contains(disp, item.Name) {
		t.Errorf("Content-Disposition = %q", disp)
	}

	// A bad name is 404, not a path walk.
	resp, body = h.do(t, http.MethodGet, "/backups/..%2Fsecret/download", nil, jar)
	statusCode(t, resp, body, http.StatusNotFound)
	resp, body = h.do(t, http.MethodDelete, "/backups/not-a-backup.zip", nil, jar)
	statusCode(t, resp, body, http.StatusNotFound)

	// Delete: 204 and the file is gone; deleting again is 404.
	resp, body = h.do(t, http.MethodDelete, "/backups/"+item.Name, nil, jar)
	statusCode(t, resp, body, http.StatusNoContent)
	if _, err := os.Stat(stored); !os.IsNotExist(err) {
		t.Errorf("file still present after delete: %v", err)
	}
	resp, body = h.do(t, http.MethodDelete, "/backups/"+item.Name, nil, jar)
	statusCode(t, resp, body, http.StatusNotFound)
}

func TestBackupUploadInvalid(t *testing.T) {
	h := newBackupHarness(t)
	jar := newJar()
	runSetup(t, h, jar)

	// Not an archive at all: 400 and nothing stored.
	resp, body := uploadBackup(t, h, jar, "junk.zip", []byte("not a zip"))
	statusCode(t, resp, body, http.StatusBadRequest)
	if !strings.Contains(string(body), "VALIDATION_FAILED") {
		t.Fatalf("expected VALIDATION_FAILED, got: %s", body)
	}
	entries, err := os.ReadDir(backup.Dir(h.dataDir))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		t.Errorf("invalid upload left a file behind: %s", e.Name())
	}

	// A zip without the required entries is also 400.
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	if w, err := zw.Create("hello.txt"); err == nil {
		_, _ = w.Write([]byte("hi"))
	}
	_ = zw.Close()
	resp, body = uploadBackup(t, h, jar, "no-manifest.zip", buf.Bytes())
	statusCode(t, resp, body, http.StatusBadRequest)
}
