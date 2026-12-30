// Package backup writes and reads the backup archives of ADR-0015: one ZIP
// holding manifest.json, database.dump (pg_dump custom format) and files.tar
// (the attachment store). It also lists and prunes the backup folder. The raw
// SQL and the pg_dump/pg_restore calls live here: sqlc cannot express them
// (ADR-0015, AGENTS.md golden rule 6).
package backup

import (
	"archive/tar"
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// FormatVersion is the archive format this release writes; every later
// release must still restore earlier ones (ADR-0015).
const FormatVersion = 1

// Kind says why a backup was taken. It is not stored in the database, so it
// has no reference table (API§2.11).
type Kind string

// The four kinds of API§2.11.
const (
	KindScheduled  Kind = "scheduled"
	KindManual     Kind = "manual"
	KindPreUpgrade Kind = "pre-upgrade"
	KindPreRestore Kind = "pre-restore"
)

// JSON returns the wire form of the kind: SCHEDULED, MANUAL, PRE_UPGRADE,
// PRE_RESTORE.
func (k Kind) JSON() string {
	return strings.ToUpper(strings.ReplaceAll(string(k), "-", "_"))
}

// Valid reports whether k is one of the four kinds.
func (k Kind) Valid() bool {
	switch k {
	case KindScheduled, KindManual, KindPreUpgrade, KindPreRestore:
		return true
	}
	return false
}

// Manifest is the manifest.json entry of an archive.
type Manifest struct {
	FormatVersion int       `json:"formatVersion"`
	AppVersion    string    `json:"appVersion"`
	SchemaVersion string    `json:"schemaVersion"`
	CreatedAt     time.Time `json:"createdAt"`
	Kind          string    `json:"kind"`
}

// Info is one archive as the listing reports it.
type Info struct {
	Name       string
	SizeBytes  int64
	CreatedAt  time.Time
	AppVersion string
	Kind       Kind
}

// namePattern is the file name of an archive (API§2.11): the UTC timestamp,
// the kind, and an optional -2, -3, … clash counter before .zip.
var namePattern = regexp.MustCompile(`^thicket-backup-(\d{8}-\d{6})-(scheduled|manual|pre-upgrade|pre-restore)(?:-(\d+))?\.zip$`)

// ParseName splits an archive file name into its kind and creation time.
func ParseName(name string) (kind Kind, createdAt time.Time, ok bool) {
	m := namePattern.FindStringSubmatch(name)
	if m == nil {
		return Kind(""), time.Time{}, false
	}
	t, err := time.Parse("20060102-150405", m[1])
	if err != nil {
		return Kind(""), time.Time{}, false
	}
	return Kind(m[2]), t.UTC(), true
}

// allocateName returns the archive name for now and kind in dir, adding a
// -2, -3, … counter when a file with that name already exists.
func allocateName(dir string, kind Kind, now time.Time) string {
	base := fmt.Sprintf("thicket-backup-%s-%s", now.Format("20060102-150405"), kind)
	name := base + ".zip"
	for n := 2; ; n++ {
		if _, err := os.Stat(filepath.Join(dir, name)); errors.Is(err, fs.ErrNotExist) {
			return name
		} else if err != nil {
			return base + ".zip" // Stat failed for another reason; Create reports it
		}
		name = fmt.Sprintf("%s-%d.zip", base, n)
	}
}

// Dir returns the backup folder inside the data directory.
func Dir(dataDir string) string { return filepath.Join(dataDir, "backups") }

// Params are the inputs of one backup.
type Params struct {
	DatabaseURL   string // the live database, for pg_dump
	DataDir       string // the data directory; files.tar holds <DataDir>/files
	Kind          Kind
	AppVersion    string
	SchemaVersion string // newest applied migration (LatestSchemaVersion)
	Now           time.Time
}

// Create writes one backup archive and returns its info. The dump is taken
// before the files; a file that disappears while being archived is skipped.
// The archive is written under a temporary name and renamed when complete,
// with file mode 0600 (API§2.11).
func Create(ctx context.Context, p Params) (Info, error) {
	if !p.Kind.Valid() {
		return Info{}, fmt.Errorf("backup: unknown kind %q", p.Kind)
	}
	if p.Now.IsZero() {
		p.Now = time.Now().UTC()
	}
	dir := Dir(p.DataDir)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return Info{}, fmt.Errorf("backup: create %s: %w", dir, err)
	}
	if _, err := exec.LookPath("pg_dump"); err != nil {
		return Info{}, fmt.Errorf("backup: pg_dump not found on PATH (install postgresql-client matching the server): %w", err)
	}

	// The dump first, into a temporary file: pg_dump wants a real file for
	// the custom format, and the archive is only assembled once it exists.
	dumpPath, err := dumpDatabase(ctx, p.DatabaseURL)
	if err != nil {
		return Info{}, err
	}
	defer func() { _ = os.Remove(dumpPath) }()

	name := allocateName(dir, p.Kind, p.Now)
	tmpPath := filepath.Join(dir, name+".tmp")
	info, err := writeArchive(tmpPath, dumpPath, filepath.Join(p.DataDir, "files"), Manifest{
		FormatVersion: FormatVersion,
		AppVersion:    p.AppVersion,
		SchemaVersion: p.SchemaVersion,
		CreatedAt:     p.Now,
		Kind:          p.Kind.JSON(),
	})
	if err != nil {
		_ = os.Remove(tmpPath)
		return Info{}, err
	}
	if err := os.Rename(tmpPath, filepath.Join(dir, name)); err != nil {
		_ = os.Remove(tmpPath)
		return Info{}, fmt.Errorf("backup: rename into place: %w", err)
	}
	info.Name = name
	return info, nil
}

