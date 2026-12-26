//go:build integration

package api_test

// Role × endpoint matrix over HTTP. The authz and service tests cover the
// permission *logic*; these drive the real handlers so the status and error
// code each role gets is pinned, including the owner-only rows (PATCH and
// DELETE /spaces/{id}) that nothing exercised before (specs/api.md §1.6).

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/flungster/thicket/apps/api/internal/api"
	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/file"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/invite"
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/presence"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/search"
	"github.com/flungster/thicket/apps/api/internal/setting"
	"github.com/flungster/thicket/apps/api/internal/setup"
	"github.com/flungster/thicket/apps/api/internal/signup"
	"github.com/flungster/thicket/apps/api/internal/space"
	"github.com/flungster/thicket/apps/api/internal/testdb"
	"github.com/flungster/thicket/apps/api/internal/user"
)

// expect is what the spec promises one role for one endpoint.
type expect struct {
	status int
	// code is the error envelope's code, or "" when the body is not an error.
	code string
}

// matrixRole is one caller: a label for the subtest, their user id and a
// session jar, or a nil jar for the anonymous caller.
type matrixRole struct {
	name string
	// id is the caller's user id; role is the space role they hold, or ""
	// for a caller who is in neither space.
	id   uuid.UUID
	role ref.SpaceRole
	jar  *cookieJar
}

// matrixFixture is the cast from specs/api.md §1.6: an ADMIN (the setup
// account), plus a MEMBER who owns a private and a public space, an editor
// and a viewer in both, and one outsider who is in neither.
type matrixFixture struct {
	h   *harness
	ctx context.Context

	admin     matrixRole
	owner     matrixRole
	editor    matrixRole
	viewer    matrixRole
	nonMember matrixRole

	privateSpace string // owned by owner, members only
	publicSpace  string // owned by owner, readable by any signed-in user

	pageInPrivate string
	pageInPublic  string
}

func newMatrixFixture(t *testing.T) *matrixFixture {
	t.Helper()

	h := newFullHarness(t)
	ctx := context.Background()
	f := &matrixFixture{h: h, ctx: ctx}

	// The ADMIN account is created by setup and signed in.
	admin := newJar()
	runSetup(t, h, admin)
	f.admin = matrixRole{name: "admin", id: uuid.MustParse(f.userID(t, admin)), jar: admin}

	// owner, editor and viewer are MEMBER accounts holding a role in both
	// spaces; the outsider holds neither.
	f.owner = f.member(t, "owner", ref.SpaceRoleOwner)
	f.editor = f.member(t, "editor", ref.SpaceRoleEditor)
	f.viewer = f.member(t, "viewer", ref.SpaceRoleViewer)
	outside := signInUser(t, h, "outside", "MEMBER")
	f.nonMember = matrixRole{
		name: "non-member", id: uuid.MustParse(f.userID(t, outside)), jar: outside,
	}

	// One space per visibility, owned by owner, with editor and viewer in it.
	f.privateSpace = f.newSpace(t, "Private", "")
	f.publicSpace = f.newSpace(t, "Public", "PUBLIC")

	f.pageInPrivate = newTestPage(t, h, f.owner.jar, f.privateSpace, "Private doc")
	f.pageInPublic = newTestPage(t, h, f.owner.jar, f.publicSpace, "Public doc")

	return f
}

// member signs a user in and records the space role they hold.
func (f *matrixFixture) member(t *testing.T, name string, role ref.SpaceRole) matrixRole {
	t.Helper()

	jar := signInUser(t, f.h, name, "MEMBER")

	return matrixRole{name: name, id: uuid.MustParse(f.userID(t, jar)), role: role, jar: jar}
}

// userID signs a user in and returns their id.
func (f *matrixFixture) userID(t *testing.T, jar *cookieJar) string {
	t.Helper()

	resp, body := f.h.do(t, http.MethodGet, "/me", nil, jar)
	statusCode(t, resp, body, http.StatusOK)

	return jsonField(t, body, "id")
}

