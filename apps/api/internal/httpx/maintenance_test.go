package httpx

// The maintenance middleware (M7-T01e, API§2.11 step 2): while a restore
// runs, every request except /healthz and /api/v1/maintenance answers
// 503 MAINTENANCE — including /share/* and /readyz, ahead of
// authentication.

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestMaintenanceMiddleware(t *testing.T) {
	var active atomic.Bool
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	r := NewRouter(Deps{
		Log:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		Readyz:      func() bool { return true },
		API:         ok,
		Share:       ok,
		Maintenance: active.Load,
	})

	// While inactive everything is served.
	for _, path := range []string{"/healthz", "/readyz", "/api/v1/pages", "/share/abc"} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("%s while inactive = %d, want 200", path, rec.Code)
		}
	}

	active.Store(true)
	for _, path := range []string{"/readyz", "/api/v1/pages", "/api/v1/backups", "/share/abc", "/nope"} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s while active = %d, want 503", path, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), CodeMaintenance) {
			t.Errorf("%s body = %s, want the %s code", path, rec.Body.String(), CodeMaintenance)
		}
	}
	// The two exempt paths stay open: the health probe and the endpoint
	// clients poll to watch the restore.
	for _, path := range []string{"/healthz", "/api/v1/maintenance"} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("%s while active = %d, want 200", path, rec.Code)
		}
	}
}
