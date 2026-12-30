-- Attachments (specs/database.md §3.1). Content-addressed blobs live in the
-- BlobStore; rows record what was uploaded and to which page.

-- name: CreateAttachment :one
INSERT INTO attachments (page_id, sha256, mime_type, size_bytes, filename,
                         storage_key, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: CreateAttachmentImported :one
-- The ZIP import path (MD§7): the importer assigns the id up front so the
-- pages' attachment links can be rewritten before the insert.
INSERT INTO attachments (id, page_id, sha256, mime_type, size_bytes, filename,
                         storage_key, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: GetAttachment :one
SELECT * FROM attachments
WHERE id = $1 AND deleted_at IS NULL;

-- name: ListAttachmentsForPages :many
-- The duplicate path (specs/api.md §2.4): the live attachment rows owned
-- by the given pages, so their copies can point at the same stored blobs.
SELECT * FROM attachments
WHERE page_id = ANY(@page_ids::uuid[]) AND deleted_at IS NULL
ORDER BY created_at, id;