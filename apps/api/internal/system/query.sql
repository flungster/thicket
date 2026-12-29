-- System endpoints (specs/api.md §2.11, M7-T02a). The listing is read
-- only: no run or retry, and the payload column is not selected.

-- name: ListSystemJobs :many
-- Newest first, keyset-paginated on (created_at, id) (API§1.3). The
-- status and kind filters are optional; the cursor carries the last seen
-- (created_at, id) pair. The payload is not selected ("Payloads are not
-- returned", API§2.11); the result column is: it is the job outcome the
-- settings pages read (Q-015), not a payload.
SELECT id, created_at, updated_at, deleted_at, job_kind_key, job_status_key,
       run_at, started_at, finished_at, attempts, max_attempts, last_error,
       created_by, result
FROM jobs
WHERE deleted_at IS NULL
  AND (sqlc.narg('status')::text IS NULL OR job_status_key = sqlc.narg('status')::text)
  AND (sqlc.narg('kind')::text IS NULL OR job_kind_key = sqlc.narg('kind')::text)
  AND (sqlc.narg('cursor_created_at')::timestamptz IS NULL
       OR (created_at, id) < (sqlc.narg('cursor_created_at')::timestamptz,
                              sqlc.narg('cursor_id')::uuid))
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg('limit_count');

-- name: ServerVersion :one
-- The Postgres server version string (GET /system/status).
SELECT version();

-- name: DatabaseSizeBytes :one
SELECT pg_database_size(current_database());

-- name: LastSuccessfulBackupAt :one
-- The newest finished BACKUP job, for the backup health check (API§2.11):
-- the instance is unhealthy when backups are enabled, the instance is
-- older than 48 h and no backup is younger than 48 h.
SELECT max(finished_at)::timestamptz
FROM jobs
WHERE job_kind_key = 'BACKUP' AND job_status_key = 'SUCCEEDED' AND deleted_at IS NULL;