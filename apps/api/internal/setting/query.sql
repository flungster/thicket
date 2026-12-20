-- Settings storage (specs/database.md §1.3, configuration.md §2).
-- Rules: DB §11 — every SELECT on a standard table filters deleted_at IS NULL.

-- name: GetSetting :one
SELECT key, value FROM settings
WHERE key = $1 AND deleted_at IS NULL;

-- name: UpsertSetting :exec
INSERT INTO settings (key, value)
VALUES ($1, $2)
ON CONFLICT (key) WHERE deleted_at IS NULL
DO UPDATE SET value = excluded.value, updated_at = now();

-- name: ListSettings :many
-- Secrets are never returned by the API (configuration.md §2).
SELECT key, value FROM settings
WHERE deleted_at IS NULL AND key NOT LIKE 'secret.%'
ORDER BY key;