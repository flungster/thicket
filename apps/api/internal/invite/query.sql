-- Invites (specs/api.md §2.8, specs/database.md §2.1).
-- Rules: DB §11 — soft delete, deleted_at IS NULL on live reads.

-- name: CreateInvite :one
INSERT INTO invites (token_hash, role_key, email, expires_at, created_by)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: ListLiveInvites :many
-- Live, unused, unexpired invites (specs/api.md §2.8: GET /invites).
SELECT * FROM invites
WHERE deleted_at IS NULL AND used_at IS NULL AND expires_at > now()
ORDER BY created_at;

-- name: SoftDeleteInvite :execrows
-- Revoking an invite soft-deletes it.
UPDATE invites SET deleted_at = now()
WHERE id = $1 AND deleted_at IS NULL;

-- name: GetLiveInviteByTokenHash :one
-- The invite a token points at, when it can still be used.
SELECT * FROM invites
WHERE token_hash = $1 AND deleted_at IS NULL AND used_at IS NULL AND expires_at > now();

-- name: ConsumeInvite :one
-- Marks the invite used in the sign-up transaction. The guards make a
-- concurrent or repeated use a no-rows result; an email-restricted invite
-- only matches its own address (citext compares case-insensitively).
UPDATE invites SET used_at = now(), used_by = $2
WHERE token_hash = $1 AND deleted_at IS NULL AND used_at IS NULL
  AND expires_at > now()
  AND (email IS NULL OR email = $3)
RETURNING *;