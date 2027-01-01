//go:build integration

package authz_test

// The matrix table: one row per registered route, in openapi.yaml order.
// Row names are "<METHOD> <path template>" exactly as chi registers them,
// which TestEndpointAuthzMatrixCoverage checks against the live router.
// Expectations follow specs/api.md §1.6: inaccessible resources are 404,
// visible-but-not-changeable is 403, and unauthenticated callers get 401.

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

func matrixRows(f *matrixFixture) []matrixRow {
	space := "/spaces/" + f.spaceID
	page := "/pages/" + f.pageID

	return []matrixRow{
		// --- setup and the public auth endpoints (specs/api.md §2.1, §2.2) ---
		{
			name: "GET /setup",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, "/setup", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: all(_200),
		},
		{
			// Setup already ran in the fixture: every caller gets 409.
			name: "POST /setup",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodPost, "/setup", setupBody, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: all(_409Setup),
		},
		{
			// Public, and rate limited: the six callers spend this
			// endpoint's per-IP burst, so 401 while the bucket has room
			// and 429 after.
			name: "POST /auth/login",
			alts: []expect{_429},
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodPost, "/auth/login", map[string]any{
					"login": "nobody", "password": "wrong password",
				}, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: all(expect{http.StatusUnauthorized, "UNAUTHENTICATED"}),
		},
		{
			name: "GET /auth/signup-info",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, "/auth/signup-info", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: all(_200),
		},
		{
			// The default mode is INVITE_ONLY: no invite, no signup — but
			// the six callers spend this endpoint's per-IP burst, so 429
			// is acceptable too.
			name: "POST /auth/signup",
			alts: []expect{_429},
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodPost, "/auth/signup", map[string]any{
					"email":       "nobody@example.com",
					"username":    "nobody",
					"displayName": "Nobody",
					"password":    "correct horse battery",
				}, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: all(_403),
		},
		{
			// Logout burns the session it was given, so signed-in cells use
			// a throwaway one and the role's own session survives; the
			// anonymous cell keeps its empty jar.
			name: "POST /auth/logout",
			run: func(f *matrixFixture, r role) expect {
				j := r.jar
				if len(j.Cookies(nil)) > 0 {
					j = f.throwaway(r)
				}
				resp, body := f.s.do(f.t, http.MethodPost, "/auth/logout", nil, j, "")
				return expectOf(f.t, resp, body)
			},
			want: authed(_204),
		},

		// --- the caller's own account (specs/api.md §1.4) ---
		{
			name: "GET /me",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, "/me", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: authed(_200),
		},
		{
			name: "PATCH /me",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodPatch, "/me",
					map[string]any{"displayName": "Renamed"}, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: authed(_200),
		},
		{
			// Password change is rate limited like login (API§1.5), in
			// its own buckets; the six callers still spend this
			// endpoint's per-IP burst, so 429 is acceptable here too.
			name: "POST /me/password",
			alts: []expect{_429},
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodPost, "/me/password", map[string]any{
					"currentPassword": "correct horse battery",
					"newPassword":     "correct pony battery",
				}, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: authed(_204),
		},

		// --- spaces (specs/api.md §2.3) ---
		{
			name: "GET /spaces",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, "/spaces", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: authed(_200),
		},
		{
			name: "POST /spaces",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodPost, "/spaces",
					map[string]any{"name": "S-" + r.name}, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: authed(_201),
		},
		{
			name: "GET /spaces/{spaceId}",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, space, nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _200, "viewer": _200,
				"non-member": _404, "admin": _200,
			},
		},
		{
			name: "PATCH /spaces/{spaceId}",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodPatch, space,
					map[string]any{"name": "Renamed"}, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _403, "viewer": _403,
				"non-member": _404, "admin": _200,
			},
		},
		{
			name: "DELETE /spaces/{spaceId}",
			run: func(f *matrixFixture, r role) expect {
				// Each cell deletes a space of its own, with editor and
				// viewer in it: they may see it but not delete it.
				resp, body := f.s.do(f.t, http.MethodPost, "/spaces",
					map[string]any{"name": "Doomed " + r.name}, f.roles["owner"].jar, "")
				if resp.StatusCode != http.StatusCreated {
					f.t.Fatalf("seed space: %d %s", resp.StatusCode, body)
				}
				id := jsonField(f.t, body, "id")
				for _, name := range []string{"editor", "viewer"} {
					f.addMember(id, f.roles[name].id, spaceRoleOf(name))
				}
				resp, body = f.s.do(f.t, http.MethodDelete, "/spaces/"+id, nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _204, "editor": _403, "viewer": _403,
				"non-member": _404, "admin": _204,
			},
		},

		// --- membership (specs/api.md §2.3, M4-T02) ---
		{
			name: "GET /spaces/{spaceId}/members",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, space+"/members", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _200, "viewer": _200,
				"non-member": _404, "admin": _200,
			},
		},
		{
			name: "GET /spaces/{spaceId}/member-candidates",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, space+"/member-candidates", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _403, "viewer": _403,
				"non-member": _404, "admin": _200,
			},
		},
		{
			name: "PUT /spaces/{spaceId}/members/{userId}",
			run: func(f *matrixFixture, r role) expect {
				target := f.roles["target"].id
				resp, body := f.s.do(f.t, http.MethodPut, space+"/members/"+target,
					map[string]any{"role": "VIEWER"}, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _403, "viewer": _403,
				"non-member": _404, "admin": _200,
			},
		},
		{
			name: "DELETE /spaces/{spaceId}/members/{userId}",
			run: func(f *matrixFixture, r role) expect {
				// Each cell removes a doomed member of its own.
				id := f.createUser("doomed-" + r.name)
				f.addMember(f.spaceID, id, ref.SpaceRoleEditor)
				resp, body := f.s.do(f.t, http.MethodDelete, space+"/members/"+id, nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _204, "editor": _403, "viewer": _403,
				"non-member": _404, "admin": _204,
			},
		},

		// --- pages (specs/api.md §2.4) ---
		{
			name: "POST /pages",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodPost, "/pages", map[string]any{
					"spaceId": f.spaceID, "title": "New", "contentMd": "body",
				}, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _201, "editor": _201, "viewer": _403,
				"non-member": _404, "admin": _201,
			},
		},
		{
			name: "GET /pages/{pageId}",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, page, nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _200, "viewer": _200,
				"non-member": _404, "admin": _200,
			},
		},
		{
			name: "PUT /pages/{pageId}",
			run: func(f *matrixFixture, r role) expect {
				etag := f.etag(f.pageID)
				resp, body := f.s.do(f.t, http.MethodPut, page, map[string]any{
					"title": "Renamed", "contentMd": "new body",
				}, r.jar, etag)
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _200, "viewer": _403,
				"non-member": _404, "admin": _200,
			},
		},
		{
			name: "DELETE /pages/{pageId}",
			run: func(f *matrixFixture, r role) expect {
				id := f.createPage(f.roles["owner"].jar, "Doomed "+r.name, "body")
				resp, body := f.s.do(f.t, http.MethodDelete, "/pages/"+id, nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _204, "editor": _204, "viewer": _403,
				"non-member": _404, "admin": _204,
			},
		},
		{
			name: "GET /pages/{pageId}/raw",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, page+"/raw", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _200, "viewer": _200,
				"non-member": _404, "admin": _200,
			},
		},
		{
			name: "PUT /pages/{pageId}/raw",
			run: func(f *matrixFixture, r role) expect {
				etag := f.etag(f.pageID)
				resp, body := f.s.doText(f.t, http.MethodPut, page+"/raw",
					"text/markdown; charset=utf-8", "---\nstatus: done\n---\nbody", r.jar, etag)
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _200, "viewer": _403,
				"non-member": _404, "admin": _200,
			},
		},
		{
			name: "PATCH /pages/{pageId}/properties",
			run: func(f *matrixFixture, r role) expect {
				etag := f.etag(f.pageID)
				resp, body := f.s.do(f.t, http.MethodPatch, page+"/properties",
					map[string]any{"set": map[string]string{"status": "done"}}, r.jar, etag)
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _200, "viewer": _403,
				"non-member": _404, "admin": _200,
			},
		},
		{
			name: "GET /pages/{pageId}/backlinks",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, page+"/backlinks", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _200, "viewer": _200,
				"non-member": _404, "admin": _200,
			},
		},
		{
			name: "POST /pages/{pageId}/presence",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodPost, page+"/presence",
					map[string]any{"editing": true}, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _200, "viewer": _200,
				"non-member": _404, "admin": _200,
			},
		},
		{
			name: "POST /pages/{pageId}/duplicate",
			run: func(f *matrixFixture, r role) expect {
				id := f.createPage(f.roles["owner"].jar, "Copy source "+r.name, "body")
				resp, body := f.s.do(f.t, http.MethodPost, "/pages/"+id+"/duplicate", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _201, "editor": _201, "viewer": _403,
				"non-member": _404, "admin": _201,
			},
		},
		{
			name: "POST /pages/{pageId}/move",
			run: func(f *matrixFixture, r role) expect {
				id := f.createPage(f.roles["owner"].jar, "Relocate "+r.name, "body")
				resp, body := f.s.do(f.t, http.MethodPost, "/pages/"+id+"/move",
					map[string]any{"parentId": nil}, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _200, "viewer": _403,
				"non-member": _404, "admin": _200,
			},
		},

		// --- revisions (specs/api.md §2.4) ---
		{
			name: "GET /pages/{pageId}/revisions",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, "/pages/"+f.revPage+"/revisions", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _200, "viewer": _200,
				"non-member": _404, "admin": _200,
			},
		},
		{
			name: "GET /pages/{pageId}/revisions/{revisionId}",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet,
					"/pages/"+f.revPage+"/revisions/"+f.revID, nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _200, "viewer": _200,
				"non-member": _404, "admin": _200,
			},
		},
		{
			name: "POST /pages/{pageId}/revisions/{revisionId}/restore",
			run: func(f *matrixFixture, r role) expect {
				etag := f.etag(f.revPage)
				resp, body := f.s.do(f.t, http.MethodPost,
					"/pages/"+f.revPage+"/revisions/"+f.revID+"/restore", nil, r.jar, etag)
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _200, "viewer": _403,
				"non-member": _404, "admin": _200,
			},
		},

		// --- the bin (specs/api.md §2.4): restore and purge are owner-only ---
		{
			name: "GET /trash",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, "/trash?spaceId="+f.spaceID, nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: authed(_200),
		},
		{
			name: "POST /trash/{pageId}/restore",
			run: func(f *matrixFixture, r role) expect {
				id := f.trashedPage("In bin " + r.name)
				resp, body := f.s.do(f.t, http.MethodPost, "/trash/"+id+"/restore", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _200, "viewer": _403,
				"non-member": _404, "admin": _200,
			},
		},
		{
			name: "DELETE /trash/{pageId}",
			run: func(f *matrixFixture, r role) expect {
				id := f.trashedPage("Doomed " + r.name)
				resp, body := f.s.do(f.t, http.MethodDelete, "/trash/"+id, nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _204, "editor": _403, "viewer": _403,
				"non-member": _404, "admin": _204,
			},
		},

		// --- settings, users and invites: admin-only (specs/api.md §2.7, §2.8) ---
		{
			name: "GET /settings",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, "/settings", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _403, "editor": _403, "viewer": _403,
				"non-member": _403, "admin": _200,
			},
		},
		{
			name: "PATCH /settings",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodPatch, "/settings",
					map[string]any{"workspace.name": "Homelab"}, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _403, "editor": _403, "viewer": _403,
				"non-member": _403, "admin": _200,
			},
		},
		{
			name: "GET /users",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, "/users", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _403, "editor": _403, "viewer": _403,
				"non-member": _403, "admin": _200,
			},
		},
		{
			name: "PATCH /users/{userId}",
			run: func(f *matrixFixture, r role) expect {
				target := f.roles["viewer"].id
				resp, body := f.s.do(f.t, http.MethodPatch, "/users/"+target,
					map[string]any{"displayName": "Renamed"}, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _403, "editor": _403, "viewer": _403,
				"non-member": _403, "admin": _200,
			},
		},
		{
			// The reset revokes the target's sessions, so it aims at a
			// dedicated user rather than at any matrix role.
			name: "POST /users/{userId}/password-reset",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodPost,
					"/users/"+f.victimID+"/password-reset", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _403, "editor": _403, "viewer": _403,
				"non-member": _403, "admin": _200,
			},
		},
		{
			name: "GET /invites",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, "/invites", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _403, "editor": _403, "viewer": _403,
				"non-member": _403, "admin": _200,
			},
		},
		{
			name: "POST /invites",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodPost, "/invites",
					map[string]any{"role": "MEMBER"}, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _403, "editor": _403, "viewer": _403,
				"non-member": _403, "admin": _201,
			},
		},
		{
			name: "DELETE /invites/{inviteId}",
			run: func(f *matrixFixture, r role) expect {
				id := f.newInvite()
				resp, body := f.s.do(f.t, http.MethodDelete, "/invites/"+id, nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _403, "editor": _403, "viewer": _403,
				"non-member": _403, "admin": _204,
			},
		},

		// --- shares (specs/api.md §2.8, M4-T03): publish rights follow the
		// page's edit rights — readers get 403, the invisible get 404 ---
		{
			name: "GET /shares",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, "/shares?pageId="+f.pageID, nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _200, "viewer": _403,
				"non-member": _404, "admin": _200,
			},
		},
		{
			// Every cell publishes a page of its own: a page has at most
			// one live share (DB§6.1).
			name: "POST /shares",
			run: func(f *matrixFixture, r role) expect {
				id := f.createPage(f.roles["owner"].jar, "Publish "+r.name, "body")
				resp, body := f.s.do(f.t, http.MethodPost, "/shares",
					map[string]any{"pageId": id}, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _201, "editor": _201, "viewer": _403,
				"non-member": _404, "admin": _201,
			},
		},
		{
			name: "PATCH /shares/{shareId}",
			run: func(f *matrixFixture, r role) expect {
				shareID := f.publishPage("Update " + r.name)
				resp, body := f.s.do(f.t, http.MethodPatch, "/shares/"+shareID,
					map[string]any{"password": "correct pony battery"}, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _200, "viewer": _403,
				"non-member": _404, "admin": _200,
			},
		},
		{
			name: "DELETE /shares/{shareId}",
			run: func(f *matrixFixture, r role) expect {
				shareID := f.publishPage("Unpublish " + r.name)
				resp, body := f.s.do(f.t, http.MethodDelete, "/shares/"+shareID, nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _204, "editor": _204, "viewer": _403,
				"non-member": _404, "admin": _204,
			},
		},

		// --- tags, favorites, recents, search, suggest: caller-scoped or
		// read-only for any signed-in user (specs/api.md §2.6) ---
		{
			name: "GET /tags",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, "/tags", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: authed(_200),
		},
		{
			name: "GET /tags/{name}/pages",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, "/tags/no-such-tag/pages", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: authed(_200),
		},
		// The tag-change endpoints are admin-only (API§2.6); an admin who
		// passes the gate on an unknown tag gets the 404, never a 403.
		{
			name: "POST /tags/rename",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodPost, "/tags/rename",
					map[string]any{"name": "no-such-tag", "to": "renamed"}, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _403, "editor": _403, "viewer": _403,
				"non-member": _403, "admin": _404,
			},
		},
		{
			name: "POST /tags/merge",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodPost, "/tags/merge",
					map[string]any{"name": "no-such-tag", "into": "renamed"}, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _403, "editor": _403, "viewer": _403,
				"non-member": _403, "admin": _404,
			},
		},
		{
			name: "POST /tags/delete",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodPost, "/tags/delete",
					map[string]any{"name": "no-such-tag"}, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _403, "editor": _403, "viewer": _403,
				"non-member": _403, "admin": _404,
			},
		},
		{
			name: "GET /me/favorites",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, "/me/favorites", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: authed(_200),
		},
		{
			// Favoriting a page the caller cannot read is a 404.
			name: "PUT /me/favorites/{pageId}",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodPut, "/me/favorites/"+f.pageID, nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _204, "editor": _204, "viewer": _204,
				"non-member": _404, "admin": _204,
			},
		},
		{
			// Un-favoriting never leaks: it succeeds even for pages the
			// caller cannot read.
			name: "DELETE /me/favorites/{pageId}",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodDelete, "/me/favorites/"+f.pageID, nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: authed(_204),
		},
		{
			name: "GET /spaces/{spaceId}/tree",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, space+"/tree", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _200, "viewer": _200,
				"non-member": _404, "admin": _200,
			},
		},
		{
			// Same viewer check as the tree endpoint (api.md §2.3).
			name: "GET /spaces/{spaceId}/recent",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, space+"/recent", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _200, "viewer": _200,
				"non-member": _404, "admin": _200,
			},
		},
		{
			name: "GET /me/recent",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, "/me/recent", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: authed(_200),
		},
		{
			name: "GET /search",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, "/search?q=doc", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: authed(_200),
		},
		{
			name: "GET /pages/suggest",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, "/pages/suggest?q=doc", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: authed(_200),
		},

		// --- attachments (specs/api.md §2.5) ---
		{
			name: "POST /files",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.upload(f.t, r.jar, f.pageID)
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _201, "editor": _201, "viewer": _403,
				"non-member": _404, "admin": _201,
			},
		},
		{
			name: "GET /files/{fileId}/{filename}",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, "/files/"+f.fileID+"/note.txt", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _200, "viewer": _200,
				"non-member": _404, "admin": _200,
			},
		},

		{
			name: "POST /imports",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.uploadTo(f.t, r.jar, "/imports", "backup.zip", "zip", map[string]string{
					"source":  "THICKET",
					"spaceId": f.spaceID,
				})
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _202, "editor": _202, "viewer": _404,
				"non-member": _404, "admin": _202,
			},
		},

		// --- collections (specs/api.md §2.9) ---
		{
			// Conversion needs a fresh page per role: converting f.pageID
			// once would leave it a collection for the next caller.
			name: "POST /pages/{pageId}/collection",
			run: func(f *matrixFixture, r role) expect {
				id := f.createPage(f.roles["owner"].jar, "Convert "+r.name, "body")
				resp, body := f.s.do(f.t, http.MethodPost, "/pages/"+id+"/collection", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _200, "viewer": _403,
				"non-member": _404, "admin": _200,
			},
		},
		{
			name: "DELETE /pages/{pageId}/collection",
			run: func(f *matrixFixture, r role) expect {
				id := f.newCollection(r.name)
				resp, body := f.s.do(f.t, http.MethodDelete, "/pages/"+id+"/collection", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _204, "editor": _204, "viewer": _403,
				"non-member": _404, "admin": _204,
			},
		},
		{
			name: "GET /collections/{pageId}/schema",
			run: func(f *matrixFixture, r role) expect {
				id := f.newCollection("Schema " + r.name)
				resp, body := f.s.do(f.t, http.MethodGet, "/collections/"+id+"/schema", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _200, "viewer": _200,
				"non-member": _404, "admin": _200,
			},
		},
		{
			name: "PUT /collections/{pageId}/schema",
			run: func(f *matrixFixture, r role) expect {
				id := f.newCollection("PutSchema " + r.name)
				resp, body := f.s.do(f.t, http.MethodPut, "/collections/"+id+"/schema",
					map[string]any{"schema": map[string]any{"properties": []any{
						map[string]any{"key": "due", "name": "Due", "type": "DATE"},
					}}}, r.jar, `"1"`)
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _200, "viewer": _403,
				"non-member": _404, "admin": _200,
			},
		},
		{
			name: "POST /collections/{pageId}/rows",
			run: func(f *matrixFixture, r role) expect {
				id := f.newCollection("Row " + r.name)
				resp, body := f.s.do(f.t, http.MethodPost, "/collections/"+id+"/rows",
					map[string]any{"title": "New"}, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _201, "editor": _201, "viewer": _403,
				"non-member": _404, "admin": _201,
			},
		},
		{
			name: "POST /collections/{pageId}/query",
			run: func(f *matrixFixture, r role) expect {
				id := f.newCollection("Query " + r.name)
				resp, body := f.s.do(f.t, http.MethodPost, "/collections/"+id+"/query",
					map[string]any{}, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _200, "viewer": _200,
				"non-member": _404, "admin": _200,
			},
		},
		{
			name: "POST /collections/{pageId}/groups",
			run: func(f *matrixFixture, r role) expect {
				id := f.newCollection("Groups " + r.name)
				resp, body := f.s.do(f.t, http.MethodPost, "/collections/"+id+"/groups",
					map[string]any{"definition": map[string]any{"groupBy": "nope"}}, r.jar, "")
				// A grouped-view definition or a 400: either way the
				// authorization decision has been made.
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _400, "editor": _400, "viewer": _400,
				"non-member": _404, "admin": _400,
			},
		},
		{
			name: "GET /collections/{pageId}/views",
			run: func(f *matrixFixture, r role) expect {
				id := f.newCollection("ListViews " + r.name)
				resp, body := f.s.do(f.t, http.MethodGet, "/collections/"+id+"/views", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _200, "viewer": _200,
				"non-member": _404, "admin": _200,
			},
		},
		{
			name: "POST /collections/{pageId}/views",
			run: func(f *matrixFixture, r role) expect {
				id := f.newCollection("CreateView " + r.name)
				resp, body := f.s.do(f.t, http.MethodPost, "/collections/"+id+"/views",
					map[string]any{"name": "Second", "type": "TABLE"}, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _201, "editor": _201, "viewer": _403,
				"non-member": _404, "admin": _201,
			},
		},
		{
			name: "PUT /views/{viewId}",
			run: func(f *matrixFixture, r role) expect {
				id := f.newCollection("PutView " + r.name)
				viewID := f.firstViewID(id)
				resp, body := f.s.do(f.t, http.MethodPut, "/views/"+viewID,
					map[string]any{"name": "Renamed"}, r.jar, `"1"`)
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _200, "viewer": _403,
				"non-member": _404, "admin": _200,
			},
		},
		{
			// The owner adds a second view first so the role's delete
			// targets a view that is not the collection's last one.
			name: "DELETE /views/{viewId}",
			run: func(f *matrixFixture, r role) expect {
				id := f.newCollection("DelView " + r.name)
				resp, _ := f.s.do(f.t, http.MethodPost, "/collections/"+id+"/views",
					map[string]any{"name": "Second", "type": "TABLE"}, f.roles["owner"].jar, "")
				if resp.StatusCode != http.StatusCreated {
					f.t.Fatalf("setup second view: status %d", resp.StatusCode)
				}
				viewID := f.firstViewID(id)
				resp, body := f.s.do(f.t, http.MethodDelete, "/views/"+viewID, nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _204, "editor": _204, "viewer": _403,
				"non-member": _404, "admin": _204,
			},
		},
		{
			// The export is a read: any viewer of the collection gets it.
			name: "GET /views/{viewId}/export.csv",
			run: func(f *matrixFixture, r role) expect {
				id := f.newCollection("ExportCSV " + r.name)
				viewID := f.firstViewID(id)
				resp, body := f.s.do(f.t, http.MethodGet, "/views/"+viewID+"/export.csv",
					nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _200, "viewer": _200,
				"non-member": _404, "admin": _200,
			},
		},
		{
			// The import preview is an editor action (COL§7).
			name: "POST /collections/{pageId}/import-csv/preview",
			run: func(f *matrixFixture, r role) expect {
				id := f.newCollection("ImportPreview " + r.name)
				resp, body := f.s.uploadTo(f.t, r.jar, "/collections/"+id+"/import-csv/preview",
					"rows.csv", "Title,Status\nAlpha,Todo\n", nil)
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _200, "viewer": _403,
				"non-member": _404, "admin": _200,
			},
		},
		{
			// The import endpoint enqueues its job for editors (COL§7).
			name: "POST /collections/{pageId}/import-csv",
			run: func(f *matrixFixture, r role) expect {
				id := f.newCollection("ImportCSV " + r.name)
				resp, body := f.s.uploadTo(f.t, r.jar, "/collections/"+id+"/import-csv",
					"rows.csv", "Title,Status\nAlpha,Todo\n",
					map[string]string{"updateMatching": "true"})
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _202, "editor": _202, "viewer": _403,
				"non-member": _404, "admin": _202,
			},
		},

		// --- jobs (specs/api.md §2.10) ---
		{
			// The job belongs to the space owner: only they and an admin
			// see it, everyone else gets 404.
			name: "GET /jobs/{jobId}",
			run: func(f *matrixFixture, r role) expect {
				row, err := db.New(f.s.pool).EnqueueJobBy(f.ctx, db.EnqueueJobByParams{
					JobKindKey: ref.JobKindSearchIndex,
					Payload:    []byte("{}"),
					RunAt:      pgtype.Timestamptz{Time: time.Now(), Valid: true},
					CreatedBy:  pgutil.UUID(uuid.MustParse(f.roles["owner"].id)),
				})
				if err != nil {
					f.t.Fatalf("enqueue job: %v", err)
				}
				resp, body := f.s.do(f.t, http.MethodGet,
					"/jobs/"+uuid.UUID(row.ID.Bytes).String(), nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _404, "viewer": _404,
				"non-member": _404, "admin": _200,
			},
		},
		{
			// Every signed-in role may see the format list (specs/api.md §2.10).
			name: "GET /exports/formats",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, "/exports/formats", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: authed(_200),
		},
		{
			// [viewer] of the scope: the private space's members and the
			// admin enqueue; the non-member cannot even see it (404).
			name: "POST /exports",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodPost, "/exports", map[string]any{
					"scope": "SPACE", "spaceId": f.spaceID, "format": "MARKDOWN_ZIP",
				}, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _202, "editor": _202, "viewer": _202,
				"non-member": _404, "admin": _202,
			},
		},
		{
			// Creator or admin only, like GET /jobs/{jobId}: the seeded job
			// belongs to the owner.
			name: "GET /exports/{jobId}/download",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet,
					"/exports/"+f.exportJob+"/download", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _200, "editor": _404, "viewer": _404,
				"non-member": _404, "admin": _200,
			},
		},

		// --- backups (specs/api.md §2.11) ---
		// Every backups endpoint is admin-only: other signed-in roles get
		// 403, anonymous 401. The 200/202/204/404/400 outcomes of the
		// happy paths are pinned by the api package's integration tests.
		{
			name: "GET /backups",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, "/backups", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _403, "editor": _403, "viewer": _403,
				"non-member": _403, "admin": _200,
			},
		},
		{
			name: "POST /backups",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodPost, "/backups", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _403, "editor": _403, "viewer": _403,
				"non-member": _403, "admin": _202,
			},
		},
		{
			// The name names no file, so an admin gets 404; others never
			// get that far (403).
			name: "GET /backups/{name}/download",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet,
					"/backups/thicket-backup-20260101-000000-manual.zip/download", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _403, "editor": _403, "viewer": _403,
				"non-member": _403, "admin": _404,
			},
		},
		{
			name: "DELETE /backups/{name}",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodDelete,
					"/backups/thicket-backup-20260101-000000-manual.zip", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _403, "editor": _403, "viewer": _403,
				"non-member": _403, "admin": _404,
			},
		},
		{
			// The content is not a backup archive: the admin upload is
			// refused with 400 after the authz gate passed.
			name: "POST /backups/upload",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.uploadTo(f.t, r.jar, "/backups/upload", "junk.zip", "not a zip", nil)
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _403, "editor": _403, "viewer": _403,
				"non-member": _403, "admin": _400,
			},
		},
		{
			// The name names no file, so an admin gets 404; others never
			// get that far (403). The happy path is pinned by the api
			// package's restore tests.
			name: "POST /backups/{name}/restore",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodPost,
					"/backups/thicket-backup-20260101-000000-manual.zip/restore",
					map[string]string{"confirm": "RESTORE"}, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _403, "editor": _403, "viewer": _403,
				"non-member": _403, "admin": _404,
			},
		},

		// --- maintenance (specs/api.md §2.11) ---
		{
			// The maintenance flag is public: anyone, including before a
			// session exists, may watch a restore.
			name: "GET /maintenance",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, "/maintenance", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _200, "owner": _200, "editor": _200, "viewer": _200,
				"non-member": _200, "admin": _200,
			},
		},

		// --- system (specs/api.md §2.11) ---
		// Every system endpoint is admin-only: other signed-in roles get
		// 403, anonymous 401. The payloads are pinned by the api package's
		// integration tests.
		{
			name: "GET /system/status",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, "/system/status", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _403, "editor": _403, "viewer": _403,
				"non-member": _403, "admin": _200,
			},
		},
		{
			name: "GET /system/jobs",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, "/system/jobs", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _403, "editor": _403, "viewer": _403,
				"non-member": _403, "admin": _200,
			},
		},
		{
			name: "GET /system/update",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, "/system/update", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _403, "editor": _403, "viewer": _403,
				"non-member": _403, "admin": _200,
			},
		},
		{
			name: "GET /system/logs",
			run: func(f *matrixFixture, r role) expect {
				resp, body := f.s.do(f.t, http.MethodGet, "/system/logs", nil, r.jar, "")
				return expectOf(f.t, resp, body)
			},
			want: map[string]expect{
				"anonymous": _401, "owner": _403, "editor": _403, "viewer": _403,
				"non-member": _403, "admin": _200,
			},
		},
	}
}

