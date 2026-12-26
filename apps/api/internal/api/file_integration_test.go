//go:build integration

package api_test

import (
	"bytes"
	"context"
	"io"

	"github.com/google/uuid"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/flungster/thicket/apps/api/internal/api"
	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/file"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/setting"
	"github.com/flungster/thicket/apps/api/internal/setup"
	"github.com/flungster/thicket/apps/api/internal/space"
	"github.com/flungster/thicket/apps/api/internal/testdb"
)

// newFileHarness builds the API server with the file service rooted at a
// temp dir and a 1 KiB upload cap for the size-limit test.
func newFileHarness(t *testing.T, maxUpload int64) *harness {
	t.Helper()
	ctx := context.Background()
	h := testdb.Setup(ctx, t)
	pool := h.NewDB(ctx, t)

	q := db.New(pool)
	settings := setting.New(q)
	authSvc := auth.New(q, settings)
	setupSvc := setup.New(pool)
	blobs, err := file.NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(api.NewServer(api.Deps{
		Auth:          authSvc,
		Authenticator: auth.NewAuthenticator(authSvc),
		Limiter:       auth.NewLoginLimiter(),
		Setup:         setupSvc,
		Space:         space.New(pool),
		Page:          page.New(pool),
		File:          file.New(pool, blobs, maxUpload), // part-level cap... (COL§7).
		MaxUpload:     maxUpload,                        // ... and body cap. (COL§7)
		SetupGate:     httpx.NewSetupGate(nil),
	}).Handler())
	t.Cleanup(srv.Close)
	return &harness{srv: srv, pool: pool, q: q}
}

// upload posts a multipart upload and returns the response and parsed body.
func upload(t *testing.T, h *harness, jar *cookieJar, filename, contentType string, content []byte, pageID string) (*http.Response, []byte) {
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
	if err := mw.WriteField("pageId", pageID); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}

	req, err := http.NewRequest(http.MethodPost, h.srv.URL+"/files", &body)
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

// getWith GETs a path with the jar's session cookie attached.
func getWith(t *testing.T, h *harness, jar *cookieJar, path string) (*http.Response, error) {
	t.Helper()
	// The test server is not mounted under /api/v1; strip the prefix the
	// url field carries for production use.
	path = strings.TrimPrefix(path, "/api/v1")
	req, err := http.NewRequest(http.MethodGet, h.srv.URL+path, nil)
	if err != nil {
		return nil, err
	}
	addCookies(req, jar)
	return h.srv.Client().Do(req)
}

// addCookies attaches the jar's cookies to a request.
func addCookies(req *http.Request, jar *cookieJar) {
	for _, cookie := range jar.Cookies(nil) {
		req.AddCookie(cookie)
	}
}

// A PNG's first bytes: http.DetectContentType must sniff image/png.
var pngBytes = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte("x"), 64)...)

