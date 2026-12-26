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
	// Jobs serves GET /jobs/{jobId} (specs/api.md §2.10).
	Jobs *job.Handlers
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

	// settingsService backs the settings endpoints, which live here
	// because the setting package cannot import auth (it would cycle).
	settingsService *setting.Service
}

// NewServer returns the API server with its collaborators.
func NewServer(deps Deps) *Server {
	return &Server{
		authHandlers:       auth.NewHandlers(deps.Auth, deps.Authenticator, deps.Limiter, deps.SetupGate),
		setupHandlers:      setup.NewHandlers(deps.Setup, deps.Auth, deps.SetupGate),
		spaceHandlers:      space.NewHandlers(deps.Space, deps.Authenticator, deps.SetupGate),
		pageHandlers:       page.NewHandlers(deps.Page, deps.Authenticator, deps.SetupGate),
		fileHandlers:       file.NewHandlers(deps.File, deps.Authenticator, deps.SetupGate),
		searchHandlers:     deps.Search,
		userHandlers:       user.NewHandlers(deps.UserService, deps.Authenticator, deps.SetupGate),
		inviteHandlers:     invite.NewHandlers(deps.InviteService, deps.Authenticator, deps.SetupGate, deps.BaseURL),
		signupHandlers:     signup.NewHandlers(deps.SignupService, deps.Authenticator, deps.Limiter, deps.SetupGate),
		shareHandlers:      share.NewHandlers(deps.ShareService, deps.Authenticator, deps.SetupGate, deps.BaseURL),
		collectionHandlers: collection.NewHandlers(deps.CollectionService, deps.Authenticator, deps.SetupGate),
		jobHandlers:        deps.Jobs,

		settingsService: deps.Settings,
	}
}

// maxJSONBody caps request bodies (the old per-handler cap of the
// hand-written decoder). Multipart uploads are capped field by field in
// the file handler against the configured upload limit.
const maxJSONBody = 1 << 20

// Handler returns the generated chi handler for mounting under /api/v1. The
// strict adapter maps binding failures to 400 VALIDATION_FAILED and handler
// errors through the single envelope writer (specs/api.md §1.2); the router
// answers unmatched paths with the envelope too.
func (s *Server) Handler() http.Handler {
	strict := openapi.NewStrictHandlerWithOptions(s,
		[]openapi.StrictMiddlewareFunc{withRequest},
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
	r.Use(limitBody)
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

// limitBody applies the JSON body cap. Upload routes are left to their own
// part-level caps (the file and CSV handlers, COL§7): the Content-Type header
// is the client's to choose.
func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isUploadRoute(r.Method, r.URL.Path) {
			r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)
		}
		next.ServeHTTP(w, r)
	})
}

// isUploadRoute reports whether the request uploads a file whose parts are
// capped by the handler: POST /files and POST /collections/{id}/import-csv.
func isUploadRoute(method, path string) bool {
	if method != http.MethodPost {
		return false
	}
	return strings.HasSuffix(path, "/files") || strings.Contains(path, "/import-csv")
}
