//go:build integration

package backup

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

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

// TestBeforeUpgradeRetryTakesBackup takes a backup on every attempt: after a
// failed upgrade and a rollback, the same version retries over data that no
// earlier backup holds (R8-F45).
func TestBeforeUpgradeRetryTakesBackup(t *testing.T) {
	e := newUpgradeEnv(t)
	e.exec(`CREATE TABLE schema_migrations (version varchar(255) PRIMARY KEY, applied_at timestamptz DEFAULT now());
		INSERT INTO schema_migrations (version) VALUES ('20200101000000'), ('20261229155227');`)
	fs := upgradeFS("20250101000000_extra.sql")

	for attempt := 1; attempt <= 2; attempt++ {
		info := e.beforeUpgrade("v9.9.9-test", fs)
		st, err := readUpgradeState(e.DataDir)
		if err != nil || st == nil || st.BackupName != info.Name {
			t.Fatalf("attempt %d: state = %+v, %v; want %s protected", attempt, st, err, info.Name)
		}
	}

	// Nothing pending: the state is stale and must go.
	statePath := filepath.Join(e.DataDir, upgradeStateFileName)
	if _, taken, err := BeforeUpgrade(e.ctx, e.dbURL("thicket"), e.DataDir, "v9.9.9-test", upgradeFS("20261229155227_contract.sql")); err != nil || taken {
		t.Fatalf("nothing pending: taken=%v, %v; want a no-op", taken, err)
	}
	if _, err := os.Stat(statePath); !os.IsNotExist(err) {
		t.Errorf("state file still present after a no-op: %v", err)
	}
}

// TestBeforeUpgradeKeepsUnmigratedBackup keeps the last backup taken before
// any migration of a failing upgrade ran, however often the server restarts
// and even when a newer version takes over (R8-F11, R8-F45).
func TestBeforeUpgradeKeepsUnmigratedBackup(t *testing.T) {
	e := newUpgradeEnv(t)
	e.exec(`CREATE TABLE schema_migrations (version varchar(255) PRIMARY KEY, applied_at timestamptz DEFAULT now());
		INSERT INTO schema_migrations (version) VALUES ('20200101000000');`)
	fs := upgradeFS("20270101000000_extra.sql")

	unmigrated := e.beforeUpgrade("v9.9.9-test", fs)
	// One pending migration applies, the next fails.
	e.exec(`INSERT INTO schema_migrations (version) VALUES ('20261229155227')`)
	var newest Info
	for _, version := range []string{"v9.9.9-test", "v9.9.9-test", "v9.9.9-test", "v9.10.0-test", "v9.10.0-test"} {
		time.Sleep(time.Second) // names, and so their order, carry whole seconds
		newest = e.beforeUpgrade(version, fs)
	}

	items, err := List(Dir(e.DataDir))
	if err != nil {
		t.Fatal(err)
	}
	kept := map[string]bool{}
	for _, it := range items {
		kept[it.Name] = true
	}
	if len(items) != 4 || !kept[unmigrated.Name] || !kept[newest.Name] {
		t.Errorf("kept %v; want the newest three and %s", kept, unmigrated.Name)
	}
}

// beforeUpgrade runs BeforeUpgrade and fails the test unless it took a backup.
func (e *restoreEnv) beforeUpgrade(appVersion string, migrations fstest.MapFS) Info {
	e.t.Helper()
	info, taken, err := BeforeUpgrade(e.ctx, e.dbURL("thicket"), e.DataDir, appVersion, migrations)
	if err != nil || !taken {
		e.t.Fatalf("BeforeUpgrade: taken=%v, %v; want a backup", taken, err)
	}
	return info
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