// newCollection creates a page under the owner and converts it, returning
// the page id: the shared setup for the collection routes, so every role
// acts on its own fresh collection.
func (f *matrixFixture) newCollection(title string) string {
	id := f.createPage(f.roles["owner"].jar, title, "body")
	resp, _ := f.s.do(f.t, http.MethodPost, "/pages/"+id+"/collection", nil, f.roles["owner"].jar, "")
	if resp.StatusCode != http.StatusOK {
		f.t.Fatalf("setup collection %q: status %d", title, resp.StatusCode)
	}
	return id
}

// firstViewID reads a collection's first view id as the owner, for the view
// routes that act on a view rather than on the collection.
func (f *matrixFixture) firstViewID(collectionID string) string {
	f.t.Helper()
	resp, body := f.s.do(f.t, http.MethodGet,
		"/collections/"+collectionID+"/views", nil, f.roles["owner"].jar, "")
	if resp.StatusCode != http.StatusOK {
		f.t.Fatalf("list views: status %d", resp.StatusCode)
	}
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		f.t.Fatalf("decode view list: %v: %s", err, body)
	}
	items, _ := m["items"].([]any)
	if len(items) == 0 {
		f.t.Fatalf("no views in %s", body)
	}
	row, _ := items[0].(map[string]any)
	id, _ := row["id"].(string)
	if id == "" {
		f.t.Fatalf("no view id in %s", body)
	}
	return id
}
