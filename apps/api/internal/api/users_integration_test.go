//go:build integration

package api_test

// M4-T01: users administration, invites and signup (specs/api.md §2.8).

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/flungster/thicket/apps/api/internal/api"
	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/invite"
	"github.com/flungster/thicket/apps/api/internal/setting"
	"github.com/flungster/thicket/apps/api/internal/setup"
	"github.com/flungster/thicket/apps/api/internal/signup"
	"github.com/flungster/thicket/apps/api/internal/space"
	"github.com/flungster/thicket/apps/api/internal/testdb"
	"github.com/flungster/thicket/apps/api/internal/user"
)

// newAdminHarness wires the M4-T01 surface: spaces, user admin, invites and
// signup, with a configurable base URL for invite links.
func newAdminHarness(t *testing.T, baseURL string) *harness {
	t.Helper()
	ctx := context.Background()
	h := testdb.Setup(ctx, t)
	pool := h.NewDB(ctx, t)

	q := db.New(pool)
	settings := setting.New(q)
	authSvc := auth.New(q, settings)
	setupSvc := setup.New(pool)
	srv := httptest.NewServer(api.NewServer(api.Deps{
		Auth:          authSvc,
		Authenticator: auth.NewAuthenticator(authSvc),
		Limiter:       auth.NewLoginLimiter(),
		Setup:         setupSvc,
		Space:         space.New(pool),
		SetupGate:     httpx.NewSetupGate(nil),
		UserService:   user.New(pool, authSvc),
		InviteService: invite.New(pool),
		SignupService: signup.New(pool, settings),
		BaseURL:       baseURL,
	}).Handler())
	t.Cleanup(srv.Close)
	return &harness{srv: srv, pool: pool, q: q}
}

func newUserHarness(t *testing.T) *harness { return newAdminHarness(t, "") }

// setSignupMode overrides the auth.signup_mode setting.
func setSignupMode(t *testing.T, h *harness, mode string) {
	t.Helper()
	value, _ := json.Marshal(mode)
	if err := db.New(h.pool).UpsertSetting(context.Background(),
		db.UpsertSettingParams{Key: "auth.signup_mode", Value: value}); err != nil {
		t.Fatalf("set signup_mode: %v", err)
	}
}

