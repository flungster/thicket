// Package retention runs the purge (M3-T07a, specs/database.md §12): the only
// code path that executes DELETE. One PURGE job runs the whole retention sweep;
// every rule deletes in batches of 500 rows per transaction and logs its counts.
package retention

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/database"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/file"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/setting"
)

// purgeBatch is the rows-per-transaction size (DB§12).
const purgeBatch = 500

// Service runs the retention sweep over the pool.
type Service struct {
	pool     *pgxpool.Pool
	blobs    file.BlobStore
	settings *setting.Service
	dataDir  string // <THICKET_DATA_DIR>: exports and imports live under it (DB§12)
}

// New returns the retention service; blobs is the attachment store so
// orphaned blobs go with their rows, and dataDir holds the export and upload
// files of purged jobs.
func New(pool *pgxpool.Pool, blobs file.BlobStore, settings *setting.Service, dataDir string) *Service {
	return &Service{pool: pool, blobs: blobs, settings: settings, dataDir: dataDir}
}

// PurgeResult is the job's result column: when the sweep finished and how
// many rows it removed per table (the retention settings page shows it).
type PurgeResult struct {
	FinishedAt time.Time      `json:"finishedAt"`
	Counts     map[string]int `json:"counts"`
}

// PurgeHandler is the job.Handler for PURGE jobs (M3-T07a). It ignores the
// claimed job's Queries: every batch opens its own transaction. A payload
// with a pageId is an immediate delete-forever for that subtree
// (specs/api.md §2.7); the scheduler's payload has none and runs the sweep.
func (s *Service) PurgeHandler(ctx context.Context, _ *db.Queries, payload json.RawMessage) (json.RawMessage, error) {
	log := slog.With("component", "retention", "job", "purge")
	var req struct {
		PageID string `json:"pageId"`
	}
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &req); err != nil {
			return nil, fmt.Errorf("decode purge payload: %w", err)
		}
	}
	if req.PageID != "" {
		return s.purgeSubtreeJob(ctx, log, req.PageID)
	}
	counts := map[string]int{}
	now := time.Now().UTC()

	// retention.trash_days: deleted pages past the window, with everything
	// that references them. 0 means never.
	if days, err := s.settings.GetInt(ctx, "retention.trash_days"); err != nil {
		return nil, fmt.Errorf("retention.trash_days: %w", err)
	} else if days > 0 {
		n, err := s.purgeTrash(ctx, log, now.AddDate(0, 0, -days))
		if err != nil {
			return nil, err
		}
		counts["pages"] = n
	}

	// retention.revisions_days: live revisions past the window, except each
	// page's newest. 0 keeps all.
	if days, err := s.settings.GetInt(ctx, "retention.revisions_days"); err != nil {
		return nil, fmt.Errorf("retention.revisions_days: %w", err)
	} else if days > 0 {
		n, err := s.purgeRevisions(ctx, log, now.AddDate(0, 0, -days))
		if err != nil {
			return nil, err
		}
		counts["page_revisions"] = n
	}

	for _, rule := range []struct {
		table     string
		selectIDs func(context.Context, *db.Queries, pgtype.Timestamptz, int32) ([]pgtype.UUID, error)
		deleteIDs func(context.Context, *db.Queries, []pgtype.UUID) error
	}{
		{"sessions", s.purgeStaleSessionIDs, s.deleteSessions},
		{"page_views", s.purgeStalePageViewIDs, s.deletePageViews},
	} {
		key := "retention." + rule.table + "_days"
		days, err := s.settings.GetInt(ctx, key)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
		n, err := s.purgeSimple(ctx, log, rule.table, rule.selectIDs, rule.deleteIDs, now.AddDate(0, 0, -days))
		if err != nil {
			return nil, err
		}
		counts[rule.table] = n
	}

	// retention.jobs_days: finished jobs past the window, plus their export
	// and upload files (DB§12). 0 keeps all.
	days, err := s.settings.GetInt(ctx, "retention.jobs_days")
	if err != nil {
		return nil, fmt.Errorf("retention.jobs_days: %w", err)
	}
	n, err := s.purgeFinishedJobs(ctx, log, now.AddDate(0, 0, -days))
	if err != nil {
		return nil, err
	}
	counts["jobs"] = n

	// retention.deleted_records_days: any other soft-deleted row. 0 = never.
	if days, err := s.settings.GetInt(ctx, "retention.deleted_records_days"); err != nil {
		return nil, fmt.Errorf("retention.deleted_records_days: %w", err)
	} else if days > 0 {
		n, err := s.purgeDeletedRecords(ctx, log, now.AddDate(0, 0, -days))
		if err != nil {
			return nil, err
		}
		counts["deleted_records"] = n
	}

	result := PurgeResult{FinishedAt: now, Counts: counts}
	body, err := json.Marshal(result)
	if err != nil {
		return nil, fmt.Errorf("marshal purge result: %w", err)
	}
	return body, nil
}

