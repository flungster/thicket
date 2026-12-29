// Package api is the composition root of the HTTP server: it embeds one
// handler type per domain package into the generated OpenAPI strict-server
// interface (packages/api-schema/openapi.yaml) and wires them with the
// shared services; business logic lives in the domain packages
// (standards §5). The generated chi adapter binds request bodies and
// parameters and writes the typed responses; handlers never hand-parse JSON
// (specs/api.md §1.1, M2-T00).
package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/backup"
	"github.com/flungster/thicket/apps/api/internal/collection"
	"github.com/flungster/thicket/apps/api/internal/file"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/invite"
	"github.com/flungster/thicket/apps/api/internal/job"
	"github.com/flungster/thicket/apps/api/internal/openapi"
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/search"
	"github.com/flungster/thicket/apps/api/internal/setting"
	"github.com/flungster/thicket/apps/api/internal/setup"
	"github.com/flungster/thicket/apps/api/internal/share"
	"github.com/flungster/thicket/apps/api/internal/signup"
	"github.com/flungster/thicket/apps/api/internal/space"
	"github.com/flungster/thicket/apps/api/internal/system"
	"github.com/flungster/thicket/apps/api/internal/transfer"
	"github.com/flungster/thicket/apps/api/internal/user"
)

// Deps are the collaborators the API server needs.
type Deps struct {
	Auth          *auth.Service
	Authenticator *auth.Authenticator
	Limiter       *auth.LoginLimiter
	Setup         *setup.Service
	Space         *space.Service
	Page          *page.Service
	// File serves attachments (specs/api.md §2.5).
	File *file.Service
	// Search serves /search and /pages/suggest (specs/api.md §2.6).
	Search *search.Handlers
	// Settings backs the admin settings endpoints (specs/api.md §2.7).
	Settings *setting.Service
	// UserService administers users (specs/api.md §2.8).
	UserService *user.Service
	// InviteService backs the invite endpoints (specs/api.md §2.8).
	InviteService *invite.Service
	// SignupService runs public signup (specs/api.md §2.8).
	SignupService *signup.Service
	// ShareService backs the publishing endpoints (specs/api.md §2.8).
	ShareService *share.Service
	// CollectionService backs the collection endpoints (specs/api.md §2.9).
	CollectionService *collection.Service
	// ExportService backs the export endpoints (specs/api.md §2.10).
	ExportService *transfer.Service
	// MaxUpload is THICKET_MAX_UPLOAD_MB in bytes: the body cap for upload routes.
	MaxUpload int64
	// MaxImport is THICKET_MAX_IMPORT_MB in bytes: the body cap of POST /imports.
	MaxImport int64
	// Jobs serves GET /jobs/{jobId} (specs/api.md §2.10).
	Jobs *job.Handlers
	// Backups serves the backup endpoints (specs/api.md §2.11).
	Backups *backup.Handlers
	// Restore serves the restore endpoint and GET /maintenance
	// (API§2.11). Every deployment and test harness wires it; nil would
	// panic on those two routes.
	Restore *backup.RestoreHandlers
	// System serves the admin system endpoints (API§2.11).
	System *system.Handlers
	// BaseURL is THICKET_BASE_URL, the base for invite and share links;
	// empty means the link is derived from the request
	// (specs/configuration.md §1.1).
	BaseURL string
	// SetupGate reports whether setup has run; authenticated endpoints
	// answer 503 SETUP_REQUIRED until it has (specs/api.md §1.2).
	SetupGate *httpx.SetupGate
}

// Composite Server embeds one handler type per domain. The aliases keep the
// embedded field names unique (each domain's type is called Handlers).
type (
	authHandlers       = auth.Handlers
	setupHandlers      = setup.Handlers
	spaceHandlers      = space.Handlers
	pageHandlers       = page.Handlers
	fileHandlers       = file.Handlers
	searchHandlers     = search.Handlers
	userHandlers       = user.Handlers
	inviteHandlers     = invite.Handlers
	signupHandlers     = signup.Handlers
	shareHandlers      = share.Handlers
	collectionHandlers = collection.Handlers
	jobHandlers        = job.Handlers
	transferHandlers   = transfer.Handlers
	backupHandlers     = backup.Handlers
	restoreHandlers    = backup.RestoreHandlers
	systemHandlers     = system.Handlers
)

// Server implements openapi.StrictServerInterface by composing the domain
// handlers: each domain package owns its own endpoints and error mapping
// (standards §5).
type Server struct {
	*authHandlers
	*setupHandlers
	*spaceHandlers
	*pageHandlers
	*fileHandlers
	*searchHandlers
	*userHandlers
	*inviteHandlers
	*signupHandlers
	*shareHandlers
	*collectionHandlers
	*jobHandlers
	*transferHandlers
	*backupHandlers
	*restoreHandlers
	*systemHandlers

	// access runs before every handler.
	access openapi.StrictMiddlewareFunc

	// settingsService backs the settings endpoints, which live here
	// because the setting package cannot import auth (it would cycle).
	settingsService *setting.Service

	// maxUploadBytes caps upload request bodies (Deps.MaxUpload).
	maxUploadBytes int64

	// maxImportBytes caps the body of POST /imports (Deps.MaxImport).
	maxImportBytes int64
}