// Setup creates the admin's personal space in the same transaction.
func TestSetupCreatesPersonalSpace(t *testing.T) {
	h := newUserHarness(t)
	jar := newJar()
	runSetup(t, h, jar)

	resp, body := h.do(t, http.MethodGet, "/spaces", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	if !contains(body, `"name":"Ann's space"`) {
		t.Errorf("setup should create the personal space: %s", body)
	}
	if !contains(body, `"visibility":"PRIVATE"`) {
		t.Errorf("personal space should be PRIVATE: %s", body)
	}
	if !contains(body, `"myRole":"OWNER"`) {
		t.Errorf("setup admin should own the personal space: %s", body)
	}
}

// --- user administration ---

func TestUserListAndPatch(t *testing.T) {
	h := newUserHarness(t)
	ann := newJar()
	runSetup(t, h, ann)
	signInUser(t, h, "bob", "MEMBER")

	resp, body := h.do(t, http.MethodGet, "/users", nil, ann)
	statusCode(t, resp, body, http.StatusOK)
	if !contains(body, `"username":"ann"`) || !contains(body, `"username":"bob"`) {
		t.Errorf("list should contain both users: %s", body)
	}
	bobID := userIDOf(t, h, "bob")

	// Promote bob.
	resp, body = h.do(t, http.MethodPatch, "/users/"+bobID, map[string]any{"role": "ADMIN"}, ann)
	statusCode(t, resp, body, http.StatusOK)
	if !contains(body, `"role":"ADMIN"`) {
		t.Errorf("promote: %s", body)
	}

	// Display name change.
	resp, body = h.do(t, http.MethodPatch, "/users/"+bobID, map[string]any{"displayName": "Bob B."}, ann)
	statusCode(t, resp, body, http.StatusOK)
	if !contains(body, `"displayName":"Bob B."`) {
		t.Errorf("displayName: %s", body)
	}

	// Empty patch: 400.
	resp, body = h.do(t, http.MethodPatch, "/users/"+bobID, map[string]any{}, ann)
	statusCode(t, resp, body, http.StatusBadRequest)

	// Unknown user: 404.
	resp, _ = h.do(t, http.MethodPatch, "/users/00000000-0000-7000-8000-000000000000",
		map[string]any{"role": "MEMBER"}, ann)
	statusCode(t, resp, nil, http.StatusNotFound)

	// Members may not administer users: dave signs up fresh as a MEMBER.
	setSignupMode(t, h, "OPEN")
	dave := signupSignedIn(t, h, "dave")
	resp, body = h.do(t, http.MethodGet, "/users", nil, dave)
	statusCode(t, resp, body, http.StatusForbidden)
}

// GET /users pagination: a full page carries nextCursor and following it
// reaches the rest without overlap or gaps (M4 review: the keyset fetch
// must ask for limit+1 so the window can see there is a next page).
func TestUserListPaginationCursor(t *testing.T) {
	h := newUserHarness(t)
	ann := newJar()
	runSetup(t, h, ann)
	for _, name := range []string{"bob", "carl", "dave"} {
		signInUser(t, h, name, "MEMBER")
	}

	type userPage struct {
		Items []struct {
			Username string `json:"username"`
		} `json:"items"`
		NextCursor *string `json:"nextCursor"`
	}
	getPage := func(t *testing.T, query string) userPage {
		t.Helper()
		resp, body := h.do(t, http.MethodGet, "/users"+query, nil, ann)
		statusCode(t, resp, body, http.StatusOK)
		var page userPage
		if err := json.Unmarshal(body, &page); err != nil {
			t.Fatalf("decode page: %v: %s", err, body)
		}
		return page
	}

	first := getPage(t, "?limit=2")
	if len(first.Items) != 2 {
		t.Fatalf("first page size = %d, want 2: %+v", len(first.Items), first.Items)
	}
	if first.NextCursor == nil || *first.NextCursor == "" {
		t.Fatalf("a full page must carry nextCursor, got: %+v", first)
	}

	second := getPage(t, "?limit=2&cursor="+url.QueryEscape(*first.NextCursor))
	if len(second.Items) != 2 {
		t.Fatalf("second page size = %d, want 2: %+v", len(second.Items), second.Items)
	}
	if second.NextCursor != nil {
		t.Errorf("last page must not carry nextCursor, got %q", *second.NextCursor)
	}
	seen := map[string]bool{}
	for _, p := range []userPage{first, second} {
		for _, u := range p.Items {
			if seen[u.Username] {
				t.Errorf("user %q appears on both pages", u.Username)
			}
			seen[u.Username] = true
		}
	}
	if len(seen) != 4 {
		t.Errorf("two pages of 2 must cover all 4 users, saw %v", seen)
	}
}

// Concurrent demotions of the two active admins cannot both pass the
// last-admin guard (M4 review: the guard and its writes run in one
// transaction, serialized by an advisory lock): exactly one succeeds and
// an active admin always remains.
func TestConcurrentLastAdminDemotions(t *testing.T) {
	h := newUserHarness(t)
	ann := newJar()
	runSetup(t, h, ann)
	bob := signInUser(t, h, "bob", "ADMIN")
	bobID := userIDOf(t, h, "bob")
	annID := userIDOf(t, h, "ann")

	type result struct {
		status int
		body   []byte
	}
	demote := func(jar *cookieJar, target string) result {
		resp, body := h.do(t, http.MethodPatch, "/users/"+target,
			map[string]any{"role": "MEMBER"}, jar)
		return result{resp.StatusCode, body}
	}

	var wg sync.WaitGroup
	outcomes := make(chan result, 2)
	wg.Add(2)
	go func() { defer wg.Done(); outcomes <- demote(ann, bobID) }()
	go func() { defer wg.Done(); outcomes <- demote(bob, annID) }()
	wg.Wait()
	close(outcomes)

	var ok, refused int
	for r := range outcomes {
		switch r.status {
		case http.StatusOK:
			ok++
		case http.StatusConflict, http.StatusForbidden:
			// 409: the guard saw the other demote land; 403: the loser was
			// already demoted when the request reached the authz check.
			refused++
		default:
			t.Errorf("unexpected status %d: %s", r.status, r.body)
		}
	}
	if ok != 1 || refused != 1 {
		t.Fatalf("exactly one demote must win, got ok=%d refused=%d", ok, refused)
	}

	// An active admin remains: the survivor can still administer users.
	var remaining string
	err := h.pool.QueryRow(context.Background(), `
		SELECT username FROM users
		WHERE role_key = 'ADMIN' AND disabled_at IS NULL AND deleted_at IS NULL`).Scan(&remaining)
	if err != nil {
		t.Fatalf("no active admin remains after the concurrent demotions: %v", err)
	}
	jar := newJar()
	resp, body := h.do(t, http.MethodPost, "/auth/login", map[string]any{
		"login": remaining, "password": "correct horse battery",
	}, jar)
	statusCode(t, resp, body, http.StatusOK)
}

// Disabling a space's only owner is allowed (API§2.8: "an admin can then
// manage that space"): user admin carries no space-owner guard, and the
// orphaned space stays manageable by the admins afterwards.
func TestDisableSoleSpaceOwnerAllowed(t *testing.T) {
	h := newUserHarness(t)
	ann := newJar()
	runSetup(t, h, ann)
	bob := signInUser(t, h, "bob", "ADMIN")
	bobID := userIDOf(t, h, "bob")

	// Bob creates a space; he is its only owner.
	spaceID := createSpaceReq(t, h, bob, map[string]any{"name": "Bob's Space"})

	// Ann disables him: allowed, because ann remains an active admin.
	resp, body := h.do(t, http.MethodPatch, "/users/"+bobID,
		map[string]any{"disabled": true}, ann)
	statusCode(t, resp, body, http.StatusOK)

	// The orphaned space is now manageable by an admin.
	resp, body = h.do(t, http.MethodPatch, "/spaces/"+spaceID,
		map[string]any{"name": "Managed by admin"}, ann)
	statusCode(t, resp, body, http.StatusOK)
	if !contains(body, `"name":"Managed by admin"`) {
		t.Errorf("rename: %s", body)
	}
}

func TestUserDisableRevokesSessions(t *testing.T) {
	h := newUserHarness(t)
	ann := newJar()
	runSetup(t, h, ann)
	bob := signInUser(t, h, "bob", "MEMBER")
	bobID := userIDOf(t, h, "bob")

	resp, body := h.do(t, http.MethodPatch, "/users/"+bobID, map[string]any{"disabled": true}, ann)
	statusCode(t, resp, body, http.StatusOK)
	if !contains(body, `"disabled":true`) {
		t.Errorf("disable: %s", body)
	}

	// Sessions revoked.
	resp, body = h.do(t, http.MethodGet, "/me", nil, bob)
	statusCode(t, resp, body, http.StatusUnauthorized)

	// Login is refused while disabled.
	resp, body = h.do(t, http.MethodPost, "/auth/login", map[string]any{
		"login": "bob", "password": "correct horse battery",
	}, newJar())
	statusCode(t, resp, body, http.StatusUnauthorized)

	// Re-enabling restores access.
	resp, body = h.do(t, http.MethodPatch, "/users/"+bobID, map[string]any{"disabled": false}, ann)
	statusCode(t, resp, body, http.StatusOK)
	if !contains(body, `"disabled":false`) {
		t.Errorf("enable: %s", body)
	}
	resp, body = h.do(t, http.MethodPost, "/auth/login", map[string]any{
		"login": "bob", "password": "correct horse battery",
	}, newJar())
	statusCode(t, resp, body, http.StatusOK)
}

// The last active admin cannot be demoted or disabled; disabled admins do
// not count (Q-021 #12).
func TestLastAdminProtection(t *testing.T) {
	h := newUserHarness(t)
	ann := newJar()
	runSetup(t, h, ann)
	annID := userIDOf(t, h, "ann")
	signInUser(t, h, "bob", "MEMBER")

	resp, body := h.do(t, http.MethodPatch, "/users/"+annID, map[string]any{"role": "MEMBER"}, ann)
	statusCode(t, resp, body, http.StatusConflict)
	if !contains(body, "CONFLICT") {
		t.Errorf("demote last admin: %s", body)
	}

	resp, body = h.do(t, http.MethodPatch, "/users/"+annID, map[string]any{"disabled": true}, ann)
	statusCode(t, resp, body, http.StatusConflict)
	if !contains(body, "CONFLICT") {
		t.Errorf("disable last admin: %s", body)
	}

	// Promote bob, then ann is no longer the only admin.
	bobID := userIDOf(t, h, "bob")
	resp, body = h.do(t, http.MethodPatch, "/users/"+bobID, map[string]any{"role": "ADMIN"}, ann)
	statusCode(t, resp, body, http.StatusOK)

	// Now ann can be demoted.
	resp, body = h.do(t, http.MethodPatch, "/users/"+annID, map[string]any{"role": "MEMBER"}, ann)
	statusCode(t, resp, body, http.StatusOK)
	if !contains(body, `"role":"MEMBER"`) {
		t.Errorf("demote: %s", body)
	}
}

// A disabled admin does not count as an active admin, so demoting the only
// enabled admin is allowed even while a disabled one exists.
func TestDisabledAdminDoesNotCountAsLastAdmin(t *testing.T) {
	h := newUserHarness(t)
	ann := newJar()
	runSetup(t, h, ann)
	annID := userIDOf(t, h, "ann")

	// Disable a second (member) user is fine; the check is on the admin.
	carl := signInUserDirect(t, h, "carl", "ADMIN")
	_ = carl
	// Disable carl: allowed, ann remains the only active admin.
	carlID := userIDOf(t, h, "carl")
	resp, body := h.do(t, http.MethodPatch, "/users/"+carlID, map[string]any{"disabled": true}, ann)
	statusCode(t, resp, body, http.StatusOK)

	// Now ann is the only *active* admin and cannot be demoted.
	resp, body = h.do(t, http.MethodPatch, "/users/"+annID, map[string]any{"role": "MEMBER"}, ann)
	statusCode(t, resp, body, http.StatusConflict)
}

func TestAdminPasswordReset(t *testing.T) {
	h := newUserHarness(t)
	ann := newJar()
	runSetup(t, h, ann)
	bob := signInUser(t, h, "bob", "MEMBER")
	bobID := userIDOf(t, h, "bob")

	resp, body := h.do(t, http.MethodPost, "/users/"+bobID+"/password-reset", nil, ann)
	statusCode(t, resp, body, http.StatusOK)
	temp := jsonField(t, body, "temporaryPassword")
	if len(temp) != 14 {
		t.Errorf("temporary password should be 14 characters, got %d: %q", len(temp), temp)
	}

	// Sessions revoked.
	resp, body = h.do(t, http.MethodGet, "/me", nil, bob)
	statusCode(t, resp, body, http.StatusUnauthorized)

	// The temporary password works.
	jar2 := newJar()
	resp, body = h.do(t, http.MethodPost, "/auth/login", map[string]any{
		"login": "bob", "password": temp,
	}, jar2)
	statusCode(t, resp, body, http.StatusOK)

	// Members cannot reset passwords.
	resp, body = h.do(t, http.MethodPost, "/users/"+bobID+"/password-reset", nil, jar2)
	statusCode(t, resp, body, http.StatusForbidden)

	// Unknown user: 404.
	resp, _ = h.do(t, http.MethodPost, "/users/00000000-0000-7000-8000-000000000000/password-reset", nil, ann)
	statusCode(t, resp, nil, http.StatusNotFound)
}

// --- invites ---

func TestInviteLifecycle(t *testing.T) {
	h := newUserHarness(t)
	ann := newJar()
	runSetup(t, h, ann)

	// Create an invite.
	resp, body := h.do(t, http.MethodPost, "/invites", map[string]any{"role": "MEMBER"}, ann)
	statusCode(t, resp, body, http.StatusCreated)
	if !strings.Contains(string(body), "/signup?invite=") {
		t.Errorf("invite link missing: %s", body)
	}
	inviteID := jsonField(t, body, "id")
	if !contains(body, `"expiresAt"`) {
		t.Errorf("invite should carry expiresAt: %s", body)
	}

	// It shows up in the list.
	resp, body = h.do(t, http.MethodGet, "/invites", nil, ann)
	statusCode(t, resp, body, http.StatusOK)
	if !contains(body, inviteID) {
		t.Errorf("invite list should contain the invite: %s", body)
	}

	// Revoking removes it from the list and stops the link working.
	resp, _ = h.do(t, http.MethodDelete, "/invites/"+inviteID, nil, ann)
	statusCode(t, resp, nil, http.StatusNoContent)
	resp, body = h.do(t, http.MethodGet, "/invites", nil, ann)
	statusCode(t, resp, body, http.StatusOK)
	if contains(body, inviteID) {
		t.Errorf("revoked invite should be gone: %s", body)
	}

	// Revoking twice: 404.
	resp, _ = h.do(t, http.MethodDelete, "/invites/"+inviteID, nil, ann)
	statusCode(t, resp, nil, http.StatusNotFound)

	// An email-restricted invite carries the email.
	resp, body = h.do(t, http.MethodPost, "/invites", map[string]any{
		"role": "ADMIN", "email": "carol@example.com", "expiresInDays": 3,
	}, ann)
	statusCode(t, resp, body, http.StatusCreated)

	resp, body = h.do(t, http.MethodGet, "/invites", nil, ann)
	statusCode(t, resp, body, http.StatusOK)
	if !contains(body, `"email":"carol@example.com"`) {
		t.Errorf("email-restricted invite: %s", body)
	}

	// Invalid input: role missing, bad expiry.
	resp, body = h.do(t, http.MethodPost, "/invites", map[string]any{"expiresInDays": 3}, ann)
	statusCode(t, resp, body, http.StatusBadRequest)
	resp, body = h.do(t, http.MethodPost, "/invites", map[string]any{"role": "MEMBER", "expiresInDays": 45}, ann)
	statusCode(t, resp, body, http.StatusBadRequest)

	// Members cannot create invites.
	bob := signInUser(t, h, "bob", "MEMBER")
	resp, body = h.do(t, http.MethodPost, "/invites", map[string]any{"role": "MEMBER"}, bob)
	statusCode(t, resp, body, http.StatusForbidden)
}

// --- signup ---

func signupBody(username string) map[string]any {
	return map[string]any{
		"email":       username + "@example.com",
		"username":    username,
		"displayName": username,
		"password":    "correct horse battery",
	}
}

func TestSignupModes(t *testing.T) {
	t.Run("invite_only_without_invite_is_403", func(t *testing.T) {
		h := newUserHarness(t)
		ann := newJar()
		runSetup(t, h, ann)
		setSignupMode(t, h, "INVITE_ONLY")

		resp, body := h.do(t, http.MethodPost, "/auth/signup", signupBody("bob"), newJar())
		statusCode(t, resp, body, http.StatusForbidden)
		if !contains(body, "FORBIDDEN") {
			t.Errorf("expected FORBIDDEN: %s", body)
		}
	})

	t.Run("invite_only_with_invite_succeeds", func(t *testing.T) {
		h := newUserHarness(t)
		ann := newJar()
		runSetup(t, h, ann)
		setSignupMode(t, h, "INVITE_ONLY")

		_, body := h.do(t, http.MethodPost, "/invites", map[string]any{"role": "MEMBER"}, ann)
		token := tokenFrom(t, inviteURLFrom(t, body))

		jar := newJar()
		req := signupBody("bob")
		req["invite"] = token
		resp, body := h.do(t, http.MethodPost, "/auth/signup", req, jar)
		statusCode(t, resp, body, http.StatusCreated)
		if jar.find(auth.CookieName) == nil {
			t.Error("signup should sign the new user in")
		}
		if !contains(body, `"role":"MEMBER"`) {
			t.Errorf("invited user should be MEMBER: %s", body)
		}

		// The invite is consumed and gone from the list.
		resp, body = h.do(t, http.MethodGet, "/invites", nil, ann)
		statusCode(t, resp, body, http.StatusOK)
		if len(jsonItems(t, body)) != 0 {
			t.Errorf("used invite should be gone: %s", body)
		}
	})

	t.Run("invite_sets_role_even_in_open_mode", func(t *testing.T) {
		h := newUserHarness(t)
		ann := newJar()
		runSetup(t, h, ann)
		setSignupMode(t, h, "OPEN")

		_, body := h.do(t, http.MethodPost, "/invites", map[string]any{"role": "ADMIN"}, ann)
		token := tokenFrom(t, inviteURLFrom(t, body))

		req := signupBody("carol")
		req["invite"] = token
		resp, body := h.do(t, http.MethodPost, "/auth/signup", req, newJar())
		statusCode(t, resp, body, http.StatusCreated)
		if !contains(body, `"role":"ADMIN"`) {
			t.Errorf("admin invite should set the ADMIN role: %s", body)
		}
	})

	t.Run("open_signup_creates_member_with_personal_space", func(t *testing.T) {
		h := newUserHarness(t)
		ann := newJar()
		runSetup(t, h, ann)
		setSignupMode(t, h, "OPEN")

		jar := newJar()
		resp, body := h.do(t, http.MethodPost, "/auth/signup", signupBody("bob"), jar)
		statusCode(t, resp, body, http.StatusCreated)
		if !contains(body, `"role":"MEMBER"`) {
			t.Errorf("open signup should be MEMBER: %s", body)
		}
		if jar.find(auth.CookieName) == nil {
			t.Error("signup should sign the new user in")
		}

		// bob's personal space exists and is PRIVATE.
		resp, body = h.do(t, http.MethodGet, "/spaces", nil, jar)
		statusCode(t, resp, body, http.StatusOK)
		if !contains(body, `"name":"bob's space"`) {
			t.Errorf("signup should create the personal space: %s", body)
		}
		if !contains(body, `"visibility":"PRIVATE"`) {
			t.Errorf("personal space should be PRIVATE: %s", body)
		}

		// Another member does not see it.
		dave := signupSignedIn(t, h, "dave")
		resp, body = h.do(t, http.MethodGet, "/spaces", nil, dave)
		statusCode(t, resp, body, http.StatusOK)
		if contains(body, `"bob's space"`) {
			t.Errorf("dave must not see bob's private space: %s", body)
		}
	})

	t.Run("disabled_is_403", func(t *testing.T) {
		h := newUserHarness(t)
		ann := newJar()
		runSetup(t, h, ann)
		setSignupMode(t, h, "DISABLED")

		resp, body := h.do(t, http.MethodPost, "/auth/signup", signupBody("bob"), newJar())
		statusCode(t, resp, body, http.StatusForbidden)

		resp, body = h.do(t, http.MethodGet, "/auth/signup-info", nil, nil)
		statusCode(t, resp, body, http.StatusOK)
		if !contains(body, `"mode":"DISABLED"`) {
			t.Errorf("signup-info should report the mode: %s", body)
		}
	})
}

// One error for every bad invite state (specs/api.md §2.8, Q-021 #11).
func TestSignupInviteFailuresShareOneError(t *testing.T) {
	h := newUserHarness(t)
	ann := newJar()
	runSetup(t, h, ann)
	setSignupMode(t, h, "OPEN")

	var firstForbiddenBody []byte

	badAttempt := func(body map[string]any) {
		t.Helper()
		resp, got := h.do(t, http.MethodPost, "/auth/signup", body, newJar())
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("status = %d, want 403: %s", resp.StatusCode, got)
		}
		if firstForbiddenBody == nil {
			firstForbiddenBody = got
			return
		}
		if string(got) != string(firstForbiddenBody) {
			t.Errorf("bad invites must give the same error:\nfirst:  %s\nother:  %s", firstForbiddenBody, got)
		}
	}

	// unknown token
	unknown := signupBody("u1")
	unknown["invite"] = strings.Repeat("A", 43)
	badAttempt(unknown)

	// used token
	_, body := h.do(t, http.MethodPost, "/invites", map[string]any{"role": "MEMBER"}, ann)
	token := tokenFrom(t, inviteURLFrom(t, body))
	used := signupBody("u2")
	used["invite"] = token
	resp, got := h.do(t, http.MethodPost, "/auth/signup", used, newJar())
	statusCode(t, resp, got, http.StatusCreated)
	reused := signupBody("u3")
	reused["invite"] = token
	badAttempt(reused)

	// email mismatch
	_, body = h.do(t, http.MethodPost, "/invites", map[string]any{
		"role": "MEMBER", "email": "carol@example.com",
	}, ann)
	token = tokenFrom(t, inviteURLFrom(t, body))
	mismatch := signupBody("u5")
	mismatch["invite"] = token
	badAttempt(mismatch)

	// Expired token: expire it directly in the database. Expiring the
	// invite that is still live keeps the live count at one.
	_, body = h.do(t, http.MethodPost, "/invites", map[string]any{"role": "MEMBER"}, ann)
	token = tokenFrom(t, inviteURLFrom(t, body))
	if _, err := h.pool.Exec(context.Background(),
		"UPDATE invites SET expires_at = now() - interval '1 day' "+
			"WHERE expires_at > now() AND created_at = (SELECT max(created_at) FROM invites)"); err != nil {
		t.Fatal(err)
	}
	expired := signupBody("u6")
	expired["invite"] = token
	badAttempt(expired)

	// The one error is a FORBIDDEN envelope.
	if !contains(firstForbiddenBody, "FORBIDDEN") {
		t.Errorf("expected FORBIDDEN: %s", firstForbiddenBody)
	}
}

