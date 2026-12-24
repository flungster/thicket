-- authz reads (specs/api.md §1.6). One query per Checker need that does
-- not fit the cached per-space lookups.

-- name: ReadableSpaceIDs :many
-- Every live space the user can read: all spaces for admins, membership
-- spaces and MEMBERS/PUBLIC spaces for everyone else.
SELECT s.id
FROM spaces s
LEFT JOIN space_members m
  ON m.space_id = s.id AND m.user_id = $1 AND m.deleted_at IS NULL
WHERE s.deleted_at IS NULL
  AND (sqlc.arg(is_admin)::bool OR m.id IS NOT NULL OR s.visibility_key IN ('MEMBERS', 'PUBLIC'));