//go:build integration

package api_test

// The system endpoints over HTTP (M7-T02a, specs/api.md §2.11): the status
// with its six health checks, the read-only job listing with its filters
// and pagination, and the buffered log lines with the level filter. The
// admin-only answers are pinned by the authz matrix.

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/flungster/thicket/apps/api/internal/api"
	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/backup"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/logx"
	"github.com/flungster/thicket/apps/api/internal/setting"
	"github.com/flungster/thicket/apps/api/internal/setup"
	"github.com/flungster/thicket/apps/api/internal/space"
	"github.com/flungster/thicket/apps/api/internal/system"
	"github.com/flungster/thicket/apps/api/internal/testdb"
)

// newSystemHarness builds the API server with the system handlers wired to
// the harness data directory and a live ring buffer.
func newSystemHarness(t *testing.T, startedAt time.Time) (*harness, *logx.RingHandler) {
	t.Helper()
	ctx := context.Background()
	h := testdb.Setup(ctx, t)
	pool := h.NewDB(ctx, t)

	q := db.New(pool)
	settings := setting.New(q)
	authSvc := auth.New(q, settings)
	dataDir := t.TempDir()
	ring := logx.NewRing(slog.NewTextHandler(io.Discard, nil), 1000)
	srv := httptest.NewServer(api.NewServer(api.Deps{
		Auth:          authSvc,
		Authenticator: auth.NewAuthenticator(authSvc),
		Limiter:       auth.NewLoginLimiter(),
		Setup:         setup.New(pool),
		Space:         space.New(pool),
		Settings:      settings,
		Backups:       backup.NewHandlers(dataDir, pool),
		System: system.NewHandlers(pool, dataDir, settings, ring, nil,
			"test", "abc123", startedAt, func() (int, error) { return 0, nil }),
		SetupGate: httpx.NewSetupGate(nil),
	}).Handler())
	t.Cleanup(srv.Close)
	return &harness{srv: srv, pool: pool, q: q, dataDir: dataDir}, ring
}

func TestSystemStatusEndpoint(t *testing.T) {
	h, _ := newSystemHarness(t, time.Now().Add(-time.Hour))
	jar := newJar()
	runSetup(t, h, jar)

	resp, body := h.do(t, http.MethodGet, "/system/status", nil, jar)
	statusCode(t, resp, body, http.StatusOK)

	var status struct {
		Version         string `json:"version"`
		Commit          string `json:"commit"`
		SchemaVersion   string `json:"schemaVersion"`
		PostgresVersion string `json:"postgresVersion"`
		DbSizeBytes     int64  `json:"dbSizeBytes"`
		UptimeSeconds   int64  `json:"uptimeSeconds"`
		Health          []struct {
			Name    string  `json:"name"`
			Ok      bool    `json:"ok"`
			Message *string `json:"message"`
		} `json:"health"`
	}
	if err := json.Unmarshal(body, &status); err != nil {
		t.Fatalf("decode status: %v: %s", err, body)
	}
	if status.Version != "test" || status.Commit != "abc123" {
		t.Errorf("version/commit = %q/%q, want test/abc123", status.Version, status.Commit)
	}
	if status.SchemaVersion == "" {
		t.Error("schemaVersion is empty; migrations are applied")
	}
	if !strings.Contains(strings.ToLower(status.PostgresVersion), "postgresql") {
		t.Errorf("postgresVersion = %q", status.PostgresVersion)
	}
	if status.DbSizeBytes <= 0 {
		t.Errorf("dbSizeBytes = %d, want positive", status.DbSizeBytes)
	}
	if status.UptimeSeconds < 3600 || status.UptimeSeconds > 7200 {
		t.Errorf("uptimeSeconds = %d, want about 3600", status.UptimeSeconds)
	}

	// All six checks run, and on a healthy test instance every one is ok.
	byName := map[string]bool{}
	for _, item := range status.Health {
		byName[item.Name] = item.Ok
		if !item.Ok && item.Name != system.CheckBackup {
			t.Errorf("health %s = not ok: %v", item.Name, item.Message)
		}
	}
	for _, name := range []string{
		system.CheckDatabase, system.CheckMigrations, system.CheckDataDirWritable,
		system.CheckFreeSpace, system.CheckBackup, system.CheckExportSidecar,
	} {
		if _, seen := byName[name]; !seen {
			t.Errorf("health check %s missing", name)
		}
	}
	// The sidecar check is always ok and explains that PDF is optional.
	for _, item := range status.Health {
		if item.Name == system.CheckExportSidecar {
			if !item.Ok || item.Message == nil || !strings.Contains(*item.Message, "optional") {
				t.Errorf("exportSidecar = %+v, want ok with the optional note", item)
			}
		}
	}
}

