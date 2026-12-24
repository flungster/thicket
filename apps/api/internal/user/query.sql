-- User administration (specs/api.md §2.8).
-- Rules: DB §11 — soft delete, deleted_at IS NULL on live reads.

-- name: ListUsersPage :many
-- Keyset page over live users, oldest first (cursor = created_at, id).
SELECT * FROM users
WHERE deleted_at IS NULL
  AND (sqlc.arg(after_created)::timestamptz IS NULL
       OR (created_at, id) > (sqlc.arg(after_created)::timestamptz, sqlc.arg(after_id)::uuid))
ORDER BY created_at, id
LIMIT sqlc.arg(limit_rows);

-- name: LockLastAdminGuard :exec
-- Serializes the last-admin guard of Update (M4 review): a role change or
-- disable takes this transaction-scoped advisory lock before counting, so
-- two concurrent demotions cannot both pass the count and leave the
-- workspace without an active admin.
SELECT pg_advisory_xact_lock(hashtext('thicket:users:last-admin'));

-- name: CountActiveAdmins :one
-- Live, enabled ADMIN users; disabled admins do not count (Q-021 #12).
SELECT count(*) FROM users
WHERE role_key = 'ADMIN' AND disabled_at IS NULL AND deleted_at IS NULL;

-- name: UpdateUserRole :exec
UPDATE users SET role_key = $2
WHERE id = $1 AND deleted_at IS NULL;

-- name: UpdateUserDisabledAt :exec
-- NULL re-enables the user; a timestamp disables it.
UPDATE users SET disabled_at = $2
WHERE id = $1 AND deleted_at IS NULL;

-- name: UserEmailLiveExists :one
SELECT EXISTS(SELECT 1 FROM users WHERE email = $1 AND deleted_at IS NULL);

-- name: UserUsernameLiveExists :one
SELECT EXISTS(SELECT 1 FROM users WHERE username = $1 AND deleted_at IS NULL);