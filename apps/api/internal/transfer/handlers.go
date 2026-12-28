// handlers.go — the OpenAPI strict-server handlers for /exports
// (specs/api.md §2.10). Business logic lives in the service; here the
// request is decoded, the service error mapped onto the envelope and the
// finished archive streamed with its download headers.

package transfer

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/openapi"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// Handlers implements the OpenAPI strict-server methods for /exports.
type Handlers struct {
	Service *Service
}

// NewHandlers builds the export handlers.
func NewHandlers(svc *Service) *Handlers { return &Handlers{Service: svc} }

// ListExportFormats GET /exports/formats: the formats this instance offers.
func (h *Handlers) ListExportFormats(ctx context.Context, _ openapi.ListExportFormatsRequestObject) (openapi.ListExportFormatsResponseObject, error) {
	if _, err := auth.Caller(ctx); err != nil {
		return nil, err
	}
	return openapi.ListExportFormats200JSONResponse{
		Items: h.Service.Formats(),
	}, nil
}

// CreateExport POST /exports: authz-check the scope and enqueue the job.
func (h *Handlers) CreateExport(ctx context.Context, request openapi.CreateExportRequestObject) (openapi.CreateExportResponseObject, error) {
	u, err := auth.Caller(ctx)
	if err != nil {
		return nil, err
	}
	if request.Body == nil {
		return nil, httpx.ValidationError(map[string]string{"body": "is required"})
	}
	in, bad := parseCreateInput(*request.Body)
	if bad != nil {
		return nil, bad
	}
	row, err := h.Service.Create(ctx, u, in)
	if err != nil {
		switch {
		case errors.Is(err, ErrNotFound):
			return nil, httpx.ErrNotFound
		case errors.Is(err, ErrForbidden):
			return nil, httpx.Forbidden("Workspace exports are for admins.")
		default:
			return nil, err
		}
	}
	return openapi.CreateExport202JSONResponse{
		JobId: openapi_types.UUID(row.ID.Bytes),
	}, nil
}

// parseCreateInput validates the request body and maps it onto the service
// input; the second return is the 400 to answer, if any.
func parseCreateInput(body openapi.ExportRequest) (CreateInput, error) {
	in := CreateInput{}
	scope := ref.ExportScope(body.Scope)
	if !scope.Valid() {
		return in, httpx.ValidationError(map[string]string{"scope": "must be PAGE, PAGE_TREE, SPACE or WORKSPACE"})
	}
	in.Scope = scope

	switch body.Format {
	case "MARKDOWN_ZIP", "HTML":
		in.Format = string(body.Format)
	default:
		return in, httpx.ValidationError(map[string]string{"format": "this format is not offered by this instance"})
	}

	linkStyle, err := ParseLinkStyle(string(deref(body.LinkStyle)))
	if err != nil {
		return in, httpx.ValidationError(map[string]string{"linkStyle": "must be WIKI or RELATIVE"})
	}
	in.LinkStyle = linkStyle

	switch scope {
	case ref.ExportScopePage, ref.ExportScopePageTree:
		id, bad := parseID(body.PageId, "pageId")
		if bad != nil {
			return in, bad
		}
		in.PageID = id
	case ref.ExportScopeSpace:
		id, bad := parseID(body.SpaceId, "spaceId")
		if bad != nil {
			return in, bad
		}
		in.SpaceID = id
	case ref.ExportScopeWorkspace:
	default:
		return in, httpx.ValidationError(map[string]string{"scope": "must be PAGE, PAGE_TREE, SPACE or WORKSPACE"})
	}
	// HTML covers a single page only (API§2.10, MD§5.1).
	if in.Format == "HTML" && scope != ref.ExportScopePage {
		return in, httpx.ValidationError(map[string]string{
			"format": "HTML export requires scope PAGE",
		})
	}
	return in, nil
}

func parseID(id *openapi_types.UUID, field string) (uuid.UUID, error) {
	if id == nil {
		return uuid.UUID{}, httpx.ValidationError(map[string]string{field: "is required for this scope"})
	}
	return uuid.UUID(*id), nil
}

func deref[T any](v *T) T {
	if v == nil {
		var zero T
		return zero
	}
	return *v
}

// DownloadExport GET /exports/{jobId}/download: the finished archive.
func (h *Handlers) DownloadExport(ctx context.Context, request openapi.DownloadExportRequestObject) (openapi.DownloadExportResponseObject, error) {
	u, err := auth.Caller(ctx)
	if err != nil {
		return nil, err
	}
	id := uuid.UUID(request.JobId)
	body, name, size, err := h.Service.Download(ctx, u, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, httpx.ErrNotFound
		}
		return nil, err
	}
	return fileResponse{
		DownloadExport200ApplicationoctetStreamResponse: openapi.DownloadExport200ApplicationoctetStreamResponse{
			Body:          body,
			ContentLength: size,
		},
		filename: name,
	}, nil
}

// contentTypeOf names the media type of the export file from its extension.
func contentTypeOf(name string) string {
	if strings.HasSuffix(name, ".html") {
		return "text/html; charset=utf-8"
	}
	if strings.HasSuffix(name, ".pdf") {
		return "application/pdf"
	}
	return "application/zip"
}

// fileResponse streams the exported file with its download headers; the
// generated writer cannot express them (specs/api.md §1.6 keeps
// non-creators at 404).
type fileResponse struct {
	openapi.DownloadExport200ApplicationoctetStreamResponse
	filename string
}

func (r fileResponse) VisitDownloadExportResponse(w http.ResponseWriter) error {
	if rc, ok := r.Body.(io.ReadCloser); ok {
		defer func() { _ = rc.Close() }()
	}
	w.Header().Set("Content-Type", contentTypeOf(r.filename))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", ContentDisposition(r.filename))
	w.Header().Set("Content-Length", strconv.FormatInt(r.ContentLength, 10))
	if _, err := io.Copy(w, r.Body); err != nil {
		// Headers are already out; the connection just breaks.
		return nil
	}
	return nil
}
