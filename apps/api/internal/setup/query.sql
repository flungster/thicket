-- Setup runs under a transaction-level advisory lock so concurrent setup
-- attempts cluster-wide serialise (specs/api.md §2.2, implementation-plan
-- M1-T03).

-- name: AdvisoryXactLock :exec
SELECT pg_advisory_xact_lock($1);