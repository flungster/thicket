//go:build integration

package authz_test

// M4-T02: the full endpoint × role authorization matrix (specs/api.md §1.6).
//
// Every route registered on the API server appears in the table below, and
// TestEndpointAuthzMatrixCoverage walks the real chi router the server
// registers: a route missing from the table fails the test, and so does a
// table entry the router does not know. Each cell pins the status and error
// code one role gets from one endpoint.
//
// The package is deliberately self-contained (its own harness and helpers):
// the matrix must probe the whole registered surface, not whatever the api
// package's tests happen to expose.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/api"
	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/backup"
	"github.com/flungster/thicket/apps/api/internal/collection"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/file"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/invite"
	"github.com/flungster/thicket/apps/api/internal/job"
	"github.com/flungster/thicket/apps/api/internal/logx"
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/presence"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/search"
	"github.com/flungster/thicket/apps/api/internal/setting"
	"github.com/flungster/thicket/apps/api/internal/setup"
	"github.com/flungster/thicket/apps/api/internal/share"
	"github.com/flungster/thicket/apps/api/internal/signup"
	"github.com/flungster/thicket/apps/api/internal/space"
	"github.com/flungster/thicket/apps/api/internal/system"
	"github.com/flungster/thicket/apps/api/internal/testdb"
	"github.com/flungster/thicket/apps/api/internal/transfer"
	"github.com/flungster/thicket/apps/api/internal/user"
)

// --- what the spec promises, and what came back ---

// expect is one pinned outcome: a status and, for JSON error bodies, the
// envelope's code.
type expect struct {
	status int
	code   string
}

// matches reports whether got is want or one of the row's alternates (the
// login and signup rows share one rate-limit bucket across the whole matrix,
// so a 429 after the burst is an acceptable answer there).
func (e expect) matches(want expect, alts []expect) bool {
	if e == want {
		return true
	}
	for _, alt := range alts {
		if e == alt {
			return true
		}
	}
	return false
}

// --- self-contained harness ---

type jar struct {
	mu      sync.Mutex
	cookies []*http.Cookie
}

func newJar() *jar { return &jar{} }

func (j *jar) SetCookies(_ *url.URL, cookies []*http.Cookie) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.cookies = append(j.cookies, cookies...)
}

func (j *jar) Cookies(_ *url.URL) []*http.Cookie {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := make([]*http.Cookie, len(j.cookies))
	copy(out, j.cookies)
	return out
}

type server struct {
	srv  *httptest.Server
	pool *pgxpool.Pool
	q    *db.Queries
	auth *auth.Service
	// dataDir is the instance's THICKET_DATA_DIR: /exports/{jobId} hangs
	// off it (DB§8), and the seeded export job writes there.
	dataDir string
}

func newServer(t *testing.T) *server {
	t.Helper()
	ctx := context.Background()
	handle := testdb.Setup(ctx, t)
	pool := handle.NewDB(ctx, t)

	q := db.New(pool)
	settings := setting.New(q)
	authSvc := auth.New(q, settings)
	authenticator := auth.NewAuthenticator(authSvc)
	pageSvc := page.New(pool, presence.New())
	gate := httpx.NewSetupGate(nil)
	dataDir := t.TempDir()
	blobs, err := file.NewLocalStore(filepath.Join(dataDir, "files"))
	if err != nil {
		t.Fatalf("local store: %v", err)
	}

	handler := api.NewServer(api.Deps{
		Auth:              authSvc,
		Authenticator:     authenticator,
		Limiter:           auth.NewLoginLimiter(),
		Setup:             setup.New(pool),
		Space:             space.New(pool),
		Page:              pageSvc,
		File:              file.New(pool, blobs, 1<<20),
		Search:            search.NewHandlers(pool, search.NewPostgres(pool), pageSvc),
		Settings:          settings,
		UserService:       user.New(pool, authSvc),
		InviteService:     invite.New(pool),
		SignupService:     signup.New(pool, settings),
		ShareService:      share.New(pool),
		CollectionService: collection.New(pool, pageSvc, 25*1024*1024, t.TempDir()),
		ExportService:     transfer.NewService(pool, transfer.New(pool, blobs, "", ""), page.New(pool, presence.New()), space.New(pool), file.New(pool, blobs, 1<<20), collection.New(pool, page.New(pool, presence.New()), 1<<20, dataDir), dataDir, 1<<20),
		MaxUpload:         25 * 1024 * 1024,
		MaxImport:         25 * 1024 * 1024,
		Jobs:              job.NewHandlers(job.New(pool)),
		Backups:           backup.NewHandlers(dataDir, pool),
		// The restore rows only reach the authz gate and the name check,
		// so the migrations FS and the worker callbacks stay unused.
		Restore:   backup.NewRestoreHandlers(dataDir, "", "test", nil, pool, &backup.Gate{}, nil, nil),
		System:    system.NewHandlers(pool, dataDir, settings, logx.NewRing(slog.NewTextHandler(io.Discard, nil), 100), nil, "test", "test", time.Now(), func() (int, error) { return 0, nil }),
		SetupGate: gate,
	}).Handler()

	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return &server{srv: srv, pool: pool, q: q, auth: authSvc, dataDir: dataDir}
}

