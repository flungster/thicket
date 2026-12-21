// Package file stores and serves attachments (specs/api.md §2.5,
// specs/markdown.md §4). Blobs are content-addressed via BlobStore; the
// attachments table records what was uploaded and to which page.
package file

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// BlobStore persists attachment bytes content-addressed (specs/markdown.md §4).
type BlobStore interface {
	// Put stores r and returns its sha256 (hex), size and storage key.
	Put(ctx context.Context, r io.Reader) (sha256Hex string, size int64, key string, err error)
	// Open returns the blob stored under key.
	Open(ctx context.Context, key string) (io.ReadCloser, error)
	// Delete removes the blob under key; missing keys are not an error.
	Delete(ctx context.Context, key string) error
}

// ErrDeniedType is a MIME type on the deny list (specs/api.md §2.5).
var ErrDeniedType = errors.New("denied content type")

// ErrTooLarge is a read that exceeded the size cap.
var ErrTooLarge = errors.New("upload too large")

// deniedMimeTypes are never stored as-is; they may only be served as
// attachment downloads. Uploads of these types are rejected (415).
var deniedMimeTypes = map[string]bool{
	"text/html":                true,
	"image/svg+xml":            true,
	"application/javascript":   true,
	"application/x-msdownload": true,
}

// DeniedMIME reports whether a MIME type is on the deny list.
func DeniedMIME(mimeType string) bool {
	return deniedMimeTypes[strings.ToLower(mimeType)]
}

var filenameStrip = regexp.MustCompile("[\x00-\x1f/\\\\]")

// SanitizeFilename applies specs/markdown.md §4: strip path separators and
// control characters, collapse whitespace, max 255 bytes, keep extension.
func SanitizeFilename(name string) string {
	name = filenameStrip.ReplaceAllString(name, "")
	name = strings.Join(strings.Fields(name), " ")
	name = strings.Trim(name, " .")
	if name == "" {
		name = "file"
	}
	// Cap at 255 bytes, keeping the extension.
	if len(name) <= 255 {
		return name
	}
	ext := filepath.Ext(name)
	if len(ext) > 10 {
		ext = ""
	}
	base := []byte(name[:len(name)-len(ext)])
	max := 255 - len(ext)
	if len(base) > max {
		base = base[:max]
	}
	// Do not cut a UTF-8 rune in half.
	for len(base) > 0 && base[len(base)-1]&0xC0 == 0x80 {
		base = base[:len(base)-1]
	}
	return string(base) + ext
}

// LocalStore writes blobs under <root>/sha256/<hh>/<hh>/<full-hex>: the file
// is written to a temp file, hashed while copying and atomically renamed.
// Identical uploads share one blob (specs/markdown.md §4).
type LocalStore struct {
	root string
}

// NewLocalStore returns a BlobStore rooted at dir, creating it if needed.
func NewLocalStore(dir string) (*LocalStore, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("create blob dir: %w", err)
	}
	return &LocalStore{root: dir}, nil
}

// Put implements BlobStore.
func (s *LocalStore) Put(_ context.Context, r io.Reader) (string, int64, string, error) {
	h := sha256.New()
	tmp, err := os.CreateTemp(s.root, ".upload-*")
	if err != nil {
		return "", 0, "", fmt.Errorf("temp blob: %w", err)
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()

	size, err := io.Copy(io.MultiWriter(tmp, h), r)
	if err != nil {
		return "", 0, "", fmt.Errorf("write blob: %w", err)
	}
	hexSum := hex.EncodeToString(h.Sum(nil))
	key := "sha256/" + hexSum[:2] + "/" + hexSum[2:4] + "/" + hexSum
	final := filepath.Join(s.root, filepath.FromSlash(key))

	if err := os.MkdirAll(filepath.Dir(final), 0o750); err != nil {
		return "", 0, "", fmt.Errorf("blob dir: %w", err)
	}
	// Content-addressed: an identical blob may already exist.
	if _, err := os.Stat(final); err == nil {
		return hexSum, size, key, nil
	}
	if err := tmp.Close(); err != nil {
		return "", 0, "", fmt.Errorf("close blob: %w", err)
	}
	if err := os.Rename(tmp.Name(), final); err != nil {
		return "", 0, "", fmt.Errorf("rename blob: %w", err)
	}
	if err := os.Chmod(final, 0o440); err != nil {
		return "", 0, "", fmt.Errorf("chmod blob: %w", err)
	}
	return hexSum, size, key, nil
}

// Open implements BlobStore.
func (s *LocalStore) Open(_ context.Context, key string) (io.ReadCloser, error) {
	path, err := s.resolve(key)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("blob %q missing", key)
		}
		return nil, err
	}
	return f, nil
}

// Delete implements BlobStore; a missing blob is not an error.
func (s *LocalStore) Delete(_ context.Context, key string) error {
	path, err := s.resolve(key)
	if err != nil {
		if errors.Is(err, errBadKey) {
			return nil
		}
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

var errBadKey = errors.New("invalid storage key")

// resolve maps a storage key to a path, refusing keys that escape the root.
func (s *LocalStore) resolve(key string) (string, error) {
	if !validKey.MatchString(key) {
		return "", errBadKey
	}
	path := filepath.Join(s.root, filepath.FromSlash(key))
	if !strings.HasPrefix(path, s.root) {
		return "", errBadKey
	}
	return path, nil
}

var validKey = regexp.MustCompile(`^sha256/[0-9a-f]{2}/[0-9a-f]{2}/[0-9a-f]{64}$`)
