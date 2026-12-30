// Package system serves the admin system endpoints (specs/api.md §2.11,
// M7-T02a): the instance status with its health checks, the read-only job
// listing and the buffered log lines. Everything here is admin-only; the
// handler answers 403 for any other signed-in role.
package system

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/backup"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/logx"
	"github.com/flungster/thicket/apps/api/internal/openapi"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/setting"
	"github.com/flungster/thicket/apps/api/internal/updates"
)

// Health check names and thresholds from specs/api.md §2.11.
const (
	CheckDatabase        = "database"
	CheckMigrations      = "migrations"
	CheckDataDirWritable = "dataDirWritable"
	CheckFreeSpace       = "freeSpace"
	CheckBackup          = "backup"
	CheckExportSidecar   = "exportSidecar"

	// minFreeBytes: freeSpace fails at 1 GB or less.
	minFreeBytes = int64(1) << 30
	// backupStaleAfter and instanceAgeGrace drive the backup check: it fails
	// when backups are enabled, the instance (from its first user) is older
	// than 48 h and no archive in the backups folder is younger than 48 h.
	backupStaleAfter = 48 * time.Hour
	instanceAgeGrace = 48 * time.Hour
)

// Sidecar reports the export sidecar's state for the exportSidecar health
// check (API§2.11: always ok; the message says running or not running).
type Sidecar interface {
	PDFConfigured() bool
	PDFHealthy(ctx context.Context) bool
}

// Handlers implements the OpenAPI strict-server methods for /system.
type Handlers struct {
	Pool      *pgxpool.Pool
	DataDir   string
	Settings  *setting.Service
	LogRing   *logx.RingHandler
	Sidecar   Sidecar // optional; nil reports "not running"
	Version   string
	Commit    string
	StartedAt time.Time
	// MigrationsPending reports how many embedded migrations are not yet
	// applied (database.DB.MigrationsPending); the migrations health check.
	MigrationsPending func() (int, error)
	// Updates runs the daily GitHub releases check behind GET
	// /system/update (API§2.11); nil answers current only.
	Updates *updates.Checker
}

// NewHandlers builds the system handlers.
func NewHandlers(pool *pgxpool.Pool, dataDir string, settings *setting.Service, ring *logx.RingHandler, sidecar Sidecar, version, commit string, startedAt time.Time, migrationsPending func() (int, error)) *Handlers {
	return &Handlers{
		Pool:              pool,
		DataDir:           dataDir,
		Settings:          settings,
		LogRing:           ring,
		Sidecar:           sidecar,
		Version:           version,
		Commit:            commit,
		StartedAt:         startedAt,
		MigrationsPending: migrationsPending,
	}
}

// GetSystemStatus GET /system/status: the running version, database facts,
// uptime and the six health checks (API§2.11).
func (h *Handlers) GetSystemStatus(ctx context.Context, _ openapi.GetSystemStatusRequestObject) (openapi.GetSystemStatusResponseObject, error) {
	if _, err := auth.Admin(ctx); err != nil {
		return nil, err
	}
	q := db.New(h.Pool)

	resp := openapi.GetSystemStatus200JSONResponse{
		Version:       h.Version,
		Commit:        h.Commit,
		UptimeSeconds: int64(time.Since(h.StartedAt).Seconds()),
	}

	// The database facts: any failure leaves the field at its zero value and
	// marks the matching health check below.
	if v, err := q.ServerVersion(ctx); err == nil {
		resp.PostgresVersion = v
	}
	if size, err := q.DatabaseSizeBytes(ctx); err == nil {
		resp.DbSizeBytes = size
	}
	if sv, err := backup.LatestSchemaVersion(ctx, h.Pool); err == nil {
		resp.SchemaVersion = sv
	}
	if free, err := freeBytes(h.DataDir); err == nil {
		resp.DataDirFreeBytes = free
	}

	resp.Health = []openapi.HealthCheckItem{
		h.checkDatabase(ctx),
		h.checkMigrations(),
		h.checkDataDirWritable(),
		h.checkFreeSpace(),
		h.checkBackup(ctx),
		h.checkExportSidecar(ctx),
	}
	return resp, nil
}

// checkDatabase: the pool answers a ping.
func (h *Handlers) checkDatabase(ctx context.Context) openapi.HealthCheckItem {
	pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := h.Pool.Ping(pingCtx); err != nil {
		return healthItem(CheckDatabase, false, err.Error())
	}
	return healthItem(CheckDatabase, true, "")
}

// checkMigrations: no embedded migration is pending (the count comes from
// database.DB, which owns the migration state).
func (h *Handlers) checkMigrations() openapi.HealthCheckItem {
	if h.MigrationsPending == nil {
		return healthItem(CheckMigrations, false, "migration status unavailable")
	}
	pending, err := h.MigrationsPending()
	if err != nil {
		return healthItem(CheckMigrations, false, err.Error())
	}
	if pending > 0 {
		return healthItem(CheckMigrations, false, fmt.Sprintf("%d migrations pending", pending))
	}
	return healthItem(CheckMigrations, true, "")
}

