// Package api implements the generated OpenAPI server interface
// (packages/api-schema/openapi.yaml). Handlers decode via the generated
// types and never hand-parse JSON (specs/api.md §1.1); business logic lives
// in internal/auth, internal/setup and the other domain packages.
package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/file"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/openapi"
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/setup"
	"github.com/flungster/thicket/apps/api/internal/space"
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
	// SetupGate reports whether setup has run; authenticated endpoints
	// answer 503 SETUP_REQUIRED until it has (specs/api.md §1.2).
	SetupGate *httpx.SetupGate
}

// Composite Server embeds one handler type per domain. The aliases keep the
// embedded field names unique (each domain's type is called Handlers).
type (
	authHandlers  = auth.Handlers
	setupHandlers = setup.Handlers
	spaceHandlers = space.Handlers
	pageHandlers  = page.Handlers
)

// Server implements openapi.ServerInterface by composing the domain
// handlers: each domain package owns its own endpoints and error mapping
// (Q-009=B, R1-F20). Endpoints not yet moved live here as methods.
type Server struct {
	*authHandlers
	*setupHandlers
	*spaceHandlers
	*pageHandlers

	deps Deps
}

// NewServer returns the API server with its collaborators.
func NewServer(deps Deps) *Server {
	return &Server{
		authHandlers:  auth.NewHandlers(deps.Auth, deps.Authenticator, deps.Limiter, deps.SetupGate),
		setupHandlers: setup.NewHandlers(deps.Setup, deps.Auth, deps.SetupGate),
		spaceHandlers: space.NewHandlers(deps.Space, deps.Authenticator, deps.SetupGate),
		pageHandlers:  page.NewHandlers(deps.Page, deps.Authenticator, deps.SetupGate),
		deps:          deps,
	}
}

// Handler returns the strict-server chi handler for mounting under /api/v1.
// The router carries the JSON error envelope for unmatched paths.
func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) { httpx.WriteNotFound(w) })
	return openapi.HandlerFromMux(s, r)
}

// guardSetup answers 503 SETUP_REQUIRED on authenticated endpoints until
// setup has run (specs/api.md §1.2).
func (s *Server) guardSetup(w http.ResponseWriter, r *http.Request) bool {
	return httpx.GuardSetup(w, s.deps.SetupGate)
}

// user resolves the caller; on failure it has written the response.
func (s *Server) user(w http.ResponseWriter, r *http.Request) (auth.User, bool) {
	return auth.RequireUser(w, r, s.deps.Authenticator)
}
