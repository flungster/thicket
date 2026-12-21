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

-- name: PrevSiblingPosition :one
-- The largest live sibling position smaller than $3, for the lower bound
-- of "insert before". NULL when there is none.
SELECT MAX(position) AS position
FROM pages
WHERE space_id = $1 AND parent_id IS NOT DISTINCT FROM $2
  AND position < $3 AND deleted_at IS NULL;

-- name: UpdatePageContent :execrows
-- Versioned write (specs/api.md §1.4): only applies when the stored
-- version still matches If-Match. version bumps by 1.
UPDATE pages
SET title = $2, icon = $3, frontmatter_raw = $4, properties = $5,
    content_md = $6, version = version + 1, updated_by = $7
WHERE id = $1 AND deleted_at IS NULL AND version = $8;

-- name: MovePage :exec
-- Reparents/repositions one page (a move never bumps version: the spec
-- returns the moved Page, and ordering is metadata, not content).
UPDATE pages
SET parent_id = $2, space_id = $3, position = $4, updated_by = $5
WHERE id = $1 AND deleted_at IS NULL;

-- name: MoveSubtreeSpace :exec
-- Cross-space move: the whole subtree follows the moved page.
UPDATE pages
SET space_id = $2, updated_by = $3
WHERE id = ANY($1::uuid[]) AND deleted_at IS NULL;

-- name: ListChildren :many
-- Direct children ordered by position, with hasChildren for the tree UI
-- (api.md §2.4 GET /spaces/{spaceId}/tree). LIMIT 1001: the caller
-- rejects more than 1000 children with 400.
SELECT p.*, EXISTS(
  SELECT 1 FROM pages c WHERE c.parent_id = p.id AND c.deleted_at IS NULL
) AS has_children
FROM pages p
WHERE p.space_id = $1 AND p.parent_id IS NOT DISTINCT FROM $2::uuid
  AND p.deleted_at IS NULL
ORDER BY p.position
LIMIT 1001;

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

-- name: TouchPageView :exec
-- Record that $1 viewed $2 (api.md §2.4): repeat views only move viewed_at.
INSERT INTO page_views (user_id, page_id, viewed_at)
VALUES ($1, $2, now())
ON CONFLICT (user_id, page_id) WHERE deleted_at IS NULL
DO UPDATE SET viewed_at = now();

-- name: ListRecentPageViews :many
-- Live pages the user viewed, newest view first, limited to the pages the
-- user can read: members always, MEMBERS/PUBLIC spaces for anyone signed
-- in, and everything for ADMIN (api.md §1.6, §2.4).
SELECT p.*, EXISTS(
  SELECT 1 FROM pages c WHERE c.parent_id = p.id AND c.deleted_at IS NULL
) AS has_children
FROM page_views pv
JOIN pages p ON p.id = pv.page_id AND p.deleted_at IS NULL
JOIN spaces s ON s.id = p.space_id AND s.deleted_at IS NULL
LEFT JOIN space_members m
  ON m.space_id = p.space_id AND m.user_id = $1 AND m.deleted_at IS NULL
WHERE pv.user_id = $1 AND pv.deleted_at IS NULL
  AND (@isAdmin OR m.id IS NOT NULL OR s.visibility_key IN ('MEMBERS', 'PUBLIC'))
ORDER BY pv.viewed_at DESC
LIMIT $2;