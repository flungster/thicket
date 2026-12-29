// import.go — the import API behind POST /imports (specs/api.md §2.10):
// the authz-checked upload, the staging under /data/imports/<jobId>/ and
// the IMPORT job dispatch. The Thicket ZIP importer lives in importzip.go;
// the safety guards here are what every importer runs first.

package transfer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/authz"
	"github.com/flungster/thicket/apps/api/internal/database"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/job"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// ErrImportForbidden is the 403: space recreation without admin rights.
var ErrImportForbidden = errors.New("forbidden")

// zipImportPayload is the IMPORT job payload of a ZIP upload. The staged
// archive is the one file under /data/imports/<jobId>/, so the payload
// carries no file name.
type zipImportPayload struct {
	Source   string      `json:"source"`
	SpaceID  pgtype.UUID `json:"spaceId,omitempty"`
	ParentID pgtype.UUID `json:"parentId,omitempty"`
	UserID   pgtype.UUID `json:"userId"`
}

// ImportInput is one import request after the handler decoded it. The ZIP was
// streamed to a temporary file by PostImport (R7-F28); ImportUpload renames
// it into place inside the enqueue transaction.
type ImportInput struct {
	Source     string
	StagedPath string // <importsRoot>/.staging-* — the streamed archive
	SpaceID    uuid.UUID
	ParentID   uuid.UUID
}

// nullImportUUID wraps a target id for the job payload: uuid.Nil stays an
// invalid pgtype.UUID, so the job sees "no target" and not a zero UUID
// (pgutil.UUID would mark it valid).
func nullImportUUID(id uuid.UUID) pgtype.UUID {
	if id == uuid.Nil {
		return pgtype.UUID{}
	}
	return pgutil.UUID(id)
}

// openStagedUpload creates the temporary archive file that PostImport streams an upload into (R7-F28).
// It lives under <importsRoot> with a name no job can claim; ImportUpload renames it into place inside the
// enqueue transaction. The 0600 mode matches upload.zip, so nothing is world-readable.
func (s *Service) openStagedUpload() (*os.File, error) {
	if err := os.MkdirAll(s.importsRoot, 0o750); err != nil {
		return nil, fmt.Errorf("create imports root: %w", err)
	}
	f, err := os.CreateTemp(s.importsRoot, ".staging-") // 0600
	if err != nil {
		return nil, fmt.Errorf("open staged upload: %w", err)
	}
	return f, nil
}

// ImportUpload checks the caller's right to the target, then enqueues the
// IMPORT job for its creator and stages the streamed archive under the job's
// directory (DB§8) inside one transaction: the file is renamed into place
// before it commits, so a worker never sees a job whose archive is missing
// (R7-F12). If anything fails, the rollback removes the job row and any
// partially staged directory, and the temporary file is dropped.
func (s *Service) ImportUpload(ctx context.Context, u auth.User, in ImportInput) (db.Job, error) {
	if err := s.checkImportTarget(ctx, u, in); err != nil {
		removeStagedFile(in.StagedPath) // never renamed into place: drop it
		return db.Job{}, err
	}
	creator := u.ID

	var row db.Job
	err := database.InTx(ctx, s.pool, func(tx pgx.Tx, _ *db.Queries) error {
		var err2 error
		row, err2 = job.EnqueueAs(ctx, tx, ref.JobKindImport, zipImportPayload{
			Source:   in.Source,
			SpaceID:  nullImportUUID(in.SpaceID),
			ParentID: nullImportUUID(in.ParentID),
			UserID:   pgutil.UUID(u.ID),
		}, time.Time{}, &creator)
		if err2 != nil {
			return fmt.Errorf("enqueue import: %w", err2)
		}
		jobID := pgutil.FromUUID(row.ID)
		if err2 = s.stageImport(jobID, in.StagedPath); err2 != nil {
			return fmt.Errorf("stage import: %w", err2)
		}
		return nil // the job becomes visible only after upload.zip is on disk
	})
	if err != nil {
		if row.ID.Valid { // roll back the job's directory with its rolled-back row
			_ = os.RemoveAll(filepath.Join(s.importsRoot, pgutil.FromUUID(row.ID).String()))
		}
		removeStagedFile(in.StagedPath) // missing (already renamed into the rolled-back dir) is fine
		return db.Job{}, err
	}
	return row, nil // the staged file was renamed into upload.zip inside the transaction
}

// removeStagedFile deletes a streamed temporary file that ImportUpload did not
// rename into place.
func removeStagedFile(path string) { _ = os.Remove(path) }

