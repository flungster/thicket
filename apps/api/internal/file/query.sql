-- Attachments (specs/database.md §3.1). Content-addressed blobs live in the
-- BlobStore; rows record what was uploaded and to which page.

-- name: CreateAttachment :one
INSERT INTO attachments (page_id, sha256, mime_type, size_bytes, filename,
                         storage_key, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: GetAttachment :one
SELECT * FROM attachments
WHERE id = $1 AND deleted_at IS NULL;