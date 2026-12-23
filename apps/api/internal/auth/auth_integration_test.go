//go:build integration

package auth_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/setting"
	"github.com/flungster/thicket/apps/api/internal/testdb"
)

func newAuth(t *testing.T) (*auth.Service, *db.Queries, context.Context) {
	t.Helper()
	ctx := context.Background()
	h := testdb.Setup(ctx, t)
	pool := h.NewDB(ctx, t)
	q := db.New(pool)
	return auth.New(q, setting.New(q)), q, ctx
}

func createUser(t *testing.T, q *db.Queries, ctx context.Context, email, username string, disabled bool) uuid.UUID {
	t.Helper()
	params := db.CreateUserParams{
		Email:        email,
		Username:     username,
		DisplayName:  "Test User",
		PasswordHash: pgtype.Text{String: "$argon2id$v=19$m=19456,t=2,p=1$ZG91c2FsdGRvZG91c2FsdA$00", Valid: true},
		RoleKey:      "MEMBER",
	}
	if disabled {
		params.DisabledAt = pgtype.Timestamptz{Time: time.Now(), Valid: true}
	}
	row, err := q.CreateUser(ctx, params)
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	if !row.ID.Valid {
		t.Fatal("user id not valid")
	}
	return uuid.UUID(row.ID.Bytes)
}

