-- Shares: a published page and its subpages (specs/api.md §2.8, DB§6.1).

-- name: CreateShare :one
INSERT INTO shares (token, page_id, password_hash, expires_at, created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: GetLiveShare :one
SELECT * FROM shares
WHERE id = $1 AND deleted_at IS NULL;

-- name: GetLiveShareByPage :one
-- The page's own share; a page has at most one live share (DB§6.1).
SELECT * FROM shares
WHERE page_id = $1 AND deleted_at IS NULL;

-- name: GetLiveShareForUpdate :one
-- The share row with a write lock, read inside the update transaction so
-- concurrent PATCHes serialize (R5-F17): a merge that starts while another
-- waits for the lock sees the first one's write, not stale values.
SELECT * FROM shares
WHERE id = $1 AND deleted_at IS NULL
FOR UPDATE;

-- name: GetLiveShareByToken :one
-- The public entry point (API§2.8): the share a /share/<token> link
-- carries. Expiry is the handler's check so an expired, unpublished and
-- unknown token all answer with the same 404 page.
SELECT * FROM shares
WHERE token = $1 AND deleted_at IS NULL;

-- name: GetSubtreePageByTitle :one
-- Resolves an unresolved [[title]] (markdown.md §3.1) inside the
-- published subtree: case-insensitive exact title, live pages only,
-- earliest position first when several match.
SELECT p.id FROM pages p
WHERE lower(p.title) = lower($1)
  AND p.deleted_at IS NULL
  AND p.id = ANY(sqlc.arg(page_ids)::uuid[])
ORDER BY p.position
LIMIT 1;

-- name: SubtreeUsesFile :one
-- API§2.8: a share serves a file only when a live page of the published
-- subtree uses it. Attachment links carry the file id (markdown.md §4);
-- the substring match mirrors the retention referrer check (DB§12).
SELECT count(*) > 0 AS used
FROM pages p
WHERE p.id = ANY(@page_ids::uuid[])
  AND p.deleted_at IS NULL
  AND strpos(lower(p.content_md || p.frontmatter_raw), CAST(@file_id::uuid AS text)) > 0;

-- name: UpdateShare :one
-- updated_by records who changed the share (standards §1.1, R5-F01); the
-- updated_at trigger stamps the time.
UPDATE shares SET password_hash = $2, expires_at = $3, updated_by = $4
WHERE id = $1 AND deleted_at IS NULL
RETURNING *;

-- name: SoftDeleteShare :execrows
-- Unpublishing a share is a soft delete (DB§6.1).
UPDATE shares SET deleted_at = now()
WHERE id = $1 AND deleted_at IS NULL;

-- name: UnpublishSubtreeShares :exec
-- allow-deleted: a cross-space move soft-deletes the shares of every page
-- in the moved subtree, trashed descendants included (API§2.8: their link
-- rows survive the trash, so the sweep must not filter the pages).
WITH RECURSIVE subtree AS (
  SELECT p.id AS id FROM pages p WHERE p.id = $1::uuid
  UNION ALL
  SELECT c.id FROM pages c JOIN subtree s ON c.parent_id = s.id
)
UPDATE shares SET deleted_at = now()
WHERE shares.deleted_at IS NULL
  AND shares.page_id IN (SELECT subtree.id FROM subtree);