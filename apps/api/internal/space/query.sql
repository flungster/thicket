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
-- exclude_id <> itself excludes the space being patched; NULL (create)
-- checks all.
SELECT EXISTS(
  SELECT 1 FROM spaces
  WHERE slug = $1
    AND (sqlc.arg(exclude_id)::uuid IS NULL OR id <> sqlc.arg(exclude_id)::uuid)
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

-- name: ListSpaceMembers :many
-- Live members of a space with their user rows, for
-- GET /spaces/{spaceId}/members (api.md §2.3).
SELECT u.id AS user_id, u.display_name, u.username, m.role_key
FROM space_members m
JOIN users u ON u.id = m.user_id
WHERE m.space_id = $1 AND m.deleted_at IS NULL
  AND u.deleted_at IS NULL
ORDER BY u.display_name;

-- name: LockLastOwnerGuard :exec
-- Serializes the last-owner guard of SetMemberRole and RemoveMember
-- (R5-F15): demotions and removals take this transaction-scoped advisory
-- lock before reading roles or counting owners, so two concurrent changes
-- cannot both pass the count and leave a space without an owner.
SELECT pg_advisory_xact_lock(hashtext('thicket:spaces:last-owner:' || $1::text));

-- name: CountActiveSpaceOwners :one
-- Live OWNER memberships whose user is active; disabled users do not count
-- toward the last-owner rule (Q-021 #12).
SELECT count(*)
FROM space_members m
JOIN users u ON u.id = m.user_id
WHERE m.space_id = $1 AND m.role_key = 'OWNER'
  AND m.deleted_at IS NULL
  AND u.deleted_at IS NULL AND u.disabled_at IS NULL;

-- name: GetLiveSpaceMemberRole :one
-- The caller's live membership role in a space; pgx.ErrNoRows when the user
-- is not a (live) member.
SELECT role_key FROM space_members
WHERE space_id = $1 AND user_id = $2 AND deleted_at IS NULL;

-- name: IsTargetUserDisabled :one
-- allow-deleted: a soft-deleted user is not an active owner either, so the
-- last-owner rule ignores them as it ignores a disabled one.
-- Whether the target of a member change is disabled. Only active owners count
-- toward the last-owner rule, so removing a disabled owner stays allowed even
-- when one active owner remains (R5-F18, specs/api.md §2.3).
SELECT EXISTS (
  SELECT 1 FROM users WHERE id = $1 AND disabled_at IS NOT NULL
) AS disabled;

-- name: GetActiveUserForMembership :one
-- A live, enabled user, the only kind the member endpoints accept as a
-- target ("disabled users cannot be added", api.md §2.3).
SELECT * FROM users
WHERE id = $1 AND deleted_at IS NULL AND disabled_at IS NULL;

-- name: RestoreSpaceMember :one
-- allow-deleted: re-adding a removed member restores the soft-deleted row in place and brings it back live; an already-live row just gets its role updated (standards §1.1, R5-F23).
-- When legacy duplicates exist it picks one row: a live one first, then the newest.
UPDATE space_members SET role_key = $3, deleted_at = NULL
WHERE id IN (SELECT sm.id FROM space_members sm
             WHERE sm.space_id = $1 AND sm.user_id = $2
               ORDER BY (sm.deleted_at IS NOT NULL), sm.created_at DESC LIMIT 1)
RETURNING id;

-- name: UpsertSpaceMember :exec
-- Inserts a membership that has no row at all (live or soft-deleted); an existing one is handled by RestoreSpaceMember, not re-inserted (standards §1.1). The ON CONFLICT covers the race of two concurrent adds for a live row.
INSERT INTO space_members (space_id, user_id, role_key)
VALUES ($1, $2, $3)
ON CONFLICT (space_id, user_id) WHERE deleted_at IS NULL
DO UPDATE SET role_key = EXCLUDED.role_key;

-- name: SoftDeleteSpaceMember :exec
UPDATE space_members SET deleted_at = now()
WHERE space_id = $1 AND user_id = $2 AND deleted_at IS NULL;

-- name: CountSpaceMemberRows :one
-- allow-deleted: test fixture; counts every membership row of a pair, live or
-- soft-deleted (members_integration_test.go).
SELECT count(*) FROM space_members WHERE space_id = $1 AND user_id = $2;

-- name: ListMemberCandidatesPage :many
-- Keyset page (cursor = created_at, id) over live, enabled users who are
-- not live members of $1 (GET /spaces/{spaceId}/member-candidates).
SELECT u.id, u.username, u.display_name, u.created_at
FROM users u
WHERE u.deleted_at IS NULL AND u.disabled_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM space_members m
    WHERE m.space_id = $1 AND m.user_id = u.id AND m.deleted_at IS NULL)
  AND (sqlc.arg(after_created)::timestamptz IS NULL
       OR (u.created_at, u.id) > (sqlc.arg(after_created)::timestamptz, sqlc.arg(after_id)::uuid))
ORDER BY u.created_at, u.id
LIMIT sqlc.arg(limit_rows);