-- Shares: a published page and its subpages (specs/api.md §2.8, DB§6.1).

-- name: CreateShare :one
INSERT INTO shares (token, page_id, password_hash, expires_at, created_by)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetLiveShare :one
SELECT * FROM shares
WHERE id = $1 AND deleted_at IS NULL;

-- name: GetLiveShareByPage :one
-- The page's own share; a page has at most one live share (DB§6.1).
SELECT * FROM shares
WHERE page_id = $1 AND deleted_at IS NULL;

-- name: UpdateShare :one
UPDATE shares SET password_hash = $2, expires_at = $3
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