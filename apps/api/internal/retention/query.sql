-- Retention purge (specs/database.md §12): the only hard deletes in the
-- product. Every query is annotated allow-deleted. Batches: the service
-- selects up to 500 ids, then deletes them in one transaction.

-- name: PurgeTrashRoots :many
-- allow-deleted: retention purge picks deleted pages past retention.trash_days.
SELECT p.id FROM pages p
WHERE p.deleted_at IS NOT NULL AND p.deleted_at < $1
  AND (p.parent_id IS NULL
       OR EXISTS (SELECT 1 FROM pages par WHERE par.id = p.parent_id AND par.deleted_at IS NULL))
ORDER BY p.deleted_at
LIMIT $2;

-- name: PurgeSubtreeDepth :many
-- allow-deleted: the subtree of purged pages, deepest first so the
-- self-referencing FK allows the delete (children first, DB§12).
WITH RECURSIVE subtree AS (
  SELECT p.id AS id, 0 AS depth FROM pages p WHERE p.id = ANY($1::uuid[])
  UNION ALL
  SELECT c.id, s.depth + 1 FROM pages c JOIN subtree s ON c.parent_id = s.id
)
SELECT id, depth FROM subtree ORDER BY depth DESC;

-- name: PurgeDeletePagesByIds :exec
-- allow-deleted: retention purge hard delete.
DELETE FROM pages WHERE id = ANY($1::uuid[]);

-- name: PurgeDeletePageRevisionsByPage :exec
-- allow-deleted: retention purge hard delete.
DELETE FROM page_revisions WHERE page_id = ANY($1::uuid[]);

-- name: PurgeDeletePageLinksByPage :exec
-- allow-deleted: retention purge hard delete; the FK on either side goes
-- with the page.
DELETE FROM page_links WHERE source_page_id = ANY($1::uuid[]) OR target_page_id = ANY($1::uuid[]);

-- name: PurgeDeletePageTagsByPage :exec
-- allow-deleted: retention purge hard delete.
DELETE FROM page_tags WHERE page_id = ANY($1::uuid[]);

-- name: PurgeDeletePageViewsByPage :exec
-- allow-deleted: retention purge hard delete.
DELETE FROM page_views WHERE page_id = ANY($1::uuid[]);

-- name: PurgeDeleteFavoritesByPage :exec
-- allow-deleted: retention purge hard delete.
DELETE FROM favorites WHERE page_id = ANY($1::uuid[]);

-- name: PurgeAttachmentsByPage :many
-- allow-deleted: attachment rows of purged pages, for the blob dedup check.
SELECT id, storage_key, sha256 FROM attachments WHERE page_id = ANY($1::uuid[]);

-- name: PurgeDeleteAttachmentsByIds :exec
-- allow-deleted: retention purge hard delete.
DELETE FROM attachments WHERE id = ANY($1::uuid[]);