// A revoked invite gives the same error as every other bad invite.
func TestSignupRevokedInviteSameError(t *testing.T) {
	h := newUserHarness(t)
	ann := newJar()
	runSetup(t, h, ann)
	setSignupMode(t, h, "OPEN")

	// Capture the canonical bad-invite error first, while the IP bucket is
	// fresh: one attempt with an unknown token.
	garbage := signupBody("g1")
	garbage["invite"] = strings.Repeat("A", 43)
	resp, baseline := h.do(t, http.MethodPost, "/auth/signup", garbage, newJar())
	statusCode(t, resp, baseline, http.StatusForbidden)

	_, body := h.do(t, http.MethodPost, "/invites", map[string]any{"role": "MEMBER"}, ann)
	token := tokenFrom(t, inviteURLFrom(t, body))
	// Revoke the newest invite (the one just created).
	if _, err := h.pool.Exec(context.Background(),
		"UPDATE invites SET deleted_at = now() "+
			"WHERE deleted_at IS NULL AND created_at = (SELECT max(created_at) FROM invites)"); err != nil {
		t.Fatal(err)
	}

	revoked := signupBody("g2")
	revoked["invite"] = token
	resp, body = h.do(t, http.MethodPost, "/auth/signup", revoked, newJar())
	statusCode(t, resp, body, http.StatusForbidden)
	if !contains(body, "FORBIDDEN") || msg(errorMap(t, body)) != msg(errorMap(t, baseline)) {
		t.Errorf("revoked invite should give the same error as any other:\n%s\nvs\n%s", body, baseline)
	}
}

