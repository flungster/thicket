// zipguard.go — the zip-slip and zip-bomb guards every import runs before
// reading an entry (MD§7.1): at most 50,000 entries, at most 2 GB
// uncompressed, and every path must stay inside the archive's own
// directory after cleaning. The limits are constants of the spec, not of
// the deployment; THICKET_MAX_IMPORT_MB caps the upload before it gets
// here.

package transfer

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
)

// The MD§7.1 limits.
const (
	MaxImportEntries     = 50_000
	MaxUncompressedBytes = 2 << 30 // 2 GB
)

// ErrUnsafeZip covers every refusal: a broken archive, one that is too
// large, or one whose paths try to leave the destination directory.
var ErrUnsafeZip = errors.New("unsafe or invalid archive")

// zipLimits lets the tests exercise the guards with small archives.
type zipLimits struct {
	entries      uint64
	uncompressed uint64
}

// checkZipSafely opens the archive at path and applies the guards: the
// entry count, the total uncompressed size and the path rules. On success
// it returns the *zip.Reader for the importer to walk; the reader reads
// through the file, so the caller must run the returned close function
// when done with the archive.
func checkZipSafely(filePath string) (*zip.Reader, func(), error) {
	return checkZipLimits(filePath, zipLimits{
		entries:      MaxImportEntries,
		uncompressed: MaxUncompressedBytes,
	})
}

func checkZipLimits(filePath string, lim zipLimits) (*zip.Reader, func(), error) {
	f, err := os.Open(filePath)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrUnsafeZip, err)
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, nil, fmt.Errorf("%w: %w", ErrUnsafeZip, err)
	}
	zr, err := zip.NewReader(f, info.Size())
	if err != nil {
		_ = f.Close()
		return nil, nil, fmt.Errorf("%w: %w", ErrUnsafeZip, err)
	}
	if err := checkEntries(zr, lim); err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	return zr, func() { _ = f.Close() }, nil
}

// checkEntries applies the count, size and path rules to one archive.
func checkEntries(zr *zip.Reader, lim zipLimits) error {
	if uint64(len(zr.File)) > lim.entries {
		return fmt.Errorf("%w: more than %d entries", ErrUnsafeZip, lim.entries)
	}
	var total uint64
	seen := map[string]bool{}
	for _, f := range zr.File {
		if f.UncompressedSize64 > lim.uncompressed-total {
			return fmt.Errorf("%w: more than %d bytes uncompressed", ErrUnsafeZip, lim.uncompressed)
		}
		total += f.UncompressedSize64

		name, err := safeEntryName(f.Name)
		if err != nil {
			return err
		}
		if f.FileInfo().IsDir() {
			// A directory entry only pins the path; it still must be
			// inside and unique.
			if seen[name] {
				return fmt.Errorf("%w: duplicate path %q", ErrUnsafeZip, name)
			}
			seen[name] = true
			continue
		}
		if seen[name] {
			return fmt.Errorf("%w: duplicate path %q", ErrUnsafeZip, name)
		}
		seen[name] = true
	}
	return nil
}

// safeEntryName cleans one archive path and refuses anything that escapes
// it: absolute paths, parent references and backslash separators (zip-slip,
// MD§7.1). The result is the clean relative path to write under.
func safeEntryName(name string) (string, error) {
	if name == "" {
		return "", fmt.Errorf("%w: empty entry name", ErrUnsafeZip)
	}
	if strings.ContainsRune(name, '\\') {
		return "", fmt.Errorf("%w: entry %q uses backslashes", ErrUnsafeZip, name)
	}
	if strings.HasPrefix(name, "/") {
		return "", fmt.Errorf("%w: entry %q escapes the destination", ErrUnsafeZip, name)
	}
	for _, part := range strings.Split(name, "/") {
		if part == ".." {
			return "", fmt.Errorf("%w: entry %q escapes the destination", ErrUnsafeZip, name)
		}
	}
	cleaned := path.Clean(name)
	if cleaned == "." || cleaned == "" || cleaned == "/" {
		return "", fmt.Errorf("%w: entry %q escapes the destination", ErrUnsafeZip, name)
	}
	return cleaned, nil
}

// ReadEntrySafe reads one entry's content under the same limits, so a
// reader that trusted the header still cannot balloon memory: the read
// stops at the entry's declared size plus one byte and refuses anything
// over the uncompressed budget.
func ReadEntrySafe(rc io.Reader, declared uint64) ([]byte, error) {
	if declared > MaxUncompressedBytes {
		return nil, fmt.Errorf("%w: entry larger than %d bytes", ErrUnsafeZip, MaxUncompressedBytes)
	}
	data, err := io.ReadAll(io.LimitReader(rc, int64(declared)+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnsafeZip, err)
	}
	if uint64(len(data)) > declared {
		return nil, fmt.Errorf("%w: entry grew past its declared size", ErrUnsafeZip)
	}
	return data, nil
}
