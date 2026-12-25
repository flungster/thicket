-- Jobs (specs/database.md §1.3). The claim statement is fixed by §11.5;
-- every status transition keeps locked_by = the claiming worker so a job
-- released at shutdown cannot be finished by its original worker.

-- name: EnqueueJob :one
INSERT INTO jobs (job_kind_key, payload, run_at)
VALUES ($1, $2, $3)
RETURNING *;

-- name: EnqueueJobBy :one
-- As EnqueueJob, but recording the creator: GET /jobs/{jobId} shows a job
-- to its creator or an admin (specs/api.md §2.10).
INSERT INTO jobs (job_kind_key, payload, run_at, created_by)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetJobById :one
SELECT * FROM jobs
WHERE id = $1 AND deleted_at IS NULL;

-- name: ClaimJob :one
-- specs/database.md §11.5: one QUEUED job per call, skipping rows another
-- worker holds.
-- allow-deleted: the outer id comes from the subquery, which filters.
UPDATE jobs SET job_status_key = 'RUNNING', started_at = now(),
                attempts = attempts + 1, locked_by = $1
WHERE id = (SELECT id FROM jobs
            WHERE job_status_key = 'QUEUED' AND run_at <= now() AND deleted_at IS NULL
            ORDER BY run_at FOR UPDATE SKIP LOCKED LIMIT 1)
RETURNING *;

-- name: CompleteJob :exec
UPDATE jobs SET job_status_key = 'SUCCEEDED', finished_at = now(),
                result = $2, last_error = NULL, locked_by = NULL
WHERE id = $1 AND locked_by = $3 AND deleted_at IS NULL;

-- name: RescheduleJob :exec
-- A failed attempt re-queues the job; the caller computes the backoff.
UPDATE jobs SET job_status_key = 'QUEUED', started_at = NULL, run_at = $2,
                last_error = $3, locked_by = NULL
WHERE id = $1 AND locked_by = $4 AND deleted_at IS NULL;

-- name: FailJob :exec
UPDATE jobs SET job_status_key = 'FAILED', finished_at = now(),
                last_error = $2, locked_by = NULL
WHERE id = $1 AND locked_by = $3 AND deleted_at IS NULL;

-- name: ReleaseLockedJobs :exec
-- Shutdown: this worker's RUNNING jobs go back to QUEUED so another worker
-- (or the next start) picks them up.
UPDATE jobs SET job_status_key = 'QUEUED', started_at = NULL, locked_by = NULL
WHERE job_status_key = 'RUNNING' AND locked_by = $1 AND deleted_at IS NULL;

-- name: ReclaimStaleJobs :execrows
-- A crash leaves its jobs RUNNING for ever. Those started before $1 go back
-- to the queue, or fail when their attempts are used up.
UPDATE jobs
SET job_status_key = CASE WHEN attempts >= max_attempts THEN 'FAILED' ELSE 'QUEUED' END,
    finished_at = CASE WHEN attempts >= max_attempts THEN now() END,
    started_at = NULL, locked_by = NULL, last_error = 'worker lost'
WHERE job_status_key = 'RUNNING' AND started_at < $1 AND deleted_at IS NULL;

-- name: JobExistsForScheduled :one
-- The scheduler's dedup: any job of this kind already enqueued for the
-- given scheduledFor day (plan M2-T04b).
SELECT EXISTS(
  SELECT 1 FROM jobs
  WHERE job_kind_key = $1 AND (payload->>'scheduledFor') = sqlc.arg(scheduled_for)::text AND deleted_at IS NULL
) AS exists;
-- name: ListJobsByKind :many
-- Test fixture: lets tests inspect enqueued jobs without hand-written SQL.
SELECT * FROM jobs
WHERE job_kind_key = $1 AND deleted_at IS NULL
ORDER BY created_at, id;