// The backup health check fails when backups are enabled, the instance is
// older than 48 h (from its first user) and no archive in the backups folder
// is younger than 48 h (API§2.11, R8-F13).
func TestSystemStatusBackupCheck(t *testing.T) {
	h, _ := newSystemHarness(t, time.Now())
	jar := newJar()
	runSetup(t, h, jar)
	ctx := context.Background()

	// The instance is only as young as its first user: age it past the grace.
	if _, err := h.pool.Exec(ctx, `UPDATE users SET created_at = now() - interval '72 hours'`); err != nil {
		t.Fatal(err)
	}

	backupOk := func(t *testing.T) bool {
		t.Helper()
		resp, body := h.do(t, http.MethodGet, "/system/status", nil, jar)
		statusCode(t, resp, body, http.StatusOK)
		var status struct {
			Health []struct {
				Name string `json:"name"`
				Ok   bool   `json:"ok"`
			} `json:"health"`
		}
		if err := json.Unmarshal(body, &status); err != nil {
			t.Fatal(err)
		}
		for _, item := range status.Health {
			if item.Name == system.CheckBackup {
				return item.Ok
			}
		}
		t.Fatal("backup health check missing")
		return false
	}

	if backupOk(t) {
		t.Fatal("the backup check should fail with no backup on an old instance")
	}

	// An archive in the folder younger than 48 h makes it healthy again; job
	// rows do not count (CLI backups never run a job).
	name := "thicket-backup-" + time.Now().UTC().Format("20060102-150405") + "-manual.zip"
	if err := os.MkdirAll(filepath.Join(h.dataDir, "backups"), 0o750); err != nil {
		t.Fatal(err)
	}
	if f, cerr := os.Create(filepath.Join(h.dataDir, "backups", name)); cerr != nil {
		t.Fatal(cerr)
	} else if cerr = f.Close(); cerr != nil {
		t.Fatal(cerr)
	}
	if !backupOk(t) {
		t.Fatal("the backup check should pass after a fresh archive in the folder")
	}
}