// dumpDatabase runs pg_dump --format=custom into a temporary file. The
// password goes to the tool in PGPASSWORD, never as an argument (API§2.11).
func dumpDatabase(ctx context.Context, databaseURL string) (string, error) {
	u, err := url.Parse(databaseURL)
	if err != nil {
		return "", fmt.Errorf("backup: parse database URL: %w", err)
	}
	f, err := os.CreateTemp("", "thicket-dump-*.tmp")
	if err != nil {
		return "", fmt.Errorf("backup: create dump temp file: %w", err)
	}
	name := f.Name()
	_ = f.Close()

	// Password out of the URL and into the environment.
	env := os.Environ()
	if pw, ok := u.User.Password(); ok {
		env = append(env, "PGPASSWORD="+pw)
		u.User = url.User(u.User.Username())
	}
	cmd := exec.CommandContext(ctx, "pg_dump", "--format=custom", "--file="+name, u.String())
	cmd.Env = env
	if out, err := cmd.CombinedOutput(); err != nil {
		_ = os.Remove(name)
		return "", fmt.Errorf("backup: pg_dump: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return name, nil
}

// writeArchive assembles the ZIP at path from the dump file, the attachment
// folder and the manifest, and returns its info without a name (Create fills
// that in after the rename).
func writeArchive(path, dumpFile, filesDir string, m Manifest) (Info, error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return Info{}, fmt.Errorf("backup: create archive: %w", err)
	}
	zw := zip.NewWriter(f)

	manifest, err := json.Marshal(m)
	if err != nil {
		_ = f.Close()
		return Info{}, fmt.Errorf("backup: encode manifest: %w", err)
	}
	writeEntry := func(name string, r io.Reader) error {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate})
		if err != nil {
			return err
		}
		_, err = io.Copy(w, r)
		return err
	}
	if err := writeEntry("manifest.json", strings.NewReader(string(manifest))); err != nil {
		_ = zw.Close()
		_ = f.Close()
		return Info{}, fmt.Errorf("backup: write manifest: %w", err)
	}
	dump, err := os.Open(dumpFile)
	if err != nil {
		_ = zw.Close()
		_ = f.Close()
		return Info{}, fmt.Errorf("backup: open dump: %w", err)
	}
	if err := writeEntry("database.dump", dump); err != nil {
		_ = dump.Close()
		_ = zw.Close()
		_ = f.Close()
		return Info{}, fmt.Errorf("backup: write dump: %w", err)
	}
	_ = dump.Close()

	if err := writeFilesTar(zw, filesDir); err != nil {
		_ = zw.Close()
		_ = f.Close()
		return Info{}, err
	}
	if err := zw.Close(); err != nil {
		_ = f.Close()
		return Info{}, fmt.Errorf("backup: close archive: %w", err)
	}
	if err := f.Close(); err != nil {
		return Info{}, fmt.Errorf("backup: close archive: %w", err)
	}
	st, err := os.Stat(path)
	if err != nil {
		return Info{}, fmt.Errorf("backup: stat archive: %w", err)
	}
	return Info{SizeBytes: st.Size(), CreatedAt: m.CreatedAt, AppVersion: m.AppVersion, Kind: Kind(strings.ToLower(strings.ReplaceAll(m.Kind, "_", "-")))}, nil
}