// newSpace creates a space owned by owner with the given visibility and adds
// editor and viewer to it. Creation takes no visibility (specs/api.md
// §2.3), so the visibility is patched on afterwards as owner.
func (f *matrixFixture) newSpace(t *testing.T, name, visibility string) string {
	t.Helper()

	spaceID := createSpaceReq(t, f.h, f.owner.jar, map[string]any{"name": name})
	if visibility != "" {
		resp, body := f.h.do(t, http.MethodPatch, "/spaces/"+spaceID,
			map[string]any{"visibility": visibility}, f.owner.jar)
		statusCode(t, resp, body, http.StatusOK)
	}

	for _, member := range []matrixRole{f.editor, f.viewer} {
		err := f.h.q.CreateSpaceMember(f.ctx, db.CreateSpaceMemberParams{
			SpaceID: pgutil.UUID(uuid.MustParse(spaceID)),
			UserID:  pgutil.UUID(member.id),
			RoleKey: member.role,
		})
		if err != nil {
			t.Fatalf("add %s to %s: %v", member.name, name, err)
		}
	}

	return spaceID
}

// freshPage creates a live page in a space, owned by owner.
func (f *matrixFixture) freshPage(t *testing.T, spaceID, title string) string {
	t.Helper()
	return newTestPage(t, f.h, f.owner.jar, spaceID, title)
}

// freshEtag returns a current If-Match value for a page, so a write row
// cannot fail for the wrong reason (a tag captured before an earlier row
// edited the page).
func (f *matrixFixture) freshEtag(t *testing.T, pageID string) string {
	t.Helper()

	resp, body := f.h.do(t, http.MethodGet, "/pages/"+pageID, nil, f.owner.jar)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("seed read of %s: %d %s", pageID, resp.StatusCode, body)
	}

	return resp.Header.Get("ETag")
}

// matrixRow is one endpoint plus what each role should get from it.
type matrixRow struct {
	name string
	// run performs the request as role and reports what came back.
	run func(t *testing.T, f *matrixFixture, role matrixRole) expect
	// want is the expectation from specs/api.md, keyed by role name.
	want map[string]expect
}

// runMatrix checks every row against every role, so a wrong answer from any
// one of them shows up as its own subtest.
func runMatrix(t *testing.T, f *matrixFixture, rows []matrixRow) {
	t.Helper()

	roles := []matrixRole{
		// An empty jar sends no session cookie.
		{name: "anonymous", jar: newJar()},
		f.owner, f.editor, f.viewer, f.nonMember, f.admin,
	}

	for _, row := range rows {
		for _, role := range roles {
			t.Run(row.name+" / "+role.name, func(t *testing.T) {
				want, ok := row.want[role.name]
				if !ok {
					t.Fatalf("no expectation for role %q", role.name)
				}

				if got := row.run(t, f, role); got != want {
					t.Errorf("got %+v, want %+v", got, want)
				}
			})
		}
	}
}

// newFullHarness wires every domain service, so one fixture can probe the
// whole surface (specs/api.md §2).
func newFullHarness(t *testing.T) *harness {
	t.Helper()

	ctx := context.Background()
	handle := testdb.Setup(ctx, t)
	pool := handle.NewDB(ctx, t)

	q := db.New(pool)
	settings := setting.New(q)
	authSvc := auth.New(q, settings)
	authenticator := auth.NewAuthenticator(authSvc)
	pageSvc := page.New(pool)
	// Same wiring as cmd/thicket-api: without a store the heartbeat would
	// answer 200 for every caller instead of checking access.
	pageSvc.Presence = presence.New()
	gate := httpx.NewSetupGate(nil)

	blobs, err := file.NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatalf("local store: %v", err)
	}

	srv := httptest.NewServer(api.NewServer(api.Deps{
		Auth:          authSvc,
		Authenticator: authenticator,
		Limiter:       auth.NewLoginLimiter(),
		Setup:         setup.New(pool),
		Space:         space.New(pool),
		Page:          pageSvc,
		File:          file.New(pool, blobs, 1<<20), // part-level cap... (COL§7).
		MaxUpload:     1 << 20,                      // ... and body cap. (COL§7)
		Search:        search.NewHandlers(pool, search.NewPostgres(pool), pageSvc, authenticator, gate),
		Settings:      settings,
		UserService:   user.New(pool, authSvc),
		InviteService: invite.New(pool),
		SignupService: signup.New(pool, settings),
		SetupGate:     gate,
	}).Handler())
	t.Cleanup(srv.Close)

	return &harness{srv: srv, pool: pool, q: q, authSvc: authSvc}
}

