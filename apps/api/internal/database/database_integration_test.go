//go:build integration

package database_test

import (
	"context"
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5"

	thicketdb "github.com/flungster/thicket/db"

	"github.com/flungster/thicket/apps/api/internal/database"
	"github.com/flungster/thicket/apps/api/internal/testdb"
)

// Ready follows the database: it goes false when Postgres stops answering
// (api.md §2.1).
func TestReadyNeedsAReachableDatabase(t *testing.T) {
	ctx := context.Background()
	h := testdb.Setup(ctx, t)
	cfg := h.NewDB(ctx, t).Config().ConnConfig.Copy()
	db, err := database.Connect(ctx, cfg.ConnString(), thicketdb.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if !db.Ready() {
		t.Fatal("not ready against a migrated database")
	}

	name := cfg.Database
	cfg.Database = "postgres"
	admin, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close(ctx) })
	for _, sql := range []string{
		"ALTER DATABASE " + pgx.Identifier{name}.Sanitize() + " ALLOW_CONNECTIONS false",
		"SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = '" + name + "'",
	} {
		if _, err := admin.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	if db.Ready() {
		t.Error("ready with the database refusing connections")
	}
}

// Ready stays false while an embedded migration is not applied, and turns
// true once it is.
func TestReadyNeedsMigrations(t *testing.T) {
	ctx := context.Background()
	h := testdb.Setup(ctx, t)
	dsn := h.NewDB(ctx, t).Config().ConnString()

	next := fstest.MapFS{}
	names, err := fs.Glob(thicketdb.Migrations, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		data, err := fs.ReadFile(thicketdb.Migrations, name)
		if err != nil {
			t.Fatal(err)
		}
		next[name] = &fstest.MapFile{Data: data}
	}
	next["migrations/29990101000000_next.sql"] = &fstest.MapFile{
		Data: []byte("-- migrate:up\nSELECT 1;\n-- migrate:down\n"),
	}
	db, err := database.Connect(ctx, dsn, next)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if db.Ready() {
		t.Fatal("ready with a pending migration")
	}
	if err := db.Migrate(); err != nil {
		t.Fatal(err)
	}
	if !db.Ready() {
		t.Error("not ready after migrating")
	}
}
