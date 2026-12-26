//go:build integration

package share_test

// Publishing (M4-T03, specs/api.md §2.8): publish, unpublish, expiry,
// password change, cross-space move and creator-survival, driven through the
// real API server the way the web app drives it.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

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
	"github.com/flungster/thicket/apps/api/internal/share"
	"github.com/flungster/thicket/apps/api/internal/signup"
	"github.com/flungster/thicket/apps/api/internal/space"
	"github.com/flungster/thicket/apps/api/internal/testdb"
	"github.com/flungster/thicket/apps/api/internal/user"
)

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

type harness struct {
	srv  *httptest.Server
	pool *pgxpool.Pool
	q    *db.Queries
	auth *auth.Service

	ownerJar *jar
	spaceID  string
	pageID   string
	userID   string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	ctx := context.Background()
	handle := testdb.Setup(ctx, t)
	pool := handle.NewDB(ctx, t)

	q := db.New(pool)
	settings := setting.New(q)
	authSvc := auth.New(q, settings)
	authenticator := auth.NewAuthenticator(authSvc)
	pageSvc := page.New(pool)
	pageSvc.Presence = presence.New()
	gate := httpx.NewSetupGate(nil)
	blobs, err := file.NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatalf("local store: %v", err)
	}

	handler := api.NewServer(api.Deps{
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
		ShareService:  share.New(pool),
		SetupGate:     gate,
	}).Handler()

	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	h := &harness{srv: srv, pool: pool, q: q, auth: authSvc}

	// Setup creates the admin; a separate owner holds the private space and
	// the published page.
	resp, body := h.do(t, http.MethodPost, "/setup", map[string]any{
		"workspaceName": "Homelab",
		"email":         "ann@example.com",
		"username":      "ann",
		"displayName":   "Ann",
		"password":      "correct horse battery",
	}, newJar(), "")
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("setup: %d %s", resp.StatusCode, body)
	}
	h.userID = h.signUpDirectly(t, "owner", "owner@example.com")
	h.ownerJar = newJar()
	token, _, err := authSvc.CreateSession(ctx, uuid.MustParse(h.userID), "share-test", netip.Addr{})
	if err != nil {
		t.Fatal(err)
	}
	h.ownerJar.SetCookies(nil, []*http.Cookie{auth.SessionCookie(token, false)})

	resp, body = h.do(t, http.MethodPost, "/spaces",
		map[string]any{"name": "Notes"}, h.ownerJar, "")
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create space: %d %s", resp.StatusCode, body)
	}
	h.spaceID = jsonField(t, body, "id")
	h.pageID = h.createPage(t, "Published doc")
	return h
}

// signUpDirectly creates a user without spending the login rate limiter.
func (h *harness) signUpDirectly(t *testing.T, username, email string) string {
	t.Helper()
	hash, err := auth.HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	row, err := h.q.CreateUser(context.Background(), db.CreateUserParams{
		Email: email, Username: username, DisplayName: username,
		PasswordHash: pgutil.Text(hash), RoleKey: ref.UserRoleMember,
	})
	if err != nil {
		t.Fatal(err)
	}
	return uuid.UUID(row.ID.Bytes).String()
}

func (h *harness) do(t *testing.T, method, path string, body any, j *jar, ifMatch string) (*http.Response, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, h.srv.URL+path, reader)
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

func jsonField(t *testing.T, body []byte, field string) string {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatalf("decode body: %v: %s", err, body)
	}
	v, _ := m[field].(string)
	return v
}

func (h *harness) createPage(t *testing.T, title string) string {
	t.Helper()
	resp, body := h.do(t, http.MethodPost, "/pages", map[string]any{
		"spaceId": h.spaceID, "title": title, "contentMd": "body",
	}, h.ownerJar, "")
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create page: %d %s", resp.StatusCode, body)
	}
	return jsonField(t, body, "id")
}