// expectOf builds the expectation from a response. Only JSON bodies carry an
// error code: /pages/{id} and /pages/{id}/raw answer with markdown, and the
// download endpoints with binary.
func expectOf(t *testing.T, resp *http.Response, body []byte) expect {
	t.Helper()

	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		return expect{resp.StatusCode, ""}
	}

	var envelope map[string]any
	decodeJSON(t, body, &envelope)

	return expect{resp.StatusCode, codeOf(envelope)}
}

// call makes one JSON request as role and reports the status and code.
func (f *matrixFixture) call(t *testing.T, method, path string, body any, role matrixRole) expect {
	t.Helper()

	resp, payload := f.h.do(t, method, path, body, role.jar)

	return expectOf(t, resp, payload)
}

// callIfMatch makes an If-Match request as role.
func (f *matrixFixture) callIfMatch(t *testing.T, method, path string, body any, role matrixRole, etag string) expect {
	t.Helper()

	resp, payload := f.h.do2(t, method, path, body, role.jar, etag)

	return expectOf(t, resp, payload)
}

// freshRevision saves a page twice as owner and returns the id of its
// oldest revision, so restore rows have something to roll back to.
func (f *matrixFixture) freshRevision(t *testing.T, pageID string) string {
	t.Helper()

	etag := f.freshEtag(t, pageID)
	etag = mustPutPage(t, f.h, f.owner.jar, pageID, "# v2\n", etag)
	mustPutPage(t, f.h, f.owner.jar, pageID, "# v3\n", etag)

	rows, err := f.h.q.ListPageRevisions(f.ctx, db.ListPageRevisionsParams{
		PageID:    pgutil.UUID(uuid.MustParse(pageID)),
		LimitRows: 10,
	})
	if err != nil || len(rows) == 0 {
		t.Fatalf("list revisions of %s: %v (%d rows)", pageID, err, len(rows))
	}

	return uuid.UUID(rows[len(rows)-1].ID.Bytes).String() // newest first
}

// trashedPage deletes a page as owner and returns its id, so trash rows
// start from a page that is actually in the bin.
func (f *matrixFixture) trashedPage(t *testing.T, spaceID, title string) string {
	t.Helper()

	pageID := f.freshPage(t, spaceID, title)
	resp, body := f.h.do(t, http.MethodDelete, "/pages/"+pageID, nil, f.owner.jar)
	statusCode(t, resp, body, http.StatusNoContent)

	return pageID
}

