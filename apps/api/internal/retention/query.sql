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
SELECT id, page_id, storage_key, sha256 FROM attachments WHERE page_id = ANY($1::uuid[]);

-- name: PurgeAttachmentReferrer :one
-- allow-deleted: a page surviving the purge that still links the file, in its
-- body, front-matter or history. Live pages win, then the old owner space.
SELECT p.id FROM pages p
WHERE NOT (p.id = ANY(@purged_ids::uuid[]))
  AND (strpos(lower(p.content_md || p.frontmatter_raw), CAST(@attachment_id::uuid AS text)) > 0
       OR EXISTS (SELECT 1 FROM page_revisions r
                  WHERE r.page_id = p.id
                    AND strpos(lower(r.content_md || r.frontmatter_raw), CAST(@attachment_id::uuid AS text)) > 0))
ORDER BY p.deleted_at IS NOT NULL,
         p.space_id <> (SELECT o.space_id FROM pages o WHERE o.id = @owner_id::uuid),
         p.id
LIMIT 1;

-- name: PurgeReassignAttachment :exec
-- allow-deleted: hand a still-referenced file to the referring page.
UPDATE attachments SET page_id = @page_id WHERE id = @id;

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

-- name: PurgeDeletedPageTagIds :many
-- allow-deleted: removed page tags past retention.deleted_records_days.
SELECT id FROM page_tags WHERE deleted_at < $1 ORDER BY created_at LIMIT $2;

-- name: PurgeDeletePageTagsByIds :exec
-- allow-deleted: retention purge hard delete.
DELETE FROM page_tags WHERE id = ANY($1::uuid[]);

-- name: PurgeDeletedSpaceIds :many
-- allow-deleted: deleted spaces past retention.deleted_records_days, once
-- the trash rule has removed their pages.
SELECT s.id FROM spaces s
WHERE s.deleted_at < $1 AND NOT EXISTS (SELECT 1 FROM pages p WHERE p.space_id = s.id)
ORDER BY s.created_at
LIMIT $2;

-- name: PurgeDeleteSpaceMembersBySpaceIds :exec
-- allow-deleted: the memberships of purged spaces go first (FK).
DELETE FROM space_members WHERE space_id = ANY($1::uuid[]);

-- name: PurgeDeleteSpacesByIds :exec
-- allow-deleted: retention purge hard delete.
DELETE FROM spaces WHERE id = ANY($1::uuid[]);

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
-- restored between the enqueue and run is left alone (specs/api.md §2.7).
SELECT count(*) FROM pages WHERE id = $1 AND deleted_at IS NOT NULL;

-- Test fixtures (retention_integration_test.go): the statements below seed or
-- inspect rows for the purge tests, so no test file holds SQL.

-- name: AgePageDeletion :exec
-- allow-deleted: test fixture; marks a page deleted at the given time.
UPDATE pages SET deleted_at = $1 WHERE id = $2;

-- name: RestorePage :exec
-- allow-deleted: test fixture; brings a page back out of the trash.
UPDATE pages SET deleted_at = NULL WHERE id = $1;

-- name: CountPagesByID :one
-- allow-deleted: test fixture; counts a page whatever its deletion state.
SELECT count(*) FROM pages WHERE id = $1;

-- name: InsertAgedPageRevision :exec
-- allow-deleted: n/a — inserts a fresh row.
INSERT INTO page_revisions (page_id, page_version, title, frontmatter_raw,
                            content_md, author_id, created_at)
VALUES ($1, 1, 'doc', '', $2, $3, $4);

-- name: CountRevisionsByPage :one
-- allow-deleted: test fixture; counts a page's revisions whatever their state.
SELECT count(*) FROM page_revisions WHERE page_id = $1;

-- name: NewestRevisionContent :one
-- allow-deleted: test fixture; the newest revision's content, whatever its
-- deletion state.
SELECT content_md FROM page_revisions WHERE page_id = $1
ORDER BY created_at DESC LIMIT 1;

-- name: InsertAgedSession :exec
-- allow-deleted: n/a — inserts a fresh row.
INSERT INTO sessions (user_id, token_hash, expires_at) VALUES ($1, $2, $3);

-- name: CountSessionsByTokenHash :one
-- allow-deleted: test fixture; counts sessions whatever their state.
SELECT count(*) FROM sessions WHERE token_hash = $1;

