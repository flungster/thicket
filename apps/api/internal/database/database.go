// Package database owns the pgx pool, startup migration and the readiness
// flag behind /readyz (specs/api.md §2.1, ADR-0007).
package database

import (
	"context"
	"fmt"
	"io/fs"
	"net/url"
	"sync/atomic"
	"time"

	"github.com/amacneil/dbmate/v2/pkg/dbmate"
	_ "github.com/amacneil/dbmate/v2/pkg/driver/postgres" // registers the postgres:// scheme
	"github.com/jackc/pgx/v5/pgxpool"
)

// maxWait bounds the startup connection retry so a compose restart of the db
// service does not kill the API container.
const maxWait = 60 * time.Second

// DB wraps the pool plus the migration state.
type DB struct {
	pool       *pgxpool.Pool
	url        *url.URL
	migrations fs.FS
	ready      atomic.Bool
}

// Connect opens the pool, waiting for the database with exponential backoff
// up to maxWait. migrationsFS must contain a "migrations" directory (the db
// package's embed.FS does).
func Connect(ctx context.Context, databaseURL string, migrationsFS fs.FS) (*DB, error) {
	u, err := url.Parse(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	db := &DB{url: u, migrations: migrationsFS}

	deadline := time.Now().Add(maxWait)
	delay := 250 * time.Millisecond
	var lastErr error
	for {
		cfg, perr := pgxpool.ParseConfig(databaseURL)
		if perr != nil {
			return nil, fmt.Errorf("parse DATABASE_URL: %w", perr)
		}
		pool, perr := pgxpool.NewWithConfig(ctx, cfg)
		if perr == nil {
			pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			perr = pool.Ping(pingCtx)
			cancel()
		}
		if perr == nil {
			db.pool = pool
			db.ready.Store(true)
			return db, nil
		}
		lastErr = perr
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("database not reachable within %s: %w", maxWait, lastErr)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay):
		}
		delay *= 2
		if delay > 5*time.Second {
			delay = 5 * time.Second // deliberate: cap the backoff
		}
	}
}

// Migrate applies the embedded migrations under dbmate's advisory lock
// (ADR-0007).
func (db *DB) Migrate() error {
	if err := db.mate().Migrate(); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}
	return nil
}

// MigrationsPending reports how many embedded migrations are not yet applied.
func (db *DB) MigrationsPending() (int, error) {
	n, err := db.mate().Status(true)
	if err != nil {
		return 0, fmt.Errorf("migration status: %w", err)
	}
	return n, nil
}

func (db *DB) mate() *dbmate.DB {
	m := dbmate.New(db.url)
	m.FS = db.migrations
	m.MigrationsDir = []string{"migrations"}
	m.UseMigrationLock = true // dbmate's advisory lock: concurrent instances wait
	m.MigrationLockTimeout = maxWait
	m.WaitBefore = true
	m.WaitTimeout = maxWait
	m.Log = discardWriter{}
	return m
}

// Ready reports DB reachable (and, when AutoMigrate ran, migrations applied).
func (db *DB) Ready() bool { return db.ready.Load() }

// Pool returns the underlying pgx pool for the domain services.
func (db *DB) Pool() *pgxpool.Pool { return db.pool }

// SetReady overrides the readiness flag; used when THICKET_AUTO_MIGRATE is
// off and migrations were applied out of band.
func (db *DB) SetReady(ready bool) { db.ready.Store(ready) }

// Close releases the pool.
func (db *DB) Close() {
	if db.pool != nil {
		db.pool.Close()
	}
	db.ready.Store(false)
}

type discardWriter struct{}

func (discardWriter) Write(p []byte) (int, error) { return len(p), nil }
