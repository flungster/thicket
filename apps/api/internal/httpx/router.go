package httpx

import (
	"log/slog"
	"net"
	"net/http"

	"github.com/go-chi/chi/v5"
)

// Deps are the collaborators the router needs.
type Deps struct {
	Log       *slog.Logger
	Trusted   []*net.IPNet
	Readyz    func() bool  // true when DB reachable and migrations applied
	MaxUpload int64        // bytes
	API       http.Handler // generated OpenAPI server, mounted at /api/v1
	Share     http.Handler // public /share pages, mounted at /share
	// Maintenance reports whether a restore is running (API§2.11 step 2).
	// While it does, every request except /healthz and /api/v1/maintenance
	// answers 503 MAINTENANCE. Static assets are not served here (Caddy
	// does), so there is nothing else to exempt. Nil means never.
	Maintenance func() bool
}

// NewRouter builds the chi router with the full middleware stack and the M0
// endpoints. API routes are mounted here in later milestones.
func NewRouter(d Deps) *chi.Mux {
	r := chi.NewRouter()

	r.Use(RequestID)
	r.Use(Recoverer(d.Log))
	r.Use(AccessLog(d.Log))
	r.Use(SecurityHeaders)
	r.Use(RealIP(d.Trusted))
	r.Use(CrossOrigin())
	if d.Maintenance != nil {
		r.Use(maintenance(d.Maintenance))
	}

	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	r.Get("/readyz", func(w http.ResponseWriter, _ *http.Request) {
		if d.Readyz != nil && !d.Readyz() {
			WriteError(w, http.StatusServiceUnavailable, CodeInternal, "Not ready.", nil)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	// The generated API server owns /api/v1 (including its 404 envelope).
	if d.API != nil {
		r.Mount("/api/v1", d.API)
	}

	// The public share pages are server-rendered HTML outside /api/v1
	// (specs/api.md §2.8); Caddy forwards /share/* here.
	if d.Share != nil {
		r.Mount("/share", d.Share)
	}

	// Unknown paths get the error envelope, never chi's plain-text 404.
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) { WriteNotFound(w) })

	return r
}

// maintenance answers 503 MAINTENANCE for every request while a restore is
// running, ahead of authentication (API§2.11 step 2). Only the health probe
// and the maintenance endpoint itself stay open, so clients can watch the
// restore through it.
func maintenance(active func() bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if active() && !maintenanceExempt(r.URL.Path) {
				WriteError(w, http.StatusServiceUnavailable, CodeMaintenance,
					"The instance is restoring a backup.", nil)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// maintenanceExempt lists the paths that stay served during a restore.
func maintenanceExempt(path string) bool {
	return path == "/healthz" || path == "/api/v1/maintenance"
}
