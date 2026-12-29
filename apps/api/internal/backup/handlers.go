package backup

// Backup endpoints (M7-T01d, specs/api.md §2.11): admin-only list, create
// (a BACKUP job), download, delete and upload. Uploads stream to disk with
// no size limit and are validated before they are kept; an invalid archive
// is removed and answered with 400.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/job"
	"github.com/flungster/thicket/apps/api/internal/openapi"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/transfer"
)

// Handlers implements the OpenAPI strict-server methods for /backups.
type Handlers struct {
	DataDir string
	Pool    *pgxpool.Pool
}

// NewHandlers builds the backup endpoint handlers over the data directory
// and the pool (POST /backups enqueues a job on it).
func NewHandlers(dataDir string, pool *pgxpool.Pool) *Handlers {
	return &Handlers{DataDir: dataDir, Pool: pool}
}

// ListBackups GET /backups: every archive in the backup folder, newest
// first, plus the state of the last restore when one is journalled.
func (h *Handlers) ListBackups(ctx context.Context, _ openapi.ListBackupsRequestObject) (openapi.ListBackupsResponseObject, error) {
	if _, err := auth.Admin(ctx); err != nil {
		return nil, err
	}
	infos, err := List(Dir(h.DataDir))
	if err != nil {
		return nil, err
	}
	items := make([]openapi.Backup, 0, len(infos))
	for _, in := range infos {
		items = append(items, toAPIBackup(in))
	}
	resp := openapi.ListBackups200JSONResponse{Items: items}
	if j, err := readJournal(h.DataDir); err == nil && j != nil {
		last := openapi.LastRestore{
			BackupName: j.BackupName,
			State:      openapi.LastRestoreState(j.State),
		}
		if j.FinishedAt != nil {
			finished := *j.FinishedAt
			last.FinishedAt = &finished
		}
		if j.Error != "" {
			last.Error = &j.Error
		}
		resp.LastRestore = &last
	}
	return resp, nil
}

// CreateBackup POST /backups: enqueue a MANUAL backup job.
func (h *Handlers) CreateBackup(ctx context.Context, _ openapi.CreateBackupRequestObject) (openapi.CreateBackupResponseObject, error) {
	u, err := auth.Admin(ctx)
	if err != nil {
		return nil, err
	}
	row, err := job.EnqueueAs(ctx, h.Pool, ref.JobKindBackup,
		map[string]string{"kind": KindManual.JSON()}, time.Time{}, &u.ID)
	if err != nil {
		return nil, err
	}
	return openapi.CreateBackup202JSONResponse{
		JobId: openapi_types.UUID(row.ID.Bytes),
	}, nil
}

// UploadBackup POST /backups/upload: stream the multipart file part to a
// temporary archive, validate it, and keep it under a MANUAL name. No size
// limit (API§2.11): the router exempts this route from the body caps.
func (h *Handlers) UploadBackup(ctx context.Context, request openapi.UploadBackupRequestObject) (openapi.UploadBackupResponseObject, error) {
	if _, err := auth.Admin(ctx); err != nil {
		return nil, err
	}
	dir := Dir(h.DataDir)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("backup: create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, "upload-*.zip.tmp")
	if err != nil {
		return nil, fmt.Errorf("backup: stage upload: %w", err)
	}
	staged := tmp.Name()
	cleanup := func() { _ = os.Remove(staged) }
	if err := streamUploadPart(request.Body, tmp); err != nil {
		_ = tmp.Close()
		cleanup()
		if errors.Is(err, io.EOF) {
			return nil, httpx.ValidationError(map[string]string{"file": "is required"})
		}
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return nil, fmt.Errorf("backup: stage upload: %w", err)
	}
	manifest, err := Validate(staged)
	if err != nil {
		cleanup() // an invalid archive is removed and answered with 400
		return nil, httpx.ValidationError(map[string]string{"file": "not a valid Thicket backup archive"})
	}
	// Stored as MANUAL (API§2.11): the kind is carried by the name, and
	// the name must match the backup pattern to appear in the listing.
	name := allocateName(dir, KindManual, manifest.CreatedAt)
	if err := os.Rename(staged, filepath.Join(dir, name)); err != nil {
		cleanup()
		return nil, fmt.Errorf("backup: rename upload: %w", err)
	}
	info := Info{
		Name:       name,
		SizeBytes:  fileSize(filepath.Join(dir, name)),
		CreatedAt:  manifest.CreatedAt,
		AppVersion: manifest.AppVersion,
		Kind:       KindManual,
	}
	return openapi.UploadBackup201JSONResponse(toAPIBackup(info)), nil
}

// DeleteBackup DELETE /backups/{name}: remove the file. A name that does
// not match the backup pattern, or names no file, is 404 (API§2.11).
func (h *Handlers) DeleteBackup(ctx context.Context, request openapi.DeleteBackupRequestObject) (openapi.DeleteBackupResponseObject, error) {
	if _, err := auth.Admin(ctx); err != nil {
		return nil, err
	}
	path, ok := h.backupPath(request.Name)
	if !ok {
		return nil, httpx.ErrNotFound
	}
	if err := os.Remove(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, httpx.ErrNotFound
		}
		return nil, fmt.Errorf("backup: remove %s: %w", request.Name, err)
	}
	return openapi.DeleteBackup204Response{}, nil
}

