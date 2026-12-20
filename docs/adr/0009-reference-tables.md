# ADR-0009: Reference tables instead of enum types

- Status: Accepted
- Date: 2026-12-20
- Deciders: Owner, anthropic/claude-opus-5.5 (planning)

## Decision

Every persisted enumeration is a `ref_*` table with `key` (uppercase primary key) and `description`. Columns reference it via `*_key` foreign keys. Go and TypeScript constants are generated from the migrations by `tools/refgen`, and a test checks that code and database agree. Postgres ENUM types are not used. Transient protocol values (HTTP error codes, log levels) are not reference tables.

## Why

- This is the owner's standard.
- Readable keys in data and exports.
- Adding values is an additive INSERT, whereas ENUM changes are awkward.
- Foreign keys keep data valid.

## Consequences

- Values stored in jsonb (filter operators, colors) cannot have foreign keys, so the API validates them against the generated constants.
- Values are never deleted or renamed.
