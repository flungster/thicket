package page

// Page revisions (M3-T04, specs/database.md §5.1): every content save
// records a revision inside the save transaction, coalescing rapid edits by
// the same author into the burst's newest revision row.

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
)

// revisionCoalesceWindow bounds a coalescing burst: saves within 10 minutes
// of the burst's first revision by the same author update that row instead
// of inserting (specs/database.md §5.1).
const revisionCoalesceWindow = 10 * time.Minute

// recordRevision snapshots a just-saved page. When the newest live revision
// has the same author and was created within the coalescing window, that row
// takes the new snapshot (page_version included); otherwise a new row is
// inserted. q must be the save transaction's Queries.
func (s *Service) recordRevision(
	ctx context.Context,
	q *db.Queries,
	pageID uuid.UUID,
	pageVersion int,
	title, frontmatterRaw, contentMD string,
	author uuid.UUID,
) error {
	latest, err := q.LatestLivePageRevision(ctx, pgutil.UUID(pageID))
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	coalesce := err == nil &&
		latest.AuthorID.Valid &&
		pgutil.FromUUID(latest.AuthorID) == author &&
		latest.CreatedAt.Valid &&
		time.Since(latest.CreatedAt.Time) < revisionCoalesceWindow
	if coalesce {
		return q.UpdatePageRevision(ctx, db.UpdatePageRevisionParams{
			ID:             latest.ID,
			PageVersion:    int32(pageVersion),
			Title:          title,
			FrontmatterRaw: frontmatterRaw,
			ContentMd:      contentMD,
		})
	}
	return q.InsertPageRevision(ctx, db.InsertPageRevisionParams{
		PageID:         pgutil.UUID(pageID),
		PageVersion:    int32(pageVersion),
		Title:          title,
		FrontmatterRaw: frontmatterRaw,
		ContentMd:      contentMD,
		AuthorID:       pgutil.UUID(author),
	})
}
