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
// format with its options. A payload with a format the instance does not
// write is a bug, not a retryable failure. The scheduler's daily run carries
// only scheduledFor (M6-T07).
type exportJobPayload struct {
	Scope        string      `json:"scope"`
	PageID       pgtype.UUID `json:"pageId,omitempty"`
	SpaceID      pgtype.UUID `json:"spaceId,omitempty"`
	Format       string      `json:"format"`
	LinkStyle    string      `json:"linkStyle,omitempty"`
	ScheduledFor string      `json:"scheduledFor,omitempty"`
}

// ExportHandler runs one EXPORT job.
func (s *Service) ExportHandler(ctx context.Context, _ *db.Queries, payload json.RawMessage) (json.RawMessage, error) {
	var p exportJobPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil, job.Permanent(fmt.Errorf("export payload: %w", err))
	}
	if isScheduledExport(p) {
		// The scheduler's daily run (M6-T07): the workspace Markdown ZIP
		// under /data/exports/scheduled/, keeping N.
		result, err := s.scheduledMarkdownExport(ctx, p.ScheduledFor)
		if err != nil {
			return nil, job.WithMessage(err, "The scheduled export could not be completed.")
		}
		return json.Marshal(result)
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
	opts := Options{
		Scope:     ref.ExportScope(p.Scope),
		PageID:    pgutil.FromUUID(p.PageID),
		SpaceID:   pgutil.FromUUID(p.SpaceID),
		LinkStyle: linkStyle,
		OutDir:    outDir,
	}

	var outPath string
	switch p.Format {
	case "MARKDOWN_ZIP":
		outPath, err = s.exporter.ExportMarkdown(ctx, opts)
	case "HTML":
		outPath, err = s.exporter.ExportHTML(ctx, opts)
	case "PDF":
		outPath, err = s.exporter.ExportPDF(ctx, opts)
	default:
		return nil, job.Permanent(fmt.Errorf("unsupported export format %q", p.Format))
	}
	if err != nil {
		// The creator sees the safe message; err itself goes to the log.
		return nil, job.WithMessage(err, "The export could not be completed.")
	}

	result, err := json.Marshal(ExportResult{File: filepath.Base(outPath)})
	if err != nil {
		return nil, fmt.Errorf("marshal export result: %w", err)
	}
	return result, nil
}
