//go:build integration

package upgrade

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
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

const dbName = "thicket_fixture"

// repoRoot walks up from the test's working directory to the checkout root.
func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "db", "migrations")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("db/migrations not found above the test directory")
		}
		dir = parent
	}
}

func TestUpgradeFixtures(t *testing.T) {
	root := repoRoot(t)
	files, err := filepath.Glob(filepath.Join(root, "db", "fixtures", "*.sql.gz"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no fixtures in db/fixtures; run 'make fixture TAG=v0.6.0'")
	}
	sort.Strings(files)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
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
		t.Fatalf("start postgres: %v", err)
	}
	t.Cleanup(func() { _ = c.Terminate(context.Background()) })

	host, err := c.Host(ctx)
	if err != nil {
		t.Fatal(err)
	}
	port, err := c.MappedPort(ctx, "5432")
	if err != nil {
		t.Fatal(err)
	}
	base := fmt.Sprintf("postgres://thicket:thicket@%s:%s", host, port.Port())

	for _, file := range files {
		tag := strings.TrimSuffix(filepath.Base(file), ".sql.gz")
		t.Run(tag, func(t *testing.T) {
			runFixture(t, ctx, c, base, file, tag)
		})
	}
}

func runFixture(t *testing.T, ctx context.Context, c testcontainers.Container, base, file, tag string) {
	t.Helper()

	// The container's pg_isready can pass while the entrypoint's temporary
	// server still runs, so retry the admin connect briefly.
	var admin *pgx.Conn
	deadline := time.Now().Add(60 * time.Second)
	for {
		var err error
		admin, err = pgx.Connect(ctx, dbURL(base, "postgres"))
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("admin connect: %v", err)
		}
		time.Sleep(time.Second)
	}
	defer func() { _ = admin.Close(ctx) }()
	if _, err := admin.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{dbName}.Sanitize()+" WITH (FORCE)"); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{dbName}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { //nolint:contextcheck // the container is gone with the test
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, _ = admin.Exec(cleanupCtx, "DROP DATABASE IF EXISTS "+pgx.Identifier{dbName}.Sanitize()+" WITH (FORCE)")
	})

	// Restore the fixture dump with the container's own psql.
	if err := c.CopyFileToContainer(ctx, file, "/tmp/fixture.sql.gz", 0o644); err != nil {
		t.Fatalf("copy fixture into the container: %v", err)
	}
	code, out, err := c.Exec(ctx, []string{"sh", "-c",
		"gunzip -c /tmp/fixture.sql.gz | psql -U thicket -d " + dbName + " -v ON_ERROR_STOP=1 -q"})
	if err != nil {
		t.Fatalf("restore exec: %v", err)
	}
	if code != 0 {
		text, _ := io.ReadAll(out)
		t.Fatalf("restore failed (exit %d):\n%s", code, text)
	}

	// Migrate to HEAD's migrations, exactly the production upgrade path.
	// The database already exists (the restore needs it), so this only
	// migrates.
	m := dbmate.New(mustURL(dbURL(base, dbName)))
	m.FS = thicketdb.Migrations
	m.MigrationsDir = []string{"migrations"}
	m.UseMigrationLock = true
	m.WaitBefore = true
	m.WaitTimeout = 60 * time.Second
	m.AutoDumpSchema = false // the dump would land in the package's cwd (db/schema.sql)
	if err := m.CreateAndMigrate(); err != nil {
		t.Fatalf("migrate to HEAD: %v", err)
	}

	pool, err := pgxpool.New(ctx, dbURL(base, dbName))
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	defer pool.Close()
	checkSeed(t, ctx, pool, tag)
}

func checkSeed(t *testing.T, ctx context.Context, pool *pgxpool.Pool, tag string) {
	t.Helper()
	count := func(query string, args ...any) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, query, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %s: %v", tag, query, err)
		}
		return n
	}

	// The seed's guarantees, as fixed counts: two users, the two seeded
	// spaces, six live pages (three nested guides, a collection and its two
	// rows). Setup also gives each user a personal space, so spaces are
	// counted by name.
	for query, want := range map[string]int{
		"SELECT count(*) FROM users WHERE deleted_at IS NULL":                                                2,
		"SELECT count(*) FROM spaces WHERE deleted_at IS NULL AND name IN ('Homelab Notes','Reading List')":  2,
		"SELECT count(*) FROM pages WHERE deleted_at IS NULL":                                                6,
		"SELECT count(*) FROM page_tags pt JOIN tags t ON t.id = pt.tag_id WHERE t.name IN ('alpha','beta')": 2,
		"SELECT count(*) FROM attachments WHERE filename = 'diagram.png'":                                    1,
		"SELECT count(*) FROM shares WHERE deleted_at IS NULL":                                               1,
	} {
		if got := count(query); got != want {
			t.Errorf("%s: %s = %d, want %d", tag, query, got, want)
		}
	}

	// At least one: revisions coalesce and views gain defaults per release.
	for _, query := range []string{
		"SELECT count(*) FROM page_links WHERE deleted_at IS NULL",
		"SELECT count(*) FROM page_revisions",
		"SELECT count(*) FROM collection_views WHERE deleted_at IS NULL",
	} {
		if got := count(query); got < 1 {
			t.Errorf("%s: %s = %d, want at least 1", tag, query, got)
		}
	}

	// The nested guides hang off each other and only Books is a collection.
	var deepParent string
	err := pool.QueryRow(ctx, `
		SELECT p2.title FROM pages p3
		JOIN pages p2 ON p2.id = p3.parent_id
		JOIN pages p1 ON p1.id = p2.parent_id
		WHERE p3.title = 'Deep Child'`).Scan(&deepParent)
	if err != nil || deepParent != "Getting Started" {
		t.Errorf("%s: Deep Child's parent = %q (err %v), want Getting Started", tag, deepParent, err)
	}
	var collections, isCollection bool
	err = pool.QueryRow(ctx, `
		SELECT count(*) = 1, bool_or(is_collection)
		FROM pages WHERE title = 'Books' AND deleted_at IS NULL`).Scan(&collections, &isCollection)
	if err != nil || !collections || !isCollection {
		t.Errorf("%s: Books is_collection = %v (found %v, err %v)", tag, isCollection, collections, err)
	}
	n := count("SELECT count(*) FROM pages WHERE is_collection AND deleted_at IS NULL")
	if n != 1 {
		t.Errorf("%s: collections = %d, want exactly 1", tag, n)
	}

	// The collection schema survived as parseable JSON with both properties.
	var props int
	err = pool.QueryRow(ctx, `
		SELECT jsonb_array_length(schema -> 'properties')
		FROM collection_schemas WHERE deleted_at IS NULL`).Scan(&props)
	if err != nil || props != 2 {
		t.Errorf("%s: schema properties = %d (err %v), want 2", tag, props, err)
	}
}

func mustURL(s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil {
		panic(err)
	}
	return u
}

func dbURL(base, db string) string { return base + "/" + db + "?sslmode=disable" }
