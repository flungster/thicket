-- Auth: users and sessions (specs/database.md §2.1, api.md §1.5).
-- Rules: DB §11 — soft delete, deleted_at IS NULL on live reads.

-- name: CreateUser :one
INSERT INTO users (email, username, display_name, password_hash, role_key, disabled_at, last_login_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: GetUserByID :one
SELECT * FROM users
WHERE id = $1 AND deleted_at IS NULL;

-- name: GetUserByLogin :one
-- login matches email or username (citext compares case-insensitively).
SELECT * FROM users
WHERE (email = $1 OR username = $1) AND deleted_at IS NULL;

-- name: CountUsers :one
SELECT count(*) FROM users WHERE deleted_at IS NULL;

-- name: UpdateUserPassword :exec
UPDATE users SET password_hash = $2
WHERE id = $1 AND deleted_at IS NULL;

-- name: UpdateUserDisplayName :one
UPDATE users SET display_name = $2
WHERE id = $1 AND deleted_at IS NULL
RETURNING *;

-- name: TouchUserLastLogin :exec
UPDATE users SET last_login_at = now()
WHERE id = $1 AND deleted_at IS NULL;

-- name: CreateSession :one
INSERT INTO sessions (user_id, token_hash, expires_at, last_seen_at, user_agent, ip)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, expires_at, last_seen_at;

-- name: GetSessionByHash :one
SELECT id, user_id, expires_at, last_seen_at FROM sessions
WHERE token_hash = $1 AND deleted_at IS NULL;

-- name: SlideSession :exec
-- Sliding session: at most one write per 5 minutes (api.md §1.5).
UPDATE sessions SET last_seen_at = now(), expires_at = $2
WHERE id = $1 AND deleted_at IS NULL
  AND last_seen_at < now() - interval '5 minutes';

-- name: RevokeSession :exec
UPDATE sessions SET deleted_at = now()
WHERE id = $1 AND deleted_at IS NULL;

-- name: RevokeUserSessionsExcept :exec
UPDATE sessions SET deleted_at = now()
WHERE user_id = $1 AND id <> $2 AND deleted_at IS NULL;