// purgeTrash hard-deletes every deleted top-level page past cutoff with its
// subtree: revisions, links, tags, views, favorites, shares, collection
// schemas/views and unreferenced attachments (blobs only when no other
// attachment row shares the sha256). Returns the number of pages removed.
func (s *Service) purgeTrash(ctx context.Context, log *slog.Logger, cutoff time.Time) (int, error) {
	q := db.New(s.pool)
	roots, err := q.PurgeTrashRoots(ctx, db.PurgeTrashRootsParams{
		DeletedAt: pgTimestamptz(cutoff),
		Limit:     purgeBatch,
	})
	if err != nil {
		return 0, fmt.Errorf("purge trash roots: %w", err)
	}
	// One sweep per run; a huge trash drains over successive daily runs.
	removed := 0
	for _, root := range roots {
		n, err := s.purgeSubtree(ctx, root)
		if err != nil {
			return removed, err
		}
		removed += n
	}
	log.Info("purge trash", "pages", removed)
	return removed, nil
}

// purgeSubtreeJob hard-deletes one deleted page's subtree right away
// (specs/api.md §2.7, delete forever). A page restored between the enqueue and
// this run is left alone: only pages still in the trash are purged here.
func (s *Service) purgeSubtreeJob(ctx context.Context, log *slog.Logger, pageID string) (json.RawMessage, error) {
	id, err := uuid.Parse(pageID)
	if err != nil {
		return nil, fmt.Errorf("purge payload pageId: %w", err)
	}
	counts := map[string]int{}
	inTrash, err := db.New(s.pool).PurgePageInTrash(ctx, pgutil.UUID(id))
	if err != nil {
		return nil, fmt.Errorf("purge target: %w", err)
	}
	if inTrash == 0 {
		log.Info("purge skipped, page is not in the trash", "page", pageID)
	} else {
		n, err := s.purgeSubtree(ctx, pgutil.UUID(id))
		if err != nil {
			return nil, err
		}
		counts["pages"] = n
		log.Info("purge subtree", "page", pageID, "pages", n)
	}
	body, err := json.Marshal(PurgeResult{FinishedAt: time.Now().UTC(), Counts: counts})
	if err != nil {
		return nil, fmt.Errorf("marshal purge result: %w", err)
	}
	return body, nil
}

