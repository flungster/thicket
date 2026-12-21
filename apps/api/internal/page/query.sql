-- Pages (specs/database.md §3.1). Only the lookups that already have a
-- consumer live here; each milestone task adds its own queries.

-- name: GetPageSpaceID :one
-- The space a page lives in; authz resolves page access through it.
SELECT space_id FROM pages
WHERE id = $1 AND deleted_at IS NULL;