-- Export reads for the Markdown ZIP writer (specs/markdown.md §6). Set-based
-- reads of the content a scope covers; every query filters deleted_at IS NULL.

-- name: ExportSpaceOfPage :one
-- The space of a page, for the export authz check before enqueueing.
SELECT space_id FROM pages
WHERE id = $1 AND deleted_at IS NULL;

-- name: ExportSpaces :many
-- The spaces of the export, in folder order (by name). A NULL array means
-- every live space (WORKSPACE scope).
SELECT * FROM spaces
WHERE deleted_at IS NULL
  AND (@space_ids::uuid[] IS NULL OR id = ANY(@space_ids::uuid[]))
ORDER BY name, id;

-- name: ExportPagesInSpaces :many
-- Every live page of the given spaces (SPACE and WORKSPACE scopes).
SELECT * FROM pages
WHERE space_id = ANY(@space_ids::uuid[]) AND deleted_at IS NULL
ORDER BY position, id;

-- name: ExportPage :one
-- The single page of a PAGE export.
SELECT * FROM pages
WHERE id = $1 AND deleted_at IS NULL;

-- name: ExportPageTree :many
-- The page and every live descendant (PAGE_TREE scope), shallowest first.
WITH RECURSIVE subtree AS (
  SELECT p0.id AS id FROM pages p0
  WHERE p0.id = $1 AND p0.deleted_at IS NULL
  UNION ALL
  SELECT p.id FROM pages p
  JOIN subtree s ON p.parent_id = s.id
  WHERE p.deleted_at IS NULL
)
SELECT p.* FROM pages p
JOIN subtree st ON p.id = st.id
ORDER BY p.position, p.id;

-- name: ExportAttachments :many
-- The attachments referenced by the exported pages, with their owning live
-- page's space (R7-F02). The join drops attachments whose page is trashed or
-- was never attached to a page; the Go helper applies the requester's access.
SELECT a.*, p.space_id AS page_space_id FROM attachments a
JOIN pages p ON p.id = a.page_id AND p.deleted_at IS NULL
WHERE a.id = ANY(@ids::uuid[]) AND a.page_id IS NOT NULL AND a.deleted_at IS NULL;

-- name: ExportCollectionSchemas :many
-- The schema of every exported collection page.
SELECT page_id, schema FROM collection_schemas
WHERE page_id = ANY(@ids::uuid[]) AND deleted_at IS NULL;

-- name: ExportCollectionViews :many
-- The saved views of every exported collection, in position order.
SELECT * FROM collection_views
WHERE collection_page_id = ANY(@ids::uuid[]) AND deleted_at IS NULL
ORDER BY position;
-- name: LiveSpaceNames :many
-- The names of the given names held by live spaces; the ZIP importer
-- suffixes clashes with " (2)", " (3)", … (MD§7.1).
SELECT name FROM spaces
WHERE name = ANY(sqlc.arg(names)::text[])
  AND deleted_at IS NULL;