// checkDataDirWritable: a probe file can be created in the data directory.
func (h *Handlers) checkDataDirWritable() openapi.HealthCheckItem {
	probe, err := os.CreateTemp(h.DataDir, ".health-*")
	if err != nil {
		return healthItem(CheckDataDirWritable, false, err.Error())
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return healthItem(CheckDataDirWritable, true, "")
}

// checkFreeSpace: the data filesystem has more than 1 GB free (API§2.11).
func (h *Handlers) checkFreeSpace() openapi.HealthCheckItem {
	free, err := freeBytes(h.DataDir)
	if err != nil {
		return healthItem(CheckFreeSpace, false, err.Error())
	}
	if free <= minFreeBytes {
		return healthItem(CheckFreeSpace, false,
			fmt.Sprintf("only %d bytes free", free))
	}
	return healthItem(CheckFreeSpace, true, "")
}

// checkBackup: fails when backup.enabled, the instance is older than 48 h
// and no backup in the folder is younger than 48 h (API§2.11). The age comes
// from the first user, not process start; the newest backup comes from the
// folder, so CLI backups count and deleted archives do not (R8-F13).
func (h *Handlers) checkBackup(ctx context.Context) openapi.HealthCheckItem {
	enabled, err := h.Settings.GetBool(ctx, "backup.enabled")
	if err != nil || !enabled {
		return healthItem(CheckBackup, true, "")
	}

	firstUser, err := db.New(h.Pool).OldestUserCreatedAt(ctx)
	if err != nil {
		return healthItem(CheckBackup, false, err.Error())
	}
	if !firstUser.Valid || time.Since(firstUser.Time) < instanceAgeGrace {
		return healthItem(CheckBackup, true, "")
	}

	items, err := backup.List(backup.Dir(h.DataDir))
	if err != nil {
		return healthItem(CheckBackup, false, err.Error())
	}
	if len(items) > 0 && time.Since(items[0].CreatedAt) < backupStaleAfter {
		return healthItem(CheckBackup, true, "")
	}
	return healthItem(CheckBackup, false, "no backup in the last 48 hours")
}

// checkExportSidecar: always ok; the message says running or not running,
// and that PDF export is optional (API§2.11).
func (h *Handlers) checkExportSidecar(ctx context.Context) openapi.HealthCheckItem {
	if h.Sidecar == nil || !h.Sidecar.PDFConfigured() {
		return healthItem(CheckExportSidecar, true, "not running; PDF export is optional")
	}
	if h.Sidecar.PDFHealthy(ctx) {
		return healthItem(CheckExportSidecar, true, "running")
	}
	return healthItem(CheckExportSidecar, true, "not running; PDF export is optional")
}

// ListSystemJobs GET /system/jobs: paginated, newest first, read only. The
// payload column is not selected (API§2.11).
func (h *Handlers) ListSystemJobs(ctx context.Context, request openapi.ListSystemJobsRequestObject) (openapi.ListSystemJobsResponseObject, error) {
	if _, err := auth.Admin(ctx); err != nil {
		return nil, err
	}
	limit := 50
	if request.Params.Limit != nil {
		limit = *request.Params.Limit
	}
	if limit < 1 || limit > 200 {
		return nil, httpx.ValidationError(map[string]string{"limit": "must be 1-200"})
	}

	params := db.ListSystemJobsParams{LimitCount: int32(limit + 1)} // one extra row reveals nextCursor
	if request.Params.Status != nil {
		params.Status = pgtype.Text{String: *request.Params.Status, Valid: true}
		if !ref.JobStatus(*request.Params.Status).Valid() {
			return nil, httpx.ValidationError(map[string]string{"status": "unknown job status"})
		}
	}
	if request.Params.Kind != nil {
		params.Kind = pgtype.Text{String: *request.Params.Kind, Valid: true}
		if !ref.JobKind(*request.Params.Kind).Valid() {
			return nil, httpx.ValidationError(map[string]string{"kind": "unknown job kind"})
		}
	}
	if request.Params.Cursor != nil {
		createdAt, id, err := decodeCursor(*request.Params.Cursor)
		if err != nil {
			return nil, httpx.ValidationError(map[string]string{"cursor": "invalid"})
		}
		params.CursorCreatedAt = pgtype.Timestamptz{Time: createdAt.UTC(), Valid: true}
		params.CursorID = pgtype.UUID{Bytes: [16]byte(id), Valid: true}
	}

	rows, err := db.New(h.Pool).ListSystemJobs(ctx, params)
	if err != nil {
		return nil, err
	}
	nextCursor := ""
	hasNext := false
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[limit-1]
		if last.CreatedAt.Valid && last.ID.Valid {
			nextCursor = encodeCursor(last.CreatedAt.Time, uuid.UUID(last.ID.Bytes))
			hasNext = true
		}
	}
	items := make([]openapi.Job, 0, len(rows))
	for _, row := range rows {
		job := openapi.Job{
			Id:        openapi_types.UUID(row.ID.Bytes),
			Kind:      string(row.JobKindKey),
			Status:    string(row.JobStatusKey),
			CreatedAt: row.CreatedAt.Time.UTC(),
		}
		if row.LastError.Valid {
			errText := row.LastError.String
			job.Error = &errText
		}
		if row.FinishedAt.Valid {
			finished := row.FinishedAt.Time.UTC()
			job.FinishedAt = &finished
		}
		// The result column carries the job outcome (e.g. the purge counts
		// the retention page shows); the payload stays out.
		if len(row.Result) > 0 {
			var result map[string]any
			if err := json.Unmarshal(row.Result, &result); err == nil {
				job.Result = &result
			}
		}
		items = append(items, job)
	}
	list := openapi.SystemJobList{Items: items}
	if hasNext {
		list.NextCursor = &nextCursor
	}
	return openapi.ListSystemJobs200JSONResponse(list), nil
}