// writeFilesTar archives filesDir as the files.tar entry. Files that vanish
// while being archived are skipped (API§2.11); other read errors fail the
// backup.
func writeFilesTar(zw *zip.Writer, filesDir string) error {
	w, err := zw.CreateHeader(&zip.FileHeader{Name: "files.tar", Method: zip.Deflate})
	if err != nil {
		return fmt.Errorf("backup: create files.tar: %w", err)
	}
	tw := tar.NewWriter(w)
	err = filepath.WalkDir(filesDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil // the data directory may not exist yet
			}
			return err
		}
		rel, err := filepath.Rel(filesDir, p)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if name == "." {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil // vanished while being archived: skip
			}
			return err
		}
		if !info.Mode().IsRegular() {
			if d.IsDir() {
				return tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeDir, Mode: 0o750})
			}
			return nil // symlinks and other specials are not archived
		}
		f, err := os.Open(p)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil // vanished while being archived: skip
			}
			return err
		}
		defer func() { _ = f.Close() }()
		hdr := &tar.Header{
			Name: name, Typeflag: tar.TypeReg, Mode: int64(info.Mode().Perm()),
			Size: info.Size(), ModTime: info.ModTime(), Format: tar.FormatPAX,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		_, err = io.Copy(tw, f)
		return err
	})
	if err != nil {
		_ = tw.Close()
		return fmt.Errorf("backup: archive files: %w", err)
	}
	if err := tw.Close(); err != nil {
		return fmt.Errorf("backup: close files.tar: %w", err)
	}
	return nil
}

// ErrInvalidArchive marks an archive that must not be restored or listed.
var ErrInvalidArchive = errors.New("invalid backup archive")

// Validate checks an archive at path: the manifest must decode with
// FormatVersion 1, database.dump and files.tar must be present, and every
// files.tar entry must be a regular file or a folder with a clean relative
// path (API§2.11 step 1).
func Validate(path string) (Manifest, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return Manifest{}, fmt.Errorf("%w: %w", ErrInvalidArchive, err)
	}
	defer func() { _ = zr.Close() }()

	file := zipFile(&zr.Reader, "manifest.json")
	if file == nil {
		return Manifest{}, fmt.Errorf("%w: no manifest.json", ErrInvalidArchive)
	}
	rc, err := file.Open()
	if err != nil {
		return Manifest{}, fmt.Errorf("%w: manifest.json: %w", ErrInvalidArchive, err)
	}
	defer func() { _ = rc.Close() }()
	var m Manifest
	if err := json.NewDecoder(rc).Decode(&m); err != nil {
		return Manifest{}, fmt.Errorf("%w: manifest.json: %w", ErrInvalidArchive, err)
	}
	if m.FormatVersion != FormatVersion {
		return Manifest{}, fmt.Errorf("%w: formatVersion %d, this build writes %d", ErrInvalidArchive, m.FormatVersion, FormatVersion)
	}
	for _, name := range []string{"database.dump", "files.tar"} {
		if zipFile(&zr.Reader, name) == nil {
			return Manifest{}, fmt.Errorf("%w: no %s", ErrInvalidArchive, name)
		}
	}
	if err := validateFilesTar(zipFile(&zr.Reader, "files.tar")); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

// validateFilesTar walks the files.tar entry and rejects entries that are
// neither a regular file nor a folder, or whose path escapes the folder.
func validateFilesTar(f *zip.File) error {
	if f == nil {
		return fmt.Errorf("%w: no files.tar", ErrInvalidArchive)
	}
	rc, err := f.Open()
	if err != nil {
		return fmt.Errorf("%w: files.tar: %w", ErrInvalidArchive, err)
	}
	defer func() { _ = rc.Close() }()
	tr := tar.NewReader(rc)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%w: files.tar: %w", ErrInvalidArchive, err)
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeDir {
			return fmt.Errorf("%w: files.tar entry %q is not a regular file or folder", ErrInvalidArchive, hdr.Name)
		}
		if !cleanRel(hdr.Name) {
			return fmt.Errorf("%w: files.tar entry %q has an unsafe path", ErrInvalidArchive, hdr.Name)
		}
	}
}

// cleanRel reports whether name is a clean relative path with no .. segment.
func cleanRel(name string) bool {
	if filepath.IsAbs(name) || path.IsAbs(name) || strings.HasPrefix(name, "\\") {
		return false
	}
	cleaned := path.Clean(name)
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return false
	}
	return cleaned == name || cleaned == strings.TrimSuffix(name, "/")
}