func errorMap(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatalf("decode: %v: %s", err, body)
	}
	return m
}

func TestSignupConflictsAndValidation(t *testing.T) {
	h := newUserHarness(t)
	ann := newJar()
	runSetup(t, h, ann)
	setSignupMode(t, h, "OPEN")

	// ann's email taken: 409.
	resp, body := h.do(t, http.MethodPost, "/auth/signup", map[string]any{
		"email": "ann@example.com", "username": "bob", "displayName": "Bob",
		"password": "correct horse battery",
	}, newJar())
	statusCode(t, resp, body, http.StatusConflict)
	if !contains(body, "CONFLICT") {
		t.Errorf("email clash: %s", body)
	}

	// username taken: 409.
	resp, body = h.do(t, http.MethodPost, "/auth/signup", map[string]any{
		"email": "bob@example.com", "username": "ann", "displayName": "Bob",
		"password": "correct horse battery",
	}, newJar())
	statusCode(t, resp, body, http.StatusConflict)

	// bad username: 400.
	resp, body = h.do(t, http.MethodPost, "/auth/signup", map[string]any{
		"email": "bob@example.com", "username": "bo b", "displayName": "Bob",
		"password": "correct horse battery",
	}, newJar())
	statusCode(t, resp, body, http.StatusBadRequest)

	// short password: 400.
	resp, body = h.do(t, http.MethodPost, "/auth/signup", map[string]any{
		"email": "bob@example.com", "username": "bob", "displayName": "Bob",
		"password": "short",
	}, newJar())
	statusCode(t, resp, body, http.StatusBadRequest)
}

