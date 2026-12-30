package backup

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseName(t *testing.T) {
	for name, want := range map[string]struct {
		kind Kind
		at   string
	}{
		"thicket-backup-20261229-155227-manual.zip":        {KindManual, "2026-12-29 15:52:27 +0000 UTC"},
		"thicket-backup-20260101-000000-scheduled.zip":     {KindScheduled, "2026-01-01 00:00:00 +0000 UTC"},
		"thicket-backup-20260101-000000-pre-upgrade.zip":   {KindPreUpgrade, "2026-01-01 00:00:00 +0000 UTC"},
		"thicket-backup-20260101-000000-pre-restore-2.zip": {KindPreRestore, "2026-01-01 00:00:00 +0000 UTC"},
	} {
		kind, at, ok := ParseName(name)
		if !ok || kind != want.kind || !at.Equal(parse(want.at)) {
			t.Errorf("ParseName(%q) = %q, %v, %v", name, kind, at, ok)
		}
	}
	for _, bad := range []string{
		"", "thicket-backup.zip", "thicket-backup-20261229-155227-daily.zip",
		"thicket-backup-20261229-155227-MANUAL.zip", "notes.txt",
		"thicket-backup-20261229-155227-manual.tar.gz",
	} {
		if _, _, ok := ParseName(bad); ok {
			t.Errorf("ParseName(%q) accepted a non-backup name", bad)
		}
	}
}

func parse(s string) time.Time {
	tm, err := time.Parse("2006-01-02 15:04:05 -0700 MST", s)
	if err != nil {
		panic(err)
	}
	return tm
}

