package backup

import (
	"archive/tar"
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/amacneil/dbmate/v2/pkg/dbmate"
	"github.com/jackc/pgx/v5"

	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// ServerAppName is the application_name the serving api puts on every
// connection. A restore refuses to run while a backend with this name is
// connected (API§2.11).
const ServerAppName = "thicket-api-server"

// cliAppName is the application_name of the restore's own connections, so
// the refusal above does not catch the restore itself.
const cliAppName = "thicket-api-restore"

// The journal file lives at <DataDir>/restore-state.json (API§2.11). Its
// states: "running" while a restore is in progress, "committed" after step
// 8, "failed" after an undone restore or a crash recovery.
const (
	journalFileName  = "restore-state.json"
	journalRunning   = "running"
	journalCommitted = "committed"
	journalFailed    = "failed"
)

// ErrRollbackFailed is returned when a restore failed and its rollback also
// failed: the restored database may be live, or the old data blocked aside,
// and the journal stays running with all its fields so startup can retry
// (R8-F06). Callers that must not keep serving on broken state exit with it.
var ErrRollbackFailed = errors.New("restore failed and rollback also failed")

// rollbackTimeout bounds an Undo running on its own context, detached from
// the restore's (R8-F06).
const rollbackTimeout = 5 * time.Minute

// undoDetached runs Undo on a context that ignores the caller's cancellation
// or expiry, with its own timeout (R8-F06).
func undoDetached(ctx context.Context, maintURL *url.URL, dataDir string, j *journal) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rollbackTimeout)
	defer cancel()
	return Undo(ctx, maintURL, dataDir, j)
}

// takeRestoreLock connects to the postgres database and takes the advisory
// lock that serializes restores; recovery must happen under it too (R8-F09).
// The caller must release it with releaseRestoreLock. Advisory locks are
// per-database, so the connection targets postgres, not the live database.
func takeRestoreLock(ctx context.Context, maintURL *url.URL) (*db.Queries, *pgx.Conn, error) {
	conn, err := connectNamed(ctx, maintURL.String())
	if err != nil {
		return nil, nil, err
	}
	q := db.New(conn)
	ok, err := q.TryAcquireRestoreLock(ctx)
	if ok {
		return q, conn, nil
	}
	cctx, ccancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer ccancel()
	_ = conn.Close(cctx) // closing also releases the lock if it was taken
	if err != nil {
		return nil, nil, fmt.Errorf("restore: take advisory lock: %w", err)
	}
	return nil, nil, errors.New("restore: a restore is already running")
}

// releaseRestoreLock gives the advisory lock back and closes its connection;
// closing releases it even if the unlock query fails. It detaches from ctx,
// since release runs after the restore's own may be dead (R8-F06).
func releaseRestoreLock(ctx context.Context, q *db.Queries, conn *pgx.Conn) {
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	_ = q.ReleaseRestoreLock(rctx)
	_ = conn.Close(rctx)
}

// requeueJobKinds are the job kinds step 5 sets back to QUEUED instead of
// FAILED; they are safe to run again against the restored database
// (API§2.11).
var requeueJobKinds = []ref.JobKind{
	ref.JobKindRenameLinks, ref.JobKindCollectionRetype, ref.JobKindCollectionOptionRename,
	ref.JobKindBackfill, ref.JobKindSearchIndex, ref.JobKindTagChange,
}

// jobKeyStrings renders the kinds as text[] parameters for sqlc (R8-F23).
func jobKeyStrings(keys []ref.JobKind) []string {
	out := make([]string, len(keys))
	for i, k := range keys {
		out[i] = string(k)
	}
	return out
}

// journal is the on-disk record of a restore. The swap fields let a later
// run or a startup recovery undo a partially finished restore: OldDB is set
// once the live database has been renamed aside, DBSwapped once the new
// database has taken its name; FilesSwapping is set before the attachment
// folders are renamed, HadFiles records whether a live folder existed. Undo
// decides from what actually exists in pg_database and on disk (R8-F05, R8-F03).
type journal struct {
	State         string     `json:"state"`
	BackupName    string     `json:"backupName"`
	StartedAt     time.Time  `json:"startedAt"`
	FinishedAt    *time.Time `json:"finishedAt,omitempty"`
	Error         string     `json:"error,omitempty"`
	LiveDB        string     `json:"liveDb,omitempty"`
	NewDB         string     `json:"newDb,omitempty"`
	OldDB         string     `json:"oldDb,omitempty"`
	DBSwapped     bool       `json:"dbSwapped,omitempty"`
	FilesSwapping bool       `json:"filesSwapping,omitempty"`
	HadFiles      bool       `json:"hadFiles,omitempty"`
}

