// jobs.go — the EXPORT job handler (specs/api.md §2.10, DB§8). It runs the
// Markdown ZIP writer under /data/exports/<job-id>/ and stores the archive's
// file name in the job's result. Failures keep a short message for the job's
// creator; the full error only goes to the log.

package transfer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/job"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// exportJobPayload is what Create enqueues: the scope with its ids and the
// Markdown options. Format is fixed to MARKDOWN_ZIP until M6-T02/T03 widen
// it; a payload with another format is a bug, not a retryable failure.
type exportJobPayload struct {
	Scope     string      `json:"scope"`
	PageID    pgtype.UUID `json:"pageId,omitempty"`
	SpaceID   pgtype.UUID `json:"spaceId,omitempty"`
	Format    string      `json:"format"`
	LinkStyle string      `json:"linkStyle,omitempty"`
}

// ExportHandler runs one EXPORT job.
func (s *Service) ExportHandler(ctx context.Context, _ *db.Queries, payload json.RawMessage) (json.RawMessage, error) {
	var p exportJobPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil, job.Permanent(fmt.Errorf("export payload: %w", err))
	}
	if p.Format != "MARKDOWN_ZIP" {
		return nil, job.Permanent(fmt.Errorf("unsupported export format %q", p.Format))
	}
	jobID, ok := job.JobID(ctx)
	if !ok {
		return nil, job.Permanent(errors.New("export job handler without a job id"))
	}
	linkStyle, err := ParseLinkStyle(p.LinkStyle)
	if err != nil {
		return nil, job.Permanent(err)
	}

	outDir := filepath.Join(s.exportsRoot, pgutil.FromUUID(jobID).String())
	zipPath, err := s.exporter.ExportMarkdown(ctx, Options{
		Scope:     ref.ExportScope(p.Scope),
		PageID:    pgutil.FromUUID(p.PageID),
		SpaceID:   pgutil.FromUUID(p.SpaceID),
		LinkStyle: linkStyle,
		OutDir:    outDir,
	})
	if err != nil {
		// The creator sees the safe message; err itself goes to the log.
		return nil, job.WithMessage(err, "The export could not be completed.")
	}

	result, err := json.Marshal(ExportResult{File: filepath.Base(zipPath)})
	if err != nil {
		return nil, fmt.Errorf("marshal export result: %w", err)
	}
	return result, nil
}