// TestListReadsOnlyTheManifest proves List reports an archive from its
// manifest.json alone: one with a corrupt files.tar is still listed, while
// Validate (upload and restore) still rejects it (R8-F12).
func TestListReadsOnlyTheManifest(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "thicket-backup-20261229-170000-manual.zip")

	m := Manifest{FormatVersion: FormatVersion, AppVersion: "v9.9.9-test", SchemaVersion: "20261229155227", CreatedAt: time.Date(2026, 12, 29, 17, 0, 0, 0, time.UTC), Kind: string(KindManual)}
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(out)
	addZipEntry(t, zw, "manifest.json", mustJSON(m))
	// The other parts exist but files.tar is garbage: List never looks.
	addZipEntry(t, zw, "database.dump", []byte("not a real dump"))
	addZipEntry(t, zw, "files.tar", []byte("\x01\x02corrupt-tar"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	_ = out.Close()

	items, err := List(dir)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(items) != 1 || items[0].Name != filepath.Base(path) {
		t.Fatalf("List = %+v, want the one archive", items)
	} else if items[0].AppVersion != "v9.9.9-test" {
		t.Errorf("AppVersion = %q, want v9.9.9-test from the manifest", items[0].AppVersion)
	}

	if _, err := Validate(path); !errors.Is(err, ErrInvalidArchive) {
		t.Errorf("Validate err = %v; want ErrInvalidArchive", err)
	}
}

func addZipEntry(t *testing.T, zw *zip.Writer, name string, data []byte) {
	t.Helper()
	w, err := zw.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(data); err != nil {
		t.Fatal(err)
	}
}

func mustJSON(v any) []byte {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return data
}

func TestKindJSON(t *testing.T) {
	for kind, want := range map[Kind]string{
		KindScheduled:  "SCHEDULED",
		KindManual:     "MANUAL",
		KindPreUpgrade: "PRE_UPGRADE",
		KindPreRestore: "PRE_RESTORE",
	} {
		if kind.JSON() != want || !kind.Valid() {
			t.Errorf("%q JSON = %q, want %q", kind, kind.JSON(), want)
		}
	}
	if Kind("daily").Valid() {
		t.Error("daily accepted as a kind")
	}
}

func TestAllocateNameClashes(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 29, 15, 52, 27, 0, time.UTC)
	base := "thicket-backup-20261229-155227-manual.zip"
	if got := allocateName(dir, KindManual, now); got != base {
		t.Fatalf("first name = %q, want %q", got, base)
	}
	if err := os.WriteFile(filepath.Join(dir, base), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, want := allocateName(dir, KindManual, now), base[:len(base)-4]+"-2.zip"; got != want {
		t.Errorf("first clash = %q, want %q", got, want)
	}
	if err := os.WriteFile(filepath.Join(dir, base[:len(base)-4]+"-2.zip"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, want := allocateName(dir, KindManual, now), base[:len(base)-4]+"-3.zip"; got != want {
		t.Errorf("second clash = %q, want %q", got, want)
	}
}

// touchBackup creates an empty file with a valid archive name in dir.
func touchBackup(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestPrunePerKind(t *testing.T) {
	dir := t.TempDir()
	// Five scheduled, three pre-upgrade, two pre-restore, two manual.
	for i := 1; i <= 5; i++ {
		touchBackup(t, dir, "thicket-backup-2026010"+itoa(i)+"-000000-scheduled.zip")
	}
	for i := 1; i <= 3; i++ {
		touchBackup(t, dir, "thicket-backup-2026010"+itoa(i)+"-000000-pre-upgrade.zip")
		touchBackup(t, dir, "thicket-backup-2026020"+itoa(i)+"-000000-pre-restore.zip")
		touchBackup(t, dir, "thicket-backup-2026030"+itoa(i)+"-000000-manual.zip")
	}

	removed, err := Prune(dir, KindScheduled, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 3 {
		t.Errorf("scheduled removed = %v, want the 3 oldest", removed)
	}
	// The oldest of each kind is the lowest day number.
	for _, want := range []string{
		"thicket-backup-20260101-000000-scheduled.zip",
		"thicket-backup-20260102-000000-scheduled.zip",
		"thicket-backup-20260103-000000-scheduled.zip",
	} {
		if !contains(removed, want) {
			t.Errorf("removed = %v, missing %q", removed, want)
		}
	}

	// PRE_UPGRADE always keeps 3, whatever keep says.
	removed, err = Prune(dir, KindPreUpgrade, 99)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 0 {
		t.Errorf("pre-upgrade removed = %v, want none (3 of 3 kept)", removed)
	}
	touchBackup(t, dir, "thicket-backup-20260401-000000-pre-upgrade.zip")
	touchBackup(t, dir, "thicket-backup-20260402-000000-pre-upgrade.zip")
	removed, err = Prune(dir, KindPreUpgrade, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 2 || !contains(removed, "thicket-backup-20260101-000000-pre-upgrade.zip") {
		t.Errorf("pre-upgrade removed = %v, want the 2 oldest of 5", removed)
	}

	// MANUAL is never pruned.
	removed, err = Prune(dir, KindManual, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 0 {
		t.Errorf("manual removed = %v, want none", removed)
	}

	// A protected name is never removed, even when it falls past keep.
	touchBackup(t, dir, "thicket-backup-20260501-000000-pre-upgrade.zip")
	touchBackup(t, dir, "thicket-backup-20260502-000000-pre-upgrade.zip")
	removed, err = Prune(dir, KindPreUpgrade, 0, "thicket-backup-20260103-000000-pre-upgrade.zip")
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || removed[0] != "thicket-backup-20260401-000000-pre-upgrade.zip" {
		t.Errorf("pre-upgrade removed = %v, want only the unprotected oldest", removed)
	}
	if _, err := os.Stat(filepath.Join(dir, "thicket-backup-20260103-000000-pre-upgrade.zip")); err != nil {
		t.Errorf("protected file was removed: %v", err)
	}
}

func TestValidateArchive(t *testing.T) {
	good := Manifest{FormatVersion: 1, AppVersion: "v0.7.0", SchemaVersion: "20261229155227", CreatedAt: time.Now().UTC(), Kind: "MANUAL"}
	goodTar := simpleTar(t, tar.Header{Name: "a/b.txt", Typeflag: tar.TypeReg, Size: 5}, "hello")

	m, err := Validate(writeZip(t, good, map[string][]byte{"database.dump": {1, 2, 3}, "files.tar": goodTar}))
	if err != nil {
		t.Fatalf("valid archive rejected: %v", err)
	}
	if m.AppVersion != "v0.7.0" || m.Kind != "MANUAL" {
		t.Errorf("manifest = %+v", m)
	}

	cases := map[string]string{
		"no manifest":      writeRawZip(t, map[string][]byte{"database.dump": nil, "files.tar": goodTar}),
		"broken manifest":  writeRawZip(t, map[string][]byte{"manifest.json": []byte("{"), "database.dump": nil, "files.tar": goodTar}),
		"formatVersion 2":  writeZip(t, withFormat(2), map[string][]byte{"database.dump": nil, "files.tar": goodTar}),
		"no database.dump": writeZip(t, good, map[string][]byte{"files.tar": goodTar}),
		"no files.tar":     writeZip(t, good, map[string][]byte{"database.dump": nil}),
		"tar not a tar":    writeZip(t, good, map[string][]byte{"database.dump": nil, "files.tar": []byte("junk")}),
		"absolute entry":   writeZip(t, good, map[string][]byte{"database.dump": nil, "files.tar": simpleTar(t, tar.Header{Name: "/etc/passwd", Typeflag: tar.TypeReg}, "")}),
		"parent entry":     writeZip(t, good, map[string][]byte{"database.dump": nil, "files.tar": simpleTar(t, tar.Header{Name: "../evil", Typeflag: tar.TypeReg}, "")}),
		"symlink entry":    writeZip(t, good, map[string][]byte{"database.dump": nil, "files.tar": simpleTar(t, tar.Header{Name: "link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"}, "")}),
	}
	for name, path := range cases {
		if _, err := Validate(path); err == nil || !strings.Contains(err.Error(), "invalid backup archive") {
			t.Errorf("%s: Validate err = %v, want ErrInvalidArchive", name, err)
		}
	}
}

func withFormat(v int) Manifest {
	m := Manifest{FormatVersion: 1, AppVersion: "v0.7.0", CreatedAt: time.Now().UTC(), Kind: "MANUAL"}
	m.FormatVersion = v
	return m
}

func writeZip(t *testing.T, m Manifest, entries map[string][]byte) string {
	t.Helper()
	manifest, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	all := map[string][]byte{"manifest.json": manifest}
	for k, v := range entries {
		all[k] = v
	}
	return writeRawZip(t, all)
}

func writeRawZip(t *testing.T, entries map[string][]byte) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "archive.zip")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func simpleTar(t *testing.T, hdr tar.Header, content string) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	if err := tw.WriteHeader(&hdr); err != nil {
		t.Fatal(err)
	}
	if hdr.Typeflag == tar.TypeReg && content != "" {
		if _, err := io.Copy(tw, strings.NewReader(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for ; i > 0; i /= 10 {
		b = append([]byte{byte('0' + i%10)}, b...)
	}
	return string(b)
}