// A session can be created, authenticated and revoked; only the token hash
// is stored.
func TestSessionLifecycle(t *testing.T) {
	svc, q, ctx := newAuth(t)
	uid := createUser(t, q, ctx, "ann@example.com", "ann", false)

	token, sess, err := svc.CreateSession(ctx, uid, "test-agent", netip.MustParseAddr("203.0.113.9"))
	if err != nil {
		t.Fatal(err)
	}
	if len(token) != auth.SessionTokenLen {
		t.Fatalf("token length = %d", len(token))
	}
	if sess.ExpiresAt.Before(time.Now().Add(29 * 24 * time.Hour)) {
		t.Errorf("default expiry should be ~30 days out, got %s", sess.ExpiresAt)
	}

	got, err := svc.Authenticate(ctx, token)
	if err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	if got.ID != sess.ID || got.UserID != uid {
		t.Errorf("session mismatch: %+v", got)
	}

	// Unknown token fails.
	if _, err := svc.Authenticate(ctx, make([]byte, auth.SessionTokenLen)); err == nil {
		t.Error("unknown token should fail")
	}

	if err := svc.Revoke(ctx, sess.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(ctx, token); err == nil {
		t.Error("revoked session should fail")
	}
}

// An expired session fails to authenticate and is soft-deleted.
func TestSessionExpiry(t *testing.T) {
	svc, q, ctx := newAuth(t)
	uid := createUser(t, q, ctx, "bob@example.com", "bob", false)

	// Insert an already-expired session directly.
	row, err := q.CreateSession(ctx, db.CreateSessionParams{
		UserID:     pgtype.UUID{Bytes: uid, Valid: true},
		TokenHash:  hashOf("expired-token"),
		ExpiresAt:  pgtype.Timestamptz{Time: time.Now().Add(-time.Hour), Valid: true},
		LastSeenAt: pgtype.Timestamptz{Time: time.Now().Add(-2 * time.Hour), Valid: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(ctx, []byte("expired-token")); err == nil {
		t.Error("expired session should fail")
	}
	// Soft-deleted, not hard-deleted.
	live, err := q.GetSessionByHash(ctx, hashOf("expired-token"))
	if err == nil {
		t.Errorf("expired session should be revoked, still live: %+v", live)
	}
	_ = row
}

// RevokeAllExcept keeps one session and drops the rest; the zero UUID
// revokes everything.
func TestRevokeAllExcept(t *testing.T) {
	svc, q, ctx := newAuth(t)
	uid := createUser(t, q, ctx, "cat@example.com", "cat", false)

	tokens := make([][]byte, 3)
	var keep uuid.UUID
	for i := range tokens {
		tok, sess, err := svc.CreateSession(ctx, uid, "", netip.Addr{})
		if err != nil {
			t.Fatal(err)
		}
		tokens[i] = tok
		if i == 0 {
			keep = sess.ID
		}
	}

	if err := svc.RevokeAllExcept(ctx, uid, keep); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(ctx, tokens[0]); err != nil {
		t.Errorf("kept session should survive: %v", err)
	}
	for i := 1; i < 3; i++ {
		if _, err := svc.Authenticate(ctx, tokens[i]); err == nil {
			t.Errorf("session %d should be revoked", i)
		}
	}

	if err := svc.RevokeAllExcept(ctx, uid, uuid.Nil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(ctx, tokens[0]); err == nil {
		t.Error("zero UUID should revoke all")
	}
}

// last_seen_at slides at most once per 5 minutes.
func TestSlidingLastSeen(t *testing.T) {
	svc, q, ctx := newAuth(t)
	uid := createUser(t, q, ctx, "dog@example.com", "dog", false)

	// A session last seen 10 minutes ago.
	_, err := q.CreateSession(ctx, db.CreateSessionParams{
		UserID:     pgtype.UUID{Bytes: uid, Valid: true},
		TokenHash:  hashOf("sliding-session"),
		ExpiresAt:  pgtype.Timestamptz{Time: time.Now().Add(24 * time.Hour), Valid: true},
		LastSeenAt: pgtype.Timestamptz{Time: time.Now().Add(-10 * time.Minute), Valid: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	before, err := q.GetSessionByHash(ctx, hashOf("sliding-session"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(ctx, []byte("sliding-session")); err != nil {
		t.Fatal(err)
	}
	after, err := q.GetSessionByHash(ctx, hashOf("sliding-session"))
	if err != nil {
		t.Fatal(err)
	}
	if !after.LastSeenAt.Time.After(before.LastSeenAt.Time) {
		t.Error("last_seen_at should have been refreshed")
	}

	// A second authenticate right after must not write again: backdate by
	// only 1 minute is still < 5, so no refresh; backdate 10 minutes and
	// it refreshes.
	mid, err := q.GetSessionByHash(ctx, hashOf("sliding-session"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(ctx, []byte("sliding-session")); err != nil {
		t.Fatal(err)
	}
	again, err := q.GetSessionByHash(ctx, hashOf("sliding-session"))
	if err != nil {
		t.Fatal(err)
	}
	if !again.LastSeenAt.Time.Equal(mid.LastSeenAt.Time) {
		t.Error("second authenticate within 5 minutes should not write")
	}
}

// RequireAuth rejects a disabled user with 401 and revokes their session.
func TestMiddlewareRejectsDisabledUser(t *testing.T) {
	svc, q, ctx := newAuth(t)
	uid := createUser(t, q, ctx, "dis@example.com", "dis", true)

	token, _, err := svc.CreateSession(ctx, uid, "", netip.Addr{})
	if err != nil {
		t.Fatal(err)
	}
	authn := auth.NewAuthenticator(svc)
	called := false
	srv := httptest.NewServer(authn.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	})))
	t.Cleanup(srv.Close)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: base64.RawURLEncoding.EncodeToString(token)})
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", resp.StatusCode)
	}
	if called {
		t.Error("handler must not run for a disabled user")
	}

	// The session is revoked on the way out.
	if _, err := svc.Authenticate(ctx, token); err == nil {
		t.Error("disabled user's session should be revoked")
	}
}

// A valid session passes RequireAuth and lands the user in the context.
func TestMiddlewareAcceptsEnabledUser(t *testing.T) {
	svc, q, ctx := newAuth(t)
	uid := createUser(t, q, ctx, "en@example.com", "en", false)

	token, _, err := svc.CreateSession(ctx, uid, "", netip.Addr{})
	if err != nil {
		t.Fatal(err)
	}
	authn := auth.NewAuthenticator(svc)
	var got auth.User
	srv := httptest.NewServer(authn.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, _ = auth.UserFrom(r.Context())
		w.WriteHeader(http.StatusOK)
	})))
	t.Cleanup(srv.Close)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: base64.RawURLEncoding.EncodeToString(token)})
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
	if got.ID != uid || got.Username != "en" || got.Role != ref.UserRoleMember {
		t.Errorf("user in ctx = %+v", got)
	}
}

// hashOf is what the service stores for a raw token.
func hashOf(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// Sessions slide: using one moves expires_at to a full lifetime from now
// (api.md §1.5).
func TestSessionExpirySlides(t *testing.T) {
	svc, q, ctx := newAuth(t)
	uid := createUser(t, q, ctx, "ann@example.com", "ann", false)

	token, err := auth.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(token)
	seen := time.Now().Add(-10 * time.Minute)
	if _, err := q.CreateSession(ctx, db.CreateSessionParams{
		UserID:     pgtype.UUID{Bytes: uid, Valid: true},
		TokenHash:  hash[:],
		ExpiresAt:  pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true},
		LastSeenAt: pgtype.Timestamptz{Time: seen, Valid: true},
	}); err != nil {
		t.Fatal(err)
	}

	sess, err := svc.Authenticate(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	row, err := q.GetSessionByHash(ctx, hash[:])
	if err != nil {
		t.Fatal(err)
	}
	want := time.Now().AddDate(0, 0, 30)
	if d := row.ExpiresAt.Time.Sub(want); d < -time.Minute || d > time.Minute {
		t.Errorf("expires_at = %v, want about %v", row.ExpiresAt.Time, want)
	}
	if !sess.ExpiresAt.Equal(row.ExpiresAt.Time) {
		t.Errorf("returned expiry %v, stored %v", sess.ExpiresAt, row.ExpiresAt.Time)
	}
}

// The browser must keep the cookie while the server-side expiry slides.
func TestSessionCookieOutlivesSlidingSession(t *testing.T) {
	c := auth.SessionCookie(make([]byte, auth.SessionTokenLen), false)
	if c.Expires.Before(time.Now().AddDate(0, 0, 399)) {
		t.Errorf("cookie expires %v, want the 400-day browser maximum", c.Expires)
	}
}