func TestSystemJobsEndpoint(t *testing.T) {
	h, _ := newSystemHarness(t, time.Now())
	jar := newJar()
	runSetup(t, h, jar)
	ctx := context.Background()

	// The result column is the job outcome, not a payload: it comes back.
	// Inserted first so the fixtures below stay the newest jobs.
	if _, err := h.pool.Exec(ctx,
		`INSERT INTO jobs (job_kind_key, job_status_key, finished_at, result)
		 VALUES ('PURGE', 'SUCCEEDED', now(), '{"finishedAt":"2026-01-01T00:00:00Z","counts":{"pages":3}}'::jsonb)`); err != nil {
		t.Fatal(err)
	}

	// Three jobs: two BACKUP (one failed) and one EXPORT. The failed job is
	// the newest, so "newest first" has something to show.
	for _, spec := range []struct {
		kind, status string
		ageSeconds   int
	}{{"BACKUP", "SUCCEEDED", 30}, {"EXPORT", "SUCCEEDED", 20}, {"BACKUP", "FAILED", 10}} {
		_, err := h.pool.Exec(ctx,
			`INSERT INTO jobs (job_kind_key, job_status_key, last_error, finished_at, payload)
			 VALUES ($1, $2, $3, now() - make_interval(secs => $4), '{"secret":"no"}'::jsonb)`,
			spec.kind, spec.status, nullable(spec.status == "FAILED"), spec.ageSeconds)
		if err != nil {
			t.Fatal(err)
		}
	}

	// The listing: newest first, no payloads.
	resp, body := h.do(t, http.MethodGet, "/system/jobs", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	if strings.Contains(string(body), "secret") {
		t.Errorf("the listing returned payloads: %s", body)
	}
	var list struct {
		Items []struct {
			Kind   string         `json:"kind"`
			Status string         `json:"status"`
			Error  *string        `json:"error"`
			Result map[string]any `json:"result"`
		} `json:"items"`
		NextCursor *string `json:"nextCursor"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatalf("decode jobs: %v: %s", err, body)
	}
	if len(list.Items) != 4 {
		t.Fatalf("items = %d, want 3", len(list.Items))
	}
	if list.Items[0].Status != "FAILED" {
		t.Errorf("newest job status = %q, want FAILED (newest first)", list.Items[0].Status)
	}
	if list.Items[0].Error == nil || *list.Items[0].Error == "" {
		t.Error("the failed job has no error message")
	}
	if list.NextCursor != nil {
		t.Errorf("nextCursor = %v, want none on the last page", *list.NextCursor)
	}
	// The PURGE job carries its result; the payloads stay out.
	var purge map[string]any
	for _, item := range list.Items {
		if item.Kind == "PURGE" {
			purge = item.Result
		}
	}
	if purge == nil {
		t.Error("the PURGE job has no result")
	} else if counts, _ := purge["counts"].(map[string]any); counts["pages"] != float64(3) {
		t.Errorf("purge result = %v", purge)
	}

	// The kind filter.
	resp, body = h.do(t, http.MethodGet, "/system/jobs?kind=EXPORT", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 || list.Items[0].Kind != "EXPORT" {
		t.Errorf("kind filter = %+v, want one EXPORT", list.Items)
	}

	// The status filter.
	resp, body = h.do(t, http.MethodGet, "/system/jobs?status=FAILED", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 || list.Items[0].Status != "FAILED" {
		t.Errorf("status filter = %+v, want one FAILED", list.Items)
	}

	// Pagination: a limit of 2 gives a cursor that walks to the rest.
	resp, body = h.do(t, http.MethodGet, "/system/jobs?limit=2", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 2 || list.NextCursor == nil {
		t.Fatalf("page 1 = %d items, cursor %v", len(list.Items), list.NextCursor)
	}
	seen := map[string]bool{}
	for _, item := range list.Items {
		seen[item.Kind+item.Status] = true
	}
	resp, body = h.do(t, http.MethodGet, "/system/jobs?limit=2&cursor="+*list.NextCursor, nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	var page2 struct {
		Items []struct {
			Kind   string `json:"kind"`
			Status string `json:"status"`
		} `json:"items"`
		NextCursor *string `json:"nextCursor"`
	}
	if err := json.Unmarshal(body, &page2); err != nil {
		t.Fatal(err)
	}
	if len(page2.Items) != 2 || page2.NextCursor != nil {
		t.Fatalf("page 2 = %d items, cursor %v", len(page2.Items), page2.NextCursor)
	}
	for _, item := range page2.Items {
		if seen[item.Kind+item.Status] {
			t.Errorf("page 2 repeated %s/%s", item.Kind, item.Status)
		}
	}

	// Bad inputs are 400.
	for _, query := range []string{"limit=0", "limit=201", "status=NOPE", "kind=NOPE", "cursor=garbage"} {
		resp, body = h.do(t, http.MethodGet, "/system/jobs?"+query, nil, jar)
		statusCode(t, resp, body, http.StatusBadRequest)
	}
}

func TestSystemLogsEndpoint(t *testing.T) {
	h, ring := newSystemHarness(t, time.Now())
	jar := newJar()
	runSetup(t, h, jar)

	log := slog.New(ring)
	log.Info("login ok", "user", "ann")
	log.Warn("disk pressure", "free_mb", 900)
	log.Error("backup failed", "error", "pg_dump: exit 1")

	resp, body := h.do(t, http.MethodGet, "/system/logs", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	var list struct {
		Items []struct {
			Level   string `json:"level"`
			Message string `json:"message"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatalf("decode logs: %v: %s", err, body)
	}
	if len(list.Items) < 3 {
		t.Fatalf("items = %d, want at least the three fixture lines", len(list.Items))
	}
	// Oldest first, and the attributes ride along.
	last := list.Items[len(list.Items)-1]
	if last.Level != "ERROR" || !strings.Contains(last.Message, "pg_dump") {
		t.Errorf("newest line = %+v, want the ERROR backup line", last)
	}
	if !strings.Contains(messages(t, body), "user=ann") {
		t.Error("the attributes are missing from the buffered line")
	}

	// The level filter keeps that level and above.
	resp, body = h.do(t, http.MethodGet, "/system/logs?level=WARN", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatal(err)
	}
	for _, item := range list.Items {
		if item.Level != "WARN" && item.Level != "ERROR" {
			t.Errorf("level=WARN kept a %s line", item.Level)
		}
	}
	if len(list.Items) == 0 {
		t.Error("level=WARN kept nothing")
	}

	// An unknown level is 400.
	resp, body = h.do(t, http.MethodGet, "/system/logs?level=LOUD", nil, jar)
	statusCode(t, resp, body, http.StatusBadRequest)
}

// GET /system/update answers the running version; with no checker wired it
// carries no cached release (API§2.11). The daily check itself is pinned by
// the updates package's stub-server tests.
func TestSystemUpdateEndpoint(t *testing.T) {
	h, _ := newSystemHarness(t, time.Now())
	jar := newJar()
	runSetup(t, h, jar)

	resp, body := h.do(t, http.MethodGet, "/system/update", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	var update struct {
		Current   string  `json:"current"`
		Latest    *string `json:"latest"`
		CheckedAt *string `json:"checkedAt"`
	}
	if err := json.Unmarshal(body, &update); err != nil {
		t.Fatalf("decode update: %v: %s", err, body)
	}
	if update.Current != "test" {
		t.Errorf("current = %q, want the harness version", update.Current)
	}
	if update.Latest != nil || update.CheckedAt != nil {
		t.Errorf("uncached update = %+v, want only current", update)
	}
}

// messages joins the buffered lines for a substring check.
func messages(t *testing.T, body []byte) string {
	t.Helper()
	var list struct {
		Items []struct {
			Level   string `json:"level"`
			Message string `json:"message"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatal(err)
	}
	out := make([]string, 0, len(list.Items))
	for _, item := range list.Items {
		out = append(out, item.Level+" "+item.Message)
	}
	return strings.Join(out, "\n")
}

// nullable renders the SQL literal for a nullable last_error.
func nullable(set bool) any {
	if set {
		return "disk full"
	}
	return nil
}
