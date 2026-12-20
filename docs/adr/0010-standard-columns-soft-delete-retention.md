# ADR-0010: Standard columns, soft delete, and user-configurable retention

- Status: Accepted
- Date: 2026-12-20
- Deciders: Owner, anthropic/claude-opus-5.5 (planning)

## Decision

Every non-reference table has `id` (UUIDv7), `created_at`, `updated_at` (set by trigger) and `deleted_at`. Application code only soft-deletes. Uniqueness uses partial indexes on live rows. A daily `PURGE` job is the only code that hard-deletes. Its retention windows are admin settings (`retention.*`), and 0 means never for trash and generic records.

## Why

- This is the owner's standard.
- It enables trash/restore and auditability, and data is never lost by accident.
- Configurable purges keep high-churn tables (sessions, jobs, page views) from growing forever.

## Consequences

- Every query must filter `deleted_at IS NULL`, and a CI lint checks this.
- Derived rows are reconciled by diff instead of being rewritten.
