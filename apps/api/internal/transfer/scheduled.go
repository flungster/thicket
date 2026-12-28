// scheduled.go — the scheduled Markdown export (M6-T07, CFG§2,
// architecture.md "Built-in backups"): the scheduler enqueues an EXPORT job
// with {"scheduledFor": <day>} (M2-T04b) and this runs the workspace export
// into <exports>/scheduled/, keeping the newest `export.scheduled_markdown_keep`
// archives and pruning the rest.

package transfer

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/setting"
)

// scheduledDir is the subdirectory of /data/exports the scheduled archives
// live in (plan M6-T07).
const scheduledDir = "scheduled"

// keepSetting is the keep-N setting (CFG§2, 1–30, default 3).
const keepSetting = "export.scheduled_markdown_keep"

// scheduledMarkdownExport writes the workspace Markdown ZIP under
// <exports>/scheduled/ as thicket-<day>.zip and prunes the directory to the
// keep-N setting. It is the scheduled run of the EXPORT job.
func (s *Service) scheduledMarkdownExport(ctx context.Context, day string) (ExportResult, error) {
	dir := filepath.Join(s.exportsRoot, scheduledDir)
	opts := Options{
		Scope:  ref.ExportScopeWorkspace,
		Name:   "thicket-" + day,
		OutDir: dir,
	}
	path, err := s.exporter.ExportMarkdown(ctx, opts)
	if err != nil {
		return ExportResult{}, err
	}
	keep, err := setting.New(s.q).GetInt(ctx, keepSetting)
	if err != nil {
		return ExportResult{}, fmt.Errorf("setting %s: %w", keepSetting, err)
	}
	if err := pruneScheduled(dir, keep); err != nil {
		return ExportResult{}, err
	}
	return ExportResult{File: filepath.Base(path)}, nil
}

// pruneScheduled keeps the newest keep archives and deletes the rest. A
// listing failure is not worth failing the export over; the next run prunes
// again.
func pruneScheduled(dir string, keep int) error {
	if keep < 1 {
		keep = 1
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".zip") {
			continue
		}
		names = append(names, e.Name())
	}
	if len(names) <= keep {
		return nil
	}
	// The names carry the day ("thicket-<day>.zip"), so a descending sort
	// keeps the newest first.
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	for _, name := range names[keep:] {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			return fmt.Errorf("prune %s: %w", name, err)
		}
	}
	return nil
}

// isScheduledExport reports whether the payload is the scheduler's daily run
// rather than a user's export request.
func isScheduledExport(p exportJobPayload) bool {
	return p.ScheduledFor != "" && p.Scope == "" && p.Format == ""
}