// publish posts a share for a page and fails the test on anything but 201.
func (h *harness) publish(t *testing.T, pageID string, body map[string]any) map[string]any {
	t.Helper()
	in := map[string]any{"pageId": pageID}
	for k, v := range body {
		in[k] = v
	}
	resp, payload := h.do(t, http.MethodPost, "/shares", in, h.ownerJar, "")
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("publish: %d %s", resp.StatusCode, payload)
	}
	var out map[string]any
	if err := json.Unmarshal(payload, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// listShares returns the page's share items.
func (h *harness) listShares(t *testing.T, pageID string, j *jar) []map[string]any {
	t.Helper()
	resp, body := h.do(t, http.MethodGet, "/shares?pageId="+pageID, nil, j, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list shares: %d %s", resp.StatusCode, body)
	}
	var out struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	return out.Items
}

// liveShareCount counts share rows whatever their deletion state, keyed by
// liveness, straight from the DB.
func (h *harness) shareCounts(t *testing.T) (live, deleted int) {
	t.Helper()
	row := h.pool.QueryRow(context.Background(),
		`SELECT count(*) FILTER (WHERE deleted_at IS NULL),
		        count(*) FILTER (WHERE deleted_at IS NOT NULL)
		 FROM shares`)
	if err := row.Scan(&live, &deleted); err != nil {
		t.Fatal(err)
	}
	return live, deleted
}

func TestPublishUnpublishLifecycle(t *testing.T) {
	h := newHarness(t)

	created := h.publish(t, h.pageID, nil)
	id, _ := created["id"].(string)
	urlStr, _ := created["url"].(string)
	if id == "" || !strings.Contains(urlStr, "/share/") {
		t.Fatalf("unexpected share: %v", created)
	}
	if created["hasPassword"] != false || created["expiresAt"] != nil {
		t.Errorf("unexpected share fields: %v", created)
	}
	if created["pageId"] != h.pageID {
		t.Errorf("pageId = %v", created["pageId"])
	}

	// The token is stored readably so the link can be copied again (Q-021 #7).
	var stored string
	err := h.pool.QueryRow(context.Background(),
		`SELECT token FROM shares WHERE id = $1`, id).Scan(&stored)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(urlStr, stored) {
		t.Errorf("url %q does not carry the stored token %q", urlStr, stored)
	}

	// The page's own share lists once published.
	items := h.listShares(t, h.pageID, h.ownerJar)
	if len(items) != 1 || items[0]["id"] != id {
		t.Fatalf("list = %v, want the one share", items)
	}

	// Publishing again is a 409 CONFLICT.
	resp, body := h.do(t, http.MethodPost, "/shares",
		map[string]any{"pageId": h.pageID}, h.ownerJar, "")
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("second publish: %d %s", resp.StatusCode, body)
	}
	if code := errorCode(t, body); code != "CONFLICT" {
		t.Errorf("code = %q, want CONFLICT", code)
	}

	// Unpublish is a soft delete: the row stays, the share is gone, and the
	// page can be published again with a new link.
	resp, body = h.do(t, http.MethodDelete, "/shares/"+id, nil, h.ownerJar, "")
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("unpublish: %d %s", resp.StatusCode, body)
	}
	if items := h.listShares(t, h.pageID, h.ownerJar); len(items) != 0 {
		t.Fatalf("list after unpublish = %v, want empty", items)
	}
	live, deleted := h.shareCounts(t)
	if live != 0 || deleted != 1 {
		t.Errorf("share rows: live=%d deleted=%d, want 0/1", live, deleted)
	}

	re := h.publish(t, h.pageID, nil)
	if re["id"] == id || re["url"] == urlStr {
		t.Errorf("republish reused the old share: %v", re)
	}
}