// TestMetaRoleMatrix covers the metadata endpoints, which are mostly [auth]
// (any signed-in caller) rather than role-gated.
func TestMetaRoleMatrix(t *testing.T) {
	f := newMatrixFixture(t)

	runMatrix(t, f, []matrixRow{
		{
			name: "GET /spaces/{private}/tree",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				return f.call(t, http.MethodGet, "/spaces/"+f.privateSpace+"/tree", nil, r)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusOK, ""},
				"editor":     {http.StatusOK, ""},
				"viewer":     {http.StatusOK, ""},
				"non-member": {http.StatusNotFound, "NOT_FOUND"},
				"admin":      {http.StatusOK, ""},
			},
		},
		{
			name: "GET /me/recent",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				return f.call(t, http.MethodGet, "/me/recent", nil, r)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusOK, ""},
				"editor":     {http.StatusOK, ""},
				"viewer":     {http.StatusOK, ""},
				"non-member": {http.StatusOK, ""},
				"admin":      {http.StatusOK, ""},
			},
		},
		{
			name: "GET /search",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				return f.call(t, http.MethodGet, "/search?q=doc", nil, r)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusOK, ""},
				"editor":     {http.StatusOK, ""},
				"viewer":     {http.StatusOK, ""},
				"non-member": {http.StatusOK, ""},
				"admin":      {http.StatusOK, ""},
			},
		},
		{
			name: "GET /pages/suggest",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				return f.call(t, http.MethodGet, "/pages/suggest?q=doc", nil, r)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusOK, ""},
				"editor":     {http.StatusOK, ""},
				"viewer":     {http.StatusOK, ""},
				"non-member": {http.StatusOK, ""},
				"admin":      {http.StatusOK, ""},
			},
		},
		{
			name: "GET /tags",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				return f.call(t, http.MethodGet, "/tags", nil, r)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusOK, ""},
				"editor":     {http.StatusOK, ""},
				"viewer":     {http.StatusOK, ""},
				"non-member": {http.StatusOK, ""},
				"admin":      {http.StatusOK, ""},
			},
		},
		{
			name: "GET /tags/{name}/pages",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				return f.call(t, http.MethodGet, "/tags/no-such-tag/pages", nil, r)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusOK, ""},
				"editor":     {http.StatusOK, ""},
				"viewer":     {http.StatusOK, ""},
				"non-member": {http.StatusOK, ""},
				"admin":      {http.StatusOK, ""},
			},
		},
		{
			// Favorites belong to the caller, so every signed-in role gets
			// the same answer (specs/api.md §2.6).
			name: "GET /me/favorites",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				return f.call(t, http.MethodGet, "/me/favorites", nil, r)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusOK, ""},
				"editor":     {http.StatusOK, ""},
				"viewer":     {http.StatusOK, ""},
				"non-member": {http.StatusOK, ""},
				"admin":      {http.StatusOK, ""},
			},
		},
		{
			name: "PUT /me/favorites/{private}",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				return f.call(t, http.MethodPut, "/me/favorites/"+f.pageInPrivate, nil, r)
			},
			// A page the caller cannot read is 404, not a favorite they
			// should not learn about (specs/api.md §1.6).
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusNoContent, ""},
				"editor":     {http.StatusNoContent, ""},
				"viewer":     {http.StatusNoContent, ""},
				"non-member": {http.StatusNotFound, "NOT_FOUND"},
				"admin":      {http.StatusNoContent, ""},
			},
		},
		{
			name: "DELETE /me/favorites/{private}",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				return f.call(t, http.MethodDelete, "/me/favorites/"+f.pageInPrivate, nil, r)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusNoContent, ""},
				"editor":     {http.StatusNoContent, ""},
				"viewer":     {http.StatusNoContent, ""},
				"non-member": {http.StatusNoContent, ""},
				"admin":      {http.StatusNoContent, ""},
			},
		},
		{
			name: "GET /pages/{private}/backlinks",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				return f.call(t, http.MethodGet, "/pages/"+f.pageInPrivate+"/backlinks", nil, r)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusOK, ""},
				"editor":     {http.StatusOK, ""},
				"viewer":     {http.StatusOK, ""},
				"non-member": {http.StatusNotFound, "NOT_FOUND"},
				"admin":      {http.StatusOK, ""},
			},
		},
		{
			name: "POST /pages/{private}/presence",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				return f.call(t, http.MethodPost, "/pages/"+f.pageInPrivate+"/presence",
					map[string]any{"editing": true}, r)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusOK, ""},
				"editor":     {http.StatusOK, ""},
				"viewer":     {http.StatusOK, ""},
				"non-member": {http.StatusNotFound, "NOT_FOUND"},
				"admin":      {http.StatusOK, ""},
			},
		},
	})
}

