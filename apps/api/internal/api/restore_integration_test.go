//go:build integration

package api_test

// The restore endpoint over HTTP (M7-T01e, specs/api.md §2.11): the confirm
// string, the sync archive checks (400), the running backup or restore
// (409), the accepted restore (202) whose failure leaves maintenance and
// records a failed lastRestore. The permissions are pinned by the authz
// matrix; the runner itself by the backup package's tests.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flungster/thicket/apps/api/internal/api"
	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/backup"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/setting"
	"github.com/flungster/thicket/apps/api/internal/setup"
	"github.com/flungster/thicket/apps/api/internal/space"
	"github.com/flungster/thicket/apps/api/internal/testdb"
	thicketdb "github.com/flungster/thicket/db"
)

// restoreProbe records what the endpoint's background runner did to the
// workers and the process.
type restoreProbe struct {
	stops    atomic.Int32
	restarts atomic.Int32
}

// newRestoreHarness builds the API server with the restore endpoint wired to
// the harness data directory and a live database URL taken from the pool.
func newRestoreHarness(t *testing.T) (*harness, *restoreProbe) {
	t.Helper()
	ctx := context.Background()
	h := testdb.Setup(ctx, t)
	pool := h.NewDB(ctx, t)

	q := db.New(pool)
	settings := setting.New(q)
	authSvc := auth.New(q, settings)
	setupSvc := setup.New(pool)
	dataDir := t.TempDir()

	cc := pool.Config().ConnConfig
	databaseURL := fmt.Sprintf("postgres://%s:%s@%s:%d/%s?sslmode=disable",
		cc.User, cc.Password, cc.Host, cc.Port, cc.Database)

	probe := &restoreProbe{}
	restore := backup.NewRestoreHandlers(dataDir, databaseURL, "test", thicketdb.Migrations, pool,
		&backup.Gate{},
		func() { probe.stops.Add(1) },
		func() { probe.restarts.Add(1) },
	)
	srv := httptest.NewServer(api.NewServer(api.Deps{
		Auth:          authSvc,
		Authenticator: auth.NewAuthenticator(authSvc),
		Limiter:       auth.NewLoginLimiter(),
		Setup:         setupSvc,
		Space:         space.New(pool),
		Settings:      settings,
		Backups:       backup.NewHandlers(dataDir, pool),
		Restore:       restore,
		SetupGate:     httpx.NewSetupGate(nil),
	}).Handler())
	t.Cleanup(srv.Close)
	return &harness{srv: srv, pool: pool, q: q, dataDir: dataDir}, probe
}

// restoreName builds a name that matches the backup pattern.
func restoreName() string {
	return "thicket-backup-" + time.Now().UTC().Format("20060102-150405") + "-manual.zip"
}

func TestRestoreEndpoint(t *testing.T) {
	h, probe := newRestoreHarness(t)
	jar := newJar()
	runSetup(t, h, jar)

	name := restoreName()
	archive := filepath.Join(backup.Dir(h.dataDir), name)
	if err := os.MkdirAll(backup.Dir(h.dataDir), 0o750); err != nil {
		t.Fatal(err)
	}
	// A structurally valid archive whose dump is junk: the sync checks pass,
	// the background restore fails at pg_restore.
	if err := os.WriteFile(archive, makeArchive(t, "v9.9.9-test"), 0o600); err != nil {
		t.Fatal(err)
	}
	junkName := strings.Replace(name, ".zip", "-2.zip", 1) // same pattern, clash suffix
	junk := filepath.Join(backup.Dir(h.dataDir), junkName)
	if err := os.WriteFile(junk, []byte("not a zip"), 0o600); err != nil {
		t.Fatal(err)
	}
	post := func(backupName string, body any) (*http.Response, []byte) {
		return h.do(t, http.MethodPost, "/backups/"+backupName+"/restore", body, jar)
	}

	// The confirm string must be RESTORE.
	resp, body := post(name, map[string]string{"confirm": "later"})
	statusCode(t, resp, body, http.StatusBadRequest)

	// An unknown name is 404 (a name that never existed).
	resp, body = post("thicket-backup-19700101-000000-manual.zip", map[string]string{"confirm": "RESTORE"})
	statusCode(t, resp, body, http.StatusNotFound)

	// An invalid archive is 400 before anything starts.
	resp, body = post(junkName, map[string]string{"confirm": "RESTORE"})
	statusCode(t, resp, body, http.StatusBadRequest)

	// A restore already running (the journal) is 409.
	if err := os.WriteFile(filepath.Join(h.dataDir, "restore-state.json"),
		[]byte(`{"state":"running","backupName":"`+name+`","startedAt":"2026-12-29T00:00:00Z"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	resp, body = post(name, map[string]string{"confirm": "RESTORE"})
	statusCode(t, resp, body, http.StatusConflict)
	if !strings.Contains(string(body), "CONFLICT") {
		t.Fatalf("expected CONFLICT, got: %s", body)
	}
	if err := os.Remove(filepath.Join(h.dataDir, "restore-state.json")); err != nil {
		t.Fatal(err)
	}

	// A backup running is also 409.
	if _, err := h.pool.Exec(context.Background(),
		`INSERT INTO jobs (job_kind_key, job_status_key, run_at) VALUES ('BACKUP', 'QUEUED', now())`); err != nil {
		t.Fatal(err)
	}
	resp, body = post(name, map[string]string{"confirm": "RESTORE"})
	statusCode(t, resp, body, http.StatusConflict)
	if _, err := h.pool.Exec(context.Background(),
		`UPDATE jobs SET job_status_key = 'FAILED' WHERE job_kind_key = 'BACKUP'`); err != nil {
		t.Fatal(err)
	}

	// Accepted: 202 with no body, and the failed background restore leaves
	// maintenance off and records lastRestore.
	resp, body = post(name, map[string]string{"confirm": "RESTORE"})
	statusCode(t, resp, body, http.StatusAccepted)
	if len(strings.TrimSpace(string(body))) != 0 {
		t.Errorf("202 body = %q, want empty (no jobId)", body)
	}
	deadline := time.Now().Add(3 * time.Minute)
	for probe.restarts.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
	}
	if probe.restarts.Load() == 0 {
		t.Fatal("the background restore never finished")
	}
	if probe.stops.Load() != 1 {
		t.Errorf("Stop calls = %d, want 1", probe.stops.Load())
	}

	resp, body = h.do(t, http.MethodGet, "/maintenance", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	if !strings.Contains(string(body), `"active":false`) {
		t.Errorf("GET /maintenance = %s, want active false", body)
	}

	resp, body = h.do(t, http.MethodGet, "/backups", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	var list struct {
		LastRestore *struct {
			State      string `json:"state"`
			BackupName string `json:"backupName"`
		} `json:"lastRestore"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatalf("decode listing: %v: %s", err, body)
	}
	if list.LastRestore == nil || list.LastRestore.State != "failed" {
		t.Fatalf("lastRestore = %+v, want a failed restore", list.LastRestore)
	}
	if list.LastRestore.BackupName != name {
		t.Errorf("lastRestore.backupName = %q, want %q", list.LastRestore.BackupName, name)
	}
}

// GET /maintenance answers before setup too: a client can poll it from the
// first byte (API§2.11 step 2).
func TestMaintenanceEndpointBeforeSetup(t *testing.T) {
	h, _ := newRestoreHarness(t)
	resp, body := h.do(t, http.MethodGet, "/maintenance", nil, newJar())
	statusCode(t, resp, body, http.StatusOK)
	if !strings.Contains(string(body), `"active":false`) {
		t.Errorf("GET /maintenance = %s, want active false", body)
	}
}