-- name: InsertFinishedPurgeJob :exec
-- allow-deleted: n/a — inserts a fresh row.
INSERT INTO jobs (job_kind_key, job_status_key, finished_at)
VALUES ('PURGE', 'SUCCEEDED', $1);

-- name: InsertQueuedPurgeJob :exec
-- allow-deleted: n/a — inserts a fresh row.
INSERT INTO jobs (job_kind_key, job_status_key) VALUES ('PURGE', 'QUEUED');

-- name: CountPurgeJobsByStatus :one
-- allow-deleted: test fixture; counts PURGE jobs by status whatever their
-- state.
SELECT count(*) FROM jobs
WHERE job_kind_key = 'PURGE' AND job_status_key = $1;

-- name: CountOldPageViews :one
-- allow-deleted: test fixture; counts page views older than the cutoff.
SELECT count(*) FROM page_views WHERE viewed_at < $1;

-- name: CountPageViewsByPage :one
-- allow-deleted: test fixture; counts a page's views whatever their state.
SELECT count(*) FROM page_views WHERE page_id = $1;

-- name: InsertAgedPageView :exec
-- allow-deleted: n/a — inserts a fresh row.
INSERT INTO page_views (user_id, page_id, viewed_at) VALUES ($1, $2, $3);

-- name: GetTagByName :one
-- allow-deleted: test fixture; finds a tag by name whatever its state.
SELECT id FROM tags WHERE name = $1::text;

-- name: CountTagsByID :one
-- allow-deleted: test fixture; counts tags whatever their state.
SELECT count(*) FROM tags WHERE id = $1;

-- name: AgeTagDeletion :exec
-- allow-deleted: test fixture; marks a tag deleted at the given time.
UPDATE tags SET deleted_at = $1 WHERE id = $2;

-- name: CountPageTagsByTag :one
-- allow-deleted: test fixture; counts a tag's page_tags whatever their state.
SELECT count(*) FROM page_tags WHERE tag_id = $1;

-- name: CountDeletedMemberships :one
-- allow-deleted: test fixture; counts soft-deleted memberships.
SELECT count(*) FROM space_members WHERE deleted_at IS NOT NULL;

-- name: AgeMembershipDeletion :exec
-- allow-deleted: test fixture; marks a membership deleted at the given time.
UPDATE space_members SET deleted_at = $1 WHERE user_id = $2 AND space_id = $3;

-- name: InsertInvite :exec
-- allow-deleted: n/a — inserts a fresh row.
INSERT INTO invites (email, role_key, token_hash, created_by, expires_at)
VALUES ('x@example.com', 'MEMBER', $1, $2, now() + interval '1 day');

-- name: AgeAllInvites :exec
-- allow-deleted: test fixture; marks every invite deleted at the given time.
UPDATE invites SET deleted_at = $1;

-- name: CountDeletedInvites :one
-- allow-deleted: test fixture; counts soft-deleted invites.
SELECT count(*) FROM invites WHERE deleted_at IS NOT NULL;


-- name: InsertDeletedSpaceMember :exec
-- allow-deleted: test fixture; a membership soft-deleted at the given time.
INSERT INTO space_members (space_id, user_id, role_key, deleted_at)
VALUES ($1, $2, $3, $4);

-- name: InsertDeletedFavorite :exec
-- allow-deleted: test fixture; a favorite soft-deleted at the given time.
INSERT INTO favorites (user_id, page_id, position, deleted_at)
VALUES ($1, $2, $3, $4);

-- name: CountDeletedFavorites :one
-- allow-deleted: test fixture; counts soft-deleted favorites.
SELECT count(*) FROM favorites WHERE deleted_at IS NOT NULL;

-- name: InsertDeletedPageLink :exec
-- allow-deleted: test fixture; a link soft-deleted at the given time.
INSERT INTO page_links (source_page_id, target_page_id, target_title,
                         link_kind_key, deleted_at)
VALUES ($1, $2, $3, $4, $5);

-- name: CountDeletedPageLinks :one
-- allow-deleted: test fixture; counts soft-deleted links.
SELECT count(*) FROM page_links WHERE deleted_at IS NOT NULL;

-- name: InsertDeletedPageView :exec
-- allow-deleted: test fixture; a page view soft-deleted at the given time.
INSERT INTO page_views (user_id, page_id, viewed_at, deleted_at)
VALUES ($1, $2, $3, $4);