// TestHistoryTrashSettingsMatrix covers revisions, the bin and settings.
func TestHistoryTrashSettingsMatrix(t *testing.T) {
	f := newMatrixFixture(t)

	runMatrix(t, f, []matrixRow{
		{
			name: "GET /pages/{private}/revisions",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				page := f.freshPage(t, f.privateSpace, "History")
				f.freshRevision(t, page)

				return f.call(t, http.MethodGet, "/pages/"+page+"/revisions", nil, r)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusOK, ""},
				"editor":     {http.StatusOK, ""},
				"viewer":     {http.StatusOK, ""},
				"non-member": {http.StatusNotFound, "NOT_FOUND"},
				"admin":      {http.StatusOK, ""},
			},
		},
		{
			name: "GET /pages/{private}/revisions/{rev}",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				page := f.freshPage(t, f.privateSpace, "History")
				revision := f.freshRevision(t, page)

				return f.call(t, http.MethodGet,
					"/pages/"+page+"/revisions/"+revision, nil, r)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusOK, ""},
				"editor":     {http.StatusOK, ""},
				"viewer":     {http.StatusOK, ""},
				"non-member": {http.StatusNotFound, "NOT_FOUND"},
				"admin":      {http.StatusOK, ""},
			},
		},
		{
			name: "POST /pages/{private}/revisions/{rev}/restore",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				page := f.freshPage(t, f.privateSpace, "Rollback")
				revision := f.freshRevision(t, page)
				etag := f.freshEtag(t, page)

				return f.callIfMatch(t, http.MethodPost,
					"/pages/"+page+"/revisions/"+revision+"/restore", nil, r, etag)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusOK, ""},
				"editor":     {http.StatusOK, ""},
				"viewer":     {http.StatusForbidden, "FORBIDDEN"},
				"non-member": {http.StatusNotFound, "NOT_FOUND"},
				"admin":      {http.StatusOK, ""},
			},
		},
		{
			name: "GET /trash",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				return f.call(t, http.MethodGet, "/trash?spaceId="+f.privateSpace, nil, r)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusOK, ""},
				"editor":     {http.StatusOK, ""},
				"viewer":     {http.StatusOK, ""},
				"non-member": {http.StatusOK, ""},
				"admin":      {http.StatusOK, ""},
			},
		},
		{
			name: "POST /trash/{page}/restore",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				// Re-seed so each role restores a page of its own.
				page := f.trashedPage(t, f.privateSpace, "In bin")

				return f.call(t, http.MethodPost, "/trash/"+page+"/restore", nil, r)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusOK, ""},
				"editor":     {http.StatusOK, ""},
				"viewer":     {http.StatusForbidden, "FORBIDDEN"},
				"non-member": {http.StatusNotFound, "NOT_FOUND"},
				"admin":      {http.StatusOK, ""},
			},
		},
		{
			name: "DELETE /trash/{page}",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				page := f.trashedPage(t, f.privateSpace, "Doomed")

				return f.call(t, http.MethodDelete, "/trash/"+page, nil, r)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusNoContent, ""},
				"editor":     {http.StatusForbidden, "FORBIDDEN"},
				"viewer":     {http.StatusForbidden, "FORBIDDEN"},
				"non-member": {http.StatusNotFound, "NOT_FOUND"},
				"admin":      {http.StatusNoContent, ""},
			},
		},
		{
			name: "GET /settings",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				return f.call(t, http.MethodGet, "/settings", nil, r)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusForbidden, "FORBIDDEN"},
				"editor":     {http.StatusForbidden, "FORBIDDEN"},
				"viewer":     {http.StatusForbidden, "FORBIDDEN"},
				"non-member": {http.StatusForbidden, "FORBIDDEN"},
				"admin":      {http.StatusOK, ""},
			},
		},
		{
			name: "PATCH /settings",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				return f.call(t, http.MethodPatch, "/settings",
					map[string]any{"workspace.name": "Homelab"}, r)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusForbidden, "FORBIDDEN"},
				"editor":     {http.StatusForbidden, "FORBIDDEN"},
				"viewer":     {http.StatusForbidden, "FORBIDDEN"},
				"non-member": {http.StatusForbidden, "FORBIDDEN"},
				"admin":      {http.StatusOK, ""},
			},
		},
	})
}
func TestPageRoleMatrix(t *testing.T) {
	f := newMatrixFixture(t)

	runMatrix(t, f, []matrixRow{
		{
			name: "GET /pages/{private}",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				return f.call(t, http.MethodGet, "/pages/"+f.pageInPrivate, nil, r)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusOK, ""},
				"editor":     {http.StatusOK, ""},
				"viewer":     {http.StatusOK, ""},
				"non-member": {http.StatusNotFound, "NOT_FOUND"},
				"admin":      {http.StatusOK, ""},
			},
		},
		{
			name: "GET /pages/{public}",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				return f.call(t, http.MethodGet, "/pages/"+f.pageInPublic, nil, r)
			},
			// A page inside a PUBLIC space is readable by any signed-in user,
			// the same rule as the space itself (specs/api.md §1.6 lists no
			// narrower rule for pages).
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusOK, ""},
				"editor":     {http.StatusOK, ""},
				"viewer":     {http.StatusOK, ""},
				"non-member": {http.StatusOK, ""},
				"admin":      {http.StatusOK, ""},
			},
		},
		{
			name: "PUT /pages/{private}",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				etag := f.freshEtag(t, f.pageInPrivate)
				body := map[string]any{"title": "Renamed", "contentMd": "new body"}

				return f.callIfMatch(t, http.MethodPut, "/pages/"+f.pageInPrivate, body, r, etag)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusOK, ""},
				"editor":     {http.StatusOK, ""},
				"viewer":     {http.StatusForbidden, "FORBIDDEN"},
				"non-member": {http.StatusNotFound, "NOT_FOUND"},
				"admin":      {http.StatusOK, ""},
			},
		},
		{
			name: "PATCH /pages/{private}/properties",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				etag := f.freshEtag(t, f.pageInPrivate)
				body := map[string]any{"set": map[string]string{"status": "done"}}

				return f.callIfMatch(t, http.MethodPatch,
					"/pages/"+f.pageInPrivate+"/properties", body, r, etag)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusOK, ""},
				"editor":     {http.StatusOK, ""},
				"viewer":     {http.StatusForbidden, "FORBIDDEN"},
				"non-member": {http.StatusNotFound, "NOT_FOUND"},
				"admin":      {http.StatusOK, ""},
			},
		},
		{
			name: "GET /pages/{private}/raw",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				return f.call(t, http.MethodGet, "/pages/"+f.pageInPrivate+"/raw", nil, r)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusOK, ""},
				"editor":     {http.StatusOK, ""},
				"viewer":     {http.StatusOK, ""},
				"non-member": {http.StatusNotFound, "NOT_FOUND"},
				"admin":      {http.StatusOK, ""},
			},
		},
		{
			name: "PUT /pages/{private}/raw",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				etag := f.freshEtag(t, f.pageInPrivate)

				return f.callIfMatch(t, http.MethodPut, "/pages/"+f.pageInPrivate+"/raw",
					"---\nstatus: done\n---\nbody", r, etag)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusOK, ""},
				"editor":     {http.StatusOK, ""},
				"viewer":     {http.StatusForbidden, "FORBIDDEN"},
				"non-member": {http.StatusNotFound, "NOT_FOUND"},
				"admin":      {http.StatusOK, ""},
			},
		},
		{
			name: "POST /pages",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				body := map[string]any{
					"spaceId": f.privateSpace, "title": "New", "contentMd": "body",
				}

				return f.call(t, http.MethodPost, "/pages", body, r)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusCreated, ""},
				"editor":     {http.StatusCreated, ""},
				"viewer":     {http.StatusForbidden, "FORBIDDEN"},
				"non-member": {http.StatusNotFound, "NOT_FOUND"},
				"admin":      {http.StatusCreated, ""},
			},
		},
		{
			name: "DELETE /pages/{private}",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				// Re-seed so each role deletes a live page.
				page := f.freshPage(t, f.privateSpace, "Doomed")

				return f.call(t, http.MethodDelete, "/pages/"+page, nil, r)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusNoContent, ""},
				"editor":     {http.StatusNoContent, ""},
				"viewer":     {http.StatusForbidden, "FORBIDDEN"},
				"non-member": {http.StatusNotFound, "NOT_FOUND"},
				"admin":      {http.StatusNoContent, ""},
			},
		},
		{
			name: "POST /pages/{private}/move",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				page := f.freshPage(t, f.privateSpace, "Relocate")

				return f.call(t, http.MethodPost, "/pages/"+page+"/move",
					map[string]any{"parentId": nil}, r)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusOK, ""},
				"editor":     {http.StatusOK, ""},
				"viewer":     {http.StatusForbidden, "FORBIDDEN"},
				"non-member": {http.StatusNotFound, "NOT_FOUND"},
				"admin":      {http.StatusOK, ""},
			},
		},
		{
			name: "POST /files",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				resp, body := upload(t, f.h, r.jar, "note.txt", "text/plain",
					[]byte("hello"), f.pageInPrivate)

				return expectOf(t, resp, body)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusCreated, ""},
				"editor":     {http.StatusCreated, ""},
				"viewer":     {http.StatusForbidden, "FORBIDDEN"},
				"non-member": {http.StatusNotFound, "NOT_FOUND"},
				"admin":      {http.StatusCreated, ""},
			},
		},
		{
			name: "GET /files/{file}/note.txt",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				_, body := upload(t, f.h, f.owner.jar, "note.txt",
					"text/plain", []byte("hello"), f.pageInPrivate)
				fileID := jsonField(t, body, "id")

				return f.call(t, http.MethodGet, "/files/"+fileID+"/note.txt", nil, r)
			},
			want: map[string]expect{
				"anonymous": {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":     {http.StatusOK, ""},
				"editor":    {http.StatusOK, ""},
				"viewer":    {http.StatusOK, ""},
				// The page is in a PRIVATE space, so its attachment is
				// not readable by an outsider (specs/api.md §1.6).
				"non-member": {http.StatusNotFound, "NOT_FOUND"},
				"admin":      {http.StatusOK, ""},
			},
		},
	})
}

