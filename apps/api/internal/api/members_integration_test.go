//go:build integration

package api_test

// M4-T02: space membership endpoints (specs/api.md §2.3): the member list,
// the owner-only candidate list, role changes and removals with the
// last-owner protection.

import (
	"context"
	"net/http"
	"net/netip"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// membersFixture is the cast for the membership tests: an admin (the setup
// account), an owner of a PRIVATE space, an editor and a viewer in it, one
// active user outside it (carol, a candidate) and one disabled user (dave).
// Everyone is created and signed in directly, so the fixture never spends
// the login rate limiter's budget.
type membersFixture struct {
	h        *harness
	spaceID  string
	owner    *cookieJar
	admin    *cookieJar
	ownerID  string
	editorID string
	viewerID string
	carolID  string
	daveID   string
}

func newMembersFixture(t *testing.T) membersFixture {
	t.Helper()

	h := newFullHarness(t)
	admin := newJar()
	runSetup(t, h, admin)

	f := membersFixture{h: h, admin: admin}
	f.owner = sessionJar(t, f.h, "owner")
	// sessionJar creates each user on first use; touch the others so their
	// ids below resolve.
	sessionJar(t, f.h, "editor")
	sessionJar(t, f.h, "viewer")
	sessionJar(t, f.h, "carol")
	sessionJar(t, f.h, "dave")

	f.ownerID = userIDOf(t, h, "owner")
	f.spaceID = createSpaceReq(t, h, f.owner, map[string]any{"name": "Private"})
	f.editorID = userIDOf(t, h, "editor")
	f.viewerID = userIDOf(t, h, "viewer")
	f.carolID = userIDOf(t, h, "carol")
	f.daveID = userIDOf(t, h, "dave")

	for _, seed := range []struct {
		id   string
		role ref.SpaceRole
	}{
		// The owner created the space and is already its OWNER.
		{f.editorID, ref.SpaceRoleEditor},
		{f.viewerID, ref.SpaceRoleViewer},
	} {
		err := h.q.CreateSpaceMember(context.Background(), db.CreateSpaceMemberParams{
			SpaceID: pgutil.UUID(uuid.MustParse(f.spaceID)),
			UserID:  pgutil.UUID(uuid.MustParse(seed.id)),
			RoleKey: seed.role,
		})
		if err != nil {
			t.Fatalf("seed member %s: %v", seed.id, err)
		}
	}

	// Dave is disabled: he must never appear as a candidate.
	resp, body := h.do(t, http.MethodPatch, "/users/"+f.daveID,
		map[string]any{"disabled": true}, admin)
	statusCode(t, resp, body, http.StatusOK)

	return f
}

// sessionJar creates the user if needed and returns a jar with a fresh
// session cookie, without going through the login endpoint.
func sessionJar(t *testing.T, h *harness, username string) *cookieJar {
	t.Helper()
	var exists bool
	err := h.pool.QueryRow(context.Background(),
		`SELECT EXISTS(SELECT 1 FROM users WHERE username = $1)`, username).Scan(&exists)
	if err != nil {
		t.Fatal(err)
	}
	if !exists {
		hash, err := auth.HashPassword("correct horse battery")
		if err != nil {
			t.Fatal(err)
		}
		_, err = h.q.CreateUser(context.Background(), db.CreateUserParams{
			Email:        username + "@example.com",
			Username:     username,
			DisplayName:  username,
			PasswordHash: pgtype.Text{String: hash, Valid: true},
			RoleKey:      ref.UserRoleMember,
		})
		if err != nil {
			t.Fatalf("create user %s: %v", username, err)
		}
	}

	id := userIDOf(t, h, username)
	token, _, err := h.authSvc.CreateSession(context.Background(),
		uuid.MustParse(id), "test", netip.Addr{})
	if err != nil {
		t.Fatalf("session for %s: %v", username, err)
	}
	jar := newJar()
	jar.SetCookies(nil, []*http.Cookie{auth.SessionCookie(token, false)})
	return jar
}

// memberIDs lists the user ids in a member list response.
func memberIDs(t *testing.T, body []byte) []string {
	t.Helper()
	var m map[string]any
	decodeJSON(t, body, &m)
	items, _ := m["items"].([]any)
	ids := make([]string, 0, len(items))
	for _, item := range items {
		row, _ := item.(map[string]any)
		user, _ := row["user"].(map[string]any)
		s, _ := user["id"].(string)
		ids = append(ids, s)
	}
	return ids
}

func hasID(ids []string, id string) bool {
	for _, got := range ids {
		if got == id {
			return true
		}
	}
	return false
}

// GET /spaces/{id}/members: members with their roles; username for every
// reader of the space (Q-029 #6), never email or last login; 404 for a
// non-member of a PRIVATE space, 401 anon.
func TestSpaceMemberList(t *testing.T) {
	f := newMembersFixture(t)
	path := "/spaces/" + f.spaceID + "/members"

	resp, body := f.h.do(t, http.MethodGet, path, nil, f.owner)
	statusCode(t, resp, body, http.StatusOK)
	ids := memberIDs(t, body)
	for _, want := range []string{f.editorID, f.viewerID} {
		if !hasID(ids, want) {
			t.Errorf("members missing %s: %s", want, body)
		}
	}
	if hasID(ids, f.carolID) {
		t.Errorf("non-member listed: %s", body)
	}
	if !strings.Contains(string(body), `"username"`) {
		t.Errorf("owner should see usernames: %s", body)
	}
	if !strings.Contains(string(body), `"role":"OWNER"`) {
		t.Errorf("owner should be listed as OWNER: %s", body)
	}

	// A viewer may read the list and sees usernames (Q-029 #6: person
	// properties store them), but never emails or last login.
	viewer := sessionJar(t, f.h, "viewer")
	resp, body = f.h.do(t, http.MethodGet, path, nil, viewer)
	statusCode(t, resp, body, http.StatusOK)
	if !strings.Contains(string(body), `"username":"editor"`) {
		t.Errorf("viewer should see usernames: %s", body)
	}
	if strings.Contains(string(body), "email") {
		t.Errorf("members never carry email: %s", body)
	}
	if strings.Contains(string(body), "lastLogin") || strings.Contains(string(body), "last_login") {
		t.Errorf("members never carry last login: %s", body)
	}

	// An admin sees everything like an owner.
	resp, body = f.h.do(t, http.MethodGet, path, nil, f.admin)
	statusCode(t, resp, body, http.StatusOK)
	if !strings.Contains(string(body), `"username"`) {
		t.Errorf("admin should see usernames: %s", body)
	}

	// Somebody outside a PRIVATE space gets the resource as 404.
	carol := sessionJar(t, f.h, "carol")
	resp, body = f.h.do(t, http.MethodGet, path, nil, carol)
	statusCode(t, resp, body, http.StatusNotFound)

	resp, body = f.h.do(t, http.MethodGet, path, nil, newJar())
	statusCode(t, resp, body, http.StatusUnauthorized)
}

// GET /spaces/{id}/member-candidates: owner and admin only; active users
// who are not yet members, paginated.
func TestMemberCandidates(t *testing.T) {
	f := newMembersFixture(t)
	path := "/spaces/" + f.spaceID + "/member-candidates"

	resp, body := f.h.do(t, http.MethodGet, path, nil, f.owner)
	statusCode(t, resp, body, http.StatusOK)
	if !contains(body, `"username":"carol"`) {
		t.Errorf("carol should be a candidate: %s", body)
	}
	if contains(body, `"username":"editor"`) || contains(body, `"username":"owner"`) {
		t.Errorf("members must not be candidates: %s", body)
	}
	if contains(body, `"username":"dave"`) {
		t.Errorf("disabled users are not candidates: %s", body)
	}

	// Editor and viewer can see the space but not manage membership: 403.
	editor := sessionJar(t, f.h, "editor")
	resp, body = f.h.do(t, http.MethodGet, path, nil, editor)
	statusCode(t, resp, body, http.StatusForbidden)

	// A non-member gets 404 (PRIVATE space).
	carol := sessionJar(t, f.h, "carol")
	resp, body = f.h.do(t, http.MethodGet, path, nil, carol)
	statusCode(t, resp, body, http.StatusNotFound)

	resp, body = f.h.do(t, http.MethodGet, path, nil, f.admin)
	statusCode(t, resp, body, http.StatusOK)

	resp, body = f.h.do(t, http.MethodGet, path, nil, newJar())
	statusCode(t, resp, body, http.StatusUnauthorized)

	// Pagination: limit=1 answers with a cursor and the pages do not repeat.
	resp, body = f.h.do(t, http.MethodGet, path+"?limit=1", nil, f.owner)
	statusCode(t, resp, body, http.StatusOK)
	first := jsonField(t, body, "nextCursor")
	if first == "" {
		t.Fatalf("expected a next cursor: %s", body)
	}
	resp, body = f.h.do(t, http.MethodGet, path+"?limit=1&cursor="+first, nil, f.owner)
	statusCode(t, resp, body, http.StatusOK)
	seen := string(body)
	resp, body = f.h.do(t, http.MethodGet, path, nil, f.owner)
	statusCode(t, resp, body, http.StatusOK)
	if seen == string(body) {
		t.Errorf("pages should differ: %s", seen)
	}
}

// PUT/DELETE /spaces/{id}/members/{userId}: owner and admin manage roles;
// PUT adds a non-member; invalid roles are 400; disabled users cannot be
// added; removal returns the user to the candidate list.
func TestSpaceMemberRoleAndRemoval(t *testing.T) {
	f := newMembersFixture(t)
	base := "/spaces/" + f.spaceID + "/members"
	editor := sessionJar(t, f.h, "editor")

	// PUT adds carol as VIEWER.
	resp, body := f.h.do(t, http.MethodPut, base+"/"+f.carolID,
		map[string]any{"role": "VIEWER"}, f.owner)
	statusCode(t, resp, body, http.StatusOK)

	resp, body = f.h.do(t, http.MethodGet, base, nil, f.owner)
	statusCode(t, resp, body, http.StatusOK)
	if !hasID(memberIDs(t, body), f.carolID) {
		t.Fatalf("carol should be a member now: %s", body)
	}

	// Changing her role works.
	resp, body = f.h.do(t, http.MethodPut, base+"/"+f.carolID,
		map[string]any{"role": "EDITOR"}, f.owner)
	statusCode(t, resp, body, http.StatusOK)
	if !contains(body, `"role":"EDITOR"`) {
		t.Errorf("role change: %s", body)
	}

	// An invalid role is a field error.
	resp, body = f.h.do(t, http.MethodPut, base+"/"+f.carolID,
		map[string]any{"role": "ADMIN"}, f.owner)
	statusCode(t, resp, body, http.StatusBadRequest)

	// Disabled users cannot be added.
	resp, body = f.h.do(t, http.MethodPut, base+"/"+f.daveID,
		map[string]any{"role": "VIEWER"}, f.owner)
	statusCode(t, resp, body, http.StatusNotFound)

	// Callers without the space role: 403 for members, 404 for an
	// outsider, 401 anon.
	resp, body = f.h.do(t, http.MethodPut, base+"/"+f.viewerID,
		map[string]any{"role": "VIEWER"}, editor)
	statusCode(t, resp, body, http.StatusForbidden)
	erin := sessionJar(t, f.h, "erin") // an outsider who is not in the space
	resp, body = f.h.do(t, http.MethodPut, base+"/"+f.viewerID,
		map[string]any{"role": "VIEWER"}, erin)
	statusCode(t, resp, body, http.StatusNotFound)
	resp, body = f.h.do(t, http.MethodPut, base+"/"+f.viewerID,
		map[string]any{"role": "VIEWER"}, newJar())
	statusCode(t, resp, body, http.StatusUnauthorized)

	// An admin manages members like an owner.
	resp, body = f.h.do(t, http.MethodPut, base+"/"+f.viewerID,
		map[string]any{"role": "EDITOR"}, f.admin)
	statusCode(t, resp, body, http.StatusOK)

	// DELETE removes the membership; carol is a candidate again.
	resp, body = f.h.do(t, http.MethodDelete, base+"/"+f.carolID, nil, f.owner)
	statusCode(t, resp, body, http.StatusNoContent)
	resp, body = f.h.do(t, http.MethodGet, base, nil, f.owner)
	statusCode(t, resp, body, http.StatusOK)
	if hasID(memberIDs(t, body), f.carolID) {
		t.Errorf("carol should be removed: %s", body)
	}
	resp, body = f.h.do(t, http.MethodGet,
		"/spaces/"+f.spaceID+"/member-candidates", nil, f.owner)
	statusCode(t, resp, body, http.StatusOK)
	if !contains(body, `"username":"carol"`) {
		t.Errorf("carol should be a candidate again: %s", body)
	}

	// Removing a non-member is 404; an editor may not remove.
	resp, body = f.h.do(t, http.MethodDelete, base+"/"+f.daveID, nil, f.owner)
	statusCode(t, resp, body, http.StatusNotFound)
	resp, body = f.h.do(t, http.MethodDelete, base+"/"+f.viewerID, nil, editor)
	statusCode(t, resp, body, http.StatusForbidden)
}

// The last active owner of a space cannot be demoted or removed (409);
// disabled owners do not count toward the last-owner rule (Q-021 #12).
func TestLastOwnerProtection(t *testing.T) {
	f := newMembersFixture(t)
	base := "/spaces/" + f.spaceID + "/members"

	// Demoting the only owner is refused with 409 CONFLICT.
	resp, body := f.h.do(t, http.MethodPut, base+"/"+f.ownerID,
		map[string]any{"role": "EDITOR"}, f.owner)
	statusCode(t, resp, body, http.StatusConflict)
	if !contains(body, "CONFLICT") {
		t.Errorf("conflict code: %s", body)
	}

	// So is removing them.
	resp, body = f.h.do(t, http.MethodDelete, base+"/"+f.ownerID, nil, f.owner)
	statusCode(t, resp, body, http.StatusConflict)

	// With a second active owner, the first may step down.
	resp, body = f.h.do(t, http.MethodPut, base+"/"+f.editorID,
		map[string]any{"role": "OWNER"}, f.owner)
	statusCode(t, resp, body, http.StatusOK)
	resp, body = f.h.do(t, http.MethodPut, base+"/"+f.ownerID,
		map[string]any{"role": "EDITOR"}, f.owner)
	statusCode(t, resp, body, http.StatusOK)

	// The editor is now the only owner; the viewer joins as a second one.
	resp, body = f.h.do(t, http.MethodPut, base+"/"+f.viewerID,
		map[string]any{"role": "OWNER"}, f.admin)
	statusCode(t, resp, body, http.StatusOK)

	// Disabling the editor through user admin is allowed (§2.8), but a
	// disabled owner does not count: removing the viewer must still be
	// refused, because the viewer is then the last *active* owner.
	resp, body = f.h.do(t, http.MethodPatch, "/users/"+f.editorID,
		map[string]any{"disabled": true}, f.admin)
	statusCode(t, resp, body, http.StatusOK)
	resp, body = f.h.do(t, http.MethodDelete, base+"/"+f.viewerID, nil, f.admin)
	statusCode(t, resp, body, http.StatusConflict)

	// A space whose only owner would be removed by an admin: the guard has
	// no admin exception.
	solo := createSpaceReq(t, f.h, f.owner, map[string]any{"name": "Solo"})
	resp, body = f.h.do(t, http.MethodDelete, "/spaces/"+solo+"/members/"+f.ownerID, nil, f.admin)
	statusCode(t, resp, body, http.StatusConflict)
}