// GetSystemUpdate GET /system/update: the running version and the cached
// releases check (API§2.11). The check itself runs inside Status when the
// daily budget allows it.
func (h *Handlers) GetSystemUpdate(ctx context.Context, _ openapi.GetSystemUpdateRequestObject) (openapi.GetSystemUpdateResponseObject, error) {
	if _, err := auth.Admin(ctx); err != nil {
		return nil, err
	}
	resp := openapi.GetSystemUpdate200JSONResponse{Current: h.Version}
	if h.Updates != nil {
		result, err := h.Updates.Status(ctx)
		if err != nil {
			return nil, err
		}
		if result.Latest != "" {
			resp.Latest = &result.Latest
		}
		if result.ReleaseURL != "" {
			resp.ReleaseUrl = &result.ReleaseURL
		}
		resp.CheckedAt = result.CheckedAt
	}
	return resp, nil
}

// ListSystemLogs GET /system/logs: the buffered lines, oldest first,
// optionally filtered to a level and above (API§2.11). The level filter is
// by level name; an unknown level is a 400.
func (h *Handlers) ListSystemLogs(ctx context.Context, request openapi.ListSystemLogsRequestObject) (openapi.ListSystemLogsResponseObject, error) {
	if _, err := auth.Admin(ctx); err != nil {
		return nil, err
	}
	minLevel := slog.LevelDebug - 1 // keep everything by default
	if request.Params.Level != nil {
		switch strings.ToUpper(*request.Params.Level) {
		case "DEBUG":
			minLevel = slog.LevelDebug
		case "INFO":
			minLevel = slog.LevelInfo
		case "WARN":
			minLevel = slog.LevelWarn
		case "ERROR":
			minLevel = slog.LevelError
		default:
			return nil, httpx.ValidationError(map[string]string{"level": "must be DEBUG, INFO, WARN or ERROR"})
		}
	}

	entries := h.LogRing.Entries(minLevel)
	items := make([]openapi.SystemLogLine, 0, len(entries))
	for _, e := range entries {
		items = append(items, openapi.SystemLogLine{
			Time:    e.Time.UTC(),
			Level:   strings.ToUpper(e.Level.String()),
			Message: e.Message,
		})
	}
	return openapi.ListSystemLogs200JSONResponse(openapi.SystemLogList{Items: items}), nil
}

// healthItem builds one health check entry.
func healthItem(name string, ok bool, message string) openapi.HealthCheckItem {
	item := openapi.HealthCheckItem{Name: name, Ok: ok}
	if message != "" {
		item.Message = &message
	}
	return item
}

// freeBytes reports the free bytes on the filesystem holding path.
func freeBytes(path string) (int64, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return 0, fmt.Errorf("statfs %s: %w", path, err)
	}
	return int64(stat.Bavail) * int64(stat.Bsize), nil
}

// encodeCursor and decodeCursor are the opaque jobs cursor (API§1.3):
// base64url of RFC 3339 Nano created_at, "|", the uuid.
func encodeCursor(createdAt time.Time, id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString([]byte(createdAt.UTC().Format(time.RFC3339Nano) + "|" + id.String()))
}

func decodeCursor(s string) (time.Time, uuid.UUID, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return time.Time{}, uuid.Nil, err
	}
	parts := strings.SplitN(string(b), "|", 2)
	if len(parts) != 2 {
		return time.Time{}, uuid.Nil, fmt.Errorf("malformed cursor")
	}
	t, err := time.Parse(time.RFC3339Nano, parts[0])
	if err != nil {
		return time.Time{}, uuid.Nil, err
	}
	id, err := uuid.Parse(parts[1])
	if err != nil {
		return time.Time{}, uuid.Nil, err
	}
	return t, id, nil
}
