//go:build integration

package backup

import (
	"archive/tar"
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"testing"
	"time"

	"github.com/amacneil/dbmate/v2/pkg/dbmate"
	_ "github.com/amacneil/dbmate/v2/pkg/driver/postgres" // postgres:// scheme
	"github.com/jackc/pgx/v5"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	thicketdb "github.com/flungster/thicket/db"
)

// TestCreateBackupProducesAValidArchive runs Create against a migrated
// database with attachments on disk: pg_restore --list must accept the dump,
// the archived files must match by hash, and Validate must pass (M7-T01a).
func TestCreateBackupProducesAValidArchive(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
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
	dbURL := fmt.Sprintf("postgres://thicket:thicket@%s:%s/thicket?sslmode=disable", host, port.Port())

	// Migrate and seed a little data with the repository's own migrations.
	m := dbmate.New(mustURL(dbURL))
	m.FS = thicketdb.Migrations
	m.MigrationsDir = []string{"migrations"}
	m.UseMigrationLock = true
	m.WaitBefore = true
	m.WaitTimeout = 60 * time.Second
	m.AutoDumpSchema = false
	if err := m.CreateAndMigrate(); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, `
		INSERT INTO spaces (slug, name) VALUES ('seed', 'Seed Space');
		INSERT INTO pages (space_id, position, title, content_md)
		SELECT id, 'aaaa', 'A page', 'Body.' FROM spaces WHERE slug = 'seed';`); err != nil {
		t.Fatal(err)
	}

	// The attachment store with two files, one nested.
	dataDir := t.TempDir()
	filesDir := filepath.Join(dataDir, "files")
	if err := os.MkdirAll(filepath.Join(filesDir, "sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	want := map[string][]byte{
		"picture.png":  []byte("\x89PNG fake picture bytes"),
		"sub/notes.md": []byte("# Nested\n\nNotes body.\n"),
	}
	for name, data := range want {
		if err := os.WriteFile(filepath.Join(filesDir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	now := time.Date(2026, 12, 29, 16, 0, 0, 0, time.UTC)
	info, err := Create(ctx, Params{
		DatabaseURL:   dbURL,
		DataDir:       dataDir,
		Kind:          KindManual,
		AppVersion:    "v9.9.9-test",
		SchemaVersion: "20261229155227",
		Now:           now,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if info.Name != "thicket-backup-20261229-160000-manual.zip" {
		t.Errorf("name = %q", info.Name)
	}
	if info.SizeBytes <= 0 || info.Kind != KindManual {
		t.Errorf("info = %+v", info)
	}
	archivePath := filepath.Join(Dir(dataDir), info.Name)

	// Mode 0600 and a readable listing.
	if st, err := os.Stat(archivePath); err != nil {
		t.Fatal(err)
	} else if st.Mode().Perm() != 0o600 {
		t.Errorf("archive mode = %v, want 0600", st.Mode().Perm())
	}
	items, err := List(Dir(dataDir))
	if err != nil || len(items) != 1 || items[0].AppVersion != "v9.9.9-test" {
		t.Fatalf("List = %+v, %v", items, err)
	}

	// Validate passes and reports the manifest.
	manifest, err := Validate(archivePath)
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if manifest.FormatVersion != FormatVersion || manifest.AppVersion != "v9.9.9-test" ||
		manifest.SchemaVersion != "20261229155227" || manifest.Kind != "MANUAL" || !manifest.CreatedAt.Equal(now) {
		t.Errorf("manifest = %+v", manifest)
	}

	// pg_restore --list accepts the dump.
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = zr.Close() }()
	dumpPath := filepath.Join(t.TempDir(), "database.dump")
	extract(t, &zr.Reader, "database.dump", dumpPath)
	out, err := exec.CommandContext(ctx, "pg_restore", "--list", dumpPath).CombinedOutput()
	if err != nil {
		t.Fatalf("pg_restore --list: %v: %s", err, out)
	}
	if len(out) == 0 {
		t.Error("pg_restore --list printed nothing; the dump looks empty")
	}

	// The archived files match the originals by hash.
	filesTar := filepath.Join(t.TempDir(), "files.tar")
	extract(t, &zr.Reader, "files.tar", filesTar)
	got := untarHashes(t, filesTar)
	if len(got) != len(want) {
		t.Fatalf("archived files = %v, want %v", got, want)
	}
	for name, data := range want {
		sum := sha256.Sum256(data)
		if got[name] != hex.EncodeToString(sum[:]) {
			t.Errorf("%s hash = %s, want %x", name, got[name], sum)
		}
	}
}

func extract(t *testing.T, zr *zip.Reader, name, dest string) {
	t.Helper()
	var f *zip.File
	for _, cand := range zr.File {
		if cand.Name == name {
			f = cand
		}
	}
	if f == nil {
		t.Fatalf("archive has no %s", name)
	}
	rc, err := f.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rc.Close() }()
	out, err := os.Create(dest)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = out.Close() }()
	if _, err := io.Copy(out, rc); err != nil {
		t.Fatal(err)
	}
}

// untarHashes extracts files.tar into a temp folder and hashes every regular
// file by its path inside the archive.
func untarHashes(t *testing.T, filesTar string) map[string]string {
	t.Helper()
	f, err := os.Open(filesTar)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	dest := t.TempDir()
	out := map[string]string{}
	tr := tar.NewReader(f)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		target := filepath.Join(dest, filepath.FromSlash(hdr.Name))
		if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
			t.Fatal(err)
		}
		dst, err := os.Create(target)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.Copy(dst, tr); err != nil {
			t.Fatal(err)
		}
		_ = dst.Close()
		data, err := os.ReadFile(target)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(data)
		out[path.Clean(hdr.Name)] = hex.EncodeToString(sum[:])
	}
}

func mustURL(s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil {
		panic(err)
	}
	return u
}
