//go:build integration

package setting_test

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/setting"
	"github.com/flungster/thicket/apps/api/internal/testdb"
)

func newService(t *testing.T) (*setting.Service, context.Context) {
	t.Helper()
	ctx := context.Background()
	h := testdb.Setup(ctx, t)
	pool := h.NewDB(ctx, t)
	return setting.New(db.New(pool)), ctx
}

// Defaults are returned when no row exists.
func TestDefaults(t *testing.T) {
	svc, ctx := newService(t)

	name, err := svc.GetString(ctx, "workspace.name")
	if err != nil || name != "Thicket" {
		t.Errorf("workspace.name = %q, %v", name, err)
	}
	days, err := svc.GetInt(ctx, "auth.session_days")
	if err != nil || days != 30 {
		t.Errorf("auth.session_days = %d, %v", days, err)
	}
	mode, err := svc.GetString(ctx, "auth.signup_mode")
	if err != nil || mode != "INVITE_ONLY" {
		t.Errorf("auth.signup_mode = %q, %v", mode, err)
	}
	enabled, err := svc.GetBool(ctx, "backup.enabled")
	if err != nil || !enabled {
		t.Errorf("backup.enabled = %v, %v", enabled, err)
	}
	if _, err := svc.GetString(ctx, "nope.nope"); err == nil {
		t.Error("unknown key should fail")
	}
}

// Upsert writes a row that later reads pick up.
func TestSetThenGet(t *testing.T) {
	svc, ctx := newService(t)

	if err := svc.Set(ctx, "retention.trash_days", 45); err != nil {
		t.Fatal(err)
	}
	days, err := svc.GetInt(ctx, "retention.trash_days")
	if err != nil || days != 45 {
		t.Errorf("after Set: %d, %v", days, err)
	}
	// Second write updates in place (no duplicate rows).
	if err := svc.Set(ctx, "retention.trash_days", 60); err != nil {
		t.Fatal(err)
	}
	days, _ = svc.GetInt(ctx, "retention.trash_days")
	if days != 60 {
		t.Errorf("after second Set: %d", days)
	}
	items, err := svc.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var found int
	for _, it := range items {
		if it.Key == "retention.trash_days" {
			found++
		}
	}
	if found != 1 {
		t.Errorf("expected exactly one row, found %d", found)
	}
}

// Validation errors per configuration.md §2.
func TestValidation(t *testing.T) {
	svc, ctx := newService(t)

	bad := []struct {
		key   string
		value any
	}{
		{"auth.session_days", 0},
		{"auth.session_days", 366},
		{"retention.trash_days", -1},
		{"retention.purge_time", "25:00"},
		{"workspace.name", ""},
		{"workspace.name", strings.Repeat("x", 101)},
		{"auth.signup_mode", "NOPE"},
		{"backup.keep", 0},
		{"unknown.key", 1},
	}
	for _, tc := range bad {
		if err := svc.Set(ctx, tc.key, tc.value); err == nil {
			t.Errorf("Set(%q, %v) should fail", tc.key, tc.value)
		}
	}
	// 0 is valid where the spec says "0 = never".
	if err := svc.Set(ctx, "retention.trash_days", 0); err != nil {
		t.Errorf("trash_days 0 should be valid: %v", err)
	}
}

// Secrets are generated on first start and never listed.
// updates.last_check is internal: written by the update check, never
// returned by the settings API and never accepted by a PATCH (configuration
// .md §2).
func TestInternalKeyNotExposed(t *testing.T) {
	ctx := context.Background()
	h := testdb.Setup(ctx, t)
	pool := h.NewDB(ctx, t)
	svc := setting.New(db.New(pool))
	q := db.New(pool)

	// The updates package writes the cache row directly.
	if err := q.UpsertSetting(ctx, db.UpsertSettingParams{
		Key:   "updates.last_check",
		Value: []byte(`{"checkedAt":"2026-01-01T00:00:00Z","latest":"v9.9.9"}`),
	}); err != nil {
		t.Fatal(err)
	}

	effective, err := svc.Effective(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, leaked := effective["updates.last_check"]; leaked {
		t.Error("Effective returned the internal updates.last_check key")
	}
	if _, missing := effective["updates.check_enabled"]; !missing {
		t.Error("updates.check_enabled missing from Effective")
	}

	// A PATCH naming it fails as an unknown key.
	if err := svc.SetMany(ctx, map[string]any{"updates.last_check": "x"}); err == nil {
		t.Error("SetMany accepted the internal key")
	}
}

func TestSecrets(t *testing.T) {
	ctx := context.Background()
	h := testdb.Setup(ctx, t)
	pool := h.NewDB(ctx, t)
	svc := setting.New(db.New(pool))

	if err := svc.EnsureSecrets(ctx); err != nil {
		t.Fatal(err)
	}
	// Idempotent: no error, no second row.
	if err := svc.EnsureSecrets(ctx); err != nil {
		t.Fatal(err)
	}

	items, err := svc.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if strings.HasPrefix(it.Key, "secret.") {
			t.Errorf("List returned secret %q", it.Key)
		}
	}

	// The pepper exists as a row of 32 random bytes, base64-encoded.
	row, err := db.New(pool).GetSetting(ctx, setting.SecretSessionPepper)
	if err != nil {
		t.Fatalf("pepper row missing: %v", err)
	}
	decoded, err := base64.StdEncoding.DecodeString(string(unquoteJSON(row.Value)))
	if err != nil {
		t.Fatalf("pepper is not base64: %v", err)
	}
	if len(decoded) != 32 {
		t.Errorf("pepper decodes to %d bytes, want 32", len(decoded))
	}
}

// unquoteJSON strips the JSON string quotes from a jsonb value.
func unquoteJSON(b []byte) []byte {
	s := strings.TrimSpace(string(b))
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return []byte(s[1 : len(s)-1])
	}
	return []byte(s)
}
