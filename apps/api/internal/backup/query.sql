-- Restore serialization (ADR-0015, R8-F09). A Postgres advisory lock on the
-- postgres database guards every restore and recovery: locks are per-database,
-- so both the CLI and the server take it there.

-- name: TryAcquireRestoreLock :one
SELECT pg_try_advisory_lock(hashtext('thicket-restore'));

-- name: ReleaseRestoreLock :exec
SELECT pg_advisory_unlock(hashtext('thicket-restore'));