func TestSignupInfo(t *testing.T) {
	h := newUserHarness(t)
	ann := newJar()
	runSetup(t, h, ann)

	// Default mode is INVITE_ONLY.
	resp, body := h.do(t, http.MethodGet, "/auth/signup-info", nil, nil)
	statusCode(t, resp, body, http.StatusOK)
	if !contains(body, `"mode":"INVITE_ONLY"`) || !contains(body, `"inviteValid":false`) {
		t.Errorf("signup-info: %s", body)
	}

	// A live invite validates and reports its email.
	_, body = h.do(t, http.MethodPost, "/invites", map[string]any{
		"role": "MEMBER", "email": "carol@example.com",
	}, ann)
	token := tokenFrom(t, inviteURLFrom(t, body))
	resp, body = h.do(t, http.MethodGet, "/auth/signup-info?invite="+token, nil, nil)
	statusCode(t, resp, body, http.StatusOK)
	if !contains(body, `"inviteValid":true`) || !contains(body, `"email":"carol@example.com"`) {
		t.Errorf("signup-info with invite: %s", body)
	}

	// Garbage does not.
	resp, body = h.do(t, http.MethodGet, "/auth/signup-info?invite=not-a-token", nil, nil)
	statusCode(t, resp, body, http.StatusOK)
	if !contains(body, `"inviteValid":false`) {
		t.Errorf("signup-info garbage: %s", body)
	}
}

