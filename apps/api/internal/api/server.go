// Package api implements the generated OpenAPI server interface
// (packages/api-schema/openapi.yaml). Handlers decode via the generated
// chi wrapper and never hand-parse JSON (specs/api.md §1.1).
package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/flungster/thicket/apps/api/internal/httpx"
)

// Server implements ServerInterface. Endpoint handlers land here with their
// milestone tasks; M0-T08 provides the skeleton only.
type Server struct{}

// NewServer returns an empty API server.
func NewServer() *Server { return &Server{} }

// Handler returns the strict-server chi handler for mounting under /api/v1.
// The router carries the JSON error envelope for unmatched paths.
func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) { httpx.WriteNotFound(w) })
	return HandlerFromMux(s, r)
}