// NewServer returns the API server with its collaborators.
func NewServer(deps Deps) *Server {
	return &Server{
		authHandlers:       auth.NewHandlers(deps.Auth, deps.Limiter),
		setupHandlers:      setup.NewHandlers(deps.Setup, deps.Auth, deps.SetupGate),
		spaceHandlers:      space.NewHandlers(deps.Space),
		pageHandlers:       page.NewHandlers(deps.Page),
		fileHandlers:       file.NewHandlers(deps.File),
		searchHandlers:     deps.Search,
		userHandlers:       user.NewHandlers(deps.UserService),
		inviteHandlers:     invite.NewHandlers(deps.InviteService, deps.BaseURL),
		signupHandlers:     signup.NewHandlers(deps.SignupService, deps.Authenticator, deps.Limiter),
		shareHandlers:      share.NewHandlers(deps.ShareService, deps.BaseURL),
		collectionHandlers: collection.NewHandlers(deps.CollectionService),
		jobHandlers:        deps.Jobs,
		transferHandlers:   transfer.NewHandlers(deps.ExportService, deps.MaxImport),
		backupHandlers:     deps.Backups,
		restoreHandlers:    deps.Restore,
		systemHandlers:     deps.System,

		access:          checkAccess(deps.Authenticator, deps.SetupGate),
		settingsService: deps.Settings,

		maxUploadBytes: deps.MaxUpload, // the configured upload limit in bytes.
		maxImportBytes: deps.MaxImport, // the import cap of POST /imports in bytes.
	}
}

// maxJSONBody caps request bodies (the old per-handler cap of the hand-written
// decoder). Upload routes are capped at the configured upload limit plus slack
// for the multipart envelope (COL§7); their parts are also capped field by
// field in the handlers.
const (
	maxJSONBody          = 1 << 20
	uploadMultipartSlack = 64 << 10
)

// Handler returns the generated chi handler for mounting under /api/v1. The
// strict adapter maps binding failures to 400 VALIDATION_FAILED and handler
// errors through the single envelope writer (specs/api.md §1.2); the router
// answers unmatched paths with the envelope too.
func (s *Server) Handler() http.Handler {
	strict := openapi.NewStrictHandlerWithOptions(s,
		[]openapi.StrictMiddlewareFunc{withRequest, s.access},
		openapi.StrictHTTPServerOptions{
			RequestErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
				httpx.WriteRequestError(w, err)
			},
			ResponseErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
				httpx.WriteFromError(w, r, err)
			},
		})
	r := chi.NewRouter()
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) { httpx.WriteNotFound(w) })
	r.Use(s.limitBody)
	return openapi.HandlerFromMux(strict, r)
}

// withRequest stores the request in the context: the generated strict
// handlers receive only their request object, but cookies and client
// metadata (IP, user agent) come from the request.
func withRequest(f openapi.StrictHandlerFunc, _ string) openapi.StrictHandlerFunc {
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
		return f(httpx.WithRequest(ctx, r), w, r, request)
	}
}

// limitBody applies the body cap of each route class: maxJSONBody for ordinary routes; on
// upload routes, the configured upload limit plus multipart slack (COL§7); and for POST /imports
// alone, THICKET_MAX_IMPORT_MB plus the same slack (CFG §1.1). A client can pack junk parts
// alongside a file, so the whole body is bounded too; over-cap bodies answer with the same
// error as an oversized file upload (413).
func (s *Server) limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isBackupUploadRoute(r.Method, r.URL.Path) {
			// POST /backups/upload has no size limit (API§2.11): the handler
			// streams the file part to disk.
			next.ServeHTTP(w, r)
			return
		}
		var limit int64 = maxJSONBody
		switch {
		case isImportRoute(r.Method, r.URL.Path):
			limit = s.maxImportBytes + uploadMultipartSlack // its own cap, not the upload limit.
		case isUploadRoute(r.Method, r.URL.Path):
			limit = s.maxUploadBytes + uploadMultipartSlack
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		next.ServeHTTP(w, r)
	})
}

// isImportRoute reports whether the request hits POST /imports; its body cap comes from
// THICKET_MAX_IMPORT_MB (CFG §1.1), not the upload limit of isUploadRoute routes.
func isImportRoute(method, path string) bool {
	return method == http.MethodPost && strings.HasSuffix(path, "/imports")
}

// isBackupUploadRoute reports whether the request hits POST /backups/upload,
// the one route with no body cap (API§2.11).
func isBackupUploadRoute(method, path string) bool {
	return method == http.MethodPost && strings.HasSuffix(path, "/backups/upload")
}

// isUploadRoute reports whether the request hits one of the multipart routes, matched by exact
// suffix: POST /files and the two CSV import endpoints. The ZIP-import route is separate — see
// isImportRoute, which caps it with THICKET_MAX_IMPORT_MB instead of the upload limit.
func isUploadRoute(method, path string) bool {
	if method != http.MethodPost {
		return false
	}
	return strings.HasSuffix(path, "/files") ||
		strings.HasSuffix(path, "/import-csv/preview") ||
		strings.HasSuffix(path, "/import-csv")
}