// TestMeRoleMatrix covers the caller's own account endpoints, which the
// spec gates on [auth] rather than on any space role.
func TestMeRoleMatrix(t *testing.T) {
	f := newMatrixFixture(t)

	runMatrix(t, f, []matrixRow{
		{
			name: "GET /me",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				return f.call(t, http.MethodGet, "/me", nil, r)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusOK, ""},
				"editor":     {http.StatusOK, ""},
				"viewer":     {http.StatusOK, ""},
				"non-member": {http.StatusOK, ""},
				"admin":      {http.StatusOK, ""},
			},
		},
		{
			name: "PATCH /me",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				return f.call(t, http.MethodPatch, "/me",
					map[string]any{"displayName": "Renamed"}, r)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusOK, ""},
				"editor":     {http.StatusOK, ""},
				"viewer":     {http.StatusOK, ""},
				"non-member": {http.StatusOK, ""},
				"admin":      {http.StatusOK, ""},
			},
		},
		{
			name: "POST /me/password",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				return f.call(t, http.MethodPost, "/me/password", map[string]any{
					"currentPassword": "correct horse battery",
					"newPassword":     "correct pony battery",
				}, r)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusNoContent, ""},
				"editor":     {http.StatusNoContent, ""},
				"viewer":     {http.StatusNoContent, ""},
				"non-member": {http.StatusNoContent, ""},
				// The setup account's password comes from setupBody.
				"admin": {http.StatusNoContent, ""},
			},
		},
	})
}

