-- Collections (specs/collections.md §1–§3; specs/database.md §7.3). The
-- page-level convert/turn-back touch the pages row too; every query here
-- filters deleted_at IS NULL unless annotated.

-- name: GetCollectionPage :one
-- The page a collection lives on; the service resolves authz through it.
SELECT * FROM pages
WHERE id = $1 AND deleted_at IS NULL;

-- name: SetPageIsCollection :exec
UPDATE pages
SET is_collection = $2, updated_by = $3
WHERE id = $1 AND deleted_at IS NULL;

-- name: CreateCollectionSchema :one
INSERT INTO collection_schemas (page_id, schema, created_by, updated_by)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetLiveCollectionSchemaByPage :one
SELECT * FROM collection_schemas
WHERE page_id = $1 AND deleted_at IS NULL;

-- name: UpdateCollectionSchema :execrows
-- Versioned write (specs/api.md §1.4): applies only when the stored version
-- still matches If-Match; version bumps by 1.
UPDATE collection_schemas
SET schema = $2, version = version + 1, updated_by = $3
WHERE page_id = $1 AND deleted_at IS NULL AND version = $4;

-- name: SoftDeleteCollectionSchemaByPage :execrows
UPDATE collection_schemas
SET deleted_at = now(), updated_by = $2
WHERE page_id = $1 AND deleted_at IS NULL;

-- name: ListLiveCollectionViews :many
SELECT * FROM collection_views
WHERE collection_page_id = $1 AND deleted_at IS NULL
ORDER BY position;

-- name: ListLiveCollectionViewsForUpdate :many
-- The live views of one collection with a write lock, in position order so
-- concurrent deletes serialize: the last-view check runs under lock.
SELECT * FROM collection_views
WHERE collection_page_id = $1 AND deleted_at IS NULL
ORDER BY position FOR UPDATE;

-- name: MaxLiveCollectionViewPosition :one
-- The largest live position among the views, for appending a new view last.
SELECT COALESCE(MAX(position), '')::text AS position FROM collection_views
WHERE collection_page_id = $1 AND deleted_at IS NULL;

-- name: CreateCollectionView :one
INSERT INTO collection_views
  (collection_page_id, name, view_type_key, position, definition, created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: CreateCollectionViewImported :one
-- The ZIP import path (MD§7): the importer assigns the view id up front so
-- thicket-view blocks can be remapped before the insert.
INSERT INTO collection_views
  (id, collection_page_id, name, view_type_key, position, definition, created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: SoftDeleteCollectionViewsByPage :execrows
UPDATE collection_views
SET deleted_at = now(), updated_by = $2
WHERE collection_page_id = $1 AND deleted_at IS NULL;

-- name: ListCollectionRows :many
-- The live child pages of a collection in display order: the rows
-- (specs/collections.md §1). Used by the retype and option-rename jobs.
SELECT * FROM pages
WHERE parent_id = $1 AND deleted_at IS NULL
ORDER BY position;

-- name: UpdateCollectionViewDefinition :execrows
-- Used when an option rename reaches every saved view in the schema
-- transaction (specs/collections.md §2.3).
UPDATE collection_views
SET definition = $2, version = version + 1, updated_by = $3
WHERE id = $1 AND deleted_at IS NULL;

-- name: GetLiveCollectionView :one
-- One live view; PUT and DELETE /views/{viewId} resolve authz through its
-- collection page.
SELECT * FROM collection_views
WHERE id = $1 AND deleted_at IS NULL;

-- name: UpdateCollectionView :execrows
-- Versioned write (specs/api.md §1.4): applies only when the stored version
-- still matches If-Match; version bumps by 1. Name and definition always
-- carry values (the service fills the kept one in).
UPDATE collection_views
SET name = $2, definition = $3, version = version + 1, updated_by = $4
WHERE id = $1 AND deleted_at IS NULL AND version = $5;

-- name: SoftDeleteCollectionView :execrows
UPDATE collection_views
SET deleted_at = now(), updated_by = $2
WHERE id = $1 AND deleted_at IS NULL;

-- name: ListLivePageBriefsByIds :many
-- The pages a PAGE_LINK value references, for the pageLinks of a rows
-- response (specs/collections.md §5): id and title, live pages only. The
-- access check happens in the service, not here.
SELECT id, title FROM pages
WHERE id = ANY($1::uuid[]) AND deleted_at IS NULL;
-- name: ListLiveRowsForImport :many
-- The collection's live rows for CSV import matching (specs/collections.md
-- §7): id, title and stored properties. Every live child is a candidate,
-- trashed rows are not.
SELECT id, title, properties FROM pages
WHERE parent_id = $1 AND deleted_at IS NULL
ORDER BY position;

-- Perf tool fixtures (cmd/thicket-collectionperf, M5-T11): the dev-only run
-- seeds a large collection straight into the database and hard-deletes it all
-- again, including its own user.

-- name: SetStatementTimeout :one
-- allow-deleted: n/a — sets a transaction-local value; reads no table. Bounds one
-- compiled query to 5 s (COL§4 rule 7); is_local keeps it inside the caller's
-- transaction, like SET LOCAL did.
SELECT set_config('statement_timeout', '5s', true);

-- name: PerfSeedRows :exec
-- allow-deleted: n/a — inserts fresh rows. One batch of child pages under the
-- collection; space, parent and author are constant per call. Position, title
-- and properties travel as parallel arrays (equal length).
INSERT INTO pages (space_id, parent_id, position, title, properties, updated_by)
SELECT @space::uuid, @parent_id::uuid, (j->>'pos'), (j->>'ttl'), j->'prp', @author::uuid
FROM jsonb_array_elements(@rows::jsonb) AS j;

-- name: PerfDeleteRows :exec
-- allow-deleted: perf cleanup hard delete; the seeded child rows.
DELETE FROM pages WHERE parent_id = $1::uuid;

-- name: PerfDeleteViews :exec
-- allow-deleted: perf cleanup hard delete; the collection's views.
DELETE FROM collection_views WHERE collection_page_id = $1::uuid;

-- name: PerfDeleteSchema :exec
-- allow-deleted: perf cleanup hard delete; the collection's schema.
DELETE FROM collection_schemas WHERE page_id = $1::uuid;

-- name: PerfDeleteCollectionPage :exec
-- allow-deleted: perf cleanup hard delete; the seeded collection page.
DELETE FROM pages WHERE id = $1::uuid;

-- name: PerfDeleteSpaceMembers :exec
-- allow-deleted: perf cleanup hard delete; the space's memberships reference
-- both it and its creator user.
DELETE FROM space_members WHERE space_id = $1::uuid;

-- name: PerfDeleteSpace :exec
-- allow-deleted: perf cleanup hard delete.
DELETE FROM spaces WHERE id = $1::uuid;

-- name: PerfDeleteUser :exec
-- allow-deleted: perf cleanup removes its own synthetic admin user; every row
-- that references it (memberships, pages, schemas, views) is gone by then.
DELETE FROM users WHERE id = $1::uuid;
