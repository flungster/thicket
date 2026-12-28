# R6 — Go refactoring proposals (`apps/api`)

Written with the fourth R6 pass (`75719f8`, 2026-12-27) by anthropic/claude-sonnet-5-6.

The owner accepted all ten on 2026-12-27. The rules that later code must follow are in
`docs/engineering-standards.md` §5; the sections below describe the code as it was before.

These are proposals, not findings: none blocks the M5 tag, and the code behaves
correctly unless a finding in `R6.md` is named. The owner decides which become tasks.
The counts come from `grep` over non-test files, excluding generated code.

## What is already good

One package per domain, thin composition root, typed ref constants, sqlc for queries,
errors wrapped with `%w`, few interfaces (only where there is a second implementation
or a test seam), integration tests against real Postgres. Keep all of it. No proposal
here needs a new dependency or a schema change.

## Proposals, in the suggested order

| ID | Value | Effort | Proposal | Status |
|---|---|---|---|---|
| G1 | high | medium | Transactions through `pgx.BeginFunc` | done |
| G2 | high | medium | One source for HTTP error and handler boilerplate | open |
| G3 | high | small | One page "load for write" and a write struct | open |
| G4 | high | small | Deadlines and lifecycle for background work | done |
| G5 | medium | medium | Split `csvimport.go` and type its plan | open |
| G6 | medium | small | Typed view definitions in `rename.go` | open |
| G7 | medium | small | Tidy the composition root | open |
| G8 | medium | medium | Authentication as middleware | open |
| G9 | low | small | Idiom nits | open |
| G10 | medium | small | Stricter linting | open |

### G1 — `pgx.BeginFunc`

28 places write `Begin`, `defer tx.Rollback`, `db.New(tx)`, `Commit` by hand;
`pgx.BeginFunc` is used nowhere. It commits on a nil return and rolls back otherwise,
so a forgotten commit becomes impossible. A small helper gives the queries too:

```go
// database.InTx runs fn in one transaction, committing when it returns nil.
func InTx(ctx context.Context, pool *pgxpool.Pool, fn func(pgx.Tx, *db.Queries) error) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return fn(tx, db.New(tx)) })
}
```

Convert one package per commit; the existing integration tests cover the behaviour.
Services could also keep `q *db.Queries` instead of calling `db.New(s.pool)` (105
call sites).

### G2 — shared error and handler helpers

- 10 `mapError` functions and 32 `&httpx.StatusError{…}` literals repeat status, code
  and message. Add `httpx.Conflict(msg)`, `Forbidden(msg)`, `PreconditionRequired()`
  and `VersionConflict(msg, current)`.
- `parseIfMatch` and `etag` are copied between `page` and `collection` handlers. Move
  them to `httpx`.
- "The upload is too large." is built three times in `collection/handlers.go`, and
  `readUploadPart` and `readImportParts` are two multipart loops. Keep one loop that
  returns the named parts, and one 413 value.

This serves standards §5 ("map domain errors to HTTP status codes in one place").

### G3 — the page write path

`page.Service.save` and `UpdateProperties` (`page/service.go`, about lines 452-550)
repeat some thirty lines: load the page, check read, check edit, check the version.
Extract `loadForWrite(ctx, q, actor, id, ifVersion) (db.Page, error)`, so the two
authorization paths cannot drift. `applyWrite` takes 12 parameters ending in two bare
booleans; pass a struct with named fields, and let `WriteRow` pass `revision` through
instead of branching into two identical calls.

`authz.New(q, actor.ID, actor.Role == ref.UserRoleAdmin)` and its relatives appear
about 30 times. Add `auth.User.IsAdmin()` and one constructor (check the import
direction between `auth` and `authz` first).

### G4 — contexts, deadlines and shutdown

Standards §5 asks for a timeout on every DB and external call.

- A job runs under `context.WithoutCancel` with no deadline (`job.go` `run`). A stuck
  job holds a worker for ever, and after `staleAfter` (1 h) it is re-queued while still
  running. Give `execute` a `context.WithTimeout` shorter than `staleAfter`.
- `Scheduler.Stop` cancels but does not wait for its goroutine. `sync.WaitGroup.Go`
  fits both it and `Worker`.
- `Worker.Stop` takes a context and ignores it: see R6-F84.
- Permanent failures (import refused: disabled user, lost access) are retried until
  `max_attempts`. A `job.Permanent(err)` wrapper would fail them at once, and is a
  natural home for the user-safe message of R6-F85.

### G5 — `csvimport.go` (1,215 lines)

Split by responsibility within the package: parsing, type inference, planning (all
pure), and the service with its job. While there:

- `planColumn` encodes its role in `IsThicketID`, `IsTitle`, `Prop` and `NewProp`,
  and two booleans plus two pointers allow states that cannot happen. Use a role type.
- `NewProperties` and `NewPropertyKeys` are parallel slices; use one slice of structs.
- `buildImportPlan` is one function of about 200 lines. Its column roles, matching and
  value passes are already separate steps: make them three functions. Do this after
  R6-F71, F78, F79 and F86, which all land here.

`query.go` (1,200) and `page/service.go` (1,043) are next, less urgently.

### G6 — typed view definitions

`rename.go` edits saved views as `map[string]any` with type assertions and returns
three values from `pruneFilterNode`, while `ViewDefinition` and its filter types exist
in `query.go`. Working on the types removes the assertions and would have made R6-F87
harder to write. First check that a decode and re-encode keeps every stored field.

### G7 — composition root (`cmd/thicket-api/main.go`)

- `collection.New` and `file.New` are each called twice, and `setting.New` three times,
  so the worker and the API hold different instances. Build each service once.
- `pageSvc.Presence` is set on an exported field after construction; pass it to
  `page.New`.
- `newAPIServer` returns an error that is always nil.
- `log, _ := logx.New(…)` discards a value without saying why.
- The "unknown subcommand" message omits `user`.

### G8 — authentication middleware

`caller()` is copied into six handler packages, with `GuardSetupErr` in about 25
places, and every handler type carries `Authn` and `Gate`. A strict middleware could
run the gate and put the `auth.User` in the context. This touches authorization: public
operations need an explicit allow-list, deny by default, and the role matrix test must
pass unchanged. Do it on its own, with a review.

### G9 — idiom nits

- `var cap` shadows the builtin (`api/server.go`).
- `page, err := s.loadWritable(…)` shadows the `page` package in `collection`.
- `type_` (`csvimport.go`): use `format`.
- `fmt.Errorf("%w: %v", ErrFrontmatterInvalid, err)` drops the cause from the chain;
  Go allows `%w: %w` (`page/service.go`, three places).
- `sort` and `slices` are both used in `rows.go`; prefer `slices`.
- Constructors are `New` in most packages and `NewService` in `job`; handler fields are
  `Service` or `Svc`.

### G10 — linting

`.golangci.yml` enables only the formatters on top of the default linters. `errorlint`,
`revive`, `gocritic`, `unparam`, `contextcheck`, `noctx` and `bodyclose` ship with
golangci-lint, so none is a new dependency. Enable them one at a time and fix what each
reports. Doing this early keeps the other proposals honest.