// The invite link honors THICKET_BASE_URL when configured.
func TestInviteURLBase(t *testing.T) {
	h := newAdminHarness(t, "https://notes.example.com/")
	ann := newJar()
	runSetup(t, h, ann)

	resp, body := h.do(t, http.MethodPost, "/invites", map[string]any{"role": "MEMBER"}, ann)
	statusCode(t, resp, body, http.StatusCreated)
	url := inviteURLFrom(t, body)
	if !strings.HasPrefix(url, "https://notes.example.com/signup?invite=") {
		t.Errorf("invite URL should use the configured base: %s", url)
	}
}

// --- helpers ---

// userIDOf looks a user id up directly.
func userIDOf(t *testing.T, h *harness, username string) string {
	t.Helper()
	var id string
	err := h.pool.QueryRow(context.Background(),
		"SELECT id FROM users WHERE username = $1", username).Scan(&id)
	if err != nil {
		t.Fatalf("user id of %s: %v", username, err)
	}
	return id
}

// signInUserDirect creates a user and signs them in (like signInUser but
// spelled out where the role is ADMIN).
func signInUserDirect(t *testing.T, h *harness, username, role string) *cookieJar {
	return signInUser(t, h, username, role)
}

// signupSignedIn signs up through the API in OPEN mode and returns the jar.
func signupSignedIn(t *testing.T, h *harness, username string) *cookieJar {
	t.Helper()
	jar := newJar()
	resp, body := h.do(t, http.MethodPost, "/auth/signup", signupBody(username), jar)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("signup %s: %d %s", username, resp.StatusCode, body)
	}
	return jar
}

func inviteURLFrom(t *testing.T, body []byte) string {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatalf("decode body: %v: %s", err, body)
	}
	url, _ := m["url"].(string)
	if url == "" {
		t.Fatalf("no url in %s", body)
	}
	return url
}

func tokenFrom(t *testing.T, url string) string {
	t.Helper()
	i := strings.Index(url, "invite=")
	if i < 0 {
		t.Fatalf("no invite token in %q", url)
	}
	return url[i+len("invite="):]
}

func jsonItems(t *testing.T, body []byte) []any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatalf("decode: %v: %s", err, body)
	}
	items, _ := m["items"].([]any)
	return items
}
