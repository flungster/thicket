# R8 handoff — fixing the pre-release review findings

- Code as of: `4c9162b` (`v1.0.0-rc.1`). Findings and verdict: [R8.md](R8.md).
- Written by: the reviewer (anthropic/claude-sonnet-5-6), 2026-12-29.
- Open: R8-F01 to F06 (BLOCKER), R8-F07 to F24 (SHOULD). The NITs (F25 to F34) are
  optional and not part of this handoff, except F25, which F05 covers.

## Rules for the fixing session

The owner has asked for an unattended run: work through every `open` finding without
stopping to ask or confirm anything. For this run only, that replaces "one task per
session" (AGENTS.md §3.1) and "end the session" (§7). Every other rule stands.

- One finding at a time, one commit per finding. Finish it before starting the next.
- Write a failing test first and see it fail. A documentation or config finding needs
  no test.
- Make the smallest change that fixes it. Do not edit specs, ADRs or committed
  migrations, add no dependencies, and do not skip or weaken a test or lint.
- Queries go in `query.sql` (run `make gen`). The only raw SQL allowed is the database
  administration in `internal/backup` (ADR-0015).
- Run `make check`, set the finding's Status in [R8.md](R8.md) to `fixed`, tick nothing
  in the implementation plan, and commit. Stage files by name; `docs/specs/polish.md`
  is the owner's uncommitted draft.
- Commit trailers (the hook adds `AI-Tool`; add no others):
  ```
  Task: R8-Fxx
  Review: R8-Fxx
  AI-Reviewed-By: anthropic/claude-sonnet-5-6
  ```
- A change over the size guard (AGENTS.md §4) may take several commits with the same
  trailers. Do not stop for it.
- Do not push, tag or release.

### When a finding cannot be fixed

Do not stop and do not ask. Set its Status, commit that note, and take the next one.

- The test passes without a change: `disputed: <why>`.
- It needs a spec change, a new dependency or a destructive migration, or `make check`
  still fails after three distinct attempts: `blocked: <why>`. Undo your own uncommitted
  changes for that finding, and add the question, the options and your recommendation
  to `docs/questions.md`.

The choices already made in this handoff (including F11 and F18) are decided. Follow
them.

## Order

F01, F02, F07, F05, F03, F04, F06, F08, F09, F24, then F10 to F23 in ID order.
F05, F03, F04 and F06 all change `Undo`; do them in that order.

## Restore design (F02 to F09)

Follow this. Do not design a different recovery scheme. Paths are in
`apps/api/internal/backup/`.

**F02.** Give `Prune` a way to keep named files. Move the `pre-restore` prune in
`Restore` to after the commit, and never remove the archive being restored.

**F07.** Add `AppVersion` to `RestoreParams` and pass the running version from
`restore_endpoint.go` and `restoreCmd`. Read the live `schema_migrations` for the
`pre-restore` manifest (`LatestSchemaVersion` takes a pool; add a variant for a
connection).

**F05 — the database undo looks at what exists.** `Undo` asks `pg_database`, and
`DBSwapped` no longer decides anything:

1. If the journal has `OldDB` and that database exists, it holds the original. Drop
   `LiveDB` if it exists, then rename `OldDB` to `LiveDB`.
2. Otherwise `LiveDB` is the original. Do not drop or rename it.
3. In both cases drop `NewDB` if it exists, and allow connections on `LiveDB`.

This is only safe if an `OldDB` can never be left over from an earlier restore. So
before writing a journal that names `OldDB`: if that database exists and the previous
journal is `committed`, drop it; if it exists otherwise, refuse the restore and name
the database in the error. This also closes F25.

**F03 — the file undo looks at what exists.** Add two journal fields, `filesSwapping`
and `hadFiles`. In `swapFiles`: remove any old `files.old`, then write the journal with
`filesSwapping: true` and `hadFiles` set, then rename. In `Undo`, only when
`filesSwapping` is set: if `files.old` exists, remove `files` and rename `files.old` to
`files`; else if `hadFiles` is false, remove `files` and create it empty; else leave
`files` alone. Always remove `files.restore`. `Undo` must never remove `files.old`.
Add a test for each crash point by building the folders and journal by hand.

