-- Pages (specs/database.md §3.1). Only the lookups that already have a
-- consumer live here; each milestone task adds its own queries.

-- name: GetPageSpaceID :one
-- The space a page lives in; authz resolves page access through it.
SELECT space_id FROM pages
WHERE id = $1 AND deleted_at IS NULL;

-- name: CreatePage :one
INSERT INTO pages (space_id, parent_id, position, title, icon,
                   frontmatter_raw, properties, content_md, created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
RETURNING *;

-- name: GetPage :one
SELECT * FROM pages
WHERE id = $1 AND deleted_at IS NULL;

-- name: GetPagePosition :one
-- The anchor page's position, for "insert after" placement.
SELECT position FROM pages
WHERE id = $1 AND deleted_at IS NULL;

-- name: MaxSiblingPosition :one
-- The largest live position among the siblings of (space, parent);
-- NULL when the sibling set is empty.
SELECT MAX(position) AS position
FROM pages
WHERE space_id = $1 AND parent_id IS NOT DISTINCT FROM $2
  AND deleted_at IS NULL;

-- name: NextSiblingPosition :one
-- The smallest live sibling position greater than $3, for the upper
-- bound of "insert after". NULL when there is none.
SELECT MIN(position) AS position
FROM pages
WHERE space_id = $1 AND parent_id IS NOT DISTINCT FROM $2
  AND position > $3 AND deleted_at IS NULL;

-- name: PageBreadcrumbs :many
-- Ancestors of the page, outermost first, via one recursive walk up the
-- parent chain.
WITH RECURSIVE chain AS (
  SELECT p.id, p.parent_id, p.title, p.icon, 0 AS depth
  FROM pages p
  WHERE p.id = $1 AND p.deleted_at IS NULL
  UNION ALL
  SELECT p.id, p.parent_id, p.title, p.icon, c.depth + 1
  FROM pages p
  JOIN chain c ON p.id = c.parent_id
  WHERE p.deleted_at IS NULL
)
SELECT id, title, icon FROM chain
WHERE depth > 0
ORDER BY depth DESC;

-- name: PageSubtreeIDs :many
-- The page and every live descendant, for subtree checks and cascade.
WITH RECURSIVE subtree AS (
  SELECT p0.id AS id FROM pages p0
  WHERE p0.id = $1 AND p0.deleted_at IS NULL
  UNION ALL
  SELECT p.id AS id FROM pages p
  JOIN subtree s ON p.parent_id = s.id
  WHERE p.deleted_at IS NULL
)
SELECT id FROM subtree;

-- name: SoftDeletePages :exec
-- One timestamp for a whole cascade (api.md §2.4 DELETE).
UPDATE pages SET deleted_at = $2
WHERE id = ANY($1::uuid[]) AND deleted_at IS NULL;