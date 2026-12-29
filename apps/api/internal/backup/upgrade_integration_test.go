//go:build integration

package backup

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5"
)

// upgradeFS is the embedded set plus one extra migration, so a fully
// migrated database looks like it has something pending.
func upgradeFS(extra string) fstest.MapFS {
	return fstest.MapFS{
		"migrations/20200101000000_first.sql":    &fstest.MapFile{Data: []byte("-- migrate:up\nSELECT 1;\n-- migrate:down\nSELECT 1;\n")},
		"migrations/" + extra:                    &fstest.MapFile{Data: []byte("-- migrate:up\nSELECT 1;\n-- migrate:down\nSELECT 1;\n")},
		"migrations/20261229155227_contract.sql": &fstest.MapFile{Data: []byte("-- migrate:up\nSELECT 1;\n-- migrate:down\nSELECT 1;\n")},
	}
}

// TestBeforeUpgradePending takes the backup when migrations are pending on
// a database with applied migrations (M7-T01c).
func TestBeforeUpgradePending(t *testing.T) {
	e := newUpgradeEnv(t)
	// Mark two versions applied and leave the third pending.
	e.exec(`CREATE TABLE schema_migrations (version varchar(255) PRIMARY KEY, applied_at timestamptz DEFAULT now());
		INSERT INTO schema_migrations (version) VALUES ('20200101000000'), ('20261229155227');`)

	info, taken, err := BeforeUpgrade(e.ctx, e.dbURL("thicket"), e.DataDir, "v9.9.9-test", upgradeFS("20250101000000_extra.sql"))
	if err != nil {
		t.Fatalf("BeforeUpgrade: %v", err)
	}
	if !taken {
		t.Fatal("no backup taken with a pending migration")
	}
	if info.Kind != KindPreUpgrade {
		t.Errorf("kind = %q, want pre-upgrade", info.Kind)
	}
	if _, err := os.Stat(filepath.Join(Dir(e.DataDir), info.Name)); err != nil {
		t.Errorf("backup file missing: %v", err)
	}
}

// TestBeforeUpgradeNoBackup covers the two no-op cases: a fresh database
// and a database with nothing pending.
func TestBeforeUpgradeNoBackup(t *testing.T) {
	t.Run("fresh database", func(t *testing.T) {
		e := newUpgradeEnv(t)
		if _, _, err := e.Container.Exec(e.ctx, []string{"psql", "-U", "thicket", "-d", "postgres", "-c", "CREATE DATABASE fresh"}); err != nil {
			t.Fatal(err)
		}
		_, taken, err := BeforeUpgrade(e.ctx, e.dbURL("fresh"), e.DataDir, "v9.9.9-test", upgradeFS("20250101000000_extra.sql"))
		if err != nil {
			t.Fatalf("BeforeUpgrade: %v", err)
		}
		if taken {
			t.Error("a fresh database took a backup")
		}
	})

	t.Run("nothing pending", func(t *testing.T) {
		e := newUpgradeEnv(t)
		e.exec(`CREATE TABLE schema_migrations (version varchar(255) PRIMARY KEY, applied_at timestamptz DEFAULT now());
			INSERT INTO schema_migrations (version) VALUES ('20200101000000'), ('20261229155227');`)
		// The FS matches exactly: no pending migration.
		fs := upgradeFS("20261229155227_contract.sql")
		_, taken, err := BeforeUpgrade(e.ctx, e.dbURL("thicket"), e.DataDir, "v9.9.9-test", fs)
		if err != nil {
			t.Fatalf("BeforeUpgrade: %v", err)
		}
		if taken {
			t.Error("a fully migrated database took a backup")
		}
	})
}

// TestBeforeUpgradeFailureFails proves a failing backup surfaces as an
// error, so the callers (migrate and serve) stop before migrating.
func TestBeforeUpgradeFailureFails(t *testing.T) {
	e := newUpgradeEnv(t)
	e.exec(`CREATE TABLE schema_migrations (version varchar(255) PRIMARY KEY, applied_at timestamptz DEFAULT now());
		INSERT INTO schema_migrations (version) VALUES ('20200101000000');`)

	// A read-only parent makes Create fail when it mkdirs the backup folder.
	root := t.TempDir()
	locked := filepath.Join(root, "locked")
	if err := os.MkdirAll(locked, 0o500); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(locked, 0o700) }()

	_, taken, err := BeforeUpgrade(e.ctx, e.dbURL("thicket"), locked, "v9.9.9-test", upgradeFS("20250101000000_extra.sql"))
	if err == nil {
		t.Fatal("a failing backup did not error")
	}
	if taken {
		t.Error("taken=true despite the failure")
	}
}

// newUpgradeEnv starts a container with an empty thicket database and a
// data directory; migrations are faked per test so "pending" is controllable.
func newUpgradeEnv(t *testing.T) *restoreEnv {
	t.Helper()
	e := newRestoreEnv(t)
	// newRestoreEnv migrates and seeds for the restore tests; the upgrade
	// tests control the migration state themselves, so drop it all.
	conn, err := pgx.Connect(e.ctx, e.dbURL("postgres"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(e.ctx, `DROP DATABASE thicket`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(e.ctx, `CREATE DATABASE thicket`); err != nil {
		t.Fatal(err)
	}
	_ = conn.Close(e.ctx)
	return e
}

// exec runs one SQL statement batch against the thicket database.
func (e *restoreEnv) exec(sql string) {
	e.t.Helper()
	conn, err := pgx.Connect(e.ctx, e.dbURL("thicket"))
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	if _, err := conn.Exec(e.ctx, sql); err != nil {
		e.t.Fatalf("exec: %v", err)
	}
}
