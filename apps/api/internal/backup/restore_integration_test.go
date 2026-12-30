//go:build integration

package backup

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/amacneil/dbmate/v2/pkg/dbmate"
	_ "github.com/amacneil/dbmate/v2/pkg/driver/postgres" // postgres:// scheme
	"github.com/jackc/pgx/v5"

	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	thicketdb "github.com/flungster/thicket/db"
)

// restoreEnv is one migrated, seeded installation for the restore tests.
type restoreEnv struct {
	t         *testing.T
	ctx       context.Context
	Container testcontainers.Container
	Host      string
	Port      string
	DataDir   string
}

// newRestoreEnv starts a Postgres container, migrates it with the repo's
// migrations and seeds a space, a page, a session and two jobs.
func newRestoreEnv(t *testing.T) *restoreEnv {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	t.Cleanup(cancel)

	c, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        "postgres:18",
			ExposedPorts: []string{"5432/tcp"},
			Env: map[string]string{
				"POSTGRES_USER":     "thicket",
				"POSTGRES_PASSWORD": "thicket",
			},
			WaitingFor: wait.ForExec([]string{"pg_isready", "-U", "thicket", "-d", "postgres"}).
				WithStartupTimeout(2 * time.Minute),
		},
		Started: true,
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
	dbURL := fmt.Sprintf("postgres://thicket:thicket@%s:%s/thicket?sslmode=disable", host, port.Port())

	m := newMate(dbURL)
	if err := m.CreateAndMigrate(); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	seedSQL := `
		INSERT INTO users (email, username, display_name) VALUES ('seed@example.com', 'seed', 'Seed');
		INSERT INTO spaces (slug, name) VALUES ('seed', 'Seed Space');
		INSERT INTO pages (space_id, position, title, content_md)
		SELECT id, 'aaaa', 'Original title', 'Original body' FROM spaces WHERE slug = 'seed';
		INSERT INTO sessions (user_id, token_hash, expires_at)
		SELECT id, '\x00', now() + interval '1 hour' FROM users WHERE email = 'seed@example.com';
		INSERT INTO jobs (job_kind_key, job_status_key) VALUES ('EXPORT', 'QUEUED'), ('BACKFILL', 'RUNNING');`
	if _, err := conn.Exec(ctx, seedSQL); err != nil {
		t.Fatalf("seed: %v", err)
	}

	dataDir := t.TempDir()
	filesDir := filepath.Join(dataDir, "files")
	if err := os.MkdirAll(filepath.Join(filesDir, "sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filesDir, "picture.png"), []byte("\x89PNG seed picture"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filesDir, "sub", "notes.md"), []byte("# Notes\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	return &restoreEnv{t: t, ctx: ctx, Container: c, Host: host, Port: port.Port(), DataDir: dataDir}
}

func (e *restoreEnv) dbURL(name string) string {
	return fmt.Sprintf("postgres://thicket:thicket@%s:%s/%s?sslmode=disable", e.Host, e.Port, name)
}

func (e *restoreEnv) query(db, sql string, args ...any) pgx.Rows {
	e.t.Helper()
	conn, err := pgx.Connect(e.ctx, e.dbURL(db))
	if err != nil {
		e.t.Fatal(err)
	}
	rows, err := conn.Query(e.ctx, sql, args...)
	if err != nil {
		_ = conn.Close(e.ctx)
		e.t.Fatalf("query %s: %v", db, err)
	}
	e.t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return rows
}

func (e *restoreEnv) scalar(db, sql string, args ...any) any {
	e.t.Helper()
	var v any
	rows := e.query(db, sql, args...)
	defer rows.Close()
	if !rows.Next() {
		e.t.Fatalf("no row for %s", sql)
	}
	if err := rows.Scan(&v); err != nil {
		e.t.Fatal(err)
	}
	return v
}

func (e *restoreEnv) makeBackup() string {
	e.t.Helper()
	info, err := Create(e.ctx, Params{
		DatabaseURL:   e.dbURL("thicket"),
		DataDir:       e.DataDir,
		Kind:          KindManual,
		AppVersion:    "v9.9.9-test",
		SchemaVersion: "20261229155227",
		Now:           time.Date(2026, 12, 29, 17, 0, 0, 0, time.UTC),
	})
	if err != nil {
		e.t.Fatalf("Create: %v", err)
	}
	return filepath.Join(Dir(e.DataDir), info.Name)
}

// TestRestoreRoundTrip backs up a seeded installation, changes and wipes
// the data, restores, and compares the result with the backup state
// (API§2.11 M7-T01b done-when).
func TestRestoreRoundTrip(t *testing.T) {
	e := newRestoreEnv(t)
	archive := e.makeBackup()

	// Change and wipe: rename the page, delete it, change the files,
	// succeed the queued job so the restore has something to fail.
	conn, err := pgx.Connect(e.ctx, e.dbURL("thicket"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(e.ctx, `
		UPDATE pages SET title = 'Changed', content_md = 'Changed body';
		DELETE FROM pages WHERE title = 'Changed';
		UPDATE jobs SET job_status_key = 'SUCCEEDED' WHERE job_kind_key = 'EXPORT';
		UPDATE sessions SET deleted_at = now();`); err != nil {
		t.Fatal(err)
	}
	_ = conn.Close(e.ctx)
	if err := os.Remove(filepath.Join(e.DataDir, "files", "picture.png")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.DataDir, "files", "extra.txt"), []byte("junk"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := Restore(e.ctx, RestoreParams{
		ArchivePath: archive,
		DatabaseURL: e.dbURL("thicket"),
		DataDir:     e.DataDir,
		Migrations:  testMigrations(),
	}); err != nil {
		t.Fatalf("Restore: %v", err)
	}

	// The page is back exactly as it was at backup time.
	title := e.scalar("thicket", "SELECT title FROM pages")
	if title != "Original title" {
		t.Errorf("title = %v, want the backed-up one", title)
	}
	body := e.scalar("thicket", "SELECT content_md FROM pages")
	if body != "Original body" {
		t.Errorf("body = %v", body)
	}
	// Step 5 ran on the restored database: the session is soft-deleted,
	// the interrupted QUEUED job failed, the requeueable one is QUEUED.
	live := e.scalar("thicket", "SELECT count(*) FROM sessions WHERE deleted_at IS NULL")
	if live != int64(0) {
		t.Errorf("live sessions after restore = %v, want 0", live)
	}
	exportStatus := e.scalar("thicket", "SELECT job_status_key FROM jobs WHERE job_kind_key = 'EXPORT'")
	if exportStatus != "FAILED" {
		t.Errorf("EXPORT job = %v, want FAILED", exportStatus)
	}
	lastErr := e.scalar("thicket", "SELECT last_error FROM jobs WHERE job_kind_key = 'EXPORT'")
	if lastErr != "Interrupted by a restore" {
		t.Errorf("EXPORT last_error = %v", lastErr)
	}
	backfill := e.scalar("thicket", "SELECT job_status_key FROM jobs WHERE job_kind_key = 'BACKFILL'")
	if backfill != "QUEUED" {
		t.Errorf("BACKFILL job = %v, want QUEUED", backfill)
	}
	// The files are back: picture.png and sub/notes.md by hash, no extra.txt.
	got := dirHashes(t, filepath.Join(e.DataDir, "files"))
	want := map[string]string{
		"picture.png":  hashOf("\x89PNG seed picture"),
		"sub/notes.md": hashOf("# Notes\n"),
	}
	if len(got) != len(want) {
		t.Fatalf("files = %v, want %v", got, want)
	}
	for name, sum := range want {
		if got[name] != sum {
			t.Errorf("%s hash = %s, want %s", name, got[name], sum)
		}
	}
	// The journal is committed and the safety backup exists.
	j, err := readJournal(e.DataDir)
	if err != nil || j == nil || j.State != journalCommitted {
		t.Fatalf("journal = %+v, %v", j, err)
	}
	items, err := List(Dir(e.DataDir))
	if err != nil {
		t.Fatal(err)
	}
	var hasPreRestore bool
	for _, it := range items {
		if it.Kind == KindPreRestore {
			hasPreRestore = true
		}
	}
	if !hasPreRestore {
		t.Error("no PRE_RESTORE safety backup was taken")
	}
	// The old database and folder are gone; the restore database took its place.
	if e.scalar("thicket", "SELECT count(*) FROM pages") != int64(1) {
		t.Error("pages count wrong after restore")
	}
}

// TestRestoreRefusesNewerSchema and TestRestoreAcceptsOlderSchema check the
// schemaVersion gate of step 1.
func TestRestoreRefusesNewerSchema(t *testing.T) {
	e := newRestoreEnv(t)
	archive := rewriteManifest(t, e.makeBackup(), func(m *Manifest) { m.SchemaVersion = "99999999999999" })

	err := Restore(e.ctx, RestoreParams{
		ArchivePath: archive,
		DatabaseURL: e.dbURL("thicket"),
		DataDir:     e.DataDir,
		Migrations:  testMigrations(),
	})
	if err == nil {
		t.Fatal("a newer-schema backup was accepted")
	}
	// Nothing changed: the live database still holds the seed.
	if e.scalar("thicket", "SELECT count(*) FROM pages") != int64(1) {
		t.Error("data changed despite the refusal")
	}
	if _, err := os.Stat(filepath.Join(e.DataDir, journalFileName)); !os.IsNotExist(err) {
		t.Error("a journal was written despite the refusal")
	}
}

func TestRestoreAcceptsOlderSchema(t *testing.T) {
	e := newRestoreEnv(t)
	archive := rewriteManifest(t, e.makeBackup(), func(m *Manifest) { m.SchemaVersion = "20200101000000" })

	if err := Restore(e.ctx, RestoreParams{
		ArchivePath: archive,
		DatabaseURL: e.dbURL("thicket"),
		DataDir:     e.DataDir,
		Migrations:  testMigrations(),
	}); err != nil {
		t.Fatalf("older-schema backup refused: %v", err)
	}
	if e.scalar("thicket", "SELECT title FROM pages") != "Original title" {
		t.Error("data not restored")
	}
}

// TestRestoreAppliesMigrationsSinceBackup restores a dump taken one
// migration behind this build: the restore must run every migration added
// since the backup (dbmate, off the restored schema_migrations) before the
// swap. Unlike TestRestoreAcceptsOlderSchema, which only rewrites the
// manifest, the dump here really is of the older schema.
func TestRestoreAppliesMigrationsSinceBackup(t *testing.T) {
	e := newRestoreEnv(t)

	// An installation one migration behind: migrate a second database with
	// the embedded migrations minus the newest, and seed it.
	filtered, oldVersion := migrationsExceptLatest(t)
	m := newMate(e.dbURL("thicket_prev"))
	m.FS = filtered
	if err := m.CreateAndMigrate(); err != nil {
		t.Fatalf("migrate old schema: %v", err)
	}
	conn, err := pgx.Connect(e.ctx, e.dbURL("thicket_prev"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(e.ctx, `
		INSERT INTO users (email, username, display_name) VALUES ('old@example.com', 'old', 'Old');
		INSERT INTO spaces (slug, name) VALUES ('oldspace', 'Old Space');
		INSERT INTO pages (space_id, position, title, content_md)
		SELECT id, 'aaaa', 'Original title', 'Original body' FROM spaces WHERE slug = 'oldspace';`); err != nil {
		t.Fatalf("seed old: %v", err)
	}
	_ = conn.Close(e.ctx)

	info, err := Create(e.ctx, Params{
		DatabaseURL:   e.dbURL("thicket_prev"),
		DataDir:       e.DataDir,
		Kind:          KindManual,
		AppVersion:    "v9.9.9-test",
		SchemaVersion: oldVersion,
		Now:           time.Date(2026, 12, 29, 17, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	if err := Restore(e.ctx, RestoreParams{
		ArchivePath: filepath.Join(Dir(e.DataDir), info.Name),
		DatabaseURL: e.dbURL("thicket"),
		DataDir:     e.DataDir,
		Migrations:  testMigrations(),
	}); err != nil {
		t.Fatalf("restore: %v", err)
	}

	if e.scalar("thicket", "SELECT count(*) FROM pages WHERE title = 'Original title'") != int64(1) {
		t.Error("backup data not restored")
	}
	if e.scalar("thicket", "SELECT count(*) FROM schema_migrations WHERE version = '"+oldVersion+"'") != int64(1) {
		t.Error("the backup's migration record was lost")
	}
	// The migration added after the backup ran: pages.is_collection is NOT
	// NULL again (the excluded contract migration's effect).
	notNull := `SELECT count(*) FROM information_schema.columns
		WHERE table_name = 'pages' AND column_name = 'is_collection' AND is_nullable = 'NO'`
	if e.scalar("thicket", notNull) != int64(1) {
		t.Error("migrations added since the backup did not run")
	}
}

// migrationsExceptLatest returns the embedded migrations minus the newest
// one, and the newest remaining migration version.
func migrationsExceptLatest(t *testing.T) (fs.FS, string) {
	t.Helper()
	entries, err := fs.ReadDir(thicketdb.Migrations, "migrations")
	if err != nil {
		t.Fatalf("read migrations: %v", err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	if len(names) < 2 {
		t.Fatalf("need at least two migrations, have %d", len(names))
	}
	sort.Strings(names)
	// dbmate stores only the timestamp part of the version.
	oldVersion := strings.Split(names[len(names)-2], "_")[0]
	m := fstest.MapFS{}
	for _, n := range names[:len(names)-1] {
		b, err := fs.ReadFile(thicketdb.Migrations, "migrations/"+n)
		if err != nil {
			t.Fatalf("read %s: %v", n, err)
		}
		m["migrations/"+n] = &fstest.MapFile{Data: b}
	}
	return m, oldVersion
}

// TestPruneKeepsTheArchiveBeingRestored restores the oldest of three
// pre-restore backups: taking the safety backup makes four, and pruning must
// not delete the archive that is being restored (R8-F02). The prune now runs
// after the commit, with this restore's archive protected by name.
func TestPruneKeepsTheArchiveBeingRestored(t *testing.T) {
	e := newRestoreEnv(t)
	var oldest string
	for i := range 3 {
		info, err := Create(e.ctx, Params{DatabaseURL: e.dbURL("thicket"), DataDir: e.DataDir, Kind: KindPreRestore,
			AppVersion: "v", SchemaVersion: "20261229155227", Now: time.Date(2026, 1, 1+i, 0, 0, 0, 0, time.UTC)})
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			oldest = filepath.Join(Dir(e.DataDir), info.Name)
		}
	}
	if err := Restore(e.ctx, RestoreParams{ArchivePath: oldest, DatabaseURL: e.dbURL("thicket"), DataDir: e.DataDir, Migrations: testMigrations()}); err != nil {
		t.Errorf("Restore: %v", err)
	}
	if _, err := os.Stat(oldest); err != nil {
		t.Errorf("the restored archive was deleted: %v", err)
	}
}

// TestFailedFileSwapKeepsAttachments makes the second rename of swapFiles
// fail (the extracted folder is removed between steps): Undo must move the
// original attachments back from files.old, not leave them stranded (R8-F03).
func TestFailedFileSwapKeepsAttachments(t *testing.T) {
	e := newRestoreEnv(t)
	p := e.r8params(e.makeBackup())
	p.OnStep = func(s string) error {
		if s == "swap_db" { // makes the second rename of swapFiles fail
			return os.RemoveAll(filepath.Join(e.DataDir, "files.restore"))
		}
		return nil
	}
	if err := Restore(e.ctx, p); err == nil {
		t.Fatal("Restore succeeded, want an error")
	}
	if _, err := os.Stat(filepath.Join(e.DataDir, "files", "picture.png")); err != nil {
		t.Errorf("live attachment is gone: %v", err)
	}
	if n := e.scalar("thicket", `SELECT count(*) FROM pages WHERE title = 'Original title'`); n != int64(1) {
		t.Errorf("original pages = %v, want 1", n)
	}
	names := e.scalar("postgres", `SELECT coalesce(string_agg(datname, ',' ORDER BY datname), '') FROM pg_database WHERE datname LIKE 'thicket%'`)
	if names != "thicket" {
		t.Errorf("databases = %q, want only thicket", names)
	}
}

// TestRestoreRefusesWhileLocked holds the advisory lock on another connection:
// Restore and RecoverJournal must refuse with "already running" instead of
// undoing or swapping beside the holder (R8-F09).
func TestRestoreRefusesWhileLocked(t *testing.T) {
	e := newRestoreEnv(t)

	conn, err := pgx.Connect(e.ctx, e.dbURL("postgres"))
	if err != nil {
		t.Fatal(err)
	}
	q := db.New(conn)
	ok, err := q.TryAcquireRestoreLock(e.ctx)
	if !ok || err != nil {
		t.Fatalf("take lock: ok=%v, %v", ok, err)
	}

	if err := Restore(e.ctx, e.r8params(e.makeBackup())); err == nil || !strings.Contains(err.Error(), "a restore is already running") {
		t.Fatalf("Restore err = %v, want the lock refusal", err)
	}

	if jerr := writeJournal(e.DataDir, &journal{State: journalRunning}); jerr != nil {
		t.Fatal(jerr)
	}
	mu := withDatabase(mustURL(e.dbURL("thicket")), "postgres")
	if err := RecoverJournal(e.ctx, mu, e.DataDir); err == nil || !strings.Contains(err.Error(), "a restore is already running") {
		t.Fatalf("RecoverJournal err = %v, want the lock refusal", err)
	}

	if rerr := q.ReleaseRestoreLock(e.ctx); rerr != nil {
		t.Fatal(rerr)
	}
	if n := e.scalar("thicket", `SELECT count(*) FROM pages WHERE title = 'Original title'`); n != int64(1) {
		t.Errorf("original pages = %v, want 1 (nothing may change)", n)
	}
	if _, err := os.Stat(filepath.Join(e.DataDir, "files", "picture.png")); err != nil {
		t.Errorf("live attachment is gone: %v", err)
	}
}

// TestCommitJournalFailureRollsBack blocks the journal's temporary file just
// before step 8, so writing "committed" fails: Restore must revert the state
// to running and roll back through fail, leaving the old data live (R8-F08).
func TestCommitJournalFailureRollsBack(t *testing.T) {
	e := newRestoreEnv(t)
	p := e.r8params(e.makeBackup())
	tmpJournal := filepath.Join(e.DataDir, journalFileName+".tmp")
	p.OnStep = func(s string) error {
		if s == "swap_files" { // right before the commit write in step 8
			return os.Mkdir(tmpJournal, 0o750) // makes the journal write fail
		}
		return nil
	}

	err := Restore(e.ctx, p)
	if err == nil {
		t.Fatal("Restore succeeded, want an error")
	}
	if errors.Is(err, ErrRollbackFailed) {
		t.Errorf("err = %v; the rollback should have succeeded", err)
	}

	names := e.scalar("postgres", `SELECT coalesce(string_agg(datname, ',' ORDER BY datname), '') FROM pg_database WHERE datname LIKE 'thicket%'`)
	if names != "thicket" {
		t.Fatalf("databases = %q, want only thicket", names)
	}
	if n := e.scalar("thicket", `SELECT count(*) FROM pages WHERE title = 'Original title'`); n != int64(1) {
		t.Errorf("original pages = %v, want 1", n)
	}
	if _, err := os.Stat(filepath.Join(e.DataDir, "files", "picture.png")); err != nil {
		t.Errorf("live attachment is gone: %v", err)
	}

	if err := os.RemoveAll(tmpJournal); err != nil { // let the journal be written again
		t.Fatal(err)
	}
	j, jerr := readJournal(e.DataDir)
	if jerr != nil {
		t.Fatal(jerr)
	}
	if j == nil || j.State != journalRunning { // the commit write failed, so recovery must retry
		t.Fatalf("journal = %+v; want running with the swap fields intact", j)
	} else if j.OldDB == "" || !j.DBSwapped { // the swap fields must be intact for recovery
		t.Errorf("journal = %+v; want OldDB named and DBSwapped set", j)
	}
}

// TestExpiredContextStillRollsBack cancels the context after the database
// swap: Undo must run on its own detached context, put everything back, and
// Restore must report the original failure, not ErrRollbackFailed (R8-F06).
func TestExpiredContextStillRollsBack(t *testing.T) {
	e := newRestoreEnv(t)
	p := e.r8params(e.makeBackup())
	ctx, cancel := context.WithCancel(e.ctx)
	p.OnStep = func(s string) error {
		if s == "swap_db" { // fails after the database swap, with ctx cancelled
			cancel()
			return errors.New("timeout")
		}
		return nil
	}
	err := Restore(ctx, p)
	if err == nil {
		t.Fatal("Restore succeeded, want an error")
	}
	if errors.Is(err, ErrRollbackFailed) {
		t.Errorf("err = %v; want the original failure, not ErrRollbackFailed", err)
	}

	names := e.scalar("postgres", `SELECT coalesce(string_agg(datname, ',' ORDER BY datname), '') FROM pg_database WHERE datname LIKE 'thicket%'`)
	if names != "thicket" {
		t.Fatalf("databases = %q, want only thicket", names)
	}
	if n := e.scalar("thicket", `SELECT count(*) FROM pages WHERE title = 'Original title'`); n != int64(1) {
		t.Errorf("original pages = %v, want 1", n)
	}
	if _, err := os.Stat(filepath.Join(e.DataDir, "files", "picture.png")); err != nil {
		t.Errorf("live attachment is gone: %v", err)
	}
	j, jerr := readJournal(e.DataDir)
	if jerr != nil || j == nil || j.State != journalFailed {
		t.Errorf("journal = %+v, %v; want failed", j, jerr)
	} else if !strings.Contains(j.Error, "timeout") {
		t.Errorf("journal error = %q, want the original failure named", j.Error)
	}
}

// TestPreRestoreBackupDescribesTheLiveData restores an archive with a stale
// schemaVersion: the pre-restore safety backup must carry this build's
// version and the live database's schema, not the archive's (R8-F07).
func TestPreRestoreBackupDescribesTheLiveData(t *testing.T) {
	e := newRestoreEnv(t)
	archive := rewriteManifest(t, e.makeBackup(), func(m *Manifest) { m.SchemaVersion = "20200101000000" })
	want := e.scalar("thicket", `SELECT max(version) FROM schema_migrations`)
	if err := Restore(e.ctx, RestoreParams{ArchivePath: archive, DatabaseURL: e.dbURL("thicket"), DataDir: e.DataDir, Migrations: testMigrations()}); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	items, err := List(Dir(e.DataDir))
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.Kind != KindPreRestore {
			continue
		}
		m, err := Validate(filepath.Join(Dir(e.DataDir), it.Name))
		if err != nil {
			t.Fatal(err)
		}
		if m.SchemaVersion != want {
			t.Errorf("pre-restore schemaVersion = %s, want %v", m.SchemaVersion, want)
		}
		return
	}
	t.Fatal("no pre-restore backup")
}

// TestRestoreFailureRollsBack covers a failure after each swap point: the
// old database and folder must be intact afterwards.
func TestRestoreFailureRollsBack(t *testing.T) {
	for _, step := range []string{"restore_db", "swap_db", "swap_files"} {
		t.Run(step, func(t *testing.T) {
			e := newRestoreEnv(t)
			archive := e.makeBackup()
			boom := fmt.Errorf("injected failure after %s", step)
			err := Restore(e.ctx, RestoreParams{
				ArchivePath: archive,
				DatabaseURL: e.dbURL("thicket"),
				DataDir:     e.DataDir,
				Migrations:  testMigrations(),
				OnStep: func(name string) error {
					if name == step {
						return boom
					}
					return nil
				},
			})
			if err == nil || !bytes.Contains([]byte(err.Error()), []byte("injected failure")) {
				t.Fatalf("err = %v, want the injected failure", err)
			}
			// Old data intact.
			if e.scalar("thicket", "SELECT title FROM pages") != "Original title" {
				t.Error("live pages changed by the failed restore")
			}
			if _, err := os.Stat(filepath.Join(e.DataDir, "files", "picture.png")); err != nil {
				t.Errorf("picture.png missing after rollback: %v", err)
			}
			// The journal records the failure and no scratch objects remain.
			j, jerr := readJournal(e.DataDir)
			if jerr != nil || j == nil || j.State != journalFailed {
				t.Fatalf("journal = %+v, %v", j, jerr)
			}
			var dbs int
			rows := e.query("postgres", "SELECT count(*) FROM pg_database WHERE datname IN ('thicket_restore', 'thicket_prev')")
			if rows.Next() {
				_ = rows.Scan(&dbs)
			}
			rows.Close()
			if dbs != 0 {
				t.Errorf("scratch databases left behind: %d", dbs)
			}
		})
	}
}

// TestRecoverJournalUndoesUncommittedSwap simulates a crash between the
// swaps: the journal is left in "running" with the database already
// renamed, and RecoverJournal must put everything back.
func TestRecoverJournalUndoesUncommittedSwap(t *testing.T) {
	e := newRestoreEnv(t)

	// Do by hand what a crashed restore would leave: the live database
	// renamed aside, an empty stand-in in its place, the folders swapped,
	// and the journal stuck at "running".
	conn, err := pgx.Connect(e.ctx, e.dbURL("postgres"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(e.ctx, `ALTER DATABASE thicket RENAME TO thicket_prev`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(e.ctx, `CREATE DATABASE thicket`); err != nil {
		t.Fatal(err)
	}
	_ = conn.Close(e.ctx)

	filesDir := filepath.Join(e.DataDir, "files")
	filesOld := filepath.Join(e.DataDir, "files.old")
	if err := os.Rename(filesDir, filesOld); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filesDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filesDir, "restored-only.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	started := time.Date(2026, 12, 29, 18, 0, 0, 0, time.UTC)
	stuck := &journal{
		State: journalRunning, BackupName: "thicket-backup-20261229-170000-manual.zip",
		StartedAt: started, LiveDB: "thicket", OldDB: "thicket_prev", NewDB: "thicket_restore",
		DBSwapped: true, FilesSwapping: true, HadFiles: true,
	}
	if err := writeJournal(e.DataDir, stuck); err != nil {
		t.Fatal(err)
	}

	mu, err := parseTestURL(e.dbURL("postgres"))
	if err != nil {
		t.Fatal(err)
	}
	if err := RecoverJournal(e.ctx, mu, e.DataDir); err != nil {
		t.Fatalf("RecoverJournal: %v", err)
	}

	// The old database is back under its name with its data; the stand-in
	// and the restored-only file are gone.
	if e.scalar("thicket", "SELECT title FROM pages") != "Original title" {
		t.Error("old data not recovered")
	}
	if _, err := os.Stat(filepath.Join(e.DataDir, "files", "picture.png")); err != nil {
		t.Errorf("attachment folder not recovered: %v", err)
	}
	if _, err := os.Stat(filepath.Join(e.DataDir, "files", "restored-only.txt")); !os.IsNotExist(err) {
		t.Error("restored-only file left behind")
	}
	j, _ := readJournal(e.DataDir)
	if j == nil || j.State != journalFailed {
		t.Errorf("journal = %+v, want failed", j)
	}
}

// TestRecoverJournalCrashAfterSecondRename simulates a crash after the live
// database was renamed aside and replaced: thicket_old holds the original, an
// empty stand-in carries the live name, and recovery must drop the stand-in
// and rename thicket_old back. The journal was written before either rename,
// so it names OldDB (R8-F04).
func TestRecoverJournalCrashAfterSecondRename(t *testing.T) {
	e := newRestoreEnv(t)

	conn, err := pgx.Connect(e.ctx, e.dbURL("postgres"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(e.ctx, `ALTER DATABASE thicket RENAME TO thicket_old`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(e.ctx, `CREATE DATABASE thicket`); err != nil { // stands for the restored one
		t.Fatal(err)
	}
	_ = conn.Close(e.ctx)

	stuck := &journal{
		State: journalRunning, BackupName: "thicket-backup-20261229-170000-manual.zip",
		StartedAt: time.Date(2026, 12, 29, 18, 0, 0, 0, time.UTC),
		LiveDB:    "thicket", NewDB: "thicket_restore", OldDB: "thicket_old",
	}
	if err := writeJournal(e.DataDir, stuck); err != nil {
		t.Fatal(err)
	}
	mu := withDatabase(mustURL(e.dbURL("thicket")), "postgres")
	if err := RecoverJournal(e.ctx, mu, e.DataDir); err != nil {
		t.Fatalf("RecoverJournal: %v", err)
	}

	names := e.scalar("postgres", `SELECT coalesce(string_agg(datname, ',' ORDER BY datname), '') FROM pg_database WHERE datname LIKE 'thicket%'`)
	if names != "thicket" {
		t.Fatalf("databases = %q, want only thicket", names)
	}
	if n := e.scalar("thicket", `SELECT count(*) FROM pages WHERE title = 'Original title'`); n != int64(1) {
		t.Fatalf("original pages = %v, want 1", n)
	}
	j, err := readJournal(e.DataDir)
	if err != nil || j == nil || j.State != journalFailed {
		t.Errorf("journal = %+v, %v; want failed", j, err)
	}
}

// TestRecoverJournalStaleSwapKeepsOriginal replays recovery over a stale
// journal that claims the database was swapped, while pg_database shows only
// the original under its live name: Undo must inspect what exists and leave
// it alone, not drop the original (R8-F05).
func TestRecoverJournalStaleSwapKeepsOriginal(t *testing.T) {
	e := newRestoreEnv(t)
	stuck := &journal{
		State: journalRunning, BackupName: "thicket-backup-20261229-170000-manual.zip",
		StartedAt: time.Date(2026, 12, 29, 18, 0, 0, 0, time.UTC),
		LiveDB:    "thicket", NewDB: "thicket_restore", OldDB: "thicket_old", DBSwapped: true,
	}
	if err := writeJournal(e.DataDir, stuck); err != nil {
		t.Fatal(err)
	}
	mu := withDatabase(mustURL(e.dbURL("thicket")), "postgres")
	if err := RecoverJournal(e.ctx, mu, e.DataDir); err != nil {
		t.Fatalf("RecoverJournal: %v", err)
	}
	names := e.scalar("postgres", `SELECT coalesce(string_agg(datname, ',' ORDER BY datname), '') FROM pg_database WHERE datname LIKE 'thicket%'`)
	if names != "thicket" {
		t.Fatalf("databases = %q, want only thicket", names)
	}
	if n := e.scalar("thicket", `SELECT count(*) FROM pages WHERE title = 'Original title'`); n != int64(1) {
		t.Fatalf("original pages = %v, want 1", n)
	}
	j, err := readJournal(e.DataDir)
	if err != nil || j == nil || j.State != journalFailed {
		t.Errorf("journal = %+v, %v; want failed", j, err)
	}
}

// TestRestoreRefusesLeftoverOldDatabase leaves a thicket_old database behind
// with an uncommitted journal: the restore must refuse before it writes a new
// one, and name the database (R8-F05, closes R8-F25).
func TestRestoreRefusesLeftoverOldDatabase(t *testing.T) {
	e := newRestoreEnv(t)
	archive := e.makeBackup()

	conn, err := pgx.Connect(e.ctx, e.dbURL("postgres"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(e.ctx, `CREATE DATABASE thicket_old`); err != nil {
		t.Fatal(err)
	}
	_ = conn.Close(e.ctx)
	if err := writeJournal(e.DataDir, &journal{State: journalFailed}); err != nil {
		t.Fatal(err)
	}

	err = Restore(e.ctx, e.r8params(archive))
	if err == nil || !strings.Contains(err.Error(), "thicket_old") {
		t.Fatalf("err = %v, want a refusal naming thicket_old", err)
	}
	if n := e.scalar("thicket", `SELECT count(*) FROM pages WHERE title = 'Original title'`); n != int64(1) {
		t.Errorf("original pages = %v, want 1 (nothing may change)", n)
	}
	if _, err := os.Stat(filepath.Join(e.DataDir, "files", "picture.png")); err != nil {
		t.Errorf("attachments changed: %v", err)
	}
}

// TestRestoreDropsLeftoverFromCommitted leaves a thicket_old database behind
// with the journal still committed (the drop failed after step 8): a later
// restore must clear it and proceed (R8-F25).
func TestRestoreDropsLeftoverFromCommitted(t *testing.T) {
	e := newRestoreEnv(t)
	archive := e.makeBackup()

	conn, err := pgx.Connect(e.ctx, e.dbURL("postgres"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(e.ctx, `CREATE DATABASE thicket_old`); err != nil {
		t.Fatal(err)
	}
	_ = conn.Close(e.ctx)
	if err := writeJournal(e.DataDir, &journal{State: journalCommitted}); err != nil {
		t.Fatal(err)
	}

	if err := Restore(e.ctx, e.r8params(archive)); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	names := e.scalar("postgres", `SELECT coalesce(string_agg(datname, ',' ORDER BY datname), '') FROM pg_database WHERE datname LIKE 'thicket%'`)
	if names != "thicket" {
		t.Fatalf("databases = %q, want only thicket", names)
	}
	if n := e.scalar("thicket", `SELECT count(*) FROM pages WHERE title = 'Original title'`); n != int64(1) {
		t.Errorf("restored pages = %v, want 1", n)
	}
}

// TestRefuseServerChecksApplicationName covers the CLI refusal: a backend
// named thicket-api-server blocks the restore.
func TestRefuseServerChecksApplicationName(t *testing.T) {
	e := newRestoreEnv(t)
	conn, err := pgx.Connect(e.ctx, e.dbURL("thicket"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	if _, err := conn.Exec(e.ctx, "SELECT pg_notify('x', 'y')"); err != nil {
		t.Fatal(err)
	}
	// No server yet: the check passes on an idle database.
	if err := RefuseServer(e.ctx, e.dbURL("thicket")); err != nil {
		t.Fatalf("idle database refused: %v", err)
	}

	// A connected backend with the server's name blocks it. The connection
	// carries the name via its runtime parameters.
	cfg, err := pgx.ParseConfig(e.dbURL("thicket"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.RuntimeParams["application_name"] = ServerAppName
	server, err := pgx.ConnectConfig(e.ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = server.Close(context.Background()) }()
	if err := RefuseServer(e.ctx, e.dbURL("thicket")); err == nil {
		t.Fatal("a running server was not refused")
	}
}

// helpers

func (e *restoreEnv) r8params(archive string) RestoreParams {
	return RestoreParams{ArchivePath: archive, DatabaseURL: e.dbURL("thicket"), DataDir: e.DataDir, Migrations: testMigrations()}
}

func hashOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// newMate is dbmate against one database URL, configured like the server's.
func newMate(databaseURL string) *dbmate.DB {
	u, err := url.Parse(databaseURL)
	if err != nil {
		panic(err)
	}
	m := dbmate.New(u)
	m.FS = testMigrations()
	m.MigrationsDir = []string{"migrations"}
	m.UseMigrationLock = true
	m.WaitBefore = true
	m.WaitTimeout = 60 * time.Second
	m.AutoDumpSchema = false
	return m
}

func testMigrations() fs.FS { return thicketdb.Migrations }

func parseTestURL(s string) (*url.URL, error) { return url.Parse(s) }

func copyAll(dst io.Writer, src io.Reader) (int64, error) { return io.Copy(dst, src) }

func dirHashes(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = hashOf(string(data))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// rewriteManifest copies an archive with a modified manifest.
func rewriteManifest(t *testing.T, src string, mutate func(*Manifest)) string {
	t.Helper()
	zr, err := zip.OpenReader(src)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = zr.Close() }()
	var m Manifest
	for _, f := range zr.File {
		if f.Name != "manifest.json" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		if err := json.NewDecoder(rc).Decode(&m); err != nil {
			t.Fatal(err)
		}
		_ = rc.Close()
	}
	mutate(&m)
	manifest, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range zr.File {
		w, err := zw.Create(f.Name)
		if err != nil {
			t.Fatal(err)
		}
		if f.Name == "manifest.json" {
			if _, err := w.Write(manifest); err != nil {
				t.Fatal(err)
			}
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := copyAll(w, rc); err != nil {
			t.Fatal(err)
		}
		_ = rc.Close()
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), filepath.Base(src))
	if err := os.WriteFile(dst, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return dst
}
