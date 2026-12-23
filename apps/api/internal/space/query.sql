-- Spaces and membership (specs/database.md §3.1, api.md §2.3).
-- Rules: DB §11 — soft delete, deleted_at IS NULL on live reads.

-- name: CreateSpace :one
INSERT INTO spaces (slug, name, description, icon, visibility_key, created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: GetSpace :one
SELECT * FROM spaces
WHERE id = $1 AND deleted_at IS NULL;

-- name: SlugLiveExists :one
-- id <> $2 excludes the space being patched; $2 NULL (create) checks all.
SELECT EXISTS(
  SELECT 1 FROM spaces
  WHERE slug = $1
    AND ($2::uuid IS NULL OR id <> $2)
    AND deleted_at IS NULL
) AS exists;

-- name: UpdateSpace :one
-- All fields are written explicitly; the service merges with the current
-- row so "omitted" and "cleared" stay distinguishable.
UPDATE spaces
SET slug = $2, name = $3, description = $4, icon = $5,
    visibility_key = $6, updated_by = $7
WHERE id = $1 AND deleted_at IS NULL
RETURNING *;

-- name: SoftDeleteSpace :exec
UPDATE spaces SET deleted_at = $2
WHERE id = $1 AND deleted_at IS NULL;

-- name: SoftDeleteSpacePages :exec
-- Cascade: the pages of a deleted space die with the same deleted_at
-- (api.md §2.3 DELETE /spaces/{spaceId}).
UPDATE pages SET deleted_at = $2
WHERE space_id = $1 AND deleted_at IS NULL;

-- name: CreateSpaceMember :exec
INSERT INTO space_members (space_id, user_id, role_key)
VALUES ($1, $2, $3);

-- name: GetSpaceMemberRole :one
SELECT role_key FROM space_members
WHERE space_id = $1 AND user_id = $2 AND deleted_at IS NULL;

-- name: ListSpacesForUser :many
-- Spaces visible to $1: memberships, plus every MEMBERS/PUBLIC space for
-- any signed-in user, and every space for admins (api.md §1.6). my_role_key
-- is '' for non-members.
SELECT s.*, COALESCE(m.role_key, '') AS my_role_key
FROM spaces s
LEFT JOIN space_members m
  ON m.space_id = s.id AND m.user_id = @user_id AND m.deleted_at IS NULL
WHERE s.deleted_at IS NULL
  AND (@is_admin::bool OR m.id IS NOT NULL OR s.visibility_key IN ('MEMBERS', 'PUBLIC'))
ORDER BY s.name;