// do makes one JSON request and returns the response and body.
func (s *server) do(t *testing.T, method, path string, body any, j *jar, ifMatch string) (*http.Response, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, s.srv.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if ifMatch != "" {
		req.Header.Set("If-Match", ifMatch)
	}
	client := &http.Client{}
	if j != nil {
		client.Jar = j
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, payload
}

// doText makes one non-JSON request (the raw markdown routes).
func (s *server) doText(t *testing.T, method, path, contentType, body string, j *jar, ifMatch string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, s.srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", contentType)
	if ifMatch != "" {
		req.Header.Set("If-Match", ifMatch)
	}
	client := &http.Client{}
	if j != nil {
		client.Jar = j
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, payload
}

// upload posts a multipart attachment as the jar's caller.
func (s *server) upload(t *testing.T, j *jar, pageID string) (*http.Response, []byte) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", "note.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	if err := mw.WriteField("pageId", pageID); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, s.srv.URL+"/files", &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	client := &http.Client{}
	if j != nil {
		client.Jar = j
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	payload, _ := io.ReadAll(resp.Body)
	return resp, payload
}

// uploadTo posts a multipart file upload (field `file`, plus any extra text
// fields) to path as the jar's caller; it backs the CSV import routes.
func (s *server) uploadTo(t *testing.T, j *jar, path, filename, content string, fields map[string]string) (*http.Response, []byte) {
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
	for name, value := range fields {
		if err := mw.WriteField(name, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, s.srv.URL+path, &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	client := &http.Client{}
	if j != nil {
		client.Jar = j
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	payload, _ := io.ReadAll(resp.Body)
	return resp, payload
}

func expectOf(t *testing.T, resp *http.Response, body []byte) expect {
	t.Helper()
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		return expect{resp.StatusCode, ""}
	}
	var envelope map[string]any
	if err := json.Unmarshal(body, &envelope); err != nil {
		t.Fatalf("decode body: %v: %s", err, body)
	}
	e, _ := envelope["error"].(map[string]any)
	code, _ := e["code"].(string)
	return expect{resp.StatusCode, code}
}

func jsonField(t *testing.T, body []byte, field string) string {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatalf("decode body: %v: %s", err, body)
	}
	v, _ := m[field].(string)
	return v
}

// --- the cast ---

// role is one caller in the matrix.
type role struct {
	name string
	id   string
	jar  *jar
}

type matrixFixture struct {
	t     *testing.T
	s     *server
	ctx   context.Context
	roles map[string]role

	spaceID string
	pageID  string // a page in the private space, owned by owner
	fileID  string // an attachment on that page
	revPage string // a page with revisions, for the revision rows
	revID   string // its oldest revision

	// exportJob is a finished EXPORT job owned by owner with its archive on
	// disk, so the download row pins creator-or-admin.
	exportJob string

	victimID string // a user the password-reset rows may revoke at will
}

var setupBody = map[string]any{
	"workspaceName": "Homelab",
	"email":         "ann@example.com",
	"username":      "ann",
	"displayName":   "Ann",
	"password":      "correct horse battery",
}

func newMatrixFixture(t *testing.T) *matrixFixture {
	t.Helper()
	f := &matrixFixture{t: t, s: newServer(t), ctx: context.Background(), roles: map[string]role{}}

	// The admin is the setup account.
	adminJar := newJar()
	resp, body := f.s.do(t, http.MethodPost, "/setup", setupBody, adminJar, "")
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("setup: %d %s", resp.StatusCode, body)
	}
	f.roles["admin"] = role{name: "admin", id: jsonField(t, body, "id"), jar: adminJar}

	// owner, editor and viewer hold a role in the private space;
	// non-member holds none. Everyone is created and signed in directly,
	// so the fixture never spends the login rate limiter's budget.
	f.roles["owner"] = f.member("owner")
	f.roles["editor"] = f.member("editor")
	f.roles["viewer"] = f.member("viewer")
	outsider := f.member("outside")
	outsider.name = "non-member"
	f.roles["non-member"] = outsider

	// The private space, owned by owner, with editor and viewer in it.
	ownerJar := f.roles["owner"].jar
	resp, body = f.s.do(t, http.MethodPost, "/spaces",
		map[string]any{"name": "Private"}, ownerJar, "")
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create space: %d %s", resp.StatusCode, body)
	}
	f.spaceID = jsonField(t, body, "id")
	for _, name := range []string{"editor", "viewer"} {
		f.addMember(f.spaceID, f.roles[name].id, spaceRoleOf(name))
	}

	// A page in the space with an attachment, and a page with revisions.
	f.pageID = f.createPage(ownerJar, "Private doc", "body")
	_, body = f.s.upload(t, ownerJar, f.pageID)
	f.fileID = jsonField(t, body, "id")
	f.revPage = f.createPage(ownerJar, "History", "# v1\n")
	f.seedRevisions()

	// A candidate user for the member-management rows, and a victim for
	// the password-reset rows (a reset revokes sessions).
	f.roles["target"] = role{name: "target", id: f.createUser("target")}
	f.victimID = f.createUser("victim")

	f.exportJob = f.seedExportJob(f.roles["owner"])
	return f
}

// seedExportJob inserts a finished EXPORT job owned by owner and writes its
// archive into the instance's exports directory (DB§8).
func (f *matrixFixture) seedExportJob(owner role) string {
	f.t.Helper()
	var id string
	err := f.s.pool.QueryRow(f.ctx, `
		INSERT INTO jobs (job_kind_key, payload, created_by, job_status_key, result, finished_at)
		VALUES ('EXPORT', '{"format":"MARKDOWN_ZIP"}', $1, 'SUCCEEDED', '{"file":"export.zip"}', now())
		RETURNING id`, uuid.MustParse(owner.id)).Scan(&id)
	if err != nil {
		f.t.Fatalf("seed export job: %v", err)
	}
	dir := filepath.Join(f.s.dataDir, "exports", id)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		f.t.Fatalf("export dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "export.zip"), []byte("PK\x03\x04-seed"), 0o600); err != nil {
		f.t.Fatalf("export file: %v", err)
	}
	return id
}

func spaceRoleOf(name string) ref.SpaceRole {
	switch name {
	case "owner":
		return ref.SpaceRoleOwner
	case "editor":
		return ref.SpaceRoleEditor
	default:
		return ref.SpaceRoleViewer
	}
}

// member creates a MEMBER user and returns a signed-in role for them,
// bypassing the login endpoint (and its rate limiter) entirely.
func (f *matrixFixture) member(username string) role {
	f.t.Helper()
	id := f.createUser(username)
	token, _, err := f.s.auth.CreateSession(f.ctx, uuid.MustParse(id), "matrix-test", netip.Addr{})
	if err != nil {
		f.t.Fatalf("session for %s: %v", username, err)
	}
	j := newJar()
	j.SetCookies(nil, []*http.Cookie{auth.SessionCookie(token, false)})
	return role{name: username, id: id, jar: j}
}

func (f *matrixFixture) createUser(username string) string {
	f.t.Helper()
	hash, err := auth.HashPassword("correct horse battery")
	if err != nil {
		f.t.Fatal(err)
	}
	row, err := f.s.q.CreateUser(f.ctx, db.CreateUserParams{
		Email:        username + "@example.com",
		Username:     username,
		DisplayName:  username,
		PasswordHash: pgutil.Text(hash),
		RoleKey:      ref.UserRoleMember,
	})
	if err != nil {
		f.t.Fatalf("create user %s: %v", username, err)
	}
	return uuid.UUID(row.ID.Bytes).String()
}

func (f *matrixFixture) addMember(spaceID, userID string, r ref.SpaceRole) {
	f.t.Helper()
	err := f.s.q.CreateSpaceMember(f.ctx, db.CreateSpaceMemberParams{
		SpaceID: pgutil.UUID(uuid.MustParse(spaceID)),
		UserID:  pgutil.UUID(uuid.MustParse(userID)),
		RoleKey: r,
	})
	if err != nil {
		f.t.Fatalf("seed member: %v", err)
	}
}

func (f *matrixFixture) createPage(j *jar, title, content string) string {
	f.t.Helper()
	resp, body := f.s.do(f.t, http.MethodPost, "/pages", map[string]any{
		"spaceId": f.spaceID, "title": title, "contentMd": content,
	}, j, "")
	if resp.StatusCode != http.StatusCreated {
		f.t.Fatalf("create page: %d %s", resp.StatusCode, body)
	}
	return jsonField(f.t, body, "id")
}

// etag reads a page's current ETag as the owner.
func (f *matrixFixture) etag(pageID string) string {
	f.t.Helper()
	resp, body := f.s.do(f.t, http.MethodGet, "/pages/"+pageID, nil, f.roles["owner"].jar, "")
	if resp.StatusCode != http.StatusOK {
		f.t.Fatalf("seed read of %s: %d %s", pageID, resp.StatusCode, body)
	}
	return resp.Header.Get("ETag")
}

// trashedPage deletes a fresh page as the owner, leaving it in the bin.
func (f *matrixFixture) trashedPage(title string) string {
	f.t.Helper()
	id := f.createPage(f.roles["owner"].jar, title, "doomed")
	resp, body := f.s.do(f.t, http.MethodDelete, "/pages/"+id, nil, f.roles["owner"].jar, "")
	if resp.StatusCode != http.StatusNoContent {
		f.t.Fatalf("trash page: %d %s", resp.StatusCode, body)
	}
	return id
}

// seedRevisions gives revPage two extra revisions and records the oldest.
func (f *matrixFixture) seedRevisions() {
	f.t.Helper()
	ownerJar := f.roles["owner"].jar
	etag := f.etag(f.revPage)
	for _, content := range []string{"# v2\n", "# v3\n"} {
		resp, body := f.s.do(f.t, http.MethodPut, "/pages/"+f.revPage, map[string]any{
			"title": "History", "contentMd": content,
		}, ownerJar, etag)
		if resp.StatusCode != http.StatusOK {
			f.t.Fatalf("revision save: %d %s", resp.StatusCode, body)
		}
		etag = resp.Header.Get("ETag")
	}
	rows, err := f.s.q.ListPageRevisions(f.ctx, db.ListPageRevisionsParams{
		PageID:    pgutil.UUID(uuid.MustParse(f.revPage)),
		LimitRows: 10,
	})
	if err != nil || len(rows) == 0 {
		f.t.Fatalf("list revisions: %v", err)
	}
	f.revID = uuid.UUID(rows[len(rows)-1].ID.Bytes).String() // newest first
}

// newInvite creates an invite as the admin and returns its id.
func (f *matrixFixture) newInvite() string {
	f.t.Helper()
	resp, body := f.s.do(f.t, http.MethodPost, "/invites",
		map[string]any{"role": "MEMBER"}, f.roles["admin"].jar, "")
	if resp.StatusCode != http.StatusCreated {
		f.t.Fatalf("create invite: %d %s", resp.StatusCode, body)
	}
	return jsonField(f.t, body, "id")
}

// publishPage creates a fresh page as the owner and publishes it, returning
// the share id (the share rows of the matrix cells each get a page of their
// own: a page has at most one live share).
func (f *matrixFixture) publishPage(title string) string {
	f.t.Helper()
	id := f.createPage(f.roles["owner"].jar, title, "body")
	resp, body := f.s.do(f.t, http.MethodPost, "/shares",
		map[string]any{"pageId": id}, f.roles["owner"].jar, "")
	if resp.StatusCode != http.StatusCreated {
		f.t.Fatalf("publish: %d %s", resp.StatusCode, body)
	}
	return jsonField(f.t, body, "id")
}

// --- the matrix ---

// matrixRow is one endpoint: how to reach it and what each role must get.
type matrixRow struct {
	name string
	// alts are additional acceptable answers for every cell (only the
	// rate-limited public endpoints need them: the whole matrix shares one
	// per-IP bucket, so a 429 once the burst is spent is expected).
	alts []expect
	// run performs the request as role and reports what came back.
	run func(f *matrixFixture, r role) expect
	// want is the spec's promise per role name.
	want map[string]expect
}

// shortcuts for the repeated answers.
var (
	_200      = expect{http.StatusOK, ""}
	_201      = expect{http.StatusCreated, ""}
	_202      = expect{http.StatusAccepted, ""}
	_204      = expect{http.StatusNoContent, ""}
	_400      = expect{http.StatusBadRequest, "VALIDATION_FAILED"}
	_401      = expect{http.StatusUnauthorized, "UNAUTHENTICATED"}
	_403      = expect{http.StatusForbidden, "FORBIDDEN"}
	_404      = expect{http.StatusNotFound, "NOT_FOUND"}
	_409Setup = expect{http.StatusConflict, "SETUP_COMPLETE"}
	_429      = expect{http.StatusTooManyRequests, "RATE_LIMITED"}
)

// authed builds the want map for endpoints that every signed-in role may
// call, with anonymous rejected.
func authed(ok expect) map[string]expect {
	return map[string]expect{
		"anonymous": _401, "owner": ok, "editor": ok, "viewer": ok,
		"non-member": ok, "admin": ok,
	}
}

// all builds the want map for the public endpoints (setup, login, signup):
// no caller is rejected for lack of a session.
func all(ok expect) map[string]expect {
	return map[string]expect{
		"anonymous": ok, "owner": ok, "editor": ok, "viewer": ok,
		"non-member": ok, "admin": ok,
	}
}

// throwaway returns a fresh signed-in jar for rows that consume the
// session (logout must not kill the role's own session).
func (f *matrixFixture) throwaway(r role) *jar {
	f.t.Helper()
	id := f.createUser("throwaway-" + strings.ReplaceAll(r.name, " ", "-"))
	token, _, err := f.s.auth.CreateSession(f.ctx, uuid.MustParse(id), "matrix-test", netip.Addr{})
	if err != nil {
		f.t.Fatalf("throwaway session: %v", err)
	}
	j := newJar()
	j.SetCookies(nil, []*http.Cookie{auth.SessionCookie(token, false)})
	return j
}

func TestEndpointAuthzMatrix(t *testing.T) {
	f := newMatrixFixture(t)
	rows := matrixRows(f)

	// Every signed-in role plus the anonymous one.
	callers := []role{
		{name: "anonymous", jar: newJar()},
		f.roles["owner"], f.roles["editor"], f.roles["viewer"],
		f.roles["non-member"], f.roles["admin"],
	}

	for _, row := range rows {
		for _, r := range callers {
			t.Run(row.name+" / "+r.name, func(t *testing.T) {
				want, ok := row.want[r.name]
				if !ok {
					t.Fatalf("no expectation for role %q", r.name)
				}
				if got := row.run(f, r); !got.matches(want, row.alts) {
					t.Errorf("got %+v, want %+v", got, want)
				}
			})
		}
	}
}

// TestEndpointAuthzMatrixCoverage fails when the router and the table
// disagree: a registered route missing from the table, or a table entry the
// server does not register.
func TestEndpointAuthzMatrixCoverage(t *testing.T) {
	f := newMatrixFixture(t)

	// The server hands back the chi router it registered on; walk it.
	mux, ok := f.s.srv.Config.Handler.(*chi.Mux)
	if !ok {
		// httptest wraps nothing: Config.Handler is the server's handler.
		t.Fatalf("server handler is %T, want *chi.Mux", f.s.srv.Config.Handler)
	}
	registered := map[string]bool{}
	if err := chi.Walk(mux, func(method, endpoint string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		registered[method+" "+endpoint] = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	tabled := map[string]bool{}
	for _, row := range matrixRows(f) {
		if tabled[row.name] {
			t.Errorf("duplicate table entry %q", row.name)
		}
		tabled[row.name] = true
	}

	for route := range registered {
		if !tabled[route] {
			t.Errorf("route %q is registered but missing from the matrix table", route)
		}
	}
	for route := range tabled {
		if !registered[route] {
			t.Errorf("table entry %q is not registered on the server", route)
		}
	}
}