// TestSpaceRoleMatrix covers the space endpoints, including the owner-only
// PATCH and DELETE rows.
func TestSpaceRoleMatrix(t *testing.T) {
	f := newMatrixFixture(t)

	runMatrix(t, f, []matrixRow{
		{
			name: "GET /spaces/{private}",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				return f.call(t, http.MethodGet, "/spaces/"+f.privateSpace, nil, r)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusOK, ""},
				"editor":     {http.StatusOK, ""},
				"viewer":     {http.StatusOK, ""},
				"non-member": {http.StatusNotFound, "NOT_FOUND"},
				"admin":      {http.StatusOK, ""},
			},
		},
		{
			name: "GET /spaces/{public}",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				return f.call(t, http.MethodGet, "/spaces/"+f.publicSpace, nil, r)
			},
			want: map[string]expect{
				// Any signed-in user may read a PUBLIC space.
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusOK, ""},
				"editor":     {http.StatusOK, ""},
				"viewer":     {http.StatusOK, ""},
				"non-member": {http.StatusOK, ""},
				"admin":      {http.StatusOK, ""},
			},
		},
		{
			name: "PATCH /spaces/{private}",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				return f.call(t, http.MethodPatch, "/spaces/"+f.privateSpace,
					map[string]any{"name": "Renamed"}, r)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusOK, ""},
				"editor":     {http.StatusForbidden, "FORBIDDEN"},
				"viewer":     {http.StatusForbidden, "FORBIDDEN"},
				"non-member": {http.StatusNotFound, "NOT_FOUND"},
				"admin":      {http.StatusOK, ""},
			},
		},
		{
			name: "DELETE /spaces/{private}",
			run: func(t *testing.T, f *matrixFixture, r matrixRole) expect {
				// Re-seed so each role deletes a live space.
				space := f.newSpace(t, "Doomed "+r.name, "")

				return f.call(t, http.MethodDelete, "/spaces/"+space, nil, r)
			},
			want: map[string]expect{
				"anonymous":  {http.StatusUnauthorized, "UNAUTHENTICATED"},
				"owner":      {http.StatusNoContent, ""},
				"editor":     {http.StatusForbidden, "FORBIDDEN"},
				"viewer":     {http.StatusForbidden, "FORBIDDEN"},
				"non-member": {http.StatusNotFound, "NOT_FOUND"},
				"admin":      {http.StatusNoContent, ""},
			},
		},
	})
}
