package file

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
)

func TestSanitizeFilename(t *testing.T) {
	tests := []struct{ in, want string }{
		{"photo.png", "photo.png"},
		{"../../etc/passwd", "etcpasswd"},
		{"weird\x00name.txt", "weirdname.txt"},
		{"  spaced   out  .md", "spaced out .md"},
		{"", "file"},
		{".hidden", "hidden"},
	}
	for _, tt := range tests {
		if got := SanitizeFilename(tt.in); got != tt.want {
			t.Errorf("SanitizeFilename(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}

	// Long names keep the extension and stay ≤ 255 bytes.
	long := strings.Repeat("a", 300) + ".txt"
	got := SanitizeFilename(long)
	if len(got) > 255 || !strings.HasSuffix(got, ".txt") {
		t.Errorf("long name: len=%d suffix=%q", len(got), got[len(got)-4:])
	}
}

func TestLocalStorePutOpenDedup(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store, err := NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	body := []byte("hello blobs")
	sum1, size1, key1, err := store.Put(ctx, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if size1 != int64(len(body)) {
		t.Errorf("size = %d, want %d", size1, len(body))
	}
	if !strings.HasPrefix(key1, "sha256/") {
		t.Errorf("key = %q, want sha256/... shape", key1)
	}

	// Identical content: same key, no second blob write.
	sum2, _, key2, err := store.Put(ctx, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if sum1 != sum2 || key1 != key2 {
		t.Errorf("dedup failed: %q/%q vs %q/%q", sum1, key1, sum2, key2)
	}

	rc, err := store.Open(ctx, key1)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rc.Close() }()
	got, _ := io.ReadAll(rc)
	if !bytes.Equal(got, body) {
		t.Errorf("Open returned %q, want %q", got, body)
	}

	// Deleting a missing key is not an error.
	if err := store.Delete(ctx, "sha256/00/00/"+strings.Repeat("0", 64)); err != nil {
		t.Errorf("Delete missing: %v", err)
	}
	if err := store.Delete(ctx, key1); err != nil {
		t.Errorf("Delete: %v", err)
	}
	if _, err := store.Open(ctx, key1); err == nil {
		t.Error("Open after Delete should fail")
	}
}

func TestLocalStoreRejectsBadKeys(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store, err := NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"../escape", "sha256/zz/zz/" + strings.Repeat("f", 64), "other/key"} {
		if _, err := store.Open(ctx, key); err == nil {
			t.Errorf("Open(%q) should fail", key)
		}
	}
}

func TestSniffMIME(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n" + strings.Repeat("x", 32))
	if got := sniffMIME("picture.png", png); got != "image/png" {
		t.Errorf("sniffMIME(png) = %q, want image/png", got)
	}
	// Plain text refines via the extension.
	if got := sniffMIME("notes.md", []byte("# heading\n")); got != "text/markdown" && got != "text/plain" {
		t.Errorf("sniffMIME(md) = %q", got)
	}
}

func TestDeniedMIME(t *testing.T) {
	for _, denied := range []string{"text/html", "image/svg+xml", "application/javascript", "application/x-msdownload"} {
		if !DeniedMIME(denied) {
			t.Errorf("%q should be denied", denied)
		}
	}
	if DeniedMIME("image/png") {
		t.Error("image/png must not be denied")
	}
}
