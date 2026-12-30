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

// TestBeforeUpgradeReusesState takes one backup per app version: a restart
// of the same version with pending migrations must reuse the recorded
// backup, while a new version takes its own (R8-F11).
func TestBeforeUpgradeReusesState(t *testing.T) {
	e := newUpgradeEnv(t)
	e.exec(`CREATE TABLE schema_migrations (version varchar(255) PRIMARY KEY, applied_at timestamptz DEFAULT now());
		INSERT INTO schema_migrations (version) VALUES ('20200101000000'), ('20261229155227');`)
	fs := upgradeFS("20250101000000_extra.sql")

	info, taken, err := BeforeUpgrade(e.ctx, e.dbURL("thicket"), e.DataDir, "v9.9.9-test", fs)
	if err != nil || !taken {
		t.Fatalf("first run: taken=%v, %v; want a backup", taken, err)
	}

	statePath := filepath.Join(e.DataDir, upgradeStateFileName)
	st, rerr := readUpgradeState(e.DataDir)
	if rerr != nil || st == nil {
		t.Fatalf("state file missing: %+v, %v", st, rerr)
	} else if st.AppVersion != "v9.9.9-test" || st.BackupName != info.Name {
		t.Errorf("state = %+v, want version v9.9.9-test and %s", st, info.Name)
	}

	if _, taken, err := BeforeUpgrade(e.ctx, e.dbURL("thicket"), e.DataDir, "v9.9.9-test", fs); err != nil {
		t.Fatalf("second run: %v", err)
	} else if taken {
		t.Error("the same version took another backup")
	}

	items, err := List(Dir(e.DataDir))
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("backups = %d, want still one", len(items))
	}

	if _, taken, err := BeforeUpgrade(e.ctx, e.dbURL("thicket"), e.DataDir, "v9.10.0-test", fs); err != nil || !taken {
		t.Fatalf("new version: taken=%v, %v; want a fresh backup", taken, err)
	}
	if _, statErr := os.Stat(statePath); statErr != nil {
		t.Errorf("state file missing after the new backup: %v", statErr)
	}
	if st, _ = readUpgradeState(e.DataDir); st == nil || st.AppVersion != "v9.10.0-test" {
		t.Errorf("state = %+v, want version v9.10.0-test", st)
	}

	items, err = List(Dir(e.DataDir))
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("backups = %d, want two", len(items))
	}

	// Nothing pending: the state is stale and must go.
	if _, taken, err := BeforeUpgrade(e.ctx, e.dbURL("thicket"), e.DataDir, "v9.10.0-test", upgradeFS("20261229155227_contract.sql")); err != nil || taken {
		t.Fatalf("nothing pending: taken=%v, %v; want a no-op", taken, err)
	}
	if _, statErr := os.Stat(statePath); !os.IsNotExist(statErr) {
		t.Errorf("state file still present after a no-op: %v", statErr)
	}

	// A successful migration removes it too.
	if werr := writeUpgradeState(e.DataDir, &upgradeState{AppVersion: "v9.10.0-test", BackupName: items[1].Name}); werr != nil {
		t.Fatal(werr)
	}
	RemoveUpgradeState(e.DataDir)
	if _, statErr := os.Stat(statePath); !os.IsNotExist(statErr) {
		t.Errorf("state file still present after RemoveUpgradeState: %v", statErr)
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