**F04 — write the journal before the rename, and recover before connecting.**

- In `swapDatabase`, set `j.OldDB` and write the journal before the first rename.
- `serve` calls `database.ConnectAs` on the live database before `RecoverJournal`. If
  the journal state is `running`, recover first: wait for the server with
  `database.Connect` on the `postgres` database URL, close it, then `RecoverJournal`.
  With no running journal, do not touch the `postgres` database.
- `restoreCmd` calls `RefuseServer` on the live database. Connect to `postgres` for
  that check instead (`pg_stat_activity` is visible from any database), and recover
  after it.
- `TestRecoverJournalUndoesUncommittedSwap` may need its setup updated. Its assertions
  must stay as strong.

**F06 — a failed rollback stays retryable.**

- Run `Undo` under `context.WithoutCancel(ctx)` with its own 5 minute timeout.
- If `Undo` still fails, keep the journal `running` with all its fields and put the
  error in `error`. Return an error that wraps an exported `ErrRollbackFailed`.
- In `restore_endpoint.go`, on `ErrRollbackFailed` exit with status 1, so the restart
  runs the recovery. Do not restart the workers or leave maintenance.
- Raise the endpoint's 30 minute limit to 24 hours, as the CLI has.

**F08.** If writing the `committed` journal fails, set the state back to `running` and
go through `fail`.

**F09.** Hold `pg_try_advisory_lock` on a connection to the `postgres` database (locks
are per database) for the whole of `Restore` and of `RecoverJournal`. Put the query in
`query.sql`. If the lock is taken, return "a restore is already running". `Restore` may
call the recovery logic while holding the lock; do not take it twice.

**F24.** Change `thicket_prev` to `thicket_old` in the leftover-database assertion, and
move the cases from "Tests" below into `restore_integration_test.go` if the earlier
fixes have not already done so.

## Other findings

- **F01.** `docs/user/backups.md`: the command is
  `docker compose run --rm thicket-api thicket-api restore /data/backups/<file>`.
  Check it against a built image and say in the report that you did.
- **F10.** Give `BeforeUpgrade` in `migrateOnly` its own context with no 90 s limit.
- **F11.** When a backup is taken, write `<DataDir>/upgrade-state.json` with the app
  version and backup name. If a later start finds that file, for the same app version,
  and the named backup exists, do not take another. Remove the file after a successful
  migration and whenever nothing is pending.
- **F12.** `List` reads only `manifest.json`. `Validate` stays as it is for upload and
  restore.
- **F13.** Instance age is the earliest `users.created_at` (annotate the query
  `-- allow-deleted`). The newest backup is the newest archive from `backup.List`.
- **F14.** Call `Gate.Enter()` in the handler before the 202, and
  `markMaintenance()` (from `api/maintenance.ts`) in the page's `onSuccess`.
- **F15.** Store and compare `data.latest`.
- **F16.** Call the query's `refetch()`.
- **F17.** `ARG COMMIT` and `-X main.commit=${COMMIT}` in `apps/api/Dockerfile`; pass
  `github.sha` in `release.yaml`.
- **F18.** Docs only: say the stack listens on every interface on port 8080, and warn
  not to expose it before setup or without a TLS proxy. Do not change the binding.
- **F19.** Pin `1` in both templates. In the Unraid template, make `DATABASE_URL`
  required and tell the user to put the password into it.
- **F20.** In `README.md`, set `THICKET_VERSION=1.0.0-rc.1` in the quick start. The
  owner changes this and the checkout to `v1.0.0` at the final tag.
- **F21.** `docs/user/upgrading.md`: pin with `THICKET_VERSION` in `.env`; pin the old
  version first, then restore the pre-upgrade backup; say that 0.x has no restore.
