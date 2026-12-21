package file

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/authz"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// Domain errors, mapped to HTTP statuses by the handlers.
var (
	// ErrNotFound covers "does not exist" and "exists but is not visible":
	// inaccessible resources are 404, not 403 (specs/api.md §1.6).
	ErrNotFound = errors.New("file not found")
	// ErrForbidden is for pages the caller may read but not upload to (403).
	ErrForbidden = errors.New("not allowed")
)

// Attachment is an attachment row as services and handlers see it.
type Attachment struct {
	ID         uuid.UUID
	PageID     *uuid.UUID
	SHA256     []byte
	MimeType   string
	SizeBytes  int64
	Filename   string
	StorageKey string
}

// Service uploads and reads attachments through the BlobStore.
type Service struct {
	pool  *pgxpool.Pool
	blobs BlobStore
	max   int64 // max upload size in bytes
}

// New returns an attachment service; maxSizeBytes caps a single upload.
func New(pool *pgxpool.Pool, blobs BlobStore, maxSizeBytes int64) *Service {
	return &Service{pool: pool, blobs: blobs, max: maxSizeBytes}
}

// MaxSize is the configured upload cap in bytes.
func (s *Service) MaxSize() int64 { return s.max }

// uploadReader wraps the multipart part: it sniffs the MIME type from the
// first bytes and fails with ErrTooLarge past the configured cap.
type uploadReader struct {
	r       io.Reader
	peeked  []byte
	max     int64
	readAll int64
}

// NewUploadReader prepares r for Upload: the first bytes drive MIME sniffing
// and reads past maxSize are rejected.
func NewUploadReader(r io.Reader, maxSize int64) *uploadReader {
	ur := &uploadReader{r: r, max: maxSize}
	// Sniff with up to 512 bytes (http.DetectContentType's window).
	buf := make([]byte, 512)
	n, _ := io.ReadFull(io.LimitReader(r, int64(len(buf))), buf)
	ur.peeked = buf[:n]
	ur.r = io.MultiReader(strings.NewReader(string(ur.peeked)), r)
	return ur
}

func (ur *uploadReader) Read(p []byte) (int, error) {
	n, err := ur.r.Read(p)
	ur.readAll += int64(n)
	if ur.readAll > ur.max {
		return n, ErrTooLarge
	}
	return n, err
}

// Upload stores one attachment for pageID and records the row. Deny-listed
// MIME types are ErrDeniedType; oversized uploads are ErrTooLarge.
func (s *Service) Upload(ctx context.Context, actor auth.User, pageID uuid.UUID, filename string, r io.Reader) (Attachment, error) {
	q := db.New(s.pool)
	ur := NewUploadReader(r, s.max)

	checker := authz.New(q, actor.ID, actor.Role == ref.UserRoleAdmin)
	editable, err := checker.CanEditPage(ctx, pageID)
	if err != nil {
		return Attachment{}, err
	}
	if !editable {
		// 403 when the page is visible but read-only, else 404.
		readable, err := checker.CanReadPage(ctx, pageID)
		if err != nil {
			return Attachment{}, err
		}
		if !readable {
			return Attachment{}, ErrNotFound
		}
		return Attachment{}, ErrForbidden
	}

	mimeType := sniffMIME(filename, ur.peeked)
	if DeniedMIME(mimeType) {
		return Attachment{}, fmt.Errorf("%w: %s", ErrDeniedType, mimeType)
	}

	hexSum, size, key, err := s.blobs.Put(ctx, ur)
	if err != nil {
		if errors.Is(err, ErrTooLarge) {
			return Attachment{}, err
		}
		return Attachment{}, err
	}
	sha, err := hex.DecodeString(hexSum)
	if err != nil {
		return Attachment{}, err
	}

	row, err := q.CreateAttachment(ctx, db.CreateAttachmentParams{
		PageID:     pgUUID(pageID),
		Sha256:     sha,
		MimeType:   mimeType,
		SizeBytes:  size,
		Filename:   SanitizeFilename(filename),
		StorageKey: key,
		CreatedBy:  pgUUID(actor.ID),
	})
	if err != nil {
		return Attachment{}, err
	}
	return toAttachment(row), nil
}

// Get loads a live attachment row.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Attachment, error) {
	q := db.New(s.pool)
	row, err := q.GetAttachment(ctx, pgUUID(id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Attachment{}, ErrNotFound
		}
		return Attachment{}, err
	}
	return toAttachment(row), nil
}

// OpenBlob opens the stored bytes for downloading. Authorization is the
// handler's business: it checks the owning page first.
func (s *Service) OpenBlob(ctx context.Context, a Attachment) (io.ReadCloser, error) {
	return s.blobs.Open(ctx, a.StorageKey)
}

// CanDownload reports whether the user may read the attachment: read access
// to the owning page (specs/api.md §1.6, §2.5).
func (s *Service) CanDownload(ctx context.Context, actor auth.User, a Attachment) (bool, error) {
	if a.PageID == nil {
		return false, nil
	}
	q := db.New(s.pool)
	checker := authz.New(q, actor.ID, actor.Role == ref.UserRoleAdmin)
	return checker.CanReadPage(ctx, *a.PageID)
}

// sniffMIME detects the type from the sniffed bytes, refining generic
// text/plain with the extension's registered type (specs/api.md §2.5).
func sniffMIME(filename string, sniff []byte) string {
	detected := http.DetectContentType(sniff)
	base := strings.TrimSpace(strings.Split(detected, ";")[0])
	if base == "text/plain" {
		if ext := strings.ToLower(filepath.Ext(filename)); ext != "" {
			if byExt := mime.TypeByExtension(ext); byExt != "" {
				return strings.TrimSpace(strings.Split(byExt, ";")[0])
			}
		}
	}
	return base
}

func toAttachment(row db.Attachment) Attachment {
	a := Attachment{
		ID:         uuid.UUID(row.ID.Bytes),
		SHA256:     row.Sha256,
		MimeType:   row.MimeType,
		SizeBytes:  row.SizeBytes,
		Filename:   row.Filename,
		StorageKey: row.StorageKey,
	}
	if row.PageID.Valid {
		id := uuid.UUID(row.PageID.Bytes)
		a.PageID = &id
	}
	return a
}

func pgUUID(id uuid.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: true}
}