// RestoreParams are the inputs of one restore.
type RestoreParams struct {
	ArchivePath string // path to the .zip archive
	AppVersion  string // version of this running binary, stamped on the pre-restore backup
	DatabaseURL string // the live database URL
	DataDir     string // the data directory holding files/ and backups/
	Migrations  fs.FS  // embedded migrations, to migrate the new database
	// OnStep is called after each numbered step and may fail the restore;
	// the tests use it to check that every failure point rolls back.
	OnStep func(step string) error
	Now    time.Time
}

// Restore replaces the whole installation from an archive: steps 1 and
// 3-8 of API§2.11 (step 2, maintenance mode, belongs to the HTTP endpoint).
// It refuses a server connection, an invalid archive or one whose
// schemaVersion is newer than this binary, takes a PRE_RESTORE backup
// unless the database is empty, restores into a second database, migrates
// it, then swaps database and attachment folder over the live ones. A
// failure before the commit undoes the swaps and leaves the old data.
func Restore(ctx context.Context, p RestoreParams) error {
	if p.Now.IsZero() {
		p.Now = time.Now().UTC()
	}
	name := filepath.Base(p.ArchivePath)
	if _, _, ok := ParseName(name); !ok {
		return fmt.Errorf("restore: %q is not a backup archive name", name)
	}
	manifest, err := Validate(p.ArchivePath)
	if err != nil {
		return fmt.Errorf("restore: %w", err)
	}

	u, err := url.Parse(p.DatabaseURL)
	if err != nil {
		return fmt.Errorf("restore: parse database URL: %w", err)
	}
	liveDB := strings.TrimPrefix(u.Path, "/")
	newDB := liveDB + "_restore"
	oldDB := liveDB + "_old"
	maintURL := withDatabase(u, "postgres")
	newURL := withDatabase(u, newDB)

	// Hold the advisory lock for the whole restore (R8-F09): no other CLI or
	// server may run a recovery beside it. It is taken on the postgres
	// database before anything connects to the live one (R8-F04).
	lockQ, lockConn, err := takeRestoreLock(ctx, maintURL)
	if err != nil {
		return err
	}
	defer releaseRestoreLock(ctx, lockQ, lockConn)

	// Step 1 (cont.): the role must be able to create databases, and no
	// other restore may be running. The running-server refusal is the CLI's
	// (RefuseServer): the endpoint restores from inside the server, whose
	// own connection must not count.
	admin, err := connectNamed(ctx, p.DatabaseURL)
	if err != nil {
		return err
	}
	defer func() { _ = admin.Close(ctx) }()
	if err := checkCreateDB(ctx, admin); err != nil {
		return err
	}
	latest, err := LatestEmbeddedSchemaVersion(p.Migrations)
	if err != nil {
		return err
	}
	if manifest.SchemaVersion > latest {
		return fmt.Errorf("restore: backup schema %s is newer than this build (newest %s); upgrade first", manifest.SchemaVersion, latest)
	}
	prevJournal, err := readJournal(p.DataDir)
	if err != nil {
		return err
	}
	if prevJournal != nil && prevJournal.State == journalRunning {
		return fmt.Errorf("restore: a restore is already running (started %s)", prevJournal.StartedAt.Format(time.RFC3339))
	}

	// Undo decides by inspecting pg_database, so no leftover old database may
	// survive into this journal (R8-F05). Only a committed restore can leave
	// one behind; drop it. Any other leftover means recovery never finished,
	// so refuse and name the database (this also closes R8-F25).
	if leftover, err := databaseExists(ctx, admin, oldDB); err != nil {
		return fmt.Errorf("restore: check for %s: %w", oldDB, err)
	} else if leftover {
		if prevJournal != nil && prevJournal.State == journalCommitted {
			if err := dropDatabase(ctx, maintURL, oldDB); err != nil {
				return fmt.Errorf("restore: drop leftover %s from the committed restore: %w", oldDB, err)
			}
		} else {
			return fmt.Errorf("restore: database %q is left over from an earlier restore and recovery never finished; refusing to start", oldDB)
		}
	}
	if err := p.step("validate"); err != nil {
		return err
	}

	// Step 3: a PRE_RESTORE backup, unless the database is empty. It is
	// the way back from a restore that drops the old data (ADR-0015).
	empty, err := databaseEmpty(ctx, admin)
	if err != nil {
		return err
	}
	preRestoreTaken := false
	if !empty {
		// The safety backup describes the live installation, not the archive:
		// stamp this binary's version and the live database's schema.
		liveSchema, err := LatestSchemaVersionConn(ctx, admin)
		if err != nil {
			return fmt.Errorf("restore: live schema version for the pre-restore backup: %w", err)
		}
		if _, err := Create(ctx, Params{
			DatabaseURL:   p.DatabaseURL,
			DataDir:       p.DataDir,
			Kind:          KindPreRestore,
			AppVersion:    p.AppVersion,
			SchemaVersion: liveSchema,
			Now:           p.Now,
		}); err != nil {
			return fmt.Errorf("restore: pre-restore backup: %w", err)
		}
		preRestoreTaken = true
	}
	if err := p.step("pre_restore"); err != nil {
		return err
	}

	j := journal{State: journalRunning, BackupName: name, StartedAt: p.Now, LiveDB: liveDB, NewDB: newDB}
	if err := writeJournal(p.DataDir, &j); err != nil {
		return err
	}
	// From here on every error undoes the swaps before returning. The undo
	// runs detached from this context, which may already be cancelled or
	// expired (R8-F06).
	fail := func(err error) error {
		if undoErr := undoDetached(ctx, maintURL, p.DataDir, &j); undoErr != nil {
			// The rollback could not finish: keep the journal running with
			// every swap field intact so startup recovery retries it, and
			// report both failures (R8-F06).
			j.Error = fmt.Sprintf("%v (rollback failed: %v)", err, undoErr)
			_ = writeJournal(p.DataDir, &j)
			return fmt.Errorf("%w: %w (rollback error: %w)", ErrRollbackFailed, err, undoErr)
		}
		_ = writeJournal(p.DataDir, &journal{
			State: journalFailed, BackupName: name, StartedAt: j.StartedAt, Error: err.Error(),
		})
		return fmt.Errorf("restore: %w", err)
	}

	// Step 4: restore into the new database, then migrate it.
	if err := dropAndCreate(ctx, maintURL, newDB); err != nil {
		return fail(err)
	}
	if err := restoreDump(ctx, p.ArchivePath, newURL.String()); err != nil {
		return fail(err)
	}
	if err := migrateTo(ctx, newURL.String(), p.Migrations); err != nil {
		return fail(err)
	}
	if err := p.step("restore_db"); err != nil {
		return fail(err)
	}

	// Step 5: sessions of the old installation are meaningless now, and
	// half-finished jobs must not run against restored data.
	newConn, err := connectNamed(ctx, newURL.String())
	if err != nil {
		return fail(err)
	}
	if err := prepareRestoredDB(ctx, newConn); err != nil {
		_ = newConn.Close(ctx)
		return fail(err)
	}
	_ = newConn.Close(ctx)
	if err := p.step("prepare_db"); err != nil {
		return fail(err)
	}

	// Step 6: extract files.tar beside the live attachment folder.
	extractDir := filepath.Join(p.DataDir, "files.restore")
	_ = os.RemoveAll(extractDir)
	if err := extractFiles(ctx, p.ArchivePath, extractDir); err != nil {
		return fail(err)
	}
	if err := p.step("extract_files"); err != nil {
		return fail(err)
	}

	// Step 7: the swaps. Each rename goes into the journal first, so an
	// undo always knows what to put back.
	if err := swapDatabase(ctx, maintURL, liveDB, newDB, oldDB, &j, p.DataDir); err != nil {
		return fail(err)
	}
	if err := p.step("swap_db"); err != nil {
		return fail(err)
	}
	if err := swapFiles(p.DataDir, &j); err != nil {
		return fail(err)
	}
	if err := p.step("swap_files"); err != nil {
		return fail(err)
	}

	// Step 8: commit, then drop the old data (ADR-0015's exception to
	// soft delete; the PRE_RESTORE backup is the way back). If writing the
	// commit fails, revert to running and roll everything back (R8-F08).
	finished := p.Now
	j.State = journalCommitted
	j.FinishedAt = &finished
	if err := writeJournal(p.DataDir, &j); err != nil {
		j.State = journalRunning
		j.FinishedAt = nil
		return fail(err)
	}
	if err := dropDatabase(ctx, maintURL, oldDB); err != nil {
		// The restore is committed; a leftover old database is clutter,
		// not an error, but say so.
		fmt.Fprintf(os.Stderr, "restore: committed, but could not drop %s: %v\n", oldDB, err)
	}
	if err := os.RemoveAll(filepath.Join(p.DataDir, "files.old")); err != nil {
		fmt.Fprintf(os.Stderr, "restore: committed, but could not remove files.old: %v\n", err)
	}
	if preRestoreTaken {
		// Prune only now that the restore is committed, and never remove
		// this restore's own archive.
		if _, err := Prune(Dir(p.DataDir), KindPreRestore, 3, name); err != nil {
			fmt.Fprintf(os.Stderr, "restore: committed, but could not prune pre-restore backups: %v\n", err)
		}
	}
	return p.step("commit")
}