- **F22.** Run `pnpm -C apps/web test` repeatedly. Fix the test that leaves work
  running after teardown. If you cannot make it fail in 20 runs, mark it
  `blocked` with what you saw and go on.
- **F23.** Move the `jobs`, `sessions`, `pages` and `spaces` statements to
  `backup/query.sql` with `deleted_at IS NULL` (or a justified `-- allow-deleted`) and
  `ref.*` constants as parameters. A `pgx.Conn` works with the generated code.

## Tests

Save as `apps/api/internal/backup/r8_repro_integration_test.go` and run
`cd apps/api && go test -tags integration -run TestR8 -v ./internal/backup/`. On
`4c9162b` all six fail. Commit each case with its fix, moved into the existing test
files; never commit a failing one.

They cover F02 to F07. They cannot reach the crash window between the first database
rename and its journal write (F04): check that one by reading the code order.

```go
//go:build integration

package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func (e *restoreEnv) r8exec(db, sql string) {
	e.t.Helper()
	c, err := pgx.Connect(e.ctx, e.dbURL(db))
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = c.Close(e.ctx) }()
	if _, err := c.Exec(e.ctx, sql); err != nil {
		e.t.Fatal(err)
	}
}

func (e *restoreEnv) r8params(archive string) RestoreParams {
	return RestoreParams{ArchivePath: archive, DatabaseURL: e.dbURL("thicket"), DataDir: e.DataDir, Migrations: testMigrations()}
}

// r8original fails unless "thicket" is the seeded database and no other
// thicket database is left.
func (e *restoreEnv) r8original() {
	e.t.Helper()
	names := e.scalar("postgres", `SELECT coalesce(string_agg(datname, ',' ORDER BY datname), '') FROM pg_database WHERE datname LIKE 'thicket%'`)
	if names != "thicket" {
		e.t.Fatalf("databases = %q, want only thicket", names)
	}
	if n := e.scalar("thicket", `SELECT count(*) FROM pages WHERE title = 'Original title'`); n != int64(1) {
		e.t.Fatalf("original pages = %v, want 1", n)
	}
}

func (e *restoreEnv) r8files() {
	e.t.Helper()
	if _, err := os.Stat(filepath.Join(e.DataDir, "files", "picture.png")); err != nil {
		e.t.Errorf("live attachment is gone: %v", err)
	}
}

func (e *restoreEnv) r8recover(j journal) {
	e.t.Helper()
	if err := writeJournal(e.DataDir, &j); err != nil {
		e.t.Fatal(err)
	}
	if err := RecoverJournal(e.ctx, withDatabase(mustURL(e.dbURL("thicket")), "postgres"), e.DataDir); err != nil {
		e.t.Fatalf("RecoverJournal: %v", err)
	}
}

func TestR8F02PruneKeepsTheArchiveBeingRestored(t *testing.T) {
	e := newRestoreEnv(t)
	var oldest string
	for i := range 3 {
		info, err := Create(e.ctx, Params{DatabaseURL: e.dbURL("thicket"), DataDir: e.DataDir, Kind: KindPreRestore,
			AppVersion: "v", SchemaVersion: "20261229155227", Now: time.Date(2026, 1, 1+i, 0, 0, 0, 0, time.UTC)})
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			oldest = filepath.Join(Dir(e.DataDir), info.Name)
		}
	}
	if err := Restore(e.ctx, e.r8params(oldest)); err != nil {
		t.Errorf("Restore: %v", err)
	}
	if _, err := os.Stat(oldest); err != nil {
		t.Errorf("the restored archive was deleted: %v", err)
	}
}

func TestR8F03FailedFileSwapKeepsAttachments(t *testing.T) {
	e := newRestoreEnv(t)
	p := e.r8params(e.makeBackup())
	p.OnStep = func(s string) error {
		if s == "swap_db" { // makes the second rename of swapFiles fail
			return os.RemoveAll(filepath.Join(e.DataDir, "files.restore"))
		}
		return nil
	}
	if err := Restore(e.ctx, p); err == nil {
		t.Fatal("Restore succeeded, want an error")
	}
	e.r8files()
}

func TestR8F04CrashAfterSecondRename(t *testing.T) {
	e := newRestoreEnv(t)
	e.r8exec("postgres", `ALTER DATABASE thicket RENAME TO thicket_old`)
	e.r8exec("postgres", `CREATE DATABASE thicket`) // stands for the restored one
	e.r8recover(journal{State: journalRunning, LiveDB: "thicket", NewDB: "thicket_restore", OldDB: "thicket_old"})
	e.r8original()
}

func TestR8F05ReplayedRecoveryKeepsTheDatabase(t *testing.T) {
	e := newRestoreEnv(t)
	// The database is already back under its own name; the journal is stale.
	e.r8recover(journal{State: journalRunning, LiveDB: "thicket", NewDB: "thicket_restore", OldDB: "thicket_old", DBSwapped: true})
	e.r8original()
}

func TestR8F06ExpiredContextStillRollsBack(t *testing.T) {
	e := newRestoreEnv(t)
	p := e.r8params(e.makeBackup())
	ctx, cancel := context.WithCancel(e.ctx)
	p.OnStep = func(s string) error {
		if s == "swap_db" {
			cancel()
			return errors.New("timeout")
		}
		return nil
	}
	if err := Restore(ctx, p); err == nil {
		t.Fatal("Restore succeeded, want an error")
	}
	e.r8original()
	e.r8files()
}

func TestR8F07PreRestoreManifestDescribesTheLiveData(t *testing.T) {
	e := newRestoreEnv(t)
	archive := rewriteManifest(t, e.makeBackup(), func(m *Manifest) { m.SchemaVersion = "20200101000000" })
	want := e.scalar("thicket", `SELECT max(version) FROM schema_migrations`)
	if err := Restore(e.ctx, e.r8params(archive)); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	items, err := List(Dir(e.DataDir))
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.Kind != KindPreRestore {
			continue
		}
		m, err := Validate(filepath.Join(Dir(e.DataDir), it.Name))
		if err != nil {
			t.Fatal(err)
		}
		if m.SchemaVersion != want {
			t.Errorf("pre-restore schemaVersion = %s, want %v", m.SchemaVersion, want)
		}
		return
	}
	t.Fatal("no pre-restore backup")
}
```