-- name: PurgeBlobRefCount :one
-- Remaining live attachment rows for a sha256; zero means the blob is
-- orphaned and may go with its rows (DB§12: "no other live attachment row
-- has the same sha256").
SELECT count(*) FROM attachments WHERE sha256 = $1 AND deleted_at IS NULL;

-- name: PurgeStaleRevisionIds :many
-- allow-deleted: revisions past retention.revisions_days on live pages,
-- never a page's newest live revision.
SELECT r.id FROM page_revisions r
WHERE r.deleted_at IS NULL AND r.created_at < $1
  AND r.page_id IN (SELECT id FROM pages WHERE deleted_at IS NULL)
  AND r.id <> (
    SELECT n.id FROM page_revisions n
    WHERE n.page_id = r.page_id AND n.deleted_at IS NULL
    ORDER BY n.created_at DESC, n.id DESC LIMIT 1)
ORDER BY r.created_at
LIMIT $2;

-- name: PurgeDeleteRevisionsByIds :exec
-- allow-deleted: retention purge hard delete.
DELETE FROM page_revisions WHERE id = ANY($1::uuid[]);

-- name: PurgeStaleSessionIds :many
-- allow-deleted: sessions expired or soft-deleted more than
-- retention.sessions_days ago.
SELECT id FROM sessions
WHERE expires_at < $1 OR deleted_at < $1
ORDER BY created_at
LIMIT $2;

-- name: PurgeDeleteSessionsByIds :exec
-- allow-deleted: retention purge hard delete.
DELETE FROM sessions WHERE id = ANY($1::uuid[]);

-- name: PurgeFinishedJobIds :many
-- allow-deleted: finished jobs past retention.jobs_days.
SELECT id FROM jobs
WHERE job_status_key IN ('SUCCEEDED', 'FAILED', 'CANCELLED')
  AND COALESCE(finished_at, updated_at) < $1
ORDER BY created_at
LIMIT $2;

-- name: PurgeDeleteJobsByIds :exec
-- allow-deleted: retention purge hard delete. Export files arrive with M6.
DELETE FROM jobs WHERE id = ANY($1::uuid[]);

-- name: PurgeStalePageViewIds :many
-- allow-deleted: page views past retention.page_views_days.
SELECT id FROM page_views
WHERE viewed_at < $1
ORDER BY viewed_at
LIMIT $2;

-- name: PurgeDeletePageViewsByIds :exec
-- allow-deleted: retention purge hard delete.
DELETE FROM page_views WHERE id = ANY($1::uuid[]);

-- name: PurgeDeletedSpaceMemberIds :many
-- allow-deleted: soft-deleted memberships past retention.deleted_records_days.
SELECT id FROM space_members WHERE deleted_at < $1 ORDER BY created_at LIMIT $2;

-- name: PurgeDeleteSpaceMembersByIds :exec
-- allow-deleted: retention purge hard delete.
DELETE FROM space_members WHERE id = ANY($1::uuid[]);

-- name: PurgeDeletedTagIds :many
-- allow-deleted: soft-deleted tags past retention.deleted_records_days.
SELECT id FROM tags WHERE deleted_at < $1 ORDER BY created_at LIMIT $2;

-- name: PurgeDeletePageTagsByTagIds :exec
-- allow-deleted: the FK rows of purged tags go first.
DELETE FROM page_tags WHERE tag_id = ANY($1::uuid[]);

-- name: PurgeDeleteTagsByIds :exec
-- allow-deleted: retention purge hard delete.
DELETE FROM tags WHERE id = ANY($1::uuid[]);

-- name: PurgeDeletedInviteIds :many
-- allow-deleted: soft-deleted invites past retention.deleted_records_days.
SELECT id FROM invites WHERE deleted_at < $1 ORDER BY created_at LIMIT $2;

-- name: PurgeDeleteInvitesByIds :exec
-- allow-deleted: retention purge hard delete.
DELETE FROM invites WHERE id = ANY($1::uuid[]);

-- name: PurgeDeletedFavoriteIds :many
-- allow-deleted: soft-deleted favorites past retention.deleted_records_days.
SELECT id FROM favorites WHERE deleted_at < $1 ORDER BY created_at LIMIT $2;

-- name: PurgeDeleteFavoritesByIds :exec
-- allow-deleted: retention purge hard delete.
DELETE FROM favorites WHERE id = ANY($1::uuid[]);

-- name: PurgeDeletedPageLinkIds :many
-- allow-deleted: soft-deleted links past retention.deleted_records_days.
SELECT id FROM page_links WHERE deleted_at < $1 ORDER BY created_at LIMIT $2;

-- name: PurgeDeletePageLinksByIds :exec
-- allow-deleted: retention purge hard delete.
DELETE FROM page_links WHERE id = ANY($1::uuid[]);

-- name: PurgeDeletedPageViewIds :many
-- allow-deleted: soft-deleted page views past retention.deleted_records_days.
SELECT id FROM page_views WHERE deleted_at < $1 ORDER BY viewed_at LIMIT $2;

-- name: PurgeDeletePageViewRowsByIds :exec
-- allow-deleted: retention purge hard delete.
DELETE FROM page_views WHERE id = ANY($1::uuid[]);

-- name: PurgePageInTrash :one
-- allow-deleted: delete-forever purges only pages still in the trash; a page
-- restored between the enqueue and the run is left alone (specs/api.md §2.7).
SELECT count(*) FROM pages WHERE id = $1 AND deleted_at IS NOT NULL;
