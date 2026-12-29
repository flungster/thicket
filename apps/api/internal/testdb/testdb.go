// Package testdb provides integration tests with real Postgres: one shared
// postgres:18 container (testcontainers), one migrated template database per
// package run, and a fresh database cloned from the template per test
// (implementation-plan M0-T07).
package testdb

import (
	"context"
	"fmt"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amacneil/dbmate/v2/pkg/dbmate"
	_ "github.com/amacneil/dbmate/v2/pkg/driver/postgres" // postgres:// scheme
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	thicketdb "github.com/flungster/thicket/db"
)

const templateName = "thicket_template"

var (
	once      sync.Once
	shared    *Handle
	sharedErr error
	seq       atomic.Int64
)

// Handle is the shared container plus its migrated template database.
type Handle struct {
	host string
	port string
}

// Setup starts the shared container on first call (migrating the template
// database) and returns the handle. Tests then call NewDB for isolation.
func Setup(ctx context.Context, t testing.TB) *Handle {
	t.Helper()
	once.Do(func() { shared, sharedErr = start(ctx) })
	if sharedErr != nil {
		t.Fatalf("testdb: %v", sharedErr)
	}
	return shared
}

func start(ctx context.Context) (*Handle, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()

	req := testcontainers.ContainerRequest{
		Image:        "postgres:18",
		ExposedPorts: []string{"5432/tcp"},
		Env: map[string]string{
			"POSTGRES_USER":     "thicket",
			"POSTGRES_PASSWORD": "thicket",
		},
		WaitingFor: wait.ForExec([]string{"pg_isready", "-U", "thicket", "-d", "postgres"}).
			WithStartupTimeout(2 * time.Minute),
	}
	c, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: req,
		Started:          true,
	})
	if err != nil {
		return nil, fmt.Errorf("start postgres: %w", err)
	}
	host, err := c.Host(ctx)
	if err != nil {
		return nil, err
	}
	port, err := c.MappedPort(ctx, "5432")
	if err != nil {
		return nil, err
	}
	h := &Handle{host: host, port: port.Port()}

	// Create and migrate the template database in one step.
	m := dbmate.New(mustURL(h, templateName))
	m.FS = thicketdb.Migrations
	m.MigrationsDir = []string{"migrations"}
	m.UseMigrationLock = true
	m.WaitBefore = true
	m.WaitTimeout = 60 * time.Second
	m.AutoDumpSchema = false // the dump would land in the package's cwd (db/schema.sql)
	if err := m.CreateAndMigrate(); err != nil {
		return nil, fmt.Errorf("migrate template: %w", err)
	}
	return h, nil
}

func mustURL(h *Handle, database string) *url.URL {
	u, err := url.Parse(fmt.Sprintf("postgres://thicket:thicket@%s:%s/%s?sslmode=disable", h.host, h.port, database))
	if err != nil {
		panic(err)
	}
	return u
}

// NewDB creates a database cloned from the template, returns a pool for it
// and drops it when the test finishes.
func (h *Handle) NewDB(ctx context.Context, t testing.TB) *pgxpool.Pool {
	t.Helper()
	name := fmt.Sprintf("thicket_test_%d", seq.Add(1))

	admin, err := pgx.Connect(ctx, mustString(mustURL(h, "postgres")))
	if err != nil {
		t.Fatalf("testdb admin connect: %v", err)
	}
	defer func() { _ = admin.Close(ctx) }()
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()+" TEMPLATE "+pgx.Identifier{templateName}.Sanitize()); err != nil {
		t.Fatalf("create clone %s: %v", name, err)
	}
	t.Cleanup(func() { //nolint:contextcheck // the test's context may be cancelled by now
		dropCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, _ = admin.Exec(dropCtx, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)")
	})

	pool, err := pgxpool.New(ctx, mustString(mustURL(h, name)))
	if err != nil {
		t.Fatalf("pool %s: %v", name, err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func mustString(u *url.URL) string { return u.String() }
