// Package api is the composition root of the HTTP server: it embeds one
// handler type per domain package into the generated OpenAPI
// ServerInterface (packages/api-schema/openapi.yaml) and wires them with
// the shared services; business logic lives in the domain packages
// (Q-009=B, R1-F20). This is the plain chi server: handlers still decode
// bodies with httpx.DecodeJSON until the strict-server port (M2-T00,
// Q-007=A) brings them in line with specs/api.md §1.1.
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
	fileHandlers  = file.Handlers
)

// Server implements openapi.ServerInterface by composing the domain
// handlers: each domain package owns its own endpoints and error mapping
// (Q-009=B, R1-F20).
type Server struct {
	*authHandlers
	*setupHandlers
	*spaceHandlers
	*pageHandlers
	*fileHandlers
}

// NewServer returns the API server with its collaborators.
func NewServer(deps Deps) *Server {
	return &Server{
		authHandlers:  auth.NewHandlers(deps.Auth, deps.Authenticator, deps.Limiter, deps.SetupGate),
		setupHandlers: setup.NewHandlers(deps.Setup, deps.Auth, deps.SetupGate),
		spaceHandlers: space.NewHandlers(deps.Space, deps.Authenticator, deps.SetupGate),
		pageHandlers:  page.NewHandlers(deps.Page, deps.Authenticator, deps.SetupGate),
		fileHandlers:  file.NewHandlers(deps.File, deps.Authenticator, deps.SetupGate),
	}
}

// Handler returns the generated chi handler for mounting under /api/v1.
// The router carries the JSON error envelope for unmatched paths.
func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) { httpx.WriteNotFound(w) })
	return openapi.HandlerFromMux(s, r)
}