// readManifest decodes only the archive's manifest.json. It does not check
// database.dump or files.tar; that is Validate's job for upload and restore.
func readManifest(path string) (Manifest, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return Manifest{}, fmt.Errorf("backup: open %s: %w", path, err)
	}
	defer func() { _ = zr.Close() }()

	file := zipFile(&zr.Reader, "manifest.json")
	if file == nil {
		return Manifest{}, fmt.Errorf("backup: no manifest.json in %s", path)
	}
	rc, err := file.Open()
	if err != nil {
		return Manifest{}, fmt.Errorf("backup: manifest.json in %s: %w", path, err)
	}
	defer func() { _ = rc.Close() }()
	var m Manifest
	if err := json.NewDecoder(rc).Decode(&m); err != nil {
		return Manifest{}, fmt.Errorf("backup: decode manifest.json in %s: %w", path, err)
	}
	return m, nil
}

// List returns the archives in dir, newest first. It reads only each archive's
// manifest.json (R8-F12): listing must not decompress files.tar. An archive
// whose manifest cannot be read keeps an empty AppVersion; the listing itself
// never fails on one bad file.
func List(dir string) ([]Info, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("backup: list %s: %w", dir, err)
	}
	var out []Info
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		kind, createdAt, ok := ParseName(e.Name())
		if !ok {
			continue
		}
		st, err := e.Info()
		if err != nil {
			continue
		}
		info := Info{Name: e.Name(), SizeBytes: st.Size(), CreatedAt: createdAt, Kind: kind}
		if m, err := readManifest(filepath.Join(dir, e.Name())); err == nil {
			info.AppVersion = m.AppVersion
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].Name > out[j].Name
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out, nil
}

// Prune removes the oldest backups of kind beyond keep, so keep remain.
// SCHEDULED keeps the caller's keep (backup.keep); PRE_UPGRADE and
// PRE_RESTORE always keep 3; MANUAL is never pruned (API§2.11). Named files
// in preserve are never removed, even if they fall past keep (for example the
// archive a restore is running from). It returns the names it removed.
func Prune(dir string, kind Kind, keep int, preserve ...string) ([]string, error) {
	if kind == KindManual {
		return nil, nil
	}
	if kind == KindPreUpgrade || kind == KindPreRestore {
		keep = 3
	}
	items, err := List(dir)
	if err != nil {
		return nil, err
	}
	var ofKind []Info
	for _, it := range items {
		if it.Kind == kind {
			ofKind = append(ofKind, it)
		}
	}
	if len(ofKind) <= keep {
		return nil, nil
	}
	protected := make(map[string]bool, len(preserve))
	for _, n := range preserve {
		protected[n] = true
	}
	// List is newest first: everything past keep is oldest and goes, except
	// the protected names.
	var removed []string
	for _, it := range ofKind[keep:] {
		if protected[it.Name] {
			continue
		}
		if err := os.Remove(filepath.Join(dir, it.Name)); err != nil {
			return removed, fmt.Errorf("backup: prune %s: %w", it.Name, err)
		}
		removed = append(removed, it.Name)
	}
	return removed, nil
}

// LatestSchemaVersion returns the newest applied migration version, as the
// schema_migrations table records it (ADR-0015 allows the raw read here).
func LatestSchemaVersion(ctx context.Context, pool *pgxpool.Pool) (string, error) {
	var version string
	err := pool.QueryRow(ctx, "SELECT COALESCE(max(version), '') FROM schema_migrations").Scan(&version)
	if err != nil {
		return "", fmt.Errorf("backup: latest schema version: %w", err)
	}
	return version, nil
}

// LatestSchemaVersionConn is LatestSchemaVersion over one connection. The
// restore uses it on its live-database connection, which has no pool.
func LatestSchemaVersionConn(ctx context.Context, conn *pgx.Conn) (string, error) {
	var version string
	err := conn.QueryRow(ctx, "SELECT COALESCE(max(version), '') FROM schema_migrations").Scan(&version)
	if err != nil {
		return "", fmt.Errorf("backup: latest schema version: %w", err)
	}
	return version, nil
}

// zipFile finds one entry of an open archive by name.
func zipFile(zr *zip.Reader, name string) *zip.File {
	for _, f := range zr.File {
		if f.Name == name {
			return f
		}
	}
	return nil
}