// The full attachment flow: upload → download with headers, dedup of
// identical uploads, size cap, deny list and authz (specs/api.md §2.5).
func TestFileEndpoints(t *testing.T) {
	h := newFileHarness(t, 1024) // 1 KiB cap
	jar := newJar()
	runSetup(t, h, jar)

	spaceID := createSpaceReq(t, h, jar, map[string]any{"name": "Files"})
	resp, body := h.do(t, http.MethodPost, "/pages", map[string]any{
		"spaceId": spaceID, "title": "Attach",
	}, jar)
	statusCode(t, resp, body, http.StatusCreated)
	pageID := jsonField(t, body, "id")

	// Upload a PNG.
	resp, body = upload(t, h, jar, "shot.png", "image/png", pngBytes, pageID)
	statusCode(t, resp, body, http.StatusCreated)
	fileID := jsonField(t, body, "id")
	url := jsonField(t, body, "url")
	if !strings.Contains(url, fileID) {
		t.Errorf("url = %q, want it to contain the file id", url)
	}

	// Download: correct type, nosniff, immutable cache, inline for images.
	dresp, err := getWith(t, h, jar, url)
	if err != nil {
		t.Fatal(err)
	}
	defer dresp.Body.Close()
	downloaded, _ := io.ReadAll(dresp.Body)
	statusCode(t, dresp, downloaded, http.StatusOK)
	if got := dresp.Header.Get("Content-Type"); got != "image/png" {
		t.Errorf("Content-Type = %q, want image/png", got)
	}
	if got := dresp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := dresp.Header.Get("Cache-Control"); got != "private, max-age=31536000, immutable" {
		t.Errorf("Cache-Control = %q", got)
	}
	if got := dresp.Header.Get("Content-Disposition"); got != "inline" {
		t.Errorf("Content-Disposition = %q, want inline for an image", got)
	}
	if !bytes.Equal(downloaded, pngBytes) {
		t.Error("downloaded bytes differ from the upload")
	}

	// Identical upload: a separate row sharing the same blob (dedup).
	resp, body = upload(t, h, jar, "shot.png", "image/png", pngBytes, pageID)
	statusCode(t, resp, body, http.StatusCreated)
	secondID := jsonField(t, body, "id")
	if secondID == fileID {
		t.Error("second upload got the same id")
	}
	var count int
	err = h.pool.QueryRow(context.Background(),
		"SELECT count(*) FROM attachments WHERE sha256 = (SELECT sha256 FROM attachments WHERE id = $1)",
		pgtype.UUID{Bytes: parseUUIDStr(t, fileID), Valid: true}).Scan(&count)
	if err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Errorf("dedup: %d rows share the sha256, want 2", count)
	}

	// Non-image downloads as an attachment.
	resp, body = upload(t, h, jar, "notes.txt", "text/plain", []byte("plain text file\n"), pageID)
	statusCode(t, resp, body, http.StatusCreated)
	txtURL := jsonField(t, body, "url")
	dresp, err = getWith(t, h, jar, txtURL)
	if err != nil {
		t.Fatal(err)
	}
	defer dresp.Body.Close()
	io.Copy(io.Discard, dresp.Body)
	if got := dresp.Header.Get("Content-Disposition"); !strings.HasPrefix(got, "attachment") {
		t.Errorf("Content-Disposition = %q, want attachment for non-images", got)
	}
}

// Oversized uploads are rejected with 413.
func TestFileUploadTooLarge(t *testing.T) {
	h := newFileHarness(t, 128) // tiny cap
	jar := newJar()
	runSetup(t, h, jar)

	spaceID := createSpaceReq(t, h, jar, map[string]any{"name": "Files"})
	_, body := h.do(t, http.MethodPost, "/pages", map[string]any{
		"spaceId": spaceID, "title": "Attach",
	}, jar)
	pageID := jsonField(t, body, "id")

	resp, body := upload(t, h, jar, "big.bin", "application/octet-stream",
		bytes.Repeat([]byte("y"), 512), pageID)
	statusCode(t, resp, body, http.StatusRequestEntityTooLarge)
}

