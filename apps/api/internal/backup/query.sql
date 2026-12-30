-- Restore serialization (ADR-0015, R8-F09). A Postgres advisory lock on the
-- postgres database guards every restore and recovery: locks are per-database,
-- so both the CLI and the server take it there.

-- name: TryAcquireRestoreLock :one
SELECT pg_try_advisory_lock(hashtext('thicket-restore'));

-- name: ReleaseRestoreLock :exec
SELECT pg_advisory_unlock(hashtext('thicket-restore'));

-- Restore data preparation (API§2.11 steps 3 and 5). These touch ordinary
-- tables, so they live here instead of as raw SQL in restore.go (R8-F23).

-- name: CountActiveBackupJobs :one
SELECT count(*) FROM jobs WHERE job_kind_key = @kind AND (job_status_key IN (@queued, @running)) AND deleted_at IS NULL;

-- name: DatabaseIsEmpty :one
-- True when the database holds no pages or spaces. A restore skips its
-- PRE_RESTORE backup only on a fresh install; soft-deleted rows still mean it
-- is not one.
-- allow-deleted: deleted pages and spaces must count as content here, so no
-- soft-delete filter.
SELECT NOT EXISTS (SELECT 1 FROM pages) AND NOT EXISTS (SELECT 1 FROM spaces);

-- name: SoftDeleteAllSessions :exec
UPDATE sessions SET deleted_at = now() WHERE deleted_at IS NULL;

-- name: FailActiveJobsExceptKinds :exec
UPDATE jobs SET job_status_key = @failed, last_error = 'Interrupted by a restore', finished_at = now(), updated_at = now()
WHERE job_status_key IN (@queued, @running) AND NOT (job_kind_key = ANY(@kinds::text[])) AND deleted_at IS NULL;

-- name: RequeueActiveJobsOfKinds :exec
UPDATE jobs SET job_status_key = @queued, locked_by = NULL, started_at = NULL, run_at = now(), updated_at = now()
WHERE job_status_key IN (@queued, @running) AND job_kind_key = ANY(@kinds::text[]) AND deleted_at IS NULL;
