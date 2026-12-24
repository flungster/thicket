//go:build integration

package share_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/share"
)

// TestConcurrentShareUpdates: a password-only update racing an expiry-only
// one must keep both changes (R5-F17). Without a row lock each update merges
// from values read before the other's write, so whichever commits second
// restores a stale password hash or expiry; with the share row locked for the
// whole update the second waits and merges from that instead.
func TestConcurrentShareUpdates(t *testing.T) {
	h := newHarness(t)

	published := h.publish(t, h.pageID, map[string]any{
		"password":  "correct horse battery",
		"expiresAt": time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339),
	})

	svc := share.New(h.pool)
	actor := auth.User{ID: uuid.MustParse(h.userID), Username: "owner", Role: ref.UserRoleMember}
	shareID := uuid.MustParse(published["id"].(string))

	password := "horse battery correct"

	results := make(chan error, 2)

	go func() {
		_, err := svc.Update(context.Background(), actor, shareID,
			share.UpdateInput{Password: &password})

		results <- err
	}()

	go func() {
		_, err := svc.Update(context.Background(), actor, shareID,
			share.UpdateInput{ClearExpiry: true})

		results <- err
	}()

	for range 2 {
		if err := <-results; err != nil {
			t.Fatalf("update: %v", err)
		}
	}

	var passwordSet, expirySet bool

	if err := h.pool.QueryRow(context.Background(),
		`SELECT password_hash IS NOT NULL, expires_at IS NOT NULL FROM shares WHERE id = $1`,
		shareID).Scan(&passwordSet, &expirySet); err != nil {
		t.Fatal(err)
	}

	if !passwordSet || expirySet {
		t.Errorf("after both updates: password=%v expiry=%v, want set/null",
			passwordSet, expirySet)
	}

	if items := h.listShares(t, h.pageID, h.ownerJar); len(items) != 1 {
		t.Errorf("shares listed = %d, want 1", len(items))
	}
}