// step calls the optional OnStep hook.
func (p RestoreParams) step(name string) error {
	if p.OnStep == nil {
		return nil
	}
	if err := p.OnStep(name); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// Undo reverses a partially finished restore. For the database it looks at
// what exists in pg_database, not only at the journal's swap flags: if OldDB
// is named and present it holds the original data, so LiveDB (the restored
// copy) is dropped and OldDB renamed back; otherwise LiveDB already holds the
// original and is left alone. NewDB, if present, always goes (R8-F05).
func Undo(ctx context.Context, maintURL *url.URL, dataDir string, j *journal) error {
	files := filepath.Join(dataDir, "files")
	filesOld := filepath.Join(dataDir, "files.old")
	filesRestore := filepath.Join(dataDir, "files.restore")

	if j.OldDB != "" || j.NewDB != "" {
		conn, err := connectNamed(ctx, maintURL.String())
		if err != nil {
			return err
		}
		defer func() { _ = conn.Close(ctx) }()

		var originalUnderOldName bool
		if j.OldDB != "" {
			exists, err := databaseExists(ctx, conn, j.OldDB)
			if err != nil {
				return fmt.Errorf("restore: check for %s: %w", j.OldDB, err)
			}
			originalUnderOldName = exists
		}
		if originalUnderOldName {
			if err := dropDatabaseQ(ctx, conn, j.LiveDB); err != nil {
				return err
			}
			if err := renameDatabaseQ(ctx, conn, j.OldDB, j.LiveDB); err != nil {
				return err
			}
		}
		if j.NewDB != "" {
			if err := dropDatabaseQ(ctx, conn, j.NewDB); err != nil {
				return err
			}
		}
		if _, err := conn.Exec(ctx, `UPDATE pg_database SET datallowconn = true WHERE datname = $1`, j.LiveDB); err != nil {
			return fmt.Errorf("restore: reopen connections on %s: %w", j.LiveDB, err)
		}
	}

	// The files undo looks at which folders exist, not only at the journal:
	// if files.old holds the original attachments it is moved back; if there
	// was never a live folder, files must be emptied. Undo never removes
	// files.old itself (R8-F03).
	if j.FilesSwapping {
		switch {
		case fileExists(filesOld):
			_ = os.RemoveAll(files)
			if err := os.Rename(filesOld, files); err != nil {
				return fmt.Errorf("restore: move attachments back: %w", err)
			}
		case !j.HadFiles:
			_ = os.RemoveAll(files)
			if err := os.MkdirAll(files, 0o750); err != nil {
				return fmt.Errorf("restore: recreate attachment folder: %w", err)
			}
		default:
			// files.old is gone and a live folder existed before the swap,
			// so whatever holds "files" now is already correct.
		}
	}
	if err := os.RemoveAll(filesRestore); err != nil {
		return fmt.Errorf("restore: remove files.restore: %w", err)
	}
	return nil
}

// fileExists reports whether path exists.
func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// databaseExists reports whether a database with that name exists.
func databaseExists(ctx context.Context, conn *pgx.Conn, name string) (bool, error) {
	var exists bool
	if err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)`, name).Scan(&exists); err != nil {
		return false, fmt.Errorf("restore: check for database %s: %w", name, err)
	}
	return exists, nil
}

// HasRunningJournal reports whether dataDir holds an uncommitted restore
// journal. The server checks it before connecting to the live database, which
// may not exist while an undo is needed (R8-F04).
func HasRunningJournal(dataDir string) (bool, error) {
	j, err := readJournal(dataDir)
	if err != nil {
		return false, err
	}
	return j != nil && j.State == journalRunning, nil
}

// RecoverJournal undoes an uncommitted restore journal left by a crash or
// a killed restore. The server calls it at startup, before migrating
// (API§2.11). It holds the advisory lock for the whole recovery, so a second
// CLI or server cannot run one beside it (R8-F09). A committed or missing
// journal needs nothing.
func RecoverJournal(ctx context.Context, maintURL *url.URL, dataDir string) error {
	lockQ, lockConn, err := takeRestoreLock(ctx, maintURL)
	if err != nil {
		return err
	}
	defer releaseRestoreLock(ctx, lockQ, lockConn)
	return recoverJournalLocked(ctx, maintURL, dataDir)
}

// recoverJournalLocked is the recovery body; it assumes takeRestoreLock has
// already been called and must not call it again (R8-F09). Restore may reach
// this point while holding its own lock.
func recoverJournalLocked(ctx context.Context, maintURL *url.URL, dataDir string) error {
	j, err := readJournal(dataDir)
	if err != nil || j == nil || j.State != journalRunning {
		return err
	}
	if err := undoDetached(ctx, maintURL, dataDir, j); err != nil {
		return fmt.Errorf("restore recovery: %w", err)
	}
	finished := time.Now().UTC()
	return writeJournal(dataDir, &journal{
		State: journalFailed, BackupName: j.BackupName, StartedAt: j.StartedAt,
		FinishedAt: &finished, Error: "interrupted; undone at startup",
	})
}

// RefuseServer fails when a connection named ServerAppName is attached to the
// database in databaseURL, so the restore CLI refuses to run beside a server.
// Its own connections carry a different application_name, and the check runs
// against the postgres database: pg_stat_activity is visible from anywhere,
// and this works even while the live database does not exist (R8-F04).
func RefuseServer(ctx context.Context, databaseURL string) error {
	u, err := url.Parse(databaseURL)
	if err != nil {
		return fmt.Errorf("restore: parse database URL: %w", err)
	}
	liveDB := strings.TrimPrefix(u.Path, "/")
	conn, err := connectNamed(ctx, withDatabase(u, "postgres").String())
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(ctx) }()
	return refuseServer(ctx, conn, liveDB)
}

func refuseServer(ctx context.Context, conn *pgx.Conn, liveDB string) error {
	var n int
	err := conn.QueryRow(ctx, `
		SELECT count(*) FROM pg_stat_activity
		WHERE application_name = $1 AND datname = $2 AND pid <> pg_backend_pid()`,
		ServerAppName, liveDB).Scan(&n)
	if err != nil {
		return fmt.Errorf("restore: check for a running server: %w", err)
	}
	if n > 0 {
		return fmt.Errorf("restore: the server is running (%d connections named %s); stop it first", n, ServerAppName)
	}
	return nil
}

func checkCreateDB(ctx context.Context, conn *pgx.Conn) error {
	var ok bool
	err := conn.QueryRow(ctx, `SELECT rolsuper OR rolcreatedb FROM pg_roles WHERE rolname = current_user`).Scan(&ok)
	if err != nil {
		return fmt.Errorf("restore: check role rights: %w", err)
	}
	if !ok {
		return errors.New("restore: the database role needs CREATEDB (or superuser) rights; refusing before anything changes")
	}
	return nil
}

// databaseEmpty reports whether the live database holds no user content:
// the PRE_RESTORE backup is skipped on a fresh install. The query counts soft-
// deleted rows too (backup/query.sql, -- allow-deleted).
func databaseEmpty(ctx context.Context, conn *pgx.Conn) (bool, error) {
	empty, err := db.New(conn).DatabaseIsEmpty(ctx)
	if err != nil {
		return false, fmt.Errorf("restore: check for existing data: %w", err)
	}
	return empty.Bool, nil
}

// prepareRestoredDB runs the SQL of step 5 on the restored database: sessions
// go, half-finished jobs are failed or requeued (backup/query.sql).
func prepareRestoredDB(ctx context.Context, conn *pgx.Conn) error {
	q := db.New(conn)
	if err := q.SoftDeleteAllSessions(ctx); err != nil {
		return fmt.Errorf("restore: soft-delete sessions: %w", err)
	}
	kinds := jobKeyStrings(requeueJobKinds)
	if err := q.FailActiveJobsExceptKinds(ctx, db.FailActiveJobsExceptKindsParams{
		Failed:  ref.JobStatusFailed,
		Queued:  ref.JobStatusQueued,
		Running: ref.JobStatusRunning,
		Kinds:   kinds,
	}); err != nil {
		return fmt.Errorf("restore: fail running jobs: %w", err)
	}
	if err := q.RequeueActiveJobsOfKinds(ctx, db.RequeueActiveJobsOfKindsParams{
		Queued:  ref.JobStatusQueued,
		Running: ref.JobStatusRunning,
		Kinds:   kinds,
	}); err != nil {
		return fmt.Errorf("restore: requeue safe jobs: %w", err)
	}
	return nil
}

// swapDatabase parks the live database under oldDB and moves the restored
// one into its place. No client may be connected in between, so connections
// are stopped and terminated first.
func swapDatabase(ctx context.Context, maintURL *url.URL, liveDB, newDB, oldDB string, j *journal, dataDir string) error {
	conn, err := connectNamed(ctx, withDatabase(maintURL, "postgres").String())
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(ctx) }()
	// Stop new connections to the live database.
	if _, err := conn.Exec(ctx, `UPDATE pg_database SET datallowconn = false WHERE datname = $1`, liveDB); err != nil {
		return fmt.Errorf("restore: block connections: %w", err)
	}
	if _, err := conn.Exec(ctx, `
		SELECT pg_terminate_backend(pid) FROM pg_stat_activity
		WHERE datname = $1 AND pid <> pg_backend_pid()`, liveDB); err != nil {
		return fmt.Errorf("restore: terminate connections: %w", err)
	}
	// The journal names OldDB before the first rename, so a crash in between
	// is still undoable (R8-F04).
	j.OldDB = oldDB
	if err := writeJournal(dataDir, j); err != nil {
		return err
	}
	if err := renameDatabaseQ(ctx, conn, liveDB, oldDB); err != nil {
		_, _ = conn.Exec(ctx, `UPDATE pg_database SET datallowconn = true WHERE datname = $1`, liveDB)
		return err
	}
	if err := renameDatabaseQ(ctx, conn, newDB, liveDB); err != nil {
		return err
	}
	j.DBSwapped = true
	if err := writeJournal(dataDir, j); err != nil {
		return err
	}
	if _, err := conn.Exec(ctx, `UPDATE pg_database SET datallowconn = true WHERE datname = $1`, liveDB); err != nil {
		return fmt.Errorf("restore: reopen connections: %w", err)
	}
	return nil
}

// swapFiles moves the extracted folder over the live attachment folder. The
// journal records the intent before either rename, so Undo knows whether a
// live folder existed and can decide from what is on disk (R8-F03).
func swapFiles(dataDir string, j *journal) error {
	files := filepath.Join(dataDir, "files")
	filesOld := filepath.Join(dataDir, "files.old")
	filesRestore := filepath.Join(dataDir, "files.restore")
	// A crashed restore may have left an old folder behind; Undo never removes it.
	if err := os.RemoveAll(filesOld); err != nil {
		return fmt.Errorf("restore: remove files.old: %w", err)
	}
	hadFiles := fileExists(files)
	j.FilesSwapping = true
	j.HadFiles = hadFiles
	if err := writeJournal(dataDir, j); err != nil {
		return err
	}
	if hadFiles {
		if err := os.Rename(files, filesOld); err != nil {
			return fmt.Errorf("restore: move files aside: %w", err)
		}
	}
	if err := os.Rename(filesRestore, files); err != nil {
		return fmt.Errorf("restore: move new files in: %w", err)
	}
	return nil
}

// dropAndCreate removes a leftover database of the same name and creates
// an empty one.
func dropAndCreate(ctx context.Context, maintURL *url.URL, name string) error {
	conn, err := connectNamed(ctx, maintURL.String())
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(ctx) }()
	if err := dropDatabaseQ(ctx, conn, name); err != nil {
		return err
	}
	if _, err := conn.Exec(ctx, `CREATE DATABASE "`+name+`"`); err != nil {
		return fmt.Errorf("restore: create database: %w", err)
	}
	return nil
}

func dropDatabase(ctx context.Context, maintURL *url.URL, name string) error {
	conn, err := connectNamed(ctx, maintURL.String())
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(ctx) }()
	return dropDatabaseQ(ctx, conn, name)
}

func dropDatabaseQ(ctx context.Context, conn *pgx.Conn, name string) error {
	_, err := conn.Exec(ctx, `DROP DATABASE IF EXISTS "`+name+`"`)
	if err != nil {
		return fmt.Errorf("restore: drop database %s: %w", name, err)
	}
	return nil
}

func renameDatabaseQ(ctx context.Context, conn *pgx.Conn, from, to string) error {
	if _, err := conn.Exec(ctx, `ALTER DATABASE "`+from+`" RENAME TO "`+to+`"`); err != nil {
		return fmt.Errorf("restore: rename database %s to %s: %w", from, to, err)
	}
	return nil
}

// restoreDump extracts database.dump from the archive and runs pg_restore
// into the new database. The password goes in PGPASSWORD, never as an
// argument (API§2.11).
func restoreDump(ctx context.Context, archivePath, newURL string) error {
	dumpPath, err := extractEntry(archivePath, "database.dump")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(dumpPath) }()
	if _, err := exec.LookPath("pg_restore"); err != nil {
		return fmt.Errorf("restore: pg_restore not found on PATH: %w", err)
	}
	env, cleanURL, err := pgEnv(newURL)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "pg_restore", "--no-owner", "--exit-on-error", "--dbname="+cleanURL, dumpPath)
	cmd.Env = env
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("restore: pg_restore: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// migrateTo applies the embedded migrations to one database with dbmate,
// under the same advisory lock as the server (ADR-0007).
func migrateTo(_ context.Context, databaseURL string, migrationsFS fs.FS) error {
	u, err := url.Parse(databaseURL)
	if err != nil {
		return fmt.Errorf("restore: parse database URL: %w", err)
	}
	m := dbmate.New(u)
	m.FS = migrationsFS
	m.MigrationsDir = []string{"migrations"}
	m.UseMigrationLock = true
	m.MigrationLockTimeout = 60 * time.Second
	m.WaitBefore = true
	m.WaitTimeout = 60 * time.Second
	m.AutoDumpSchema = false
	if err := m.Migrate(); err != nil {
		return fmt.Errorf("restore: migrate restored database: %w", err)
	}
	return nil
}

// extractFiles unpacks the files.tar entry of an archive into dest.
func extractFiles(ctx context.Context, archivePath, dest string) error {
	if err := os.MkdirAll(dest, 0o750); err != nil {
		return fmt.Errorf("restore: create %s: %w", dest, err)
	}
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("restore: %w: %w", ErrInvalidArchive, err)
	}
	defer func() { _ = zr.Close() }()
	f := zipFile(&zr.Reader, "files.tar")
	if f == nil {
		return fmt.Errorf("restore: %w: no files.tar", ErrInvalidArchive)
	}
	rc, err := f.Open()
	if err != nil {
		return fmt.Errorf("restore: %w: files.tar: %w", ErrInvalidArchive, err)
	}
	defer func() { _ = rc.Close() }()
	tr := tar.NewReader(rc)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("restore: read files.tar: %w", err)
		}
		target := filepath.Join(dest, filepath.FromSlash(hdr.Name))
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o750); err != nil {
				return fmt.Errorf("restore: mkdir %s: %w", hdr.Name, err)
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
				return err
			}
			dst, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, os.FileMode(hdr.Mode)&0o777|0o600)
			if err != nil {
				return fmt.Errorf("restore: create %s: %w", hdr.Name, err)
			}
			if _, err := io.Copy(dst, tr); err != nil {
				_ = dst.Close()
				return fmt.Errorf("restore: write %s: %w", hdr.Name, err)
			}
			if err := dst.Close(); err != nil {
				return fmt.Errorf("restore: close %s: %w", hdr.Name, err)
			}
		default:
			// Validate already rejected these; never follow one anyway.
			continue
		}
	}
}

// extractEntry writes one archive entry to a temporary file and returns its
// path.
func extractEntry(archivePath, entry string) (string, error) {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return "", fmt.Errorf("restore: %w: %w", ErrInvalidArchive, err)
	}
	defer func() { _ = zr.Close() }()
	f := zipFile(&zr.Reader, entry)
	if f == nil {
		return "", fmt.Errorf("restore: %w: no %s", ErrInvalidArchive, entry)
	}
	rc, err := f.Open()
	if err != nil {
		return "", fmt.Errorf("restore: %w: %s: %w", ErrInvalidArchive, entry, err)
	}
	defer func() { _ = rc.Close() }()
	tmp, err := os.CreateTemp("", "thicket-restore-*")
	if err != nil {
		return "", fmt.Errorf("restore: temp file: %w", err)
	}
	if _, err := io.Copy(tmp, rc); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return "", fmt.Errorf("restore: extract %s: %w", entry, err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmp.Name())
		return "", err
	}
	return tmp.Name(), nil
}

// readJournal reads the restore journal; a missing file is a nil journal
// without an error.
func readJournal(dataDir string) (*journal, error) {
	data, err := os.ReadFile(filepath.Join(dataDir, journalFileName))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("restore: read journal: %w", err)
	}
	var j journal
	if err := json.Unmarshal(data, &j); err != nil {
		return nil, fmt.Errorf("restore: parse journal: %w", err)
	}
	return &j, nil
}

// writeJournal writes the journal atomically: temp file, then rename.
func writeJournal(dataDir string, j *journal) error {
	data, err := json.Marshal(j)
	if err != nil {
		return fmt.Errorf("restore: encode journal: %w", err)
	}
	tmp := filepath.Join(dataDir, journalFileName+".tmp")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("restore: write journal: %w", err)
	}
	if err := os.Rename(tmp, filepath.Join(dataDir, journalFileName)); err != nil {
		return fmt.Errorf("restore: commit journal: %w", err)
	}
	return nil
}

// LatestEmbeddedSchemaVersion returns the newest migration version the
// binary carries, as the timestamp prefix of its file names.
func LatestEmbeddedSchemaVersion(migrationsFS fs.FS) (string, error) {
	entries, err := fs.ReadDir(migrationsFS, "migrations")
	if err != nil {
		return "", fmt.Errorf("backup: read migrations: %w", err)
	}
	newest := ""
	for _, e := range entries {
		stem := e.Name()
		if idx := strings.Index(stem, "_"); idx > 0 {
			stem = stem[:idx]
		}
		if _, err := strconv.ParseInt(stem, 10, 64); err != nil {
			continue
		}
		if stem > newest {
			newest = stem
		}
	}
	if newest == "" {
		return "", errors.New("backup: no migrations found")
	}
	return newest, nil
}

// connectNamed opens a connection with the restore's application_name.
func connectNamed(ctx context.Context, databaseURL string) (*pgx.Conn, error) {
	cfg, err := pgx.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("restore: parse database URL: %w", err)
	}
	if cfg.RuntimeParams == nil {
		cfg.RuntimeParams = map[string]string{}
	}
	cfg.RuntimeParams["application_name"] = cliAppName
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("restore: connect: %w", err)
	}
	return conn, nil
}

// pgEnv returns the environment for pg_dump/pg_restore with the URL's
// password moved into PGPASSWORD, and the URL itself with the password
// stripped, so the credential never appears as an argument.
func pgEnv(databaseURL string) (env []string, cleanURL string, err error) {
	u, err := url.Parse(databaseURL)
	if err != nil {
		return nil, "", fmt.Errorf("backup: parse database URL: %w", err)
	}
	env = os.Environ()
	if pw, ok := u.User.Password(); ok {
		env = append(env, "PGPASSWORD="+pw)
		u.User = url.User(u.User.Username())
	}
	return env, u.String(), nil
}

// withDatabase returns the URL pointed at another database on the same
// server.
func withDatabase(u *url.URL, database string) *url.URL {
	v := *u
	v.Path = "/" + database
	return &v
}