## Prompt for the fixing session

The same prompt resumes a run that was cut off, because progress is kept in R8.md.

```
Fix all open findings from the R8 review in this repo. Work unattended: do not
stop to ask me anything or to have me confirm anything. I authorise many tasks
in this one session, and committing each fix to main.

Read AGENTS.md, then docs/reviews/R8-handoff.md, then docs/reviews/R8.md.

Then repeat until no finding in the handoff's "Order" list is still `open`:
  1. Re-read the handoff's rules and the next open finding's row and notes.
  2. For F02 to F09 and F24, also read API §2.11 "Restore" in docs/specs/api.md
     and docs/adr/0015-backup-and-restore.md, and follow the handoff's
     "Restore design" exactly.
  3. Failing test first, smallest change, `make check` green.
  4. Set its Status in R8.md and commit that one finding.
  5. Go straight on to the next one.

If a finding cannot be fixed, follow "When a finding cannot be fixed" in the
handoff and continue. A summary, a plan or a progress report is not a reason to
stop: keep going while any finding is `open`.

Run `git status` first. If an earlier run left uncommitted changes for a
finding, review them and finish that finding before starting another. Leave
docs/specs/polish.md alone.

Do not push, tag or release.

When nothing is left open, report: each finding's final status and commit, the
last `make check` result, every `blocked` or `disputed` finding with its reason,
and anything you noticed outside the findings.
```