// A malformed multipart body is 400, not 413.
func TestFileUploadMalformed(t *testing.T) {
	h := newFileHarness(t, 1024*1024)
	jar := newJar()
	runSetup(t, h, jar)

	req, err := http.NewRequest(http.MethodPost, h.srv.URL+"/files",
		strings.NewReader("this is not multipart at all"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "multipart/form-data; boundary=zz")
	client := &http.Client{Jar: jar}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(resp.Body)
	statusCode(t, resp, buf.Bytes(), http.StatusBadRequest)
	if !contains(buf.Bytes(), "VALIDATION_FAILED") {
		t.Errorf("malformed upload: %s", buf.String())
	}
}

// Denied MIME types are rejected with 415.
func TestFileUploadDeniedType(t *testing.T) {
	h := newFileHarness(t, 1024*1024)
	jar := newJar()
	runSetup(t, h, jar)

	spaceID := createSpaceReq(t, h, jar, map[string]any{"name": "Files"})
	_, body := h.do(t, http.MethodPost, "/pages", map[string]any{
		"spaceId": spaceID, "title": "Attach",
	}, jar)
	pageID := jsonField(t, body, "id")

	// HTML bytes sniff as text/html regardless of the system mime database,
	// so the deny list catches them deterministically.
	html := []byte("<!DOCTYPE html><html><body><script>alert(1)</script></body></html>")
	resp, body := upload(t, h, jar, "page.html", "text/html", html, pageID)
	statusCode(t, resp, body, http.StatusUnsupportedMediaType)
}

// Viewer can read, non-member gets 404 (specs/api.md §1.6).
func TestFileAuthz(t *testing.T) {
	h := newFileHarness(t, 1024*1024)
	jar := newJar()
	runSetup(t, h, jar)

	spaceID := createSpaceReq(t, h, jar, map[string]any{"name": "Files"})
	_, body := h.do(t, http.MethodPost, "/pages", map[string]any{
		"spaceId": spaceID, "title": "Attach",
	}, jar)
	pageID := jsonField(t, body, "id")

	resp, body := upload(t, h, jar, "shot.png", "image/png", pngBytes, pageID)
	statusCode(t, resp, body, http.StatusCreated)
	fileID := jsonField(t, body, "id")

	// Viewer member of the space: reads the file.
	viewer := signInMember(t, h, spaceID, "viewer", "VIEWER")
	gresp, err := getWith(t, h, viewer, "/files/"+fileID+"/shot.png")
	if err != nil {
		t.Fatal(err)
	}
	gresp.Body.Close()
	if gresp.StatusCode != http.StatusOK {
		t.Errorf("viewer download = %d, want 200", gresp.StatusCode)
	}

	// Viewer may not upload to the page (page is read-only for VIEWER role): 403.
	resp, _ = upload(t, h, viewer, "more.png", "image/png", pngBytes, pageID)
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("viewer upload = %d, want 403", resp.StatusCode)
	}

	// Non-member: 404 on both download and upload.
	outsider := signInUser(t, h, "outsider", "MEMBER")
	dresp, err := getWith(t, h, outsider, "/files/"+fileID+"/shot.png")
	if err != nil {
		t.Fatal(err)
	}
	dresp.Body.Close()
	if dresp.StatusCode != http.StatusNotFound {
		t.Errorf("outsider download = %d, want 404", dresp.StatusCode)
	}
	resp, _ = upload(t, h, outsider, "x.png", "image/png", pngBytes, pageID)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("outsider upload = %d, want 404", resp.StatusCode)
	}
}

// parseUUIDStr parses a UUID string for test queries.
func parseUUIDStr(t *testing.T, s string) [16]byte {
	t.Helper()
	id, err := uuid.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// signInMember creates a user with the given space role, signed in.
func signInMember(t *testing.T, h *harness, spaceID, username, roleKey string) *cookieJar {
	t.Helper()
	jar := signInUser(t, h, username, "MEMBER")

	// Look up the user and add the space membership.
	var userID pgtype.UUID
	err := h.pool.QueryRow(context.Background(),
		`SELECT id FROM users WHERE username = $1`, username).Scan(&userID)
	if err != nil {
		t.Fatalf("look up %s: %v", username, err)
	}
	var spaceUUID pgtype.UUID
	if err := h.pool.QueryRow(context.Background(),
		`SELECT id FROM spaces WHERE id = $1`, spaceID).Scan(&spaceUUID); err != nil {
		t.Fatal(err)
	}
	err = h.q.CreateSpaceMember(context.Background(), db.CreateSpaceMemberParams{
		SpaceID: spaceUUID,
		UserID:  userID,
		RoleKey: ref.SpaceRole(roleKey),
	})
	if err != nil {
		t.Fatalf("add member: %v", err)
	}
	return jar
}