// DownloadBackup GET /backups/{name}/download: stream the archive with its
// download headers; a bad or unknown name is 404 (API§2.11).
func (h *Handlers) DownloadBackup(ctx context.Context, request openapi.DownloadBackupRequestObject) (openapi.DownloadBackupResponseObject, error) {
	if _, err := auth.Admin(ctx); err != nil {
		return nil, err
	}
	path, ok := h.backupPath(request.Name)
	if !ok {
		return nil, httpx.ErrNotFound
	}
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, httpx.ErrNotFound
		}
		return nil, fmt.Errorf("backup: open %s: %w", request.Name, err)
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("backup: stat %s: %w", request.Name, err)
	}
	return downloadResponse{
		DownloadBackup200ApplicationzipResponse: openapi.DownloadBackup200ApplicationzipResponse{
			Body:          f,
			ContentLength: info.Size(),
		},
		filename: request.Name,
	}, nil
}

// downloadResponse streams the archive and adds the download headers; the
// generated writer cannot express Content-Disposition.
type downloadResponse struct {
	openapi.DownloadBackup200ApplicationzipResponse
	filename string
}

func (r downloadResponse) VisitDownloadBackupResponse(w http.ResponseWriter) error {
	if rc, ok := r.Body.(io.ReadCloser); ok {
		defer func() { _ = rc.Close() }()
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", transfer.ContentDisposition(r.filename))
	w.Header().Set("Content-Length", fmt.Sprint(r.ContentLength))
	if _, err := io.Copy(w, r.Body); err != nil {
		// Headers are already out; the connection just breaks.
		return nil
	}
	return nil
}

// backupPath resolves {name} to a file inside the backup folder, for the
// endpoints that take a {name}.
func (h *Handlers) backupPath(name string) (string, bool) {
	return resolveBackup(Dir(h.DataDir), name)
}

// resolveBackup maps a {name} to a file inside dir. The name must be a plain
// backup name (no path separators) matching the backup pattern and must
// exist; callers answer 404 otherwise (API§2.11).
func resolveBackup(dir, name string) (string, bool) {
	if name == "" || name != filepath.Base(name) {
		return "", false
	}
	if _, _, ok := ParseName(name); !ok {
		return "", false
	}
	path := filepath.Join(dir, name)
	if _, err := os.Stat(path); err != nil {
		return "", false
	}
	return path, true
}

// streamUploadPart copies the first "file" part of the multipart body to
// dest and reports io.EOF when the body holds no file part at all.
func streamUploadPart(r *multipart.Reader, dest io.Writer) error {
	for {
		part, err := r.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if part.FormName() != "file" {
			_, _ = io.Copy(io.Discard, part)
			_ = part.Close()
			continue
		}
		_, err = io.Copy(dest, part)
		_ = part.Close()
		return err
	}
	return io.EOF
}

// toAPIBackup maps one archive onto the wire shape.
func toAPIBackup(in Info) openapi.Backup {
	return openapi.Backup{
		Name:       in.Name,
		SizeBytes:  int(in.SizeBytes),
		CreatedAt:  in.CreatedAt,
		AppVersion: in.AppVersion,
		Kind:       openapi.BackupKind(in.Kind.JSON()),
	}
}

// fileSize returns the size of path, or 0 when it cannot be stat'ed (the
// upload just renamed it into place, so this only hides an odd race).
func fileSize(path string) int64 {
	if info, err := os.Stat(path); err == nil {
		return info.Size()
	}
	return 0
}