-- name: CountDeletedPageViews :one
-- allow-deleted: test fixture; counts soft-deleted page views.
SELECT count(*) FROM page_views WHERE deleted_at IS NOT NULL;

-- name: CountDeletedSpaceMembers :one
-- allow-deleted: test fixture; counts soft-deleted memberships.
SELECT count(*) FROM space_members WHERE deleted_at IS NOT NULL;

-- name: PurgeDeleteCollectionSchemasByPage :exec
-- allow-deleted: retention purge hard delete; a purged page's collection
-- schema goes with it (DB§12 trash_days, R3-F08).
DELETE FROM collection_schemas WHERE page_id = ANY($1::uuid[]);

-- name: PurgeDeleteCollectionViewsByPage :exec
-- allow-deleted: retention purge hard delete; a purged page's collection
-- views go with it (DB§12 trash_days, R3-F08).
DELETE FROM collection_views WHERE collection_page_id = ANY($1::uuid[]);

-- name: PurgeDeletedCollectionSchemaIds :many
-- allow-deleted: soft-deleted collection schemas past
-- retention.deleted_records_days.
SELECT id FROM collection_schemas WHERE deleted_at < $1 ORDER BY created_at LIMIT $2;

-- name: PurgeDeleteCollectionSchemasByIds :exec
-- allow-deleted: retention purge hard delete.
DELETE FROM collection_schemas WHERE id = ANY($1::uuid[]);

-- name: PurgeDeletedCollectionViewIds :many
-- allow-deleted: soft-deleted collection views past
-- retention.deleted_records_days.
SELECT id FROM collection_views WHERE deleted_at < $1 ORDER BY created_at LIMIT $2;

-- name: PurgeDeleteCollectionViewsByIds :exec
-- allow-deleted: retention purge hard delete.
DELETE FROM collection_views WHERE id = ANY($1::uuid[]);

-- name: PurgeDeleteSharesByPage :exec
-- allow-deleted: retention purge hard delete; a purged page's shares go
-- with it, children first (DB§12 trash_days).
DELETE FROM shares WHERE page_id = ANY($1::uuid[]);

-- name: PurgeDeletedShareIds :many
-- allow-deleted: soft-deleted shares past retention.deleted_records_days.
SELECT id FROM shares WHERE deleted_at < $1 ORDER BY created_at LIMIT $2;

-- name: PurgeDeleteSharesByIds :exec
-- allow-deleted: retention purge hard delete.
DELETE FROM shares WHERE id = ANY($1::uuid[]);

-- name: AgeShareDeletion :exec
-- allow-deleted: test fixture; marks a share deleted at the given time.
UPDATE shares SET deleted_at = $1 WHERE token = $2;

-- name: CountDeletedShares :one
-- allow-deleted: test fixture; counts soft-deleted shares.
SELECT count(*) FROM shares WHERE deleted_at IS NOT NULL;

-- name: CountLiveShares :one
SELECT count(*) FROM shares WHERE deleted_at IS NULL;

-- name: InsertCollectionSchema :exec
-- allow-deleted: n/a — inserts a fresh row (test fixture, possibly deleted).
INSERT INTO collection_schemas (page_id, deleted_at) VALUES ($1, $2);

-- name: InsertCollectionView :exec
-- allow-deleted: n/a — inserts a fresh row (test fixture, possibly deleted).
INSERT INTO collection_views (collection_page_id, name, view_type_key, position, deleted_at)
VALUES ($1, $2, $3, $4, $5);

-- name: CountCollectionSchemasByPage :one
-- allow-deleted: test fixture; counts a page's schemas whatever their state.
SELECT count(*) FROM collection_schemas WHERE page_id = $1;

-- name: CountCollectionViewsByPage :one
-- allow-deleted: test fixture; counts a page's views whatever their state.
SELECT count(*) FROM collection_views WHERE collection_page_id = $1;

-- name: CountDeletedCollectionSchemas :one
-- allow-deleted: test fixture; counts soft-deleted collection schemas.
SELECT count(*) FROM collection_schemas WHERE deleted_at IS NOT NULL;

-- name: CountDeletedCollectionViews :one
-- allow-deleted: test fixture; counts soft-deleted collection views.
SELECT count(*) FROM collection_views WHERE deleted_at IS NOT NULL;