// purgeSubtree hard-deletes one page and its whole subtree in one
// transaction, children first, and queues orphaned blobs for deletion after
// the commit.
func (s *Service) purgeSubtree(ctx context.Context, root pgtype.UUID) (int, error) {
	var ids []pgtype.UUID
	var attachments []db.PurgeAttachmentsByPageRow
	if err := database.InTx(ctx, s.pool, func(_ pgx.Tx, q *db.Queries) (err error) {
		rows, err := q.PurgeSubtreeDepth(ctx, []pgtype.UUID{root})
		if err != nil {
			return fmt.Errorf("purge subtree: %w", err)
		}
		byDepth := map[int][]pgtype.UUID{}
		maxDepth := 0
		ids = make([]pgtype.UUID, 0, len(rows))
		for _, r := range rows {
			depth := int(r.Depth)
			byDepth[depth] = append(byDepth[depth], r.ID)
			if depth > maxDepth {
				maxDepth = depth
			}
			ids = append(ids, r.ID)
		}

		attachments, err = orphanedAttachments(ctx, q, ids)
		if err != nil {
			return err
		}
		if err := q.PurgeDeletePageRevisionsByPage(ctx, ids); err != nil {
			return fmt.Errorf("delete page revisions: %w", err)
		}
		if err := q.PurgeDeletePageLinksByPage(ctx, ids); err != nil {
			return fmt.Errorf("delete page links: %w", err)
		}
		if err := q.PurgeDeletePageTagsByPage(ctx, ids); err != nil {
			return fmt.Errorf("delete page tags: %w", err)
		}
		if err := q.PurgeDeletePageViewsByPage(ctx, ids); err != nil {
			return fmt.Errorf("delete page views: %w", err)
		}
		if err := q.PurgeDeleteFavoritesByPage(ctx, ids); err != nil {
			return fmt.Errorf("delete favorites: %w", err)
		}
		// Shares reference pages, so they go before the pages (DB§12).
		if err := q.PurgeDeleteSharesByPage(ctx, ids); err != nil {
			return fmt.Errorf("delete shares: %w", err)
		}
		// Collection schemas and views reference pages too and go with them
		// (DB§12 trash_days).
		if err := q.PurgeDeleteCollectionSchemasByPage(ctx, ids); err != nil {
			return fmt.Errorf("delete collection schemas: %w", err)
		}
		if err := q.PurgeDeleteCollectionViewsByPage(ctx, ids); err != nil {
			return fmt.Errorf("delete collection views: %w", err)
		}
		if len(attachments) > 0 {
			attachmentIDs := make([]pgtype.UUID, 0, len(attachments))
			for _, a := range attachments {
				attachmentIDs = append(attachmentIDs, a.ID)
			}
			if err := q.PurgeDeleteAttachmentsByIds(ctx, attachmentIDs); err != nil {
				return fmt.Errorf("delete attachments: %w", err)
			}
		}
		// Children first: deepest level before its parent (self-referencing FK).
		for depth := maxDepth; depth >= 0; depth-- {
			if err := q.PurgeDeletePagesByIds(ctx, byDepth[depth]); err != nil {
				return fmt.Errorf("delete pages at depth %d: %w", depth, err)
			}
		}
		return nil
	}); err != nil {
		return 0, err
	}

	// Blobs after the commit: file deletions are not transactional, and the
	// dedup check must see the deleted rows gone.
	for _, a := range attachments {
		refCount, err := db.New(s.pool).PurgeBlobRefCount(ctx, a.Sha256)
		if err != nil {
			return len(ids), fmt.Errorf("blob ref count: %w", err)
		}
		if refCount == 0 {
			if err := s.blobs.Delete(ctx, a.StorageKey); err != nil {
				return len(ids), fmt.Errorf("delete blob %s: %w", a.StorageKey, err)
			}
		}
	}
	return len(ids), nil
}

