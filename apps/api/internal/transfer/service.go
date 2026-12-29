// service.go — the export API behind /exports (specs/api.md §2.10): the
// formats list, the authz-checked enqueue of an EXPORT job and the download
// of its finished archive. The job handler lives in jobs.go.

package transfer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/authz"
	"github.com/flungster/thicket/apps/api/internal/collection"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/file"
	"github.com/flungster/thicket/apps/api/internal/job"
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/space"
)

// SupportedFormats are the formats POST /exports accepts and
// GET /exports/formats lists (M6-T01c). PDF joins the list when M6-T03
// lands and THICKET_EXPORT_URL is set (API§2.10). The keys are the
// generated ref values (R7-F19).
var SupportedFormats = []string{
	string(ref.ExportFormatMarkdownZip), string(ref.ExportFormatHtml),
}

// ErrNotFound covers "no such page or space" and "not readable by the
// caller": both answer 404, never 403 (specs/api.md §1.6).
var ErrNotFound = errors.New("resource not found")

// ErrForbidden is the one 403 around exports: WORKSPACE without admin.
var ErrForbidden = errors.New("forbidden")

// CreateInput is one export request after the handler decoded it.
type CreateInput struct {
	Scope     ref.ExportScope
	PageID    uuid.UUID // scope PAGE, PAGE_TREE
	SpaceID   uuid.UUID // scope SPACE
	Format    string
	LinkStyle LinkStyle
}

// ExportResult is what a finished EXPORT job stores in jobs.result (DB§8):
// the archive's file name inside the job's directory.
type ExportResult struct {
	File string `json:"file"`
}

// Service owns the API of /exports.
type Service struct {
	pool        *pgxpool.Pool
	q           *db.Queries
	jobs        *job.Service
	exporter    *Exporter
	pages       *page.Service // the ZIP importer writes pages through it
	spaces      *space.Service
	files       *file.Service // the ZIP importer stores attachments through it
	collections *collection.Service
	maxImport   int64  // THICKET_MAX_IMPORT_MB, enforced inside the job
	exportsRoot string // <THICKET_DATA_DIR>/exports (DB§8)
	importsRoot string // <THICKET_DATA_DIR>/imports (DB§8)
}

// NewService builds the export and import service: the exporter reads
// content and copies blobs through it, the ZIP importer writes pages through
// the page service and recreates spaces through the space service, archives
// land under <dataDir>/exports and staged uploads under <dataDir>/imports.
func NewService(pool *pgxpool.Pool, exporter *Exporter, pages *page.Service, spaces *space.Service, files *file.Service, collections *collection.Service, dataDir string, maxImport int64) *Service {
	return &Service{
		pool:        pool,
		q:           db.New(pool),
		jobs:        job.New(pool),
		exporter:    exporter,
		pages:       pages,
		spaces:      spaces,
		files:       files,
		collections: collections,
		maxImport:   maxImport,
		exportsRoot: filepath.Join(dataDir, "exports"),
		importsRoot: filepath.Join(dataDir, "imports"),
	}
}

// Formats lists the export formats the instance offers, in recommendation
// order (specs/api.md §2.10). PDF joins the list when the sidecar is
// configured and answers its health probe.
func (s *Service) Formats(ctx context.Context) []string {
	formats := append([]string(nil), SupportedFormats...)
	if s.exporter.PDFHealthy(ctx) {
		formats = append(formats, string(ref.ExportFormatPdf)) // the generated ref keys (R7-F19)
	}
	return formats
}

// PDFOffered reports whether POST /exports accepts the PDF format: the
// sidecar is configured (its health is checked inside the job).
func (s *Service) PDFOffered() bool { return s.exporter.PDFConfigured() }

// Create checks the caller's right to the scope and enqueues the EXPORT job
// for its creator (specs/api.md §2.10). Scope and format are validated
// before any query.
func (s *Service) Create(ctx context.Context, u auth.User, in CreateInput) (db.Job, error) {
	if err := s.checkScope(ctx, u, in); err != nil {
		return db.Job{}, err
	}
	payload := exportJobPayload{
		Scope:       string(in.Scope),
		PageID:      pgutil.UUID(in.PageID),
		SpaceID:     pgutil.UUID(in.SpaceID),
		Format:      in.Format,
		LinkStyle:   string(in.LinkStyle),
		RequesterID: pgutil.UUID(u.ID), // R7-F02: re-checked when the job runs
	}
	creator := u.ID
	row, err := job.EnqueueAs(ctx, s.pool, ref.JobKindExport, payload, time.Time{}, &creator)
	if err != nil {
		return db.Job{}, fmt.Errorf("enqueue export: %w", err)
	}
	return row, nil
}

// checkScope enforces [viewer] of the scope, [admin] for WORKSPACE
// (specs/api.md §2.10): a page or space that does not exist or is not
// readable answers ErrNotFound, a non-admin WORKSPACE request ErrForbidden.
func (s *Service) checkScope(ctx context.Context, u auth.User, in CreateInput) error {
	switch in.Scope {
	case ref.ExportScopePage, ref.ExportScopePageTree:
		if in.PageID == uuid.Nil {
			return ErrNotFound
		}
		spaceID, err := s.q.ExportSpaceOfPage(ctx, pgutil.UUID(in.PageID))
		if err != nil {
			return ErrNotFound
		}
		return s.canRead(ctx, u, pgutil.FromUUID(spaceID))
	case ref.ExportScopeSpace:
		if in.SpaceID == uuid.Nil {
			return ErrNotFound
		}
		return s.canRead(ctx, u, in.SpaceID)
	case ref.ExportScopeWorkspace:
		if !u.IsAdmin() {
			return ErrForbidden
		}
		return nil
	default:
		return fmt.Errorf("unsupported scope %q", in.Scope)
	}
}

func (s *Service) canRead(ctx context.Context, u auth.User, spaceID uuid.UUID) error {
	ok, err := authz.For(s.q, u).CanReadSpace(ctx, spaceID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

// Download returns the archive of a finished EXPORT job: the job must be
// visible to the caller (creator or admin) and its result must name the
// file. Anything else — missing job, no result yet, lost file — is
// ErrNotFound (specs/api.md §2.10).
func (s *Service) Download(ctx context.Context, u auth.User, id uuid.UUID) (io.ReadCloser, string, int64, error) {
	row, err := s.jobs.Get(ctx, u, id)
	if err != nil {
		if errors.Is(err, job.ErrNotFound) {
			return nil, "", 0, ErrNotFound
		}
		return nil, "", 0, err
	}
	var result ExportResult
	if err := json.Unmarshal(row.Result, &result); err != nil || result.File == "" {
		return nil, "", 0, ErrNotFound
	}
	// The file name came from the job's own result; keep it a single path
	// element no matter what.
	name := filepath.Base(filepath.Clean(result.File))
	full := filepath.Join(s.exportsRoot, pgutil.FromUUID(row.ID).String(), name)
	f, err := os.Open(full)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, "", 0, ErrNotFound
		}
		return nil, "", 0, fmt.Errorf("open export: %w", err)
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, "", 0, fmt.Errorf("stat export: %w", err)
	}
	return f, name, info.Size(), nil
}

// ContentDisposition names the download; the ZIP's own name is the export's
// root folder name plus .zip.
func ContentDisposition(name string) string {
	return "attachment; filename=\"" + strings.ReplaceAll(name, "\"", "") + "\""
}
