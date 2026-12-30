package backup

// Maintenance mode and the restore endpoint (M7-T01e, API§2.11). The Gate
// is the single "a restore is running" flag: the router's middleware reads
// it to answer 503 MAINTENANCE, the restore endpoint sets it before it
// swaps anything, and GET /maintenance reports it. While maintenance is on
// the scheduler and the job worker are stopped and a committed restore
// exits the process, so the container restarts on the restored data.

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/openapi"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// Gate is the maintenance-mode flag, safe for concurrent use.
type Gate struct {
	active atomic.Bool
}

// Active reports whether a restore is running.
func (g *Gate) Active() bool { return g != nil && g.active.Load() }

// Enter switches maintenance mode on.
func (g *Gate) Enter() { g.active.Store(true) }

// Exit switches maintenance mode off.
func (g *Gate) Exit() { g.active.Store(false) }

// RestoreHandlers implements the restore endpoint and GET /maintenance.
type RestoreHandlers struct {
	DataDir     string
	DatabaseURL string
	// AppVersion is this running binary's version, stamped on the pre-restore
	// safety backup (R8-F07).
	AppVersion string
	// Migrations are the embedded migrations the restore migrates the new
	// database with.
	Migrations fs.FS
	// Pool answers "is a backup running" for the 409 check.
	Pool *pgxpool.Pool
	Gate *Gate
	// Stop stops the scheduler and the job worker (API§2.11 step 2);
	// Restart brings them back after a failed restore.
	Stop    func()
	Restart func()
	// Exit ends the process after a committed restore (step 8: exit with
	// status 0 so the container restarts). Nil means os.Exit.
	Exit func(code int)
	// running guards against two restores at once within this process.
	running atomic.Bool
}

// NewRestoreHandlers wires the restore endpoint and GET /maintenance.
func NewRestoreHandlers(dataDir, databaseURL, appVersion string, migrations fs.FS, pool *pgxpool.Pool, gate *Gate, stop, restart func()) *RestoreHandlers {
	return &RestoreHandlers{
		DataDir:     dataDir,
		DatabaseURL: databaseURL,
		AppVersion:  appVersion,
		Migrations:  migrations,
		Pool:        pool,
		Gate:        gate,
		Stop:        stop,
		Restart:     restart,
	}
}

// PostBackupRestore POST /backups/{name}/restore: validate the archive and
// the current state, answer 202, and run the restore in the background. The
// body must confirm with the string RESTORE (API§2.11).
func (h *RestoreHandlers) PostBackupRestore(ctx context.Context, request openapi.PostBackupRestoreRequestObject) (openapi.PostBackupRestoreResponseObject, error) {
	if _, err := auth.Admin(ctx); err != nil {
		return nil, err
	}
	if request.Body == nil || request.Body.Confirm != "RESTORE" {
		return nil, httpx.ValidationError(map[string]string{"confirm": `must be "RESTORE"`})
	}
	path, ok := resolveBackup(Dir(h.DataDir), request.Name)
	if !ok {
		return nil, httpx.ErrNotFound
	}
	// The archive checks of step 1 run before the 202, so an invalid or
	// too-new archive is a 400 the caller sees (API§2.11).
	manifest, err := Validate(path)
	if err != nil {
		return nil, httpx.ValidationError(map[string]string{"name": "not a valid Thicket backup archive"})
	}
	latest, err := LatestEmbeddedSchemaVersion(h.Migrations)
	if err != nil {
		return nil, err
	}
	if manifest.SchemaVersion > latest {
		return nil, httpx.ValidationError(map[string]string{"name": "the backup is newer than this build; upgrade first"})
	}
	if h.busy(ctx) {
		return nil, httpx.Conflict("A backup or restore is already running.")
	}
	if !h.running.CompareAndSwap(false, true) {
		return nil, httpx.Conflict("A restore is already running.")
	}
	// Maintenance mode applies the moment 202 is answered, not when the
	// goroutine reaches it (R8-F14).
	h.Gate.Enter()
	go h.run(ctx, path)
	return openapi.PostBackupRestore202Response{}, nil
}

// GetMaintenance GET /maintenance: the maintenance flag, for anyone (the
// endpoint stays reachable during a restore; API§2.11 step 2).
func (h *RestoreHandlers) GetMaintenance(_ context.Context, _ openapi.GetMaintenanceRequestObject) (openapi.GetMaintenanceResponseObject, error) {
	return openapi.GetMaintenance200JSONResponse{Active: h.Gate.Active()}, nil
}

// busy reports whether a backup or a restore is already running: a BACKUP
// job queued or running, a restore journal in the running state (one this
// process or the restore CLI wrote), or this process's own restore flag
// (API§2.11: 409 in either case).
func (h *RestoreHandlers) busy(ctx context.Context) bool {
	if h.Gate.Active() || h.running.Load() {
		return true
	}
	if j, err := readJournal(h.DataDir); err == nil && j != nil && j.State == journalRunning {
		return true
	}
	return h.backupRunning(ctx)
}

// backupRunning reports whether a BACKUP job is queued or running (the query
// lives in backup/query.sql, R8-F23).
func (h *RestoreHandlers) backupRunning(ctx context.Context) bool {
	if h.Pool == nil {
		return false
	}
	n, err := db.New(h.Pool).CountActiveBackupJobs(ctx, db.CountActiveBackupJobsParams{
		Kind:    ref.JobKindBackup,
		Queued:  ref.JobStatusQueued,
		Running: ref.JobStatusRunning,
	})
	if err != nil {
		// The check is advisory; a broken query must not block a restore.
		slog.Warn("backup: check for a running backup", "error", err)
		return false
	}
	return n > 0
}

// run performs the restore after the 202 (maintenance was entered by the
// handler, R8-F14): stop the scheduler and worker, swap everything over. A
// committed restore exits with status 0 (step 8); a failure leaves the old
// data, restarts the workers and exits maintenance. A failed rollback exits
// with status 1: the journal is still running, so startup recovery retries it.
func (h *RestoreHandlers) run(ctx context.Context, archivePath string) {
	defer h.running.Store(false)
	if h.Stop != nil {
		h.Stop()
	}
	// The restore outlives the request that started it: detach cancellation
	// but keep the request's values. A restore runs long enough that no
	// practical timeout should kill it (the spec sets none).
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 24*time.Hour)
	defer cancel()
	if err := Restore(ctx, RestoreParams{
		ArchivePath: archivePath,
		AppVersion:  h.AppVersion,
		DatabaseURL: h.DatabaseURL,
		DataDir:     h.DataDir,
		Migrations:  h.Migrations,
	}); err != nil {
		slog.Error("restore failed", "backup", archivePath, "error", err)
		if errors.Is(err, ErrRollbackFailed) {
			exit := h.Exit
			if exit == nil {
				exit = os.Exit
			}
			exit(1)
		}
		if h.Restart != nil {
			h.Restart()
		}
		h.Gate.Exit()
		return
	}
	exit := h.Exit
	if exit == nil {
		exit = os.Exit
	}
	exit(0)
}