// orphanedAttachments returns the attachments of the purged pages that
// nothing else references; the others move to a page that does, so the FK
// lets their old owner go (specs/database.md §12).
func orphanedAttachments(ctx context.Context, q *db.Queries, ids []pgtype.UUID) ([]db.PurgeAttachmentsByPageRow, error) {
	attachments, err := q.PurgeAttachmentsByPage(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("purge attachments: %w", err)
	}
	var orphaned []db.PurgeAttachmentsByPageRow
	for _, a := range attachments {
		referrer, err := q.PurgeAttachmentReferrer(ctx, db.PurgeAttachmentReferrerParams{
			PurgedIds: ids, AttachmentID: a.ID, OwnerID: a.PageID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			orphaned = append(orphaned, a)
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("attachment referrer: %w", err)
		}
		if err := q.PurgeReassignAttachment(ctx, db.PurgeReassignAttachmentParams{
			ID: a.ID, PageID: referrer,
		}); err != nil {
			return nil, fmt.Errorf("reassign attachment: %w", err)
		}
	}
	return orphaned, nil
}

// purgeRevisions deletes stale live revisions in batches; each page keeps
// its newest.
func (s *Service) purgeRevisions(ctx context.Context, log *slog.Logger, cutoff time.Time) (int, error) {
	total := 0
	for {
		q := db.New(s.pool)
		ids, err := q.PurgeStaleRevisionIds(ctx, db.PurgeStaleRevisionIdsParams{
			CreatedAt: pgTimestamptz(cutoff),
			Limit:     purgeBatch,
		})
		if err != nil {
			return total, fmt.Errorf("stale revisions: %w", err)
		}
		if len(ids) == 0 {
			break
		}
		if err := q.PurgeDeleteRevisionsByIds(ctx, ids); err != nil {
			return total, err
		}
		total += len(ids)
	}
	log.Info("purge revisions", "revisions", total)
	return total, nil
}

// purgeSimple drains one id-select + delete-by-ids rule in batches.
func (s *Service) purgeSimple(
	ctx context.Context,
	log *slog.Logger,
	table string,
	selectIDs func(context.Context, *db.Queries, pgtype.Timestamptz, int32) ([]pgtype.UUID, error),
	deleteIDs func(context.Context, *db.Queries, []pgtype.UUID) error,
	cutoff time.Time,
) (int, error) {
	total := 0
	for {
		// DB§12: select and delete of one batch share a transaction, so a
		// failure never leaves the batch half-purged.
		var ids []pgtype.UUID
		err := database.InTx(ctx, s.pool, func(_ pgx.Tx, q *db.Queries) (err error) {
			ids, err = selectIDs(ctx, q, pgTimestamptz(cutoff), purgeBatch)
			if err != nil || len(ids) == 0 {
				return err
			}
			return deleteIDs(ctx, q, ids)
		})
		if err != nil {
			return total, fmt.Errorf("purge %s: %w", table, err)
		}
		if len(ids) == 0 {
			break
		}
		total += len(ids)
	}
	log.Info("purge "+table, "rows", total)
	return total, nil
}

func (s *Service) purgeStaleSessionIDs(ctx context.Context, q *db.Queries, cutoff pgtype.Timestamptz, limit int32) ([]pgtype.UUID, error) {
	return q.PurgeStaleSessionIds(ctx, db.PurgeStaleSessionIdsParams{
		ExpiresAt: cutoff, Limit: limit,
	})
}

func (s *Service) deleteSessions(ctx context.Context, q *db.Queries, ids []pgtype.UUID) error {
	return q.PurgeDeleteSessionsByIds(ctx, ids)
}

func (s *Service) purgeFinishedJobIDs(ctx context.Context, q *db.Queries, cutoff pgtype.Timestamptz, limit int32) ([]pgtype.UUID, error) {
	return q.PurgeFinishedJobIds(ctx, db.PurgeFinishedJobIdsParams{
		FinishedAt: cutoff, Limit: limit,
	})
}

func (s *Service) deleteJobs(ctx context.Context, q *db.Queries, ids []pgtype.UUID) error {
	return q.PurgeDeleteJobsByIds(ctx, ids)
}

// purgeFinishedJobs hard-deletes finished jobs past the cutoff in batches and,
// after each batch's transaction commits, removes their export and upload
// directories from the data directory (DB§12, R7-F16). Returns the number of
// jobs removed.
func (s *Service) purgeFinishedJobs(ctx context.Context, log *slog.Logger, cutoff time.Time) (int, error) {
	total := 0
	for {
		var ids []pgtype.UUID
		err := database.InTx(ctx, s.pool, func(_ pgx.Tx, q *db.Queries) (err error) {
			ids, err = s.purgeFinishedJobIDs(ctx, q, pgTimestamptz(cutoff), purgeBatch)
			if err != nil || len(ids) == 0 {
				return err
			}
			return s.deleteJobs(ctx, q, ids)
		})
		if err != nil {
			return total, fmt.Errorf("purge jobs: %w", err)
		}
		if len(ids) == 0 {
			break
		}
		s.removeJobFiles(ids) // after the commit; a missing directory is not an error
		total += len(ids)
	}
	log.Info("purge jobs", "rows", total)
	return total, nil
}

// removeJobFiles deletes <dataDir>/exports/<job> and <dataDir>/imports/<job>
// for every purged job (DB§12). The scheduled export folder and any missing
// directory are left alone.
func (s *Service) removeJobFiles(ids []pgtype.UUID) {
	for _, id := range ids {
		jobDir := pgutil.FromUUID(id).String()
		for _, name := range []string{"exports", "imports"} {
			if err := os.RemoveAll(filepath.Join(s.dataDir, name, jobDir)); err != nil {
				slog.With("component", "retention").Warn("remove job files failed",
					"job", jobDir, "dir", name, "error", err)
			}
		}
	}
}

func (s *Service) purgeStalePageViewIDs(ctx context.Context, q *db.Queries, cutoff pgtype.Timestamptz, limit int32) ([]pgtype.UUID, error) {
	return q.PurgeStalePageViewIds(ctx, db.PurgeStalePageViewIdsParams{
		ViewedAt: cutoff, Limit: limit,
	})
}

func (s *Service) deletePageViews(ctx context.Context, q *db.Queries, ids []pgtype.UUID) error {
	return q.PurgeDeletePageViewsByIds(ctx, ids)
}

// purgeDeletedRecords hard-deletes soft-deleted membership, tag, invite,
// favorite, share, link, view, page tag, collection schema, collection view
// and space rows past the cutoff.
func (s *Service) purgeDeletedRecords(ctx context.Context, log *slog.Logger, cutoff time.Time) (int, error) {
	total := 0
	members, err := s.purgeSimple(ctx, log, "space_members",
		s.purgeDeletedSpaceMemberIDs, s.deleteSpaceMembers, cutoff)
	if err != nil {
		return 0, err
	}
	total += members

	tags, err := s.purgeTags(ctx, cutoff)
	if err != nil {
		return total, err
	}
	total += tags

	for _, rule := range []struct {
		table string
		sel   func(context.Context, *db.Queries, pgtype.Timestamptz, int32) ([]pgtype.UUID, error)
		del   func(context.Context, *db.Queries, []pgtype.UUID) error
	}{
		{"invites", s.purgeDeletedInviteIDs, s.deleteInvites},
		{"favorites", s.purgeDeletedFavoriteIDs, s.deleteFavorites},
		{"shares", s.purgeDeletedShareIDs, s.deleteShares},
		{"page_links", s.purgeDeletedPageLinkIDs, s.deletePageLinks},
		{"page_views", s.purgeDeletedPageViewIDs, s.deletePageViewRows},
		{"page_tags", s.purgeDeletedPageTagIDs, s.deletePageTags},
		{"collection_schemas", s.purgeDeletedCollectionSchemaIDs, s.deleteCollectionSchemas},
		{"collection_views", s.purgeDeletedCollectionViewIDs, s.deleteCollectionViews},
		{"spaces", s.purgeDeletedSpaceIDs, s.deleteSpaces},
	} {
		n, err := s.purgeSimple(ctx, log, rule.table, rule.sel, rule.del, cutoff)
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}

// purgeTags deletes soft-deleted tags together with the page_tags rows that
// reference them (the FK has to go first).
func (s *Service) purgeTags(ctx context.Context, cutoff time.Time) (int, error) {
	total := 0
	for {
		q := db.New(s.pool)
		ids, err := q.PurgeDeletedTagIds(ctx, db.PurgeDeletedTagIdsParams{
			DeletedAt: pgTimestamptz(cutoff),
			Limit:     purgeBatch,
		})
		if err != nil {
			return total, fmt.Errorf("deleted tags: %w", err)
		}
		if len(ids) == 0 {
			break
		}
		if err := database.InTx(ctx, s.pool, func(_ pgx.Tx, q *db.Queries) error {
			if err := q.PurgeDeletePageTagsByTagIds(ctx, ids); err != nil {
				return err
			}
			return q.PurgeDeleteTagsByIds(ctx, ids)
		}); err != nil {
			return total, err
		}
		total += len(ids)
	}
	logWithTable(ctx, "tags", total)
	return total, nil
}

// logWithTable keeps the per-table info line for the tag rule.
func logWithTable(_ context.Context, table string, count int) {
	slog.With("component", "retention", "job", "purge").Info("purge "+table, "rows", count)
}

func (s *Service) purgeDeletedSpaceMemberIDs(ctx context.Context, q *db.Queries, cutoff pgtype.Timestamptz, limit int32) ([]pgtype.UUID, error) {
	return q.PurgeDeletedSpaceMemberIds(ctx, db.PurgeDeletedSpaceMemberIdsParams{
		DeletedAt: cutoff, Limit: limit,
	})
}

func (s *Service) deleteSpaceMembers(ctx context.Context, q *db.Queries, ids []pgtype.UUID) error {
	return q.PurgeDeleteSpaceMembersByIds(ctx, ids)
}

func (s *Service) purgeDeletedInviteIDs(ctx context.Context, q *db.Queries, cutoff pgtype.Timestamptz, limit int32) ([]pgtype.UUID, error) {
	return q.PurgeDeletedInviteIds(ctx, db.PurgeDeletedInviteIdsParams{
		DeletedAt: cutoff, Limit: limit,
	})
}

func (s *Service) deleteInvites(ctx context.Context, q *db.Queries, ids []pgtype.UUID) error {
	return q.PurgeDeleteInvitesByIds(ctx, ids)
}

func (s *Service) purgeDeletedFavoriteIDs(ctx context.Context, q *db.Queries, cutoff pgtype.Timestamptz, limit int32) ([]pgtype.UUID, error) {
	return q.PurgeDeletedFavoriteIds(ctx, db.PurgeDeletedFavoriteIdsParams{
		DeletedAt: cutoff, Limit: limit,
	})
}

func (s *Service) deleteFavorites(ctx context.Context, q *db.Queries, ids []pgtype.UUID) error {
	return q.PurgeDeleteFavoritesByIds(ctx, ids)
}

func (s *Service) purgeDeletedShareIDs(ctx context.Context, q *db.Queries, cutoff pgtype.Timestamptz, limit int32) ([]pgtype.UUID, error) {
	return q.PurgeDeletedShareIds(ctx, db.PurgeDeletedShareIdsParams{
		DeletedAt: cutoff, Limit: limit,
	})
}

func (s *Service) deleteShares(ctx context.Context, q *db.Queries, ids []pgtype.UUID) error {
	return q.PurgeDeleteSharesByIds(ctx, ids)
}

func (s *Service) purgeDeletedPageLinkIDs(ctx context.Context, q *db.Queries, cutoff pgtype.Timestamptz, limit int32) ([]pgtype.UUID, error) {
	return q.PurgeDeletedPageLinkIds(ctx, db.PurgeDeletedPageLinkIdsParams{
		DeletedAt: cutoff, Limit: limit,
	})
}

func (s *Service) deletePageLinks(ctx context.Context, q *db.Queries, ids []pgtype.UUID) error {
	return q.PurgeDeletePageLinksByIds(ctx, ids)
}

func (s *Service) purgeDeletedPageViewIDs(ctx context.Context, q *db.Queries, cutoff pgtype.Timestamptz, limit int32) ([]pgtype.UUID, error) {
	return q.PurgeDeletedPageViewIds(ctx, db.PurgeDeletedPageViewIdsParams{
		DeletedAt: cutoff, Limit: limit,
	})
}

func (s *Service) deletePageViewRows(ctx context.Context, q *db.Queries, ids []pgtype.UUID) error {
	return q.PurgeDeletePageViewRowsByIds(ctx, ids)
}

func (s *Service) purgeDeletedPageTagIDs(ctx context.Context, q *db.Queries, cutoff pgtype.Timestamptz, limit int32) ([]pgtype.UUID, error) {
	return q.PurgeDeletedPageTagIds(ctx, db.PurgeDeletedPageTagIdsParams{
		DeletedAt: cutoff, Limit: limit,
	})
}

func (s *Service) deletePageTags(ctx context.Context, q *db.Queries, ids []pgtype.UUID) error {
	return q.PurgeDeletePageTagsByIds(ctx, ids)
}

func (s *Service) purgeDeletedCollectionSchemaIDs(ctx context.Context, q *db.Queries, cutoff pgtype.Timestamptz, limit int32) ([]pgtype.UUID, error) {
	return q.PurgeDeletedCollectionSchemaIds(ctx, db.PurgeDeletedCollectionSchemaIdsParams{
		DeletedAt: cutoff, Limit: limit,
	})
}

func (s *Service) deleteCollectionSchemas(ctx context.Context, q *db.Queries, ids []pgtype.UUID) error {
	return q.PurgeDeleteCollectionSchemasByIds(ctx, ids)
}

func (s *Service) purgeDeletedCollectionViewIDs(ctx context.Context, q *db.Queries, cutoff pgtype.Timestamptz, limit int32) ([]pgtype.UUID, error) {
	return q.PurgeDeletedCollectionViewIds(ctx, db.PurgeDeletedCollectionViewIdsParams{
		DeletedAt: cutoff, Limit: limit,
	})
}

func (s *Service) deleteCollectionViews(ctx context.Context, q *db.Queries, ids []pgtype.UUID) error {
	return q.PurgeDeleteCollectionViewsByIds(ctx, ids)
}

func (s *Service) purgeDeletedSpaceIDs(ctx context.Context, q *db.Queries, cutoff pgtype.Timestamptz, limit int32) ([]pgtype.UUID, error) {
	return q.PurgeDeletedSpaceIds(ctx, db.PurgeDeletedSpaceIdsParams{
		DeletedAt: cutoff, Limit: limit,
	})
}

func (s *Service) deleteSpaces(ctx context.Context, q *db.Queries, ids []pgtype.UUID) error {
	if err := q.PurgeDeleteSpaceMembersBySpaceIds(ctx, ids); err != nil {
		return err
	}
	return q.PurgeDeleteSpacesByIds(ctx, ids)
}

// pgTimestamptz marks a plain time as valid for the generated params.
func pgTimestamptz(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t, Valid: true}
}
