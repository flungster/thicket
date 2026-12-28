package transfer

// The zip-slip and zip-bomb guards (MD§7.1) and the IMPORT job dispatch,
// without a database: the guards read archives from disk and the router
// only looks at payloads.

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flungster/thicket/apps/api/internal/db"
)

// writeZip builds an archive on disk from name → content pairs; a name
// ending in "/" is a directory entry.
func writeZip(t *testing.T, entries map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range entries {
		if strings.HasSuffix(name, "/") {
			// A directory entry: create it, write nothing.
			if _, err := zw.Create(name); err != nil {
				t.Fatal(err)
			}
			continue
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "upload.zip")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestZipGuardAcceptsCleanArchive(t *testing.T) {
	path := writeZip(t, map[string]string{
		"space/_space.yaml":    "name: Homelab\n",
		"space/Notes.md":       "# Notes\n",
		"space/Notes/child.md": "# Child\n",
		"space/notes/":         "",
	})
	zr, closeZip, err := checkZipSafely(path)
	if err != nil {
		t.Fatalf("clean archive refused: %v", err)
	}
	defer closeZip()
	if len(zr.File) != 4 {
		t.Errorf("entries = %d, want 4", len(zr.File))
	}
}

func TestZipGuardRefusals(t *testing.T) {
	cases := map[string]map[string]string{
		"parent escape":   {"../evil.md": "x"},
		"nested escape":   {"space/../../evil.md": "x"},
		"absolute path":   {"/etc/passwd": "x"},
		"backslashes":     {`space\evil.md`: "x"},
		"root only":       {"/": ""},
		"duplicate paths": {"a/./b.md": "x", "a/b.md": "y"},
	}
	for name, entries := range cases {
		t.Run(name, func(t *testing.T) {
			path := writeZip(t, entries)
			_, _, err := checkZipSafely(path)
			if !errors.Is(err, ErrUnsafeZip) {
				t.Fatalf("err = %v, want ErrUnsafeZip", err)
			}
		})
	}
}

func TestZipGuardLimits(t *testing.T) {
	// The entry cap: two entries under a limit of one.
	path := writeZip(t, map[string]string{"a.md": "x", "b.md": "y"})
	_, _, err := checkZipLimits(path, zipLimits{entries: 1, uncompressed: MaxUncompressedBytes})
	if !errors.Is(err, ErrUnsafeZip) {
		t.Fatalf("entry cap: err = %v, want ErrUnsafeZip", err)
	}

	// The uncompressed cap: one 10-byte entry over a 5-byte budget.
	path = writeZip(t, map[string]string{"a.md": "0123456789"})
	_, _, err = checkZipLimits(path, zipLimits{entries: 10, uncompressed: 5})
	if !errors.Is(err, ErrUnsafeZip) {
		t.Fatalf("size cap: err = %v, want ErrUnsafeZip", err)
	}

	// A missing file is unsafe too.
	_, _, err = checkZipLimits(filepath.Join(t.TempDir(), "nope.zip"), zipLimits{})
	if !errors.Is(err, ErrUnsafeZip) {
		t.Fatalf("missing file: err = %v, want ErrUnsafeZip", err)
	}
}

func TestReadEntrySafeCapsAtDeclaredSize(t *testing.T) {
	data, err := ReadEntrySafe(strings.NewReader("hello"), 5)
	if err != nil || string(data) != "hello" {
		t.Fatalf("data = %q, err = %v", data, err)
	}
	if _, err := ReadEntrySafe(strings.NewReader("toolong!"), 5); !errors.Is(err, ErrUnsafeZip) {
		t.Fatalf("oversized read: err = %v, want ErrUnsafeZip", err)
	}
}

func TestImportDispatchRoutesByPayload(t *testing.T) {
	csvCalled, zipCalled := false, false
	csv := func(context.Context, *db.Queries, json.RawMessage) (json.RawMessage, error) {
		csvCalled = true
		return nil, nil
	}
	zipHandler := func(context.Context, *db.Queries, json.RawMessage) (json.RawMessage, error) {
		zipCalled = true
		return nil, nil
	}
	dispatch := ImportDispatch(csv, zipHandler)
	ctx := context.Background()

	if _, err := dispatch(ctx, nil, json.RawMessage(`{"collectionId":"x"}`)); err != nil {
		t.Fatal(err)
	}
	if !csvCalled {
		t.Error("CSV payload did not reach the CSV handler")
	}
	if _, err := dispatch(ctx, nil, json.RawMessage(`{"source":"THICKET"}`)); err != nil {
		t.Fatal(err)
	}
	if !zipCalled {
		t.Error("ZIP payload did not reach the ZIP handler")
	}
	if _, err := dispatch(ctx, nil, json.RawMessage(`{}`)); err == nil {
		t.Error("empty payload dispatched without error")
	}
}