func TestPasswordAndExpiryUpdates(t *testing.T) {
	h := newHarness(t)
	created := h.publish(t, h.pageID, nil)
	id, _ := created["id"].(string)
	urlStr, _ := created["url"].(string)

	future := time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)
	resp, body := h.do(t, http.MethodPatch, "/shares/"+id, map[string]any{
		"password":  "correct horse battery",
		"expiresAt": future,
	}, h.ownerJar, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch: %d %s", resp.StatusCode, body)
	}
	var updated map[string]any
	if err := json.Unmarshal(body, &updated); err != nil {
		t.Fatal(err)
	}
	if updated["hasPassword"] != true {
		t.Errorf("hasPassword = %v", updated["hasPassword"])
	}
	if updated["expiresAt"] == nil {
		t.Error("expiresAt was not set")
	}
	if updated["url"] != urlStr {
		t.Errorf("the link changed on update: %v != %v", updated["url"], urlStr)
	}

	// The password is hashed like an account password, never stored as it is.
	var hash string
	err := h.pool.QueryRow(context.Background(),
		`SELECT password_hash FROM shares WHERE id = $1`, id).Scan(&hash)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$") || strings.Contains(hash, "correct horse battery") {
		t.Errorf("password_hash = %q", hash)
	}

	// null removes each value; omitted fields leave it alone.
	resp, body = h.do(t, http.MethodPatch, "/shares/"+id, map[string]any{
		"password": nil,
	}, h.ownerJar, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("clear password: %d %s", resp.StatusCode, body)
	}
	if err := json.Unmarshal(body, &updated); err != nil {
		t.Fatal(err)
	}
	if updated["hasPassword"] != false || updated["expiresAt"] == nil {
		t.Errorf("after clearing the password: %v", updated)
	}

	resp, body = h.do(t, http.MethodPatch, "/shares/"+id, map[string]any{
		"expiresAt": nil,
	}, h.ownerJar, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("clear expiry: %d %s", resp.StatusCode, body)
	}
	if err := json.Unmarshal(body, &updated); err != nil {
		t.Fatal(err)
	}
	if updated["expiresAt"] != nil {
		t.Errorf("expiresAt = %v, want null", updated["expiresAt"])
	}
}

func TestPublishValidation(t *testing.T) {
	h := newHarness(t)

	resp, body := h.do(t, http.MethodPost, "/shares", map[string]any{
		"pageId":   h.pageID,
		"password": "short",
	}, h.ownerJar, "")
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("short password: %d %s", resp.StatusCode, body)
	}
	if code := errorCode(t, body); code != "VALIDATION_FAILED" {
		t.Errorf("code = %q", code)
	}

	past := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	resp, body = h.do(t, http.MethodPost, "/shares", map[string]any{
		"pageId":    h.pageID,
		"expiresAt": past,
	}, h.ownerJar, "")
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("past expiry: %d %s", resp.StatusCode, body)
	}

	// Nothing was stored by the rejected requests.
	live, _ := h.shareCounts(t)
	if live != 0 {
		t.Errorf("live shares = %d, want 0", live)
	}
}