// stageImport moves the streamed archive to <importsRoot>/<jobId>/upload.zip.
// The directory is named after the job, never after user input (DB§8); the
// rename keeps it atomic inside the enqueue transaction.
func (s *Service) stageImport(jobID uuid.UUID, stagedPath string) error {
	dir := filepath.Join(s.importsRoot, jobID.String())
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("create import dir: %w", err)
	}
	if err := os.Rename(stagedPath, filepath.Join(dir, "upload.zip")); err != nil {
		return fmt.Errorf("move staged file: %w", err)
	}
	return nil
}

// checkImportTarget enforces API§2.10: [editor] of the target space (the
// space of spaceId, or of the parent page when only parentId is given);
// without a target only a THICKET archive may import, recreating spaces,
// and only an admin may do that.
func (s *Service) checkImportTarget(ctx context.Context, u auth.User, in ImportInput) error {
	spaceID := in.SpaceID
	if spaceID == uuid.Nil && in.ParentID != uuid.Nil {
		row, err := s.q.ExportSpaceOfPage(ctx, pgutil.UUID(in.ParentID))
		if err != nil {
			return ErrNotFound
		}
		spaceID = pgutil.FromUUID(row)
	}

	if spaceID == uuid.Nil {
		// No target: only THICKET recreates spaces, and that is admin-only.
		if in.Source != string(ref.ImportSourceThicket) { // API§2.10, MD§7 (R7-F19: generated keys)
			return httpx.ValidationError(map[string]string{
				"source": "only THICKET imports may recreate spaces",
			})
		}
		if !u.IsAdmin() {
			return ErrImportForbidden
		}
		return nil
	}

	ok, err := authz.For(s.q, u).CanEditSpace(ctx, spaceID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

// ImportJobHandler runs one ZIP IMPORT job: the staged archive passes the
// safety guards first (MD§7.1), then the source's importer runs. A failed
// run is permanent: an import always creates new pages (MD§7.1), so a retry
// of a run that already committed would duplicate the import.
func (s *Service) ImportJobHandler(ctx context.Context, _ *db.Queries, payload json.RawMessage) (json.RawMessage, error) {
	var p zipImportPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil, job.Permanent(fmt.Errorf("import payload: %w", err))
	}
	jobID, ok := job.JobID(ctx)
	if !ok {
		return nil, job.Permanent(errors.New("import job handler without a job id"))
	}
	path := filepath.Join(s.importsRoot, pgutil.FromUUID(jobID).String(), "upload.zip")
	// THICKET_MAX_IMPORT_MB is respected inside the job too: the handler
	// capped the upload, but the job checks what it runs on.
	if info, err := os.Stat(path); err != nil {
		return nil, job.Permanent(fmt.Errorf("staged import: %w", err))
	} else if info.Size() > s.maxImport {
		return nil, job.Permanent(fmt.Errorf("import archive exceeds the %d byte limit", s.maxImport))
	}
	zr, closeZip, err := checkZipSafely(path)
	if err != nil {
		return nil, job.WithMessage(err, "The archive could not be imported.")
	}
	defer closeZip()
	var report ImportReport
	switch p.Source { // the generated ref keys (R7-F19)
	case string(ref.ImportSourceThicket):
		report, err = s.importThicketZip(ctx, zr, p)
	case string(ref.ImportSourceMarkdown), string(ref.ImportSourceObsidian):
		report, err = s.importMarkdownZip(ctx, zr, p)
	default:
		return nil, job.Permanent(fmt.Errorf("unsupported import source %q", p.Source))
	}
	if err != nil {
		if errors.Is(err, ErrUnsafeZip) {
			return nil, job.WithMessage(err, "The archive could not be imported.")
		}
		return nil, job.Permanent(err)
	}
	out, err := json.Marshal(report)
	if err != nil {
		return nil, job.Permanent(err)
	}
	return out, nil
}

// ImportDispatch routes the IMPORT jobs of one worker: a collection CSV
// import carries a collectionId and goes to the CSV handler (COL§7), a ZIP
// import carries a source and goes to the ZIP runner (MD§7).
func ImportDispatch(csv, zipfile job.Handler) job.Handler {
	return func(ctx context.Context, q *db.Queries, payload json.RawMessage) (json.RawMessage, error) {
		var probe struct {
			CollectionID string `json:"collectionId"`
			Source       string `json:"source"`
		}
		if err := json.Unmarshal(payload, &probe); err != nil {
			return nil, job.Permanent(fmt.Errorf("import payload: %w", err))
		}
		switch {
		case probe.CollectionID != "":
			return csv(ctx, q, payload)
		case probe.Source != "":
			return zipfile(ctx, q, payload)
		default:
			return nil, job.Permanent(errors.New("import payload is neither a CSV nor a ZIP import"))
		}
	}
}