// TestExpiredShareStaysListed: expiry takes the share offline but the row
// stays listed until it is changed or removed (API§2.8).
func TestExpiredShareStaysListed(t *testing.T) {
	h := newHarness(t)
	created := h.publish(t, h.pageID, map[string]any{
		"expiresAt": time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
	})
	id, _ := created["id"].(string)

	// Age the share past its expiry directly; the API cannot set a past date.
	if _, err := h.pool.Exec(context.Background(),
		`UPDATE shares SET expires_at = now() - interval '1 hour' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}

	items := h.listShares(t, h.pageID, h.ownerJar)
	if len(items) != 1 {
		t.Fatalf("expired share disappeared from the list: %v", items)
	}
	if expires, _ := items[0]["expiresAt"].(string); expires == "" {
		t.Error("expired share lost its expiresAt")
	}
}

// TestCrossSpaceMoveUnpublishes: moving a page to another space soft-deletes
// the shares of every page in the moved subtree (API§2.8).
func TestCrossSpaceMoveUnpublishes(t *testing.T) {
	h := newHarness(t)
	child := h.createChild(t, h.pageID, "Real subpage")
	h.publish(t, h.pageID, nil)
	h.publish(t, child, nil)

	// A second space the owner can move into.
	resp, body := h.do(t, http.MethodPost, "/spaces",
		map[string]any{"name": "Other"}, h.ownerJar, "")
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create space: %d %s", resp.StatusCode, body)
	}
	otherSpace := jsonField(t, body, "id")

	resp, body = h.do(t, http.MethodPost, "/pages/"+h.pageID+"/move",
		map[string]any{"spaceId": otherSpace}, h.ownerJar, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("move: %d %s", resp.StatusCode, body)
	}

	if items := h.listShares(t, h.pageID, h.ownerJar); len(items) != 0 {
		t.Errorf("root share survived the cross-space move: %v", items)
	}
	if items := h.listShares(t, child, h.ownerJar); len(items) != 0 {
		t.Errorf("subpage share survived the cross-space move: %v", items)
	}
	live, deleted := h.shareCounts(t)
	if live != 0 || deleted != 2 {
		t.Errorf("share rows: live=%d deleted=%d, want 0/2", live, deleted)
	}
}

func (h *harness) createChild(t *testing.T, parentID, title string) string {
	t.Helper()
	resp, body := h.do(t, http.MethodPost, "/pages", map[string]any{
		"spaceId": h.spaceID, "title": title, "contentMd": "body", "parentId": parentID,
	}, h.ownerJar, "")
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create child: %d %s", resp.StatusCode, body)
	}
	return jsonField(t, body, "id")
}

// TestShareSurvivesItsCreator: disabling the publisher leaves the share and
// its link alone (API§2.8).
func TestShareSurvivesItsCreator(t *testing.T) {
	h := newHarness(t)
	created := h.publish(t, h.pageID, nil)
	id, _ := created["id"].(string)

	// The admin disables the owner.
	adminJar := newJar()
	resp, body := h.do(t, http.MethodPost, "/auth/login", map[string]any{
		"login": "ann", "password": "correct horse battery",
	}, adminJar, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin login: %d %s", resp.StatusCode, body)
	}
	resp, body = h.do(t, http.MethodPatch, "/users/"+h.userID,
		map[string]any{"disabled": true}, adminJar, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("disable: %d %s", resp.StatusCode, body)
	}

	if items := h.listShares(t, h.pageID, adminJar); len(items) != 1 || items[0]["id"] != id {
		t.Errorf("share did not survive its creator: %v", items)
	}
}

// Attributable rows record who changed them (standards §1.1, R5-F01):
// publishing stamps the creator in created_by and updated_by, and a later
// PATCH records the editor who set the expiry, not the creator.
func TestShareRecordsWhoChangedIt(t *testing.T) {
	h := newHarness(t)
	created := h.publish(t, h.pageID, nil)
	id := uuid.MustParse(created["id"].(string))

	row, err := h.q.GetLiveShare(context.Background(), pgutil.UUID(id))
	if err != nil {
		t.Fatal(err)
	}
	if !row.CreatedBy.Valid || uuid.UUID(row.CreatedBy.Bytes).String() != h.userID {
		t.Errorf("created_by = %v, want the publisher %s", row.CreatedBy, h.userID)
	}
	if !row.UpdatedBy.Valid || uuid.UUID(row.UpdatedBy.Bytes).String() != h.userID {
		t.Errorf("updated_by after publish = %v, want the publisher %s", row.UpdatedBy, h.userID)
	}

	// An editor other than the creator changes the expiry.
	editorID := h.signUpDirectly(t, "editor", "editor@example.com")
	if err := h.q.CreateSpaceMember(context.Background(), db.CreateSpaceMemberParams{
		SpaceID: pgutil.UUID(uuid.MustParse(h.spaceID)),
		UserID:  pgutil.UUID(uuid.MustParse(editorID)),
		RoleKey: ref.SpaceRoleEditor,
	}); err != nil {
		t.Fatal(err)
	}
	editorJar := newJar()
	token, _, err := h.auth.CreateSession(context.Background(), uuid.MustParse(editorID), "share-test", netip.Addr{})
	if err != nil {
		t.Fatal(err)
	}
	editorJar.SetCookies(nil, []*http.Cookie{auth.SessionCookie(token, false)})

	future := time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)
	resp, body := h.do(t, http.MethodPatch, "/shares/"+created["id"].(string), map[string]any{
		"expiresAt": future,
	}, editorJar, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch as editor: %d %s", resp.StatusCode, body)
	}

	row, err = h.q.GetLiveShare(context.Background(), pgutil.UUID(id))
	if err != nil {
		t.Fatal(err)
	}
	if !row.UpdatedBy.Valid || uuid.UUID(row.UpdatedBy.Bytes).String() != editorID {
		t.Errorf("updated_by after the editor's patch = %v, want %s", row.UpdatedBy, editorID)
	}
	if !row.CreatedBy.Valid || uuid.UUID(row.CreatedBy.Bytes).String() != h.userID {
		t.Errorf("created_by changed on patch = %v, want %s", row.CreatedBy, h.userID)
	}
}

func errorCode(t *testing.T, body []byte) string {
	t.Helper()
	var envelope struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		t.Fatalf("decode error body: %v: %s", err, body)
	}
	return envelope.Error.Code
}
